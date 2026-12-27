import { Alert, Box, Button, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography } from '@mui/material'
import DeleteSweepIcon from '@mui/icons-material/DeleteSweep'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ProctorStorage } from '../api'
import { errorText, formatBytes, useNotify } from '../util'
import { Loading } from '../App'

/** Storage statistics for proctoring snapshots across all contests and users. */
export default function ProctorStoragePanel() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const q = useQuery({
    queryKey: ['proctor-storage'],
    queryFn: () => get<ProctorStorage>('/admin/proctoring/storage'),
    refetchInterval: 10000,
  })
  const clear = useMutation({
    mutationFn: () => api<{ deleted: number; bytes: number }>('DELETE', '/admin/proctoring/snapshots'),
    onSuccess: (res) => {
      notify(t('proctor.cleared', { count: res.deleted, size: formatBytes(res.bytes) }))
      void qc.invalidateQueries({ queryKey: ['proctor-storage'] })
      void qc.invalidateQueries({ queryKey: ['proctor-overview'] })
      void qc.invalidateQueries({ queryKey: ['proctor-session'] })
    },
    onError: fail,
  })

  return (
    <Box>
      <Typography variant="h5">{t('status.proctorStorage')}</Typography>
      <Paper variant="outlined" sx={{ p: 2, mt: 1 }}>
        {q.isLoading && !q.data ? (
          <Loading inline />
        ) : q.error || !q.data ? (
          <Alert severity="error">{errorText(t, q.error)}</Alert>
        ) : (
          <>
            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              spacing={1.5}
              useFlexGap
              sx={{ alignItems: { xs: 'flex-start', sm: 'center' }, flexWrap: 'wrap' }}
            >
              <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                <Typography variant="body2" color="text.secondary">
                  {t('status.proctorStorageHint')}
                </Typography>
                <Typography variant="h6" sx={{ mt: 0.5 }}>
                  {formatBytes(q.data.bytes)}
                </Typography>
                <Typography variant="body2" color="text.secondary">
                  {t('proctor.snapshots')}: {q.data.snapshots} · {t('proctor.videos')}: {q.data.videos}
                </Typography>
              </Box>
              <Button
                color="error"
                variant="outlined"
                startIcon={<DeleteSweepIcon />}
                disabled={q.data.snapshots + q.data.videos === 0 || clear.isPending}
                onClick={() => window.confirm(t('proctor.clearAllGlobalConfirm')) && clear.mutate()}
              >
                {t('proctor.clearAll')}
              </Button>
            </Stack>
            {q.data.users.length === 0 ? (
              <Alert severity="info" sx={{ mt: 2 }}>
                {t('proctor.noSnapshots')}
              </Alert>
            ) : (
              <TableContainer sx={{ mt: 2 }}>
                <Table size="small">
                  <TableHead>
                    <TableRow>
                      <TableCell>{t('proctor.participant')}</TableCell>
                      <TableCell>{t('proctor.group')}</TableCell>
                      <TableCell align="right">{t('proctor.snapshots')}</TableCell>
                      <TableCell align="right">{t('proctor.videos')}</TableCell>
                      <TableCell align="right">{t('proctor.size')}</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {q.data.users.map((u) => (
                      <TableRow key={u.userId}>
                        <TableCell>{u.userName}</TableCell>
                        <TableCell>{u.group}</TableCell>
                        <TableCell align="right">{u.snapshots}</TableCell>
                        <TableCell align="right">{u.videos}</TableCell>
                        <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                          {formatBytes(u.bytes)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>
            )}
          </>
        )}
      </Paper>
    </Box>
  )
}
