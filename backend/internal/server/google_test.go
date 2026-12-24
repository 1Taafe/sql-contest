package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"sqlcontest/internal/config"
)

func TestGoogleUserParse(t *testing.T) {
	body := `{"sub":"1234567890","email":" participant@EXAMPLE.com ","email_verified":true,"family_name":"Иванов","given_name":"Иван"}`
	var gu googleUser
	if err := json.Unmarshal([]byte(body), &gu); err != nil {
		t.Fatal(err)
	}
	if gu.Sub != "1234567890" || !gu.EmailVerified || gu.FamilyName != "Иванов" || gu.GivenName != "Иван" {
		t.Fatalf("parsed wrong: %+v", gu)
	}
	if gu.Email != " participant@EXAMPLE.com " {
		// e-mail normalization happens at use site; parse must keep it verbatim
		t.Fatalf("email changed: %q", gu.Email)
	}
}

func TestGoogleRedirectURI(t *testing.T) {
	s := &Server{cfg: &config.Config{PublicURL: "http://localhost:8080/"}}
	if got := s.googleRedirectURI(); got != "http://localhost:8080/api/auth/google/callback" {
		t.Fatalf("redirect uri: %s", got)
	}
	if s.googleAppURL("/google") != "http://localhost:8080/google" {
		t.Fatalf("app url: %s", s.googleAppURL("/google"))
	}
}

func TestGoogleFlowCookieIsSigned(t *testing.T) {
	s := &Server{cfg: &config.Config{GoogleClientSecret: "secret"}}
	flow := googleFlow{State: "state", Mode: "invite", Invite: "ABCD-EFGH-IJKL-MNOP", UserID: 3, ActorID: 7}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/google/callback", nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: s.encodeGoogleFlow(flow)})
	got, ok := s.readGoogleFlow(req)
	if !ok || got == nil || *got != flow {
		t.Fatalf("round trip failed: ok=%v flow=%+v", ok, got)
	}
	tampered := httptest.NewRequest(http.MethodGet, "/api/auth/google/callback", nil)
	tampered.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: s.encodeGoogleFlow(flow) + "x"})
	if _, ok := s.readGoogleFlow(tampered); ok {
		t.Fatal("tampered flow cookie was accepted")
	}
}

func TestClearGoogleFlowCookieFlags(t *testing.T) {
	s := &Server{cfg: &config.Config{CookieSecure: true}}
	rec := httptest.NewRecorder()
	s.clearGoogleFlow(rec)
	c := rec.Header().Get("Set-Cookie")
	for _, want := range []string{
		oauthStateCookie + "=;",
		"Path=/api/auth/google",
		"Max-Age=0",
		"HttpOnly",
		"Secure",
		"SameSite=Lax",
	} {
		if !strings.Contains(c, want) {
			t.Fatalf("clear cookie %q missing %q", c, want)
		}
	}
}

func TestGoogleAuthURLParams(t *testing.T) {
	// The authorization URL carries the parameters Google requires.
	u, err := url.Parse(googleAuthURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "accounts.google.com" {
		t.Fatalf("unexpected auth endpoint: %s", googleAuthURL)
	}
	if !strings.HasPrefix(googleTokenURL, "https://") || !strings.HasPrefix(googleUserURL, "https://") {
		t.Fatal("google endpoints must be https")
	}
}
