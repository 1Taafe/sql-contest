import { StrictMode, useMemo } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { CssBaseline } from '@mui/material'
import { ThemeProvider, createTheme } from '@mui/material/styles'
import InitColorSchemeScript from '@mui/material/InitColorSchemeScript'
import { useTranslation } from 'react-i18next'
import { muiLocale } from './i18n'
import { NotifyProvider } from './util'
import App from './App'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false, staleTime: 5000 } },
})

function Root() {
  const { i18n } = useTranslation()
  const theme = useMemo(
    () =>
      createTheme(
        {
          cssVariables: { colorSchemeSelector: 'class' },
          colorSchemes: { light: true, dark: true },
          shape: { borderRadius: 10 },
          typography: { button: { textTransform: 'none' } },
        },
        muiLocale(i18n.language),
      ),
    [i18n.language],
  )
  return (
    <ThemeProvider theme={theme} defaultMode="system">
      <CssBaseline />
      <NotifyProvider>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </NotifyProvider>
    </ThemeProvider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <InitColorSchemeScript attribute="class" defaultMode="system" />
    <QueryClientProvider client={queryClient}>
      <Root />
    </QueryClientProvider>
  </StrictMode>,
)
