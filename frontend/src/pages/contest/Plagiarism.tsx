import { useState } from 'react'
import {
  Alert, Box, Button, Chip, Dialog, DialogContent, DialogTitle, IconButton, List, ListItemButton, ListItemText, Paper, Slider, Stack,
  Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography,
} from '@mui/material'
import CloseIcon from '@mui/icons-material/Close'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type PlagGroup, type PlagPair, type PlagReport, type PlagSide } from '../../api'
import { errorText, useFormat } from '../../util'
import { Loading } from '../../App'
import SqlEditor from '../../components/SqlEditor'
import { SubmissionDialog } from './Submissions'

const percent = (v: number) => `${Math.round(v * 100)}%`

export default function Plagiarism({ contestId }: { contestId: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const [threshold, setThreshold] = useState(0.8)
  const [applied, setApplied] = useState(0.8)
  const [pair, setPair] = useState<PlagPair | null>(null)
  const [group, setGroup] = useState<PlagGroup | null>(null)
  const [member, setMember] = useState(0)
  const [submission, setSubmission] = useState<number | null>(null)
  const q = useQuery({
    queryKey: ['plagiarism', contestId, applied],
    queryFn: () => get<PlagReport>(`/contests/${contestId}/plagiarism?threshold=${applied}`),
    staleTime: 0,
  })

  const author = (s: PlagSide, others = 0) => (
    <>
      {s.userName}
      {others > 0 && ` ${t('plag.andOthers', { count: others })}`}
      <Typography variant="caption" color="text.secondary" component="div">
        {s.group} · {fmt.dateTimeSec(s.createdAt)}
      </Typography>
    </>
  )
  const side = (s: PlagSide, label: string, others: number) => (
    <Stack spacing={1}>
      <Typography variant="subtitle1">
        {label}: {s.userName} ({s.group}){others > 0 && ` ${t('plag.andOthers', { count: others })}`}
      </Typography>
      <Typography variant="body2" color="text.secondary">
        {fmt.dateTimeSec(s.createdAt)}
      </Typography>
      <SqlEditor value={s.sql} readOnly minHeight={120} maxHeight={480} />
      <Box>
        <Button size="small" onClick={() => setSubmission(s.submissionId)}>
          {t('plag.openSubmission')}
        </Button>
      </Box>
    </Stack>
  )
  const closeButton = (onClose: () => void) => (
    <IconButton onClick={onClose} aria-label={t('common.close')}>
      <CloseIcon />
    </IconButton>
  )
  const groups = q.data?.groups ?? []
  const pairs = q.data?.pairs ?? []

  return (
    <Stack spacing={2}>
      <Alert severity="info">{t('plag.about')}</Alert>
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading && <Loading />}

      {q.data && (
        <>
          <Typography variant="h6">{t('plag.groups')}</Typography>
          {groups.length === 0 ? (
            <Alert severity="success">{t('plag.noGroups')}</Alert>
          ) : (
            <TableContainer component={Paper} variant="outlined">
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>{t('sub.task')}</TableCell>
                    <TableCell align="right">{t('plag.members')}</TableCell>
                    <TableCell>{t('plag.who')}</TableCell>
                    <TableCell align="right">{t('plag.tokens')}</TableCell>
                    <TableCell />
                  </TableRow>
                </TableHead>
                <TableBody>
                  {groups.map((g) => (
                    <TableRow
                      key={`${g.taskId}-${g.members[0].submissionId}`}
                      hover
                      sx={{ cursor: 'pointer' }}
                      onClick={() => {
                        setGroup(g)
                        setMember(0)
                      }}
                    >
                      <TableCell>
                        {g.taskPosition}. {g.taskTitle}
                      </TableCell>
                      <TableCell align="right">{g.members.length}</TableCell>
                      <TableCell>
                        {g.members
                          .slice(0, 4)
                          .map((m) => m.userName)
                          .join(', ')}
                        {g.members.length > 4 && ` ${t('plag.andOthers', { count: g.members.length - 4 })}`}
                      </TableCell>
                      <TableCell align="right">{g.tokens}</TableCell>
                      <TableCell>
                        <Chip size="small" color={g.identical ? 'error' : 'warning'} label={t(g.identical ? 'plag.identical' : 'plag.normalized')} />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          )}

          <Typography variant="h6">{t('plag.pairs')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {t('plag.textHint')}
          </Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={{ xs: 1, sm: 3 }} sx={{ alignItems: { sm: 'center' }, maxWidth: 640 }}>
            <Typography sx={{ whiteSpace: 'nowrap' }}>{t('plag.threshold', { value: percent(threshold) })}</Typography>
            <Slider value={threshold} min={0.5} max={1} step={0.05} onChange={(_, v) => setThreshold(v as number)} sx={{ flexGrow: 1 }} />
            <Button variant="outlined" onClick={() => (threshold === applied ? void q.refetch() : setApplied(threshold))} disabled={q.isFetching} sx={{ alignSelf: { xs: 'flex-start', sm: 'center' } }}>
              {t('plag.check')}
            </Button>
          </Stack>
          {pairs.length === 0 ? (
            <Alert severity="success">{t('plag.noPairs')}</Alert>
          ) : (
            <TableContainer component={Paper} variant="outlined">
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>{t('sub.task')}</TableCell>
                    <TableCell>{t('plag.earlier')}</TableCell>
                    <TableCell>{t('plag.later')}</TableCell>
                    <TableCell align="right">{t('plag.text')}</TableCell>
                    <TableCell align="right">{t('plag.structure')}</TableCell>
                    <TableCell align="right">{t('plag.tokens')}</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {pairs.map((p) => (
                    <TableRow key={`${p.a.submissionId}-${p.b.submissionId}`} hover sx={{ cursor: 'pointer' }} onClick={() => setPair(p)}>
                      <TableCell>
                        {p.taskPosition}. {p.taskTitle}
                      </TableCell>
                      <TableCell>{author(p.a, p.aOthers)}</TableCell>
                      <TableCell>{author(p.b, p.bOthers)}</TableCell>
                      <TableCell align="right">{percent(p.text)}</TableCell>
                      <TableCell align="right">{percent(p.structure)}</TableCell>
                      <TableCell align="right">{p.tokens}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </>
      )}

      {pair && (
        <Dialog open onClose={() => setPair(null)} maxWidth="xl" fullWidth>
          <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
            <Box sx={{ flexGrow: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
              {pair.taskPosition}. {pair.taskTitle}
            </Box>
            <Chip size="small" variant="outlined" label={`${t('plag.text')}: ${percent(pair.text)}`} />
            <Chip size="small" variant="outlined" label={`${t('plag.structure')}: ${percent(pair.structure)}`} />
            {closeButton(() => setPair(null))}
          </DialogTitle>
          <DialogContent dividers>
            <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'minmax(0, 1fr) minmax(0, 1fr)' } }}>
              {side(pair.a, t('plag.earlier'), pair.aOthers)}
              {side(pair.b, t('plag.later'), pair.bOthers)}
            </Box>
          </DialogContent>
        </Dialog>
      )}

      {group && (
        <Dialog open onClose={() => setGroup(null)} maxWidth="lg" fullWidth>
          <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
            <Box sx={{ flexGrow: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
              {group.taskPosition}. {group.taskTitle}
            </Box>
            <Chip size="small" color={group.identical ? 'error' : 'warning'} label={t(group.identical ? 'plag.identical' : 'plag.normalized')} />
            {closeButton(() => setGroup(null))}
          </DialogTitle>
          <DialogContent dividers>
            <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: '320px minmax(0, 1fr)' } }}>
              <Paper variant="outlined">
                <List dense disablePadding sx={{ maxHeight: 480, overflowY: 'auto', overflowX: 'hidden' }}>
                  {group.members.map((m, i) => (
                    <ListItemButton key={m.submissionId} selected={i === member} divider onClick={() => setMember(i)}>
                      <ListItemText
                        sx={{ minWidth: 0, overflowWrap: 'anywhere' }}
                        primary={m.userName}
                        secondary={`${m.group} · ${fmt.dateTimeSec(m.createdAt)}`}
                      />
                    </ListItemButton>
                  ))}
                </List>
              </Paper>
              <Stack spacing={1}>
                <SqlEditor value={group.members[member].sql} readOnly minHeight={120} maxHeight={420} />
                <Box>
                  <Button size="small" onClick={() => setSubmission(group.members[member].submissionId)}>
                    {t('plag.openSubmission')}
                  </Button>
                </Box>
              </Stack>
            </Box>
          </DialogContent>
        </Dialog>
      )}
      {submission !== null && <SubmissionDialog contestId={contestId} id={submission} onClose={() => setSubmission(null)} />}
    </Stack>
  )
}
