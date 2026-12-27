import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Alert, Snackbar } from '@mui/material'
import { useColorScheme } from '@mui/material/styles'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { ApiError, get, serverNow, type Contest, type Me } from './api'

// --- current user ---

export function useMe() {
  const q = useQuery({ queryKey: ['me'], queryFn: () => get<Me>('/auth/me'), staleTime: 60_000 })
  const user = q.data?.user ?? null
  return {
    loading: q.isLoading,
    user,
    dbms: q.data?.dbms ?? [],
    googleEnabled: q.data?.googleEnabled ?? false,
    mailEnabled: q.data?.mailEnabled ?? false,
    passkeysEnabled: q.data?.passkeysEnabled ?? false,
    passkeyPrompt: q.data?.passkeyPrompt ?? false,
    registrationMode: q.data?.registrationMode ?? 'invite',
    registrationDomains: q.data?.registrationDomains ?? [],
    runIntervalMs: q.data?.runIntervalMs ?? 0,
    submitIntervalMs: q.data?.submitIntervalMs ?? 0,
    isStaff: user?.role === 'admin' || user?.role === 'observer',
    isAdmin: user?.role === 'admin',
  }
}

export function useRefreshMe() {
  const qc = useQueryClient()
  // Everything cached may depend on who is signed in.
  return useCallback(() => qc.resetQueries(), [qc])
}

// --- errors and notifications ---

export function errorText(t: TFunction, e: unknown): string {
  if (e instanceof ApiError) {
    const text = t(`errors.${e.code}`, { defaultValue: t('errors.unknown', { code: e.code }) })
    return e.detail ? `${text}: ${e.detail}` : text
  }
  return String(e)
}

/** A short human-readable size for the proctoring storage summaries. */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 Б'
  if (bytes < 1024) return `${Math.round(bytes)} Б`
  const units = ['КБ', 'МБ', 'ГБ']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value.toLocaleString('ru-RU', { maximumFractionDigits: value < 10 ? 1 : 0 })} ${units[unit]}`
}

type Notify = (text: string, severity?: 'success' | 'error' | 'info' | 'warning') => void
const NotifyContext = createContext<Notify>(() => {})

export function NotifyProvider({ children }: { children: ReactNode }) {
  const [msg, setMsg] = useState<{ text: string; severity: 'success' | 'error' | 'info' | 'warning'; key: number } | null>(null)
  const notify = useCallback<Notify>((text, severity = 'success') => setMsg({ text, severity, key: Date.now() }), [])
  return (
    <NotifyContext.Provider value={notify}>
      {children}
      <Snackbar
        key={msg?.key}
        open={!!msg}
        autoHideDuration={msg?.severity === 'error' ? 8000 : 4000}
        onClose={(_, reason) => reason !== 'clickaway' && setMsg(null)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
      >
        <Alert severity={msg?.severity} variant="filled" onClose={() => setMsg(null)} sx={{ whiteSpace: 'pre-wrap', maxWidth: 720 }}>
          {msg?.text}
        </Alert>
      </Snackbar>
    </NotifyContext.Provider>
  )
}

/** Returns functions to show a message and to report a failed request. */
export function useNotify() {
  const notify = useContext(NotifyContext)
  const { t } = useTranslation()
  return useMemo(() => ({ notify, fail: (e: unknown) => notify(errorText(t, e), 'error') }), [notify, t])
}

// --- theme ---

export function useIsDark() {
  const { mode, systemMode } = useColorScheme()
  return (mode === 'system' ? systemMode : mode) === 'dark'
}

// --- time ---

export type ContestState = 'upcoming' | 'running' | 'finished'

export function contestState(c: Pick<Contest, 'startsAt' | 'endsAt'>, now = serverNow()): ContestState {
  if (now < new Date(c.startsAt).getTime()) return 'upcoming'
  return now <= new Date(c.endsAt).getTime() ? 'running' : 'finished'
}

/** Re-renders the component every second and returns the server time. */
export function useNow(): number {
  const [now, setNow] = useState(serverNow)
  useEffect(() => {
    const id = setInterval(() => setNow(serverNow()), 1000)
    return () => clearInterval(id)
  }, [])
  return now
}

// --- pauses between runs and between submissions ---

// The server lets a user run a query once per RUN_INTERVAL and submit once per
// SUBMIT_INTERVAL, whatever the task, so all the tasks on the page wait out the
// same pause. It is kept by the local clock: a duration, not a moment of server time.
export type PausedAction = 'run' | 'submit'
const pausedUntil: Record<PausedAction, number> = { run: 0, submit: 0 }
const pauseListeners = new Set<() => void>()
const pauseLeft = (action: PausedAction) => Math.max(0, Math.ceil((pausedUntil[action] - Date.now()) / 1000))

/** Starts the pause when a request is sent: the server books the next slot when it receives one. */
export function startPause(action: PausedAction, ms: number) {
  pausedUntil[action] = Date.now() + ms
  pauseListeners.forEach((l) => l())
}

/** Whole seconds until the action is allowed again; 0 when it is allowed now. */
export function usePause(action: PausedAction): number {
  const [left, setLeft] = useState(() => pauseLeft(action))
  useEffect(() => {
    let timer: ReturnType<typeof setInterval> | undefined
    const update = () => {
      const s = pauseLeft(action)
      setLeft(s)
      if (s > 0 && timer === undefined) timer = setInterval(update, 250)
      else if (s === 0 && timer !== undefined) {
        clearInterval(timer)
        timer = undefined
      }
    }
    update()
    pauseListeners.add(update)
    return () => {
      pauseListeners.delete(update)
      clearInterval(timer)
    }
  }, [action])
  return left
}

export function useFormat() {
  const { t, i18n } = useTranslation()
  return useMemo(() => {
    const dt = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short' })
    const tm = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'medium' })
    const pad = (n: number) => String(n).padStart(2, '0')
    return {
      dateTime: (iso: string) => dt.format(new Date(iso)),
      dateTimeSec: (iso: string) => tm.format(new Date(iso)),
      /** "2 д 3 ч", "1 ч 05 мин" or "04:59" */
      left: (ms: number) => {
        const s = Math.max(0, Math.floor(ms / 1000))
        const d = Math.floor(s / 86400)
        const h = Math.floor((s % 86400) / 3600)
        const m = Math.floor((s % 3600) / 60)
        if (d > 0) return t('time.dh', { d, h })
        if (h > 0) return t('time.hm', { h, m: pad(m) })
        return `${pad(m)}:${pad(s % 60)}`
      },
    }
  }, [t, i18n.language])
}

const pad = (n: number) => String(n).padStart(2, '0')

/** ISO string -> value of <input type="datetime-local"> in local time. */
export function toLocalInput(iso: string): string {
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function userName(u: { lastName: string; firstName: string; middleName: string }): string {
  return [u.lastName, u.firstName, u.middleName].filter(Boolean).join(' ')
}

export function readStored(key: string): string {
  try {
    return localStorage.getItem(key) ?? ''
  } catch {
    return ''
  }
}

export function writeStored(key: string, value: string) {
  try {
    if (value) localStorage.setItem(key, value)
    else localStorage.removeItem(key)
  } catch {
    // storage may be unavailable or full
  }
}
