import { useMemo, useState } from 'react'
import {
  Alert, MenuItem, Paper, Stack, Switch, Table, TableBody, TableCell, TableContainer, TableHead, TablePagination, TableRow, TextField,
  Typography,
} from '@mui/material'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Role, type User } from '../api'
import { errorText, useFormat, useMe, useNotify, userName } from '../util'
import { Loading } from '../App'

const roles: Role[] = ['participant', 'observer', 'admin']
const pageSize = 50

export default function Users() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { user: me } = useMe()
  const { fail } = useNotify()
  const [search, setSearch] = useState('')
  const [role, setRole] = useState('')
  const [page, setPage] = useState(0)
  const q = useQuery({ queryKey: ['users'], queryFn: () => get<User[]>('/admin/users') })
  const update = useMutation({
    mutationFn: ({ id, ...patch }: { id: number; isActive?: boolean; role?: Role }) => api('PATCH', `/admin/users/${id}`, patch),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['users'] }),
    onError: fail,
  })

  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase()
    return (q.data ?? []).filter(
      (u) => (!role || u.role === role) && (!needle || `${userName(u)} ${u.email} ${u.group}`.toLowerCase().includes(needle)),
    )
  }, [q.data, search, role])
  const visible = filtered.slice(page * pageSize, (page + 1) * pageSize)

  return (
    <Stack spacing={2}>
      <Typography variant="h4">{t('nav.users')}</Typography>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
        <TextField
          size="small"
          label={t('users.search')}
          value={search}
          onChange={(e) => {
            setSearch(e.target.value)
            setPage(0)
          }}
          sx={{ flexGrow: 1 }}
        />
        <TextField
          select
          size="small"
          label={t('users.role')}
          value={role}
          onChange={(e) => {
            setRole(e.target.value)
            setPage(0)
          }}
          sx={{ minWidth: 200 }}
        >
          <MenuItem value="">{t('common.all')}</MenuItem>
          {roles.map((r) => (
            <MenuItem key={r} value={r}>
              {t(`roles.${r}`)}
            </MenuItem>
          ))}
        </TextField>
      </Stack>
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading ? (
        <Loading />
      ) : (
        <Paper variant="outlined">
          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>{t('users.name')}</TableCell>
                  <TableCell>{t('auth.email')}</TableCell>
                  <TableCell align="center">{t('auth.course')}</TableCell>
                  <TableCell>{t('auth.group')}</TableCell>
                  <TableCell>{t('users.role')}</TableCell>
                  <TableCell>{t('users.registered')}</TableCell>
                  <TableCell align="center">{t('users.active')}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {visible.map((u) => (
                  <TableRow key={u.id} hover sx={u.isActive ? undefined : { opacity: 0.55 }}>
                    <TableCell>{userName(u)}</TableCell>
                    <TableCell>{u.email}</TableCell>
                    <TableCell align="center">{u.course ?? ''}</TableCell>
                    <TableCell>{u.group}</TableCell>
                    <TableCell>
                      <TextField
                        select
                        size="small"
                        variant="standard"
                        value={u.role}
                        disabled={u.id === me?.id || update.isPending}
                        onChange={(e) => {
                          const next = e.target.value as Role
                          if (window.confirm(t('users.roleConfirm', { name: userName(u), role: t(`roles.${next}`) }))) update.mutate({ id: u.id, role: next })
                        }}
                        slotProps={{ input: { disableUnderline: true } }}
                      >
                        {roles.map((r) => (
                          <MenuItem key={r} value={r}>
                            {t(`roles.${r}`)}
                          </MenuItem>
                        ))}
                      </TextField>
                    </TableCell>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTime(u.createdAt)}</TableCell>
                    <TableCell align="center">
                      <Switch
                        size="small"
                        checked={u.isActive}
                        disabled={u.id === me?.id || update.isPending}
                        onChange={(e) => update.mutate({ id: u.id, isActive: e.target.checked })}
                        slotProps={{ input: { 'aria-label': t('users.active') } }}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
          <TablePagination
            component="div"
            count={filtered.length}
            page={page}
            onPageChange={(_, p) => setPage(p)}
            rowsPerPage={pageSize}
            rowsPerPageOptions={[pageSize]}
          />
        </Paper>
      )}
      <Typography variant="body2" color="text.secondary">
        {t('users.hint')}
      </Typography>
    </Stack>
  )
}
