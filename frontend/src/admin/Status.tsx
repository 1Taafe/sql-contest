import { useState, type ReactNode } from 'react'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, InputAdornment, LinearProgress, Paper, Stack, TextField,
  Tooltip, Typography,
} from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { api, ApiError, get, type Dbms, type DbmsStatus, type Limits, type LimitsState, type ProctorSystemMetrics, type SystemStatus } from '../api'
import { errorText, formatBytes, useFormat, useNotify } from '../util'
import { Loading } from '../App'
import ProctorRetentionControl from './ProctorRetention'
import ProctorVideoQualityControl from './ProctorVideoQuality'
import ProctorStoragePanel from './ProctorStorage'

function Metric({ label, value }: { label: string; value: ReactNode }) {
  return (
    <Box>
      <Typography variant="body2" color="text.secondary">
        {label}
      </Typography>
      <Typography variant="h6" component="div">
        {value}
      </Typography>
    </Box>
  )
}

const metricGrid = { display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }

function formatDuration(seconds?: number | null) {
  if (seconds == null || !Number.isFinite(seconds)) return '—'
  const total = Math.max(0, Math.round(seconds))
  if (total < 60) return `${total} с`
  const minutes = Math.floor(total / 60)
  const rest = total % 60
  if (minutes < 60) return `${minutes} мин ${rest} с`
  return `${Math.floor(minutes / 60)} ч ${minutes % 60} мин`
}

function ProctorCard({ p }: { p: ProctorSystemMetrics }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const storage = p.storage
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Box sx={metricGrid}>
        <Metric label={t('status.proctorActiveSessions')} value={p.activeSessions} />
        <Metric label={t('status.proctorPendingChunks')} value={p.pendingChunks} />
        <Metric label={t('status.proctorPendingSessions')} value={p.pendingSessions} />
        <Metric label={t('status.proctorMergeQueue')} value={`${p.mergeRunning} / ${p.mergePending}`} />
        <Metric label={t('status.proctorFFmpegErrors')} value={p.ffmpeg.errors} />
        <Metric
          label={t('status.proctorFreeSpace')}
          value={storage.error ? '—' : formatBytes(storage.freeBytes ?? 0)}
        />
        <Metric
          label={t('status.proctorUsedSpace')}
          value={storage.error ? '—' : t('status.proctorOfTotal', { used: formatBytes(storage.usedBytes ?? 0), total: formatBytes(storage.totalBytes ?? 0) })}
        />
        <Metric label={t('status.proctorBuildTime')} value={formatDuration(p.deploy.buildSeconds)} />
        <Metric label={t('status.proctorDeployTime')} value={formatDuration(p.deploy.deploySeconds)} />
        <Metric label={t('status.proctorUptime')} value={formatDuration(p.deploy.uptimeSec)} />
      </Box>
      {storage.error && <Alert severity="warning" sx={{ mt: 2 }}>{t('status.proctorStorageError', { error: storage.error })}</Alert>}
      {p.ffmpeg.lastError && (
        <Alert severity="warning" sx={{ mt: 2, wordBreak: 'break-word' }}>
          {t('status.proctorFFmpegLast', {
            at: fmt.dateTimeSec(p.ffmpeg.lastError.at),
            op: p.ffmpeg.lastError.operation,
            message: p.ffmpeg.lastError.message,
          })}
        </Alert>
      )}
      {p.deploy.deployedAt && (
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 2 }}>
          {t('status.proctorDeployedAt', { at: fmt.dateTime(p.deploy.deployedAt) })}
        </Typography>
      )}
    </Paper>
  )
}

function DbmsCard({ s, onEditConns }: { s: DbmsStatus; onEditConns: () => void }) {
  const { t } = useTranslation()
  const load = s.maxConns > 0 ? Math.min(100, (s.active / s.maxConns) * 100) : 0
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 0.5 }}>
        <Typography variant="h6" sx={{ flexGrow: 1 }}>
          {t(`dbms.${s.name}`)}
        </Typography>
        <Chip size="small" color={s.online ? 'success' : 'error'} label={t(s.online ? 'status.online' : 'status.offline')} />
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2, minHeight: 20 }}>
        {s.version}
      </Typography>
      {s.error && (
        <Alert severity="error" sx={{ mb: 2, wordBreak: 'break-word' }}>
          {s.error}
        </Alert>
      )}
      <Stack direction="row" sx={{ alignItems: 'center' }}>
        <Typography variant="body2" color="text.secondary">
          {t('status.load', { active: s.active, max: s.maxConns })}
        </Typography>
        <Tooltip title={t('status.editConns')}>
          <IconButton size="small" onClick={onEditConns} aria-label={t('status.editConns')} sx={{ ml: 0.5 }}>
            <EditIcon fontSize="inherit" />
          </IconButton>
        </Tooltip>
      </Stack>
      <LinearProgress variant="determinate" value={load} color={load >= 100 ? 'warning' : 'primary'} sx={{ height: 8, borderRadius: 4, mb: 2 }} />
      <Box sx={metricGrid}>
        <Metric label={t('status.queued')} value={s.queued} />
        <Metric label={t('status.ping')} value={t('status.ms', { ms: s.pingMs })} />
        <Metric label={t('status.connections')} value={`${s.busyConns} / ${s.openConns}`} />
        <Metric label={t('status.total')} value={s.total} />
        <Metric label={t('status.avg')} value={t('status.ms', { ms: s.avgMs })} />
        <Metric label={t('status.timeouts')} value={s.timeouts} />
        <Metric label={t('status.failed')} value={s.failed} />
        <Metric label={t('status.copies')} value={`${s.copiesBusy} / ${s.copies}`} />
      </Box>
    </Paper>
  )
}

