import { lazy, Suspense, useEffect, useState } from 'react'
import { Link as RouterLink, useNavigate, useParams } from 'react-router-dom'
import { Alert, AlertTitle, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Paper, Stack, Tab, Tabs, Typography } from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import StopCircleIcon from '@mui/icons-material/StopCircle'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, serverNow, type Contest, type ContestDetail, type Dbms, type LeaderboardData } from '../api'
import { contestState, errorText, useFormat, useMe, useNotify, useNow, type ContestState } from '../util'
import { Loading } from '../App'
import SchemaDiagram from '../components/SchemaDiagram'
import { withSchemaDiagram } from '../schema'
import ProctorGate from '../components/ProctorGate'
import PageHeader from '../components/PageHeader'
import { useProctorCapture } from '../proctor'

const loadTasks = () => import('./contest/Tasks')
const loadLeaderboard = () => import('./contest/Leaderboard')
const loadSubmissions = () => import('./contest/Submissions')
const loadPlagiarism = () => import('./contest/Plagiarism')
const loadProctoring = () => import('./contest/Proctoring')
const Tasks = lazy(loadTasks)
const Leaderboard = lazy(loadLeaderboard)
const Submissions = lazy(loadSubmissions)
const Plagiarism = lazy(loadPlagiarism)
const Proctoring = lazy(loadProctoring)

/** Updates its countdown once a second without re-rendering the whole contest page. */
function CountdownChip({ target, color, labelKey }: {
  target: number
  color: 'success' | 'info'
  labelKey: 'contest.endsIn' | 'contest.startsIn'
}) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const now = useNow()
  return <Chip color={color} label={t(labelKey, { left: fmt.left(target - now) })} sx={{ fontSize: 15, fontWeight: 600 }} />
}

/** Re-check the contest state only when its next start/end boundary arrives. */
function useContestState(contest: Contest | undefined): ContestState {
  const [ticks, setTicks] = useState(0)
  const state = contest ? contestState(contest, serverNow()) : 'upcoming'
  useEffect(() => {
    if (!contest) return
    const now = serverNow()
    const startsAt = new Date(contest.startsAt).getTime()
    const endsAt = new Date(contest.endsAt).getTime()
    const boundary = now < startsAt ? startsAt : now <= endsAt ? endsAt : null
    if (boundary === null) return
    // Wake at the boundary, or hourly for contests scheduled far in the future
    // (setTimeout overflows after ~24 days).
    const delay = Math.min(Math.max(0, boundary - now) + 100, 60 * 60 * 1000)
    const timer = window.setTimeout(() => setTicks((value) => value + 1), delay)
    return () => window.clearTimeout(timer)
  }, [contest, ticks, state])
  return state
}

