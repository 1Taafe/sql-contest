import { createContext, useContext } from 'react'
import { createTheme, type PaletteOptions, type Theme } from '@mui/material/styles'
import type { Localization } from '@mui/material/locale'

export type ColorThemeId = 'teal' | 'graphite' | 'indigo' | 'emerald' | 'classic' | 'amber' | 'violet' | 'rose'

interface SchemeColors {
  primary: string
  primaryDark: string
  primaryLight: string
  primaryContrast: string
  secondary: string
  secondaryDark: string
  secondaryLight: string
  secondaryContrast: string
  background: string
  paper: string
  text: string
  textSecondary: string
  divider: string
}

export interface ColorThemeDef {
  id: ColorThemeId
  light: SchemeColors
  dark: SchemeColors
}

export const COLOR_THEMES: ColorThemeDef[] = [
  {
    id: 'teal',
    light: {
      primary: '#0F766E', primaryDark: '#115E59', primaryLight: '#5EEAD4', primaryContrast: '#FFFFFF',
      secondary: '#B45309', secondaryDark: '#92400E', secondaryLight: '#FCD34D', secondaryContrast: '#FFFFFF',
      background: '#F5F7F6', paper: '#FFFFFF', text: '#172321', textSecondary: '#52605D', divider: '#D9E2DF',
    },
    dark: {
      primary: '#2DD4BF', primaryDark: '#14B8A6', primaryLight: '#99F6E4', primaryContrast: '#042F2E',
      secondary: '#FB923C', secondaryDark: '#F97316', secondaryLight: '#FDBA74', secondaryContrast: '#2B1200',
      background: '#0E1514', paper: '#16211F', text: '#E7F0EE', textSecondary: '#A5B7B3', divider: '#2A3B38',
    },
  },
  {
    id: 'graphite',
    light: {
      primary: '#37474F', primaryDark: '#263238', primaryLight: '#607D8B', primaryContrast: '#FFFFFF',
      secondary: '#C62828', secondaryDark: '#B71C1C', secondaryLight: '#EF5350', secondaryContrast: '#FFFFFF',
      background: '#F5F7F8', paper: '#FFFFFF', text: '#1C2529', textSecondary: '#54636B', divider: '#D7DFE3',
    },
    dark: {
      primary: '#90A4AE', primaryDark: '#607D8B', primaryLight: '#CFD8DC', primaryContrast: '#142024',
      secondary: '#EF5350', secondaryDark: '#E53935', secondaryLight: '#FF8A80', secondaryContrast: '#1B0505',
      background: '#10161A', paper: '#182127', text: '#E6EDF0', textSecondary: '#A7B7BF', divider: '#2C3A42',
    },
  },
  {
    id: 'indigo',
    light: {
      primary: '#1E3A5F', primaryDark: '#152C49', primaryLight: '#4C6E99', primaryContrast: '#FFFFFF',
      secondary: '#C08A2E', secondaryDark: '#9A6A1F', secondaryLight: '#E6C17A', secondaryContrast: '#231600',
      background: '#F6F5F0', paper: '#FFFFFF', text: '#18222D', textSecondary: '#566475', divider: '#DDE1E4',
    },
    dark: {
      primary: '#7DA7D9', primaryDark: '#4C7FB8', primaryLight: '#B8D3F0', primaryContrast: '#081725',
      secondary: '#E0B25A', secondaryDark: '#C08A2E', secondaryLight: '#F2D9A6', secondaryContrast: '#241700',
      background: '#0D141D', paper: '#141F2C', text: '#E8EFF5', textSecondary: '#A8B8C8', divider: '#2A3949',
    },
  },
  {
    id: 'emerald',
    light: {
      primary: '#047857', primaryDark: '#065F46', primaryLight: '#34D399', primaryContrast: '#FFFFFF',
      secondary: '#334155', secondaryDark: '#1E293B', secondaryLight: '#64748B', secondaryContrast: '#FFFFFF',
      background: '#F4F8F6', paper: '#FFFFFF', text: '#13221B', textSecondary: '#4D6157', divider: '#D8E5DE',
    },
    dark: {
      primary: '#34D399', primaryDark: '#10B981', primaryLight: '#A7F3D0', primaryContrast: '#04251A',
      secondary: '#94A3B8', secondaryDark: '#64748B', secondaryLight: '#CBD5E1', secondaryContrast: '#0F1B2A',
      background: '#0D1613', paper: '#14211C', text: '#E4F1EB', textSecondary: '#A4B9AE', divider: '#283B33',
    },
  },
  {
    id: 'classic',
    light: {
      primary: '#1976D2', primaryDark: '#115293', primaryLight: '#42A5F5', primaryContrast: '#FFFFFF',
      secondary: '#9C27B0', secondaryDark: '#7B1FA2', secondaryLight: '#BA68C8', secondaryContrast: '#FFFFFF',
      background: '#FAFAFA', paper: '#FFFFFF', text: '#212121', textSecondary: '#616161', divider: '#E0E0E0',
    },
    dark: {
      primary: '#90CAF9', primaryDark: '#42A5F5', primaryLight: '#E3F2FD', primaryContrast: '#0D2538',
      secondary: '#CE93D8', secondaryDark: '#AB47BC', secondaryLight: '#F3E5F5', secondaryContrast: '#240B2B',
      background: '#121212', paper: '#1E1E1E', text: '#F2F2F2', textSecondary: '#B0B0B0', divider: '#333333',
    },
  },
  {
    id: 'amber',
    light: {
      primary: '#B45309', primaryDark: '#92400E', primaryLight: '#F59E0B', primaryContrast: '#FFFFFF',
      secondary: '#1D4ED8', secondaryDark: '#1E3A8A', secondaryLight: '#60A5FA', secondaryContrast: '#FFFFFF',
      background: '#FBF8F3', paper: '#FFFFFF', text: '#2A2118', textSecondary: '#6B5D4F', divider: '#E9DFD2',
    },
    dark: {
      primary: '#FBBF24', primaryDark: '#F59E0B', primaryLight: '#FDE68A', primaryContrast: '#2A1A00',
      secondary: '#60A5FA', secondaryDark: '#3B82F6', secondaryLight: '#93C5FD', secondaryContrast: '#071A33',
      background: '#15110B', paper: '#211A12', text: '#F4EBDD', textSecondary: '#BFAE99', divider: '#3A2E22',
    },
  },
  {
    id: 'violet',
    light: {
      primary: '#6D28D9', primaryDark: '#5B21B6', primaryLight: '#A78BFA', primaryContrast: '#FFFFFF',
      secondary: '#0F766E', secondaryDark: '#115E59', secondaryLight: '#5EEAD4', secondaryContrast: '#FFFFFF',
      background: '#F8F7FC', paper: '#FFFFFF', text: '#201A2B', textSecondary: '#625A70', divider: '#E4E0EE',
    },
    dark: {
      primary: '#A78BFA', primaryDark: '#8B5CF6', primaryLight: '#DDD6FE', primaryContrast: '#1B1033',
      secondary: '#5EEAD4', secondaryDark: '#2DD4BF', secondaryLight: '#99F6E4', secondaryContrast: '#042F2E',
      background: '#110E18', paper: '#1A1524', text: '#EFE9F8', textSecondary: '#B6ACC7', divider: '#2E2740',
    },
  },
  {
    id: 'rose',
    light: {
      primary: '#BE123C', primaryDark: '#9F1239', primaryLight: '#FB7185', primaryContrast: '#FFFFFF',
      secondary: '#475569', secondaryDark: '#334155', secondaryLight: '#94A3B8', secondaryContrast: '#FFFFFF',
      background: '#FBF7F8', paper: '#FFFFFF', text: '#261A1D', textSecondary: '#6A585D', divider: '#EADDE0',
    },
    dark: {
      primary: '#FB7185', primaryDark: '#F43F5E', primaryLight: '#FECDD3', primaryContrast: '#320A14',
      secondary: '#94A3B8', secondaryDark: '#64748B', secondaryLight: '#CBD5E1', secondaryContrast: '#101923',
      background: '#151013', paper: '#21181C', text: '#F7E8EC', textSecondary: '#C2AAB1', divider: '#3B2A31',
    },
  },
]

