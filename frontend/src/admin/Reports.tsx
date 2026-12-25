import { useState } from 'react'
import { Alert, Box, Button, Chip, IconButton, Paper, Stack, Tab, Tabs, Tooltip, Typography } from '@mui/material'
import CheckIcon from '@mui/icons-material/Check'
import DeleteIcon from '@mui/icons-material/Delete'
import ReplayIcon from '@mui/icons-material/Replay'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ErrorReport } from '../api'
import { errorText, useFormat, useNotify } from '../util'
import { Loading } from '../App'

type Filter = 'all' | 'new' | 'resolved'

/** Admin list of user-submitted error reports. */
export default function ErrorReports() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [filter, setFilter] = useState<Filter>('all')
  const q = useQuery({
    queryKey: ['error-reports'],
    queryFn: () => get<ErrorReport[]>('/admin/error-reports'),
    refetchInterval: 10000,
  })
  const update = useMutation({
    mutationFn: ({ id, resolved }: { id: number; resolved: boolean }) =>
      api('PATCH', `/admin/error-reports/${id}`, { resolved }),
    onSuccess: () => {
      notify(t('reports.updated'))
      void qc.invalidateQueries({ queryKey: ['error-reports'] })
    },
    onError: fail,
  })
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/error-reports/${id}`),
    onSuccess: () => {
      notify(t('reports.deleted'))
      void qc.invalidateQueries({ queryKey: ['error-reports'] })
    },
    onError: fail,
  })

  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const all = q.data
  const newCount = all.filter((r) => !r.resolvedAt).length
  const visible = filter === 'all' ? all : filter === 'new' ? all.filter((r) => !r.resolvedAt) : all.filter((r) => !!r.resolvedAt)

  return (
    <Stack spacing={2}>
      <Box>
        <Typography variant="h4">{t('reports.adminTitle')}</Typography>
        <Typography variant="body2" color="text.secondary">
          {t('reports.newCount', { count: newCount })}
        </Typography>
      </Box>
      <Tabs value={filter} onChange={(_, v: Filter) => setFilter(v)} sx={{ borderBottom: 1, borderColor: 'divider' }}>
        <Tab value="all" label={t('reports.filterAll')} />
        <Tab value="new" label={newCount > 0 ? `${t('reports.filterNew')} (${newCount})` : t('reports.filterNew')} />
        <Tab value="resolved" label={t('reports.filterResolved')} />
      </Tabs>
      {visible.length === 0 ? (
        <Alert severity="info">{all.length === 0 ? t('reports.empty') : t('reports.emptyFiltered')}</Alert>
      ) : (
        visible.map((r) => (
          <Paper key={r.id} variant="outlined" sx={{ p: 2 }}>
            <Stack spacing={1.5}>
              <Stack
                direction={{ xs: 'column', sm: 'row' }}
                spacing={1}
                useFlexGap
                sx={{ alignItems: { xs: 'flex-start', sm: 'center' }, flexWrap: 'wrap' }}
              >
                <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                  <Typography variant="subtitle2" sx={{ overflowWrap: 'anywhere' }}>
                    {r.userId ? r.userName || t('reports.guest') : t('reports.guest')}
                    {r.userRole && (
                      <Typography component="span" variant="body2" color="text.secondary">
                        {' '}· {t(`roles.${r.userRole}`)}
                      </Typography>
                    )}
                  </Typography>
                  {r.userEmail && (
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', overflowWrap: 'anywhere' }}>
                      {r.userEmail}
                    </Typography>
                  )}
                  <Typography variant="caption" color="text.secondary" component="div">
                    {fmt.dateTimeSec(r.createdAt)}
                  </Typography>
                </Box>
                <Chip
                  size="small"
                  color={r.resolvedAt ? 'success' : 'warning'}
                  label={r.resolvedAt ? t('reports.statusResolved') : t('reports.statusNew')}
                />
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={r.resolvedAt ? <ReplayIcon /> : <CheckIcon />}
                    disabled={update.isPending}
                    onClick={() => update.mutate({ id: r.id, resolved: !r.resolvedAt })}
                  >
                    {r.resolvedAt ? t('reports.reopen') : t('reports.resolve')}
                  </Button>
                  <Tooltip title={t('reports.delete')}>
                    <IconButton
                      size="small"
                      color="error"
                      disabled={remove.isPending}
                      aria-label={t('reports.delete')}
                      onClick={() => window.confirm(t('reports.deleteConfirm')) && remove.mutate(r.id)}
                    >
                      <DeleteIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                </Stack>
              </Stack>
              <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{r.message}</Typography>
              {r.comment && (
                <Paper variant="outlined" sx={{ p: 1.5, bgcolor: 'action.hover' }}>
                  <Typography variant="caption" color="text.secondary" component="div">
                    {t('reports.comment')}
                  </Typography>
                  <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
                    {r.comment}
                  </Typography>
                </Paper>
              )}
              <Stack
                direction={{ xs: 'column', sm: 'row' }}
                spacing={2}
                useFlexGap
                sx={{ alignItems: { sm: 'center' }, flexWrap: 'wrap' }}
              >
                {r.pageUrl && (
                  <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                    {t('reports.page')}: <code>{r.pageUrl}</code>
                  </Typography>
                )}
                {r.hasImage && r.imageUrl && (
                  <Box
                    component="a"
                    href={r.imageUrl}
                    target="_blank"
                    rel="noreferrer"
                    title={t('reports.openPhoto')}
                    sx={{ display: 'inline-flex', alignSelf: 'flex-start' }}
                  >
                    <Box
                      component="img"
                      src={r.imageUrl}
                      alt={t('reports.openPhoto')}
                      loading="lazy"
                      sx={{
                        maxWidth: { xs: '100%', sm: 260 },
                        maxHeight: 180,
                        borderRadius: 1,
                        border: 1,
                        borderColor: 'divider',
                        display: 'block',
                        objectFit: 'contain',
                        bgcolor: 'grey.900',
                      }}
                    />
                  </Box>
                )}
              </Stack>
            </Stack>
          </Paper>
        ))
      )}
    </Stack>
  )
}