type ScalarLimit = Exclude<keyof Limits, 'maxConns'>

/** A field of the limits dialog; durations are edited in seconds. */
interface LimitField {
  id: string // ScalarLimit, or "maxConns.<dbms>"
  dbms?: Dbms // for the queries at once of a DBMS
  label: string
  bounds: [number, number]
  current: number
  def: number
  env: string
  unit?: 'seconds' | 'rows'
  pause?: boolean
}

const scalarLimits: { key: ScalarLimit; env: string; unit?: LimitField['unit']; pause?: boolean }[] = [
  { key: 'queryTimeoutMs', env: 'QUERY_TIMEOUT', unit: 'seconds' },
  { key: 'scriptTimeoutMs', env: 'SCRIPT_TIMEOUT', unit: 'seconds' },
  { key: 'maxRows', env: 'MAX_ROWS', unit: 'rows' },
  { key: 'runIntervalMs', env: 'RUN_INTERVAL', unit: 'seconds', pause: true },
  { key: 'submitIntervalMs', env: 'SUBMIT_INTERVAL', unit: 'seconds', pause: true },
]

function limitFields(state: LimitsState, dbmsOrder: Dbms[], t: TFunction): LimitField[] {
  const fields: LimitField[] = scalarLimits.map((f) => ({
    id: f.key,
    label: t(`status.limit.${f.key}`),
    bounds: state.limitBounds[f.key],
    current: state.limits[f.key],
    def: state.limitDefaults[f.key],
    env: f.env,
    unit: f.unit,
    pause: f.pause,
  }))
  for (const d of dbmsOrder) {
    const current = state.limits.maxConns[d]
    if (current === undefined) continue
    fields.push({
      id: `maxConns.${d}`,
      dbms: d,
      label: t('status.limit.maxConns', { dbms: t(`dbms.${d}`) }),
      bounds: state.limitBounds.maxConns,
      current,
      def: state.limitDefaults.maxConns[d] ?? current,
      env: 'SANDBOX_MAX_CONNS',
    })
  }
  return fields
}

const shown = (f: LimitField, v: number) => (f.unit === 'seconds' ? v / 1000 : v)

function parsed(f: LimitField, s: string): number {
  const n = Number(s.trim().replace(',', '.'))
  if (s.trim() === '' || !Number.isFinite(n)) return NaN
  return f.unit === 'seconds' ? Math.round(n * 1000) : n
}

