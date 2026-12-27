import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  Alert, Box, Button, Chip, Dialog, DialogContent, DialogTitle, IconButton, MenuItem, Paper, Stack, Table, TableBody, TableCell,
  TableContainer, TableHead, TablePagination, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ScriptOutcome, type SubmissionDetail, type SubmissionRow, type SubmissionStatus, type Task } from '../../api'
import { errorText, useFormat, useNotify } from '../../util'
import { Loading } from '../../App'
import SqlEditor from '../../components/SqlEditor'
import ResultTable from '../../components/ResultTable'
import ScriptOutput, { CheckComparison } from '../../components/ScriptOutput'

const statusColors = { accepted: 'success', wrong: 'warning', error: 'error', pending: 'info' } as const

export function StatusChip({ status }: { status: SubmissionStatus }) {
  const { t } = useTranslation()
  return <Chip size="small" color={statusColors[status]} label={t(`status.${status}`)} />
}

/** Marks a submission whose editing behaviour looks suspicious. */
export function SuspicionMark({ flags }: { flags?: string[] }) {
  const { t } = useTranslation()
  if (!flags?.length) return null
  return (
    <Tooltip
      title={
        <Stack sx={{ gap: 0.5 }}>
          <Typography variant="subtitle2">{t('sub.suspicion.suspicious')}</Typography>
          {flags.map((f) => (
            <Typography key={f} variant="caption">
              • {t(`sub.suspicion.flags.${f}`, { defaultValue: f })}
            </Typography>
          ))}
          <Typography variant="caption" color="text.secondary" sx={{ mt: 0.5 }}>
            {t('sub.suspicion.disclaimer')}
          </Typography>
        </Stack>
      }
    >
      <WarningAmberIcon color="warning" fontSize="small" sx={{ verticalAlign: 'middle', ml: 0.5 }} />
    </Tooltip>
  )
}

function fmtMs(ms: number): string {
  if (ms < 1000) return `${ms} мс`
  if (ms < 60_000) return `${Math.round(ms / 100) / 10} с`
  const min = Math.floor(ms / 60_000)
  return `${min} мин ${Math.round((ms % 60_000) / 1000)} с`
}

/** How the query got into the editor: a hint for the jury, not a verdict. */
function TelemetryPanel({ detail }: { detail: SubmissionDetail }) {
  const { t } = useTranslation()
  const tel = detail.telemetry
  const flags = detail.submission.suspicion?.flags ?? []
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: flags.length ? 1 : 0 }}>
        {flags.length > 0 && <WarningAmberIcon color="warning" fontSize="small" />}
        <Typography variant="subtitle2">{t('sub.suspicion.title')}</Typography>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ mb: flags.length ? 1 : 0.75 }}>
        {t('sub.suspicion.disclaimer')}
      </Typography>
      {flags.length > 0 && (
        <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap', rowGap: 1, mb: tel ? 1.5 : 0 }}>
          {flags.map((f) => (
            <Chip key={f} size="small" color="warning" variant="outlined" label={t(`sub.suspicion.flags.${f}`, { defaultValue: f })} />
          ))}
        </Stack>
      )}
      {tel ? (
        <Stack spacing={0.5}>
          <Typography variant="body2" color="text.secondary">
            {t('sub.suspicion.typed', { chars: tel.typedChars })} · {t('sub.suspicion.pasted', { chars: tel.pastedChars, count: tel.pasteCount, max: tel.maxPaste })}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {tel.firstInputMs !== null ? t('sub.suspicion.firstInput', { time: fmtMs(tel.firstInputMs) }) + ' · ' : ''}
            {t('sub.suspicion.active', { time: fmtMs(tel.activeMs) })}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {t('sub.suspicion.away', { count: tel.switches, time: fmtMs(tel.hiddenMs) })}
          </Typography>
        </Stack>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {t('sub.suspicion.noData')}
        </Typography>
      )}
    </Paper>
  )
}

