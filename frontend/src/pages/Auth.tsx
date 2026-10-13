import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link as RouterLink, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { Alert, Box, Button, Link, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material'
import { useTranslation } from 'react-i18next'
import { api, type Role } from '../api'
import { errorText, useRefreshMe } from '../util'
import LogoBackdrop from '../components/LogoBackdrop'

function AuthCard({ title, children, onSubmit }: { title: string; children: ReactNode; onSubmit?: (e: FormEvent) => void }) {
  return (
    <Box sx={{ display: 'flex', justifyContent: 'center', pt: { xs: 1, sm: 4 } }}>
      <LogoBackdrop />
      <Paper variant="outlined" sx={{ p: { xs: 2, sm: 4 }, width: '100%', maxWidth: 480 }}>
        <Typography variant="h5" sx={{ mb: 3 }}>
          {title}
        </Typography>
        <Stack component="form" spacing={2} onSubmit={onSubmit} noValidate>
          {children}
        </Stack>
      </Paper>
    </Box>
  )
}

/** Runs the request, then reloads the session and goes to the target page. */
function useAuthSubmit(target: string) {
  const { t } = useTranslation()
  const refresh = useRefreshMe()
  const navigate = useNavigate()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false) // a confirmation e-mail was sent instead of signing in
  const submit = (request: () => Promise<{ verificationRequired?: boolean } | unknown>) => async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      const res = (await request()) as { verificationRequired?: boolean }
      if (res?.verificationRequired) {
        setSent(true)
        return
      }
      await refresh()
      navigate(target, { replace: true })
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }
  return { error, busy, sent, submit }
}

export function Login() {
  const { t } = useTranslation()
  const location = useLocation()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { error, busy, submit } = useAuthSubmit((location.state as { from?: string } | null)?.from ?? '/')
  return (
    <AuthCard title={t('auth.loginTitle')} onSubmit={submit(() => api('POST', '/auth/login', { email, password }))}>
      {error && <Alert severity="error">{error}</Alert>}
      <TextField label={t('auth.email')} type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus />
      <TextField label={t('auth.password')} type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
      <Button type="submit" variant="contained" size="large" disabled={busy || !email || !password}>
        {t('auth.login')}
      </Button>
      <Typography variant="body2">
        {t('auth.noAccount')}{' '}
        <Link component={RouterLink} to="/register">
          {t('auth.register')}
        </Link>
      </Typography>
      <Typography variant="body2">
        <Link component={RouterLink} to="/invite">
          {t('auth.haveInvite')}
        </Link>
      </Typography>
    </AuthCard>
  )
}

interface Profile {
  email: string
  password: string
  lastName: string
  firstName: string
  middleName: string
}

const emptyProfile: Profile = { email: '', password: '', lastName: '', firstName: '', middleName: '' }

function ProfileFields({ value, onChange }: { value: Profile; onChange: (v: Profile) => void }) {
  const { t } = useTranslation()
  const field = (name: keyof Profile) => ({
    value: value[name],
    onChange: (e: { target: { value: string } }) => onChange({ ...value, [name]: e.target.value }),
  })
  return (
    <>
      <TextField label={t('auth.email')} type="email" autoComplete="email" required {...field('email')} />
      <TextField label={t('auth.password')} type="password" autoComplete="new-password" required helperText={t('auth.passwordHint')} {...field('password')} />
      <TextField label={t('auth.lastName')} autoComplete="family-name" required {...field('lastName')} />
      <TextField label={t('auth.firstName')} autoComplete="given-name" required {...field('firstName')} />
      <TextField label={t('auth.middleName')} autoComplete="additional-name" {...field('middleName')} />
    </>
  )
}

