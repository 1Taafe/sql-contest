import { useState } from 'react'
import {
  Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Paper, Stack,
  Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography, useMediaQuery,
} from '@mui/material'
import DescriptionIcon from '@mui/icons-material/Description'
import DownloadIcon from '@mui/icons-material/Download'
import PictureAsPdfIcon from '@mui/icons-material/PictureAsPdf'
import RestartAltIcon from '@mui/icons-material/RestartAlt'
import TableChartIcon from '@mui/icons-material/TableChart'
import { useTheme, type SxProps, type Theme } from '@mui/material/styles'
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

interface ColumnLayout {
  place: number
  participant: number
  group: number
  course: number
  total: number
  reset: number
  pad: number
  /** On narrow screens only place/name (left) and total/reset (right) stay frozen. */
  freezeGroupCourse: boolean
}

const paperSurface = 'linear-gradient(var(--mui-palette-background-paper), var(--mui-palette-background-paper))'
const stickySurface = {
  position: 'sticky' as const,
  zIndex: 1,
  boxSizing: 'border-box' as const,
  backgroundColor: 'var(--mui-palette-background-default)',
  backgroundImage: paperSurface,
  '.MuiTableRow-root:hover &': {
    backgroundImage: `linear-gradient(var(--mui-palette-action-hover), var(--mui-palette-action-hover)), ${paperSurface}`,
  },
  '.MuiTableRow-root.Mui-selected &': {
    backgroundImage: `linear-gradient(var(--mui-palette-action-selected), var(--mui-palette-action-selected)), ${paperSurface}`,
  },
}

