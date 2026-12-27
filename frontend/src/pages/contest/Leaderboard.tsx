import { useState } from 'react'
import {
  Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Paper, Stack,
  Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import DescriptionIcon from '@mui/icons-material/Description'
import DownloadIcon from '@mui/icons-material/Download'
import PictureAsPdfIcon from '@mui/icons-material/PictureAsPdf'
import RestartAltIcon from '@mui/icons-material/RestartAlt'
import TableChartIcon from '@mui/icons-material/TableChart'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type LeaderboardData } from '../../api'
import { errorText, useMe, useNotify } from '../../util'
import { Loading } from '../../App'

const formats = [
  ['xlsx', <TableChartIcon fontSize="small" />],
  ['docx', <DescriptionIcon fontSize="small" />],
  ['pdf', <PictureAsPdfIcon fontSize="small" />],
] as const
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone

interface Props {
  contestId: number
  /** The contest is running: refresh often. */
  live: boolean
  /** Staff can download the table as a file. */
  canExport?: boolean
  /** Staff can open the submissions behind a cell. */
  onCellClick?: (userId: number, taskId: number) => void
}

export default function Leaderboard({ contestId, live, canExport, onCellClick }: Props) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [menu, setMenu] = useState<HTMLElement | null>(null)
  const [resetTarget, setResetTarget] = useState<{ userId: number; name: string } | null>(null)
  const [resetMessage, setResetMessage] = useState('')
  const { user, isStaff } = useMe()
  const reset = useMutation({
    mutationFn: () =>
      api<{ ok: boolean }>('POST', `/contests/${contestId}/results/${resetTarget!.userId}/reset`, {
        message: resetMessage.trim(),
      }),
    onSuccess: () => {
      notify(t('sub.resetDone', { name: resetTarget?.name ?? '' }))
      setResetTarget(null)
      setResetMessage('')
      void qc.invalidateQueries({ queryKey: ['leaderboard', contestId] })
      void qc.invalidateQueries({ queryKey: ['submissions', contestId] })
      void qc.invalidateQueries({ queryKey: ['contest', String(contestId)] })
    },
    onError: fail,
  })
  const q = useQuery({
    queryKey: ['leaderboard', contestId],
    queryFn: () => get<LeaderboardData>(`/contests/${contestId}/leaderboard`),
    refetchInterval: live ? 10_000 : 60_000,
  })
  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { tasks, rows, variantsEnabled, restricted, aggregated, summary } = q.data
  if (aggregated) {
    return (
      <Alert severity="info">
        {t('lb.aggregated', { participants: summary?.participants ?? 0, tasks: summary?.tasks ?? 0 })}
      </Alert>
    )
  }
  if (rows.length === 0) return <Alert severity="info">{t('lb.empty')}</Alert>
  const max = tasks.reduce((sum, task) => sum + (task.points ?? 0), 0)

  return (
    <Box>
      {restricted && (
        <Alert severity="info" sx={{ mb: 1 }}>
          {t('lb.restricted')}
        </Alert>
      )}
      {canExport && (
        <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 1 }}>
          <Button size="small" variant="outlined" startIcon={<DownloadIcon />} onClick={(e) => setMenu(e.currentTarget)}>
            {t('lb.export')}
          </Button>
          <Menu disableScrollLock anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
            {formats.map(([format, icon]) => (
              <MenuItem
                key={format}
                component="a"
                href={`/api/contests/${contestId}/leaderboard/export?format=${format}&tz=${encodeURIComponent(timeZone)}`}
                download
                onClick={() => setMenu(null)}
              >
                <ListItemIcon>{icon}</ListItemIcon>
                <ListItemText>{t(`lb.export${format[0].toUpperCase()}${format.slice(1)}`)}</ListItemText>
              </MenuItem>
            ))}
          </Menu>
        </Box>
      )}
      <TableContainer component={Paper} variant="outlined" sx={{ maxHeight: 'calc(100vh - 260px)', borderRadius: 1.25 }}>
        <Table
          size="small"
          stickyHeader
          sx={{
            '& td, & th': { fontVariantNumeric: 'tabular-nums' },
            '& th': { fontWeight: 600, color: 'text.secondary' },
          }}
        >
          <TableHead>
            <TableRow>
              <TableCell align="right" sx={{ width: '1%' }}>
                {t('lb.place')}
              </TableCell>
              <TableCell>{t('lb.participant')}</TableCell>
              {!restricted && <TableCell>{t('lb.group')}</TableCell>}
              {!restricted && <TableCell align="center">{t('lb.course')}</TableCell>}
              {variantsEnabled && <TableCell>{t('variants.variant')}</TableCell>}
              {!variantsEnabled &&
                tasks.map((task) => (
                  <Tooltip key={task.id} title={task.title ? `${task.title} — ${t('task.points', { count: task.points ?? 0 })}` : ''}>
                    <TableCell align="center" sx={{ whiteSpace: 'nowrap' }}>
                      №{task.position}
                      {task.points ? (
                        <Typography variant="caption" color="text.secondary" component="div">
                          {task.points}
                        </Typography>
                      ) : null}
                    </TableCell>
                  </Tooltip>
                ))}
              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                {t('lb.total')}
                {!variantsEnabled && !restricted && (
                  <Typography variant="caption" color="text.secondary" component="div">
                    {max}
                  </Typography>
                )}
              </TableCell>
              {isStaff && <TableCell />}
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.userId} hover selected={row.userId === user?.id}>
                <TableCell align="right">
                  {row.place <= 3 ? (
                    <Box
                      component="span"
                      sx={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        width: 24,
                        height: 24,
                        borderRadius: '50%',
                        fontSize: 12.5,
                        fontWeight: 700,
                        color: row.place === 1 ? 'warning.main' : row.place === 2 ? 'text.primary' : 'secondary.main',
                        bgcolor: 'action.hover',
                        border: 1,
                        borderColor: 'divider',
                      }}
                    >
                      {row.place}
                    </Box>
                  ) : (
                    <Box component="span" sx={{ color: 'text.secondary' }}>
                      {row.place}
                    </Box>
                  )}
                </TableCell>
                <TableCell sx={{ fontWeight: row.userId === user?.id ? 600 : undefined }}>
                  {row.name || (restricted ? t('lb.hiddenParticipant') : '')}
                </TableCell>
                {!restricted && <TableCell>{row.group ?? ''}</TableCell>}
                {!restricted && <TableCell align="center">{row.course ?? ''}</TableCell>}
                {variantsEnabled && <TableCell sx={{ whiteSpace: 'nowrap' }}>{row.variant || '—'}</TableCell>}
                {!variantsEnabled &&
                  tasks.map((task) => {
                    const cell = row.cells[task.id]
                    const full = !!cell && !restricted && (task.points ?? 0) > 0 && cell.score >= (task.points ?? 0)
                    const title = cell?.pending ? t('lb.pending') : cell?.manual ? t('lb.manual') : ''
                    return (
                      <TableCell
                        key={task.id}
                        align="center"
                        onClick={onCellClick && cell ? () => onCellClick(row.userId, task.id) : undefined}
                        sx={{
                          cursor: onCellClick && cell ? 'pointer' : undefined,
                          color: !cell ? 'text.disabled' : full ? 'success.main' : cell.score > 0 ? 'warning.main' : 'text.secondary',
                          fontWeight: full ? 600 : undefined,
                        }}
                      >
                        <Tooltip title={title}>
                          <span>{!cell ? '—' : cell.pending ? '?' : cell.score + (cell.manual ? '*' : '')}</span>
                        </Tooltip>
                      </TableCell>
                    )
                  })}
                <TableCell align="right" sx={{ fontWeight: 600 }}>
                  <Tooltip title={row.variantTotal ? t('lb.outOf', { max: row.variantTotal }) : ''}>
                    <span>{row.total}</span>
                  </Tooltip>
                </TableCell>
                {isStaff && (
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title={t('sub.reset')}>
                      <IconButton
                        size="small"
                        color="error"
                        aria-label={t('sub.reset')}
                        onClick={() => {
                          setResetMessage('')
                          setResetTarget({ userId: row.userId, name: row.name ?? '' })
                        }}
                      >
                        <RestartAltIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                )}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      <Typography variant="caption" color="text.secondary">
        {t('lb.legend')}
      </Typography>
      <Dialog open={!!resetTarget} onClose={reset.isPending ? undefined : () => setResetTarget(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('sub.resetTitle', { name: resetTarget?.name ?? '' })}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Alert severity="warning">{t('sub.resetWarning')}</Alert>
            <TextField
              autoFocus
              required
              multiline
              minRows={3}
              maxRows={8}
              label={t('sub.resetMessage')}
              value={resetMessage}
              onChange={(e) => setResetMessage(e.target.value)}
              helperText={t('sub.resetMessageHint')}
              slotProps={{ htmlInput: { maxLength: 1000 } }}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setResetTarget(null)} disabled={reset.isPending}>
            {t('common.cancel')}
          </Button>
          <Button color="error" variant="contained" disabled={reset.isPending || resetMessage.trim() === ''} onClick={() => reset.mutate()}>
            {t('sub.resetConfirm')}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  )
}