/** Sets the participant's score for the task by hand, or returns to the automatic one. */
function GradeForm({ contestId, detail, onDone }: { contestId: number; detail: SubmissionDetail; onDone: () => void }) {
  const { t } = useTranslation()
  const { notify, fail } = useNotify()
  const { submission: sub, grade, task } = detail
  const [score, setScore] = useState(String(grade.manualScore ?? grade.autoScore))
  const [comment, setComment] = useState(grade.comment)
  const save = useMutation({
    mutationFn: (value: number | null) => api('PUT', `/contests/${contestId}/results/${sub.userId}/${sub.taskId}`, { score: value, comment }),
    onSuccess: () => {
      notify(t('sub.gradeSaved'))
      onDone()
    },
    onError: fail,
  })
  const value = Number(score)
  const valid = score.trim() !== '' && Number.isInteger(value) && value >= 0
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Typography variant="subtitle1" sx={{ mb: 0.5 }}>
        {t('sub.grade')}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        {grade.manualScore === null
          ? t('sub.gradeAuto', { score: grade.autoScore, max: task.points })
          : t('sub.gradeManual', { score: grade.manualScore, auto: grade.autoScore, max: task.points })}
      </Typography>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ alignItems: { sm: 'flex-start' } }}>
        <TextField
          size="small"
          type="number"
          label={t('sub.score')}
          value={score}
          onChange={(e) => setScore(e.target.value)}
          error={!valid}
          sx={{ width: 140 }}
          slotProps={{ htmlInput: { min: 0, max: task.points } }}
        />
        <TextField size="small" label={t('sub.comment')} value={comment} onChange={(e) => setComment(e.target.value)} sx={{ flexGrow: 1 }} multiline maxRows={4} />
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', rowGap: 1 }}>
          <Button variant="contained" disabled={!valid || save.isPending} onClick={() => save.mutate(value)}>
            {t('common.save')}
          </Button>
          {grade.manualScore !== null && (
            <Button disabled={save.isPending} onClick={() => save.mutate(null)}>
              {t('sub.resetGrade')}
            </Button>
          )}
        </Stack>
      </Stack>
    </Paper>
  )
}

/** A script submission: the script next to the reference, what it did and how the check went. */
function ScriptSubmission({ d }: { d: SubmissionDetail }) {
  const { t } = useTranslation()
  const run = d.result && 'outputs' in d.result ? (d.result as ScriptOutcome) : null
  const ref = d.reference
  const twoColumns = { display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) minmax(0, 1fr)' } }
  return (
    <Stack spacing={2}>
      <Box sx={twoColumns}>
        <Stack spacing={1}>
          <Typography variant="subtitle1">{t('sub.participantScript')}</Typography>
          <SqlEditor value={d.answer} readOnly dialect={d.submission.dbms || undefined} minHeight={80} maxHeight={360} />
        </Stack>
        <Stack spacing={1}>
          <Typography variant="subtitle1">
            {t('sub.referenceScript')}
            {ref?.sql && ` (${t(`dbms.${ref.dbms}`)})`}
          </Typography>
          {ref?.sql ? (
            <SqlEditor value={ref.sql} readOnly dialect={ref.dbms} minHeight={80} maxHeight={360} />
          ) : (
            <Typography variant="body2" color="text.secondary">
              {t('sub.noReference')}
            </Typography>
          )}
          {ref?.check && (
            <>
              <Typography variant="subtitle2">{t('sub.checkScript')}</Typography>
              <SqlEditor value={ref.check} readOnly dialect={ref.dbms} minHeight={40} maxHeight={240} />
            </>
          )}
        </Stack>
      </Box>
      {d.submission.status === 'wrong' && d.error && <Alert severity="warning">{t(`sub.reason.${d.error}`, { defaultValue: d.error })}</Alert>}
      {d.submission.status === 'error' && <Alert severity="error">{t('task.scriptFailed')}</Alert>}
      {d.task.manual && <Alert severity="info">{t('sub.manualScript')}</Alert>}
      {run && (
        <Stack spacing={1}>
          <Typography variant="subtitle1">{t('sub.scriptOutput')}</Typography>
          <ScriptOutput out={run} />
        </Stack>
      )}
      {!d.task.manual && ((run?.check?.length ?? 0) > 0 || (ref?.results?.length ?? 0) > 0) && (
        <Stack spacing={1}>
          <Typography variant="subtitle1">{t('sub.checkResults')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {t(d.task.orderMatters ? 'task.orderMatters' : 'task.orderIgnored', { context: 'script' })}
          </Typography>
          <CheckComparison got={run?.check} expected={ref?.results} />
        </Stack>
      )}
    </Stack>
  )
}

/** A choice task submission: all options with what the participant picked and what is correct. */
function ChoiceSubmission({ d }: { d: SubmissionDetail }) {
  const { t } = useTranslation()
  const options = d.task.options ?? []
  let selected: number[] = []
  try {
    const parsed: unknown = JSON.parse(d.answer)
    if (Array.isArray(parsed)) selected = parsed.filter((n): n is number => Number.isInteger(n))
  } catch {
    // An older or malformed answer is shown as no selection.
  }
  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Typography variant="subtitle2" color="text.secondary">
        {t('sub.answer')}
      </Typography>
      <Stack spacing={1} sx={{ mt: 1 }}>
        {options.map((o, i) => {
          const chosen = selected.includes(i)
          const correct = !!o.correct
          return (
            <Stack key={i} direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
              <Typography sx={{ flexGrow: 1 }}>{o.text}</Typography>
              {chosen && <Chip size="small" color={correct ? 'success' : 'error'} label={t('sub.chosenOption')} />}
              {correct && <Chip size="small" color="success" variant="outlined" label={t('sub.correctOption')} />}
            </Stack>
          )
        })}
      </Stack>
      {d.submission.status === 'wrong' && d.error && (
        <Alert severity="warning" sx={{ mt: 2 }}>
          {t(`sub.reason.${d.error}`, { defaultValue: d.error })}
        </Alert>
      )}
    </Paper>
  )
}

