package server

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

var bothDBMS = []string{"postgres", "oracle"}

func validLimits() limits {
	return limits{QueryTimeoutMs: 5000, ScriptTimeoutMs: 15000, MaxRows: 1000, RunIntervalMs: 2000, SubmitIntervalMs: 5000,
		MaxConns: map[string]int64{"postgres": 8, "oracle": 8}}
}

func TestLimitBounds(t *testing.T) {
	ok := validLimits()
	if f := ok.invalidField(bothDBMS); f != "" {
		t.Fatalf("the defaults are rejected: %s", f)
	}
	// The pauses may be switched off; the timeouts and the row limit may not.
	noPauses := ok.clone()
	noPauses.RunIntervalMs, noPauses.SubmitIntervalMs = 0, 0
	if f := noPauses.invalidField(bothDBMS); f != "" {
		t.Errorf("zero pauses are rejected: %s", f)
	}
	for _, c := range []struct {
		field string
		set   func(*limits)
	}{
		{"queryTimeoutMs", func(l *limits) { l.QueryTimeoutMs = 0 }},
		{"queryTimeoutMs", func(l *limits) { l.QueryTimeoutMs = 120_001 }},
		{"scriptTimeoutMs", func(l *limits) { l.ScriptTimeoutMs = 999 }},
		{"maxRows", func(l *limits) { l.MaxRows = 0 }},
		{"maxRows", func(l *limits) { l.MaxRows = 100_001 }},
		{"runIntervalMs", func(l *limits) { l.RunIntervalMs = -1 }},
		{"submitIntervalMs", func(l *limits) { l.SubmitIntervalMs = 600_001 }},
		{"maxConns", func(l *limits) { l.MaxConns["oracle"] = 0 }},
		{"maxConns", func(l *limits) { l.MaxConns["postgres"] = 65 }},
		{"maxConns", func(l *limits) { delete(l.MaxConns, "oracle") }}, // a DBMS in use without a value
		{"maxConns", func(l *limits) { l.MaxConns["mysql"] = 4 }},      // a DBMS not in use
		{"maxConns", func(l *limits) { l.MaxConns = nil }},
	} {
		l := ok.clone()
		c.set(&l)
		if got := l.invalidField(bothDBMS); got != c.field {
			t.Errorf("%+v: invalid field %q, want %q", l, got, c.field)
		}
	}
	if f := ok.invalidField([]string{"postgres"}); f != "maxConns" {
		t.Errorf("a value for a DBMS not in use is accepted: %q", f)
	}
	// The interface gets the bounds by the JSON names of the limits.
	raw, _ := json.Marshal(ok)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	if len(fields) != len(limitBounds) {
		t.Errorf("%d limits, bounds for %d", len(fields), len(limitBounds))
	}
	for f := range fields {
		if _, has := limitBounds[f]; !has {
			t.Errorf("no bounds for %s", f)
		}
	}
}

func TestDefaultLimits(t *testing.T) {
	cfg := &config.Config{QueryTimeout: 5 * time.Second, ScriptTimeout: 15 * time.Second, MaxRows: 1000, RunInterval: 2 * time.Second,
		SubmitInterval: 1500 * time.Millisecond, SandboxMaxConns: 6}
	l := defaultLimits(cfg, []string{"postgres"})
	want := limits{QueryTimeoutMs: 5000, ScriptTimeoutMs: 15000, MaxRows: 1000, RunIntervalMs: 2000, SubmitIntervalMs: 1500,
		MaxConns: map[string]int64{"postgres": 6}}
	if !reflect.DeepEqual(l, want) {
		t.Fatalf("defaults %+v", l)
	}
	if sb := l.sandbox(); sb.Timeout != 5*time.Second || sb.ScriptTimeout != 15*time.Second || sb.MaxRows != 1000 {
		t.Errorf("sandbox limits %+v", sb)
	}
	if l.runInterval() != 2*time.Second || l.submitInterval() != 1500*time.Millisecond {
		t.Errorf("pauses %v, %v", l.runInterval(), l.submitInterval())
	}
	// A clone does not share the values by DBMS.
	c := l.clone()
	c.MaxConns["postgres"] = 1
	if l.MaxConns["postgres"] != 6 {
		t.Error("the clone changed the original")
	}
}

// Saved limits go over the defaults the way loadLimits reads them: a DBMS
// missing from the saved value keeps its default.
func TestSavedLimitsOverDefaults(t *testing.T) {
	defaults := validLimits()
	saved := defaults.clone()
	if err := json.Unmarshal([]byte(`{"queryTimeoutMs": 3000, "maxConns": {"postgres": 16}}`), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.QueryTimeoutMs != 3000 || saved.MaxConns["postgres"] != 16 || saved.MaxConns["oracle"] != 8 || saved.MaxRows != 1000 {
		t.Errorf("saved over defaults: %+v", saved)
	}
	if defaults.MaxConns["postgres"] != 8 {
		t.Error("reading saved limits changed the defaults")
	}
}
