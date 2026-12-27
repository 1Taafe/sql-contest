package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const (
	RoleParticipant = "participant"
	RoleObserver    = "observer"
	RoleAdmin       = "admin"

	sessionCookie = "sid"
	bcryptCost    = 10
)

type User struct {
	ID            int64     `json:"id"`
	Email         string    `json:"email"`
	Role          string    `json:"role"`
	LastName      string    `json:"lastName"`
	FirstName     string    `json:"firstName"`
	MiddleName    string    `json:"middleName"`
	Course        *int      `json:"course"`
	Group         string    `json:"group"`
	IsActive      bool      `json:"isActive"`
	EmailVerified bool      `json:"emailVerified"`
	GoogleLinked  bool      `json:"googleLinked"`
	HasPassword   bool      `json:"hasPassword"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (u *User) IsStaff() bool { return u != nil && (u.Role == RoleAdmin || u.Role == RoleObserver) }

const userColumns = `u.id, COALESCE(u.email, ''), u.role, u.last_name, u.first_name, u.middle_name, u.course, u.study_group,
	u.is_active, u.email_verified_at IS NOT NULL, u.google_id IS NOT NULL, u.password_hash IS NOT NULL, u.created_at`

func scanUser(row pgx.Row, extra ...any) (*User, error) {
	u := &User{}
	dest := append([]any{&u.ID, &u.Email, &u.Role, &u.LastName, &u.FirstName, &u.MiddleName, &u.Course, &u.Group,
		&u.IsActive, &u.EmailVerified, &u.GoogleLinked, &u.HasPassword, &u.CreatedAt}, extra...)
	return u, row.Scan(dest...)
}

// --- sessions ---

// sessionCache spares a database query on most requests.
type sessionCache struct {
	mu sync.RWMutex
	m  map[[32]byte]cachedSession
}

type cachedSession struct {
	user  *User
	until time.Time
}

const sessionCacheTTL = 30 * time.Second

func (c *sessionCache) get(k [32]byte) *User {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if e, ok := c.m[k]; ok && time.Now().Before(e.until) {
		return e.user
	}
	return nil
}

func (c *sessionCache) put(k [32]byte, u *User) {
	c.mu.Lock()
	c.m[k] = cachedSession{user: u, until: time.Now().Add(sessionCacheTTL)}
	c.mu.Unlock()
}

func (c *sessionCache) drop(k [32]byte) {
	c.mu.Lock()
	delete(c.m, k)
	c.mu.Unlock()
}

func (c *sessionCache) clear() {
	c.mu.Lock()
	clear(c.m)
	c.mu.Unlock()
}

func (c *sessionCache) sweep() {
	now := time.Now()
	c.mu.Lock()
	for k, e := range c.m {
		if now.After(e.until) {
			delete(c.m, k)
		}
	}
	c.mu.Unlock()
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) currentUser(r *http.Request) *User {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	key := sha256.Sum256([]byte(c.Value))
	if u := s.sessions.get(key); u != nil {
		return u
	}
	u, err := scanUser(s.db.QueryRow(r.Context(),
		`SELECT `+userColumns+` FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > now() AND u.is_active`, key[:]))
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && r.Context().Err() == nil {
			slog.Error("session lookup failed", "err", err)
		}
		return nil
	}
	s.sessions.put(key, u)
	return u
}

func (s *Server) startSession(ctx context.Context, w http.ResponseWriter, userID int64) error {
	token := randomToken()
	key := sha256.Sum256([]byte(token))
	if _, err := s.db.Exec(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)",
		key[:], userID, time.Now().Add(s.cfg.SessionTTL)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(s.cfg.SessionTTL.Seconds()),
	})
	return nil
}

// --- passwords ---

// bcrypt is deliberately CPU-heavy: bound its concurrency so that a burst of
// logins at the start of a contest cannot starve the rest of the server.
func (s *Server) hashPassword(password string) (string, error) {
	s.bcryptSem <- struct{}{}
	defer func() { <-s.bcryptSem }()
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(h), err
}

func (s *Server) checkPassword(hash, password string) bool {
	s.bcryptSem <- struct{}{}
	defer func() { <-s.bcryptSem }()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= 8 && len(password) <= 72
}

// newRandomPassword returns a 12-character password without characters that
// are easy to confuse when it is read aloud or copied by hand.
func newRandomPassword() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	out := make([]byte, 12)
	limit := big.NewInt(int64(len(alphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			panic(err)
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u *User) {
	var q struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	if !s.limiter.allow("change-password:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if !validPassword(q.NewPassword) {
		fail(w, http.StatusBadRequest, "weak_password")
		return
	}
	ctx := r.Context()
	var hash string
	err := s.db.QueryRow(ctx, "SELECT COALESCE(password_hash, '') FROM users WHERE id = $1 AND is_active", u.ID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if hash != "" && !s.checkPassword(hash, q.OldPassword) {
		fail(w, http.StatusBadRequest, "invalid_old_password")
		return
	}
	newHash, err := s.hashPassword(q.NewPassword)
	if err != nil {
		internal(w, r, err)
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $2 WHERE id = $1", u.ID, newHash); err != nil {
		internal(w, r, err)
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		key := sha256.Sum256([]byte(c.Value))
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2", u.ID, key[:]); err != nil {
			internal(w, r, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.sessions.clear()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- registration and login ---

type registerReq struct {
	Code       string `json:"code"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	LastName   string `json:"lastName"`
	FirstName  string `json:"firstName"`
	MiddleName string `json:"middleName"`
	Course     *int   `json:"course"`
	Group      string `json:"group"`
}

