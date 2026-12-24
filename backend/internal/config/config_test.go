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
