import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'

export type PetId = 'cat' | 'bison'
export type PetEvent = 'type' | 'run' | 'success' | 'wrong' | 'error' | 'pending'

export interface PetSettings {
  enabled: boolean
  pet: PetId
}

export const DEFAULT_PET_SETTINGS: PetSettings = { enabled: true, pet: 'cat' }

const STORAGE_KEY = 'pet-settings'

function readPetSettings(): PetSettings {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return DEFAULT_PET_SETTINGS
    const parsed = JSON.parse(raw) as Partial<PetSettings> | null
    return {
      enabled: typeof parsed?.enabled === 'boolean' ? parsed.enabled : DEFAULT_PET_SETTINGS.enabled,
      pet: parsed?.pet === 'cat' || parsed?.pet === 'bison' ? parsed.pet : DEFAULT_PET_SETTINGS.pet,
    }
  } catch {
    return DEFAULT_PET_SETTINGS
  }
}

function writePetSettings(settings: PetSettings) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(settings))
  } catch {
    // storage may be unavailable
  }
}

interface PetContextValue extends PetSettings {
  setEnabled: (enabled: boolean) => void
  setPet: (pet: PetId) => void
}

const PetContext = createContext<PetContextValue>({
  ...DEFAULT_PET_SETTINGS,
  setEnabled: () => {},
  setPet: () => {},
})

/** Holds the pet preferences shared by the appearance dialog and the pet itself. */
export function PetProvider({ children }: { children: ReactNode }) {
  const [settings, setSettings] = useState<PetSettings>(readPetSettings)
  const update = useCallback((patch: Partial<PetSettings>) => {
    setSettings((prev) => {
      const next = { ...prev, ...patch }
      writePetSettings(next)
      return next
    })
  }, [])
  const value = useMemo<PetContextValue>(
    () => ({
      ...settings,
      setEnabled: (enabled) => update({ enabled }),
      setPet: (pet) => update({ pet }),
    }),
    [settings, update],
  )
  return <PetContext.Provider value={value}>{children}</PetContext.Provider>
}

export function usePet() {
  return useContext(PetContext)
}

// Small event bus: the task page reports actions, the pet reacts on its own.
const listeners = new Set<(event: PetEvent) => void>()

export function petReact(event: PetEvent) {
  for (const listener of listeners) listener(event)
}

export function subscribePetEvents(listener: (event: PetEvent) => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
