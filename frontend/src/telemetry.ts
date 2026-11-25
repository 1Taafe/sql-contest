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
let ignoreHideUntil = 0

/** Call right before opening a tab: the next hide within a moment is not counted. */
export function ignoreNextVisibility() {
  ignoreHideUntil = Date.now() + 500
}

/** Accumulates how the participant filled the editor for one task. */
export class EditorTracker {
  private readonly startedAt = Date.now()
  private firstInput: number | null = null
  private lastInput = 0
  private activeMs = 0
  private hiddenAt: number | null = null
  private data: EditorTelemetry = {
    typedChars: 0, pastedChars: 0, pasteCount: 0, maxPaste: 0,
    firstInputMs: null, activeMs: 0, switches: 0, hiddenMs: 0,
  }

  /** Records an editor change: characters inserted by typing or by pasting. */
  record(chars: number, pasted: boolean) {
    if (chars <= 0) return
    const now = Date.now()
    if (this.firstInput === null) {
      this.firstInput = now
      this.data.firstInputMs = now - this.startedAt
    }
    // Only bursts of input count as active editing; pauses are ignored.
    if (this.lastInput && now - this.lastInput < IDLE_GAP_MS) this.activeMs += now - this.lastInput
    this.lastInput = now
    if (pasted) {
      this.data.pastedChars += chars
      this.data.pasteCount += 1
      this.data.maxPaste = Math.max(this.data.maxPaste, chars)
    } else {
      this.data.typedChars += chars
    }
  }

  /** Tracks the times the tab was hidden and the total time away. */
  visibility(hidden: boolean) {
    if (hidden) {
      if (Date.now() < ignoreHideUntil) {
        ignoreHideUntil = 0
        return // the schema tab was opened, not the participant leaving
      }
      if (this.hiddenAt === null) {
        this.hiddenAt = Date.now()
        this.data.switches += 1
      }
    } else if (this.hiddenAt !== null) {
      this.data.hiddenMs += Date.now() - this.hiddenAt
      this.hiddenAt = null
    }
  }

  snapshot(): EditorTelemetry {
    return { ...this.data, activeMs: this.activeMs }
  }
}
