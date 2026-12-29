import { Component, lazy, Suspense, useEffect, useLayoutEffect, useState, type ReactNode } from 'react'
import { Link as RouterLink, Navigate, Outlet, Route, Routes, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import {
  Alert, AppBar, Box, Button, Container, Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Toolbar, Tooltip,
  Typography,
} from '@mui/material'
import { useColorScheme } from '@mui/material/styles'
import StorageIcon from '@mui/icons-material/Storage'
import DarkModeIcon from '@mui/icons-material/DarkMode'
import LightModeIcon from '@mui/icons-material/LightMode'
import BrightnessAutoIcon from '@mui/icons-material/BrightnessAuto'
import AccountCircleIcon from '@mui/icons-material/AccountCircle'
import PaletteIcon from '@mui/icons-material/Palette'
import SettingsIcon from '@mui/icons-material/Settings'
import LogoutIcon from '@mui/icons-material/Logout'
import LinkIcon from '@mui/icons-material/Link'
import KeyIcon from '@mui/icons-material/Key'
import FingerprintIcon from '@mui/icons-material/Fingerprint'
import BugReportIcon from '@mui/icons-material/BugReport'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from './api'
import { passkeysSupported } from './passkey'
import { useMe, useNotify, useRefreshMe, userName } from './util'
import { loadContestPage } from './preload'
import Footer from './components/Footer'
import SchemaLoader from './components/SchemaLoader'
import ProctorAlertsBell from './components/ProctorAlertsBell'
import Home from './pages/Home'

const ContestPage = lazy(loadContestPage)
const SchemaPage = lazy(() => import('./pages/Schema'))
const AdminSchemas = lazy(() => import('./admin/Schemas'))
const AdminContests = lazy(() => import('./admin/Contests'))
const AdminContestTasks = lazy(() => import('./admin/ContestTasks'))
const AdminArchive = lazy(() => import('./admin/Archive'))
const AdminUsers = lazy(() => import('./admin/Users'))
const AdminInvites = lazy(() => import('./admin/Invites'))
const AdminReports = lazy(() => import('./admin/Reports'))
const AdminStatus = lazy(() => import('./admin/Status'))
const ReportError = lazy(() => import('./pages/ReportError'))
const Privacy = lazy(() => import('./pages/Privacy'))
const Changelog = lazy(() => import('./pages/Changelog'))
const ChangePasswordDialog = lazy(() => import('./components/ChangePasswordDialog'))
const AppearanceDialog = lazy(() => import('./components/AppearanceDialog'))
const PasskeysDialog = lazy(() => import('./components/PasskeysDialog'))
const PasskeyPrompt = lazy(() => import('./components/PasskeyPrompt'))
const Login = lazy(() => import('./pages/Auth').then((m) => ({ default: m.Login })))
const Register = lazy(() => import('./pages/Auth').then((m) => ({ default: m.Register })))
const Invite = lazy(() => import('./pages/Auth').then((m) => ({ default: m.Invite })))
const Verify = lazy(() => import('./pages/Auth').then((m) => ({ default: m.Verify })))
const ForgotPassword = lazy(() => import('./pages/Auth').then((m) => ({ default: m.ForgotPassword })))
const ResetPassword = lazy(() => import('./pages/Auth').then((m) => ({ default: m.ResetPassword })))
const GoogleFinish = lazy(() => import('./pages/Auth').then((m) => ({ default: m.GoogleFinish })))

export const Loading = ({ inline = false }: { inline?: boolean }) => (
  <Box
    sx={{
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'center',
      py: inline ? 3 : 4,
      ...(inline ? {} : { minHeight: { xs: 'calc(100dvh - 170px)', sm: 'calc(100dvh - 180px)' } }),
    }}
  >
    <SchemaLoader />
  </Box>
)

/**
 * Keeps a failure of one page from blanking the whole application: the error
 * is shown in place of the page, under the header. Going to another page
 * gives it a chance to render.
 */
class PageBoundary extends Component<{ resetKey: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidUpdate(prev: { resetKey: string }) {
    if (this.state.failed && prev.resetKey !== this.props.resetKey) this.setState({ failed: false })
  }

  componentDidCatch(error: unknown) {
    console.error('page failed to render', error)
  }

  render() {
    return this.state.failed ? <PageError /> : this.props.children
  }
}

function PageError() {
  const { t } = useTranslation()
  return (
    <Alert
      severity="error"
      action={
        <Button color="inherit" size="small" onClick={() => window.location.reload()}>
          {t('pageError.reload')}
        </Button>
      }
    >
      {t('pageError.text')}
    </Alert>
  )
}

function ThemeToggle() {
  const { t } = useTranslation()
  const { mode, setMode } = useColorScheme()
  const next = mode === 'system' ? 'light' : mode === 'light' ? 'dark' : 'system'
  const Icon = mode === 'light' ? LightModeIcon : mode === 'dark' ? DarkModeIcon : BrightnessAutoIcon
  return (
    <Tooltip title={t(`theme.${mode ?? 'system'}`)}>
      <IconButton color="inherit" onClick={() => setMode(next)} aria-label={t('theme.toggle')}>
        <Icon />
      </IconButton>
    </Tooltip>
  )
}

const adminLinks = [
  ['/admin/contests', 'nav.contests'],
  ['/admin/exams', 'nav.exams'],
  ['/admin/archive', 'nav.archive'],
  ['/admin/schemas', 'nav.schemas'],
  ['/admin/users', 'nav.users'],
  ['/admin/invites', 'nav.invites'],
  ['/admin/reports', 'nav.reports'],
  ['/admin/status', 'nav.status'],
] as const

function Header() {
  const { t } = useTranslation()
  const { user, isAdmin, isStaff, googleEnabled, registrationMode, passkeysEnabled } = useMe()
  const refresh = useRefreshMe()
  const navigate = useNavigate()
  const location = useLocation()
  const { fail } = useNotify()
  const reportPath = `/report?from=${encodeURIComponent(location.pathname + location.search)}`
  const [userMenu, setUserMenu] = useState<HTMLElement | null>(null)
  const [adminMenu, setAdminMenu] = useState<HTMLElement | null>(null)
  const [passwordOpen, setPasswordOpen] = useState(false)
  const [passkeysOpen, setPasskeysOpen] = useState(false)
  const [appearanceOpen, setAppearanceOpen] = useState(false)
  const [scrolled, setScrolled] = useState(false)

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 4)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  const logout = async () => {
    setUserMenu(null)
    try {
      await api('POST', '/auth/logout')
      await refresh()
      navigate('/')
    } catch (e) {
      fail(e)
    }
  }

  return (
    <AppBar
      position="sticky"
      elevation={0}
      sx={{
        borderBottom: 1,
        borderColor: 'divider',
        boxShadow: scrolled ? '0 10px 28px -22px rgba(0, 0, 0, 0.55)' : 'none',
        transition: 'box-shadow 200ms ease',
      }}
    >
      {/* The bar spans the window; its content lines up with the page content
          (the same container as in AppLayout: width and side gutters). */}
      <Container maxWidth="xl">
        <Toolbar disableGutters sx={{ gap: { xs: 0.5, sm: 1 } }}>
          <Box
            sx={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              width: 34,
              height: 34,
              borderRadius: 2,
              border: 1,
              borderColor: 'rgba(255, 255, 255, 0.18)',
              bgcolor: 'rgba(255, 255, 255, 0.12)',
              color: 'inherit',
              flexShrink: 0,
            }}
          >
            <StorageIcon sx={{ fontSize: 20 }} />
          </Box>
          <Typography
            variant="h6"
            component={RouterLink}
            to="/"
            sx={{
              color: 'inherit', textDecoration: 'none', flexGrow: 1, flexShrink: 1, minWidth: 0,
              fontWeight: 700, letterSpacing: '-0.01em',
              whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis',
            }}
          >
            {t('app.title')}
          </Typography>
          <ProctorAlertsBell />
          {isAdmin && (
            <>
              <Button
                color="inherit"
                startIcon={<SettingsIcon />}
                onClick={(e) => setAdminMenu(e.currentTarget)}
                sx={{ display: { xs: 'none', sm: 'inline-flex' } }}
              >
                {t('nav.admin')}
              </Button>
              <Tooltip title={t('nav.admin')}>
                <IconButton
                  color="inherit"
                  onClick={(e) => setAdminMenu(e.currentTarget)}
                  aria-label={t('nav.admin')}
                  sx={{ display: { xs: 'inline-flex', sm: 'none' } }}
                >
                  <SettingsIcon />
                </IconButton>
              </Tooltip>
              <Menu disableScrollLock anchorEl={adminMenu} open={!!adminMenu} onClose={() => setAdminMenu(null)}>
                {adminLinks.map(([to, key]) => (
                  <MenuItem key={to} component={RouterLink} to={to} onClick={() => setAdminMenu(null)}>
                    {t(key)}
                  </MenuItem>
                ))}
              </Menu>
            </>
          )}
          {!user && (
            <>
              <Box component="span" sx={{ display: { xs: 'none', sm: 'inline-flex' } }}>
                <ThemeToggle />
              </Box>
              <Box component="span" sx={{ display: 'inline-flex' }}>
                <Tooltip title={t('theme.settings')}>
                  <IconButton color="inherit" onClick={() => setAppearanceOpen(true)} aria-label={t('theme.settings')}>
                    <PaletteIcon />
                  </IconButton>
                </Tooltip>
              </Box>
            </>
          )}
          {user ? (
            <>
              <Button
                color="inherit"
                startIcon={<AccountCircleIcon />}
                onClick={(e) => setUserMenu(e.currentTarget)}
                aria-label={userName(user)}
                sx={{ minWidth: 0, px: { xs: 1, sm: 2 } }}
              >
                <Box component="span" sx={{ display: { xs: 'none', sm: 'inline' } }}>
                  {user.lastName} {user.firstName}
                </Box>
              </Button>
              <Menu disableScrollLock anchorEl={userMenu} open={!!userMenu} onClose={() => setUserMenu(null)}>
                <Box sx={{ px: 2, py: 1 }}>
                  <Typography variant="subtitle2">{userName(user)}</Typography>
                  {user.email && (
                    <Typography variant="body2" color="text.secondary">
                      {user.email}
                    </Typography>
                  )}
                  <Typography variant="body2" color="text.secondary">
                    {t(`roles.${user.role}`)}
                    {user.role === 'participant' && ` · ${t('auth.courseGroup', { course: user.course, group: user.group })}`}
                  </Typography>
                </Box>
                <Divider />
                <MenuItem
                  onClick={() => {
                    setUserMenu(null)
                    setAppearanceOpen(true)
                  }}
                >
                  <ListItemIcon>
                    <PaletteIcon fontSize="small" />
                  </ListItemIcon>
                  <ListItemText>{t('theme.settings')}</ListItemText>
                </MenuItem>
                <MenuItem component={RouterLink} to={reportPath} onClick={() => setUserMenu(null)}>
                  <ListItemIcon>
                    <BugReportIcon fontSize="small" />
                  </ListItemIcon>
                  <ListItemText>{t('reports.reportError')}</ListItemText>
                </MenuItem>
                {isStaff && googleEnabled && !user.googleLinked && (
                  <MenuItem component="a" href="/api/auth/google/link" onClick={() => setUserMenu(null)}>
                    <ListItemIcon>
                      <LinkIcon fontSize="small" />
                    </ListItemIcon>
                    <ListItemText>{t('auth.linkGoogle')}</ListItemText>
                  </MenuItem>
                )}
                {passkeysEnabled && (
                  <MenuItem
                    onClick={() => {
                      setUserMenu(null)
                      setPasskeysOpen(true)
                    }}
                  >
                    <ListItemIcon>
                      <FingerprintIcon fontSize="small" />
                    </ListItemIcon>
                    <ListItemText>{t('passkeys.menu')}</ListItemText>
                  </MenuItem>
                )}
                <MenuItem
                  onClick={() => {
                    setUserMenu(null)
                    setPasswordOpen(true)
                  }}
                >
                  <ListItemIcon>
                    <KeyIcon fontSize="small" />
                  </ListItemIcon>
                  <ListItemText>{t('auth.changePassword')}</ListItemText>
                </MenuItem>
                <MenuItem onClick={logout}>
                  <ListItemIcon>
                    <LogoutIcon fontSize="small" />
                  </ListItemIcon>
                  <ListItemText>{t('auth.logout')}</ListItemText>
                </MenuItem>
              </Menu>
              {passwordOpen && (
                <Suspense fallback={null}>
                  <ChangePasswordDialog hasPassword={user.hasPassword} onClose={() => setPasswordOpen(false)} />
                </Suspense>
              )}
              {passkeysOpen && (
                <Suspense fallback={null}>
                  <PasskeysDialog onClose={() => setPasskeysOpen(false)} />
                </Suspense>
              )}
            </>
          ) : (
            <>
              <Tooltip title={t('reports.reportError')}>
                <IconButton color="inherit" component={RouterLink} to={reportPath} aria-label={t('reports.reportError')}>
                  <BugReportIcon />
                </IconButton>
              </Tooltip>
              <Button color="inherit" component={RouterLink} to="/login">
                {t('auth.login')}
              </Button>
              {registrationMode !== 'invite' && (
                <Button color="inherit" variant="outlined" component={RouterLink} to="/register" sx={{ display: { xs: 'none', sm: 'inline-flex' } }}>
                  {t('auth.register')}
                </Button>
              )}
            </>
          )}
        </Toolbar>
      </Container>
      {appearanceOpen && (
        <Suspense fallback={null}>
          <AppearanceDialog onClose={() => setAppearanceOpen(false)} />
        </Suspense>
      )}
    </AppBar>
  )
}

