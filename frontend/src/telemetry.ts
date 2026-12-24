/**
 * Editing telemetry of the SQL editor, reported with each submission so the
 * jury can see how the query got into the editor. A hint, not a proof.
 */
export interface EditorTelemetry {
  typedChars: number
  pastedChars: number
  pasteCount: number
  maxPaste: number
  firstInputMs: number | null
  activeMs: number
  switches: number
  hiddenMs: number
}

// Gaps between inputs longer than this do not count as active typing.
const IDLE_GAP_MS = 5000

// Opening the schema in a new tab hides this one; that leave is the app's own
// doing, not the participant leaving the task. The tracker skips the whole
// episode (the hide and the matching return), so the jury sees no switch.
let ignoreAwayUntil = 0

/** Call right before opening a tab: the next leave within a moment is not counted. */
export function ignoreNextVisibility() {
  ignoreAwayUntil = Date.now() + 500
}

interface StoredTracker {
  startedAt?: unknown
  firstInput?: unknown
  lastInput?: unknown
  data?: Partial<Record<keyof EditorTelemetry, unknown>>
  awaySince?: unknown
}

const nonNegative = (v: unknown): number => (
  typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : 0
)

function loadStored(key: string): StoredTracker | null {
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed as StoredTracker : null
  } catch {
    return null
  }
}

/** Accumulates how the participant filled the editor for one task. */
export class EditorTracker {
  private readonly storageKey: string
  private readonly startedAt: number
  private firstInput: number | null = null
  private lastInput = 0
  private hidden = false
  private blurred = false
  private ignoreEpisode = false
  private awaySince: number | null = null
  private data: EditorTelemetry = {
    typedChars: 0, pastedChars: 0, pasteCount: 0, maxPaste: 0,
    firstInputMs: null, activeMs: 0, switches: 0, hiddenMs: 0,
  }

  constructor(storageKey = '') {
    this.storageKey = storageKey
    const now = Date.now()
    this.startedAt = now
    const stored = storageKey ? loadStored(storageKey) : null
    if (!stored) return

    const start = nonNegative(stored.startedAt)
    if (start) this.startedAt = start
    const first = nonNegative(stored.firstInput)
    this.firstInput = first || null
    this.lastInput = nonNegative(stored.lastInput)
    const d = stored.data ?? {}
    this.data = {
      typedChars: nonNegative(d.typedChars),
      pastedChars: nonNegative(d.pastedChars),
      pasteCount: nonNegative(d.pasteCount),
      maxPaste: nonNegative(d.maxPaste),
      firstInputMs: typeof d.firstInputMs === 'number' && Number.isFinite(d.firstInputMs) && d.firstInputMs >= 0
        ? d.firstInputMs
        : null,
      activeMs: nonNegative(d.activeMs),
      switches: nonNegative(d.switches),
      hiddenMs: nonNegative(d.hiddenMs),
    }
    // The page may have been closed while hidden: finish that away episode
    // instead of forgetting the time spent away.
    const awaySince = nonNegative(stored.awaySince)
    if (awaySince && awaySince <= now) {
      this.data.hiddenMs += now - awaySince
      this.lastInput = 0
      this.persist()
    }
  }

  private persist() {
    if (!this.storageKey) return
    try {
      localStorage.setItem(this.storageKey, JSON.stringify({
        startedAt: this.startedAt,
        firstInput: this.firstInput,
        lastInput: this.lastInput,
        data: this.data,
        awaySince: this.awaySince,
      }))
    } catch {
      // storage may be unavailable or full
    }
  }

  /** Records an editor change: characters inserted by typing or by pasting. */
  record(chars: number, pasted: boolean) {
    if (!Number.isFinite(chars) || chars <= 0) return
    const now = Date.now()
    if (this.firstInput === null) {
      this.firstInput = now
      this.data.firstInputMs = Math.max(0, now - this.startedAt)
    }
    // Only bursts of input count as active editing; pauses are ignored.
    if (this.lastInput && now - this.lastInput < IDLE_GAP_MS) this.data.activeMs += Math.max(0, now - this.lastInput)
    this.lastInput = now
    if (pasted) {
      this.data.pastedChars += chars
      this.data.pasteCount += 1
      this.data.maxPaste = Math.max(this.data.maxPaste, chars)
    } else {
      this.data.typedChars += chars
    }
    this.persist()
  }

  /** Updates one of the reasons the participant is away from the task. */
  private syncAway(now: number, ignore = false) {
    if (this.hidden || this.blurred) {
      if (this.ignoreEpisode || this.awaySince !== null) return
      if (ignore && now < ignoreAwayUntil) {
        ignoreAwayUntil = 0
        this.ignoreEpisode = true
        return
      }
      this.awaySince = now
      this.data.switches += 1
      this.persist()
    } else {
      if (this.ignoreEpisode) {
        this.ignoreEpisode = false
        return
      }
      if (this.awaySince !== null) {
        this.data.hiddenMs += Math.max(0, now - this.awaySince)
        this.awaySince = null
        // Do not join the burst before the leave with the burst after it.
        this.lastInput = 0
        this.persist()
      }
    }
  }

  /** Tracks the times the tab was hidden and the total time away. */
  visibility(hidden: boolean) {
    if (this.hidden === hidden) return
    this.hidden = hidden
    this.syncAway(Date.now(), hidden)
  }

  /** Tracks switching to another window or application while the tab stays visible. */
  focus(focused: boolean) {
    const blurred = !focused
    if (this.blurred === blurred) return
    this.blurred = blurred
    this.syncAway(Date.now(), blurred)
  }

  snapshot(): EditorTelemetry {
    const data = { ...this.data }
    if (this.awaySince !== null) {
      data.hiddenMs += Math.max(0, Date.now() - this.awaySince)
    }
    return data
  }
}
