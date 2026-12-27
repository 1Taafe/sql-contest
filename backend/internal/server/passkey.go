package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const (
	passkeyCeremonyTTL        = 5 * time.Minute
	passkeyMaxPerUser         = 10
	passkeyMaxResponseBytes   = 64 << 10
	passkeyMaxPendingCeremony = 4096
)

type passkeyCeremony struct {
	kind    string
	userID  int64
	session webauthn.SessionData
	expires time.Time
}

func boolPtr(v bool) *bool { return &v }

// ensureWebAuthn builds the relying party configuration from PUBLIC_URL:
// the RP ID is its hostname and the only accepted origin is its origin.
func (s *Server) ensureWebAuthn() (*webauthn.WebAuthn, error) {
	s.webAuthnOnce.Do(func() {
		publicURL := "http://localhost:8080"
		if s.cfg != nil && strings.TrimSpace(s.cfg.PublicURL) != "" {
			publicURL = strings.TrimSpace(s.cfg.PublicURL)
		}
		u, err := url.Parse(publicURL)
		if err != nil || u.Scheme == "" || u.Host == "" || u.Hostname() == "" {
			s.webAuthnErr = fmt.Errorf("invalid PUBLIC_URL for WebAuthn: %q", publicURL)
			return
		}
		origin := u.Scheme + "://" + u.Host
		s.webAuthn, s.webAuthnErr = webauthn.New(&webauthn.Config{
			RPDisplayName:         "SQL-олимпиады",
			RPID:                  u.Hostname(),
			RPOrigins:             []string{origin},
			AttestationPreference: protocol.PreferNoAttestation,
			AuthenticatorSelection: protocol.AuthenticatorSelection{
				ResidentKey:        protocol.ResidentKeyRequirementRequired,
				RequireResidentKey: boolPtr(true),
				UserVerification:   protocol.VerificationRequired,
			},
		})
	})
	return s.webAuthn, s.webAuthnErr
}

type passkeyUser struct {
	user   *User
	handle []byte
	creds  []webauthn.Credential
}

func (p *passkeyUser) WebAuthnID() []byte                         { return p.handle }
func (p *passkeyUser) WebAuthnName() string                       { return passkeyName(p.user) }
func (p *passkeyUser) WebAuthnDisplayName() string                { return passkeyDisplayName(p.user) }
func (p *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return p.creds }

func passkeyName(u *User) string {
	if u.Email != "" {
		return u.Email
	}
	return fmt.Sprintf("user-%d", u.ID)
}

func passkeyDisplayName(u *User) string {
	if name := strings.TrimSpace(strings.Join([]string{u.LastName, u.FirstName, u.MiddleName}, " ")); name != "" {
		return name
	}
	if u.Email != "" {
		return u.Email
	}
	return fmt.Sprintf("Пользователь %d", u.ID)
}

func (s *Server) ensurePasskeyHandle(ctx context.Context, u *User) ([]byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	var handle []byte
	err := s.db.QueryRow(ctx,
		`UPDATE users SET passkey_user_handle = COALESCE(passkey_user_handle, $2)
		 WHERE id = $1 AND is_active RETURNING passkey_user_handle`, u.ID, raw).Scan(&handle)
	return handle, err
}

func (s *Server) loadPasskeyCredentials(ctx context.Context, userID int64) ([]webauthn.Credential, error) {
	rows, err := s.db.Query(ctx, `SELECT credential FROM passkeys WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	creds := []webauthn.Credential{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var cred webauthn.Credential
		if err := json.Unmarshal(raw, &cred); err != nil {
			return nil, err
		}
		creds = append(creds, cred)
	}
	return creds, rows.Err()
}

func (s *Server) loadPasskeyUserFields(ctx context.Context, userID int64, handle []byte) (*passkeyUser, error) {
	u, err := scanUser(s.db.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users u WHERE u.id = $1 AND u.is_active`, userID))
	if err != nil {
		return nil, err
	}
	creds, err := s.loadPasskeyCredentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &passkeyUser{user: u, handle: handle, creds: creds}, nil
}

