import { useEffect, useRef, useState } from 'react'
import {
  Alert, AlertTitle, Box, Button, Chip, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography,
} from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import DeleteSweepIcon from '@mui/icons-material/DeleteSweep'
import VisibilityIcon from '@mui/icons-material/Visibility'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  api, get, type ProctorMode, type ProctorOverview, type ProctorSession, type ProctorSessionDetail, type ProctorVideo,
  type ProctorVideoMarker,
} from '../../api'
import { errorText, formatBytes, useFormat, useMe, useNow, useNotify } from '../../util'
import { Loading } from '../../App'

function StatusChip({ status }: { status: ProctorSession['status'] }) {
  const { t } = useTranslation()
  const color = status === 'active' ? 'success' : status === 'stopped' ? 'error' : 'warning'
  const label = status === 'active' ? t('proctor.statusActive') : status === 'stopped' ? t('proctor.statusStopped') : t('proctor.statusOffline')
  return <Chip size="small" color={color} label={label} />
}

function formatDuration(ms: number) {
  const total = Math.max(0, Math.round(ms / 1000))
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, '0')}`
}

const videoSx = { width: '100%', maxHeight: 520, bgcolor: 'grey.900', borderRadius: 1, display: 'block' } as const

/**
 * Plays a recording that is still being written on the server. The file is
 * reloaded when another chunk arrives, keeping the current playback position
 * and play/pause state.
 */
function LiveVideo({ video }: { video: ProctorVideo }) {
  const ref = useRef<HTMLVideoElement | null>(null)
  const pending = useRef<{ time: number; play: boolean } | null>(null)
  const loaded = useRef(false)
  const src = `${video.url}?v=${video.bytes}`

  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (!loaded.current) {
      loaded.current = true
      el.src = src
      el.load()
      return
    }
    pending.current = {
      time: Number.isFinite(el.currentTime) ? el.currentTime : 0,
      play: !el.paused && !el.ended,
    }
    el.src = src
    el.load()
  }, [src])

  const restore = () => {
    const el = ref.current
    const saved = pending.current
    if (!el || !saved) return
    pending.current = null
    const duration = Number.isFinite(el.duration) ? el.duration : 0
    let target = Math.max(0, saved.time)
    if (duration > 0 && target > duration) target = Math.max(0, duration - 0.1)
    if (target > 0) {
      try {
        el.currentTime = target
      } catch {
        // Some browsers refuse seeking before enough data is buffered.
      }
    }
    if (saved.play) void el.play().catch(() => {})
  }

  return <Box component="video" ref={ref} controls preload="metadata" onLoadedMetadata={restore} sx={videoSx} />
}

function mseMimeCandidates(mime: string): string[] {
  const base = (mime || 'video/webm').trim()
  const out = [base]
  const match = /^([^;]+);codecs=([^;]+)$/i.exec(base)
  if (match) out.push(`${match[1].trim()}; codecs="${match[2].trim().replace(/^"|"$/g, '')}"`)
  if (!base.includes(';')) out.push('video/webm; codecs="vp8"', 'video/webm; codecs="vp9"')
  return out
}

/**
 * Watches an active recording through MSE: the server pushes new WebM chunks
 * instead of the player reloading the growing file every second.
 */
function LiveMseVideo({ video }: { video: ProctorVideo }) {
  const ref = useRef<HTMLVideoElement | null>(null)
  const [fallback, setFallback] = useState(false)

  useEffect(() => {
    if (fallback) return
    const el = ref.current
    if (!el || typeof MediaSource === 'undefined') {
      setFallback(true)
      return
    }
    const mime = mseMimeCandidates(video.mime).find((candidate) => MediaSource.isTypeSupported(candidate))
    if (!mime) {
      setFallback(true)
      return
    }
    const ms = new MediaSource()
    const objectUrl = URL.createObjectURL(ms)
    el.src = objectUrl
    const ac = new AbortController()
    const queue: Uint8Array[] = []
    let sb: SourceBuffer | null = null
    let sourceOpen = false
    let appending = false
    let started = false
    let aborted = false

    const appendNext = () => {
      if (aborted || appending || !sb || !sourceOpen || sb.updating || queue.length === 0) return
      const data = queue.shift()
      if (!data) return
      appending = true
      try {
        sb.appendBuffer(data as unknown as BufferSource)
      } catch {
        setFallback(true)
      }
    }
    const onUpdateEnd = () => {
      appending = false
      if (aborted) return
      if (el.buffered.length > 0) {
        const end = el.buffered.end(el.buffered.length - 1)
        if (!started) {
          started = true
          try {
            el.currentTime = Math.max(0, end - 0.2)
          } catch {
            // some browsers seek before enough data is buffered
          }
          void el.play().catch(() => {})
        } else if (end - el.currentTime > 8 && !el.paused) {
          // Keep a long-running live view near the live edge.
          el.currentTime = end - 0.5
        }
      }
      appendNext()
    }
    const setup = () => {
      try {
        sb = ms.addSourceBuffer(mime)
        sb.addEventListener('updateend', onUpdateEnd)
        sb.addEventListener('error', () => setFallback(true))
      } catch {
        setFallback(true)
        return
      }
      void el.play().catch(() => {})
      appendNext()
    }
    ms.addEventListener('sourceopen', () => {
      sourceOpen = true
      setup()
    }, { once: true })

    void fetch(`/api/proctor/videos/${video.id}/live`, { signal: ac.signal, cache: 'no-store' })
      .then(async (res) => {
        if (!res.ok || !res.body) throw new Error('live stream unavailable')
        const reader = res.body.getReader()
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          if (!value || value.length === 0) continue
          queue.push(value.slice())
          appendNext()
        }
      })
      .catch(() => {
        if (!aborted) setFallback(true)
      })

    return () => {
      aborted = true
      ac.abort()
      el.pause()
      el.removeAttribute('src')
      el.load()
      URL.revokeObjectURL(objectUrl)
    }
  }, [video.id, video.mime, fallback])

  if (fallback) return <LiveVideo video={video} />
  return <Box component="video" ref={ref} controls autoPlay muted playsInline sx={videoSx} />
}

function markerLabel(marker: ProctorVideoMarker, locale: string, t: (key: string, opts?: Record<string, string>) => string) {
  const clock = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
  return t('proctor.stopInterval', {
    from: clock.format(new Date(marker.stoppedAt)),
    to: clock.format(new Date(marker.resumedAt)),
  })
}

function RecordedVideo({ video }: { video: ProctorVideo }) {
  const { t, i18n } = useTranslation()
  const ref = useRef<HTMLVideoElement | null>(null)
  const [current, setCurrent] = useState(0)
  const [duration, setDuration] = useState(Math.max(0, video.durationMs) / 1000)
  const markers = video.markers ?? []
  const total = Math.max(duration, video.durationMs / 1000, ...markers.map((m) => m.offsetMs / 1000))
  const pct = (seconds: number) => (total > 0 ? Math.max(0, Math.min(100, (seconds / total) * 100)) : 0)
  const seek = (seconds: number) => {
    const el = ref.current
    if (!el) return
    el.currentTime = Math.max(0, Math.min(seconds, Number.isFinite(el.duration) ? el.duration : seconds))
    void el.play().catch(() => {})
  }
  const seekFromPointer = (clientX: number, rect: DOMRect) => {
    if (rect.width <= 0 || total <= 0) return
    seek(((clientX - rect.left) / rect.width) * total)
  }
  return (
    <Box>
      <Box
        component="video"
        ref={ref}
        src={video.url}
        controls
        preload="metadata"
        onTimeUpdate={(event) => setCurrent(event.currentTarget.currentTime)}
        onLoadedMetadata={(event) => {
          const value = event.currentTarget.duration
          if (Number.isFinite(value) && value > 0) setDuration(value)
        }}
        sx={videoSx}
      />
      <Box
        role="slider"
        aria-label={t('proctor.timeline')}
        aria-valuemin={0}
        aria-valuemax={Math.round(total)}
        aria-valuenow={Math.round(current)}
        tabIndex={0}
        onClick={(event) => seekFromPointer(event.clientX, event.currentTarget.getBoundingClientRect())}
        onKeyDown={(event) => {
          if (event.key === 'ArrowRight') seek(current + 5)
          else if (event.key === 'ArrowLeft') seek(current - 5)
        }}
        sx={{
          position: 'relative', mt: 1, height: 20, borderRadius: 1, bgcolor: 'action.hover', cursor: 'pointer',
          outlineOffset: 2,
        }}
      >
        <Box sx={{ position: 'absolute', left: 0, top: 0, bottom: 0, width: `${pct(current)}%`, bgcolor: 'primary.main', opacity: 0.55, borderRadius: 1 }} />
        <Box sx={{ position: 'absolute', left: `calc(${pct(current)}% - 1px)`, top: -3, bottom: -3, width: 2, bgcolor: 'primary.main', pointerEvents: 'none' }} />
        {markers.map((marker, index) => (
          <Tooltip key={`${marker.offsetMs}-${index}`} title={markerLabel(marker, i18n.language, t)}>
            <Box
              component="button"
              type="button"
              aria-label={markerLabel(marker, i18n.language, t)}
              onClick={(event) => {
                event.stopPropagation()
                seek(marker.offsetMs / 1000)
              }}
              sx={{
                position: 'absolute', left: `${pct(marker.offsetMs / 1000)}%`, top: -4, bottom: -4, width: 4, p: 0,
                border: 0, borderRadius: 1, bgcolor: 'warning.main', transform: 'translateX(-50%)', cursor: 'pointer',
                boxShadow: '0 0 0 2px var(--mui-palette-background-paper)',
              }}
            />
          </Tooltip>
        ))}
      </Box>
      {markers.length > 0 && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1, flexWrap: 'wrap' }}>
          {markers.map((marker, index) => (
            <Button
              key={`${marker.offsetMs}-${index}`}
              size="small"
              variant="outlined"
              color="warning"
              onClick={() => seek(marker.offsetMs / 1000)}
            >
              {markerLabel(marker, i18n.language, t)}
            </Button>
          ))}
        </Stack>
      )}
    </Box>
  )
}

function SessionDetail({ contestId, sessionId, live, mode, onBack }: {
  contestId: number
  sessionId: number
  live: boolean
  mode: ProctorMode
  onBack: () => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const now = useNow()
  const [pickedId, setPickedId] = useState<number | null>(null)
  const [visible, setVisible] = useState(120)
  const q = useQuery({
    queryKey: ['proctor-session', contestId, sessionId],
    queryFn: () => get<ProctorSessionDetail>(`/contests/${contestId}/proctor/${sessionId}`),
    refetchInterval: live ? 3000 : false,
  })
  if (q.isLoading && !q.data) return <Loading />
  if (q.error && !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  if (!q.data) return null
  const { session, events, snapshots, videos } = q.data
  const selected = snapshots.find((s) => s.id === pickedId) ?? snapshots[0]

  return (
    <Stack spacing={2}>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ alignItems: { xs: 'flex-start', sm: 'center' } }}>
        <Button startIcon={<ArrowBackIcon />} onClick={onBack} sx={{ alignSelf: 'flex-start' }}>
          {t('proctor.back')}
        </Button>
        <Box sx={{ flexGrow: 1 }}>
          <Typography variant="h6">{session.userName}</Typography>
          <Typography variant="body2" color="text.secondary">
            {session.group && `${session.group} · `}
            {t('proctor.started')}: {fmt.dateTimeSec(session.startedAt)}
          </Typography>
        </Box>
        <StatusChip status={session.status} />
        {live && <Chip size="small" color="success" label={t('proctor.live')} />}
      </Stack>

      <Paper variant="outlined" sx={{ p: 2 }}>
        <Stack direction="row" spacing={3} sx={{ flexWrap: 'wrap', rowGap: 1 }}>
          <Typography variant="body2">
            {t('proctor.lastSeen')}: <strong>{fmt.dateTimeSec(session.lastSeenAt)}</strong>
          </Typography>
          <Typography variant="body2">
            {t('proctor.snapshots')}: <strong>{session.snapshotCount}</strong>
          </Typography>
          {videos.length > 0 && (
            <Typography variant="body2">
              {t('proctor.videos')}: <strong>{session.videoCount}</strong>
            </Typography>
          )}
          <Typography variant="body2">
            {t('proctor.takenSpace')}: <strong>{formatBytes(session.snapshotBytes + session.videoBytes)}</strong>
          </Typography>
          <Typography variant="body2" color={session.stopCount > 0 ? 'error.main' : undefined}>
            {t('proctor.stops')}: <strong>{session.stopCount}</strong>
          </Typography>
          {session.unackAlerts > 0 && (
            <Typography variant="body2" color="error.main">
              {t('proctor.alerts')}: <strong>{session.unackAlerts}</strong>
            </Typography>
          )}
        </Stack>
      </Paper>

      {mode !== 'snapshots' ? (
        <>
          <Box>
            <Typography variant="h6" sx={{ mb: 1 }}>
              {t('proctor.liveFrameTitle')}
            </Typography>
            {session.thumbnailUrl ? (
              <Paper variant="outlined" sx={{ p: 1, bgcolor: 'grey.900', display: 'flex', justifyContent: 'center' }}>
                <Box
                  component="img"
                  src={session.thumbnailUrl}
                  alt={t('proctor.liveFrameTitle')}
                  sx={{ maxWidth: '100%', maxHeight: 520, objectFit: 'contain', borderRadius: 1, display: 'block' }}
                />
              </Paper>
            ) : (
              <Alert severity="info">{t('proctor.noLiveFrame')}</Alert>
            )}
          </Box>
          <Box>
            <Typography variant="h6" sx={{ mb: 1 }}>
              {t('proctor.videosTitle')}
            </Typography>
            {videos.length === 0 ? (
              <Alert severity="info">{t('proctor.noVideos')}</Alert>
            ) : (
              <Stack spacing={2}>
                {videos.map((video) => {
                  const active = video.endedAt === null
                  const recording = active && session.status === 'active'
                  const duration = recording
                    ? Math.max(video.durationMs, now - new Date(video.startedAt).getTime())
                    : video.durationMs
                  return (
                    <Paper key={video.id} variant="outlined" sx={{ p: 1 }}>
                      {active ? (
                        <LiveMseVideo key={`live-mse-${video.id}`} video={video} />
                      ) : (
                        <RecordedVideo key={`${video.id}-${video.processed ? 'done' : video.endedAt}`} video={video} />
                      )}
                      <Stack direction="row" spacing={1} sx={{ mt: 1, alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                        <Typography variant="body2" color="text.secondary">
                          {fmt.dateTimeSec(video.startedAt)}
                          {' · '}
                          {formatDuration(duration)}
                          {' · '}
                          {formatBytes(video.bytes)}
                          {video.width > 0 && video.height > 0 && ` · ${video.width}×${video.height}`}
                        </Typography>
                        {recording && <Chip size="small" color="success" label={t('proctor.recordingNow')} />}
                        {!active && !video.processed && <Chip size="small" color="warning" label={t('proctor.processing')} />}
                      </Stack>
                    </Paper>
                  )
                })}
              </Stack>
            )}
          </Box>
        </>
      ) : (
        <Box>
          <Typography variant="h6" sx={{ mb: 1 }}>
            {t('proctor.snapshotsTitle')}
          </Typography>
          {snapshots.length === 0 || !selected ? (
            <Alert severity="info">{t('proctor.noSnapshots')}</Alert>
          ) : (
            <Stack spacing={1}>
              <Paper variant="outlined" sx={{ p: 1, bgcolor: 'grey.900', display: 'flex', justifyContent: 'center' }}>
                <Box
                  component="img"
                  src={selected.url}
                  alt={fmt.dateTimeSec(selected.createdAt)}
                  sx={{ maxWidth: '100%', maxHeight: 520, objectFit: 'contain', borderRadius: 1, display: 'block' }}
                />
              </Paper>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                <Typography variant="body2" color="text.secondary">
                  {fmt.dateTimeSec(selected.createdAt)} · {t('proctor.snapshotMeta', {
                    width: selected.width,
                    height: selected.height,
                    kb: Math.max(1, Math.round(selected.bytes / 1024)),
                  })}
                </Typography>
                {snapshots[0] && selected.id !== snapshots[0].id && (
                  <Button size="small" onClick={() => setPickedId(null)}>
                    {t('proctor.showLatest')}
                  </Button>
                )}
              </Stack>
              <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap', pb: 0.5 }}>
                {snapshots.slice(0, visible).map((s) => (
                  <Box
                    key={s.id}
                    component="button"
                    type="button"
                    onClick={() => setPickedId(s.id)}
                    title={fmt.dateTimeSec(s.createdAt)}
                    sx={{
                      p: 0, flex: '0 0 auto', cursor: 'pointer', bgcolor: 'transparent', overflow: 'hidden', borderRadius: 1,
                      border: 2, borderColor: s.id === selected.id ? 'primary.main' : 'divider',
                    }}
                  >
                    <Box
                      component="img"
                      src={s.url}
                      alt={fmt.dateTimeSec(s.createdAt)}
                      loading="lazy"
                      sx={{ width: 120, height: 72, objectFit: 'cover', display: 'block' }}
                    />
                  </Box>
                ))}
              </Box>
              {snapshots.length > visible && (
                <Box>
                  <Button size="small" onClick={() => setVisible((v) => v + 120)}>
                    {t('proctor.showMore')}
                  </Button>
                </Box>
              )}
            </Stack>
          )}
        </Box>
      )}

      <Box>
        <Typography variant="h6" sx={{ mb: 1 }}>
          {t('proctor.events')}
        </Typography>
        <Paper variant="outlined" sx={{ p: 2 }}>
          {events.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              {t('proctor.noEvents')}
            </Typography>
          ) : (
            <Stack spacing={1}>
              {events.map((e) => (
                <Stack key={e.id} direction="row" spacing={1} sx={{ alignItems: 'baseline', flexWrap: 'wrap' }}>
                  <Typography variant="body2" sx={{ fontFamily: 'monospace', color: 'text.secondary' }}>
                    {fmt.dateTimeSec(e.createdAt)}
                  </Typography>
                  <Typography variant="body2">{t(`proctor.eventKind.${e.kind}`, { defaultValue: e.kind })}</Typography>
                  {e.detail && (
                    <Typography variant="body2" color="text.secondary">
                      · {t(`proctor.stopReason.${e.detail}`, { defaultValue: e.detail })}
                    </Typography>
                  )}
                </Stack>
              ))}
            </Stack>
          )}
        </Paper>
      </Box>
    </Stack>
  )
}

/** Live monitoring and post-contest review of screen proctoring for staff. */
export default function Proctoring({ contestId, live }: { contestId: number; live: boolean }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const { isAdmin } = useMe()
  const [selected, setSelected] = useState<number | null>(null)
  const q = useQuery({
    queryKey: ['proctor-overview', contestId],
    queryFn: () => get<ProctorOverview>(`/contests/${contestId}/proctor`),
    refetchInterval: live ? 5000 : false,
  })
  const ack = useMutation({
    mutationFn: () => api('POST', `/contests/${contestId}/proctor/ack`, {}),
    onSuccess: () => {
      notify(t('proctor.acked'))
      void qc.invalidateQueries({ queryKey: ['proctor-overview', contestId] })
      void qc.invalidateQueries({ queryKey: ['proctor-alerts'] })
    },
    onError: fail,
  })
  const clearAll = useMutation({
    mutationFn: () => api<{ deleted: number; bytes: number }>('DELETE', `/admin/contests/${contestId}/proctor/snapshots`),
    onSuccess: (res) => {
      notify(t('proctor.cleared', { count: res.deleted, size: formatBytes(res.bytes) }))
      void qc.invalidateQueries({ queryKey: ['proctor-overview', contestId] })
      void qc.invalidateQueries({ queryKey: ['proctor-session', contestId] })
      void qc.invalidateQueries({ queryKey: ['proctor-storage'] })
    },
    onError: fail,
  })

  if (selected !== null) {
    return (
      <SessionDetail
        contestId={contestId}
        sessionId={selected}
        live={live}
        mode={q.data?.contest.proctoringMode ?? 'snapshots'}
        onBack={() => setSelected(null)}
      />
    )
  }
  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { sessions, unackAlerts, contest, storage } = q.data

  return (
    <Stack spacing={2}>
      {unackAlerts > 0 && (
        <Alert
          severity="error"
          action={
            <Button color="inherit" size="small" disabled={ack.isPending} onClick={() => ack.mutate()}>
              {t('proctor.ackAll')}
            </Button>
          }
        >
          <AlertTitle>{t('proctor.alertsTitle')}</AlertTitle>
          {t('proctor.unackAlerts', { count: unackAlerts })}
        </Alert>
      )}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ alignItems: { xs: 'flex-start', sm: 'center' } }}>
        <Typography variant="h6" sx={{ flexGrow: 1 }}>
          {t(live ? 'proctor.liveTitle' : 'proctor.reportTitle')}
        </Typography>
        {live && <Chip size="small" color="success" label={t('proctor.live')} />}
        <Typography variant="body2" color="text.secondary">
          {contest.proctoringMode !== 'snapshots'
            ? t(contest.proctoringMode === 'live' ? 'proctor.liveModeNote' : 'proctor.videoModeNote')
            : t('proctor.intervalNote', { seconds: contest.proctoringIntervalSec })}
        </Typography>
      </Stack>
      <Paper variant="outlined" sx={{ p: 2 }}>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} useFlexGap sx={{ alignItems: { xs: 'flex-start', sm: 'center' }, flexWrap: 'wrap' }}>
          <Typography variant="subtitle2" sx={{ flexGrow: 1 }}>
            {t('proctor.storageTitle')}
          </Typography>
          <Typography variant="body2">
            {t('proctor.snapshots')}: <strong>{storage.snapshots}</strong>
          </Typography>
          <Typography variant="body2">
            {t('proctor.videos')}: <strong>{storage.videos}</strong>
          </Typography>
          <Typography variant="body2">
            {t('proctor.totalSize')}: <strong>{formatBytes(storage.bytes)}</strong>
          </Typography>
          {isAdmin && (
            <Button
              size="small"
              color="error"
              variant="outlined"
              startIcon={<DeleteSweepIcon />}
              disabled={storage.snapshots + storage.videos === 0 || clearAll.isPending}
              onClick={() => window.confirm(t('proctor.clearAllConfirm')) && clearAll.mutate()}
            >
              {t('proctor.clearAll')}
            </Button>
          )}
        </Stack>
      </Paper>
      <TableContainer component={Paper} variant="outlined">
        <Table>
          <TableHead>
            <TableRow>
              <TableCell>{t('proctor.participant')}</TableCell>
              <TableCell>{t('proctor.group')}</TableCell>
              <TableCell>{t('proctor.status')}</TableCell>
              <TableCell>{t('proctor.lastSeen')}</TableCell>
              <TableCell align="right">{t(contest.proctoringMode !== 'snapshots' ? 'proctor.videos' : 'proctor.snapshots')}</TableCell>
              <TableCell align="right">{t('proctor.size')}</TableCell>
              <TableCell align="right">{t('proctor.stops')}</TableCell>
              <TableCell align="right">{t('proctor.alerts')}</TableCell>
              <TableCell />
            </TableRow>
          </TableHead>
          <TableBody>
            {sessions.map((s) => (
              <TableRow key={s.id} hover>
                <TableCell>{s.userName}</TableCell>
                <TableCell>{s.group}</TableCell>
                <TableCell>
                  <StatusChip status={s.status} />
                </TableCell>
                <TableCell>{fmt.dateTimeSec(s.lastSeenAt)}</TableCell>
                <TableCell align="right">{contest.proctoringMode !== 'snapshots' ? s.videoCount : s.snapshotCount}</TableCell>
                <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBytes(s.snapshotBytes + s.videoBytes)}</TableCell>
                <TableCell align="right">
                  {s.stopCount > 0 ? <Chip size="small" color="warning" label={s.stopCount} /> : 0}
                </TableCell>
                <TableCell align="right">
                  {s.unackAlerts > 0 ? <Chip size="small" color="error" label={s.unackAlerts} /> : 0}
                </TableCell>
                <TableCell align="right">
                  <Button size="small" startIcon={<VisibilityIcon />} onClick={() => setSelected(s.id)}>
                    {t('proctor.open')}
                  </Button>
                </TableCell>
              </TableRow>
            ))}
            {sessions.length === 0 && (
              <TableRow>
                <TableCell colSpan={9} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                  {t('proctor.noSessions')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
    </Stack>
  )
}
