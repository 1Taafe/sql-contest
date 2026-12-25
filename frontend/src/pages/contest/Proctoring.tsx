import { useState } from 'react'
import {
  Alert, AlertTitle, Box, Button, Chip, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography,
} from '@mui/material'
import ArrowBackIcon from '@mui/icons-material/ArrowBack'
import DeleteSweepIcon from '@mui/icons-material/DeleteSweep'
import VisibilityIcon from '@mui/icons-material/Visibility'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ProctorOverview, type ProctorSession, type ProctorSessionDetail } from '../../api'
import { errorText, formatBytes, useFormat, useMe, useNotify } from '../../util'
import { Loading } from '../../App'

function StatusChip({ status }: { status: ProctorSession['status'] }) {
  const { t } = useTranslation()
  const color = status === 'active' ? 'success' : status === 'stopped' ? 'error' : 'warning'
  const label = status === 'active' ? t('proctor.statusActive') : status === 'stopped' ? t('proctor.statusStopped') : t('proctor.statusOffline')
  return <Chip size="small" color={color} label={label} />
}

function SessionDetail({ contestId, sessionId, live, onBack }: {
  contestId: number
  sessionId: number
  live: boolean
  onBack: () => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const [pickedId, setPickedId] = useState<number | null>(null)
  const [visible, setVisible] = useState(120)
  const q = useQuery({
    queryKey: ['proctor-session', contestId, sessionId],
    queryFn: () => get<ProctorSessionDetail>(`/contests/${contestId}/proctor/${sessionId}`),
    refetchInterval: live ? 4000 : false,
  })
  if (q.isLoading && !q.data) return <Loading />
  if (q.error && !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  if (!q.data) return null
  const { session, events, snapshots } = q.data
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
          <Typography variant="body2">
            {t('proctor.takenSpace')}: <strong>{formatBytes(session.snapshotBytes)}</strong>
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
    return <SessionDetail contestId={contestId} sessionId={selected} live={live} onBack={() => setSelected(null)} />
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
          {t('proctor.intervalNote', { seconds: contest.proctoringIntervalSec })}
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
            {t('proctor.totalSize')}: <strong>{formatBytes(storage.bytes)}</strong>
          </Typography>
          {isAdmin && (
            <Button
              size="small"
              color="error"
              variant="outlined"
              startIcon={<DeleteSweepIcon />}
              disabled={storage.snapshots === 0 || clearAll.isPending}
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
              <TableCell align="right">{t('proctor.snapshots')}</TableCell>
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
                <TableCell align="right">{s.snapshotCount}</TableCell>
                <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBytes(s.snapshotBytes)}</TableCell>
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
