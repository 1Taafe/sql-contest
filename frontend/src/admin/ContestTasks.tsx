import { useState } from 'react'
import { Link as RouterLink, useParams } from 'react-router-dom'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, MenuItem, Paper, Stack,
  Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import PlayArrowIcon from '@mui/icons-material/PlayArrow'
import VisibilityIcon from '@mui/icons-material/Visibility'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ContestDetail, type Dbms, type RunOutcome, type SchemaInfo, type Task } from '../api'
import { errorText, useFormat, useNotify } from '../util'
import { Loading } from '../App'
import SqlEditor from '../components/SqlEditor'
import ResultTable from '../components/ResultTable'
import { ContestDialog } from './Contests'

/** Editor of the reference query for one DBMS with a trial run. */
function SolutionEditor({ dbms, schemaId, value, onChange }: { dbms: Dbms; schemaId: number; value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation()
  const { fail } = useNotify()
  const [out, setOut] = useState<RunOutcome | null>(null)
  const run = useMutation({
    mutationFn: () => api<RunOutcome>('POST', `/admin/schemas/${schemaId}/query`, { dbms, answer: value }),
    onSuccess: setOut,
    onError: fail,
  })
  return (
    <Stack spacing={1}>
      <Stack direction="row" sx={{ alignItems: 'center' }}>
        <Typography variant="subtitle2" sx={{ flexGrow: 1 }}>
          {t('admin.solutionFor', { dbms: t(`dbms.${dbms}`) })}
        </Typography>
        <Button size="small" startIcon={<PlayArrowIcon />} disabled={!value.trim() || run.isPending} onClick={() => run.mutate()}>
          {t('admin.checkSolution')}
        </Button>
      </Stack>
      <SqlEditor value={value} onChange={onChange} dialect={dbms} minHeight={110} maxHeight={300} onRun={() => value.trim() && run.mutate()} />
      {out?.errorCode && <Alert severity="error">{t(`errors.${out.errorCode}`, { defaultValue: out.errorCode })}</Alert>}
      {out?.dbError && (
        <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 13 }}>
          {out.dbError}
        </Alert>
      )}
      {out?.result && <ResultTable result={out.result} maxHeight={240} />}
    </Stack>
  )
}