const COLOR_THEME_IDS = new Set<ColorThemeId>(COLOR_THEMES.map((t) => t.id))

const STORAGE_KEY = 'color-theme'
export const DEFAULT_COLOR_THEME: ColorThemeId = 'violet'

export function readColorTheme(): ColorThemeId {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved && COLOR_THEME_IDS.has(saved as ColorThemeId)) return saved as ColorThemeId
  } catch {
    // storage may be unavailable
  }
  return DEFAULT_COLOR_THEME
}

export function writeColorTheme(id: ColorThemeId) {
  try {
    localStorage.setItem(STORAGE_KEY, id)
  } catch {
    // storage may be unavailable
  }
}

export function colorThemeSwatches(id: ColorThemeId, mode: 'light' | 'dark'): string[] {
  const def = COLOR_THEMES.find((t) => t.id === id) ?? COLOR_THEMES[0]
  const c = def[mode]
  return [c.primary, c.secondary, c.background, c.paper]
}

function paletteOf(c: SchemeColors): PaletteOptions {
  return {
    primary: { main: c.primary, dark: c.primaryDark, light: c.primaryLight, contrastText: c.primaryContrast },
    secondary: { main: c.secondary, dark: c.secondaryDark, light: c.secondaryLight, contrastText: c.secondaryContrast },
    background: { default: c.background, paper: c.paper },
    text: { primary: c.text, secondary: c.textSecondary },
    divider: c.divider,
  }
}

