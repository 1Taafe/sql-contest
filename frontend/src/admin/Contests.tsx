import { useState } from 'react'
import { Link as RouterLink, useNavigate } from 'react-router-dom'
import {
  Alert, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, Link, MenuItem, Paper, Stack,
  Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import ListAltIcon from '@mui/icons-material/ListAlt'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Contest, type ContestKind, type DbSchema } from '../api'
import { contestState, errorText, toLocalInput, useFormat, useMe, useNotify, useNow } from '../util'
import { Loading } from '../App'

export function ContestDialog({ contest, kind: initialKind = 'olympiad', onClose }: { contest: Contest | null; kind?: ContestKind; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { notify, fail } = useNotify()
  const { proctorRetentionDays } = useMe()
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
  const [proctorInterval, setProctorInterval] = useState(String(contest?.proctoringIntervalSec ?? 25))
  const schemas = useQuery({ queryKey: ['schemas'], queryFn: () => get<DbSchema[]>('/admin/schemas') })

  const validDates = startsAt && endsAt && new Date(endsAt) > new Date(startsAt)
  const attemptsNum = Number(attempts)
  const validAttempts = kind !== 'exam' || attempts.trim() === '' || (Number.isInteger(attemptsNum) && attemptsNum >= 1 && attemptsNum <= 1000)
  const intervalNum = Number(proctorInterval)
  const validProctorInterval = !proctoringEnabled || (proctorInterval.trim() !== '' && Number.isInteger(intervalNum) && intervalNum >= 5 && intervalNum <= 300)
  const save = useMutation({
    mutationFn: () =>
      api<{ id: number; warnings?: string[] }>(contest ? 'PUT' : 'POST', contest ? `/admin/contests/${contest.id}` : '/admin/contests', {
        kind,
        maxAttempts: kind === 'exam' && attempts.trim() ? attemptsNum : null,
        variantsEnabled: kind === 'exam' && variantsEnabled,
        proctoringEnabled,
        proctoringIntervalSec: Number.isInteger(intervalNum) && intervalNum >= 5 && intervalNum <= 300 ? intervalNum : 25,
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
                    disabled={!!contest && contest.variants > 0}
                    onChange={(e) => setVariantsEnabled(e.target.checked)}
                  />
                }
                label={t('admin.variantsEnabled')}
              />
              <Typography variant="body2" color="text.secondary">
                {t(contest && contest.variants > 0 ? 'admin.variantsLockedHint' : variantsEnabled ? 'admin.variantsEnabledHint' : 'admin.variantsDisabledHint')}
              </Typography>
            </>
          )}
          <FormControlLabel
            control={<Switch checked={proctoringEnabled} onChange={(e) => setProctoringEnabled(e.target.checked)} />}
            label={t('admin.proctoringEnabled')}
          />
          {proctoringEnabled && (
            <TextField
              label={t('admin.proctoringInterval')}
              type="number"
              value={proctorInterval}
              onChange={(e) => setProctorInterval(e.target.value)}
              error={!validProctorInterval}
              helperText={validProctorInterval ? t('admin.proctoringIntervalHint', { days: proctorRetentionDays }) : t('errors.invalid_proctoring_interval')}
              slotProps={{ htmlInput: { min: 5, max: 300 }, inputLabel: { shrink: true } }}
              sx={{ maxWidth: 360 }}
            />
          )}
          <Typography variant="body2" color="text.secondary">
            {t(proctoringEnabled ? 'admin.proctoringEnabledHint' : 'admin.proctoringDisabledHint')}
          </Typography>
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
          disabled={save.isPending || !title.trim() || !validDates || !validAttempts || !validProctorInterval}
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
  const { fail } = useNotify()
  const [editing, setEditing] = useState<Contest | null | undefined>(undefined) // undefined: closed, null: new
  const q = useQuery({ queryKey: ['contests'], queryFn: () => get<{ contests: Contest[] }>('/contests') })
  const list = q.data?.contests.filter((c) => c.kind === kind)
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/contests/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['contests'] }),
    onError: fail,
  })

  return (
    <Stack spacing={2}>
      <Stack direction="row" sx={{ alignItems: 'center' }}>
        <Typography variant="h4" sx={{ flexGrow: 1 }}>
          {t(kind === 'exam' ? 'nav.exams' : 'nav.contests')}
        </Typography>
        <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing(null)}>
          {t('admin.createContest', { context: kind })}
        </Button>
      </Stack>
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
                    <Stack direction="row" spacing={1}>
                      <Chip size="small" label={t(`admin.states.${contestState(c, now)}`)} color={contestState(c, now) === 'running' ? 'success' : 'default'} />
                      {c.variantsEnabled && <Chip size="small" color="secondary" variant="outlined" label={t('admin.variantsBadge')} />}
                      {c.proctoringEnabled && <Chip size="small" color="warning" variant="outlined" label={t('admin.proctoringBadge')} />}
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