function AdminOnly({ children }: { children: ReactNode }) {
  const { loading, isAdmin } = useMe()
  const location = useLocation()
  if (loading) return <Loading />
  if (!isAdmin) return <Navigate to="/login" state={{ from: location.pathname }} replace />
  return <>{children}</>
}

function NotFound() {
  const { t } = useTranslation()
  return <Typography sx={{ py: 6, textAlign: 'center' }}>{t('common.notFound')}</Typography>
}

/** All regular pages: header and container. */
function AppLayout() {
  const { t } = useTranslation()
  const { loading, user, passkeyPrompt, passkeysEnabled } = useMe()
  const { notify } = useNotify()
  const qc = useQueryClient()
  const location = useLocation()
  const navigate = useNavigate()
  const [params] = useSearchParams()
  const googleLinked = params.get('googleLinked')
  const googleError = params.get('googleError')
  const [passkeyPromptHidden, setPasskeyPromptHidden] = useState(false)
  // A new browser session or account gets the one-time passkey offer again.
  useEffect(() => {
    setPasskeyPromptHidden(false)
  }, [user?.id])
  const showPasskeyPrompt = !passkeyPromptHidden && !!user && passkeyPrompt && passkeysEnabled &&
    passkeysSupported() && location.pathname !== '/google'
  // A contest page keeps its component while switching its inner tabs: the
  // proctoring capture must survive moving from "tasks" to other contest tabs.
  // Other pages still get the short fade-in transition on navigation.
  const pageKey = location.pathname.startsWith('/contests/')
    ? location.pathname.split('/').slice(0, 3).join('/')
    : location.pathname
  // A participant who signed in with Google for the first time completes the
  // profile before anything else.
  useEffect(() => {
    if (!loading && user?.role === 'participant' && user.course === null && location.pathname !== '/google') {
      navigate('/google', { replace: true })
    }
  }, [loading, user, location.pathname, navigate])
  // The Google callback returns with a status in the query string; show it and
  // remove the parameters so a reload does not repeat the message. Login and
  // invite pages show the error themselves next to the form.
  useEffect(() => {
    const pageShowsError = location.pathname === '/login' || location.pathname === '/invite'
    const showGoogleError = !!googleError && !pageShowsError
    if (!googleLinked && !showGoogleError) return
    if (googleLinked) notify(t('auth.googleLinked'), 'success')
    if (showGoogleError) notify(t(`errors.${googleError}`, { defaultValue: t('errors.unknown', { code: googleError }) }), 'error')
    const next = new URLSearchParams(params)
    if (googleLinked) next.delete('googleLinked')
    if (showGoogleError) next.delete('googleError')
    const search = next.toString()
    navigate({ pathname: location.pathname, search: search ? `?${search}` : '', hash: location.hash }, { replace: true })
  }, [googleLinked, googleError, params, notify, navigate, t, location.pathname, location.hash])
  return (
    <Box sx={{ minHeight: '100dvh', display: 'flex', flexDirection: 'column' }}>
      <Header />
      <Container
        maxWidth="xl"
        sx={{
          py: 3,
          flexGrow: 1,
          // Keep the footer below the first viewport: it appears only after
          // scrolling down to it, even on pages with little content.
          minHeight: { xs: 'calc(100dvh - 56px)', sm: 'calc(100dvh - 64px)' },
        }}
      >
        <Box key={pageKey} sx={{ animation: 'pageIn 240ms cubic-bezier(0.2, 0.7, 0.2, 1) both' }}>
          <Suspense fallback={<Loading />}>
            <PageBoundary resetKey={location.key}>
              <Outlet />
            </PageBoundary>
          </Suspense>
        </Box>
      </Container>
      <Footer />
      {showPasskeyPrompt && (
        <Suspense fallback={null}>
          <PasskeyPrompt
            onDone={() => {
              setPasskeyPromptHidden(true)
              void qc.invalidateQueries({ queryKey: ['me'] })
            }}
          />
        </Suspense>
      )}
    </Box>
  )
}