export function SubmissionDialog({ contestId, id, onClose }: { contestId: number; id: number; onClose: () => void }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['submission', id], queryFn: () => get<SubmissionDetail>(`/submissions/${id}`), staleTime: 0 })
  const d = q.data
  const refresh = () => {
    void q.refetch()
    void qc.invalidateQueries({ queryKey: ['submissions', contestId] })
    void qc.invalidateQueries({ queryKey: ['leaderboard', contestId] })
  }
  return (
    <Dialog open onClose={onClose} maxWidth="xl" fullWidth>
      <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
        <Box sx={{ flexGrow: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
          {d
            ? `${d.submission.userName} — ${d.submission.variant ? `${d.submission.variant} · ` : ''}${d.submission.taskPosition}. ${d.submission.taskTitle}`
            : t('common.loading')}
        </Box>
        {d && <StatusChip status={d.submission.status} />}
        <IconButton onClick={onClose} aria-label={t('common.close')}>
          <CloseIcon />
        </IconButton>
      </DialogTitle>
      <DialogContent dividers>
        {q.isLoading && <Loading />}
        {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
        {d && (
          <Stack spacing={2}>
            <Typography variant="body2" color="text.secondary">
              {[
                d.submission.group,
                fmt.dateTimeSec(d.submission.createdAt),
                d.submission.dbms && t(`dbms.${d.submission.dbms}`),
                (d.task.kind === 'sql' || d.task.kind === 'script') && t('task.duration', { ms: d.submission.durationMs }),
              ]
                .filter(Boolean)
                .join(' · ')}
            </Typography>
            <TelemetryPanel detail={d} />
            <Typography sx={{ whiteSpace: 'pre-wrap' }}>{d.task.statement}</Typography>
            {d.task.kind === 'choice' ? (
              <ChoiceSubmission d={d} />
            ) : d.task.kind === 'text' ? (
              <Paper variant="outlined" sx={{ p: 2 }}>
                <Typography variant="subtitle2" color="text.secondary">
                  {t('sub.answer')}
                </Typography>
                <Typography sx={{ whiteSpace: 'pre-wrap' }}>{d.answer}</Typography>
              </Paper>
            ) : d.task.kind === 'script' ? (
              <ScriptSubmission d={d} />
            ) : (
              <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) minmax(0, 1fr)' } }}>
                <Stack spacing={1}>
                  <Typography variant="subtitle1">{t('sub.participantQuery')}</Typography>
                  <SqlEditor value={d.answer} readOnly dialect={d.submission.dbms || undefined} minHeight={80} maxHeight={280} />
                  {d.submission.status === 'error' && (
                    <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 13 }}>
                      {t(`errors.${d.error}`, { defaultValue: d.error })}
                    </Alert>
                  )}
                  {d.submission.status === 'wrong' && <Alert severity="warning">{t(`sub.reason.${d.error}`, { defaultValue: d.error })}</Alert>}
                  {d.result && 'columns' in d.result && <ResultTable result={d.result} />}
                </Stack>
                <Stack spacing={1}>
                  <Typography variant="subtitle1">
                    {t('sub.referenceQuery')}
                    {d.reference && ` (${t(`dbms.${d.reference.dbms}`)})`}
                  </Typography>
                  <SqlEditor value={d.reference?.sql ?? ''} readOnly dialect={d.reference?.dbms} minHeight={80} maxHeight={280} />
                  <Typography variant="body2" color="text.secondary">
                    {t(d.task.orderMatters ? 'task.orderMatters' : 'task.orderIgnored')}
                  </Typography>
                  {d.reference?.result && <ResultTable result={d.reference.result} />}
                </Stack>
              </Box>
            )}
            {/* The key resets the form after the saved values are reloaded. */}
            <GradeForm key={`${d.grade.manualScore}:${d.grade.comment}`} contestId={contestId} detail={d} onDone={refresh} />
          </Stack>
        )}
      </DialogContent>
    </Dialog>
  )
}

