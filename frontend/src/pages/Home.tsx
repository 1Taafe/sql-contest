import { useState } from 'react'
import { Link as RouterLink } from 'react-router-dom'
import { Alert, Box, Card, CardActionArea, CardContent, Chip, Container, Stack, Tab, Tabs, Typography } from '@mui/material'
import ArrowForwardRoundedIcon from '@mui/icons-material/ArrowForwardRounded'
import EventIcon from '@mui/icons-material/Event'
import GroupIcon from '@mui/icons-material/Group'
import AssignmentIcon from '@mui/icons-material/Assignment'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type Contest, type ContestDetail, type ContestKind } from '../api'
import { contestState, errorText, useFormat, useNow, type ContestState } from '../util'
import { Loading } from '../App'
import LogoBackdrop from '../components/LogoBackdrop'
import { loadContestPage } from '../preload'

function ContestCard({ contest, state, now, index }: { contest: Contest; state: ContestState; now: number; index: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const prefetch = () => {
    void loadContestPage()
    void qc.prefetchQuery({
      queryKey: ['contest', String(contest.id), 'overview'],
      queryFn: () => get<ContestDetail>(`/contests/${contest.id}`),
      staleTime: 30_000,
    })
  }
  return (
    <Card
      variant="outlined"
      sx={{
        height: '100%',
        position: 'relative',
        overflow: 'hidden',
        display: 'flex',
        flexDirection: 'column',
        borderColor: state === 'running' ? 'success.main' : 'divider',
        borderWidth: state === 'running' ? 1.5 : 1,
        animation: 'fadeUp 300ms cubic-bezier(0.2, 0.7, 0.2, 1) both',
        animationDelay: `${Math.min(index, 8) * 45}ms`,
        transition: 'transform 200ms ease, box-shadow 200ms ease, border-color 200ms ease',
        '&:hover': {
          transform: 'translateY(-3px)',
          boxShadow: state === 'running' ? '0 16px 32px -22px var(--mui-palette-success-main)' : 4,
          borderColor: state === 'running' ? 'success.main' : 'primary.main',
        },
      }}
    >
      {state === 'running' && (
        <Box
          sx={{
            position: 'absolute',
            inset: '0 0 auto 0',
            height: 3,
            background: 'linear-gradient(90deg, var(--mui-palette-success-main), var(--mui-palette-primary-main))',
          }}
        />
      )}
      <CardActionArea
        component={RouterLink}
        to={`/contests/${contest.id}`}
        onMouseEnter={prefetch}
        onFocus={prefetch}
        sx={{ height: '100%', display: 'flex', alignItems: 'stretch' }}
      >
        <CardContent sx={{ p: 2.5, pb: 2.25, width: '100%' }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start', mb: 1 }}>
            <Typography
              variant="h6"
              sx={{
                flexGrow: 1,
                lineHeight: 1.3,
                transition: 'color 180ms ease',
                '.MuiCardActionArea-root:hover &': { color: 'primary.main' },
              }}
            >
              {contest.title}
            </Typography>
            {!contest.isPublished && <Chip size="small" label={t('contest.draft')} />}
            <ArrowForwardRoundedIcon
              fontSize="small"
              sx={{
                mt: '2px',
                flexShrink: 0,
                color: 'text.disabled',
                transition: 'transform 180ms ease, color 180ms ease',
                '.MuiCardActionArea-root:hover &': { transform: 'translateX(3px)', color: 'primary.main' },
              }}
            />
          </Stack>
          {state === 'running' && (
            <Chip
              color="success"
              size="small"
              sx={{ mb: 1.5, '& .MuiChip-label': { display: 'inline-flex', alignItems: 'center', gap: 0.75 } }}
              label={
                <>
                  <Box
                    component="span"
                    sx={{
                      width: 6,
                      height: 6,
                      borderRadius: '50%',
                      bgcolor: 'currentColor',
                      animation: 'pulseSoft 1.8s ease-in-out infinite',
                    }}
                  />
                  {t('contest.endsIn', { left: fmt.left(new Date(contest.endsAt).getTime() - now) })}
                </>
              }
            />
          )}
          {state === 'upcoming' && (
            <Chip color="info" size="small" sx={{ mb: 1.5 }} label={t('contest.startsIn', { left: fmt.left(new Date(contest.startsAt).getTime() - now) })} />
          )}
          <Stack spacing={0.5} sx={{ color: 'text.secondary' }}>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'flex-start' }}>
              <EventIcon fontSize="small" sx={{ mt: '2px' }} />
              <Typography variant="body2">
                {fmt.dateTime(contest.startsAt)} — {fmt.dateTime(contest.endsAt)}
              </Typography>
            </Stack>
            <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: 'wrap', rowGap: 0.5 }}>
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
  const [kind, setKind] = useState<ContestKind>('olympiad')
  const q = useQuery({
    queryKey: ['contests'],
    queryFn: () => get<{ contests: Contest[] }>('/contests'),
    refetchInterval: 60_000,
  })
  if (q.isLoading) return <Loading />
  if (q.error) return <Alert severity="error">{errorText(t, q.error)}</Alert>

  return (
    <>
      <LogoBackdrop />
      {/* The kind switch is a panel flush under the header, spanning the page width;
          the tabs line up with the left edge of the page content. */}
      <Box
        sx={{
          mt: -3,
          mb: 3,
          mx: { xs: -2, sm: -3 },
          bgcolor: 'background.paper',
          borderBottom: 1,
          borderColor: 'divider',
        }}
      >
        <Container maxWidth="xl">
          <Tabs value={kind} onChange={(_, v: ContestKind) => setKind(v)}>
            <Tab value="olympiad" label={t('home.olympiads')} />
            <Tab value="exam" label={t('home.exams')} />
          </Tabs>
        </Container>
      </Box>
      <KindSection kind={kind} contests={q.data?.contests ?? []} now={now} />
    </>
  )
}

// Contests of one kind (olympiads or exams) split by state, shown under its tab.
function KindSection({ kind, contests, now }: { kind: ContestKind; contests: Contest[]; now: number }) {
  const { t } = useTranslation()
  const groups: Record<ContestState, Contest[]> = { running: [], upcoming: [], finished: [] }
  for (const c of contests) if (c.kind === kind) groups[contestState(c, now)].push(c)
  groups.upcoming.reverse() // the nearest first

  if (groups.running.length + groups.upcoming.length + groups.finished.length === 0) {
    return <Typography color="text.secondary">{kind === 'exam' ? t('home.examsEmpty') : t('home.olympiadsEmpty')}</Typography>
  }
  return (
    <Stack spacing={3}>
      {(['running', 'upcoming', 'finished'] as const)
        .filter((state) => groups[state].length > 0)
        .map((state) => (
          <Box key={state}>
            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', mb: 1.5 }}>
              <Typography variant="h6" color="text.secondary">
                {t(`home.${state}`)}
              </Typography>
              <Chip
                size="small"
                variant="outlined"
                label={groups[state].length}
                sx={{ color: 'text.secondary', borderColor: 'divider', height: 22, minWidth: 28 }}
              />
            </Stack>
            <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 320px), 1fr))' }}>
              {groups[state].map((c, i) => (
                <ContestCard key={c.id} contest={c} state={state} now={now} index={i} />
              ))}
            </Box>
          </Box>
        ))}
    </Stack>
  )
}
