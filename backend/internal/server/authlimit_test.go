package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func TestDecodeLimitRejectsLargeBody(t *testing.T) {
	var q struct {
		Value string `json:"value"`
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"value":"`+strings.Repeat("x", 100)+`"}`))
	if decodeLimit(rec, req, &q, 32) {
		t.Fatal("a body over the limit was decoded")
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "request_too_large" {
		t.Fatalf("body %q, err %v", rec.Body.String(), err)
	}
}

func TestWindowLimiter(t *testing.T) {
	var l windowLimiter
	for i := 0; i < 2; i++ {
		if ok, _ := l.allow("ip", 2, time.Minute); !ok {
			t.Fatalf("attempt %d was refused", i+1)
		}
	}
	ok, wait := l.allow("ip", 2, time.Minute)
	if ok || wait <= 0 || wait > time.Minute {
		t.Fatalf("third attempt: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.allow("other", 2, time.Minute); !ok {
		t.Fatal("another key was refused")
	}
}

func TestFailureLimiterBackoffAndReset(t *testing.T) {
	var l failureLimiter
	for i := 1; i < 5; i++ {
		if d := l.fail("account", 5, 30*time.Second, 15*time.Minute); d != 0 {
			t.Fatalf("failure %d blocked for %v before the threshold", i, d)
		}
	}
	if d := l.fail("account", 5, 30*time.Second, 15*time.Minute); d != 30*time.Second {
		t.Fatalf("fifth failure blocked for %v, want 30s", d)
	}
	if wait := l.blocked("account"); wait <= 0 || wait > 30*time.Second {
		t.Fatalf("blocked for %v", wait)
	}
	if d := l.fail("account", 5, 30*time.Second, 15*time.Minute); d != time.Minute {
		t.Fatalf("sixth failure blocked for %v, want 1m", d)
	}
	l.reset("account")
	if wait := l.blocked("account"); wait != 0 {
		t.Fatalf("reset key is still blocked for %v", wait)
	}
}

func TestRegistrationError(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		domains []string
		email   string
		want    string
	}{
		{"open", "open", nil, "any@example.org", ""},
		{"invite", "invite", nil, "any@example.org", "registration_closed"},
		{"allowed domain", "domain", []string{"student.belstu.by"}, "a@student.belstu.by", ""},
		{"other domain", "domain", []string{"student.belstu.by"}, "a@belstu.by", "email_domain_not_allowed"},
		{"no domains", "domain", nil, "a@student.belstu.by", "email_domain_not_allowed"},
		{"bad address", "domain", []string{"student.belstu.by"}, "a@", "email_domain_not_allowed"},
		{"unknown mode", "unexpected", nil, "any@example.org", "registration_closed"},
		{"empty mode", "", nil, "any@example.org", "registration_closed"},
	}
	for _, tc := range cases {
		s := &Server{cfg: &config.Config{RegistrationMode: tc.mode, RegistrationDomains: tc.domains}}
		if got := s.registrationError(tc.email); got != tc.want {
			t.Errorf("%s: registrationError(%q) = %q, want %q", tc.name, tc.email, got, tc.want)
		}
	}
}

func TestRegisterRespectsRegistrationMode(t *testing.T) {
	s := &Server{cfg: &config.Config{RegistrationMode: "invite"}}
	body := `{"email":"student@example.org","password":"password1","lastName":"A","firstName":"B","course":1,"group":"G1"}`
	req := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleRegister(rec, req, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want %d", rec.Code, http.StatusForbidden)
	}
	if !strings.Contains(rec.Body.String(), `"registration_closed"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestLoginBlockedAccountReturnsRetryAfter(t *testing.T) {
	s := &Server{cfg: &config.Config{}}
	for i := 0; i < 5; i++ {
		s.loginFails.fail("account:a@b.c", 5, 30*time.Second, 15*time.Minute)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"email":"A@B.C","password":"wrong-password"}`))
	rec := httptest.NewRecorder()
	s.handleLogin(rec, req, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After is not set")
	}
}

func TestSecurityHeaders(t *testing.T) {
	for _, tc := range []struct {
		publicURL string
		hsts      bool
	}{
		{"https://contest.example", true},
		{"http://localhost:8080", false},
	} {
		s := &Server{cfg: &config.Config{PublicURL: tc.publicURL}}
		h := s.securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		hd := rec.Header()
		for name, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "SAMEORIGIN",
			"Referrer-Policy":        "strict-origin-when-cross-origin",
		} {
			if got := hd.Values(name); len(got) != 1 || got[0] != want {
				t.Errorf("%s: %q, want one %q", name, got, want)
			}
		}
		csp := hd.Get("Content-Security-Policy")
		for _, part := range []string{"default-src 'self'", "script-src 'self'", "object-src 'none'", "frame-ancestors 'self'"} {
			if !strings.Contains(csp, part) {
				t.Errorf("CSP %q lacks %q", csp, part)
			}
		}
		if strings.Contains(csp, "unsafe-eval") {
			t.Errorf("CSP allows unsafe-eval: %q", csp)
		}
		pp := hd.Get("Permissions-Policy")
		if !strings.Contains(pp, "camera=()") || !strings.Contains(pp, "display-capture=(self)") {
			t.Errorf("Permissions-Policy %q", pp)
		}
		hsts := hd.Get("Strict-Transport-Security")
		if tc.hsts && !strings.Contains(hsts, "includeSubDomains") {
			t.Errorf("HSTS %q lacks includeSubDomains", hsts)
		}
		if !tc.hsts && hsts != "" {
			t.Errorf("unexpected HSTS over HTTP: %q", hsts)
		}
	}
}