func (s *Server) loadPasskeyUser(ctx context.Context, u *User) (*passkeyUser, error) {
	var handle []byte
	if err := s.db.QueryRow(ctx, `SELECT passkey_user_handle FROM users WHERE id = $1 AND is_active`, u.ID).Scan(&handle); err != nil {
		return nil, err
	}
	if len(handle) == 0 {
		return nil, errors.New("passkey user handle missing")
	}
	creds, err := s.loadPasskeyCredentials(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return &passkeyUser{user: u, handle: handle, creds: creds}, nil
}

func (s *Server) loadPasskeyUserByCredential(ctx context.Context, rawID, userHandle []byte) (*passkeyUser, error) {
	var userID int64
	var handle []byte
	err := s.db.QueryRow(ctx,
		`SELECT u.id, u.passkey_user_handle
		 FROM passkeys p JOIN users u ON u.id = p.user_id
		 WHERE p.credential_id = $1 AND u.is_active`, rawID).Scan(&userID, &handle)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("passkey credential not found")
	}
	if err != nil {
		return nil, err
	}
	if len(handle) == 0 || !bytes.Equal(handle, userHandle) {
		return nil, errors.New("passkey user handle mismatch")
	}
	return s.loadPasskeyUserFields(ctx, userID, handle)
}

func (s *Server) storePasskeyCeremony(kind string, userID int64, session webauthn.SessionData) string {
	token := randomToken()
	now := time.Now()
	session.Expires = now.Add(passkeyCeremonyTTL)
	s.passkeyMu.Lock()
	defer s.passkeyMu.Unlock()
	if s.passkeyCeremonies == nil {
		s.passkeyCeremonies = map[string]passkeyCeremony{}
	}
	for key, c := range s.passkeyCeremonies {
		if now.After(c.expires) {
			delete(s.passkeyCeremonies, key)
		}
	}
	if len(s.passkeyCeremonies) >= passkeyMaxPendingCeremony {
		// Keep memory bounded even under a distributed challenge flood.
		s.passkeyCeremonies = map[string]passkeyCeremony{}
	}
	s.passkeyCeremonies[token] = passkeyCeremony{kind: kind, userID: userID, session: session, expires: now.Add(passkeyCeremonyTTL)}
	return token
}

func (s *Server) consumePasskeyCeremony(token, kind string, userID int64) (webauthn.SessionData, bool) {
	if token == "" {
		return webauthn.SessionData{}, false
	}
	s.passkeyMu.Lock()
	defer s.passkeyMu.Unlock()
	c, ok := s.passkeyCeremonies[token]
	if !ok {
		return webauthn.SessionData{}, false
	}
	delete(s.passkeyCeremonies, token)
	if time.Now().After(c.expires) || c.kind != kind || c.userID != userID {
		return webauthn.SessionData{}, false
	}
	return c.session, true
}

func (s *Server) requireWebAuthn(w http.ResponseWriter) (*webauthn.WebAuthn, bool) {
	wa, err := s.ensureWebAuthn()
	if err != nil {
		slog.Warn("WebAuthn unavailable", "err", err)
		fail(w, http.StatusServiceUnavailable, "passkeys_unavailable")
		return nil, false
	}
	return wa, true
}

// passkeyPromptFor reports whether a new account should be offered to create
// its first passkey: it has no credentials and has not answered the offer yet.
func (s *Server) passkeyPromptFor(ctx context.Context, userID int64) (bool, error) {
	var prompted bool
	var count int
	err := s.db.QueryRow(ctx,
		`SELECT passkey_prompted, (SELECT count(*) FROM passkeys p WHERE p.user_id = users.id)
		 FROM users WHERE id = $1`, userID).Scan(&prompted, &count)
	if err != nil {
		return false, err
	}
	return !prompted && count == 0, nil
}