export function Register() {
  const { t } = useTranslation()
  const [profile, setProfile] = useState(emptyProfile)
  const [course, setCourse] = useState('')
  const [group, setGroup] = useState('')
  const { error, busy, sent, submit } = useAuthSubmit('/')
  if (sent) {
    return (
      <AuthCard title={t('auth.registerTitle')}>
        <Alert severity="success">{t('auth.verificationSent', { email: profile.email })}</Alert>
      </AuthCard>
    )
  }
  const complete = profile.email && profile.password.length >= 8 && profile.lastName && profile.firstName && course && group
  return (
    <AuthCard title={t('auth.registerTitle')} onSubmit={submit(() => api('POST', '/auth/register', { ...profile, course: Number(course), group }))}>
      {error && <Alert severity="error">{error}</Alert>}
      <ProfileFields value={profile} onChange={setProfile} />
      <Stack direction="row" spacing={2}>
        <TextField select label={t('auth.course')} value={course} onChange={(e) => setCourse(e.target.value)} required sx={{ width: 140 }}>
          {[1, 2, 3, 4, 5, 6].map((n) => (
            <MenuItem key={n} value={n}>
              {n}
            </MenuItem>
          ))}
        </TextField>
        <TextField label={t('auth.group')} value={group} onChange={(e) => setGroup(e.target.value)} required fullWidth />
      </Stack>
      <Button type="submit" variant="contained" size="large" disabled={busy || !complete}>
        {t('auth.register')}
      </Button>
      <Typography variant="body2">
        {t('auth.haveAccount')}{' '}
        <Link component={RouterLink} to="/login">
          {t('auth.login')}
        </Link>
      </Typography>
    </AuthCard>
  )
}

/** First sign-in of an administrator or observer: the invite code, then the account details. */
export function Invite() {
  const { t } = useTranslation()
  const [code, setCode] = useState('')
  const [role, setRole] = useState<Role | null>(null)
  const [profile, setProfile] = useState(emptyProfile)
  const [checkError, setCheckError] = useState('')
  const [checking, setChecking] = useState(false)
  const { error, busy, sent, submit } = useAuthSubmit('/')

  const check = async (e: FormEvent) => {
    e.preventDefault()
    setChecking(true)
    setCheckError('')
    try {
      setRole((await api<{ role: Role }>('POST', '/auth/invite/check', { code })).role)
    } catch (err) {
      setCheckError(errorText(t, err))
    } finally {
      setChecking(false)
    }
  }

  if (sent) {
    return (
      <AuthCard title={t('auth.inviteTitle')}>
        <Alert severity="success">{t('auth.verificationSent', { email: profile.email })}</Alert>
      </AuthCard>
    )
  }
  if (!role) {
    return (
      <AuthCard title={t('auth.inviteTitle')} onSubmit={check}>
        <Typography variant="body2" color="text.secondary">
          {t('auth.inviteHint')}
        </Typography>
        {checkError && <Alert severity="error">{checkError}</Alert>}
        <TextField
          label={t('auth.inviteCode')}
          value={code}
          onChange={(e) => setCode(e.target.value.toUpperCase())}
          placeholder="XXXX-XXXX-XXXX-XXXX"
          required
          autoFocus
          slotProps={{ htmlInput: { style: { fontFamily: 'monospace', letterSpacing: 1 } } }}
        />
        <Button type="submit" variant="contained" size="large" disabled={checking || !code.trim()}>
          {t('common.continue')}
        </Button>
      </AuthCard>
    )
  }
  const complete = profile.email && profile.password.length >= 8 && profile.lastName && profile.firstName
  return (
    <AuthCard title={t('auth.inviteTitle')} onSubmit={submit(() => api('POST', '/auth/invite/register', { ...profile, code }))}>
      <Alert severity="info">{t('auth.inviteRole', { role: t(`roles.${role}`) })}</Alert>
      {error && <Alert severity="error">{error}</Alert>}
      <ProfileFields value={profile} onChange={setProfile} />
      <Button type="submit" variant="contained" size="large" disabled={busy || !complete}>
        {t('auth.createAccount')}
      </Button>
    </AuthCard>
  )
}

/** Target of the link from the confirmation e-mail. */
export function Verify() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const [state, setState] = useState<'pending' | 'ok' | string>('pending')
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return // the token is single-use: do not send it twice
    started.current = true
    api('POST', '/auth/verify', { token: params.get('token') ?? '' })
      .then(() => setState('ok'))
      .catch((e) => setState(errorText(t, e)))
  }, [params, t])
  return (
    <AuthCard title={t('auth.verifyTitle')}>
      {state === 'pending' ? (
        <Typography>{t('common.loading')}</Typography>
      ) : state === 'ok' ? (
        <>
          <Alert severity="success">{t('auth.verified')}</Alert>
          <Button component={RouterLink} to="/login" variant="contained">
            {t('auth.login')}
          </Button>
        </>
      ) : (
        <Alert severity="error">{state}</Alert>
      )}
    </AuthCard>
  )
}
