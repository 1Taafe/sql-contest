package mail

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestBuildMessage(t *testing.T) {
	body := "Здравствуйте!\nСсылка: https://contest.belstu.space/verify?token=abc"
	raw, err := buildMessage("contester@belstu.space", "user@example.org", "Подтверждение адреса", body)
	if err != nil {
		t.Fatalf("buildMessage: %v", err)
	}
	msg := string(raw)
	for _, want := range []string{
		"From: contester@belstu.space\r\nTo: user@example.org\r\n",
		"Subject: =?utf-8?q?",
		"Content-Transfer-Encoding: base64\r\n\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message does not contain %q:\n%s", want, msg)
		}
	}
	encoded := strings.SplitN(msg, "\r\n\r\n", 2)[1]
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(encoded), "\r\n", ""))
	if err != nil || string(decoded) != body {
		t.Fatalf("decoded body = %q, err %v; want %q", decoded, err, body)
	}
	lines := strings.Split(strings.TrimRight(encoded, "\r\n"), "\r\n")
	for _, line := range lines {
		if len(line) > 76 {
			t.Errorf("base64 line too long: %d", len(line))
		}
	}
}

func TestSMTPMailerValidatesRecipient(t *testing.T) {
	m := NewSMTPMailer("mail.example.test", 587, "user", "pass", "user@example.test")
	if err := m.Send(t.Context(), "not an address", "subject", "body"); err == nil {
		t.Fatal("invalid recipient accepted")
	}
	if err := (&SMTPMailer{}).Send(t.Context(), "user@example.test", "subject", "body"); err == nil {
		t.Fatal("empty SMTP host accepted")
	}
}
