import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link as RouterLink, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import {
  Alert, Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, Divider, FormControlLabel, Link,
  MenuItem, Paper, Stack, TextField, Typography,
} from '@mui/material'
import FingerprintIcon from '@mui/icons-material/Fingerprint'
import { useTranslation } from 'react-i18next'
import { api, ApiError, type Role } from '../api'
import { errorText, readStored, useMe, useNotify, useRefreshMe, writeStored } from '../util'
import { loginWithPasskey, passkeysSupported } from '../passkey'
import LogoBackdrop from '../components/LogoBackdrop'
import PrivacyPolicy from '../components/PrivacyPolicy'

function AuthCard({ title, children, onSubmit }: { title: string; children?: ReactNode; onSubmit?: (e: FormEvent) => void }) {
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
  const [errorCode, setErrorCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false) // a confirmation e-mail was sent instead of signing in
  const submit = (request: () => Promise<{ verificationRequired?: boolean } | unknown>) => async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    setErrorCode('')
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
      setErrorCode(err instanceof ApiError ? err.code : '')
    } finally {
      setBusy(false)
    }
  }
  return { error, errorCode, busy, sent, submit }
}

/** The "G" logo Google requires on sign-in buttons. */
function GoogleLogo() {
  return (
    <Box component="svg" viewBox="0 0 48 48" sx={{ width: 20, height: 20, mr: 1 }} aria-hidden>
      <path
        fill="#EA4335"
        d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
      />
      <path
        fill="#4285F4"
        d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
      />
      <path
        fill="#FBBC05"
        d="M10.53 28.59A14.5 14.5 0 0 1 9.77 24c0-1.6.28-3.14.76-4.59l-7.98-6.19A23.94 23.94 0 0 0 0 24c0 3.88.93 7.54 2.56 10.78l7.97-6.19z"
      />
      <path
        fill="#34A853"
        d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
      />
    </Box>
  )
}

/** Sends the user to Google's consent screen; the server drives the rest. */
export function GoogleButton({ label, href = '/api/auth/google/start', disabled = false }: { label: string; href?: string; disabled?: boolean }) {
  return (
    <Button
      fullWidth
      size="large"
      variant="outlined"
      sx={{ justifyContent: 'center', textTransform: 'none' }}
      href={href}
      disabled={disabled}
      onClick={(e) => {
        if (disabled) e.preventDefault()
      }}
    >
      <GoogleLogo />
      {label}
    </Button>
  )
}

/** Consent to personal data processing; the link shows the full policy right in the registration form. */
function ConsentCheckbox({ checked, onChange }: { checked: boolean; onChange: (checked: boolean) => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <>
      <FormControlLabel
        control={<Checkbox checked={checked} onChange={(e) => onChange(e.target.checked)} />}
        sx={{ alignItems: 'flex-start', m: 0 }}
        label={
          <Typography variant="body2" sx={{ pt: 1 }}>
            {t('auth.consentPrefix')}{' '}
            <Link
              component="button"
              type="button"
              underline="always"
              onClick={(e) => {
                e.preventDefault()
                e.stopPropagation()
                setOpen(true)
              }}
            >
              {t('auth.consentPersonalData')}
            </Link>
          </Typography>
        }
      />
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        maxWidth="md"
        fullWidth
        scroll="paper"
        aria-labelledby="privacy-policy-dialog-title"
      >
        <DialogTitle id="privacy-policy-dialog-title">{t('privacy.title')}</DialogTitle>
        <DialogContent dividers>
          <PrivacyPolicy hideTitle />
        </DialogContent>
        <DialogActions sx={{ px: 3, py: 2, justifyContent: 'space-between', flexWrap: 'wrap', gap: 1 }}>
          <Button component={RouterLink} to="/privacy" target="_blank" rel="noopener noreferrer">
            {t('privacy.openPage')}
          </Button>
          <Button variant="contained" onClick={() => setOpen(false)}>
            {t('common.close')}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  )
}

