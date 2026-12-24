package server

import "testing"

func iptr(v int64) *int64 { return &v }

func TestComputeSuspicion(t *testing.T) {
	cases := []struct {
		name      string
		tel       *editorTelemetry
		answerLen int
		kind      string
		want      []string // nil means no flags at all
	}{
		{"nil telemetry", nil, 500, "sql", nil},
		{"typed normally", &editorTelemetry{TypedChars: 250, ActiveMs: 40_000, FirstInputMs: iptr(5_000)}, 260, "sql", nil},
		{"whole query pasted", &editorTelemetry{PastedChars: 300, PasteCount: 1, MaxPaste: 300, ActiveMs: 900, FirstInputMs: iptr(60_000)}, 310, "sql",
			[]string{"mostly_pasted", "large_paste"}},
		{"most of it pasted", &editorTelemetry{TypedChars: 40, PastedChars: 260, PasteCount: 3, MaxPaste: 200, ActiveMs: 30_000, FirstInputMs: iptr(20_000)}, 300, "sql",
			[]string{"mostly_pasted", "large_paste"}},
		{"short paste is fine", &editorTelemetry{TypedChars: 300, PastedChars: 20, PasteCount: 2, MaxPaste: 15, ActiveMs: 60_000, FirstInputMs: iptr(10_000)}, 320, "sql", nil},
		{"no input reported", &editorTelemetry{FirstInputMs: iptr(1_000)}, 200, "sql", []string{"no_input"}},
		{"no input but short answer", &editorTelemetry{}, 30, "sql", nil},
		{"typing impossibly fast", &editorTelemetry{TypedChars: 400, ActiveMs: 2_000, FirstInputMs: iptr(1_000)}, 410, "sql", []string{"typing_too_fast"}},
		{"fast typing threshold boundary", &editorTelemetry{TypedChars: 101, ActiveMs: 3_100, FirstInputMs: iptr(1_000)}, 110, "sql", nil},
		{"keeps leaving the tab", &editorTelemetry{TypedChars: 200, ActiveMs: 50_000, Switches: 15, HiddenMs: 60_000, FirstInputMs: iptr(5_000)}, 210, "sql",
			[]string{"away_often"}},
		{"choice answer is long but has no typing", &editorTelemetry{Switches: 2, HiddenMs: 30_000}, 200, "choice", nil},
		{"choice participant leaves often", &editorTelemetry{Switches: 12, HiddenMs: 30_000}, 20, "choice", []string{"away_often"}},
		{"text answer is typed", &editorTelemetry{TypedChars: 150, ActiveMs: 20_000, FirstInputMs: iptr(2_000)}, 160, "text", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := computeSuspicion(c.tel, c.answerLen, c.kind)
			if c.want == nil {
				if got != nil {
					t.Fatalf("want no flags, got %v", got.Flags)
				}
				return
			}
			if got == nil {
				t.Fatalf("want flags %v, got none", c.want)
			}
			if len(got.Flags) != len(c.want) || got.Score != len(c.want) {
				t.Fatalf("want %v, got %v (score %d)", c.want, got.Flags, got.Score)
			}
			for i, f := range c.want {
				if got.Flags[i] != f {
					t.Fatalf("want %v, got %v", c.want, got.Flags)
				}
			}
		})
	}
}

func TestTelemetrySane(t *testing.T) {
	v := &editorTelemetry{TypedChars: -5, PastedChars: 10_000_000, Switches: -1, ActiveMs: 10_000_000_000, FirstInputMs: iptr(-3)}
	v.sane()
	if v.TypedChars != 0 || v.PastedChars != 1_000_000 || v.Switches != 0 || v.ActiveMs != maxTelemetryMs || *v.FirstInputMs != 0 {
		t.Fatalf("clamping failed: %+v", v)
	}
	v = &editorTelemetry{HiddenMs: 10_000_000_000, FirstInputMs: iptr(10_000_000_000)}
	v.sane()
	if v.HiddenMs != maxTelemetryMs || *v.FirstInputMs != maxTelemetryMs {
		t.Fatalf("duration clamping failed: %+v", v)
	}
}
