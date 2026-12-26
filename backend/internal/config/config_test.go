package config

import (
	"os"
	"reflect"
	"testing"
)

func TestRegistrationMode(t *testing.T) {
	cases := map[string]string{
		"open":    "open",
		"domain":  "domain",
		"invite":  "invite",
		" OPEN ":  "open",
		"unknown": "invite",
		"":        "invite",
	}
	for value, want := range cases {
		t.Setenv("REGISTRATION_MODE", value)
		if got := Load().RegistrationMode; got != want {
			t.Errorf("REGISTRATION_MODE=%q: mode %q, want %q", value, got, want)
		}
	}
	old, had := os.LookupEnv("REGISTRATION_MODE")
	if err := os.Unsetenv("REGISTRATION_MODE"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("REGISTRATION_MODE", old)
		} else {
			_ = os.Unsetenv("REGISTRATION_MODE")
		}
	})
	if got := Load().RegistrationMode; got != "invite" {
		t.Fatalf("default registration mode %q, want invite", got)
	}
}

func TestRegistrationDomains(t *testing.T) {
	t.Setenv("REGISTRATION_EMAIL_DOMAINS", " @Student.BELSTU.by, student.belstu.by, bad domain, foo. , ,")
	got := Load().RegistrationDomains
	want := []string{"student.belstu.by", "foo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("domains %q, want %q", got, want)
	}
}

func TestSMTPConfig(t *testing.T) {
	t.Setenv("SMTP_HOST", "mail.example.test")
	t.Setenv("SMTP_PORT", "587")
	t.Setenv("SMTP_USER", "sender@example.test")
	t.Setenv("SMTP_PASS", "secret")
	t.Setenv("SMTP_FROM", "noreply@example.test")
	t.Setenv("EMAIL_VERIFICATION", "true")
	cfg := Load()
	if cfg.SMTPHost != "mail.example.test" || cfg.SMTPPort != 587 || cfg.SMTPUser != "sender@example.test" ||
		cfg.SMTPPassword != "secret" || cfg.SMTPFrom != "noreply@example.test" || !cfg.EmailVerification {
		t.Fatalf("unexpected SMTP config: %+v", cfg)
	}
}
