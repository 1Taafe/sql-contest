import { Link as RouterLink } from 'react-router-dom'
import { Alert, Box, Card, CardActionArea, CardContent, Chip, Stack, Typography } from '@mui/material'
import EventIcon from '@mui/icons-material/Event'
import GroupIcon from '@mui/icons-material/Group'
import AssignmentIcon from '@mui/icons-material/Assignment'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type Contest } from '../api'
import { contestState, errorText, useFormat, useNow, type ContestState } from '../util'
import { Loading } from '../App'
import LogoBackdrop from '../components/LogoBackdrop'

function ContestCard({ contest, state, now }: { contest: Contest; state: ContestState; now: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  return (
    <Card variant="outlined" sx={state === 'running' ? { borderColor: 'success.main', borderWidth: 2 } : undefined}>
      <CardActionArea component={RouterLink} to={`/contests/${contest.id}`} sx={{ height: '100%' }}>
        <CardContent>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start', mb: 1 }}>
            <Typography variant="h6" sx={{ flexGrow: 1, lineHeight: 1.3 }}>
              {contest.title}
            </Typography>
            {contest.kind === 'exam' && <Chip size="small" color="secondary" variant="outlined" label={t('contest.kind.exam')} />}
            {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
          </Stack>
          {state === 'running' && (
            <Chip color="success" size="small" sx={{ mb: 1 }} label={t('contest.endsIn', { left: fmt.left(new Date(contest.endsAt).getTime() - now) })} />
          )}
          {state === 'upcoming' && (
            <Chip color="info" size="small" sx={{ mb: 1 }} label={t('contest.startsIn', { left: fmt.left(new Date(contest.startsAt).getTime() - now) })} />
          )}
          <Stack spacing={0.5} sx={{ color: 'text.secondary' }}>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
              <EventIcon fontSize="small" />
              <Typography variant="body2">
                {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
              </Typography>
            </Stack>
            <Stack direction="row" spacing={2}>
              <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                <AssignmentIcon fontSize="small" />
                <Typography variant="body2">{t('contest.tasksCount', { count: contest.taskCount })}</Typography>
              </Stack>
              {state !== 'upcoming' && (
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                  <GroupIcon fontSize="small" />
                  <Typography variant="body2">{t('contest.participantsCount', { count: contest.participants })}</Typography>
                </Stack>
              )}
            </Stack>
          </Stack>
        </CardContent>
      </CardActionArea>
    </Card>
  )
}

export default function Home() {
  const { t } = useTranslation()
  const now = useNow()
  const q = useQuery({
    queryKey: ['contests'],
    queryFn: () => get<{ contests: Contest[] }>('/contests'),
    refetchInterval: 60_000,
  })
  if (q.isLoading) return <Loading />
  if (q.error) return <Alert severity="error">{errorText(t, q.error)}</Alert>

  const groups: Record<ContestState, Contest[]> = { running: [], upcoming: [], finished: [] }
  for (const c of q.data?.contests ?? []) groups[contestState(c, now)].push(c)
  groups.upcoming.reverse() // the nearest first

  return (
    <Stack spacing={4}>
      <LogoBackdrop />
      {(['running', 'upcoming', 'finished'] as const).map((state) => (
        <Box key={state} component="section">
          <Typography variant="h5" sx={{ mb: 2 }}>
            {t(`home.${state}`)}
          </Typography>
          {groups[state].length === 0 ? (
            <Typography color="text.secondary">{t(`home.${state}Empty`)}</Typography>
          ) : (
            <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(320px, 1fr))' }}>
              {groups[state].map((c) => (
                <ContestCard key={c.id} contest={c} state={state} now={now} />
              ))}
            </Box>
          )}
        </Box>
      ))}
    </Stack>
  )
}