const pageSize = 50

export default function Submissions({ contestId, tasks, live }: { contestId: number; tasks: Task[]; live: boolean }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const [params, setParams] = useSearchParams()
  const [page, setPage] = useState(0)
  const [search, setSearch] = useState('')
  const [debounced, setDebounced] = useState('')
  const [open, setOpen] = useState<number | null>(null)
  const taskId = params.get('taskId') ?? ''
  const userId = params.get('userId') ?? ''
  const status = params.get('status') ?? ''

  useEffect(() => {
    const id = setTimeout(() => setDebounced(search), 400)
    return () => clearTimeout(id)
  }, [search])
  useEffect(() => setPage(0), [taskId, userId, status, debounced])

  const setFilter = (name: string, value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(name, value)
    else next.delete(name)
    setParams(next, { replace: true })
  }

  const query = new URLSearchParams({ limit: String(pageSize), offset: String(page * pageSize), q: debounced })
  if (taskId) query.set('taskId', taskId)
  if (userId) query.set('userId', userId)
  if (status) query.set('status', status)
  const q = useQuery({
    queryKey: ['submissions', contestId, query.toString()],
    queryFn: () => get<{ total: number; items: SubmissionRow[] }>(`/contests/${contestId}/submissions?${query}`),
    refetchInterval: live ? 10_000 : false,
    placeholderData: keepPreviousData,
  })

  return (
    <Stack spacing={2}>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
        <TextField select size="small" label={t('sub.task')} value={taskId} onChange={(e) => setFilter('taskId', e.target.value)} sx={{ minWidth: 220 }}>
          <MenuItem value="">{t('common.all')}</MenuItem>
          {tasks.map((task) => (
            <MenuItem key={task.id} value={String(task.id)}>
              {task.variantTitle ? `${task.variantTitle} · ` : ''}
              {task.position}. {task.title}
            </MenuItem>
          ))}
        </TextField>
        <TextField select size="small" label={t('sub.status')} value={status} onChange={(e) => setFilter('status', e.target.value)} sx={{ minWidth: 180 }}>
          <MenuItem value="">{t('common.all')}</MenuItem>
          {(['accepted', 'wrong', 'error', 'pending'] as const).map((s) => (
            <MenuItem key={s} value={s}>
              {t(`status.${s}`)}
            </MenuItem>
          ))}
        </TextField>
        <TextField size="small" label={t('sub.search')} value={search} onChange={(e) => setSearch(e.target.value)} sx={{ flexGrow: 1 }} />
        {userId && <Chip label={t('sub.oneParticipant')} onDelete={() => setFilter('userId', '')} sx={{ alignSelf: { xs: 'flex-start', md: 'center' } }} />}
      </Stack>
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading ? (
        <Loading />
      ) : (
        <Paper variant="outlined">
          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>{t('sub.time')}</TableCell>
                  <TableCell>{t('lb.participant')}</TableCell>
                  <TableCell>{t('lb.group')}</TableCell>
                  <TableCell>{t('sub.task')}</TableCell>
                  <TableCell>{t('task.dbms')}</TableCell>
                  <TableCell>{t('sub.status')}</TableCell>
                  <TableCell align="right">{t('sub.score')}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {q.data?.items.map((s) => (
                  <TableRow key={s.id} hover sx={{ cursor: 'pointer' }} onClick={() => setOpen(s.id)}>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTimeSec(s.createdAt)}</TableCell>
                    <TableCell>{s.userName}</TableCell>
                    <TableCell>{s.group}</TableCell>
                    <TableCell>
                      {s.variant && (
                        <Typography variant="caption" color="text.secondary" component="div">
                          {s.variant}
                        </Typography>
                      )}
                      {s.taskPosition}. {s.taskTitle}
                    </TableCell>
                    <TableCell>{s.dbms ? t(`dbms.${s.dbms}`) : '—'}</TableCell>
                    <TableCell>
                      <StatusChip status={s.status} />
                      {s.suspicion?.flags && <SuspicionMark flags={s.suspicion.flags} />}
                    </TableCell>
                    <TableCell align="right">{s.score}</TableCell>
                  </TableRow>
                ))}
                {q.data?.items.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                      {t('sub.empty')}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </TableContainer>
          <TablePagination
            component="div"
            count={q.data?.total ?? 0}
            page={page}
            onPageChange={(_, p) => setPage(p)}
            rowsPerPage={pageSize}
            rowsPerPageOptions={[pageSize]}
          />
        </Paper>
      )}
      {open !== null && <SubmissionDialog contestId={contestId} id={open} onClose={() => setOpen(null)} />}
    </Stack>
  )
}