function ScrollToTop() {
  const { pathname } = useLocation()
  useLayoutEffect(() => {
    // On a full reload the short loading shell used to clamp the restored
    // scroll position to its bottom; every new page starts at the top.
    window.scrollTo(0, 0)
  }, [pathname])
  return null
}

export default function App() {
  return (
    <>
      <ScrollToTop />
      <Routes>
      {/* The schema diagram without the header: opened in a separate tab from the tasks page. */}
      <Route
        path="/contests/:id/schema"
        element={
          <Suspense fallback={<Loading />}>
            <SchemaPage />
          </Suspense>
        }
      />
      <Route element={<AppLayout />}>
        <Route path="/" element={<Home />} />
        <Route path="/login" element={<Login />} />
        <Route path="/register" element={<Register />} />
        <Route path="/invite" element={<Invite />} />
        <Route path="/verify" element={<Verify />} />
        <Route path="/forgot" element={<ForgotPassword />} />
        <Route path="/reset-password" element={<ResetPassword />} />
        <Route path="/google" element={<GoogleFinish />} />
        <Route path="/report" element={<ReportError />} />
        <Route path="/privacy" element={<Privacy />} />
        <Route path="/changelog" element={<Changelog />} />
        <Route path="/contests/:id/:tab?" element={<ContestPage />} />
        <Route path="/admin/schemas" element={<AdminOnly><AdminSchemas /></AdminOnly>} />
        <Route path="/admin/contests" element={<AdminOnly><AdminContests kind="olympiad" /></AdminOnly>} />
        <Route path="/admin/exams" element={<AdminOnly><AdminContests kind="exam" /></AdminOnly>} />
        <Route path="/admin/contests/:id" element={<AdminOnly><AdminContestTasks /></AdminOnly>} />
        <Route path="/admin/archive" element={<AdminOnly><AdminArchive /></AdminOnly>} />
        <Route path="/admin/users" element={<AdminOnly><AdminUsers /></AdminOnly>} />
        <Route path="/admin/invites" element={<AdminOnly><AdminInvites /></AdminOnly>} />
        <Route path="/admin/reports" element={<AdminOnly><AdminReports /></AdminOnly>} />
        <Route path="/admin/status" element={<AdminOnly><AdminStatus /></AdminOnly>} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
    </>
  )
}
