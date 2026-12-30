import { useState } from 'react'
import { Link as RouterLink, useNavigate } from 'react-router-dom'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, Link, MenuItem, Paper, Stack,
  Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import ListAltIcon from '@mui/icons-material/ListAlt'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Contest, type ContestKind, type DbSchema, type ProctorMode, type SystemStatus } from '../api'
import { contestState, errorText, toLocalInput, useFormat, useNotify, useNow } from '../util'
import { Loading } from '../App'
import PageHeader from '../components/PageHeader'

export function ContestDialog({ contest, kind: initialKind = 'olympiad', onClose }: { contest: Contest | null; kind?: ContestKind; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { notify, fail } = useNotify()
  const defaultStart = () => {
    const d = new Date(Date.now() + 24 * 3600 * 1000)
    d.setMinutes(0, 0, 0)
    return d
  }
  const [title, setTitle] = useState(contest?.title ?? '')
  const [description, setDescription] = useState(contest?.description ?? '')
  const [schemaId, setSchemaId] = useState(contest?.schemaId ? String(contest.schemaId) : '')
  const [startsAt, setStartsAt] = useState(toLocalInput(contest?.startsAt ?? defaultStart().toISOString()))
  const [endsAt, setEndsAt] = useState(toLocalInput(contest?.endsAt ?? new Date(defaultStart().getTime() + 3 * 3600 * 1000).toISOString()))
  const [isPublished, setPublished] = useState(contest?.isPublished ?? false)
  const [kind, setKind] = useState<ContestKind>(contest?.kind ?? initialKind)
  const [attempts, setAttempts] = useState(contest?.maxAttempts ? String(contest.maxAttempts) : '')
  const [variantsEnabled, setVariantsEnabled] = useState(contest?.variantsEnabled ?? false)
  const [proctoringEnabled, setProctoringEnabled] = useState(contest?.proctoringEnabled ?? false)
  const [proctorMode, setProctorMode] = useState<ProctorMode>(contest?.proctoringMode ?? 'snapshots')
  const [proctorInterval, setProctorInterval] = useState(String(contest?.proctoringIntervalSec ?? 25))
  const [proctorQuality, setProctorQuality] = useState(contest?.proctoringQuality ?? '')
  const [dynamicScoring, setDynamicScoring] = useState(contest?.dynamicScoring ?? false)
  const [dynamicRates, setDynamicRates] = useState<string[]>(() =>
    contest?.dynamicRates?.length === 4 ? contest.dynamicRates.map(String) : ['100', '80', '60', '50'],
  )
  const schemas = useQuery({ queryKey: ['schemas'], queryFn: () => get<DbSchema[]>('/admin/schemas') })
  const status = useQuery({ queryKey: ['status'], queryFn: () => get<SystemStatus>('/admin/status'), staleTime: 30_000 })

  const validDates = startsAt && endsAt && new Date(endsAt) > new Date(startsAt)
  const attemptsNum = Number(attempts)
  const validAttempts = kind !== 'exam' || attempts.trim() === '' || (Number.isInteger(attemptsNum) && attemptsNum >= 1 && attemptsNum <= 1000)
  const intervalNum = Number(proctorInterval)
  const validProctorInterval = !proctoringEnabled || proctorMode !== 'snapshots' ||
    (proctorInterval.trim() !== '' && Number.isInteger(intervalNum) && intervalNum >= 5 && intervalNum <= 300)
  const presetLabel = (key: string) => {
    const preset = status.data?.proctorVideoQuality.presets.find((p) => p.key === key)
    if (!preset) return key
    return t(`status.proctorVideoPreset.${preset.key}`, {
      width: preset.width, height: preset.height, fps: preset.fps,
      kbps: Math.round(preset.bitrate / 1000),
      defaultValue: `${preset.width}×${preset.height}, ${preset.fps} fps, ${Math.round(preset.bitrate / 1000)} кбит/с`,
    })
  }
  const parsedRates = dynamicRates.map(Number)
  const validRates =
    parsedRates.length === 4 &&
    dynamicRates.every((v) => v.trim() !== '') &&
    parsedRates.every((r, i) => Number.isInteger(r) && r >= 50 && r <= 100 && (i === 0 || r <= parsedRates[i - 1]))
  const ratesForSave = validRates ? parsedRates : [100, 80, 60, 50]
  const save = useMutation({
    mutationFn: () =>
      api<{ id: number; warnings?: string[] }>(contest ? 'PUT' : 'POST', contest ? `/admin/contests/${contest.id}` : '/admin/contests', {
        kind,
        maxAttempts: kind === 'exam' && attempts.trim() ? attemptsNum : null,
        variantsEnabled: kind === 'exam' && variantsEnabled,
        proctoringEnabled,
        proctoringMode: proctoringEnabled ? proctorMode : 'snapshots',
        proctoringIntervalSec: Number.isInteger(intervalNum) && intervalNum >= 5 && intervalNum <= 300 ? intervalNum : 25,
        proctoringQuality: proctoringEnabled ? proctorQuality : '',
        dynamicScoring,
        dynamicRates: dynamicScoring ? ratesForSave : contest?.dynamicRates?.length === 4 ? contest.dynamicRates : [100, 80, 60, 50],
        title,
        description,
        schemaId: schemaId ? Number(schemaId) : null,
        startsAt: new Date(startsAt).toISOString(),
        endsAt: new Date(endsAt).toISOString(),
        isPublished,
      }),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['contests'] })
      void qc.invalidateQueries({ queryKey: ['contest', String(res.id)] })
      if (res.warnings?.length) notify(res.warnings.join('\n'), 'warning')
      onClose()
      if (!contest) navigate(`/admin/contests/${res.id}`)
    },
    onError: fail,
  })

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t(contest ? 'admin.editContest' : 'admin.createContest', { context: kind })}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <TextField select label={t('admin.contestKind')} value={kind} onChange={(e) => setKind(e.target.value as ContestKind)} helperText={t(`admin.kindHint.${kind}`)}>
            <MenuItem value="olympiad">{t('contest.kind.olympiad')}</MenuItem>
            <MenuItem value="exam">{t('contest.kind.exam')}</MenuItem>
          </TextField>
          <TextField label={t('common.name')} value={title} onChange={(e) => setTitle(e.target.value)} required autoFocus />
          <TextField label={t('common.description')} value={description} onChange={(e) => setDescription(e.target.value)} multiline minRows={3} maxRows={10} />
          <TextField
            select
            label={t('admin.schema')}
            value={schemaId}
            onChange={(e) => setSchemaId(e.target.value)}
            helperText={schemas.data?.length === 0 ? t('admin.noSchemas') : t('admin.schemaHint')}
          >
            <MenuItem value="">{t('admin.withoutSchema')}</MenuItem>
            {schemas.data?.map((s) => (
              <MenuItem key={s.id} value={String(s.id)}>
                {s.name}
              </MenuItem>
            ))}
          </TextField>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField
              label={t('admin.startsAt')}
              type="datetime-local"
              value={startsAt}
              onChange={(e) => setStartsAt(e.target.value)}
              fullWidth
              slotProps={{ inputLabel: { shrink: true } }}
            />
            <TextField
              label={t('admin.endsAt')}
              type="datetime-local"
              value={endsAt}
              onChange={(e) => setEndsAt(e.target.value)}
              fullWidth
              error={!validDates}
              helperText={validDates ? ' ' : t('errors.invalid_dates')}
              slotProps={{ inputLabel: { shrink: true } }}
            />
          </Stack>
          {kind === 'exam' && (
            <TextField
              label={t('admin.maxAttempts')}
              type="number"
              value={attempts}
              onChange={(e) => setAttempts(e.target.value)}
              error={!validAttempts}
              helperText={t('admin.maxAttemptsHint')}
              placeholder={t('admin.unlimited')}
              slotProps={{ htmlInput: { min: 1, max: 1000 }, inputLabel: { shrink: true } }}
              sx={{ maxWidth: 360 }}
            />
          )}
          {kind === 'exam' && (
            <>
              <FormControlLabel
                control={
                  <Switch
                    checked={variantsEnabled}
                    disabled={!!contest && (contest.variants ?? 0) > 0}
                    onChange={(e) => setVariantsEnabled(e.target.checked)}
                  />
                }
                label={t('admin.variantsEnabled')}
              />
              <Typography variant="body2" color="text.secondary">
                {t(contest && (contest.variants ?? 0) > 0 ? 'admin.variantsLockedHint' : variantsEnabled ? 'admin.variantsEnabledHint' : 'admin.variantsDisabledHint')}
              </Typography>
            </>
          )}
          <FormControlLabel
            control={<Switch checked={proctoringEnabled} onChange={(e) => setProctoringEnabled(e.target.checked)} />}
            label={t('admin.proctoringEnabled')}
          />
          {proctoringEnabled && (
            <TextField
              select
              label={t('admin.proctoringMode')}
              value={proctorMode}
              onChange={(e) => setProctorMode(e.target.value as ProctorMode)}
              helperText={t(`admin.proctoringModeHint.${proctorMode}`)}
            >
              <MenuItem value="snapshots">{t('admin.proctoringModeSnapshots')}</MenuItem>
              <MenuItem value="video">{t('admin.proctoringModeVideo')}</MenuItem>
              <MenuItem value="live">{t('admin.proctoringModeLive')}</MenuItem>
            </TextField>
          )}
          {proctoringEnabled && proctorMode !== 'snapshots' && (
            <TextField
              select
              label={t('admin.proctoringQuality')}
              value={proctorQuality}
              onChange={(e) => setProctorQuality(e.target.value)}
              helperText={t('admin.proctoringQualityHint')}
            >
              <MenuItem value="">
                {status.data?.proctorVideoQuality.quality
                  ? t('admin.proctoringQualityDefaultValue', { quality: presetLabel(status.data.proctorVideoQuality.quality) })
                  : t('admin.proctoringQualityDefault')}
              </MenuItem>
              {(status.data?.proctorVideoQuality.presets ?? []).map((preset) => (
                <MenuItem key={preset.key} value={preset.key}>{presetLabel(preset.key)}</MenuItem>
              ))}
            </TextField>
          )}
          {proctoringEnabled && proctorMode === 'snapshots' && (
            <TextField
              label={t('admin.proctoringInterval')}
              type="number"
              value={proctorInterval}
              onChange={(e) => setProctorInterval(e.target.value)}
              error={!validProctorInterval}
              helperText={validProctorInterval ? t('admin.proctoringIntervalHint') : t('errors.invalid_proctoring_interval')}
              slotProps={{ htmlInput: { min: 5, max: 300 }, inputLabel: { shrink: true } }}
              sx={{ maxWidth: 360 }}
            />
          )}
          <Typography variant="body2" color="text.secondary">
            {t(proctoringEnabled ? 'admin.proctoringEnabledHint' : 'admin.proctoringDisabledHint')}
          </Typography>
          <FormControlLabel
            control={<Switch checked={dynamicScoring} onChange={(e) => setDynamicScoring(e.target.checked)} />}
            label={t('admin.dynamicScoring')}
          />
          <Typography variant="body2" color="text.secondary">
            {t(dynamicScoring ? 'admin.dynamicScoringEnabledHint' : 'admin.dynamicScoringDisabledHint')}
          </Typography>
          {dynamicScoring && (
            <Box>
              <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'repeat(2, minmax(0, 1fr))', sm: 'repeat(4, minmax(0, 1fr))' } }}>
                {(['first', 'second', 'third', 'rest'] as const).map((key, i) => (
                  <TextField
                    key={key}
                    size="small"
                    label={t(`admin.dynamicRate.${key}`)}
                    type="number"
                    value={dynamicRates[i]}
                    onChange={(e) => setDynamicRates((prev) => prev.map((v, j) => (j === i ? e.target.value : v)))}
                    error={!validRates}
                    slotProps={{ htmlInput: { min: 50, max: 100 }, inputLabel: { shrink: true } }}
                  />
                ))}
              </Box>
              <Typography variant="caption" color={validRates ? 'text.secondary' : 'error'}>
                {t(validRates ? 'admin.dynamicRatesHint' : 'errors.invalid_dynamic_rates')}
              </Typography>
            </Box>
          )}
          <FormControlLabel control={<Switch checked={isPublished} onChange={(e) => setPublished(e.target.checked)} />} label={t('admin.published')} />
          <Typography variant="body2" color="text.secondary">
            {t('admin.publishedHint', { context: kind })}
          </Typography>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button
          variant="contained"
          disabled={save.isPending || !title.trim() || !validDates || !validAttempts || !validProctorInterval || (dynamicScoring && !validRates)}
          onClick={() => save.mutate()}
        >
          {t('common.save')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

/** The contests of one kind: olympiads or exams (control works). */
export default function Contests({ kind }: { kind: ContestKind }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const now = useNow()
  const { notify, fail } = useNotify()
  const [editing, setEditing] = useState<Contest | null | undefined>(undefined) // undefined: closed, null: new
  const q = useQuery({ queryKey: ['contests'], queryFn: () => get<{ contests: Contest[] }>('/contests') })
  const list = q.data?.contests.filter((c) => c.kind === kind)
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/contests/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['contests'] }),
    onError: fail,
  })
  const copy = useMutation({
    mutationFn: (id: number) => api<{ id: number; title: string }>('POST', `/admin/contests/${id}/copy`, {}),
    onSuccess: (res) => {
      notify(t('admin.contestCopied', { name: res.title }))
      void qc.invalidateQueries({ queryKey: ['contests'] })
    },
    onError: fail,
  })

  return (
    <Stack spacing={2}>
      <PageHeader
        title={<Typography variant="h4">{t(kind === 'exam' ? 'nav.exams' : 'nav.contests')}</Typography>}
        actions={
          <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing(null)}>
            {t('admin.createContest', { context: kind })}
          </Button>
        }
      />
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading ? (
        <Loading />
      ) : (
        <TableContainer component={Paper} variant="outlined">
          <Table>
            <TableHead>
              <TableRow>
                <TableCell>{t('common.name')}</TableCell>
                <TableCell>{t('admin.startsAt')}</TableCell>
                <TableCell>{t('admin.endsAt')}</TableCell>
                <TableCell>{t('admin.state')}</TableCell>
                <TableCell align="right">{t('admin.tasks')}</TableCell>
                <TableCell align="right">{t('admin.participants')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {list?.map((c) => (
                <TableRow key={c.id} hover>
                  <TableCell>
                    <Link component={RouterLink} to={`/contests/${c.id}`}>
                      {c.title}
                    </Link>
                  </TableCell>
                  <TableCell>{fmt.dateTime(c.startsAt)}</TableCell>
                  <TableCell>{fmt.dateTime(c.endsAt)}</TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
                      <Chip size="small" label={t(`admin.states.${contestState(c, now)}`)} color={contestState(c, now) === 'running' ? 'success' : 'default'} />
                      {c.variantsEnabled && <Chip size="small" color="secondary" variant="outlined" label={t('admin.variantsBadge')} />}
                      {c.proctoringEnabled && (
                        <Chip
                          size="small"
                          color="warning"
                          variant="outlined"
                          label={t(c.proctoringMode === 'live' ? 'admin.proctoringBadgeLive' : c.proctoringMode === 'video' ? 'admin.proctoringBadgeVideo' : 'admin.proctoringBadge')}
                        />
                      )}
                      {c.dynamicScoring && <Chip size="small" color="info" variant="outlined" label={t('admin.dynamicScoringBadge')} />}
                      {!c.isPublished && <Chip size="small" variant="outlined" label={t('contest.draft')} />}
                    </Stack>
                  </TableCell>
                  <TableCell align="right">{c.taskCount}</TableCell>
                  <TableCell align="right">{c.participants}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title={t('admin.tasks')}>
                      <IconButton component={RouterLink} to={`/admin/contests/${c.id}`}>
                        <ListAltIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t('common.edit')}>
                      <IconButton onClick={() => setEditing(c)}>
                        <EditIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t('admin.copyContest')}>
                      <IconButton disabled={copy.isPending} onClick={() => copy.mutate(c.id)} aria-label={t('admin.copyContest')}>
                        <ContentCopyIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t('common.delete')}>
                      <IconButton onClick={() => window.confirm(t('admin.deleteContestConfirm', { name: c.title, context: kind })) && remove.mutate(c.id)}>
                        <DeleteIcon />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {list?.length === 0 && (
                <TableRow>
                  <TableCell colSpan={7} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                    {t('admin.noContests', { context: kind })}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      )}
      {editing !== undefined && <ContestDialog contest={editing} kind={kind} onClose={() => setEditing(undefined)} />}
    </Stack>
  )
}