/** A cell frozen on the left or right edge while the task columns scroll. */
function stickyCell({ left, right, header, divider, pad }: {
  left?: number
  right?: number
  header?: boolean
  divider?: 'left' | 'right'
  pad?: number
}): SxProps<Theme> {
  return {
    ...stickySurface,
    ...(left !== undefined ? { left } : {}),
    ...(right !== undefined ? { right } : {}),
    ...(header ? { zIndex: 3 } : {}),
    ...(divider === 'right' ? { boxShadow: '1px 0 0 var(--mui-palette-divider)' } : {}),
    ...(divider === 'left' ? { boxShadow: '-1px 0 0 var(--mui-palette-divider)' } : {}),
    ...(pad !== undefined ? { paddingLeft: `${pad}px`, paddingRight: `${pad}px` } : {}),
  }
}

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
  const theme = useTheme()
  const narrow = useMediaQuery(theme.breakpoints.down(480))
  const phone = useMediaQuery(theme.breakpoints.down('sm'))
  const tablet = useMediaQuery(theme.breakpoints.down('md'))
  const layout: ColumnLayout = narrow
    ? { place: 54, participant: 105, group: 70, course: 62, total: 50, reset: 36, pad: 4, freezeGroupCourse: false }
    : phone
      ? { place: 62, participant: 150, group: 80, course: 68, total: 58, reset: 42, pad: 6, freezeGroupCourse: false }
      : tablet
        ? { place: 68, participant: 220, group: 88, course: 76, total: 88, reset: 52, pad: 8, freezeGroupCourse: false }
        : { place: 76, participant: 270, group: 90, course: 76, total: 96, reset: 58, pad: 8, freezeGroupCourse: true }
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
  const groupLeft = layout.place + layout.participant
  const courseLeft = groupLeft + layout.group
  const totalRight = isStaff ? layout.reset : 0
  const freezeGroups = layout.freezeGroupCourse && !restricted
  const leftDivider = restricted || !layout.freezeGroupCourse ? 'right' as const : undefined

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
      <TableContainer
        component={Paper}
        variant="outlined"
        sx={{
          maxHeight: 'calc(100vh - 260px)',
          borderRadius: 1.25,
          ...(phone ? { mx: { xs: -2, sm: 0 }, width: { xs: 'calc(100% + 32px)', sm: '100%' } } : {}),
        }}
      >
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
              <TableCell
                align="center"
                sx={{ ...stickyCell({ left: 0, header: true, pad: layout.pad }), width: layout.place, minWidth: layout.place, maxWidth: layout.place }}
              >
                {t('lb.place')}
              </TableCell>
              <TableCell
                sx={{
                  ...stickyCell({ left: layout.place, header: true, divider: leftDivider, pad: layout.pad }),
                  width: layout.participant, minWidth: layout.participant, maxWidth: layout.participant, whiteSpace: 'nowrap',
                }}
              >
                {t('lb.participant')}
              </TableCell>
              {!restricted && (
                <>
                  <TableCell
                    align="center"
                    sx={{ ...(freezeGroups ? stickyCell({ left: groupLeft, header: true, pad: layout.pad }) : { whiteSpace: 'nowrap' }), width: layout.group, minWidth: layout.group, maxWidth: layout.group }}
                  >
                    {t('lb.group')}
                  </TableCell>
                  <TableCell
                    align="center"
                    sx={{
                      ...(freezeGroups ? stickyCell({ left: courseLeft, header: true, divider: 'right', pad: layout.pad }) : { whiteSpace: 'nowrap' }),
                      width: layout.course, minWidth: layout.course, maxWidth: layout.course,
                    }}
                  >
                    {t('lb.course')}
                  </TableCell>
                </>
              )}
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
              <TableCell
                align="right"
                sx={{
                  ...stickyCell({ right: totalRight, header: true, divider: 'left', pad: layout.pad }),
                  width: layout.total, minWidth: layout.total, maxWidth: layout.total, whiteSpace: 'nowrap',
                }}
              >
                {t('lb.total')}
                {!variantsEnabled && !restricted && (
                  <Typography variant="caption" color="text.secondary" component="div">
                    {max}
                  </Typography>
                )}
              </TableCell>
              {isStaff && (
                <TableCell
                  sx={{ ...stickyCell({ right: 0, header: true, pad: layout.pad }), width: layout.reset, minWidth: layout.reset, maxWidth: layout.reset }}
                />
              )}
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.userId} hover selected={row.userId === user?.id}>
                <TableCell
                  align="center"
                  sx={{ ...stickyCell({ left: 0, pad: layout.pad }), width: layout.place, minWidth: layout.place, maxWidth: layout.place }}
                >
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
                <TableCell
                  sx={{
                    ...stickyCell({ left: layout.place, divider: leftDivider, pad: layout.pad }),
                    width: layout.participant, minWidth: layout.participant, maxWidth: layout.participant,
                    whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis',
                    fontWeight: row.userId === user?.id ? 600 : undefined,
                  }}
                  title={row.name || undefined}
                >
                  {row.name || (restricted ? t('lb.hiddenParticipant') : '')}
                </TableCell>
                {!restricted && (
                  <>
                    <TableCell
                      align="center"
                      sx={{ ...(freezeGroups ? stickyCell({ left: groupLeft, pad: layout.pad }) : { whiteSpace: 'nowrap' }), width: layout.group, minWidth: layout.group, maxWidth: layout.group }}
                    >
                      {row.group ?? ''}
                    </TableCell>
                    <TableCell
                      align="center"
                      sx={{
                        ...(freezeGroups ? stickyCell({ left: courseLeft, divider: 'right', pad: layout.pad }) : { whiteSpace: 'nowrap' }),
                        width: layout.course, minWidth: layout.course, maxWidth: layout.course,
                      }}
                    >
                      {row.course ?? ''}
                    </TableCell>
                  </>
                )}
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
                <TableCell
                  align="right"
                  sx={{
                    ...stickyCell({ right: totalRight, divider: 'left', pad: layout.pad }),
                    width: layout.total, minWidth: layout.total, maxWidth: layout.total, fontWeight: 600,
                  }}
                >
                  <Tooltip title={row.variantTotal ? t('lb.outOf', { max: row.variantTotal }) : ''}>
                    <span>{row.total}</span>
                  </Tooltip>
                </TableCell>
                {isStaff && (
                  <TableCell
                    align="right"
                    sx={{ ...stickyCell({ right: 0, pad: layout.pad }), width: layout.reset, minWidth: layout.reset, maxWidth: layout.reset, whiteSpace: 'nowrap' }}
                  >
                    <Tooltip title={t('sub.reset')}>
                      <IconButton
                        size="small"
                        color="error"
                        sx={{ p: 0.5 }}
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
