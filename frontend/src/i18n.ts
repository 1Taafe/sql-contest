import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import { ruRU, type Localization } from '@mui/material/locale'
import ru from './locales/ru.json'

// To add a language: put its file next to ru.json, register it in `resources`
// and `muiLocales` below, and add it to `languages`.
const resources = { ru: { translation: ru } }
const muiLocales: Record<string, Localization> = { ru: ruRU }

export const languages = Object.keys(resources)
export const muiLocale = (lang: string) => muiLocales[lang] ?? ruRU

let saved: string | null = null
try {
  saved = localStorage.getItem('lang')
} catch {
  // storage may be unavailable
}

void i18n.use(initReactI18next).init({
  resources,
  lng: saved && languages.includes(saved) ? saved : 'ru',
  fallbackLng: 'ru',
  interpolation: { escapeValue: false },
})

export default i18n
