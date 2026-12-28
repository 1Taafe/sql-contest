import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  Alert, Box, Button, Checkbox, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, MenuItem, Paper, Stack,
  Table, TableBody, TableCell, TableContainer, TableHead, TablePagination, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import UnarchiveIcon from '@mui/icons-material/Unarchive'
import VisibilityIcon from '@mui/icons-material/Visibility'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ApiError, api, get, type ArchiveAddResult, type ArchiveTask, type Contest, type Dbms, type DbSchema, type Task, type TaskKind,
  type VariantAdminData,
} from '../api'
import { errorText, useFormat, useNotify } from '../util'
import { Loading } from '../App'
import SqlEditor from '../components/SqlEditor'

const pageSize = 50
const kinds: TaskKind[] = ['sql', 'script', 'text', 'choice']
const dbmsList: Dbms[] = ['postgres', 'oracle']
const excerpt = {
  maxWidth: { xs: 180, sm: 280, md: 360, lg: 480 },
  whiteSpace: 'nowrap',
  overflow: 'hidden',
  textOverflow: 'ellipsis',
} as const

/** The record of the archive as the editor opens with it; saved, it becomes a new task of the contest. */
export function archiveTemplate(a: ArchiveTask): Task {
  return {
    id: 0, position: 0, title: a.title, statement: a.statement, points: a.points, kind: a.kind, orderMatters: a.orderMatters,
    manual: a.manual, dbms: a.dbms, solutions: a.solutions, checks: a.checks, options: a.options, multiple: a.multiple,
    attempts: 0,
  }
}

/** The value after the user stopped changing it. */
function useSettled<T>(value: T, ms = 300): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setSettled(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return settled
}

const listArchive = (q: string, kind: string, schemaId: number, contestId: number) => {
  const params = new URLSearchParams()
  if (q) params.set('q', q)
  if (kind) params.set('kind', kind)
  if (schemaId) params.set('schemaId', String(schemaId))
  if (contestId) params.set('contestId', String(contestId))
  return get<ArchiveTask[]>(`/admin/archive?${params}`)
}

function toggle(set: Set<number>, id: number): Set<number> {
  const next = new Set(set)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  return next
}

/** sql and script tasks need the schema of the contest; text and choice tasks do not. */
const needsSchema = (kind: TaskKind) => kind === 'sql' || kind === 'script'

/** Why a task of the archive cannot be added to the contest; undefined when it can. */
function reason(a: ArchiveTask, contest: Contest, selectedVariants: number[] = []): 'added' | 'examOnly' | 'schema' | undefined {
  if (contest.variantsEnabled) {
    if (selectedVariants.length > 0) {
      const existing = new Set(a.variantIds ?? [])
      if (selectedVariants.every((id) => existing.has(id))) return 'added'
    }
  } else if (a.inContest) {
    return 'added'
  }
  if (a.kind === 'script' && contest.kind !== 'exam') return 'examOnly'
  if (needsSchema(a.kind) && contest.schemaId === null) return 'schema'
  return undefined
}

/** The schema of the record with what matters for adding it to the contest. */
function SchemaCell({ task, contest, variantIds = [] }: { task: ArchiveTask; contest?: Contest; variantIds?: number[] }) {
  const { t } = useTranslation()
  const why = contest ? reason(task, contest, variantIds) : undefined
  const otherSchema = !!contest && needsSchema(task.kind) && task.schemaId !== null && contest.schemaId !== null && task.schemaId !== contest.schemaId
  return (
    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
      {task.schemaId === null ? (
        <Typography variant="body2" color="text.secondary">
          —
        </Typography>
      ) : (
        <Typography variant="body2">{task.schemaName ?? t('archive.schemaDeleted')}</Typography>
      )}
      {otherSchema && <Chip size="small" color="warning" variant="outlined" label={t('archive.otherSchema')} />}
      {why === 'added' && <Chip size="small" label={t('archive.alreadyAdded')} />}
      {why === 'examOnly' && <Chip size="small" label={t('archive.examOnly')} />}
      {why === 'schema' && <Chip size="small" label={t('archive.needsSchema')} />}
    </Stack>
  )
}

