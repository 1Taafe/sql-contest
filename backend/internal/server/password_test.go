package server

import (
	"strings"
	"testing"
)

func TestNewRandomPassword(t *testing.T) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		p := newRandomPassword()
		if len(p) != 12 {
			t.Fatalf("password length = %d, want 12: %q", len(p), p)
		}
		for _, c := range p {
			if !strings.ContainsRune(alphabet, c) {
				t.Fatalf("unexpected character %q in %q", c, p)
			}
		}
		if seen[p] {
			t.Fatalf("duplicate password generated: %q", p)
		}
		seen[p] = true
	}
}

func TestValidPassword(t *testing.T) {
	cases := []struct {
		password string
		want     bool
	}{
		{"1234567", false},
		{"12345678", true},
		{strings.Repeat("я", 8), true},
		{strings.Repeat("a", 72), true},
		{strings.Repeat("a", 73), false},
	}
	for _, tc := range cases {
		if got := validPassword(tc.password); got != tc.want {
			t.Errorf("validPassword(%q) = %v, want %v", tc.password, got, tc.want)
		}
	}
}
