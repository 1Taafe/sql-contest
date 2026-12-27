import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode, type Ref } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  Accordion, AccordionDetails, AccordionSummary, Alert, Box, Button, Checkbox, Chip, Drawer, FormControlLabel, List, ListItemButton,
  ListItemText, MenuItem, Paper, Radio, RadioGroup, Stack, TextField, Tooltip, Typography, useMediaQuery, useTheme,
} from '@mui/material'
import PlayArrowIcon from '@mui/icons-material/PlayArrow'
import SendIcon from '@mui/icons-material/Send'
import SchemaIcon from '@mui/icons-material/Schema'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  api, get, type Contest, type Dbms, type MySubmission, type RunOutcome, type SchemaInfo, type ScriptOutcome, type SubmitOutcome, type Task,
} from '../../api'
import { readStored, startPause, useFormat, useMe, useNotify, usePause, writeStored, type ContestState } from '../../util'
import SqlEditor, { type SqlEditorHandle } from '../../components/SqlEditor'
import ResultTable from '../../components/ResultTable'
import ScriptOutput from '../../components/ScriptOutput'
import SchemaPanel, { type SchemaPanelMode } from '../../components/SchemaPanel'
import Pet from '../../components/Pet'
import { petReact } from '../../pet'
import { buildSqlNamespace, parseMermaidEr, withSchemaDiagram } from '../../schema'
import { EditorTracker, ignoreNextVisibility } from '../../telemetry'
import { StatusChip } from './Submissions'

function ScoreChip({ task }: { task: Task }) {
  const { t } = useTranslation()
  if (!task.my) return <Chip size="small" variant="outlined" label={t('task.points', { count: task.points })} />
  if (task.my.pending) return <Chip size="small" color="info" label={t('task.pending')} />
  const full = task.my.score >= task.points && task.points > 0
  return <Chip size="small" color={full ? 'success' : task.my.score > 0 ? 'warning' : 'default'} label={`${task.my.score} / ${task.points}`} />
}

/** A trial run or a submission of a script task. */
function ScriptOutcomeView({ out }: { out: ScriptOutcome | SubmitOutcome }) {
  const { t } = useTranslation()
  const sub = 'status' in out ? out : null
  const script = sub ? sub.script : (out as ScriptOutcome)
  return (
    <Stack spacing={1}>
      {sub?.status === 'accepted' && <Alert severity="success">{t('task.accepted', { count: sub.score })}</Alert>}
      {sub?.status === 'wrong' && <Alert severity="warning">{t(script?.errorInCheck ? 'task.wrongCheckFailed' : 'task.wrongScript')}</Alert>}
      {sub?.status === 'error' && <Alert severity="error">{t('task.scriptFailed')}</Alert>}
      {sub?.status === 'pending' && <Alert severity="info">{t('task.textSent')}</Alert>}
      {script && <ScriptOutput out={script} />}
    </Stack>
  )
}

function Outcome({ out, kind }: { out: RunOutcome | SubmitOutcome | ScriptOutcome; kind: Task['kind'] }) {
  const { t } = useTranslation()
  if ('outputs' in out || ('script' in out && out.script)) return <ScriptOutcomeView out={out as ScriptOutcome | SubmitOutcome} />
  const status = 'status' in out ? out.status : null
  return (
    <Stack spacing={1}>
      {status === 'accepted' && <Alert severity="success">{t('task.accepted', { count: (out as SubmitOutcome).score })}</Alert>}
      {status === 'wrong' && <Alert severity="warning">{t(kind === 'choice' ? 'task.wrongChoice' : 'task.wrong')}</Alert>}
      {status === 'pending' && <Alert severity="info">{t('task.textSent')}</Alert>}
      {out.errorCode && <Alert severity="error">{t(`errors.${out.errorCode}`, { defaultValue: out.errorCode })}</Alert>}
      {out.dbError && (
        <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 13 }}>
          {out.dbError}
        </Alert>
      )}
      {out.result && <ResultTable result={out.result} />}
      {(out.result || out.dbError) && (
        <Typography variant="caption" color="text.secondary">
          {t('task.duration', { ms: out.durationMs })}
        </Typography>
      )}
    </Stack>
  )
}