/** Builds the MUI theme for the chosen color palette in light and dark modes. */
export function createAppTheme(id: ColorThemeId, locale: Localization): Theme {
  const def = COLOR_THEMES.find((t) => t.id === id) ?? COLOR_THEMES[0]
  return createTheme(
    {
      cssVariables: { colorSchemeSelector: 'class' },
      colorSchemes: {
        light: { palette: paletteOf(def.light) },
        dark: { palette: paletteOf(def.dark) },
      },
      shape: { borderRadius: 12 },
      typography: {
        button: { textTransform: 'none', fontWeight: 600 },
        h4: { fontWeight: 700, letterSpacing: '-0.02em' },
        h5: { fontWeight: 700, letterSpacing: '-0.015em' },
        h6: { fontWeight: 600, letterSpacing: '-0.01em' },
        subtitle1: { fontWeight: 600 },
      },
      components: {
        MuiCssBaseline: {
          styleOverrides: {
            // Clip a stray wide element so it cannot create a page-level
            // horizontal scrollbar. A stable vertical scrollbar also keeps
            // modal scroll lock from shifting the header and content left.
            html: { overflowX: 'clip', overflowY: 'scroll' },
            body: {
              overflowX: 'clip',
              WebkitFontSmoothing: 'antialiased',
              MozOsxFontSmoothing: 'grayscale',
            },
            '@keyframes pageIn': {
              from: { opacity: 0 },
              to: { opacity: 1 },
            },
            '@keyframes fadeUp': {
              from: { opacity: 0, transform: 'translateY(8px)' },
              to: { opacity: 1, transform: 'none' },
            },
            '@keyframes pulseSoft': {
              '0%, 100%': { opacity: 1, transform: 'scale(1)' },
              '50%': { opacity: 0.45, transform: 'scale(0.82)' },
            },
            '@media (prefers-reduced-motion: reduce)': {
              '*, *::before, *::after': {
                animationDuration: '0.01ms !important',
                animationIterationCount: '1 !important',
                animationDelay: '0s !important',
                transitionDuration: '0.01ms !important',
                scrollBehavior: 'auto !important',
              },
            },
          },
        },
        MuiButton: {
          styleOverrides: {
            // Keep labels on one line and the same height in action rows; the
            // row wraps as a whole instead of squeezing individual buttons.
            root: {
              whiteSpace: 'nowrap',
              flexShrink: 0,
              borderRadius: 10,
              transition: 'background-color 180ms ease, border-color 180ms ease, box-shadow 180ms ease, transform 140ms ease',
              '&:active': { transform: 'translateY(1px)' },
            },
          },
        },
        MuiIconButton: {
          styleOverrides: {
            root: {
              flexShrink: 0,
              transition: 'background-color 180ms ease, color 180ms ease, transform 140ms ease',
              '&:active': { transform: 'scale(0.94)' },
            },
          },
        },
        MuiCard: {
          styleOverrides: {
            root: { borderRadius: 16 },
          },
        },
        MuiPaper: {
          styleOverrides: {
            root: { backgroundImage: 'none' },
          },
        },
        MuiDialog: {
          styleOverrides: {
            paper: { borderRadius: 16 },
          },
        },
        MuiDialogContent: {
          styleOverrides: {
            // Dialogs scroll vertically; wide content has its own containers.
            root: { overflowX: 'hidden' },
          },
        },
        MuiTableCell: {
          styleOverrides: {
            root: {
              // On desktop screens let long values wrap so tables do not need
              // a horizontal scrollbar. Below that keep columns readable and
              // let the table scroll sideways instead of squeezing words.
              '@media (min-width:1200px)': { overflowWrap: 'anywhere' },
              // Keep the first and last columns clear of rounded table corners.
              '&:first-child': { paddingLeft: 20 },
              '&:last-child': { paddingRight: 20 },
              // Table headings stay on one line at every width; if they do not
              // fit, the table scrolls instead of breaking words apart.
              '&.MuiTableCell-head': {
                whiteSpace: 'nowrap',
                overflowWrap: 'normal',
                wordBreak: 'normal',
              },
            },
            sizeSmall: { paddingLeft: 8, paddingRight: 8 },
          },
        },
        MuiPopover: {
          styleOverrides: {
            paper: { borderRadius: 12 },
          },
        },
        MuiAlert: {
          styleOverrides: {
            root: { borderRadius: 12, animation: 'fadeUp 200ms ease-out both' },
          },
        },
        MuiChip: {
          styleOverrides: {
            root: { fontWeight: 500 },
          },
        },
        MuiTab: {
          styleOverrides: {
            root: {
              minHeight: 46,
              fontWeight: 600,
              borderRadius: '10px 10px 0 0',
              transition: 'color 180ms ease, background-color 180ms ease',
              '&:hover': { backgroundColor: 'action.hover' },
            },
          },
        },
        MuiTabs: {
          styleOverrides: {
            scroller: {
              scrollbarWidth: 'none',
              '&::-webkit-scrollbar': { display: 'none' },
            },
            indicator: { height: 3, borderRadius: '3px 3px 0 0' },
          },
        },
        MuiTooltip: {
          styleOverrides: {
            tooltip: { borderRadius: 8, padding: '6px 10px', fontSize: 12 },
          },
        },
        MuiTablePagination: {
          styleOverrides: {
            toolbar: {
              flexWrap: 'wrap',
              justifyContent: 'flex-end',
              rowGap: 4,
              '@media (max-width:600px)': { justifyContent: 'center' },
            },
          },
        },
      },
    },
    locale,
  )
}

export interface ColorThemeSettings {
  colorTheme: ColorThemeId
  setColorTheme: (id: ColorThemeId) => void
}

export const ColorThemeContext = createContext<ColorThemeSettings>({
  colorTheme: DEFAULT_COLOR_THEME,
  setColorTheme: () => {},
})

export const useColorTheme = () => useContext(ColorThemeContext)
