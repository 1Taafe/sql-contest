import { useEffect } from 'react'
import { Link as RouterLink, useNavigate, useParams } from 'react-router-dom'
import { Alert, Box, Button, Chip, Paper, Stack, Tab, Tabs, Typography } from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type ContestDetail } from '../api'
import { contestState, errorText, useFormat, useMe, useNow } from '../util'
import { Loading } from '../App'
import SchemaDiagram from '../components/SchemaDiagram'
import Tasks from './contest/Tasks'
import Leaderboard from './contest/Leaderboard'
import Submissions from './contest/Submissions'
import Plagiarism from './contest/Plagiarism'

export default function ContestPage() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const { id = '', tab = 'overview' } = useParams()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { user, isStaff, isAdmin } = useMe()
  const now = useNow()
  const opensTasks = tab === 'tasks'
  const q = useQuery({
    queryKey: ['contest', id, opensTasks ? 'tasks' : 'overview'],
    queryFn: () => get<ContestDetail>(`/contests/${id}${opensTasks ? '?tasks=1' : ''}`),
    refetchInterval: 60_000,
  })
  const contest = q.data?.contest
  const state = contest ? contestState(contest, now) : 'upcoming'

  // Load the tasks the moment the contest starts.
  useEffect(() => {
    void qc.invalidateQueries({ queryKey: ['contest', id] })
  }, [state, id, qc])

  if (q.isLoading) return <Loading />
  if (q.error || !q.data || !contest) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  const { tasks, schema } = q.data

  // Finished contests hide the tasks from participants and guests.
  const tabs = ['overview', ...(isStaff || state !== 'finished' ? ['tasks'] : []), 'leaderboard', ...(isStaff ? ['submissions', 'plagiarism'] : [])]
  const current = tabs.includes(tab) ? tab : 'overview'
  const canSubmit = user?.role === 'participant' && state === 'running'

  return (
    <Stack spacing={2}>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={2} sx={{ alignItems: { md: 'center' } }}>
        <Box sx={{ flexGrow: 1 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Typography variant="h4">{contest.title}</Typography>
            {contest.kind === 'exam' && <Chip size="small" color="secondary" variant="outlined" label={t('contest.kind.exam')} />}
            {q.data.variant && <Chip size="small" color="secondary" variant="outlined" label={t('contest.variant', { name: q.data.variant.title })} />}
            {!q.data.variant && contest.variantsEnabled && isStaff && (
              <Chip size="small" color="secondary" variant="outlined" label={t('admin.variantsBadge')} />
            )}
            {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
          </Stack>
          <Typography color="text.secondary">
            {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
            {contest.maxAttempts !== null && ` · ${t('contest.attemptsLimit', { count: contest.maxAttempts })}`}
          </Typography>
        </Box>
        {state === 'running' && (
          <Chip color="success" label={t('contest.endsIn', { left: fmt.left(new Date(contest.endsAt).getTime() - now) })} sx={{ fontSize: 16, py: 2.5, px: 1 }} />
        )}
        {state === 'upcoming' && (
          <Chip color="info" label={t('contest.startsIn', { left: fmt.left(new Date(contest.startsAt).getTime() - now) })} sx={{ fontSize: 16, py: 2.5, px: 1 }} />
        )}
        {state === 'finished' && <Chip label={t('contest.finished', { context: contest.kind })} />}
        {isAdmin && (
          <Button component={RouterLink} to={`/admin/contests/${contest.id}`} startIcon={<EditIcon />} variant="outlined">
            {t('contest.manage')}
          </Button>
        )}
      </Stack>

      <Tabs value={current} onChange={(_, v) => navigate(`/contests/${id}/${v}`)} variant="scrollable" sx={{ borderBottom: 1, borderColor: 'divider' }}>
        {tabs.map((name) => (
          <Tab key={name} value={name} label={t(`contest.tab.${name}`, { context: contest.kind })} />
        ))}
      </Tabs>

      {current === 'overview' && (
        <Stack spacing={2}>
          {contest.description && (
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Typography sx={{ whiteSpace: 'pre-wrap' }}>{contest.description}</Typography>
            </Paper>
          )}
          {!user && <Alert severity="info">{t('contest.loginToSolve', { context: contest.kind })}</Alert>}
          {user && !isStaff && state === 'upcoming' && <Alert severity="info">{t('contest.notStarted', { context: contest.kind })}</Alert>}
          {schema && (
            <Paper variant="outlined" sx={{ p: 2 }}>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 2, flexWrap: 'wrap' }}>
                <Typography variant="h6" sx={{ flexGrow: 1 }}>
                  {t('schema.title', { name: schema.name })}
                </Typography>
                {schema.dbms.map((d) => (
                  <Chip key={d} size="small" variant="outlined" label={t(`dbms.${d}`)} />
                ))}
              </Stack>
              <SchemaDiagram schema={schema} height="max(480px, calc(100dvh - 320px))" />
            </Paper>
          )}
        </Stack>
      )}

      {current === 'tasks' &&
        (tasks ? (
          <Tasks contest={contest} tasks={tasks} schema={schema} canSubmit={canSubmit} state={state} />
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
    </Stack>
  )
}
