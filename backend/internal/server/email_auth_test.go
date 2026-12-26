package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

type sentMail struct {
	To, Subject, Body string
}

type captureMailer struct {
	mu   sync.Mutex
	msgs []sentMail
}

func (m *captureMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	m.msgs = append(m.msgs, sentMail{To: to, Subject: subject, Body: body})
	m.mu.Unlock()
	return nil
}

func (m *captureMailer) messages() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.msgs...)
}

var emailTokenPattern = regexp.MustCompile(`token=([A-Za-z0-9_-]+)`)

func tokenFromMail(t *testing.T, m sentMail) string {
	t.Helper()
	match := emailTokenPattern.FindStringSubmatch(m.Body)
	if len(match) != 2 {
		t.Fatalf("no token in mail body: %q", m.Body)
	}
	return match[1]
}

func TestAdminPasswordResetEmailIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	mailer := &captureMailer{}
	s.cfg = &config.Config{SMTPHost: "mail.example.test", PublicURL: "https://contest.test", SessionTTL: time.Hour}
	s.mailer = mailer
	s.bcryptSem = make(chan struct{}, 1)

	adminID := insertVariantUser(t, ctx, pool, prefix+"-admin@example.test", RoleAdmin, "Админ")
	targetID := insertVariantUser(t, ctx, pool, prefix+"-target@example.test", RoleParticipant, "Цель")
	email := prefix + "-target@example.test"
	admin := &User{ID: adminID, Role: RoleAdmin}
	targetURL := strconv.FormatInt(targetID, 10)

	rec := invokeHandler(s.handleAdminSendPasswordReset, admin, http.MethodPost, "/api/admin/users/x/reset-password/email", "",
		"id", targetURL)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin send reset link: status %d, body %s", rec.Code, rec.Body.String())
	}
	msgs := mailer.messages()
	if len(msgs) != 1 || msgs[0].To != email || msgs[0].Subject != "Сброс пароля" {
		t.Fatalf("admin reset mail = %+v", msgs)
	}
	token := tokenFromMail(t, msgs[0])
	var purpose string
	if err := pool.QueryRow(ctx,
		`SELECT purpose FROM email_tokens WHERE user_id = $1 ORDER BY expires_at DESC LIMIT 1`, targetID).Scan(&purpose); err != nil || purpose != "reset" {
		t.Fatalf("reset token purpose=%q err=%v", purpose, err)
	}
	// The same address is rate-limited by the shared 2-minute mail cooldown.
	rec = invokeHandler(s.handleAdminSendPasswordReset, admin, http.MethodPost, "/api/admin/users/x/reset-password/email", "",
		"id", targetURL)
	if rec.Code != http.StatusTooManyRequests || responseError(t, rec) != "rate_limited" {
		t.Fatalf("second admin reset link: status %d, body %s", rec.Code, rec.Body.String())
	}
	// The emailed token actually sets a new password.
	rec = invokeHandler(s.handlePasswordReset, nil, http.MethodPost, "/api/auth/password/reset",
		jsonBody(t, map[string]any{"token": token, "newPassword": "newpassword2"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("reset via admin link: status %d, body %s", rec.Code, rec.Body.String())
	}
	// No mail configured: refuse instead of pretending the link was sent.
	s.cfg.SMTPHost = ""
	rec = invokeHandler(s.handleAdminSendPasswordReset, admin, http.MethodPost, "/api/admin/users/x/reset-password/email", "",
		"id", targetURL)
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "mail_disabled" {
		t.Fatalf("mail disabled: status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestEmailVerificationAndPasswordResetIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	ctx := context.Background()
	mailer := &captureMailer{}
	s.cfg = &config.Config{
		RegistrationMode: "open", EmailVerification: true,
		PublicURL: "https://contest.test", SessionTTL: time.Hour, CookieSecure: true,
	}
	s.mailer = mailer
	s.bcryptSem = make(chan struct{}, 1)
	s.sessions = sessionCache{m: map[[32]byte]cachedSession{}}
	email := prefix + "-user@example.test"
	password := "oldpassword1"
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE email = $1", email)
	})

	// Unknown password-reset address gets the same success response and no mail.
	rec := invokeHandler(s.handleForgotPassword, nil, http.MethodPost, "/api/auth/password/forgot",
		jsonBody(t, map[string]any{"email": prefix + "-unknown@example.test"}))
	if rec.Code != http.StatusOK || len(mailer.messages()) != 0 {
		t.Fatalf("unknown forgot password: status %d body %s mails %d", rec.Code, rec.Body.String(), len(mailer.messages()))
	}
	s.limiter = limiter{}

	// Registration creates an unverified account and sends a confirmation link.
	rec = invokeHandler(s.handleRegister, nil, http.MethodPost, "/api/auth/register", jsonBody(t, map[string]any{
		"email": email, "password": password, "lastName": "Тестов", "firstName": "Тест",
		"course": 1, "group": "T-1",
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("register: status %d, body %s", rec.Code, rec.Body.String())
	}
	var registered struct {
		VerificationRequired bool `json:"verificationRequired"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &registered); err != nil || !registered.VerificationRequired {
		t.Fatalf("register response = %+v, err %v", registered, err)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unverified registration started a session: %q", rec.Header().Get("Set-Cookie"))
	}
	msgs := mailer.messages()
	if len(msgs) != 1 || msgs[0].To != email || msgs[0].Subject != "Подтверждение адреса электронной почты" {
		t.Fatalf("verification mail = %+v", msgs)
	}
	verifyToken := tokenFromMail(t, msgs[0])
	var userID int64
	var verified bool
	if err := pool.QueryRow(ctx, "SELECT id, email_verified_at IS NOT NULL FROM users WHERE email = $1", email).
		Scan(&userID, &verified); err != nil || verified {
		t.Fatalf("new user verified=%v err=%v", verified, err)
	}

	// Login is blocked until the address is confirmed.
	rec = invokeHandler(s.handleLogin, nil, http.MethodPost, "/api/auth/login",
		jsonBody(t, map[string]any{"email": email, "password": password}))
	if rec.Code != http.StatusForbidden || responseError(t, rec) != "email_not_verified" {
		t.Fatalf("unverified login: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Resending invalidates the old link and sends a new one.
	s.limiter = limiter{}
	rec = invokeHandler(s.handleResendVerification, nil, http.MethodPost, "/api/auth/verification/resend",
		jsonBody(t, map[string]any{"email": email}))
	if rec.Code != http.StatusOK {
		t.Fatalf("resend verification: status %d, body %s", rec.Code, rec.Body.String())
	}
	msgs = mailer.messages()
	if len(msgs) != 2 {
		t.Fatalf("mails after resend = %d, want 2", len(msgs))
	}
	newToken := tokenFromMail(t, msgs[1])
	if newToken == verifyToken {
		t.Fatal("resend reused the old token")
	}
	rec = invokeHandler(s.handleVerifyEmail, nil, http.MethodPost, "/api/auth/verify", jsonBody(t, map[string]any{"token": verifyToken}))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_token" {
		t.Fatalf("old verification token: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleVerifyEmail, nil, http.MethodPost, "/api/auth/verify", jsonBody(t, map[string]any{"token": newToken}))
	if rec.Code != http.StatusOK {
		t.Fatalf("verify: status %d, body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), sessionCookie+"=") {
		t.Fatalf("verify did not sign the user in: %q", rec.Header().Get("Set-Cookie"))
	}
	if err := pool.QueryRow(ctx, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", userID).Scan(&verified); err != nil || !verified {
		t.Fatalf("user does not become verified: %v err %v", verified, err)
	}
	// A resend after confirmation is accepted quietly without another letter.
	s.limiter = limiter{}
	rec = invokeHandler(s.handleResendVerification, nil, http.MethodPost, "/api/auth/verification/resend",
		jsonBody(t, map[string]any{"email": email}))
	if rec.Code != http.StatusOK || len(mailer.messages()) != 2 {
		t.Fatalf("resend after verification: status %d mails %d", rec.Code, len(mailer.messages()))
	}
	rec = invokeHandler(s.handleLogin, nil, http.MethodPost, "/api/auth/login",
		jsonBody(t, map[string]any{"email": email, "password": password}))
	if rec.Code != http.StatusOK {
		t.Fatalf("verified login: status %d, body %s", rec.Code, rec.Body.String())
	}

	// Forgot password sends a reset link and the new password replaces the old one.
	s.limiter = limiter{}
	rec = invokeHandler(s.handleForgotPassword, nil, http.MethodPost, "/api/auth/password/forgot",
		jsonBody(t, map[string]any{"email": email}))
	if rec.Code != http.StatusOK {
		t.Fatalf("forgot password: status %d, body %s", rec.Code, rec.Body.String())
	}
	msgs = mailer.messages()
	if len(msgs) != 3 || msgs[2].To != email || msgs[2].Subject != "Сброс пароля" {
		t.Fatalf("reset mail = %+v", msgs)
	}
	resetToken := tokenFromMail(t, msgs[2])
	newPassword := "newpassword2"
	rec = invokeHandler(s.handlePasswordReset, nil, http.MethodPost, "/api/auth/password/reset",
		jsonBody(t, map[string]any{"token": resetToken, "newPassword": newPassword}))
	if rec.Code != http.StatusOK {
		t.Fatalf("reset password: status %d, body %s", rec.Code, rec.Body.String())
	}
	s.limiter = limiter{}
	rec = invokeHandler(s.handleLogin, nil, http.MethodPost, "/api/auth/login",
		jsonBody(t, map[string]any{"email": email, "password": password}))
	if rec.Code != http.StatusUnauthorized || responseError(t, rec) != "invalid_credentials" {
		t.Fatalf("old password after reset: status %d, body %s", rec.Code, rec.Body.String())
	}
	s.limiter = limiter{}
	rec = invokeHandler(s.handleLogin, nil, http.MethodPost, "/api/auth/login",
		jsonBody(t, map[string]any{"email": email, "password": newPassword}))
	if rec.Code != http.StatusOK {
		t.Fatalf("new password login: status %d, body %s", rec.Code, rec.Body.String())
	}
	// The reset link is single-use.
	s.limiter = limiter{}
	rec = invokeHandler(s.handlePasswordReset, nil, http.MethodPost, "/api/auth/password/reset",
		jsonBody(t, map[string]any{"token": resetToken, "newPassword": "anotherpassword3"}))
	if rec.Code != http.StatusBadRequest || responseError(t, rec) != "invalid_token" {
		t.Fatalf("reused reset token: status %d, body %s", rec.Code, rec.Body.String())
	}
	// All sessions of the user were invalidated by the reset; the second login
	// above is the only live session for this account.
	var sessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1", userID).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("sessions after reset and one new login = %d, err %v", sessions, err)
	}
}