export default function ContestPage() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { id = '', tab = 'overview' } = useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { user, isStaff, isAdmin } = useMe()
  const { notify, fail } = useNotify()
  const [schemaDbms, setSchemaDbms] = useState<Dbms>('postgres')
  const [finishOpen, setFinishOpen] = useState(false)
  const opensTasks = tab === 'tasks'
  const q = useQuery({
    queryKey: ['contest', id, opensTasks ? 'tasks' : 'overview'],
    queryFn: () => get<ContestDetail>(`/contests/${id}${opensTasks ? '?tasks=1' : ''}`),
    // Switching tabs of the same contest must not clear the contest data for a
    // moment: the proctoring hook would see the contest as gone and stop the
    // participant's screen capture (and alert the organizers).
    placeholderData: (previousData, previousQuery) =>
      previousQuery?.queryKey[0] === 'contest' && previousQuery.queryKey[1] === id ? previousData : undefined,
    refetchInterval: 60_000,
  })
  const contest = q.data?.contest
  const state = useContestState(contest)
  const isParticipant = user?.role === 'participant'
  const blocked = !!q.data?.participationBlocked
  const finished = !!q.data?.participationFinished
  const proctorMode = contest?.proctoringMode ?? 'snapshots'
  const proctor = useProctorCapture(
    Number(id) || 0,
    isParticipant && !!contest && !blocked && !finished && contest.proctoringEnabled && state === 'running',
    contest?.proctoringIntervalSec ?? 25,
    proctorMode,
  )
  const finish = useMutation({
    mutationFn: () => api<{ ok: boolean; finished: boolean }>('POST', `/contests/${id}/finish`, {}),
    onSuccess: () => {
      setFinishOpen(false)
      // The server ended the proctor session quietly; stop capture locally without /proctor/stop.
      proctor.finish()
      notify(t('contest.finishDone'))
      void qc.removeQueries({ queryKey: ['contest', id, 'tasks'] })
      void qc.invalidateQueries({ queryKey: ['contest', id] })
      if (tab === 'tasks') navigate(`/contests/${id}`, { replace: true })
    },
    onError: fail,
  })

  // Load the tasks the moment the contest starts.
  useEffect(() => {
    void qc.invalidateQueries({ queryKey: ['contest', id] })
  }, [state, id, qc])

  // Tasks open once the server sees the active screen capture session.
  useEffect(() => {
    if (proctor.active) void qc.invalidateQueries({ queryKey: ['contest', id] })
  }, [proctor.active, id, qc])

  // If the browser had to restore a session while the capture stayed active,
  // refresh the contest until the server confirms the session again.
  useEffect(() => {
    if (!proctor.active || !q.data?.proctoringRequired) return
    const timer = window.setInterval(() => {
      void qc.invalidateQueries({ queryKey: ['contest', id] })
    }, 3000)
    return () => window.clearInterval(timer)
  }, [proctor.active, q.data?.proctoringRequired, id, qc])

  if (q.isLoading) return <Loading />
  if (q.error || !q.data || !contest) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { tasks, schema } = q.data
  const diagramDbms: Dbms = schema && schema.dbms.includes(schemaDbms) ? schemaDbms : (schema?.dbms[0] ?? 'postgres')
  const shownSchema = schema ? withSchemaDiagram(schema, diagramDbms) : undefined

  // Finished contests hide the tasks from participants and guests.
  const tabs = [
    'overview',
    ...(isStaff || (state !== 'finished' && !blocked && !finished) ? ['tasks'] : []),
    'leaderboard',
    ...(isStaff ? ['submissions', 'plagiarism'] : []),
    ...(isStaff && contest.proctoringEnabled ? ['proctoring'] : []),
  ]
  const current = tabs.includes(tab) ? tab : 'overview'
  const canSubmit = isParticipant && !blocked && !finished && state === 'running' && (!contest.proctoringEnabled || proctor.active)
  const prefetchTab = (name: string) => {
    if (name === 'tasks') {
      void loadTasks()
      void qc.prefetchQuery({
        queryKey: ['contest', id, 'tasks'],
        queryFn: () => get<ContestDetail>(`/contests/${id}?tasks=1`),
        staleTime: 30_000,
      })
    } else if (name === 'leaderboard') {
      void loadLeaderboard()
      void qc.prefetchQuery({
        queryKey: ['leaderboard', contest.id],
        queryFn: () => get<LeaderboardData>(`/contests/${contest.id}/leaderboard`),
        staleTime: 10_000,
      })
    } else if (name === 'submissions') {
      void loadSubmissions()
    } else if (name === 'plagiarism') {
      void loadPlagiarism()
    } else if (name === 'proctoring') {
      void loadProctoring()
    }
  }
  const showBadges =
    contest.kind === 'exam' ||
    !!q.data.variant ||
    (!q.data.variant && contest.variantsEnabled && isStaff) ||
    contest.proctoringEnabled ||
    !contest.isPublished

  return (
    <Stack spacing={2}>
      <PageHeader
        title={
          <Stack spacing={0.75} sx={{ alignItems: 'flex-start' }}>
            <Typography variant="h4">{contest.title}</Typography>
            {showBadges && (
              <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                {contest.kind === 'exam' && <Chip size="small" color="secondary" variant="outlined" label={t('contest.kind.exam')} />}
                {q.data.variant && <Chip size="small" color="secondary" variant="outlined" label={t('contest.variant', { name: q.data.variant.title })} />}
                {!q.data.variant && contest.variantsEnabled && isStaff && (
                  <Chip size="small" color="secondary" variant="outlined" label={t('admin.variantsBadge')} />
                )}
                {contest.proctoringEnabled && <Chip size="small" color="warning" variant="outlined" label={t('proctor.badge')} />}
                {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
              </Stack>
            )}
            <Typography color="text.secondary">
              {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
              {contest.maxAttempts != null && ` · ${t('contest.attemptsLimit', { count: contest.maxAttempts })}`}
            </Typography>
          </Stack>
        }
        actions={
          <>
            {isParticipant && state === 'running' && !blocked && !finished && (
              <Button color="error" variant="outlined" startIcon={<StopCircleIcon />} onClick={() => setFinishOpen(true)}>
                {t('contest.finish')}
              </Button>
            )}
            {state === 'running' && <CountdownChip target={new Date(contest.endsAt).getTime()} color="success" labelKey="contest.endsIn" />}
            {state === 'upcoming' && <CountdownChip target={new Date(contest.startsAt).getTime()} color="info" labelKey="contest.startsIn" />}
            {state === 'finished' && <Chip label={t('contest.finished', { context: contest.kind })} />}
            {isAdmin && (
              <Button component={RouterLink} to={`/admin/contests/${contest.id}`} startIcon={<EditIcon />} variant="outlined">
                {t('contest.manage')}
              </Button>
            )}
          </>
        }
      />

      {q.data.resetMessage && (
        <Alert severity="warning">
          <AlertTitle>{t('contest.resetMessageTitle')}</AlertTitle>
          <Typography sx={{ whiteSpace: 'pre-wrap' }}>{q.data.resetMessage.message}</Typography>
          {blocked && (
            <Typography variant="body2" sx={{ mt: 1 }}>
              {t('contest.participationBlocked')}
            </Typography>
          )}
        </Alert>
      )}

      {finished && <Alert severity="info">{t('contest.participationFinished')}</Alert>}

      {isParticipant && !blocked && !finished && contest.proctoringEnabled && state === 'running' && current !== 'tasks' && (proctor.stoppedWarning || proctor.errorCode) && (
        <Alert
          severity={proctor.stoppedWarning ? 'error' : 'warning'}
          action={
            <Button color="inherit" size="small" onClick={() => navigate(`/contests/${id}/tasks`)}>
              {t('proctor.goToTasks')}
            </Button>
          }
        >
          {proctor.stoppedWarning
            ? `${t('proctor.statusStopped')}. ${t('proctor.stoppedWarning')}`
            : t(`errors.${proctor.errorCode}`, { defaultValue: t('errors.unknown', { code: proctor.errorCode }) })}
        </Alert>
      )}

      <Tabs value={current} onChange={(_, v) => navigate(`/contests/${id}/${v}`)} variant="scrollable" sx={{ borderBottom: 1, borderColor: 'divider' }}>
        {tabs.map((name) => (
          <Tab
            key={name}
            value={name}
            label={t(`contest.tab.${name}`, { context: contest.kind })}
            onMouseEnter={() => prefetchTab(name)}
            onFocus={() => prefetchTab(name)}
          />
        ))}
      </Tabs>

      <Suspense fallback={<Loading inline />}>
      {current === 'overview' && (
        <Stack spacing={2}>
          {contest.description && (
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Typography sx={{ whiteSpace: 'pre-wrap' }}>{contest.description}</Typography>
            </Paper>
          )}
          {contest.dynamicScoring && contest.dynamicRates?.length ? (
            <Alert severity="info" variant="outlined">
              {t('contest.dynamicScoringHint', { rates: contest.dynamicRates.map((r) => `${r}%`).join(' / ') })}
            </Alert>
          ) : null}
          {contest.proctoringEnabled && state !== 'finished' && !(isParticipant && (blocked || finished)) && (
            <Alert severity={isParticipant && state === 'running' ? 'warning' : 'info'}>
              {t('proctor.overviewNotice')}
            </Alert>
          )}
          {!user && <Alert severity="info">{t('contest.loginToSolve', { context: contest.kind })}</Alert>}
          {user && !isStaff && state === 'upcoming' && <Alert severity="info">{t('contest.notStarted', { context: contest.kind })}</Alert>}
          {schema && shownSchema && (
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 2, flexWrap: 'wrap' }}>
                <Typography variant="h6" sx={{ flexGrow: 1 }}>
                  {t('schema.title', { name: schema.name })}
                </Typography>
                {schema.diagramMode === 'per-dbms' ? (
                  schema.dbms.length > 1 ? (
                    <Tabs
                      value={diagramDbms}
                      onChange={(_, value: Dbms) => setSchemaDbms(value)}
                      sx={{ minHeight: 36, flexGrow: 0 }}
                    >
                      {schema.dbms.map((d) => (
                        <Tab key={d} value={d} label={t(`dbms.${d}`)} sx={{ minHeight: 36, py: 0.5 }} />
                      ))}
                    </Tabs>
                  ) : schema.dbms[0] ? (
                    <Chip size="small" variant="outlined" label={t(`dbms.${schema.dbms[0]}`)} />
                  ) : null
                ) : (
                  schema.dbms.map((d) => (
                    <Chip key={d} size="small" variant="outlined" label={t(`dbms.${d}`)} />
                  ))
                )}
              </Stack>
              <SchemaDiagram schema={shownSchema} height="max(480px, calc(100dvh - 320px))" />
            </Paper>
          )}
        </Stack>
      )}

      {current === 'tasks' &&
        (isParticipant && contest.proctoringEnabled && state === 'running' && !proctor.active ? (
          <ProctorGate
            proctor={proctor}
            consentKey={`proctor-consent:${user?.id}:${contest.id}:${proctorMode}`}
            mode={proctorMode}
          />
        ) : tasks ? (
          <Stack spacing={2}>
            {isParticipant && contest.proctoringEnabled && state === 'running' && proctor.active && (
              <Alert severity={proctor.errorCode ? 'warning' : 'info'} variant="outlined">
                {proctor.errorCode
                  ? t(`errors.${proctor.errorCode}`, { defaultValue: t('errors.unknown', { code: proctor.errorCode }) })
                  : t(proctorMode === 'live' ? 'proctor.activeNoticeLive' : proctorMode === 'video' ? 'proctor.activeNoticeVideo' : 'proctor.activeNotice')}
              </Alert>
            )}
            <Tasks contest={contest} tasks={tasks} schema={schema} canSubmit={canSubmit} state={state} />
          </Stack>
        ) : proctor.active ? (
          <Stack spacing={2} sx={{ alignItems: 'center' }}>
            <Loading inline />
            <Typography color="text.secondary">{t('proctor.verifyingCapture')}</Typography>
          </Stack>
        ) : (
          <Alert severity="info">{t(user ? 'contest.notStarted' : 'contest.loginToSolve', { context: contest.kind })}</Alert>
        ))}

      {current === 'leaderboard' && (
        <Leaderboard
          contestId={contest.id}
          live={state === 'running'}
          canExport={isStaff}
          onCellClick={isStaff ? (userId, taskId) => navigate(`/contests/${id}/submissions?userId=${userId}&taskId=${taskId}`) : undefined}
        />
      )}
      {current === 'submissions' && isStaff && <Submissions contestId={contest.id} tasks={tasks ?? []} live={state === 'running'} />}
      {current === 'plagiarism' && isStaff && <Plagiarism contestId={contest.id} />}
      {current === 'proctoring' && isStaff && <Proctoring contestId={contest.id} live={state === 'running'} />}
      </Suspense>

      <Dialog open={finishOpen} onClose={finish.isPending ? undefined : () => setFinishOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t('contest.finishTitle')}</DialogTitle>
        <DialogContent dividers>
          <Alert severity="warning">{t('contest.finishWarning')}</Alert>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setFinishOpen(false)} disabled={finish.isPending}>
            {t('common.cancel')}
          </Button>
          <Button color="error" variant="contained" disabled={finish.isPending} onClick={() => finish.mutate()}>
            {t('contest.finishConfirm')}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  )
}