// --- registration (existing signed-in users) ---

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request, u *User) {
	wa, ok := s.requireWebAuthn(w)
	if !ok {
		return
	}
	if !s.limiter.allow("passkey-register-begin:"+itoa(u.ID), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	ctx := r.Context()
	var count int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM passkeys WHERE user_id = $1`, u.ID).Scan(&count); err != nil {
		internal(w, r, err)
		return
	}
	if count >= passkeyMaxPerUser {
		fail(w, http.StatusConflict, "passkey_limit")
		return
	}
	handle, err := s.ensurePasskeyHandle(ctx, u)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	creds, err := s.loadPasskeyCredentials(ctx, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	pu := &passkeyUser{user: u, handle: handle, creds: creds}
	opts := []webauthn.RegistrationOption{webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired)}
	if len(creds) > 0 {
		opts = append(opts, webauthn.WithExclusions(webauthn.Credentials(creds).CredentialDescriptors()))
	}
	creation, session, err := wa.BeginRegistration(pu, opts...)
	if err != nil {
		slog.Warn("passkey registration begin failed", "user", u.ID, "err", err)
		fail(w, http.StatusBadRequest, "passkey_registration_failed")
		return
	}
	token := s.storePasskeyCeremony("register", u.ID, *session)
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": token, "options": creation})
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request, u *User) {
	wa, ok := s.requireWebAuthn(w)
	if !ok {
		return
	}
	ceremony := r.URL.Query().Get("ceremony")
	session, ok := s.consumePasskeyCeremony(ceremony, "register", u.ID)
	if !ok {
		fail(w, http.StatusBadRequest, "passkey_ceremony_invalid")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, passkeyMaxResponseBytes)
	ctx := r.Context()
	pu, err := s.loadPasskeyUser(ctx, u)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	cred, err := wa.FinishRegistration(pu, session, r)
	if err != nil {
		slog.Info("passkey registration rejected", "user", u.ID, "err", err)
		fail(w, http.StatusBadRequest, "passkey_registration_failed")
		return
	}
	if len(cred.ID) == 0 {
		fail(w, http.StatusBadRequest, "passkey_registration_failed")
		return
	}
	raw, err := json.Marshal(cred)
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
	_, err = tx.Exec(ctx,
		`INSERT INTO passkeys (user_id, credential_id, credential, name) VALUES ($1, $2, $3::jsonb, '')`,
		u.ID, cred.ID, string(raw))
	if isUniqueViolation(err) {
		fail(w, http.StatusConflict, "passkey_exists")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET passkey_prompted = TRUE WHERE id = $1`, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- discoverable passkey login ---

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request, _ *User) {
	wa, ok := s.requireWebAuthn(w)
	if !ok {
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("passkey-login-begin:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	assertion, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		slog.Warn("passkey login begin failed", "err", err)
		fail(w, http.StatusBadRequest, "passkey_login_failed")
		return
	}
	token := s.storePasskeyCeremony("login", 0, *session)
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": token, "options": assertion})
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request, _ *User) {
	wa, ok := s.requireWebAuthn(w)
	if !ok {
		return
	}
	ceremony := r.URL.Query().Get("ceremony")
	session, ok := s.consumePasskeyCeremony(ceremony, "login", 0)
	if !ok {
		fail(w, http.StatusBadRequest, "passkey_ceremony_invalid")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("passkey-login-finish:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, passkeyMaxResponseBytes)
	ctx := r.Context()
	pu, cred, err := wa.FinishPasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		return s.loadPasskeyUserByCredential(ctx, rawID, userHandle)
	}, session, r)
	if err != nil {
		slog.Info("passkey login rejected", "ip", ip, "err", err)
		fail(w, http.StatusUnauthorized, "passkey_invalid")
		return
	}
	user, ok := pu.(*passkeyUser)
	if !ok || user.user == nil || !user.user.IsActive {
		fail(w, http.StatusForbidden, "account_blocked")
		return
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		internal(w, r, err)
		return
	}
	tag, err := s.db.Exec(ctx,
		`UPDATE passkeys SET credential = $2::jsonb, last_used_at = now()
		 WHERE credential_id = $1 AND user_id = $3`, cred.ID, string(raw), user.user.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusUnauthorized, "passkey_invalid")
		return
	}
	if err := s.startSession(ctx, w, user.user.ID); err != nil {
		internal(w, r, err)
		return
	}
	if user.user.Email != "" {
		s.loginFails.reset("account:" + strings.ToLower(user.user.Email))
	}
	writeJSON(w, http.StatusOK, user.user)
}

// --- passkey management ---

type passkeyDTO struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

func (s *Server) handlePasskeysList(w http.ResponseWriter, r *http.Request, u *User) {
	rows, err := s.db.Query(r.Context(),
		`SELECT id, name, created_at, last_used_at FROM passkeys WHERE user_id = $1 ORDER BY id DESC`, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []passkeyDTO{}
	for rows.Next() {
		var p passkeyDTO
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt); err != nil {
			internal(w, r, err)
			return
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": list})
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id := pathID(r, "id")
	tag, err := s.db.Exec(r.Context(), `DELETE FROM passkeys WHERE id = $1 AND user_id = $2`, id, u.ID)
	if err != nil {
		internal(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePasskeyPrompted(w http.ResponseWriter, r *http.Request, u *User) {
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET passkey_prompted = TRUE WHERE id = $1`, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
