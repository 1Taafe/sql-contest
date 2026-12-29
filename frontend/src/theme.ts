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

export type AppearanceStyle = 'palettes' | 'glass'
const STYLE_STORAGE_KEY = 'appearance-style'
export const DEFAULT_APPEARANCE_STYLE: AppearanceStyle = 'palettes'

function isAppleOS(): boolean {
  if (typeof navigator === 'undefined') return false
  const uaData = (navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData
  if (uaData?.platform) return /^(mac|ios)/i.test(uaData.platform)
  const ua = navigator.userAgent || ''
  const platform = navigator.platform || ''
  return /iPhone|iPad|iPod/i.test(ua) || /^(iPhone|iPad|iPod)/i.test(platform) ||
    /^Mac/i.test(platform) || /Macintosh/i.test(ua)
}

export function readAppearanceStyle(): AppearanceStyle {
  let hasSavedPalette = false
  try {
    const saved = localStorage.getItem(STYLE_STORAGE_KEY)
    if (saved === 'palettes' || saved === 'glass') return saved
    // A visitor who already chose a color palette keeps it; only brand-new
    // visitors get the platform default below.
    hasSavedPalette = localStorage.getItem(STORAGE_KEY) !== null
  } catch {
    // storage may be unavailable
  }
  if (hasSavedPalette) return 'palettes'
  return isAppleOS() ? 'glass' : DEFAULT_APPEARANCE_STYLE
}

export function writeAppearanceStyle(style: AppearanceStyle) {
  try {
    localStorage.setItem(STYLE_STORAGE_KEY, style)
  } catch {
    // storage may be unavailable
  }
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

// Liquid Glass is a separate appearance style, not another color palette:
// translucent surfaces, strong backdrop blur and bright iOS-like accents.
const GLASS_PALETTES: { light: PaletteOptions; dark: PaletteOptions } = {
  light: {
    primary: { main: '#0071E3', dark: '#005BB5', light: '#64D2FF', contrastText: '#FFFFFF' },
    secondary: { main: '#9D5BD2', dark: '#7B3FA8', light: '#D8B4FE', contrastText: '#FFFFFF' },
    success: { main: '#248A3D', dark: '#1B6E2F', light: '#30D158', contrastText: '#FFFFFF' },
    warning: { main: '#B25000', dark: '#8A3B00', light: '#FF9F0A', contrastText: '#FFFFFF' },
    error: { main: '#D70015', dark: '#A50011', light: '#FF453A', contrastText: '#FFFFFF' },
    info: { main: '#0071E3', dark: '#005BB5', light: '#64D2FF', contrastText: '#FFFFFF' },
    background: { default: '#EEF2F7', paper: 'rgba(255, 255, 255, 0.66)' },
    text: { primary: '#111827', secondary: 'rgba(55, 65, 81, 0.68)' },
    divider: 'rgba(15, 23, 42, 0.11)',
    action: {
      hover: 'rgba(15, 23, 42, 0.05)',
      selected: 'rgba(0, 113, 227, 0.12)',
      focus: 'rgba(0, 113, 227, 0.2)',
      disabled: 'rgba(17, 24, 39, 0.36)',
      disabledBackground: 'rgba(255, 255, 255, 0.34)',
    },
  },
  dark: {
    primary: { main: '#0A84FF', dark: '#0066CC', light: '#64D2FF', contrastText: '#FFFFFF' },
    secondary: { main: '#BF5AF2', dark: '#9333C4', light: '#E0AAFF', contrastText: '#FFFFFF' },
    success: { main: '#30D158', dark: '#1F9D43', light: '#7BE89A', contrastText: '#05230D' },
    warning: { main: '#FF9F0A', dark: '#C77700', light: '#FFD085', contrastText: '#2A1700' },
    error: { main: '#FF453A', dark: '#D70015', light: '#FF8A82', contrastText: '#2E0705' },
    info: { main: '#64D2FF', dark: '#0A84FF', light: '#A5E4FF', contrastText: '#04233D' },
    background: { default: '#0A0D13', paper: 'rgba(30, 33, 42, 0.64)' },
    text: { primary: '#F5F7FA', secondary: 'rgba(235, 239, 246, 0.66)' },
    divider: 'rgba(255, 255, 255, 0.13)',
    action: {
      hover: 'rgba(255, 255, 255, 0.08)',
      selected: 'rgba(10, 132, 255, 0.22)',
      focus: 'rgba(10, 132, 255, 0.28)',
      disabled: 'rgba(245, 247, 250, 0.34)',
      disabledBackground: 'rgba(255, 255, 255, 0.08)',
    },
  },
}

const GLASS_BACKDROP = 'blur(18px) saturate(150%)'
const GLASS_SHADOW = '0 10px 28px -22px rgba(0, 0, 0, 0.4), inset 0 1px 0 rgba(255, 255, 255, 0.45)'
const GLASS_SHADOW_DARK = '0 10px 28px -22px rgba(0, 0, 0, 0.55), inset 0 1px 0 rgba(255, 255, 255, 0.1)'
const GLASS_SHEEN = 'linear-gradient(180deg, rgba(255, 255, 255, 0.15) 0%, rgba(255, 255, 255, 0.02) 38%, rgba(255, 255, 255, 0) 100%)'
const GLASS_SHEEN_DARK = 'linear-gradient(180deg, rgba(255, 255, 255, 0.045) 0%, rgba(255, 255, 255, 0.01) 38%, rgba(255, 255, 255, 0) 100%)'

/** Builds the MUI theme for the chosen color palette in light and dark modes. */
export function createAppTheme(id: ColorThemeId, locale: Localization, appearance: AppearanceStyle = 'palettes'): Theme {
  const glass = appearance === 'glass'
  const def = COLOR_THEMES.find((t) => t.id === id) ?? COLOR_THEMES[0]
  return createTheme(
    {
      cssVariables: { colorSchemeSelector: 'class' },
      colorSchemes: glass
        ? {
            light: { palette: GLASS_PALETTES.light },
            dark: { palette: GLASS_PALETTES.dark },
          }
        : {
            light: { palette: paletteOf(def.light) },
            dark: { palette: paletteOf(def.dark) },
          },
      shape: { borderRadius: glass ? 18 : 12 },
      typography: {
        ...(glass ? {
          fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Display", "SF Pro Text", "Segoe UI", Roboto, Helvetica, Arial, sans-serif',
        } : {}),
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
            html: {
              overflowX: 'clip',
              overflowY: 'scroll',
              ...(glass ? { backgroundColor: '#EEF2F7' } : {}),
            },
            ...(glass ? { 'html.dark': { backgroundColor: '#0A0D13' } } : {}),
            body: {
              overflowX: 'clip',
              WebkitFontSmoothing: 'antialiased',
              MozOsxFontSmoothing: 'grayscale',
              ...(glass ? {
                minHeight: '100dvh',
                backgroundColor: 'transparent',
                // A fixed, promoted layer keeps the smooth wallpaper out of
                // the scroll repaint path (background-attachment: fixed janks).
                '&::before': {
                  content: '""',
                  position: 'fixed',
                  inset: 0,
                  zIndex: -1,
                  pointerEvents: 'none',
                  transform: 'translateZ(0)',
                  backgroundImage: [
                    'radial-gradient(1150px 800px at 6% -6%, rgba(128, 196, 255, 0.42) 0%, transparent 60%)',
                    'radial-gradient(980px 720px at 97% 4%, rgba(255, 182, 200, 0.34) 0%, transparent 58%)',
                    'radial-gradient(1050px 820px at 50% 108%, rgba(166, 150, 255, 0.3) 0%, transparent 62%)',
                    'linear-gradient(180deg, #F4F8FD 0%, #EDF2F8 55%, #F0F0FA 100%)',
                  ].join(', '),
                  backgroundRepeat: 'no-repeat',
                  backgroundSize: 'cover',
                },
              } : {}),
            },
            ...(glass ? {
              'html.dark body::before': {
                backgroundImage: [
                  'radial-gradient(1150px 800px at 6% -6%, rgba(42, 116, 255, 0.3) 0%, transparent 60%)',
                  'radial-gradient(980px 720px at 97% 4%, rgba(255, 80, 120, 0.16) 0%, transparent 58%)',
                  'radial-gradient(1050px 820px at 50% 108%, rgba(120, 92, 255, 0.22) 0%, transparent 62%)',
                  'linear-gradient(180deg, #0B0E14 0%, #090C12 55%, #0D0F1A 100%)',
                ].join(', '),
              },
            } : {}),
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
              borderRadius: glass ? 14 : 10,
              transition: 'background-color 180ms ease, border-color 180ms ease, box-shadow 180ms ease, transform 140ms ease',
              '&:active': { transform: 'translateY(1px)' },
              ...(glass ? {
                '&.MuiButton-contained': {
                  backgroundImage: 'linear-gradient(180deg, rgba(255, 255, 255, 0.32), rgba(255, 255, 255, 0) 55%)',
                  boxShadow: '0 10px 24px -12px rgba(8, 22, 48, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.4)',
                },
                'html.dark &.MuiButton-contained': {
                  backgroundImage: 'linear-gradient(180deg, rgba(255, 255, 255, 0.12), rgba(255, 255, 255, 0) 55%)',
                  boxShadow: '0 10px 24px -12px rgba(0, 0, 0, 0.55), inset 0 1px 0 rgba(255, 255, 255, 0.14)',
                },
                '&.MuiButton-outlined': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 70%, transparent)',
                  boxShadow: 'inset 0 1px 0 rgba(255, 255, 255, 0.35)',
                },
                'html.dark &.MuiButton-outlined': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 45%, transparent)',
                  boxShadow: 'inset 0 1px 0 rgba(255, 255, 255, 0.08)',
                },
                '&.MuiButton-text': {
                  '&:hover': { backgroundColor: 'var(--mui-palette-action-hover)' },
                },
              } : {}),
            },
          },
        },
        MuiIconButton: {
          styleOverrides: {
            root: {
              flexShrink: 0,
              transition: 'background-color 180ms ease, color 180ms ease, transform 140ms ease',
              '&:active': { transform: 'scale(0.94)' },
              ...(glass ? { borderRadius: 12 } : {}),
            },
          },
        },
        MuiCard: {
          styleOverrides: {
            root: { borderRadius: glass ? 22 : 16 },
          },
        },
        MuiPaper: {
          styleOverrides: {
            root: {
              backgroundImage: glass ? GLASS_SHEEN : 'none',
              // A Paper wrapping a table or list clips selected rows and sticky
              // headers to the rounded corners instead of letting them poke out.
              // Menus are excluded: their list must stay scrollable.
              '&:has(> .MuiTableContainer-root), &:has(> .MuiList-root):not(.MuiMenu-paper)': { overflow: 'hidden' },
              ...(glass ? {
                backgroundColor: 'var(--mui-palette-background-paper)',
                boxShadow: GLASS_SHADOW,
                'html.dark &': {
                  backgroundImage: GLASS_SHEEN_DARK,
                  boxShadow: GLASS_SHADOW_DARK,
                },
              } : {}),
            },
          },
        },
        MuiDialog: {
          styleOverrides: {
            paper: {
              borderRadius: glass ? 28 : 16,
              ...(glass ? {
                backgroundColor: 'var(--mui-palette-background-paper)',
                backgroundImage: GLASS_SHEEN,
                border: '1px solid rgba(255, 255, 255, 0.24)',
                backdropFilter: 'blur(22px) saturate(160%)',
                WebkitBackdropFilter: 'blur(22px) saturate(160%)',
                boxShadow: '0 24px 64px -28px rgba(0, 0, 0, 0.5), inset 0 1px 0 rgba(255, 255, 255, 0.5)',
                'html.dark &': {
                  backgroundImage: GLASS_SHEEN_DARK,
                  border: '1px solid rgba(255, 255, 255, 0.11)',
                  boxShadow: '0 24px 64px -28px rgba(0, 0, 0, 0.65), inset 0 1px 0 rgba(255, 255, 255, 0.12)',
                },
              } : {}),
            },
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
                ...(glass ? {
                  backgroundColor: 'var(--mui-palette-background-default)',
                  backgroundImage: 'linear-gradient(var(--mui-palette-background-paper), var(--mui-palette-background-paper))',
                } : {}),
              },
            },
            sizeSmall: { paddingLeft: 8, paddingRight: 8 },
          },
        },
        MuiPopover: {
          styleOverrides: {
            paper: {
              borderRadius: glass ? 20 : 12,
              ...(glass ? {
                backgroundColor: 'var(--mui-palette-background-paper)',
                backgroundImage: GLASS_SHEEN,
                border: '1px solid rgba(255, 255, 255, 0.22)',
                backdropFilter: GLASS_BACKDROP,
                WebkitBackdropFilter: GLASS_BACKDROP,
                boxShadow: '0 18px 48px -22px rgba(0, 0, 0, 0.45), inset 0 1px 0 rgba(255, 255, 255, 0.48)',
                'html.dark &': {
                  backgroundImage: GLASS_SHEEN_DARK,
                  border: '1px solid rgba(255, 255, 255, 0.1)',
                  boxShadow: '0 18px 48px -22px rgba(0, 0, 0, 0.6), inset 0 1px 0 rgba(255, 255, 255, 0.1)',
                },
              } : {}),
            },
          },
        },
        MuiAlert: {
          styleOverrides: {
            root: {
              borderRadius: glass ? 16 : 12,
              animation: 'fadeUp 200ms ease-out both',

            },
          },
        },
        MuiChip: {
          styleOverrides: {
            root: {
              fontWeight: 500,

            },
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
              ...(glass ? {
                '&.Mui-selected': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-primary-main) 12%, transparent)',
                },
              } : {}),
            },
          },
        },
        MuiTabs: {
          styleOverrides: {
            scroller: {
              scrollbarWidth: 'none',
              '&::-webkit-scrollbar': { display: 'none' },
            },
            indicator: glass
              ? {
                  height: 3,
                  borderRadius: '3px 3px 0 0',
                  backgroundColor: 'var(--mui-palette-primary-main)',
                  boxShadow: '0 0 12px color-mix(in srgb, var(--mui-palette-primary-main) 45%, transparent)',
                }
              : { height: 3, borderRadius: '3px 3px 0 0' },
          },
        },
        MuiTooltip: {
          styleOverrides: {
            tooltip: {
              borderRadius: glass ? 12 : 8,
              padding: '6px 10px',
              fontSize: 12,
              ...(glass ? {
                backgroundColor: 'rgba(18, 22, 38, 0.86)',
                color: '#FFFFFF',
              } : {}),
            },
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
        ...(glass ? {
          MuiDrawer: {
            styleOverrides: {
              paper: {
                backgroundColor: 'var(--mui-palette-background-paper)',
                backgroundImage: GLASS_SHEEN,
                backdropFilter: GLASS_BACKDROP,
                WebkitBackdropFilter: GLASS_BACKDROP,
                boxShadow: GLASS_SHADOW,
                'html.dark &': {
                  backgroundImage: GLASS_SHEEN_DARK,
                  boxShadow: GLASS_SHADOW_DARK,
                },
              },
            },
          },
          MuiAppBar: {
            defaultProps: { color: 'transparent' as const },
            styleOverrides: {
              root: {
                backgroundColor: 'var(--mui-palette-background-paper)',
                backgroundImage: 'linear-gradient(180deg, rgba(255, 255, 255, 0.22), rgba(255, 255, 255, 0.03))',
                backdropFilter: GLASS_BACKDROP,
                WebkitBackdropFilter: GLASS_BACKDROP,
                boxShadow: 'inset 0 -1px 0 var(--mui-palette-divider)',
                'html.dark &': {
                  backgroundImage: 'linear-gradient(180deg, rgba(255, 255, 255, 0.06), rgba(255, 255, 255, 0))',
                },
              },
            },
          },
          MuiBackdrop: {
            styleOverrides: {
              root: { backgroundColor: 'rgba(8, 12, 20, 0.32)' },
            },
          },
          MuiToggleButton: {
            styleOverrides: {
              root: {
                borderRadius: 14,
                borderColor: 'var(--mui-palette-divider)',
                backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 70%, transparent)',
                'html.dark &': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 45%, transparent)',
                },
                '&.Mui-selected': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-primary-main) 18%, transparent)',
                  borderColor: 'var(--mui-palette-primary-main)',
                  '&:hover': { backgroundColor: 'color-mix(in srgb, var(--mui-palette-primary-main) 24%, transparent)' },
                },
              },
            },
          },
          MuiOutlinedInput: {
            styleOverrides: {
              root: {
                borderRadius: 12,
                backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 72%, transparent)',
                'html.dark &': {
                  backgroundColor: 'color-mix(in srgb, var(--mui-palette-background-paper) 52%, transparent)',
                },
              },
            },
          },
        } : {}),
      },
    },
    locale,
  )
}
export interface ColorThemeSettings {
  colorTheme: ColorThemeId
  setColorTheme: (id: ColorThemeId) => void
  appearance: AppearanceStyle
  setAppearance: (style: AppearanceStyle) => void
}

export const ColorThemeContext = createContext<ColorThemeSettings>({
  colorTheme: DEFAULT_COLOR_THEME,
  setColorTheme: () => {},
  appearance: DEFAULT_APPEARANCE_STYLE,
  setAppearance: () => {},
})

export const useColorTheme = () => useContext(ColorThemeContext)
