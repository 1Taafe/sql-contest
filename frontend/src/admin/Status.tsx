import type { ReactNode } from 'react'
import { Alert, Box, Chip, LinearProgress, Paper, Stack, Typography } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type DbmsStatus, type SystemStatus } from '../api'
import { errorText } from '../util'
import { Loading } from '../App'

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

function DbmsCard({ s }: { s: DbmsStatus }) {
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
      <Typography variant="body2" color="text.secondary">
        {t('status.load', { active: s.active, max: s.maxConns })}
      </Typography>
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

export default function Status() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['status'], queryFn: () => get<SystemStatus>('/admin/status'), refetchInterval: 5000, staleTime: 0 })
  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { dbms, app, limits } = q.data
  return (
    <Stack spacing={2}>
      <Typography variant="h4">{t('nav.status')}</Typography>
      <Typography variant="h5">{t('status.dbms')}</Typography>
      {dbms.length === 0 && <Alert severity="warning">{t('status.noDbms')}</Alert>}
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) minmax(0, 1fr)' } }}>
        {dbms.map((s) => (
          <DbmsCard key={s.name} s={s} />
        ))}
      </Box>
      <Typography variant="body2" color="text.secondary">
        {t('status.limits', {
          timeout: limits.queryTimeoutMs / 1000,
          rows: limits.maxRows,
          run: limits.runIntervalMs / 1000,
          submit: limits.submitIntervalMs / 1000,
        })}
      </Typography>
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
    </Stack>
  )
}