func normalizeEmail(v string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(v))
	at := strings.IndexByte(email, '@')
	if len(email) > 254 || at < 1 || !strings.Contains(email[at+1:], ".") || strings.ContainsAny(email, " \t\r\n<>") {
		return email, false
	}
	return email, true
}

func (q *registerReq) normalize() string {
	var ok bool
	if q.Email, ok = normalizeEmail(q.Email); !ok {
		return "invalid_email"
	}
	q.LastName, q.FirstName, q.MiddleName = strings.TrimSpace(q.LastName), strings.TrimSpace(q.FirstName), strings.TrimSpace(q.MiddleName)
	q.Group = strings.TrimSpace(q.Group)
	switch {
	case !validPassword(q.Password):
		return "weak_password"
	case q.LastName == "" || q.FirstName == "" || len(q.LastName) > 100 || len(q.FirstName) > 100 || len(q.MiddleName) > 100:
		return "invalid_name"
	}
	return ""
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// registrationError tells whether a new participant account with this e-mail
// may be created under the configured registration policy.
func (s *Server) registrationError(email string) string {
	switch s.cfg.RegistrationMode {
	case "open":
		return ""
	case "domain":
		at := strings.LastIndexByte(email, '@')
		if at < 0 {
			return "email_domain_not_allowed"
		}
		domain := strings.ToLower(email[at+1:])
		for _, allowed := range s.cfg.RegistrationDomains {
			if domain == allowed {
				return ""
			}
		}
		return "email_domain_not_allowed"
	case "invite":
		return "registration_closed"
	default:
		// Fail closed if a Server is built without a validated config.
		return "registration_closed"
	}
}

func validCourse(c *int) bool  { return c != nil && *c >= 1 && *c <= 6 }
func validGroup(g string) bool { return g != "" && len(g) <= 50 }

// afterRegister either asks the user to confirm the e-mail or signs them in.
func (s *Server) afterRegister(w http.ResponseWriter, r *http.Request, userID int64, email string) {
	if s.cfg.EmailVerification {
		if err := s.sendVerification(r.Context(), userID, email); err != nil {
			slog.Error("send verification email failed", "err", err)
			fail(w, http.StatusBadGateway, "email_send_failed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"verificationRequired": true})
		return
	}
	if err := s.startSession(r.Context(), w, userID); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"verificationRequired": false})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request, _ *User) {
	var q registerReq
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	ip := s.clientIP(r)
	// Keep a burst of registrations from occupying the bcrypt workers; the
	// window is wide enough for a class behind one NAT address.
	if ok, wait := s.authWindows.allow("register:"+ip, 100, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	if code := q.normalize(); code != "" {
		fail(w, http.StatusBadRequest, code)
		return
	}
	if code := s.registrationError(q.Email); code != "" {
		fail(w, http.StatusForbidden, code)
		return
	}
	if !validCourse(q.Course) {
		fail(w, http.StatusBadRequest, "invalid_course")
		return
	}
	if !validGroup(q.Group) {
		fail(w, http.StatusBadRequest, "invalid_group")
		return
	}
	hash, err := s.hashPassword(q.Password)
	if err != nil {
		internal(w, r, err)
		return
	}
	var id int64
	err = s.db.QueryRow(r.Context(),
		`INSERT INTO users (email, password_hash, role, last_name, first_name, middle_name, course, study_group)
		 VALUES ($1, $2, 'participant', $3, $4, $5, $6, $7) RETURNING id`,
		q.Email, hash, q.LastName, q.FirstName, q.MiddleName, q.Course, q.Group).Scan(&id)
	if isUniqueViolation(err) {
		fail(w, http.StatusConflict, "email_taken")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	s.afterRegister(w, r, id, q.Email)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct{ Email, Password string }
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	email, ok := normalizeEmail(q.Email)
	if !ok || len(q.Password) > 1024 {
		fail(w, http.StatusUnauthorized, "invalid_credentials")
		return
	}
	ip := s.clientIP(r)
	acctKey, ipKey := "account:"+email, "ip:"+ip
	// Five wrong passwords lock the account with exponential backoff; many
	// wrong attempts from one address lock the address separately.
	if wait := s.loginFails.blocked(acctKey); wait > 0 {
		failTooMany(w, wait)
		return
	}
	if wait := s.loginFails.blocked(ipKey); wait > 0 {
		failTooMany(w, wait)
		return
	}
	if !s.limiter.allow("login:"+email, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var hash string
	// Accounts created via Google have no password: an empty hash never matches.
	u, err := scanUser(s.db.QueryRow(r.Context(), `SELECT `+userColumns+`, COALESCE(u.password_hash, '') FROM users u WHERE u.email = $1`, email), &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		internal(w, r, err)
		return
	}
	if err != nil {
		// Spend the same time as for an existing account.
		s.checkPassword("$2a$10$CwTycUXWue0Thq9StjUM0uJ8v6vKX1vVbqfE0bG0x9iGO1T7.2K6e", q.Password)
		s.recordLoginFailure(acctKey, ipKey)
		fail(w, http.StatusUnauthorized, "invalid_credentials")
		return
	}
	switch {
	case !s.checkPassword(hash, q.Password):
		s.recordLoginFailure(acctKey, ipKey)
		fail(w, http.StatusUnauthorized, "invalid_credentials")
	case !u.IsActive:
		fail(w, http.StatusForbidden, "account_blocked")
	case s.cfg.EmailVerification && !u.EmailVerified:
		fail(w, http.StatusForbidden, "email_not_verified")
	default:
		s.loginFails.reset(acctKey)
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			internal(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, u)
	}
}

func (s *Server) recordLoginFailure(acctKey, ipKey string) {
	s.loginFails.fail(acctKey, 5, 30*time.Second, 15*time.Minute)
	s.loginFails.fail(ipKey, 60, time.Minute, time.Hour)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, _ *User) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		key := sha256.Sum256([]byte(c.Value))
		s.sessions.drop(key)
		if _, err := s.db.Exec(r.Context(), "DELETE FROM sessions WHERE token_hash = $1", key[:]); err != nil {
			internal(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", HttpOnly: true, Secure: s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *User) {
	lim := s.curLimits()
	_, passkeysErr := s.ensureWebAuthn()
	passkeysEnabled := passkeysErr == nil
	passkeyPrompt := false
	if u != nil && passkeysEnabled {
		prompt, err := s.passkeyPromptFor(r.Context(), u.ID)
		if err == nil {
			passkeyPrompt = prompt
		} else if !errors.Is(err, pgx.ErrNoRows) {
			slog.Warn("passkey prompt lookup failed", "user", u.ID, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": u, "dbms": s.sb.Names(), "googleEnabled": s.googleEnabled(), "mailEnabled": s.cfg.SMTPHost != "", "now": time.Now(),
		"registrationMode": s.cfg.RegistrationMode, "registrationDomains": s.cfg.RegistrationDomains,
		"passkeysEnabled": passkeysEnabled, "passkeyPrompt": passkeyPrompt,
		// The interface pauses the run and submit buttons for as long as the server would refuse them.
		"runIntervalMs": lim.RunIntervalMs, "submitIntervalMs": lim.SubmitIntervalMs,
	})
}

// --- e-mail confirmation (off unless EMAIL_VERIFICATION=true) ---

func (s *Server) sendVerification(ctx context.Context, userID int64, email string) error {
	if _, err := s.db.Exec(ctx,
		"DELETE FROM email_tokens WHERE user_id = $1 AND purpose = 'verify' AND used_at IS NULL", userID); err != nil {
		return err
	}
	token := randomToken()
	key := sha256.Sum256([]byte(token))
	if _, err := s.db.Exec(ctx, `INSERT INTO email_tokens (token_hash, user_id, purpose, expires_at) VALUES ($1, $2, 'verify', now() + interval '2 days')`,
		key[:], userID); err != nil {
		return err
	}
	link := strings.TrimRight(s.cfg.PublicURL, "/") + "/verify?token=" + token
	body := "Здравствуйте!\n\n" +
		"Для подтверждения адреса электронной почты перейдите по ссылке:\n" + link + "\n\n" +
		"Ссылка действует 2 дня. Если вы не регистрировались на сайте, просто проигнорируйте это письмо."
	return s.mailer.Send(ctx, email, "Подтверждение адреса электронной почты", body)
}

func (s *Server) handleResendVerification(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct{ Email string }
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	email, ok := normalizeEmail(q.Email)
	if !ok {
		fail(w, http.StatusBadRequest, "invalid_email")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("verify-resend:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("verify-resend:"+ip, 20, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	// The same cooldown protects one address across verification resent and
	// password-reset requests, so alternating endpoints cannot spam it.
	if !s.limiter.allow("mail:"+email, 2*time.Minute) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var userID int64
	err := s.db.QueryRow(r.Context(),
		`SELECT id FROM users WHERE email = $1 AND is_active AND email_verified_at IS NULL`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if err := s.sendVerification(r.Context(), userID, email); err != nil {
		slog.Error("resend verification email failed", "err", err)
		fail(w, http.StatusBadGateway, "email_send_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) sendPasswordReset(ctx context.Context, userID int64, email string) error {
	if _, err := s.db.Exec(ctx,
		"DELETE FROM email_tokens WHERE user_id = $1 AND purpose = 'reset' AND used_at IS NULL", userID); err != nil {
		return err
	}
	token := randomToken()
	key := sha256.Sum256([]byte(token))
	if _, err := s.db.Exec(ctx, `INSERT INTO email_tokens (token_hash, user_id, purpose, expires_at) VALUES ($1, $2, 'reset', now() + interval '1 hour')`,
		key[:], userID); err != nil {
		return err
	}
	link := strings.TrimRight(s.cfg.PublicURL, "/") + "/reset-password?token=" + token
	body := "Здравствуйте!\n\n" +
		"Для смены пароля перейдите по ссылке:\n" + link + "\n\n" +
		"Ссылка действует 1 час. Если вы не запрашивали сброс пароля, просто проигнорируйте это письмо."
	return s.mailer.Send(ctx, email, "Сброс пароля", body)
}

func (s *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct{ Email string }
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	email, ok := normalizeEmail(q.Email)
	if !ok {
		fail(w, http.StatusBadRequest, "invalid_email")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("forgot-password:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("forgot-password:"+ip, 20, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	// Keep the response identical for existing and unknown addresses; a repeat
	// request for the same address within the cooldown is accepted but not sent.
	if !s.limiter.allow("mail:"+email, 2*time.Minute) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	var userID int64
	err := s.db.QueryRow(r.Context(),
		"SELECT id FROM users WHERE email = $1 AND is_active", email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if err := s.sendPasswordReset(r.Context(), userID, email); err != nil {
		slog.Error("send password reset email failed", "err", err)
		fail(w, http.StatusBadGateway, "email_send_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePasswordReset(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		Token       string `json:"token"`
		NewPassword string `json:"newPassword"`
	}
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	if q.Token == "" {
		fail(w, http.StatusBadRequest, "invalid_token")
		return
	}
	if !validPassword(q.NewPassword) {
		fail(w, http.StatusBadRequest, "weak_password")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("password-reset:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("password-reset:"+ip, 30, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	key := sha256.Sum256([]byte(q.Token))
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var userID int64
	var email string
	err = tx.QueryRow(ctx,
		`SELECT t.user_id, COALESCE(u.email, '')
		 FROM email_tokens t JOIN users u ON u.id = t.user_id
		 WHERE t.token_hash = $1 AND t.purpose = 'reset' AND t.used_at IS NULL
		   AND t.expires_at > now() AND u.is_active
		 FOR UPDATE OF t`, key[:]).Scan(&userID, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusBadRequest, "invalid_token")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	newHash, err := s.hashPassword(q.NewPassword)
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET password_hash = $2, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1`,
		userID, newHash); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx,
		"UPDATE email_tokens SET used_at = now() WHERE user_id = $1 AND purpose = 'reset' AND used_at IS NULL", userID); err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", userID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	s.sessions.clear()
	if email != "" {
		s.loginFails.reset("account:" + email)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleVerifyEmail(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct{ Token string }
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	key := sha256.Sum256([]byte(q.Token))
	var userID int64
	err := s.db.QueryRow(r.Context(),
		`WITH t AS (UPDATE email_tokens SET used_at = now()
		            WHERE token_hash = $1 AND purpose = 'verify' AND used_at IS NULL AND expires_at > now() RETURNING user_id),
		      u AS (UPDATE users SET email_verified_at = COALESCE(email_verified_at, now())
		            FROM t WHERE users.id = t.user_id AND users.is_active RETURNING users.id)
		 SELECT id FROM u`, key[:]).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusBadRequest, "invalid_token")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	// Following the link proves control of the address, so sign the account in
	// right away instead of asking for the password again.
	if err := s.startSession(r.Context(), w, userID); err != nil {
		internal(w, r, err)
		return
	}
	s.sessions.clear()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- invite codes for administrators and observers ---

func newInviteCode() string {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	c := base32.StdEncoding.EncodeToString(b) // 16 characters
	return c[0:4] + "-" + c[4:8] + "-" + c[8:12] + "-" + c[12:16]
}

func normalizeCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// ensureAdminInvite prints an administrator invite code to the log while the
// system has no administrator.
func (s *Server) ensureAdminInvite(ctx context.Context) error {
	var admins int
	if err := s.db.QueryRow(ctx, "SELECT count(*) FROM users WHERE role = 'admin'").Scan(&admins); err != nil {
		return err
	}
	if admins > 0 {
		return nil
	}
	var code string
	err := s.db.QueryRow(ctx, "SELECT code FROM invites WHERE role = 'admin' AND used_at IS NULL AND created_by IS NULL ORDER BY id LIMIT 1").Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		code = newInviteCode()
		_, err = s.db.Exec(ctx, "INSERT INTO invites (code, role) VALUES ($1, 'admin')", code)
	}
	if err != nil {
		return err
	}
	line := strings.Repeat("=", 64)
	slog.Info(fmt.Sprintf("\n%s\n  В системе нет администратора.\n  Пригласительный код администратора: %s\n  Введите его на странице %s/invite\n%s",
		line, code, strings.TrimRight(s.cfg.PublicURL, "/"), line))
	return nil
}

func (s *Server) handleInviteCheck(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct{ Code string }
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("invite:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("invite-check:"+ip, 120, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	var role string
	err := s.db.QueryRow(r.Context(), "SELECT role FROM invites WHERE code = $1 AND used_at IS NULL", normalizeCode(q.Code)).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "invalid_invite")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"role": role})
}

func (s *Server) handleInviteRegister(w http.ResponseWriter, r *http.Request, _ *User) {
	var q registerReq
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	if code := q.normalize(); code != "" {
		fail(w, http.StatusBadRequest, code)
		return
	}
	ip := s.clientIP(r)
	if ok, wait := s.authWindows.allow("invite-register:"+ip, 100, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	if !s.limiter.allow("invite-register:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		internal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	var inviteID int64
	var role string
	err = tx.QueryRow(r.Context(), "SELECT id, role FROM invites WHERE code = $1 AND used_at IS NULL FOR UPDATE", normalizeCode(q.Code)).Scan(&inviteID, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "invalid_invite")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	var course *int
	var group string
	if role == RoleParticipant {
		if !validCourse(q.Course) {
			fail(w, http.StatusBadRequest, "invalid_course")
			return
		}
		if !validGroup(q.Group) {
			fail(w, http.StatusBadRequest, "invalid_group")
			return
		}
		course, group = q.Course, q.Group
	}
	hash, err := s.hashPassword(q.Password)
	if err != nil {
		internal(w, r, err)
		return
	}
	var id int64
	err = tx.QueryRow(r.Context(),
		`INSERT INTO users (email, password_hash, role, last_name, first_name, middle_name, course, study_group)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		q.Email, hash, role, q.LastName, q.FirstName, q.MiddleName, course, group).Scan(&id)
	if isUniqueViolation(err) {
		fail(w, http.StatusConflict, "email_taken")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(r.Context(), "UPDATE invites SET used_by = $1, used_at = now() WHERE id = $2", id, inviteID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		internal(w, r, err)
		return
	}
	slog.Info("account created by invite", "role", role, "email", q.Email)
	s.afterRegister(w, r, id, q.Email)
}
