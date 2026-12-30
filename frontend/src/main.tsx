import { StrictMode, useCallback, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { CssBaseline } from '@mui/material'
import { ThemeProvider } from '@mui/material/styles'
import InitColorSchemeScript from '@mui/material/InitColorSchemeScript'
import { useTranslation } from 'react-i18next'
import { muiLocale } from './i18n'
import {
  ColorThemeContext, createAppTheme, readAppearanceStyle, readColorTheme, writeAppearanceStyle, writeColorTheme,
  type AppearanceStyle, type ColorThemeId,
} from './theme'
import { NotifyProvider } from './util'
import { PetProvider } from './pet'
import App from './App'
import { initProctorQueue } from './proctorQueue'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
      staleTime: 30_000,
      gcTime: 10 * 60_000,
    },
  },
})

function Root() {
  const { i18n } = useTranslation()
  const [colorTheme, setColorThemeState] = useState<ColorThemeId>(readColorTheme)
  const [appearance, setAppearanceState] = useState<AppearanceStyle>(readAppearanceStyle)
  const setColorTheme = useCallback((id: ColorThemeId) => {
    setColorThemeState(id)
    writeColorTheme(id)
  }, [])
  const setAppearance = useCallback((style: AppearanceStyle) => {
    setAppearanceState(style)
    writeAppearanceStyle(style)
  }, [])
  const colorSettings = useMemo(
    () => ({ colorTheme, setColorTheme, appearance, setAppearance }),
    [colorTheme, setColorTheme, appearance, setAppearance],
  )
  const theme = useMemo(
    () => createAppTheme(colorTheme, muiLocale(i18n.language), appearance),
    [colorTheme, i18n.language, appearance],
  )
  return (
    <ColorThemeContext.Provider value={colorSettings}>
      <ThemeProvider theme={theme} defaultMode="system">
        <CssBaseline />
        <PetProvider>
          <NotifyProvider>
            <BrowserRouter>
              <App />
            </BrowserRouter>
          </NotifyProvider>
        </PetProvider>
      </ThemeProvider>
    </ColorThemeContext.Provider>
  )
}

// Resume proctoring chunks left in IndexedDB by a previous visit or network outage.
initProctorQueue()

// The browser must not restore a scroll offset calculated while the lazy
// page shell is still short: that left the page scrolled down with the
// heading hidden under the sticky header after a reload.
if ('scrollRestoration' in history) history.scrollRestoration = 'manual'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <InitColorSchemeScript attribute="class" defaultMode="system" />
    <QueryClientProvider client={queryClient}>
      <Root />
    </QueryClientProvider>
  </StrictMode>,
)
