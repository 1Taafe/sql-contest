import {
  Alert, Button, Chip, IconButton, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography,
} from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import ContentCopyIcon from '@mui/icons-material/ContentCopy'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Invite, type Role } from '../api'
import { errorText, useFormat, useNotify } from '../util'
import { Loading } from '../App'
import PageHeader from '../components/PageHeader'

export default function Invites() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const q = useQuery({ queryKey: ['invites'], queryFn: () => get<Invite[]>('/admin/invites') })
  const refresh = () => qc.invalidateQueries({ queryKey: ['invites'] })
  const create = useMutation({
    mutationFn: (role: Role) => api('POST', '/admin/invites', { role }),
    onSuccess: refresh,
    onError: fail,
  })
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/invites/${id}`),
    onSuccess: refresh,
    onError: fail,
  })
  const copy = async (code: string) => {
    try {
      await navigator.clipboard.writeText(code)
      notify(t('invites.copied'))
    } catch {
      notify(code, 'info')
    }
  }

  return (
    <Stack spacing={2}>
      <PageHeader
        title={<Typography variant="h4">{t('nav.invites')}</Typography>}
        actions={
          <>
            <Button variant="outlined" disabled={create.isPending} onClick={() => create.mutate('observer')}>
              {t('invites.createObserver')}
            </Button>
            <Button variant="outlined" disabled={create.isPending} onClick={() => create.mutate('participant')}>
              {t('invites.createParticipant')}
            </Button>
            <Button variant="contained" disabled={create.isPending} onClick={() => create.mutate('admin')}>
              {t('invites.createAdmin')}
            </Button>
          </>
        }
      />
      <Typography color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
        {t('invites.about', { url: `${window.location.origin}/invite` })}
      </Typography>
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading ? (
        <Loading />
      ) : (
        <TableContainer component={Paper} variant="outlined">
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>{t('invites.code')}</TableCell>
                <TableCell>{t('users.role')}</TableCell>
                <TableCell>{t('invites.created')}</TableCell>
                <TableCell>{t('invites.state')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {q.data?.map((inv) => (
                <TableRow key={inv.id} hover>
                  <TableCell sx={{ fontFamily: 'monospace', fontSize: 15 }}>{inv.usedAt ? '—' : inv.code}</TableCell>
                  <TableCell>{t(`roles.${inv.role}`)}</TableCell>
                  <TableCell>{fmt.dateTime(inv.createdAt)}</TableCell>
                  <TableCell>
                    {inv.usedAt ? (
                      <Typography variant="body2" color="text.secondary">
                        {t('invites.usedBy', { email: inv.usedBy || '—', date: fmt.dateTime(inv.usedAt) })}
                      </Typography>
                    ) : (
                      <Chip size="small" color="success" variant="outlined" label={t('invites.unused')} />
                    )}
                  </TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    {!inv.usedAt && (
                      <>
                        <Tooltip title={t('invites.copy')}>
                          <IconButton onClick={() => copy(inv.code)}>
                            <ContentCopyIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                        <Tooltip title={t('invites.revoke')}>
                          <IconButton onClick={() => remove.mutate(inv.id)}>
                            <DeleteIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </>
                    )}
                  </TableCell>
                </TableRow>
              ))}
              {q.data?.length === 0 && (
                <TableRow>
                  <TableCell colSpan={5} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                    {t('invites.empty')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      )}
    </Stack>
  )
}
