package sandbox

import (
	"context"
	"testing"
	"time"
)

func TestSetLimits(t *testing.T) {
	m := NewManager(Options{Timeout: 5 * time.Second, ScriptTimeout: 15 * time.Second, MaxRows: 1000})
	if got := m.Limits(); got != (Limits{Timeout: 5 * time.Second, ScriptTimeout: 15 * time.Second, MaxRows: 1000}) {
		t.Fatalf("initial limits %+v", got)
	}
	want := Limits{Timeout: 2 * time.Second, ScriptTimeout: 30 * time.Second, MaxRows: 50}
	if errs := m.SetLimits(context.Background(), want); len(errs) != 0 {
		t.Fatalf("errors without any DBMS: %v", errs)
	}
	if got := m.Limits(); got != want {
		t.Fatalf("limits %+v, want %+v", got, want)
	}
}
