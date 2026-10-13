import { Alert, Box, Paper, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type LeaderboardData } from '../../api'
import { errorText, useMe } from '../../util'
import { Loading } from '../../App'

interface Props {
  contestId: number
  /** The contest is running: refresh often. */
  live: boolean
  /** Staff can open the submissions behind a cell. */
  onCellClick?: (userId: number, taskId: number) => void
}

export default function Leaderboard({ contestId, live, onCellClick }: Props) {
  const { t } = useTranslation()
  const { user } = useMe()
  const q = useQuery({
    queryKey: ['leaderboard', contestId],
    queryFn: () => get<LeaderboardData>(`/contests/${contestId}/leaderboard`),
    refetchInterval: live ? 10_000 : 60_000,
  })
  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { tasks, rows } = q.data
  if (rows.length === 0) return <Alert severity="info">{t('lb.empty')}</Alert>
  const max = tasks.reduce((sum, task) => sum + task.points, 0)

  return (
    <Box>
      <TableContainer component={Paper} variant="outlined" sx={{ maxHeight: 'calc(100vh - 260px)' }}>
        <Table size="small" stickyHeader>
          <TableHead>
            <TableRow>
              <TableCell align="right" sx={{ width: '1%' }}>
                {t('lb.place')}
              </TableCell>
              <TableCell>{t('lb.participant')}</TableCell>
              <TableCell>{t('lb.group')}</TableCell>
              <TableCell align="center">{t('lb.course')}</TableCell>
              {tasks.map((task) => (
                <Tooltip key={task.id} title={`${task.title} — ${t('task.points', { count: task.points })}`}>
                  <TableCell align="center" sx={{ whiteSpace: 'nowrap' }}>
                    №{task.position}
                    <Typography variant="caption" color="text.secondary" component="div">
                      {task.points}
                    </Typography>
                  </TableCell>
                </Tooltip>
              ))}
              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                {t('lb.total')}
                <Typography variant="caption" color="text.secondary" component="div">
                  {max}
                </Typography>
              </TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.userId} hover selected={row.userId === user?.id}>
                <TableCell align="right">{row.place}</TableCell>
                <TableCell sx={{ fontWeight: row.userId === user?.id ? 600 : undefined }}>{row.name}</TableCell>
                <TableCell>{row.group}</TableCell>
                <TableCell align="center">{row.course ?? ''}</TableCell>
                {tasks.map((task) => {
                  const cell = row.cells[task.id]
                  const full = cell && task.points > 0 && cell.score >= task.points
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
                  {row.total}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      <Typography variant="caption" color="text.secondary">
        {t('lb.legend')}
      </Typography>
    </Box>
  )
}
