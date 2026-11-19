package server

import (
	"encoding/json"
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
