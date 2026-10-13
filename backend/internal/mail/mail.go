// Package mail is the extension point for outgoing e-mail (registration and
// login confirmation). Only a logging implementation exists for now; an SMTP
// implementation can be plugged in without touching the rest of the code.
package mail

import (
	"context"
	"log/slog"
)

type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// LogMailer writes messages to the server log instead of sending them.
type LogMailer struct{}

func (LogMailer) Send(_ context.Context, to, subject, body string) error {
	slog.Info("mail (not sent, LogMailer)", "to", to, "subject", subject, "body", body)
	return nil
}
