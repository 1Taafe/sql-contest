import { useEffect, useState } from 'react'
import { Link as RouterLink, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import {
  Alert, Box, Button, Checkbox, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, MenuItem, Paper,
  Stack, Switch, Tab, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tabs, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import PlayArrowIcon from '@mui/icons-material/PlayArrow'
import TuneIcon from '@mui/icons-material/Tune'
import UnarchiveIcon from '@mui/icons-material/Unarchive'
import VisibilityIcon from '@mui/icons-material/Visibility'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  api, get, type ArchiveTask, type ChoiceOption, type Contest, type ContestDetail, type Dbms, type ExamVariant, type RunOutcome,
  type SchemaInfo, type ScriptOutcome, type Task, type VariantAdminData,
} from '../api'
import { errorText, useFormat, useNotify } from '../util'
import { Loading } from '../App'
import SqlEditor from '../components/SqlEditor'
import ResultTable from '../components/ResultTable'
import ScriptOutput from '../components/ScriptOutput'
import PageHeader from '../components/PageHeader'
import { ContestDialog } from './Contests'
import { ArchivePicker, archiveTemplate } from './Archive'
import VariantsDialog from './Variants'

type PerDbms = Partial<Record<Dbms, string>>

/** The check script used for the DBMS: its own, or the one of another DBMS (as on the server). */
function checkFor(checks: PerDbms, dbms: Dbms): string {
  return checks[dbms]?.trim() ? checks[dbms]! : (checks.postgres?.trim() ? checks.postgres : checks.oracle?.trim() ? checks.oracle : '') ?? ''
}

/** Reference script and check script of a script task for one DBMS, with a run of both as a submission is checked. */
function ScriptEditor({ dbms, schemaId, solutions, checks, onSolution, onCheck }: {
  dbms: Dbms
  schemaId: number
  solutions: PerDbms
  checks: PerDbms
  onSolution: (v: string) => void
  onCheck: (v: string) => void
}) {
  const { t } = useTranslation()
  const { fail } = useNotify()
  const [out, setOut] = useState<ScriptOutcome | null>(null)
  const solution = solutions[dbms] ?? ''
  const own = checks[dbms] ?? ''
  const check = checkFor(checks, dbms)
  const run = useMutation({
    mutationFn: () => api<ScriptOutcome>('POST', `/admin/schemas/${schemaId}/script`, { dbms, script: solution, check }),
    onSuccess: setOut,
    onError: fail,
  })
  return (
    <Stack spacing={1}>
      <Typography variant="subtitle2">{t('admin.referenceScript', { dbms: t(`dbms.${dbms}`) })}</Typography>
      <SqlEditor value={solution} onChange={onSolution} dialect={dbms} minHeight={140} maxHeight={360} placeholder={t('task.scriptPlaceholder')} />
      <Typography variant="subtitle2">{t('admin.checkScript', { dbms: t(`dbms.${dbms}`) })}</Typography>
      {!own.trim() && check && (
        <Typography variant="body2" color="text.secondary">
          {t('admin.checkShared')}
        </Typography>
      )}
      <SqlEditor value={own} onChange={onCheck} dialect={dbms} minHeight={80} maxHeight={240} placeholder={check || t('admin.checkPlaceholder')} />
      <Box>
        <Button size="small" startIcon={<PlayArrowIcon />} disabled={!solution.trim() || run.isPending} onClick={() => run.mutate()}>
          {t(check ? 'admin.runScriptAndCheck' : 'admin.runScript')}
        </Button>
      </Box>
      {out && <ScriptOutput out={out} />}
      {out?.check && out.check.length > 0 && (
        <Stack spacing={1}>
          <Typography variant="subtitle2">{t('admin.checkResults')}</Typography>
          {out.check.map((r, i) => (
            <ResultTable key={i} result={r} maxHeight={240} />
          ))}
        </Stack>
      )}
    </Stack>
  )
}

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

function TaskDialog({ contest, task, template, schema, variants, onClose }: {
  contest: Contest
  task: Task | null
  /** A new task, opened filled with a task of the archive. */
  template?: Task
  schema?: SchemaInfo
  variants: ExamVariant[]
  onClose: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { fail } = useNotify()
  const contestId = contest.id
  const start = task ?? template
  const [title, setTitle] = useState(start?.title ?? '')
  const [statement, setStatement] = useState(start?.statement ?? '')
  const [points, setPoints] = useState(String(start?.points ?? 10))
  const [position, setPosition] = useState(task ? String(task.position) : '')
  const [variantIds, setVariantIds] = useState<number[] | null>(() => {
    if (task?.variantIds?.length) return task.variantIds
    if (task?.variantId) return [task.variantId]
    if (template?.variantId) return [template.variantId]
    return null
  })
  // The dialog may open before the list of variants has loaded: fall back to
  // the first variant rather than leaving the editor without a selectable one.
  const selectedVariantIds = variantIds ?? (variants[0] ? [variants[0].id] : [])
  const toggleVariant = (id: number) =>
    setVariantIds((prev) => {
      const current = prev ?? (variants[0] ? [variants[0].id] : [])
      return current.includes(id) ? current.filter((v) => v !== id) : [...current, id]
    })
  const [kind, setKind] = useState<Task['kind']>(start?.kind ?? (schema ? 'sql' : 'text'))
  const [orderMatters, setOrderMatters] = useState(start?.orderMatters ?? false)
  const [solutions, setSolutions] = useState<PerDbms>(start?.solutions ?? {})
  const [checks, setChecks] = useState<PerDbms>(start?.checks ?? {})
  const [multiple, setMultiple] = useState(start?.multiple ?? false)
  const [options, setOptions] = useState<ChoiceOption[]>(() =>
    start?.kind === 'choice' && start.options?.length
      ? start.options.map((o) => ({ text: o.text, correct: !!o.correct }))
      : [{ text: '', correct: false }, { text: '', correct: false }],
  )
  const [tab, setTab] = useState<Dbms>(schema?.dbms[0] ?? 'postgres')
  const exam = contest.kind === 'exam'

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
        checks: kind === 'script' ? checks : {},
        options: kind === 'choice' ? options.map((o) => ({ text: o.text.trim(), correct: !!o.correct })) : [],
        multiple: kind === 'choice' ? multiple : false,
        variantId: contest.variantsEnabled && selectedVariantIds.length ? selectedVariantIds[0] : null,
        variantIds: contest.variantsEnabled ? selectedVariantIds : [],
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
  const hasCheck = Object.values(checks).some((s) => s?.trim())
  const optionTexts = options.map((o) => o.text.trim())
  const correctCount = options.filter((o) => o.correct).length
  const optionsValid =
    options.length >= 2 &&
    optionTexts.every((s) => s !== '') &&
    new Set(optionTexts).size === optionTexts.length &&
    (multiple ? correctCount > 0 : correctCount === 1)
  // A script task checked by the jury needs no reference; a checked one needs a reference for some DBMS.
  const variantReady = !contest.variantsEnabled || selectedVariantIds.length > 0
  const ready =
    variantReady && (kind === 'choice' ? optionsValid : kind === 'text' || (kind === 'sql' ? hasSolution : !hasCheck || hasSolution))
  const setCorrect = (index: number, checked: boolean) =>
    setOptions((prev) =>
      prev.map((o, i) => ({ ...o, correct: multiple ? (i === index ? checked : o.correct) : i === index })),
    )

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
          {contest.variantsEnabled && (
            variants.length > 0 ? (
              <Box>
                <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                  {t('variants.variantsLabel')}
                </Typography>
                <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
                  {variants.map((v) => (
                    <FormControlLabel
                      key={v.id}
                      control={
                        <Checkbox
                          checked={selectedVariantIds.includes(v.id)}
                          onChange={() => toggleVariant(v.id)}
                        />
                      }
                      label={v.title}
                    />
                  ))}
                </Stack>
                {selectedVariantIds.length === 0 && (
                  <Typography variant="caption" color="error">
                    {t('errors.variant_required')}
                  </Typography>
                )}
              </Box>
            ) : (
              <Alert severity="warning">{t('variants.addFirst')}</Alert>
            )
          )}
          <TextField
            select
            label={t('admin.kind')}
            value={kind}
            onChange={(e) => setKind(e.target.value as Task['kind'])}
            sx={{ maxWidth: 520 }}
            helperText={exam ? undefined : t('admin.scriptExamOnly')}
          >
            <MenuItem value="sql" disabled={!schema}>
              {t('task.kind.sql')}
            </MenuItem>
            <MenuItem value="script" disabled={!schema || !exam}>
              {t('task.kind.script')}
            </MenuItem>
            <MenuItem value="text">{t('task.kind.text')}</MenuItem>
            <MenuItem value="choice">{t('task.kind.choice')}</MenuItem>
          </TextField>
          {kind === 'text' && <Alert severity="info">{t('admin.textTaskHint')}</Alert>}
          {kind === 'choice' && (
            <>
              <Alert severity="info">{t('admin.choiceTaskHint')}</Alert>
              <FormControlLabel
                control={
                  <Switch
                    checked={multiple}
                    onChange={(e) => {
                      const checked = e.target.checked
                      setMultiple(checked)
                      if (!checked) {
                        // Only one correct answer may stay in single-choice mode.
                        let kept = false
                        setOptions((prev) =>
                          prev.map((o) => {
                            if (!o.correct) return o
                            if (!kept) {
                              kept = true
                              return o
                            }
                            return { ...o, correct: false }
                          }),
                        )
                      }
                    }}
                  />
                }
                label={t('admin.multipleChoice')}
              />
              <Typography variant="body2" color="text.secondary">
                {t(multiple ? 'admin.multipleChoiceHint' : 'admin.singleChoiceHint')}
              </Typography>
              <Stack spacing={1}>
                {options.map((o, i) => (
                  <Stack key={i} direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
                    <FormControlLabel
                      control={<Checkbox checked={!!o.correct} onChange={(e) => setCorrect(i, e.target.checked)} />}
                      label={t('admin.correctOption')}
                      sx={{ whiteSpace: 'nowrap' }}
                    />
                    <TextField
                      label={t('admin.optionN', { n: i + 1 })}
                      value={o.text}
                      onChange={(e) =>
                        setOptions((prev) => prev.map((x, j) => (j === i ? { ...x, text: e.target.value } : x)))
                      }
                      sx={{ flex: '1 1 160px', minWidth: 0 }}
                    />
                    <Tooltip title={t('admin.removeOption')}>
                      <span>
                        <IconButton
                          disabled={options.length <= 2}
                          onClick={() => setOptions((prev) => prev.filter((_, j) => j !== i))}
                          aria-label={t('admin.removeOption')}
                        >
                          <DeleteIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </Stack>
                ))}
                <Box>
                  <Button
                    size="small"
                    startIcon={<AddIcon />}
                    disabled={options.length >= 100}
                    onClick={() => setOptions((prev) => [...prev, { text: '', correct: false }])}
                  >
                    {t('admin.addOption')}
                  </Button>
                </Box>
              </Stack>
            </>
          )}
          {kind === 'script' && schema && (
            <>
              <Alert severity="info">{t('admin.scriptTaskHint')}</Alert>
              <FormControlLabel
                control={<Switch checked={orderMatters} onChange={(e) => setOrderMatters(e.target.checked)} />}
                label={t('admin.orderMattersCheck')}
              />
              {schema.dbms.length === 0 ? (
                <Alert severity="warning">{t('task.noDbms')}</Alert>
              ) : (
                <>
                  <Tabs value={schema.dbms.includes(tab) ? tab : schema.dbms[0]} onChange={(_, v) => setTab(v)} sx={{ borderBottom: 1, borderColor: 'divider' }}>
                    {schema.dbms.map((d) => (
                      <Tab key={d} value={d} label={t(`dbms.${d}`) + (solutions[d]?.trim() ? ' •' : '')} />
                    ))}
                  </Tabs>
                  {schema.dbms
                    .filter((d) => d === (schema.dbms.includes(tab) ? tab : schema.dbms[0]))
                    .map((d) => (
                      <ScriptEditor
                        key={d}
                        dbms={d}
                        schemaId={schema.id}
                        solutions={solutions}
                        checks={checks}
                        onSolution={(v) => setSolutions((prev) => ({ ...prev, [d]: v }))}
                        onCheck={(v) => setChecks((prev) => ({ ...prev, [d]: v }))}
                      />
                    ))}
                </>
              )}
            </>
          )}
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
        <Typography variant="body2" color="text.secondary" sx={{ flexGrow: 1, pl: 2 }}>
          {save.isPending && kind === 'script' && t('admin.computingExpected')}
        </Typography>
        <Button variant="contained" disabled={save.isPending || !valid || !ready} onClick={() => save.mutate()}>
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
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const qc = useQueryClient()
  const { fail } = useNotify()
  const [editing, setEditing] = useState<Task | null | undefined>(undefined) // undefined: closed, null: new
  const [editContest, setEditContest] = useState(false)
  const [picking, setPicking] = useState(false) // the tasks of the archive are being added
  const [template, setTemplate] = useState<Task | null>(null) // a new task filled from the archive
  const [showVariants, setShowVariants] = useState(false) // variants and assignments are being edited
  // The link with from-archive opens a task of the archive in the editor at once (see «Изменить и добавить»).
  const [fixId, setFixId] = useState<number | null>(() => Number(searchParams.get('from-archive')) || null)
  const fix = useQuery({
    queryKey: ['archive', 'entry', fixId],
    queryFn: () => get<ArchiveTask>(`/admin/archive/${fixId}`),
    enabled: fixId !== null,
  })
  const q = useQuery({ queryKey: ['contest', id], queryFn: () => get<ContestDetail>(`/contests/${id}`) })
  const variantsQ = useQuery({
    queryKey: ['variants', id],
    queryFn: () => get<VariantAdminData>(`/admin/contests/${id}/variants`),
    enabled: q.data?.contest.variantsEnabled === true,
  })
  const remove = useMutation({
    mutationFn: (taskId: number) => api('DELETE', `/admin/tasks/${taskId}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['contest', id] }),
    onError: fail,
  })
  useEffect(() => {
    if (fixId === null || (!fix.data && !fix.error)) return
    if (fix.data) setTemplate(archiveTemplate(fix.data))
    else fail(fix.error)
    setFixId(null)
    // The link works once: a reload must not open the editor again.
    if (searchParams.has('from-archive')) navigate(`/admin/contests/${id}`, { replace: true })
  }, [fixId, fix.data, fix.error, id, navigate, searchParams, fail])

  if (q.isLoading) return <Loading />
  if (q.error || !q.data) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { contest, schema, tasks = [] } = q.data
  const variants = variantsQ.data?.variants ?? []
  const total = tasks.reduce((sum, task) => sum + task.points, 0)
  const showBadges = contest.kind === 'exam' || contest.variantsEnabled || contest.proctoringEnabled || !contest.isPublished

  return (
    <Stack spacing={2}>
      <PageHeader
        title={
          <Stack spacing={0.75} sx={{ alignItems: 'flex-start' }}>
            <Typography variant="h4">{contest.title}</Typography>
            {showBadges && (
              <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                {contest.kind === 'exam' && <Chip size="small" color="secondary" variant="outlined" label={t('contest.kind.exam')} />}
                {contest.variantsEnabled && <Chip size="small" color="secondary" variant="outlined" label={t('admin.variantsBadge')} />}
                {contest.proctoringEnabled && <Chip size="small" color="warning" variant="outlined" label={t('admin.proctoringBadge')} />}
                {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
              </Stack>
            )}
            <Typography color="text.secondary">
              {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
              {schema ? ` · ${t('schema.title', { name: schema.name })}` : ` · ${t('admin.withoutSchema')}`}
              {contest.maxAttempts !== null && ` · ${t('contest.attemptsLimit', { count: contest.maxAttempts })}`}
            </Typography>
          </Stack>
        }
        actions={
          <>
            <Button component={RouterLink} to={`/contests/${contest.id}`} startIcon={<VisibilityIcon />}>
              {t('admin.openContest', { context: contest.kind })}
            </Button>
            <Button variant="outlined" startIcon={<EditIcon />} onClick={() => setEditContest(true)}>
              {t('admin.editContest', { context: contest.kind })}
            </Button>
            {contest.variantsEnabled && (
              <Button variant="outlined" startIcon={<TuneIcon />} onClick={() => setShowVariants(true)}>
                {t('variants.manage')}
              </Button>
            )}
            {contest.proctoringEnabled && (
              <Button component={RouterLink} to={`/contests/${contest.id}/proctoring`} variant="outlined">
                {t('admin.openProctoring')}
              </Button>
            )}
            <Button variant="outlined" startIcon={<UnarchiveIcon />} onClick={() => setPicking(true)}>
              {t('archive.pickButton')}
            </Button>
            <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing(null)}>
              {t('admin.createTask')}
            </Button>
          </>
        }
      />
      {!contest.isPublished && <Alert severity="info">{t('admin.draftHint', { context: contest.kind })}</Alert>}
      <TableContainer component={Paper} variant="outlined">
        <Table>
          <TableHead>
            <TableRow>
              <TableCell sx={{ width: '1%' }}>№</TableCell>
              {contest.variantsEnabled && <TableCell>{t('variants.variant')}</TableCell>}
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
                {contest.variantsEnabled && (
                  <TableCell sx={{ whiteSpace: 'nowrap' }}>{task.variantTitle || '—'}</TableCell>
                )}
                <TableCell>
                  {task.title}
                  <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 720, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                    {task.statement}
                  </Typography>
                </TableCell>
                <TableCell>
                  {t(`task.kindShort.${task.kind}`)}
                  {(task.kind === 'sql' || task.kind === 'script') && (
                    <Typography variant="body2" color="text.secondary">
                      {[
                        ...(task.kind === 'script' ? [t(task.manual ? 'admin.checkedByJury' : 'admin.checkedAuto')] : []),
                        ...Object.keys(task.solutions ?? {}).map((d) => t(`dbms.${d}`)),
                      ].join(', ')}
                    </Typography>
                  )}
                  {task.kind === 'choice' && (
                    <Typography variant="body2" color="text.secondary">
                      {t(task.multiple ? 'admin.multipleChoiceShort' : 'admin.singleChoiceShort')}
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
                <TableCell colSpan={contest.variantsEnabled ? 6 : 5} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                  {t('task.none', { context: contest.kind })}
                </TableCell>
              </TableRow>
            ) : !contest.variantsEnabled && (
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
      {editing !== undefined && (
        <TaskDialog contest={contest} task={editing} schema={schema} variants={variants} onClose={() => setEditing(undefined)} />
      )}
      {editContest && <ContestDialog contest={contest} onClose={() => setEditContest(false)} />}
      {showVariants && <VariantsDialog contest={contest} onClose={() => setShowVariants(false)} />}
      {picking && (
        <ArchivePicker
          contest={contest}
          onClose={() => setPicking(false)}
          onFix={(_, archiveId) => {
            setPicking(false)
            setFixId(archiveId)
          }}
        />
      )}
      {template && (
        <TaskDialog contest={contest} task={null} template={template} schema={schema} variants={variants} onClose={() => setTemplate(null)} />
      )}
    </Stack>
  )
}
