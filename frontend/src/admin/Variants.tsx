import { useState } from 'react'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, MenuItem, Paper, Stack, Table, TableBody,
  TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import CheckIcon from '@mui/icons-material/Check'
import DeleteIcon from '@mui/icons-material/Delete'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Contest, type ExamVariant, type VariantAdminData, type VariantParticipant } from '../api'
import { errorText, useNotify } from '../util'
import { Loading } from '../App'

function VariantRow({ contestId, variant, onError }: {
  contestId: number
  variant: ExamVariant
  onError: (e: unknown) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useNotify()
  const [title, setTitle] = useState(variant.title)
  const rename = useMutation({
    mutationFn: () => api('PUT', `/admin/variants/${variant.id}`, { title }),
    onSuccess: () => {
      notify(t('variants.renamed'))
      void qc.invalidateQueries({ queryKey: ['variants', contestId] })
      void qc.invalidateQueries({ queryKey: ['contest', String(contestId)] })
      void qc.invalidateQueries({ queryKey: ['leaderboard', contestId] })
    },
    onError,
  })
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/admin/variants/${variant.id}`),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['variants', contestId] })
      void qc.invalidateQueries({ queryKey: ['contest', String(contestId)] })
      void qc.invalidateQueries({ queryKey: ['contests'] })
    },
    onError,
  })
  const hasTasks = (variant.taskCount ?? 0) > 0
  return (
    <TableRow hover>
      <TableCell>
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <TextField
            size="small"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            slotProps={{ htmlInput: { maxLength: 200 } }}
            sx={{ minWidth: 240 }}
          />
          <Tooltip title={t('common.save')}>
            <span>
              <IconButton
                size="small"
                color="primary"
                disabled={rename.isPending || title.trim() === '' || title.trim() === variant.title}
                onClick={() => rename.mutate()}
                aria-label={t('common.save')}
              >
                <CheckIcon fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
        </Stack>
      </TableCell>
      <TableCell align="right">{variant.taskCount ?? 0}</TableCell>
      <TableCell align="right">{variant.assignedCount ?? 0}</TableCell>
      <TableCell align="right">
        <Tooltip title={hasTasks ? t('variants.deleteNotEmpty') : t('common.delete')}>
          <span>
            <IconButton
              size="small"
              disabled={hasTasks || remove.isPending}
              onClick={() => window.confirm(t('variants.deleteConfirm', { name: variant.title })) && remove.mutate()}
              aria-label={t('common.delete')}
            >
              <DeleteIcon fontSize="small" />
            </IconButton>
          </span>
        </Tooltip>
      </TableCell>
    </TableRow>
  )
}

/** Variants of an exam and which variant is assigned to each participant. */
export default function VariantsDialog({ contest, onClose }: { contest: Contest; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [newTitle, setNewTitle] = useState('')
  const [search, setSearch] = useState('')
  const q = useQuery({
    queryKey: ['variants', contest.id],
    queryFn: () => get<VariantAdminData>(`/admin/contests/${contest.id}/variants`),
  })
  const create = useMutation({
    mutationFn: () => api<ExamVariant>('POST', `/admin/contests/${contest.id}/variants`, { title: newTitle }),
    onSuccess: () => {
      setNewTitle('')
      notify(t('variants.created'))
      void qc.invalidateQueries({ queryKey: ['variants', contest.id] })
      void qc.invalidateQueries({ queryKey: ['contests'] })
    },
    onError: fail,
  })
  const assign = useMutation({
    mutationFn: ({ userId, variantId }: { userId: number; variantId: number | null }) =>
      api('PUT', `/admin/contests/${contest.id}/assignments/${userId}`, { variantId }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['variants', contest.id] })
      void qc.invalidateQueries({ queryKey: ['leaderboard', contest.id] })
    },
    onError: fail,
  })
  const variants = q.data?.variants ?? []
  const needle = search.trim().toLowerCase()
  const participants = (q.data?.participants ?? []).filter(
    (p) => !needle || `${p.name} ${p.group}`.toLowerCase().includes(needle),
  )
  const assigned = (p: VariantParticipant) => p.variantId ?? ''
  const close = () => {
    void qc.invalidateQueries({ queryKey: ['contest', String(contest.id)] })
    onClose()
  }

  return (
    <Dialog open onClose={close} maxWidth="lg" fullWidth>
      <DialogTitle>{t('variants.title')}</DialogTitle>
      <DialogContent dividers>
        {q.error ? (
          <Alert severity="error">{errorText(t, q.error)}</Alert>
        ) : q.isLoading || !q.data ? (
          <Loading inline />
        ) : (
          <Stack spacing={3}>
            <Alert severity="info">{t('variants.hint')}</Alert>
            <Box>
              <Typography variant="h6" sx={{ mb: 1 }}>
                {t('variants.listTitle')}
              </Typography>
              <TableContainer component={Paper} variant="outlined">
                <Table size="small">
                  <TableHead>
                    <TableRow>
                      <TableCell>{t('variants.name')}</TableCell>
                      <TableCell align="right">{t('admin.tasks')}</TableCell>
                      <TableCell align="right">{t('variants.assigned')}</TableCell>
                      <TableCell />
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {variants.map((v) => (
                      <VariantRow key={`${v.id}:${v.title}`} contestId={contest.id} variant={v} onError={fail} />
                    ))}
                    {variants.length === 0 && (
                      <TableRow>
                        <TableCell colSpan={4} align="center" sx={{ color: 'text.secondary', py: 3 }}>
                          {t('variants.empty')}
                        </TableCell>
                      </TableRow>
                    )}
                  </TableBody>
                </Table>
              </TableContainer>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ mt: 1.5, alignItems: { sm: 'center' } }}>
                <TextField
                  size="small"
                  label={t('variants.newName')}
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  slotProps={{ htmlInput: { maxLength: 200 } }}
                  sx={{ maxWidth: 360 }}
                />
                <Button
                  variant="outlined"
                  startIcon={<AddIcon />}
                  disabled={create.isPending || newTitle.trim() === ''}
                  onClick={() => create.mutate()}
                >
                  {t('variants.add')}
                </Button>
              </Stack>
            </Box>

            <Box>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ mb: 1, alignItems: { sm: 'center' } }}>
                <Typography variant="h6" sx={{ flexGrow: 1 }}>
                  {t('variants.participantsTitle')}
                </Typography>
                <TextField
                  size="small"
                  label={t('variants.searchParticipants')}
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  sx={{ minWidth: { xs: 0, sm: 280 }, width: { xs: '100%', sm: 'auto' } }}
                />
              </Stack>
              <TableContainer component={Paper} variant="outlined" sx={{ maxHeight: 460 }}>
                <Table size="small" stickyHeader>
                  <TableHead>
                    <TableRow>
                      <TableCell>{t('lb.participant')}</TableCell>
                      <TableCell>{t('lb.group')}</TableCell>
                      <TableCell align="center">{t('lb.course')}</TableCell>
                      <TableCell>{t('variants.variant')}</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {participants.map((p) => (
                      <TableRow key={p.userId} hover>
                        <TableCell>{p.name}</TableCell>
                        <TableCell>{p.group}</TableCell>
                        <TableCell align="center">{p.course ?? ''}</TableCell>
                        <TableCell sx={{ minWidth: 240 }}>
                          <TextField
                            select
                            size="small"
                            value={String(assigned(p))}
                            onChange={(e) =>
                              assign.mutate({ userId: p.userId, variantId: e.target.value ? Number(e.target.value) : null })
                            }
                            disabled={assign.isPending}
                            fullWidth
                          >
                            <MenuItem value="">{t('variants.auto')}</MenuItem>
                            {variants.map((v) => (
                              <MenuItem key={v.id} value={String(v.id)}>
                                {v.title}
                              </MenuItem>
                            ))}
                          </TextField>
                          {p.variantId === null && (
                            <Chip size="small" variant="outlined" label={t('variants.autoShort')} sx={{ mt: 0.5 }} />
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                    {participants.length === 0 && (
                      <TableRow>
                        <TableCell colSpan={4} align="center" sx={{ color: 'text.secondary', py: 3 }}>
                          {t('variants.noParticipants')}
                        </TableCell>
                      </TableRow>
                    )}
                  </TableBody>
                </Table>
              </TableContainer>
              <Typography variant="caption" color="text.secondary">
                {t('variants.participantsHint')}
              </Typography>
            </Box>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={close}>{t('common.close')}</Button>
      </DialogActions>
    </Dialog>
  )
}
