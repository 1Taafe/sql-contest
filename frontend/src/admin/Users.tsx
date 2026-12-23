import { useMemo, useState } from 'react'
import {
  Alert, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Divider, IconButton, MenuItem, Paper, Stack, Switch, Tab, Table,
  TableBody, TableCell, TableContainer, TableHead, TablePagination, TableRow, Tabs, TextField, Tooltip, Typography,
} from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import LinkIcon from '@mui/icons-material/Link'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Role, type User } from '../api'
import { errorText, useFormat, useMe, useNotify, userName } from '../util'
import { Loading } from '../App'
import UserChanges from './UserChanges'

const roles: Role[] = ['participant', 'observer', 'admin']
const pageSize = 50

/** Edits the name, course and group of a user and shows the history of changes. */
function UserDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { googleEnabled } = useMe()
  const { notify, fail } = useNotify()
  const [lastName, setLastName] = useState(user.lastName)
  const [firstName, setFirstName] = useState(user.firstName)
  const [middleName, setMiddleName] = useState(user.middleName)
  const [course, setCourse] = useState(user.course === null ? '' : String(user.course))
  const [group, setGroup] = useState(user.group)
  const [comment, setComment] = useState('')
  const participant = user.role === 'participant'
  const changed =
    lastName.trim() !== user.lastName ||
    firstName.trim() !== user.firstName ||
    middleName.trim() !== user.middleName ||
    course !== (user.course === null ? '' : String(user.course)) ||
    group.trim() !== user.group
  const valid = lastName.trim() !== '' && firstName.trim() !== '' && (!participant || (course !== '' && group.trim() !== ''))
  const save = useMutation({
    mutationFn: () =>
      api('PATCH', `/admin/users/${user.id}`, {
        lastName,
        firstName,
        middleName,
        course: course === '' ? null : Number(course),
        group,
        comment,
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['userChanges'] })
      qc.invalidateQueries({ queryKey: ['leaderboard'] })
      notify(t('users.saved'))
      onClose()
    },
    onError: fail,
  })

  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>
        {userName(user)}
        <Typography variant="body2" color="text.secondary">
          {user.email || '—'} · {t(`roles.${user.role}`)}
        </Typography>
      </DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField label={t('auth.lastName')} value={lastName} onChange={(e) => setLastName(e.target.value)} required fullWidth />
            <TextField label={t('auth.firstName')} value={firstName} onChange={(e) => setFirstName(e.target.value)} required fullWidth />
            <TextField label={t('auth.middleName')} value={middleName} onChange={(e) => setMiddleName(e.target.value)} fullWidth />
          </Stack>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField
              select
              label={t('auth.course')}
              value={course}
              onChange={(e) => setCourse(e.target.value)}
              required={participant}
              sx={{ minWidth: 140 }}
            >
              {!participant && <MenuItem value="">—</MenuItem>}
              {[1, 2, 3, 4, 5, 6].map((c) => (
                <MenuItem key={c} value={String(c)}>
                  {c}
                </MenuItem>
              ))}
            </TextField>
            <TextField label={t('auth.group')} value={group} onChange={(e) => setGroup(e.target.value)} required={participant} fullWidth />
          </Stack>
          <TextField
            label={t('users.comment')}
            helperText={t('users.commentHint')}
            value={comment}
            onChange={(e) => setComment(e.target.value)}
            multiline
            minRows={2}
          />
          {!participant && (
            <>
              <Divider />
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ alignItems: { sm: 'center' } }}>
                <Stack sx={{ flexGrow: 1 }}>
                  <Typography variant="subtitle1">{t('users.google')}</Typography>
                  <Typography variant="body2" color="text.secondary">
                    {user.googleLinked
                      ? t('users.googleLinkedText')
                      : user.email
                        ? t('users.googleLinkEmailHint')
                        : t('users.googleLinkHint')}
                  </Typography>
                </Stack>
                {!user.googleLinked && !user.email && googleEnabled && (
                  <Button
                    variant="outlined"
                    component="a"
                    href={`/api/auth/google/link-user/${user.id}`}
                    startIcon={<LinkIcon />}
                  >
                    {t('users.linkGoogle')}
                  </Button>
                )}
              </Stack>
            </>
          )}
          <Divider />
          <Typography variant="subtitle1">{t('users.history')}</Typography>
          <UserChanges userId={user.id} />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="contained" disabled={!changed || !valid || save.isPending} onClick={() => save.mutate()}>
          {t('common.save')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default function Users() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { user: me, googleEnabled } = useMe()
  const { fail } = useNotify()
  const [search, setSearch] = useState('')
  const [role, setRole] = useState('')
  const [page, setPage] = useState(0)
  const [tab, setTab] = useState<'users' | 'changes'>('users')
  const [editing, setEditing] = useState<User | null>(null)
  const q = useQuery({
    queryKey: ['users'],
    queryFn: () => get<User[]>('/admin/users'),
  })
  const update = useMutation({
    mutationFn: ({ id, ...patch }: { id: number; isActive?: boolean; role?: Role }) => api('PATCH', `/admin/users/${id}`, patch),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['userChanges'] })
    },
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
      <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ borderBottom: 1, borderColor: 'divider' }}>
        <Tab value="users" label={t('nav.users')} />
        <Tab value="changes" label={t('users.changesLog')} />
      </Tabs>
      {tab === 'changes' && <UserChanges />}
      {tab === 'users' && (
        <>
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
                      <TableCell align="center">{t('users.google')}</TableCell>
                      <TableCell align="center">{t('auth.course')}</TableCell>
                      <TableCell>{t('auth.group')}</TableCell>
                      <TableCell>{t('users.role')}</TableCell>
                      <TableCell>{t('users.registered')}</TableCell>
                      <TableCell align="center">{t('users.active')}</TableCell>
                      <TableCell />
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {visible.map((u) => (
                      <TableRow key={u.id} hover sx={u.isActive ? undefined : { opacity: 0.55 }}>
                        <TableCell>{userName(u)}</TableCell>
                        <TableCell>{u.email || '—'}</TableCell>
                        <TableCell align="center">
                          {u.googleLinked ? (
                            <Chip size="small" color="success" variant="outlined" label={t('users.googleLinkedShort')} />
                          ) : u.role !== 'participant' && !u.email && googleEnabled ? (
                            <Tooltip title={t('users.linkGoogle')}>
                              <IconButton
                                size="small"
                                component="a"
                                href={`/api/auth/google/link-user/${u.id}`}
                                aria-label={t('users.linkGoogle')}
                              >
                                <LinkIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                          ) : (
                            <Typography variant="body2" color="text.secondary">
                              —
                            </Typography>
                          )}
                        </TableCell>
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
                              if (
                                window.confirm(
                                  t('users.roleConfirm', {
                                    name: userName(u),
                                    role: t(`roles.${next}`),
                                  }),
                                )
                              )
                                update.mutate({ id: u.id, role: next })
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
                          <Tooltip title={u.role === 'admin' ? t('users.adminBlockHint') : ''}>
                            <span>
                              <Switch
                                size="small"
                                checked={u.isActive}
                                disabled={u.id === me?.id || u.role === 'admin' || update.isPending}
                                onChange={(e) =>
                                  update.mutate({
                                    id: u.id,
                                    isActive: e.target.checked,
                                  })
                                }
                                slotProps={{
                                  input: { 'aria-label': t('users.active') },
                                }}
                              />
                            </span>
                          </Tooltip>
                        </TableCell>
                        <TableCell align="right" sx={{ width: '1%' }}>
                          <Tooltip title={t('users.edit')}>
                            <IconButton size="small" onClick={() => setEditing(u)} aria-label={t('users.edit')}>
                              <EditIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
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
        </>
      )}
      {editing && <UserDialog key={editing.id} user={editing} onClose={() => setEditing(null)} />}
    </Stack>
  )
}