/** A divider between the password form and the Google button. */
function OrDivider() {
  const { t } = useTranslation()
  return <Divider sx={{ my: 1 }}>{t('auth.or')}</Divider>
}

/** The same shape the server accepts: local@domain.tld without spaces. */
function emailValid(v: string) {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v.trim())
}

function validPassword(v: string) {
  return v.length >= 8 && new TextEncoder().encode(v).length <= 72
}

/** The e-mail error shows after the field is left, not on every keystroke. */
function useEmailError() {
  const [touched, setTouched] = useState(false)
  return {
    emailProps: {
      onFocus: () => setTouched(false),
      onBlur: () => setTouched(true),
    },
    showEmailError: (bad: boolean) => bad && touched,
  }
}

const MAIL_COOLDOWN_SEC = 120
const mailCooldownKey = (email: string) => `mail-cooldown:${email.trim().toLowerCase()}`

function formatCooldown(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

/** Two-minute button countdown kept across pages and reloads for one address. */
function useMailCooldown(email: string, initialStart = false) {
  const key = mailCooldownKey(email)
  const readDeadline = () => {
    const saved = Number(readStored(key))
    return Number.isFinite(saved) && saved > Date.now() ? saved : 0
  }
  const [deadline, setDeadline] = useState(() => {
    const saved = readDeadline()
    if (saved) return saved
    if (initialStart && email.trim()) {
      const next = Date.now() + MAIL_COOLDOWN_SEC * 1000
      writeStored(key, String(next))
      return next
    }
    return 0
  })
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    setDeadline(readDeadline())
    setNow(Date.now())
  }, [key])
  useEffect(() => {
    if (deadline <= Date.now()) return
    const timer = window.setInterval(() => {
      const current = Date.now()
      setNow(current)
      if (current >= deadline) window.clearInterval(timer)
    }, 1000)
    return () => window.clearInterval(timer)
  }, [deadline])
  const remaining = deadline > now ? Math.ceil((deadline - now) / 1000) : 0
  const start = useCallback(() => {
    const next = Date.now() + MAIL_COOLDOWN_SEC * 1000
    setNow(Date.now())
    setDeadline(next)
    if (key) writeStored(key, String(next))
  }, [key])
  return { remaining, start }
}