function TaskDialog({ contestId, task, schema, onClose }: { contestId: number; task: Task | null; schema?: SchemaInfo; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { fail } = useNotify()
  const [title, setTitle] = useState(task?.title ?? '')
  const [statement, setStatement] = useState(task?.statement ?? '')
  const [points, setPoints] = useState(String(task?.points ?? 10))
  const [position, setPosition] = useState(task ? String(task.position) : '')
  const [kind, setKind] = useState<Task['kind']>(task?.kind ?? (schema ? 'sql' : 'text'))
  const [orderMatters, setOrderMatters] = useState(task?.orderMatters ?? false)
  const [solutions, setSolutions] = useState<Partial<Record<Dbms, string>>>(task?.solutions ?? {})

  const save = useMutation({
    mutationFn: () =>
      api(task ? 'PUT' : 'POST', task ? `/admin/tasks/${task.id}` : `/admin/contests/${contestId}/tasks`, {
        title,
        statement,
        points: Number(points),
        position: position.trim() ? Number(position) : null,
        kind,
        orderMatters,
        solutions,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['contest', String(contestId)] })
      onClose()
    },
    onError: fail,
  })
  const pts = Number(points)
  const valid = title.trim() !== '' && points.trim() !== '' && Number.isInteger(pts) && pts >= 0
  const hasSolution = Object.values(solutions).some((s) => s?.trim())

  return (
    <Dialog open onClose={onClose} maxWidth="lg" fullWidth>
      <DialogTitle>{t(task ? 'admin.editTask' : 'admin.createTask')}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField label={t('common.name')} value={title} onChange={(e) => setTitle(e.target.value)} required autoFocus sx={{ flexGrow: 1 }} />
            <TextField label={t('admin.points')} type="number" value={points} onChange={(e) => setPoints(e.target.value)} sx={{ width: 120 }} slotProps={{ htmlInput: { min: 0 } }} />
            <TextField label={t('admin.position')} type="number" value={position} onChange={(e) => setPosition(e.target.value)} sx={{ width: 120 }} placeholder={t('admin.positionAuto')} />
          </Stack>
          <TextField label={t('admin.statement')} value={statement} onChange={(e) => setStatement(e.target.value)} multiline minRows={4} maxRows={14} />
          <TextField select label={t('admin.kind')} value={kind} onChange={(e) => setKind(e.target.value as Task['kind'])} sx={{ maxWidth: 420 }}>
            <MenuItem value="sql" disabled={!schema}>
              {t('task.kind.sql')}
            </MenuItem>
            <MenuItem value="text">{t('task.kind.text')}</MenuItem>
          </TextField>
          {kind === 'text' && <Alert severity="info">{t('admin.textTaskHint')}</Alert>}
          {kind === 'sql' && schema && (
            <>
              <FormControlLabel
                control={<Switch checked={orderMatters} onChange={(e) => setOrderMatters(e.target.checked)} />}
                label={t('admin.orderMatters')}
              />
              <Typography variant="body2" color="text.secondary">
                {t('admin.solutionsHint')}
              </Typography>
              {schema.dbms.length === 0 && <Alert severity="warning">{t('task.noDbms')}</Alert>}
              {schema.dbms.map((d) => (
                <SolutionEditor key={d} dbms={d} schemaId={schema.id} value={solutions[d] ?? ''} onChange={(v) => setSolutions((prev) => ({ ...prev, [d]: v }))} />
              ))}
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="contained" disabled={save.isPending || !valid || (kind === 'sql' && !hasSolution)} onClick={() => save.mutate()}>
          {t('common.save')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default function ContestTasks() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { id = '' } = useParams()
  const qc = useQueryClient()
  const { fail } = useNotify()
  const [editing, setEditing] = useState<Task | null | undefined>(undefined) // undefined: closed, null: new
  const [editContest, setEditContest] = useState(false)
  const q = useQuery({ queryKey: ['contest', id], queryFn: () => get<ContestDetail>(`/contests/${id}`) })
  const remove = useMutation({
    mutationFn: (taskId: number) => api('DELETE', `/admin/tasks/${taskId}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['contest', id] }),
    onError: fail,
  })

  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { contest, schema, tasks = [] } = q.data
  const total = tasks.reduce((sum, task) => sum + task.points, 0)

  return (
    <Stack spacing={2}>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={1} sx={{ alignItems: { md: 'center' } }}>
        <Box sx={{ flexGrow: 1 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Typography variant="h4">{contest.title}</Typography>
            {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
          </Stack>
          <Typography color="text.secondary">
            {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
            {schema ? ` · ${t('schema.title', { name: schema.name })}` : ` · ${t('admin.withoutSchema')}`}
          </Typography>
        </Box>
        <Button component={RouterLink} to={`/contests/${contest.id}`} startIcon={<VisibilityIcon />}>
          {t('admin.openContest')}
        </Button>
        <Button variant="outlined" startIcon={<EditIcon />} onClick={() => setEditContest(true)}>
          {t('admin.editContest')}
        </Button>
        <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing(null)}>
          {t('admin.createTask')}
        </Button>
      </Stack>
      {!contest.isPublished && <Alert severity="info">{t('admin.draftHint')}</Alert>}
      <TableContainer component={Paper} variant="outlined">
        <Table>
          <TableHead>
            <TableRow>
              <TableCell sx={{ width: '1%' }}>№</TableCell>
              <TableCell>{t('common.name')}</TableCell>
              <TableCell>{t('admin.kind')}</TableCell>
              <TableCell align="right">{t('admin.points')}</TableCell>
              <TableCell />
            </TableRow>
          </TableHead>
          <TableBody>
            {tasks.map((task) => (
              <TableRow key={task.id} hover>
                <TableCell>{task.position}</TableCell>
                <TableCell>
                  {task.title}
                  <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 720, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {task.statement}
                  </Typography>
                </TableCell>
                <TableCell>
                  {t(`task.kind.${task.kind}`)}
                  {task.kind === 'sql' && (
                    <Typography variant="body2" color="text.secondary">
                      {Object.keys(task.solutions ?? {})
                        .map((d) => t(`dbms.${d}`))
                        .join(', ')}
                    </Typography>
                  )}
                </TableCell>
                <TableCell align="right">{task.points}</TableCell>
                <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                  <Tooltip title={t('common.edit')}>
                    <IconButton onClick={() => setEditing(task)}>
                      <EditIcon />
                    </IconButton>
                  </Tooltip>
                  <Tooltip title={t('common.delete')}>
                    <IconButton onClick={() => window.confirm(t('admin.deleteTaskConfirm', { name: task.title })) && remove.mutate(task.id)}>
                      <DeleteIcon />
                    </IconButton>
                  </Tooltip>
                </TableCell>
              </TableRow>
            ))}
            {tasks.length === 0 ? (
              <TableRow>
                <TableCell colSpan={5} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                  {t('task.none')}
                </TableCell>
              </TableRow>
            ) : (
              <TableRow>
                <TableCell colSpan={3} align="right" sx={{ fontWeight: 600 }}>
                  {t('lb.total')}
                </TableCell>
                <TableCell align="right" sx={{ fontWeight: 600 }}>
                  {total}
                </TableCell>
                <TableCell />
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      {editing !== undefined && <TaskDialog contestId={contest.id} task={editing} schema={schema} onClose={() => setEditing(undefined)} />}
      {editContest && <ContestDialog contest={contest} onClose={() => setEditContest(false)} />}
    </Stack>
  )
}