/** Type of the task with what matters next to it: how a script is checked and the DBMS it is written for. */
function KindCell({ task }: { task: ArchiveTask }) {
  const { t } = useTranslation()
  return (
    <>
      {t(`task.kindShort.${task.kind}`)}
      {needsSchema(task.kind) && (
        <Typography variant="body2" color="text.secondary">
          {[...(task.kind === 'script' ? [t(task.manual ? 'admin.checkedByJury' : 'admin.checkedAuto')] : []), ...task.dbms.map((d) => t(`dbms.${d}`))].join(', ')}
        </Typography>
      )}
      {task.kind === 'choice' && (
        <Typography variant="body2" color="text.secondary">
          {t(task.multiple ? 'admin.multipleChoiceShort' : 'admin.singleChoiceShort')}
        </Typography>
      )}
    </>
  )
}

/** Adds tasks of the archive to a contest. The contest is given, or chosen in the dialog. */
export function ArchivePicker({ contest, contests, selected = [], onClose, onFix }: {
  contest?: Contest
  contests?: Contest[]
  /** The records checked beforehand. */
  selected?: number[]
  onClose: () => void
  /** The administrator wants to correct a task before adding it. */
  onFix: (contest: Contest, archiveId: number) => void
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [targetId, setTargetId] = useState('')
  const target = contest ?? contests?.find((c) => String(c.id) === targetId)
  const targetKey = target?.id ?? 0
  const [search, setSearch] = useState('')
  const q = useSettled(search.trim())
  const [picked, setPicked] = useState<Set<number>>(() => new Set(selected))
  const [variantIds, setVariantIds] = useState<number[] | null>(null)
  const [result, setResult] = useState<ArchiveAddResult | null>(null)
  const variantsQ = useQuery({
    queryKey: ['variants', targetKey],
    queryFn: () => get<VariantAdminData>(`/admin/contests/${targetKey}/variants`),
    enabled: !!target?.variantsEnabled,
  })
  const variants = variantsQ.data?.variants ?? []
  useEffect(() => setVariantIds(null), [targetKey])
  const selectedVariantIds = variantIds ?? (variants[0] ? [variants[0].id] : [])
  const toggleVariant = (id: number) =>
    setVariantIds((prev) => {
      const current = prev ?? (variants[0] ? [variants[0].id] : [])
      return current.includes(id) ? current.filter((v) => v !== id) : [...current, id]
    })
  const variantReady = !target?.variantsEnabled || (selectedVariantIds.length > 0 && !variantsQ.isLoading)
  const list = useQuery({
    queryKey: ['archive', 'list', q, '', 0, targetKey],
    queryFn: () => listArchive(q, '', 0, targetKey),
    placeholderData: keepPreviousData,
  })
  const add = useMutation({
    mutationFn: (ids: number[]) =>
      api<ArchiveAddResult>('POST', `/admin/contests/${targetKey}/tasks/from-archive`, {
        archiveIds: ids,
        variantId: target?.variantsEnabled && selectedVariantIds.length ? selectedVariantIds[0] : null,
        variantIds: target?.variantsEnabled ? selectedVariantIds : [],
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['contest', String(targetKey)] })
      void qc.invalidateQueries({ queryKey: ['archive'] })
      if (res.added.length) notify(t('archive.added', { count: res.added.length }))
      else if (!res.failed.length) notify(t('archive.alreadyAdded'))
      if (res.failed.length) setResult(res)
      else onClose()
    },
    onError: fail,
  })

  return (
    <Dialog open onClose={onClose} maxWidth="lg" fullWidth>
      <DialogTitle>{t('archive.pickTitle')}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          {contests && (
            <TextField select size="small" label={t('archive.pickTarget')} value={targetId} onChange={(e) => setTargetId(e.target.value)} sx={{ maxWidth: 480 }}>
              {contests.map((c) => (
                <MenuItem key={c.id} value={String(c.id)}>
                  {c.title} · {t(`contest.kind.${c.kind}`)} · {fmt.dateTime(c.startsAt)}
                </MenuItem>
              ))}
            </TextField>
          )}
          {target ? (
            result ? (
              <Alert severity="warning">
                <Typography variant="subtitle2">{t('archive.notAdded')}</Typography>
                {result.failed.map((f) => (
                  <Stack key={f.archiveId} direction="row" spacing={1} useFlexGap sx={{ mt: 1, alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
                    <Typography variant="body2" sx={{ flex: '1 1 220px', minWidth: 0 }}>
                      <b>{f.title || `#${f.archiveId}`}</b> — {errorText(t, new ApiError(400, f.code, f.detail))}
                    </Typography>
                    <Button size="small" variant="outlined" onClick={() => onFix(target, f.archiveId)}>
                      {t('archive.fixAndAdd')}
                    </Button>
                  </Stack>
                ))}
              </Alert>
            ) : (
              <>
                {target.variantsEnabled && (
                  <>
                    {variants.length === 0 && !variantsQ.isLoading ? (
                      <Alert severity="warning">{t('variants.addFirst')}</Alert>
                    ) : (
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
                                  size="small"
                                  checked={selectedVariantIds.includes(v.id)}
                                  disabled={variantsQ.isLoading}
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
                    )}
                  </>
                )}
                <Typography variant="body2" color="text.secondary">
                  {t('archive.pickHint')}
                </Typography>
                <TextField size="small" label={t('archive.search')} value={search} onChange={(e) => setSearch(e.target.value)} fullWidth />
                {list.error ? (
                  <Alert severity="error">{errorText(t, list.error)}</Alert>
                ) : list.isLoading ? (
                  <Loading inline />
                ) : (
                  <TableContainer sx={{ maxHeight: '50vh' }}>
                    <Table size="small" stickyHeader>
                      <TableHead>
                        <TableRow>
                          <TableCell padding="checkbox" />
                          <TableCell>{t('common.name')}</TableCell>
                          <TableCell>{t('admin.kind')}</TableCell>
                          <TableCell align="right">{t('admin.points')}</TableCell>
                          <TableCell>{t('archive.schema')}</TableCell>
                        </TableRow>
                      </TableHead>
                      <TableBody>
                        {list.data?.map((a) => {
                          const why = reason(a, target, selectedVariantIds)
                          return (
                            <TableRow key={a.id} hover selected={picked.has(a.id)} sx={why ? { opacity: 0.55 } : undefined}>
                              <TableCell padding="checkbox">
                                <Checkbox
                                  size="small"
                                  disabled={!!why || add.isPending}
                                  checked={picked.has(a.id)}
                                  onChange={() => setPicked((prev) => toggle(prev, a.id))}
                                  slotProps={{ input: { 'aria-label': a.title } }}
                                />
                              </TableCell>
                              <TableCell>
                                {a.title}
                                <Typography variant="body2" color="text.secondary" sx={excerpt}>
                                  {a.statement}
                                </Typography>
                              </TableCell>
                              <TableCell sx={{ whiteSpace: 'nowrap' }}>
                                <KindCell task={a} />
                              </TableCell>
                              <TableCell align="right">{a.points}</TableCell>
                              <TableCell>
                                <SchemaCell task={a} contest={target} variantIds={selectedVariantIds} />
                              </TableCell>
                            </TableRow>
                          )
                        })}
                        {list.data?.length === 0 && (
                          <TableRow>
                            <TableCell colSpan={5} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                              {t('archive.nothing')}
                            </TableCell>
                          </TableRow>
                        )}
                      </TableBody>
                    </Table>
                  </TableContainer>
                )}
              </>
            )
          ) : (
            <Typography variant="body2" color="text.secondary">
              {t('archive.pickTargetHint')}
            </Typography>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{result ? t('common.close') : t('common.cancel')}</Button>
        {!result && (
          <Button variant="contained" startIcon={<UnarchiveIcon />} disabled={!target || !variantReady || add.isPending || picked.size === 0} onClick={() => add.mutate([...picked])}>
            {t('archive.addSelected', { count: picked.size })}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  )
}

/** Shows a task of the archive: the condition and the reference scripts, read-only. */
function ArchiveViewDialog({ id, onAdd, onClose }: { id: number; onAdd: () => void; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['archive', 'entry', id], queryFn: () => get<ArchiveTask>(`/admin/archive/${id}`) })
  const a = q.data
  const label = { variant: 'subtitle2', sx: { mt: 1, mb: 0.5 } } as const
  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>{a?.title}</DialogTitle>
      <DialogContent dividers>
        {q.error ? (
          <Alert severity="error">{errorText(t, q.error)}</Alert>
        ) : !a ? (
          <Loading inline />
        ) : (
          <Stack spacing={2}>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
              <Chip size="small" label={t(`task.kindShort.${a.kind}`)} />
              <Chip size="small" label={t('task.points', { count: a.points })} />
              {(a.kind === 'text' || a.kind === 'script') && (
                <Chip size="small" variant="outlined" label={t(a.manual ? 'admin.checkedByJury' : 'admin.checkedAuto')} />
              )}
              {a.kind === 'choice' && (
                <Chip size="small" variant="outlined" label={t(a.multiple ? 'admin.multipleChoiceShort' : 'admin.singleChoiceShort')} />
              )}
            </Stack>
            <Typography variant="body2" color="text.secondary">
              {t('archive.from')}: {a.contestTitle} · {t(`contest.kind.${a.contestKind}`)}
              {a.schemaId !== null && ` · ${t('archive.schema')}: ${a.schemaName ?? t('archive.schemaDeleted')}`}
            </Typography>
            <Typography sx={{ whiteSpace: 'pre-wrap' }}>{a.statement}</Typography>
            {a.kind === 'choice' && (
              <Box>
                <Typography {...label}>{t('admin.answerOptions')}</Typography>
                <Stack spacing={1}>
                  {(a.options ?? []).map((o, i) => (
                    <Stack key={i} direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                      <Typography sx={{ flex: '1 1 200px', minWidth: 0 }}>{o.text}</Typography>
                      {o.correct && <Chip size="small" color="success" variant="outlined" label={t('admin.correctOption')} />}
                    </Stack>
                  ))}
                </Stack>
              </Box>
            )}
            {a.kind === 'sql' &&
              dbmsList
                .filter((d) => a.solutions?.[d])
                .map((d) => (
                  <Box key={d}>
                    <Typography {...label}>{t('admin.solutionFor', { dbms: t(`dbms.${d}`) })}</Typography>
                    <SqlEditor value={a.solutions![d]!} dialect={d} readOnly minHeight={80} maxHeight={300} />
                  </Box>
                ))}
            {a.kind === 'script' &&
              dbmsList
                .filter((d) => a.solutions?.[d] || a.checks?.[d])
                .map((d) => (
                  <Box key={d}>
                    {a.solutions?.[d] && (
                      <>
                        <Typography {...label}>{t('admin.referenceScript', { dbms: t(`dbms.${d}`) })}</Typography>
                        <SqlEditor value={a.solutions[d]} dialect={d} readOnly minHeight={80} maxHeight={300} />
                      </>
                    )}
                    {a.checks?.[d] && (
                      <>
                        <Typography {...label}>{t('admin.checkScript', { dbms: t(`dbms.${d}`) })}</Typography>
                        <SqlEditor value={a.checks[d]} dialect={d} readOnly minHeight={80} maxHeight={300} />
                      </>
                    )}
                  </Box>
                ))}
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.close')}</Button>
        <Button variant="contained" startIcon={<UnarchiveIcon />} disabled={!a} onClick={onAdd}>
          {t('archive.addTo')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default function Archive() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { fail } = useNotify()
  const [search, setSearch] = useState('')
  const q = useSettled(search.trim())
  const [kind, setKind] = useState('')
  const [schemaId, setSchemaId] = useState('')
  const [page, setPage] = useState(0)
  const [picked, setPicked] = useState<Set<number>>(() => new Set())
  const [viewing, setViewing] = useState<number | null>(null)
  const [adding, setAdding] = useState<number[] | null>(null) // the records to add; null: the dialog is closed
  const schema = Number(schemaId)
  const list = useQuery({
    queryKey: ['archive', 'list', q, kind, schema, 0],
    queryFn: () => listArchive(q, kind, schema, 0),
    placeholderData: keepPreviousData,
  })
  const schemas = useQuery({ queryKey: ['schemas'], queryFn: () => get<DbSchema[]>('/admin/schemas') })
  const contests = useQuery({ queryKey: ['contests'], queryFn: () => get<{ contests: Contest[] }>('/contests') })
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/archive/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['archive'] }),
    onError: fail,
  })
  useEffect(() => setPage(0), [q, kind, schemaId])

  const rows = list.data ?? []
  const visible = rows.slice(page * pageSize, (page + 1) * pageSize)
  const onPage = visible.map((a) => a.id)
  const allPicked = onPage.length > 0 && onPage.every((id) => picked.has(id))

  return (
    <Stack spacing={2}>
      <Box>
        <Typography variant="h4">{t('nav.archive')}</Typography>
        <Typography variant="body2" color="text.secondary">
          {t('archive.about')}
        </Typography>
      </Box>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
        <TextField size="small" label={t('archive.search')} value={search} onChange={(e) => setSearch(e.target.value)} sx={{ flexGrow: 1 }} />
        <TextField select size="small" label={t('admin.kind')} value={kind} onChange={(e) => setKind(e.target.value)} sx={{ minWidth: { xs: 0, sm: 200 }, width: { xs: '100%', sm: 'auto' } }}>
          <MenuItem value="">{t('common.all')}</MenuItem>
          {kinds.map((k) => (
            <MenuItem key={k} value={k}>
              {t(`task.kindShort.${k}`)}
            </MenuItem>
          ))}
        </TextField>
        <TextField select size="small" label={t('archive.schema')} value={schemaId} onChange={(e) => setSchemaId(e.target.value)} sx={{ minWidth: { xs: 0, sm: 200 }, width: { xs: '100%', sm: 'auto' } }}>
          <MenuItem value="">{t('common.all')}</MenuItem>
          {schemas.data?.map((s) => (
            <MenuItem key={s.id} value={String(s.id)}>
              {s.name}
            </MenuItem>
          ))}
        </TextField>
        <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
          <Button variant="outlined" startIcon={<UnarchiveIcon />} disabled={picked.size === 0} onClick={() => setAdding([...picked])}>
            {t('archive.addTo')}
          </Button>
        </Box>
      </Stack>
      {list.error ? (
        <Alert severity="error">{errorText(t, list.error)}</Alert>
      ) : list.isLoading ? (
        <Loading />
      ) : (
        <Paper variant="outlined">
          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell padding="checkbox">
                    <Checkbox
                      size="small"
                      checked={allPicked}
                      indeterminate={!allPicked && onPage.some((id) => picked.has(id))}
                      disabled={onPage.length === 0}
                      onChange={() =>
                        setPicked(allPicked ? new Set([...picked].filter((id) => !onPage.includes(id))) : new Set([...picked, ...onPage]))
                      }
                      slotProps={{ input: { 'aria-label': t('common.all') } }}
                    />
                  </TableCell>
                  <TableCell>{t('common.name')}</TableCell>
                  <TableCell>{t('admin.kind')}</TableCell>
                  <TableCell align="right">{t('admin.points')}</TableCell>
                  <TableCell>{t('archive.schema')}</TableCell>
                  <TableCell>{t('archive.from')}</TableCell>
                  <TableCell>{t('archive.updatedAt')}</TableCell>
                  <TableCell />
                </TableRow>
              </TableHead>
              <TableBody>
                {visible.map((a) => (
                  <TableRow key={a.id} hover selected={picked.has(a.id)}>
                    <TableCell padding="checkbox">
                      <Checkbox
                        size="small"
                        checked={picked.has(a.id)}
                        onChange={() => setPicked((prev) => toggle(prev, a.id))}
                        slotProps={{ input: { 'aria-label': a.title } }}
                      />
                    </TableCell>
                    <TableCell>
                      {a.title}
                      <Typography variant="body2" color="text.secondary" sx={excerpt}>
                        {a.statement}
                      </Typography>
                    </TableCell>
                    <TableCell>
                      <KindCell task={a} />
                    </TableCell>
                    <TableCell align="right">{a.points}</TableCell>
                    <TableCell>
                      <SchemaCell task={a} />
                    </TableCell>
                    <TableCell>
                      {a.contestTitle}
                      <Typography variant="body2" color="text.secondary">
                        {t(`contest.kind.${a.contestKind}`)}
                      </Typography>
                    </TableCell>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTime(a.updatedAt)}</TableCell>
                    <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                      <Tooltip title={t('archive.view')}>
                        <IconButton size="small" onClick={() => setViewing(a.id)} aria-label={t('archive.view')}>
                          <VisibilityIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                      <Tooltip title={t('archive.delete')}>
                        <IconButton
                          size="small"
                          onClick={() => window.confirm(t('archive.deleteConfirm', { name: a.title })) && remove.mutate(a.id)}
                          aria-label={t('archive.delete')}
                        >
                          <DeleteIcon fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    </TableCell>
                  </TableRow>
                ))}
                {rows.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={8} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                      {t(q || kind || schema ? 'archive.nothing' : 'archive.empty')}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </TableContainer>
          <TablePagination
            component="div"
            count={rows.length}
            page={page}
            onPageChange={(_, p) => setPage(p)}
            rowsPerPage={pageSize}
            rowsPerPageOptions={[pageSize]}
          />
        </Paper>
      )}
      {viewing !== null && (
        <ArchiveViewDialog
          id={viewing}
          onClose={() => setViewing(null)}
          onAdd={() => {
            setAdding([viewing])
            setViewing(null)
          }}
        />
      )}
      {adding && (
        <ArchivePicker
          contests={contests.data?.contests}
          selected={adding}
          onClose={() => setAdding(null)}
          onFix={(c, archiveId) => navigate(`/admin/contests/${c.id}?from-archive=${archiveId}`)}
        />
      )}
    </Stack>
  )
}