/** Shown after registration when the address still has to be confirmed by a link. */
function VerificationSentCard({ title, email }: { title: string; email: string }) {
  const { t } = useTranslation()
  const { notify } = useNotify()
  const [sending, setSending] = useState(false)
  const [resent, setResent] = useState(false)
  const cooldown = useMailCooldown(email, true)
  const resend = async () => {
    if (sending || cooldown.remaining > 0 || !emailValid(email)) return
    setSending(true)
    try {
      await api('POST', '/auth/verification/resend', { email })
      setResent(true)
      cooldown.start()
      notify(t('auth.verificationResent', { email }))
    } catch (err) {
      notify(errorText(t, err), 'error')
    } finally {
      setSending(false)
    }
  }
  return (
    <AuthCard title={title}>
      <Alert severity="success">{t('auth.verificationSent', { email })}</Alert>
      <Typography variant="body2" color="text.secondary">
        {t('auth.verificationHint')}
      </Typography>
      {resent && <Alert severity="info">{t('auth.verificationResent', { email })}</Alert>}
      <Button variant="outlined" size="large" disabled={sending || cooldown.remaining > 0} onClick={resend}>
        {sending
          ? t('auth.sending')
          : cooldown.remaining > 0
            ? t('auth.retryIn', { time: formatCooldown(cooldown.remaining) })
            : t('auth.resendEmail')}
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

export function Login() {
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const refresh = useRefreshMe()
  const [params] = useSearchParams()
  const { googleEnabled, registrationMode, passkeysEnabled } = useMe()
  const googleError = params.get('googleError')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [resending, setResending] = useState(false)
  const [resent, setResent] = useState(false)
  const [passkeyBusy, setPasskeyBusy] = useState(false)
  const [passkeyError, setPasskeyError] = useState('')
  const { notify } = useNotify()
  const cooldown = useMailCooldown(email)
  const badEmail = email.trim() !== '' && !emailValid(email)
  const { emailProps, showEmailError } = useEmailError()
  const target = (location.state as { from?: string } | null)?.from ?? '/'
  const { error, errorCode, busy, submit } = useAuthSubmit(target)
  const passkeyAvailable = passkeysEnabled && passkeysSupported()
  const loginPasskey = async () => {
    if (passkeyBusy || busy) return
    setPasskeyBusy(true)
    setPasskeyError('')
    try {
      await loginWithPasskey()
      await refresh()
      navigate(target, { replace: true })
    } catch (err) {
      setPasskeyError(errorText(t, err))
    } finally {
      setPasskeyBusy(false)
    }
  }
  const resendVerification = async () => {
    if (!emailValid(email) || resending || cooldown.remaining > 0) return
    setResending(true)
    try {
      await api('POST', '/auth/verification/resend', { email })
      setResent(true)
      cooldown.start()
      notify(t('auth.verificationResent', { email }))
    } catch (err) {
      notify(errorText(t, err), 'error')
    } finally {
      setResending(false)
    }
  }
  return (
    <AuthCard title={t('auth.loginTitle')} onSubmit={submit(() => api('POST', '/auth/login', { email, password }))}>
      {googleError && <Alert severity="error">{t(`errors.${googleError}`, { defaultValue: googleError })}</Alert>}
      {error && errorCode !== 'email_not_verified' && <Alert severity="error">{error}</Alert>}
      {passkeyError && <Alert severity="error">{passkeyError}</Alert>}
      {errorCode === 'email_not_verified' && (
        <Alert
          severity="warning"
          action={
            <Button color="inherit" size="small" onClick={resendVerification} disabled={resending || !emailValid(email) || cooldown.remaining > 0}>
              {resending
                ? t('auth.sending')
                : cooldown.remaining > 0
                  ? t('auth.retryIn', { time: formatCooldown(cooldown.remaining) })
                  : t('auth.resendEmail')}
            </Button>
          }
        >
          {resent ? t('auth.verificationResent', { email }) : t('auth.emailNotVerifiedHint', { email })}
        </Alert>
      )}
      <TextField
        label={t('auth.email')}
        type="email"
        autoComplete="email"
        value={email}
        onChange={(e) => {
          setEmail(e.target.value)
          setResent(false)
        }}
        error={showEmailError(badEmail)}
        helperText={showEmailError(badEmail) ? t('auth.invalidEmail') : undefined}
        required
        autoFocus
        {...emailProps}
      />
      <TextField label={t('auth.password')} type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
      <Typography variant="body2" sx={{ textAlign: 'right', mt: -1 }}>
        <Link component={RouterLink} to="/forgot">
          {t('auth.forgotPassword')}
        </Link>
      </Typography>
      <Button type="submit" variant="contained" size="large" disabled={busy || passkeyBusy || !email || !password || badEmail}>
        {t('auth.login')}
      </Button>
      {(passkeyAvailable || googleEnabled) && <OrDivider />}
      {passkeyAvailable && (
        <Button
          type="button"
          variant="outlined"
          size="large"
          startIcon={<FingerprintIcon />}
          onClick={() => void loginPasskey()}
          disabled={busy || passkeyBusy}
        >
          {passkeyBusy ? t('auth.passkeyWaiting') : t('auth.passkeyLogin')}
        </Button>
      )}
      {googleEnabled && <GoogleButton label={t('auth.googleLogin')} disabled={passkeyBusy} />}
      {registrationMode !== 'invite' && (
        <Typography variant="body2">
          {t('auth.noAccount')}{' '}
          <Link component={RouterLink} to="/register">
            {t('auth.register')}
          </Link>
        </Typography>
      )}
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
  const { googleEnabled, registrationMode, registrationDomains, loading } = useMe()
  const [profile, setProfile] = useState(emptyProfile)
  const [course, setCourse] = useState('')
  const [group, setGroup] = useState('')
  const [consent, setConsent] = useState(false)
  const { error, busy, sent, submit } = useAuthSubmit('/')
  const { emailProps, showEmailError } = useEmailError()
  if (loading) {
    return (
      <AuthCard title={t('auth.registerTitle')}>
        <Typography>{t('common.loading')}</Typography>
      </AuthCard>
    )
  }
  if (registrationMode === 'invite') {
    return (
      <AuthCard title={t('auth.registerTitle')}>
        <Alert severity="info">{t('auth.registrationClosed')}</Alert>
        <Button component={RouterLink} to="/invite" variant="contained" size="large">
          {t('auth.inviteTitle')}
        </Button>
        <Button component={RouterLink} to="/login" variant="outlined">
          {t('auth.login')}
        </Button>
      </AuthCard>
    )
  }
  if (sent) {
    return <VerificationSentCard title={t('auth.registerTitle')} email={profile.email} />
  }
  // The rest of the form appears only after a valid e-mail and a password are in.
  const badEmail = profile.email.trim() !== '' && !emailValid(profile.email)
  const domains = registrationDomains.map((d) => d.toLowerCase())
  const emailDomain = profile.email.trim().toLowerCase().split('@')[1] ?? ''
  const badDomain = registrationMode === 'domain' && emailValid(profile.email) && !domains.includes(emailDomain)
  const domainHint = registrationMode === 'domain'
    ? (domains.length ? t('auth.domainAllowed', { domains: domains.join(', ') }) : t('auth.domainNone'))
    : undefined
  const accountReady = emailValid(profile.email) && !badDomain && profile.password.length >= 8
  const complete = accountReady && profile.lastName && profile.firstName && course && group && consent
  const set = (name: keyof Profile, value: string) => setProfile({ ...profile, [name]: value })
  const submitRegistration = submit(() => api('POST', '/auth/register', { ...profile, course: Number(course), group }))
  return (
    <AuthCard
      title={t('auth.registerTitle')}
      onSubmit={(e) => {
        if (!complete || !consent) {
          e.preventDefault()
          return
        }
        void submitRegistration(e)
      }}
    >
      {error && <Alert severity="error">{error}</Alert>}
      {googleEnabled && (
        <>
          <GoogleButton label={t('auth.googleRegister')} disabled={!consent} />
          <ConsentCheckbox checked={consent} onChange={setConsent} />
          <OrDivider />
        </>
      )}
      {!googleEnabled && <ConsentCheckbox checked={consent} onChange={setConsent} />}
      <TextField
        label={t('auth.email')}
        type="email"
        autoComplete="email"
        required
        autoFocus
        value={profile.email}
        onChange={(e) => set('email', e.target.value)}
        error={showEmailError(badEmail || badDomain)}
        helperText={
          showEmailError(badEmail || badDomain)
            ? badEmail
              ? t('auth.invalidEmail')
              : t('auth.domainNotAllowed', { domains: domains.join(', ') })
            : domainHint
        }
        {...emailProps}
      />
      <TextField label={t('auth.password')} type="password" autoComplete="new-password" required helperText={t('auth.passwordHint')} value={profile.password} onChange={(e) => set('password', e.target.value)} />
      {accountReady && (
        <>
          <NameFields
            lastName={profile.lastName}
            setLastName={(v) => set('lastName', v)}
            firstName={profile.firstName}
            setFirstName={(v) => set('firstName', v)}
            middleName={profile.middleName}
            setMiddleName={(v) => set('middleName', v)}
          />
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField select label={t('auth.course')} value={course} onChange={(e) => setCourse(e.target.value)} required sx={{ width: { xs: '100%', sm: 140 } }}>
              {[1, 2, 3, 4, 5, 6].map((n) => (
                <MenuItem key={n} value={n}>
                  {n}
                </MenuItem>
              ))}
            </TextField>
            <TextField label={t('auth.group')} value={group} onChange={(e) => setGroup(e.target.value)} required fullWidth />
          </Stack>
        </>
      )}
      <Button type="submit" variant="contained" size="large" disabled={busy || !complete || !consent}>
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

/** After the first Google sign-in: confirm the name and add course and group. */
export function GoogleFinish() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const refresh = useRefreshMe()
  const { loading, user } = useMe()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [lastName, setLastName] = useState('')
  const [firstName, setFirstName] = useState('')
  const [middleName, setMiddleName] = useState('')
  const [course, setCourse] = useState('')
  const [group, setGroup] = useState('')
  const [consent, setConsent] = useState(false)
  const started = useRef(false)

  // Prefill from the profile stored by the Google callback once it arrives.
  useEffect(() => {
    if (user && !started.current) {
      started.current = true
      setLastName((v) => v || user.lastName)
      setFirstName((v) => v || user.firstName)
      setMiddleName((v) => v || user.middleName)
    }
  }, [user])

  useEffect(() => {
    if (!loading && !user) navigate('/login', { replace: true })
    if (!loading && user && user.course !== null) navigate('/', { replace: true })
  }, [loading, user, navigate])

  if (loading || !user) return <AuthCard title={t('auth.googleTitle')} />

  const complete = lastName.trim() && firstName.trim() && course && group.trim() && consent
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (!complete || !consent) return
    setBusy(true)
    setError('')
    try {
      await api('POST', '/auth/google/profile', { lastName, firstName, middleName, course: Number(course), group })
      await refresh()
      navigate('/', { replace: true })
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <AuthCard title={t('auth.googleTitle')} onSubmit={save}>
      <Alert severity="info">{t('auth.googleHint', { email: user.email })}</Alert>
      {error && <Alert severity="error">{error}</Alert>}
      <NameFields autoFocusFirst lastName={lastName} setLastName={setLastName} firstName={firstName} setFirstName={setFirstName} middleName={middleName} setMiddleName={setMiddleName} />
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
        <TextField select label={t('auth.course')} value={course} onChange={(e) => setCourse(e.target.value)} required sx={{ width: { xs: '100%', sm: 140 } }}>
          {[1, 2, 3, 4, 5, 6].map((n) => (
            <MenuItem key={n} value={n}>
              {n}
            </MenuItem>
          ))}
        </TextField>
        <TextField label={t('auth.group')} value={group} onChange={(e) => setGroup(e.target.value)} required fullWidth />
      </Stack>
      <ConsentCheckbox checked={consent} onChange={setConsent} />
      <Button type="submit" variant="contained" size="large" disabled={busy || !complete || !consent}>
        {t('auth.googleFinish')}
      </Button>
    </AuthCard>
  )
}

function NameFields({
  lastName, setLastName, firstName, setFirstName, middleName, setMiddleName, autoFocusFirst = false,
}: {
  lastName: string
  setLastName: (v: string) => void
  firstName: string
  setFirstName: (v: string) => void
  middleName: string
  setMiddleName: (v: string) => void
  /** Focus the first field on mount: only for pages that start with these fields —
      in the register form they appear while the participant is still typing the password. */
  autoFocusFirst?: boolean
}) {
  const { t } = useTranslation()
  return (
    <>
      <TextField label={t('auth.lastName')} autoComplete="family-name" value={lastName} onChange={(e) => setLastName(e.target.value)} required autoFocus={autoFocusFirst} />
      <TextField label={t('auth.firstName')} autoComplete="given-name" value={firstName} onChange={(e) => setFirstName(e.target.value)} required />
      <TextField label={t('auth.middleName')} autoComplete="additional-name" value={middleName} onChange={(e) => setMiddleName(e.target.value)} />
    </>
  )
}

/** First sign-in of an administrator or observer: the invite code, then the account details. */
export function Invite() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const { googleEnabled } = useMe()
  const googleError = params.get('googleError')
  const [code, setCode] = useState('')
  const [role, setRole] = useState<Role | null>(null)
  const [profile, setProfile] = useState(emptyProfile)
  const [checkError, setCheckError] = useState('')
  const [checking, setChecking] = useState(false)
  const [course, setCourse] = useState('')
  const [group, setGroup] = useState('')
  const [consent, setConsent] = useState(false)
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
    return <VerificationSentCard title={t('auth.inviteTitle')} email={profile.email} />
  }
  if (!role) {
    return (
      <AuthCard title={t('auth.inviteTitle')} onSubmit={check}>
        <Typography variant="body2" color="text.secondary">
          {t('auth.inviteHint')}
        </Typography>
        {googleError && <Alert severity="error">{t(`errors.${googleError}`, { defaultValue: googleError })}</Alert>}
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
  const participant = role === 'participant'
  const complete = emailValid(profile.email) && profile.password.length >= 8 && profile.lastName && profile.firstName &&
    (!participant || (course && group.trim())) && consent
  const submitInvite = submit(() => api('POST', '/auth/invite/register', participant
    ? { ...profile, code, course: Number(course), group }
    : { ...profile, code }))
  return (
    <AuthCard
      title={t('auth.inviteTitle')}
      onSubmit={(e) => {
        if (!complete || !consent) {
          e.preventDefault()
          return
        }
        void submitInvite(e)
      }}
    >
      <Alert severity="info">{t('auth.inviteRole', { role: t(`roles.${role}`) })}</Alert>
      {googleError && <Alert severity="error">{t(`errors.${googleError}`, { defaultValue: googleError })}</Alert>}
      {error && <Alert severity="error">{error}</Alert>}
      {googleEnabled && (
        <>
          <GoogleButton
            label={t('auth.inviteGoogle')}
            href={`/api/auth/google/invite?code=${encodeURIComponent(code.trim().toUpperCase())}`}
            disabled={!consent}
          />
          <ConsentCheckbox checked={consent} onChange={setConsent} />
          <OrDivider />
        </>
      )}
      {!googleEnabled && <ConsentCheckbox checked={consent} onChange={setConsent} />}
      <ProfileFields value={profile} onChange={setProfile} />
      {participant && (
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
          <TextField select label={t('auth.course')} value={course} onChange={(e) => setCourse(e.target.value)} required sx={{ width: { xs: '100%', sm: 140 } }}>
            {[1, 2, 3, 4, 5, 6].map((n) => (
              <MenuItem key={n} value={n}>
                {n}
              </MenuItem>
            ))}
          </TextField>
          <TextField label={t('auth.group')} value={group} onChange={(e) => setGroup(e.target.value)} required fullWidth />
        </Stack>
      )}
      <Button type="submit" variant="contained" size="large" disabled={busy || !complete || !consent}>
        {t('auth.createAccount')}
      </Button>
    </AuthCard>
  )
}

/** Request a password-reset link by e-mail. */
export function ForgotPassword() {
  const { t } = useTranslation()
  const [email, setEmail] = useState('')
  const [sent, setSent] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const cooldown = useMailCooldown(email)
  const badEmail = email.trim() !== '' && !emailValid(email)
  const { emailProps, showEmailError } = useEmailError()
  const send = async () => {
    if (!emailValid(email) || busy || cooldown.remaining > 0) return
    setBusy(true)
    setError('')
    try {
      await api('POST', '/auth/password/forgot', { email })
      cooldown.start()
      setSent(true)
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }
  const save = (e: FormEvent) => {
    e.preventDefault()
    void send()
  }
  if (sent) {
    return (
      <AuthCard title={t('auth.forgotTitle')}>
        <Alert severity="success">{t('auth.forgotSent')}</Alert>
        <Button variant="outlined" size="large" disabled={busy || cooldown.remaining > 0} onClick={() => void send()}>
          {busy
            ? t('auth.sending')
            : cooldown.remaining > 0
              ? t('auth.retryIn', { time: formatCooldown(cooldown.remaining) })
              : t('auth.resendEmail')}
        </Button>
        <Button component={RouterLink} to="/login" variant="contained" size="large">
          {t('auth.login')}
        </Button>
      </AuthCard>
    )
  }
  return (
    <AuthCard title={t('auth.forgotTitle')} onSubmit={save}>
      {error && <Alert severity="error">{error}</Alert>}
      <Typography variant="body2" color="text.secondary">
        {t('auth.forgotHint')}
      </Typography>
      <TextField
        label={t('auth.email')}
        type="email"
        autoComplete="email"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        error={showEmailError(badEmail)}
        helperText={showEmailError(badEmail) ? t('auth.invalidEmail') : undefined}
        required
        autoFocus
        {...emailProps}
      />
      <Button type="submit" variant="contained" size="large" disabled={busy || !emailValid(email) || cooldown.remaining > 0}>
        {busy
          ? t('auth.sending')
          : cooldown.remaining > 0
            ? t('auth.retryIn', { time: formatCooldown(cooldown.remaining) })
            : t('auth.sendResetLink')}
      </Button>
      <Typography variant="body2">
        <Link component={RouterLink} to="/login">
          {t('auth.login')}
        </Link>
      </Typography>
    </AuthCard>
  )
}

/** Target of the password-reset link: set a new password. */
export function ResetPassword() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const token = params.get('token') ?? ''
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [done, setDone] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const mismatch = confirm !== '' && confirm !== password
  const valid = validPassword(password) && confirm === password
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (!valid || busy) return
    setBusy(true)
    setError('')
    try {
      await api('POST', '/auth/password/reset', { token, newPassword: password })
      setDone(true)
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }
  if (!token) {
    return (
      <AuthCard title={t('auth.resetTitle')}>
        <Alert severity="error">{t('errors.invalid_token')}</Alert>
        <Button component={RouterLink} to="/forgot" variant="contained">
          {t('auth.forgotPassword')}
        </Button>
      </AuthCard>
    )
  }
  if (done) {
    return (
      <AuthCard title={t('auth.resetTitle')}>
        <Alert severity="success">{t('auth.resetDone')}</Alert>
        <Button component={RouterLink} to="/login" variant="contained" size="large">
          {t('auth.login')}
        </Button>
      </AuthCard>
    )
  }
  return (
    <AuthCard title={t('auth.resetTitle')} onSubmit={save}>
      {error && <Alert severity="error">{error}</Alert>}
      <Typography variant="body2" color="text.secondary">
        {t('auth.resetHint')}
      </Typography>
      <TextField
        label={t('auth.newPassword')}
        type="password"
        autoComplete="new-password"
        value={password}
        onChange={(e) => setPassword(e.target.value)}
        helperText={t('auth.passwordHint')}
        required
        autoFocus
      />
      <TextField
        label={t('auth.confirmPassword')}
        type="password"
        autoComplete="new-password"
        value={confirm}
        onChange={(e) => setConfirm(e.target.value)}
        error={mismatch}
        helperText={mismatch ? t('auth.passwordMismatch') : undefined}
        required
      />
      <Button type="submit" variant="contained" size="large" disabled={busy || !valid}>
        {busy ? t('auth.sending') : t('auth.changePassword')}
      </Button>
    </AuthCard>
  )
}

/** Target of the link from the confirmation e-mail. */
export function Verify() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const refresh = useRefreshMe()
  const navigate = useNavigate()
  const [state, setState] = useState<'pending' | 'ok' | string>('pending')
  const started = useRef(false)
  useEffect(() => {
    if (started.current) return // the token is single-use: do not send it twice
    started.current = true
    api('POST', '/auth/verify', { token: params.get('token') ?? '' })
      .then(async () => {
        // The server opens the session together with confirming the address.
        await refresh()
        setState('ok')
        navigate('/', { replace: true })
      })
      .catch((e) => setState(errorText(t, e)))
  }, [params, t, refresh, navigate])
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
