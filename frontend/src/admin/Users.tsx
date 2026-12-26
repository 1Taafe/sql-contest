import { useMemo, useState } from 'react'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Divider, IconButton, MenuItem, Paper, Stack, Switch, Tab, Table,
  TableBody, TableCell, TableContainer, TableHead, TablePagination, TableRow, Tabs, TextField, Tooltip, Typography,
} from '@mui/material'
import EditIcon from '@mui/icons-material/Edit'
import EmailIcon from '@mui/icons-material/Email'
import KeyIcon from '@mui/icons-material/Key'
import LinkIcon from '@mui/icons-material/Link'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type Role, type User } from '../api'
import { errorText, useFormat, useMe, useNotify, userName } from '../util'
import { Loading } from '../App'
import UserChanges from './UserChanges'

const roles: Role[] = ['participant', 'observer', 'admin']
const pageSize = 50

/** Shows the generated password once, right after an administrator resets it. */
function ResetPasswordDialog({ user, password, onClose }: { user: User; password: string; onClose: () => void }) {
  const { t } = useTranslation()
  const { notify } = useNotify()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(password)
      notify(t('users.passwordCopied'))
    } catch {
      // Clipboards may be unavailable in insecure contexts; the password stays selectable.
    }
  }
  return (
    <Dialog
      open
      onClose={(_, reason) => {
        if (reason === 'backdropClick' || reason === 'escapeKeyDown') return
        onClose()
      }}
      maxWidth="xs"
      fullWidth
    >
      <DialogTitle>{t('users.resetPasswordTitle')}</DialogTitle>
      <DialogContent dividers sx={{ px: { xs: 2, sm: 3 }, overflowX: 'hidden' }}>
        <Stack spacing={2}>
          <Typography variant="subtitle1" sx={{ overflowWrap: 'anywhere' }}>
            {t('users.resetPasswordFor', { name: userName(user) })}
          </Typography>
          <Box
            sx={{
              p: 2, border: 1, borderColor: 'divider', borderRadius: 1, textAlign: 'center', userSelect: 'all',
              fontFamily: 'monospace', fontSize: { xs: '1.1rem', sm: '1.4rem' }, letterSpacing: 1, wordBreak: 'break-all',
            }}
          >
            {password}
          </Box>
          <Alert severity="warning">{t('users.resetPasswordWarning')}</Alert>
        </Stack>
      </DialogContent>
      <DialogActions
        sx={{
          px: { xs: 2, sm: 3 },
          py: { xs: 1.5, sm: 2 },
          flexDirection: { xs: 'column-reverse', sm: 'row' },
          alignItems: 'stretch',
          gap: 1,
          '& > :not(style) ~ :not(style)': { ml: 0 },
          '& .MuiButton-root': { m: 0, width: { xs: '100%', sm: 'auto' }, justifyContent: 'center' },
        }}
      >
        <Button onClick={copy}>{t('users.copyPassword')}</Button>
        <Button variant="contained" onClick={onClose}>
          {t('common.close')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

/** Offers to email a reset link or to generate and show a new password. */
function ResetChoiceDialog({
  user, sending, onSendEmail, onGenerate, onClose,
}: {
  user: User
  sending: boolean
  onSendEmail: () => void
  onGenerate: () => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const hasEmail = !!user.email
  return (
    <Dialog
      open
      onClose={sending ? undefined : onClose}
      maxWidth="sm"
      fullWidth
      slotProps={{
        paper: {
          sx: {
            m: { xs: 1.5, sm: 3 },
            width: { xs: 'calc(100% - 24px)', sm: 'calc(100% - 48px)' },
          },
        },
      }}
    >
      <DialogTitle sx={{ px: { xs: 2, sm: 3 }, py: { xs: 1.75, sm: 2 }, fontSize: { xs: '1.05rem', sm: '1.25rem' }, lineHeight: 1.3 }}>
        {t('users.resetChoiceTitle', { name: userName(user) })}
      </DialogTitle>
      <DialogContent dividers sx={{ px: { xs: 2, sm: 3 }, py: { xs: 2, sm: 2.5 }, overflowX: 'hidden' }}>
        <Stack spacing={2}>
          <Typography sx={{ overflowWrap: 'anywhere' }}>{t('users.resetChoiceIntro')}</Typography>
          {hasEmail ? (
            <Alert severity="info" sx={{ '& .MuiAlert-message': { overflowWrap: 'anywhere', minWidth: 0 } }}>
              {t('users.resetChoiceEmailHint', { email: user.email })}
            </Alert>
          ) : (
            <Alert severity="warning">{t('users.resetChoiceNoEmail')}</Alert>
          )}
        </Stack>
      </DialogContent>
      <DialogActions
        sx={{
          px: { xs: 2, sm: 3 },
          py: { xs: 2, sm: 2 },
          flexDirection: 'column-reverse',
          alignItems: 'stretch',
          gap: 1,
          '& > :not(style) ~ :not(style)': { ml: 0 },
          '& .MuiButton-root': {
            m: 0,
            width: '100%',
            justifyContent: 'center',
            whiteSpace: 'normal',
            lineHeight: 1.25,
            py: 1,
            textAlign: 'center',
          },
        }}
      >
        <Button onClick={onClose} disabled={sending}>
          {t('common.cancel')}
        </Button>
        <Button variant="outlined" color="warning" startIcon={<KeyIcon />} onClick={onGenerate} disabled={sending}>
          {t('users.resetChoiceGenerate')}
        </Button>
        <Button variant="contained" startIcon={<EmailIcon />} onClick={onSendEmail} disabled={sending || !hasEmail}>
          {sending ? t('auth.sending') : t('users.resetChoiceSendEmail')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

/** Edits the name, course and group of a user and shows the history of changes. */
function UserDialog({
  user, onClose, onResetPassword, resetting,
}: {
  user: User
  onClose: () => void
  onResetPassword: (user: User) => void
  resetting: boolean
}) {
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
          <Divider />
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2} sx={{ alignItems: { sm: 'center' } }}>
            <Stack sx={{ flexGrow: 1 }}>
              <Typography variant="subtitle1">{t('users.password')}</Typography>
              <Typography variant="body2" color="text.secondary">
                {t('users.resetPasswordHint')}
              </Typography>
            </Stack>
            <Button
              variant="outlined"
              color="warning"
              startIcon={<KeyIcon />}
              disabled={resetting}
              onClick={() => onResetPassword(user)}
            >
              {t('users.resetPassword')}
            </Button>
          </Stack>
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
  const { user: me, googleEnabled, mailEnabled } = useMe()
  const { notify, fail } = useNotify()
  const [search, setSearch] = useState('')
  const [role, setRole] = useState('')
  const [page, setPage] = useState(0)
  const [tab, setTab] = useState<'users' | 'changes'>('users')
  const [editing, setEditing] = useState<User | null>(null)
  const [resetChoice, setResetChoice] = useState<User | null>(null)
  const [resetResult, setResetResult] = useState<{ user: User; password: string } | null>(null)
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
  const resetPassword = useMutation({
    mutationFn: (u: User) =>
      api<{ password: string }>('POST', `/admin/users/${u.id}/reset-password`).then((r) => ({ user: u, password: r.password })),
    onSuccess: (res) => {
      setResetResult(res)
      setEditing(null)
      qc.invalidateQueries({ queryKey: ['users'] })
      qc.invalidateQueries({ queryKey: ['userChanges'] })
      qc.invalidateQueries({ queryKey: ['me'] })
    },
    onError: fail,
  })
  const sendResetEmail = useMutation({
    mutationFn: (u: User) => api<{ ok: boolean }>('POST', `/admin/users/${u.id}/reset-password/email`),
    onSuccess: (_res, u) => {
      setResetChoice(null)
      setEditing(null)
      notify(t('users.resetChoiceEmailSent', { email: u.email }))
    },
    onError: fail,
  })
  const requestResetPassword = (u: User) => {
    if (mailEnabled) setResetChoice(u)
    else resetPassword.mutate(u)
  }
  const generatePassword = (u: User) => {
    setResetChoice(null)
    resetPassword.mutate(u)
  }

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
              sx={{ minWidth: { xs: 0, sm: 200 }, width: { xs: '100%', sm: 'auto' } }}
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
                        <TableCell align="right" sx={{ width: '1%', whiteSpace: 'nowrap' }}>
                          <Tooltip title={t('users.resetPassword')}>
                            <span>
                              <IconButton
                                size="small"
                                disabled={resetPassword.isPending || sendResetEmail.isPending}
                                onClick={() => requestResetPassword(u)}
                                aria-label={t('users.resetPassword')}
                              >
                                <KeyIcon fontSize="small" />
                              </IconButton>
                            </span>
                          </Tooltip>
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
      {editing && (
        <UserDialog
          key={editing.id}
          user={editing}
          onClose={() => setEditing(null)}
          onResetPassword={requestResetPassword}
          resetting={resetPassword.isPending || sendResetEmail.isPending}
        />
      )}
      {resetChoice && (
        <ResetChoiceDialog
          user={resetChoice}
          sending={sendResetEmail.isPending}
          onSendEmail={() => sendResetEmail.mutate(resetChoice)}
          onGenerate={() => generatePassword(resetChoice)}
          onClose={() => setResetChoice(null)}
        />
      )}
      {resetResult && (
        <ResetPasswordDialog user={resetResult.user} password={resetResult.password} onClose={() => setResetResult(null)} />
      )}
    </Stack>
  )
}