/** Changes the limits of participant requests; they apply at once and override the environment. */
function LimitsDialog({ state, dbmsOrder, focus, onClose }: { state: LimitsState; dbmsOrder: Dbms[]; focus: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useNotify()
  // The fields are fixed when the dialog opens: the status keeps refreshing behind it.
  const [fields] = useState(() => limitFields(state, dbmsOrder, t))
  const [text, setText] = useState(() => Object.fromEntries(fields.map((f) => [f.id, String(shown(f, f.current))])))
  // Errors stay in the dialog: a notification at the bottom of the screen may cover its buttons.
  const [error, setError] = useState('')
  const values = Object.fromEntries(fields.map((f) => [f.id, parsed(f, text[f.id])]))
  const invalid = (f: LimitField) => {
    const v = values[f.id]
    return !Number.isInteger(v) || v < f.bounds[0] || v > f.bounds[1]
  }
  const limits = (): Limits => {
    const out: Record<string, unknown> = { maxConns: {} }
    for (const f of fields) {
      if (f.dbms) (out.maxConns as Record<string, number>)[f.dbms] = values[f.id]
      else out[f.id] = values[f.id]
    }
    return out as unknown as Limits
  }

  const done = (res: LimitsState, message: string) => {
    void qc.invalidateQueries({ queryKey: ['status'] })
    // The pauses of the run and submit buttons come with the current user.
    void qc.invalidateQueries({ queryKey: ['me'] })
    const warnings = (res.warnings ?? []).map((w) => t(`status.limitWarning.${w.code}`, { dbms: t(`dbms.${w.dbms}`), detail: w.detail, room: w.room }))
    if (warnings.length) notify(warnings.join('\n'), 'warning')
    else notify(message)
    onClose()
  }
  const onError = (e: unknown) => {
    if (e instanceof ApiError && e.code === 'invalid_limits' && e.detail) {
      setError(`${t('errors.invalid_limits')}: ${t(e.detail === 'maxConns' ? 'status.limit.maxConnsAny' : `status.limit.${e.detail}`)}`)
    } else setError(errorText(t, e))
  }
  const save = useMutation({
    mutationFn: () => api<LimitsState>('PUT', '/admin/limits', limits()),
    onMutate: () => setError(''),
    onSuccess: (res) => done(res, t('status.limitsSavedNote')),
    onError,
  })
  const reset = useMutation({
    mutationFn: () => api<LimitsState>('DELETE', '/admin/limits'),
    onMutate: () => setError(''),
    onSuccess: (res) => done(res, t('status.limitsResetNote')),
    onError,
  })
  const busy = save.isPending || reset.isPending

  return (
    <Dialog open onClose={busy ? undefined : onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('status.limitsTitle')}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Typography variant="body2" color="text.secondary">
            {t('status.limitsHint')}
          </Typography>
          {error && <Alert severity="error">{error}</Alert>}
          {fields.map((f) => {
            const help = t('status.limitHelp', { min: shown(f, f.bounds[0]), max: shown(f, f.bounds[1]), env: f.env, def: shown(f, f.def) })
            return (
              <TextField
                key={f.id}
                label={f.label}
                type="number"
                value={text[f.id]}
                onChange={(e) => setText({ ...text, [f.id]: e.target.value })}
                error={invalid(f)}
                autoFocus={f.id === focus}
                helperText={f.pause ? `${help} ${t('status.limitNoPause')}` : f.dbms ? `${help} ${t('status.limitConnsHint')}` : help}
                slotProps={{
                  htmlInput: { min: shown(f, f.bounds[0]), max: shown(f, f.bounds[1]), step: f.unit === 'seconds' ? 0.1 : 1 },
                  input: f.unit && {
                    endAdornment: <InputAdornment position="end">{t(f.unit === 'seconds' ? 'status.unitSeconds' : 'status.unitRows')}</InputAdornment>,
                  },
                }}
              />
            )
          })}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Tooltip title={t('status.limitsResetHint')}>
          <Box component="span" sx={{ mr: 'auto' }}>
            <Button onClick={() => reset.mutate()} disabled={busy || !state.limitsSaved}>
              {t('status.limitsReset')}
            </Button>
          </Box>
        </Tooltip>
        <Button onClick={onClose} disabled={busy}>
          {t('common.cancel')}
        </Button>
        <Button variant="contained" onClick={() => save.mutate()} disabled={busy || fields.some(invalid)}>
          {t('common.save')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default function Status() {
  const { t } = useTranslation()
  // The limits dialog: closed (null), or open with the field to focus ('' for none).
  const [editLimits, setEditLimits] = useState<string | null>(null)
  const q = useQuery({ queryKey: ['status'], queryFn: () => get<SystemStatus>('/admin/status'), refetchInterval: 5000, staleTime: 0 })
  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { dbms, app, proctor, limits, limitsSaved } = q.data
  return (
    <Stack spacing={2}>
      <Typography variant="h4">{t('nav.status')}</Typography>
      <Typography variant="h5">{t('status.dbms')}</Typography>
      {dbms.length === 0 && <Alert severity="warning">{t('status.noDbms')}</Alert>}
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) minmax(0, 1fr)' } }}>
        {dbms.map((s) => (
          <DbmsCard key={s.name} s={s} onEditConns={() => setEditLimits(`maxConns.${s.name}`)} />
        ))}
      </Box>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
        <Typography variant="body2" color="text.secondary">
          {t('status.limits', {
            timeout: limits.queryTimeoutMs / 1000,
            script: limits.scriptTimeoutMs / 1000,
            rows: limits.maxRows,
            run: limits.runIntervalMs / 1000,
            submit: limits.submitIntervalMs / 1000,
          })}
        </Typography>
        {limitsSaved && <Chip size="small" variant="outlined" label={t('status.limitsChanged')} />}
        <Button size="small" startIcon={<EditIcon />} onClick={() => setEditLimits('')}>
          {t('status.limitsEdit')}
        </Button>
      </Stack>
      {editLimits !== null && <LimitsDialog state={q.data} dbmsOrder={dbms.map((s) => s.name)} focus={editLimits} onClose={() => setEditLimits(null)} />}
      <Typography variant="h5">{t('status.app')}</Typography>
      <Paper variant="outlined" sx={{ p: 2 }}>
        <Box sx={metricGrid}>
          <Metric label={t('status.memory')} value={t('status.mb', { mb: app.memoryMb.toFixed(1) })} />
          <Metric label={t('status.heap')} value={t('status.mb', { mb: app.heapMb.toFixed(1) })} />
          <Metric label={t('status.goroutines')} value={app.goroutines} />
          <Metric label={t('status.cpus')} value={app.cpus} />
          <Metric label={t('status.appDb')} value={`${app.dbBusyConns} / ${app.dbConns} (${app.dbMaxConns})`} />
          <Metric label={t('status.users')} value={app.users} />
          <Metric label={t('status.sessions')} value={app.sessions} />
        </Box>
      </Paper>
      <Typography variant="h5">{t('status.proctor')}</Typography>
      <ProctorCard p={proctor} />
      <ProctorRetentionControl state={q.data.proctorRetention} />
      <ProctorVideoQualityControl state={q.data.proctorVideoQuality} />
      <ProctorStoragePanel />
    </Stack>
  )
}