function parseChoiceAnswer(answer: string): number[] {
  try {
    const parsed: unknown = JSON.parse(answer)
    return Array.isArray(parsed) ? parsed.filter((n): n is number => Number.isInteger(n)) : []
  } catch {
    return []
  }
}

function Solve({
  contest,
  task,
  canSubmit,
  state,
  editorSchema,
  editorRef,
  schemaAction,
  onDbmsChange,
}: {
  contest: Contest
  task: Task
  schema?: SchemaInfo
  canSubmit: boolean
  state: ContestState
  editorSchema?: Record<string, string[]>
  editorRef?: Ref<SqlEditorHandle>
  schemaAction?: ReactNode
  onDbmsChange?: (dbms: Dbms) => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { user, isStaff, runIntervalMs, submitIntervalMs } = useMe()
  const { fail } = useNotify()
  const runPause = usePause('run')
  const submitPause = usePause('submit')
  const available = task.dbms
  const options = task.options ?? []
  const draftKey = `draft:${user?.id}:${task.id}`
  const choiceDraftKey = `choice-draft:${user?.id}:${task.id}`
  const [text, setText] = useState(() => readStored(draftKey))
  const [selected, setSelected] = useState<number[]>(() =>
    parseChoiceAnswer(readStored(choiceDraftKey)).filter((n) => n >= 0 && n < options.length),
  )
  const [dbms, setDbms] = useState<Dbms | ''>(() => {
    const saved = readStored('dbms') as Dbms
    return available.includes(saved) ? saved : (available[0] ?? '')
  })
  useEffect(() => {
    if (dbms) onDbmsChange?.(dbms)
  }, [dbms, onDbmsChange])
  const [out, setOut] = useState<RunOutcome | SubmitOutcome | ScriptOutcome | null>(null)
  // How the answer gets into the editor; one persisted tracker per task so
  // switching tasks or reloading the page does not drop the collected data.
  const trackerRef = useRef<EditorTracker | null>(null)
  if (!trackerRef.current) {
    trackerRef.current = new EditorTracker(`telemetry:${user?.id ?? 0}:${contest.id}:${task.id}`)
  }
  const tracker = trackerRef.current
  const isSql = task.kind === 'sql' || task.kind === 'script'
  const isScript = task.kind === 'script'
  const isChoice = task.kind === 'choice'
  const canRun = isSql && (isStaff || state === 'running')
  const limit = contest.maxAttempts ?? null
  const exhausted = limit !== null && task.attempts >= limit
  const answer = isChoice ? JSON.stringify([...selected].sort((a, b) => a - b)) : text

  // Drafts survive a page reload and an accidental tab close.
  useEffect(() => {
    if (!isChoice) writeStored(draftKey, text)
  }, [draftKey, isChoice, text])
  useEffect(() => {
    if (isChoice) writeStored(choiceDraftKey, selected.length ? JSON.stringify(selected) : '')
  }, [choiceDraftKey, isChoice, selected])

  // Count the times the participant left the tab or switched to another window.
  useEffect(() => {
    const onVis = () => tracker.visibility(document.hidden)
    const onFocus = () => tracker.focus(true)
    const onBlur = () => tracker.focus(false)
    document.addEventListener('visibilitychange', onVis)
    window.addEventListener('focus', onFocus)
    window.addEventListener('blur', onBlur)
    return () => {
      document.removeEventListener('visibilitychange', onVis)
      window.removeEventListener('focus', onFocus)
      window.removeEventListener('blur', onBlur)
    }
  }, [tracker])

  const subs = useQuery({
    queryKey: ['mySubmissions', task.id],
    queryFn: () => get<MySubmission[]>(`/tasks/${task.id}/submissions`),
    enabled: user?.role === 'participant',
  })

  const run = useMutation({
    mutationFn: () => api<RunOutcome | ScriptOutcome>('POST', `/tasks/${task.id}/run`, { dbms, answer: text }),
    onMutate: () => {
      startPause('run', runIntervalMs)
      petReact('run')
    },
    onSuccess: (res) => {
      setOut(res)
      const failed = ('errorCode' in res && !!res.errorCode) || ('dbError' in res && !!res.dbError)
      if (failed) petReact('error')
    },
    onError: (err) => {
      petReact('error')
      fail(err)
    },
  })
  const submit = useMutation({
    // Telemetry goes with the submission: the jury sees how the query was written
    // and whether the participant left the task page.
    mutationFn: () =>
      api<SubmitOutcome>('POST', `/tasks/${task.id}/submit`, {
        dbms: isChoice ? '' : dbms,
        answer,
        telemetry: tracker.snapshot(),
      }),
    onMutate: () => {
      startPause('submit', submitIntervalMs)
      petReact('run')
    },
    onSuccess: (res) => {
      setOut(res)
      if (res.status === 'accepted') petReact('success')
      else if (res.status === 'wrong' || res.status === 'error') petReact('wrong')
      else if (res.status === 'pending') petReact('pending')
      void qc.invalidateQueries({ queryKey: ['contest', String(contest.id)] })
      void qc.invalidateQueries({ queryKey: ['mySubmissions', task.id] })
      void qc.invalidateQueries({ queryKey: ['leaderboard', contest.id] })
    },
    onError: (err) => {
      petReact('error')
      fail(err)
    },
  })
  const busy = run.isPending || submit.isPending
  const ready = isChoice ? selected.length > 0 : text.trim() !== '' && (!isSql || dbms !== '')
  const submitButton = (
    <Button variant="contained" startIcon={<SendIcon />} disabled={!canSubmit || !ready || busy || exhausted || submitPause > 0} onClick={() => submit.mutate()}>
      {submitPause > 0 ? t('task.submitIn', { seconds: submitPause }) : t('task.submit')}
    </Button>
  )
  const attemptsNote = limit !== null && (
    <Typography variant="body2" color={exhausted ? 'error' : 'text.secondary'}>
      {exhausted ? t('task.attemptsExhausted', { count: limit }) : t('task.attemptsLeft', { used: task.attempts, count: limit })}
    </Typography>
  )

  return (
    <Stack spacing={2}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
        <Typography variant="h5" sx={{ flexGrow: 1 }}>
          {task.position}. {task.title}
        </Typography>
        {contest.dynamicScoring && !task.manual && task.currentPoints !== undefined && (!task.my || task.my.score === 0) && (
          <Tooltip title={t('task.dynamicPriceHint', { rates: (contest.dynamicRates ?? []).map((r) => `${r}%`).join(' / ') })}>
            <Chip size="small" color="info" variant="outlined" label={t('task.dynamicPrice', { current: task.currentPoints, max: task.points })} />
          </Tooltip>
        )}
        <ScoreChip task={task} />
        {schemaAction}
      </Stack>
      <Typography sx={{ whiteSpace: 'pre-wrap' }}>{task.statement}</Typography>
      {isScript && (
        <Alert severity="info" variant="outlined">
          {t('task.scriptHint')}
          {dbms === 'oracle' && ` ${t('task.scriptHintOracle')}`}
          {` ${t(task.manual ? 'task.scriptManual' : 'task.scriptAuto')}`}
        </Alert>
      )}
      {isSql && !(isScript && task.manual) && (
        <Typography variant="body2" color="text.secondary">
          {t(task.orderMatters ? 'task.orderMatters' : 'task.orderIgnored', { context: isScript ? 'script' : undefined })}
        </Typography>
      )}
      {task.my?.comment && <Alert severity="info">{t('task.juryComment', { comment: task.my.comment })}</Alert>}

      {isSql ? (
        <>
          {available.length === 0 && <Alert severity="warning">{t('task.noDbms')}</Alert>}
          <SqlEditor
            ref={editorRef}
            value={text}
            onChange={setText}
            dialect={dbms || undefined}
            schema={editorSchema}
            minHeight={isScript ? 240 : undefined}
            maxHeight={isScript ? 560 : undefined}
            onRun={() => canRun && ready && !busy && runPause === 0 && run.mutate()}
            onInput={(chars, pasted) => {
              tracker.record(chars, pasted)
              petReact('type')
            }}
            placeholder={t(isScript ? 'task.scriptPlaceholder' : 'task.sqlPlaceholder')}
          />
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
            <TextField
              select
              size="small"
              label={t('task.dbms')}
              value={dbms}
              onChange={(e) => {
                setDbms(e.target.value as Dbms)
                writeStored('dbms', e.target.value)
              }}
              sx={{ minWidth: 160 }}
            >
              {available.map((d) => (
                <MenuItem key={d} value={d}>
                  {t(`dbms.${d}`)}
                </MenuItem>
              ))}
            </TextField>
            <Tooltip title={t('task.runHint')}>
              <span>
                <Button variant="outlined" startIcon={<PlayArrowIcon />} disabled={!canRun || !ready || busy || runPause > 0} onClick={() => run.mutate()}>
                  {runPause > 0 ? t('task.runIn', { seconds: runPause }) : t('task.run')}
                </Button>
              </span>
            </Tooltip>
            {submitButton}
            {attemptsNote}
          </Stack>
        </>
      ) : isChoice ? (
        <>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
              {t(task.multiple ? 'task.choiceMultipleHint' : 'task.choiceSingleHint')}
            </Typography>
            {task.multiple ? (
              <Stack>
                {options.map((o, i) => (
                  <FormControlLabel
                    key={i}
                    control={
                      <Checkbox
                        checked={selected.includes(i)}
                        onChange={(e) =>
                          setSelected((prev) =>
                            e.target.checked
                              ? [...prev, i].sort((a, b) => a - b)
                              : prev.filter((n) => n !== i),
                          )
                        }
                      />
                    }
                    label={o.text}
                  />
                ))}
              </Stack>
            ) : (
              <RadioGroup
                value={selected.length ? String(selected[0]) : ''}
                onChange={(e) => setSelected([Number(e.target.value)])}
              >
                {options.map((o, i) => (
                  <FormControlLabel key={i} value={String(i)} control={<Radio />} label={o.text} />
                ))}
              </RadioGroup>
            )}
          </Paper>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
            {submitButton}
            {attemptsNote}
          </Stack>
        </>
      ) : (
        <>
          <TextField
            multiline
            minRows={5}
            maxRows={20}
            value={text}
            onChange={(e) => {
              const next = e.target.value
              const delta = next.length - text.length
              if (delta > 0) {
                const inputType = (e.nativeEvent as InputEvent).inputType ?? ''
                const pasted = inputType === 'insertFromPaste' || inputType === 'insertFromDrop' || inputType === 'insertReplacementText'
                tracker.record(delta, pasted)
              }
              setText(next)
            }}
            placeholder={t('task.textPlaceholder')}
            helperText={t('task.textHint')}
          />
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
            {submitButton}
            {attemptsNote}
          </Stack>
        </>
      )}
      {!canSubmit && (
        <Typography variant="body2" color="text.secondary">
          {t(isStaff ? 'task.staffCannotSubmit' : state === 'finished' ? 'task.contestFinished' : 'task.cannotSubmit', { context: contest.kind })}
        </Typography>
      )}

      {out && <Outcome out={out} kind={task.kind} />}

      {subs.data && subs.data.length > 0 && (
        <Accordion variant="outlined" disableGutters>
          <AccordionSummary expandIcon={<ExpandMoreIcon />}>{t('task.mySubmissions', { count: subs.data.length })}</AccordionSummary>
          <AccordionDetails sx={{ p: 0 }}>
            <List dense disablePadding>
              {subs.data.map((s) => {
                const choiceText = isChoice
                  ? parseChoiceAnswer(s.answer)
                      .map((n) => options[n]?.text)
                      .filter(Boolean)
                      .join(', ')
                  : ''
                return (
                  <ListItemButton
                    key={s.id}
                    divider
                    onClick={() => {
                      if (isChoice) {
                        setSelected(
                          parseChoiceAnswer(s.answer).filter((n) => n >= 0 && n < options.length),
                        )
                      } else {
                        setText(s.answer)
                      }
                    }}
                    title={t(isChoice ? 'task.loadChoiceAnswer' : 'task.loadAnswer')}
                  >
                    <ListItemText
                      primary={
                        <Box component="span" sx={{ fontFamily: isChoice ? undefined : 'monospace', fontSize: isChoice ? 14 : 13, display: 'block', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          {isChoice ? choiceText || s.answer : s.answer.replace(/\s+/g, ' ')}
                        </Box>
                      }
                      secondary={`${fmt.dateTimeSec(s.createdAt)}${s.dbms ? ' · ' + t(`dbms.${s.dbms}`) : ''}`}
                    />
                    <StatusChip status={s.status} />
                  </ListItemButton>
                )
              })}
            </List>
          </AccordionDetails>
        </Accordion>
      )}
    </Stack>
  )
}

const DEFAULT_SCHEMA_WIDTH = 380
const clampSchemaWidth = (width: number) => Math.min(620, Math.max(280, Math.round(width)))

export default function Tasks(props: { contest: Contest; tasks: Task[]; schema?: SchemaInfo; canSubmit: boolean; state: ContestState }) {
  const { t } = useTranslation()
  const { tasks, schema } = props
  const theme = useTheme()
  const wide = useMediaQuery(theme.breakpoints.up('lg'))
  const [params, setParams] = useSearchParams()
  const [schemaOpen, setSchemaOpen] = useState(() => readStored('schema-panel-open') !== '0')
  const [schemaMode, setSchemaMode] = useState<SchemaPanelMode>(() =>
    readStored('schema-panel-mode') === 'diagram' ? 'diagram' : 'tables',
  )
  const [schemaWidth, setSchemaWidth] = useState(() => {
    const saved = Number(readStored('schema-panel-width'))
    return Number.isFinite(saved) && saved > 0 ? clampSchemaWidth(saved) : DEFAULT_SCHEMA_WIDTH
  })
  const [mobileSchemaOpen, setMobileSchemaOpen] = useState(false)
  const [resizing, setResizing] = useState(false)
  const [activeDbms, setActiveDbms] = useState<Dbms>(() => {
    const saved = readStored('dbms') as Dbms
    return saved || schema?.dbms[0] || 'postgres'
  })
  const dragRef = useRef<{ startX: number; startWidth: number } | null>(null)
  const editorRef = useRef<SqlEditorHandle>(null)

  const selected = tasks.find((x) => String(x.id) === params.get('task')) ?? tasks[0]
  const effectiveDbms = schema && schema.dbms.length > 0 && !schema.dbms.includes(activeDbms) ? schema.dbms[0] : activeDbms
  const resolvedSchema = useMemo(
    () => (schema ? withSchemaDiagram(schema, effectiveDbms) : undefined),
    [schema, effectiveDbms],
  )
  const hasSchema = !!resolvedSchema && resolvedSchema.diagramType !== 'none'
  const parsedSchema = useMemo(
    () => parseMermaidEr(resolvedSchema?.diagramType === 'mermaid' ? resolvedSchema.diagramMermaid ?? '' : ''),
    [resolvedSchema],
  )
  const editorSchema = useMemo(() => buildSqlNamespace(parsedSchema), [parsedSchema])

  useEffect(() => {
    if (!resizing) writeStored('schema-panel-width', String(schemaWidth))
  }, [resizing, schemaWidth])

  useEffect(() => {
    if (!resizing) return
    const prevCursor = document.body.style.cursor
    const prevSelect = document.body.style.userSelect
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    return () => {
      document.body.style.cursor = prevCursor
      document.body.style.userSelect = prevSelect
    }
  }, [resizing])

  // The hide of this tab that follows must not count as the participant leaving.
  const openSchemaInNewTab = () => {
    ignoreNextVisibility()
    window.open(`/contests/${props.contest.id}/schema?dbms=${encodeURIComponent(effectiveDbms)}`, '_blank', 'noopener')
  }

  const hideSchemaPanel = () => {
    setSchemaOpen(false)
    writeStored('schema-panel-open', '0')
  }

  const toggleSchemaPanel = () => {
    if (wide) {
      setSchemaOpen((prev) => {
        const next = !prev
        writeStored('schema-panel-open', next ? '1' : '0')
        return next
      })
    } else {
      setMobileSchemaOpen(true)
    }
  }

  const changeSchemaMode = (mode: SchemaPanelMode) => {
    setSchemaMode(mode)
    writeStored('schema-panel-mode', mode)
  }

  const insertIntoEditor = useCallback(
    (text: string) => {
      editorRef.current?.insertText(text)
      if (!wide) setMobileSchemaOpen(false)
    },
    [wide],
  )

  const endResize = (e: PointerEvent<HTMLDivElement>) => {
    if (!dragRef.current) return
    dragRef.current = null
    setResizing(false)
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
  }

  if (!selected) return <Alert severity="info">{t('task.none', { context: props.contest.kind })}</Alert>
  const canInsert = selected.kind === 'sql' || selected.kind === 'script'
  const showDesktopSchema = wide && hasSchema && schemaOpen
  const gridTemplateColumns = wide
    ? showDesktopSchema
      ? `240px minmax(0, 1fr) ${schemaWidth}px`
      : '240px minmax(0, 1fr)'
    : { xs: 'minmax(0, 1fr)', md: '240px minmax(0, 1fr)' }
  const schemaAction = hasSchema ? (
    <Button variant="outlined" size="small" startIcon={<SchemaIcon />} onClick={toggleSchemaPanel}>
      {wide && schemaOpen ? t('schema.hide') : t('schema.showShort')}
    </Button>
  ) : undefined

  return (
    <>
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns, alignItems: 'start' }}>
        <Paper variant="outlined" sx={{ position: { md: 'sticky' }, top: { md: 80 } }}>
          <List disablePadding sx={{ maxHeight: { md: 'calc(100vh - 180px)' }, overflowY: 'auto', overflowX: 'hidden' }}>
            {tasks.map((task) => (
              <ListItemButton key={task.id} selected={task.id === selected.id} divider onClick={() => setParams({ task: String(task.id) }, { replace: true })}>
                <ListItemText primary={`${task.position}. ${task.title}`} secondary={t(`task.kindShort.${task.kind}`)} />
                <ScoreChip task={task} />
              </ListItemButton>
            ))}
          </List>
        </Paper>
        <Paper variant="outlined" sx={{ p: 2, minWidth: 0 }}>
          {/* The key resets the editor state when another task is chosen. */}
          <Solve
            key={selected.id}
            {...props}
            task={selected}
            editorSchema={canInsert ? editorSchema : undefined}
            editorRef={canInsert ? editorRef : undefined}
            schemaAction={schemaAction}
            onDbmsChange={setActiveDbms}
          />
        </Paper>
        {showDesktopSchema && resolvedSchema && (
          <Box sx={{ position: 'sticky', top: 80, height: 'calc(100dvh - 100px)', minWidth: 0, display: 'flex' }}>
            <Paper variant="outlined" sx={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
              <SchemaPanel
                schema={resolvedSchema}
                parsed={parsedSchema}
                mode={schemaMode}
                onModeChange={changeSchemaMode}
                onClose={hideSchemaPanel}
                onOpenFullscreen={openSchemaInNewTab}
                onInsert={canInsert ? insertIntoEditor : undefined}
              />
            </Paper>
            <Box
              role="separator"
              aria-orientation="vertical"
              onPointerDown={(e) => {
                e.preventDefault()
                e.currentTarget.setPointerCapture(e.pointerId)
                dragRef.current = { startX: e.clientX, startWidth: schemaWidth }
                setResizing(true)
              }}
              onPointerMove={(e) => {
                if (!dragRef.current) return
                const next = clampSchemaWidth(dragRef.current.startWidth + (dragRef.current.startX - e.clientX))
                setSchemaWidth(next)
              }}
              onPointerUp={endResize}
              onPointerCancel={endResize}
              onDoubleClick={() => setSchemaWidth(DEFAULT_SCHEMA_WIDTH)}
              sx={{
                position: 'absolute',
                left: -6,
                top: 0,
                bottom: 0,
                width: 12,
                cursor: 'col-resize',
                zIndex: 2,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                touchAction: 'none',
                '&::after': {
                  content: '""',
                  width: 4,
                  height: 48,
                  borderRadius: 2,
                  bgcolor: resizing ? 'primary.main' : 'divider',
                  transition: 'background-color 0.15s',
                },
                '&:hover::after': { bgcolor: 'primary.main' },
              }}
            />
          </Box>
        )}
      </Box>
      {hasSchema && resolvedSchema && (
        <Drawer
          anchor="right"
          open={!wide && mobileSchemaOpen}
          onClose={() => setMobileSchemaOpen(false)}
          slotProps={{
            paper: {
              sx: { width: { xs: '100%', sm: 460 }, maxWidth: '100%', display: 'flex', flexDirection: 'column', overflowX: 'hidden' },
            },
          }}
        >
          <Box sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
            <SchemaPanel
              schema={resolvedSchema}
              parsed={parsedSchema}
              mode={schemaMode}
              onModeChange={changeSchemaMode}
              onClose={() => setMobileSchemaOpen(false)}
              onOpenFullscreen={openSchemaInNewTab}
              onInsert={canInsert ? insertIntoEditor : undefined}
            />
          </Box>
        </Drawer>
      )}
      <Pet />
    </>
  )
}
