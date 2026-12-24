package server

import "encoding/json"

// editorTelemetry is what the participant's task page reports with each
// submission: how the answer got into the editor and how attentive the
// participant was. It is a hint for the jury, not a proof: a determined
// participant can fake anything coming from the browser.
type editorTelemetry struct {
	TypedChars   int    `json:"typedChars"`   // characters inserted by typing
	PastedChars  int    `json:"pastedChars"`  // characters inserted by pasting
	PasteCount   int    `json:"pasteCount"`   // number of paste operations
	MaxPaste     int    `json:"maxPaste"`     // largest single paste, characters
	FirstInputMs *int64 `json:"firstInputMs"` // task open to the first keystroke
	ActiveMs     int64  `json:"activeMs"`     // time with keystrokes coming in bursts
	Switches     int    `json:"switches"`     // times the tab was hidden
	HiddenMs     int64  `json:"hiddenMs"`     // total time the tab was hidden
}

// suspicionInfo marks participant behaviour worth a look by the jury.
type suspicionInfo struct {
	Score int      `json:"score"` // number of flags
	Flags []string `json:"flags,omitempty"`
}

const maxTelemetryMs = 24 * 60 * 60 * 1000

func (t *editorTelemetry) sane() {
	t.TypedChars = clampCount(t.TypedChars)
	t.PastedChars = clampCount(t.PastedChars)
	t.PasteCount = min(clampCount(t.PasteCount), 10_000)
	t.MaxPaste = clampCount(t.MaxPaste)
	t.ActiveMs = clampMs(t.ActiveMs)
	t.HiddenMs = clampMs(t.HiddenMs)
	t.Switches = min(clampCount(t.Switches), 100_000)
	if t.FirstInputMs != nil {
		v := clampMs(*t.FirstInputMs)
		*t.FirstInputMs = v
	}
}

// clampCount keeps a client-supplied counter within believable bounds.
func clampCount(v int) int {
	if v < 0 {
		return 0
	}
	if v > 1_000_000 {
		return 1_000_000
	}
	return v
}

// clampMs keeps a client-supplied duration within believable bounds.
func clampMs(v int64) int64 {
	if v < 0 {
		return 0
	}
	if v > maxTelemetryMs {
		return maxTelemetryMs
	}
	return v
}

// computeSuspicion derives the flags from the telemetry of one submission.
// answerLen is the length of the submitted answer and kind is the task kind:
// choice answers have no typed text, so input flags do not apply to them.
func computeSuspicion(t *editorTelemetry, answerLen int, kind string) *suspicionInfo {
	if t == nil {
		return nil
	}
	var flags []string
	total := t.TypedChars + t.PastedChars
	if kind != "choice" {
		switch {
		case total == 0 && answerLen > 60:
			// The editor did not report any input: old client, a hand-crafted
			// request, or the answer came from somewhere else entirely.
			flags = append(flags, "no_input")
		case t.PastedChars > 0 && total > 80 && t.PastedChars*5 >= total*4:
			flags = append(flags, "mostly_pasted")
		}
		if t.MaxPaste >= 60 {
			flags = append(flags, "large_paste")
		}
		// Faster than ~33 typed characters per second is not human typing;
		// pasted text is excluded — it never takes long by nature.
		if t.TypedChars > 100 && t.ActiveMs > 0 && t.ActiveMs < int64(t.TypedChars)*30 {
			flags = append(flags, "typing_too_fast")
		}
	}
	if t.Switches >= 12 || t.HiddenMs >= 10*60*1000 {
		flags = append(flags, "away_often")
	}
	if len(flags) == 0 {
		return nil
	}
	return &suspicionInfo{Score: len(flags), Flags: flags}
}

func marshalJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
