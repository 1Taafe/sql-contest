package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sign-in with Google: the OAuth 2.0 authorization-code flow with the state
// parameter against forgery. Participants can register and sign in directly;
// staff accounts (administrators and observers) can be created by an invite
// through Google, linked to Google while signed in, or have Google linked by
// an administrator (including accounts without e-mail). A Google identity is
// also linked to an existing account with the same verified e-mail.

const (
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token"
	googleUserURL  = "https://openidconnect.googleapis.com/v1/userinfo"

	oauthStateCookie = "oauth_state"
	oauthStateTTL    = 10 * time.Minute
)

// googleFlow tells the callback what the OAuth round-trip was started for.
// It is stored in a signed HttpOnly cookie together with the random state.
type googleFlow struct {
	State   string `json:"state"`
	Mode    string `json:"mode,omitempty"` // login (default), invite, link, link_user
	Invite  string `json:"invite,omitempty"`
	UserID  int64  `json:"userId,omitempty"`  // target of link_user
	ActorID int64  `json:"actorId,omitempty"` // who started a link flow
}

func (s *Server) googleEnabled() bool {
	return s.cfg.GoogleClientID != "" && s.cfg.GoogleClientSecret != ""
}

func (s *Server) encodeGoogleFlow(flow googleFlow) string {
	raw, _ := json.Marshal(flow)
	mac := hmac.New(sha256.New, []byte(s.cfg.GoogleClientSecret))
	mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) startGoogleFlow(w http.ResponseWriter, r *http.Request, flow googleFlow) {
	flow.State = randomToken()
	http.SetCookie(w, &http.Cookie{
		Name: oauthStateCookie, Value: s.encodeGoogleFlow(flow), Path: "/api/auth/google",
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(oauthStateTTL.Seconds()),
	})
	q := url.Values{
		"client_id":     {s.cfg.GoogleClientID},
		"redirect_uri":  {s.googleRedirectURI()},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {flow.State},
		"prompt":        {"select_account"},
	}
	http.Redirect(w, r, googleAuthURL+"?"+q.Encode(), http.StatusFound)
}

func (s *Server) readGoogleFlow(r *http.Request) (*googleFlow, bool) {
	c, err := r.Cookie(oauthStateCookie)
	if err != nil || c.Value == "" {
		return nil, false
	}
	encodedRaw, encodedMAC, ok := strings.Cut(c.Value, ".")
	if !ok {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encodedRaw)
	if err != nil {
		return nil, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(encodedMAC)
	if err != nil {
		return nil, false
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.GoogleClientSecret))
	mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, false
	}
	var flow googleFlow
	if json.Unmarshal(raw, &flow) != nil || flow.State == "" {
		return nil, false
	}
	return &flow, true
}

func (s *Server) clearGoogleFlow(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: oauthStateCookie, Path: "/api/auth/google", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) beginGoogle(w http.ResponseWriter, r *http.Request, flow googleFlow) bool {
	if !s.googleEnabled() {
		fail(w, http.StatusBadRequest, "google_disabled")
		return false
	}
	if !s.limiter.allow("google-start:"+s.clientIP(r), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return false
	}
	s.startGoogleFlow(w, r, flow)
	return true
}

func (s *Server) googleRedirectURI() string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/api/auth/google/callback"
}

func (s *Server) googleAppURL(path string) string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + path
}

// googleErrorAt sends the browser back to the page with a code to show.
func (s *Server) googleErrorAt(w http.ResponseWriter, r *http.Request, path, code string) {
	s.clearGoogleFlow(w)
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	http.Redirect(w, r, s.googleAppURL(path+sep+"googleError="+url.QueryEscape(code)), http.StatusFound)
}

func (s *Server) googleError(w http.ResponseWriter, r *http.Request, code string) {
	s.googleErrorAt(w, r, "/login", code)
}

func (s *Server) googleFlowErrorPath(flow *googleFlow) string {
	if flow == nil {
		return "/login"
	}
	switch flow.Mode {
	case "invite":
		return "/invite"
	case "link":
		return "/"
	case "link_user":
		return "/admin/users"
	default:
		return "/login"
	}
}

func (s *Server) googleFlowError(w http.ResponseWriter, r *http.Request, flow *googleFlow, code string) {
	s.googleErrorAt(w, r, s.googleFlowErrorPath(flow), code)
}

func (s *Server) internalGoogleFlow(w http.ResponseWriter, r *http.Request, flow *googleFlow, err error) {
	slog.Error("google sign-in failed", "err", err)
	s.googleFlowError(w, r, flow, "google_failed")
}

// handleGoogleStart sends the user to Google's consent screen for sign-in or
// participant registration.
func (s *Server) handleGoogleStart(w http.ResponseWriter, r *http.Request, _ *User) {
	s.beginGoogle(w, r, googleFlow{Mode: "login"})
}

// handleGoogleInviteStart creates an invite account (participant,
// administrator or observer) linked to the chosen Google identity.
func (s *Server) handleGoogleInviteStart(w http.ResponseWriter, r *http.Request, _ *User) {
	code := normalizeCode(r.URL.Query().Get("code"))
	if code == "" {
		fail(w, http.StatusBadRequest, "invalid_invite")
		return
	}
	if !s.googleEnabled() {
		fail(w, http.StatusBadRequest, "google_disabled")
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.allow("google-start:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("google-invite:"+ip, 120, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	var ok bool
	if err := s.db.QueryRow(r.Context(),
		`SELECT EXISTS (SELECT 1 FROM invites WHERE code = $1 AND used_at IS NULL)`, code).Scan(&ok); err != nil {
		internal(w, r, err)
		return
	}
	if !ok {
		fail(w, http.StatusNotFound, "invalid_invite")
		return
	}
	s.startGoogleFlow(w, r, googleFlow{Mode: "invite", Invite: code})
}

// handleGoogleLinkStart lets an administrator or observer link a Google
// account to their own signed-in account.
func (s *Server) handleGoogleLinkStart(w http.ResponseWriter, r *http.Request, u *User) {
	if u == nil || !u.IsStaff() {
		fail(w, http.StatusForbidden, "staff_only")
		return
	}
	if !s.googleEnabled() {
		fail(w, http.StatusBadRequest, "google_disabled")
		return
	}
	if !s.limiter.allow("google-start:"+s.clientIP(r), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var linked bool
	if err := s.db.QueryRow(r.Context(), `SELECT google_id IS NOT NULL FROM users WHERE id = $1`, u.ID).Scan(&linked); err != nil {
		internal(w, r, err)
		return
	}
	if linked {
		fail(w, http.StatusBadRequest, "google_already_linked")
		return
	}
	s.startGoogleFlow(w, r, googleFlow{Mode: "link", ActorID: u.ID})
}

// handleGoogleLinkUserStart lets an administrator link a Google account to a
// staff account that has no e-mail (and no Google identity yet).
func (s *Server) handleGoogleLinkUserStart(w http.ResponseWriter, r *http.Request, u *User) {
	if !s.googleEnabled() {
		fail(w, http.StatusBadRequest, "google_disabled")
		return
	}
	if !s.limiter.allow("google-start:"+s.clientIP(r), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	id := pathID(r, "id")
	var role, email string
	var linked bool
	err := s.db.QueryRow(r.Context(),
		`SELECT role, COALESCE(email, ''), google_id IS NOT NULL FROM users WHERE id = $1`, id).Scan(&role, &email, &linked)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	switch {
	case role != RoleAdmin && role != RoleObserver:
		fail(w, http.StatusBadRequest, "staff_only")
		return
	case email != "":
		fail(w, http.StatusBadRequest, "user_has_email")
		return
	case linked:
		fail(w, http.StatusBadRequest, "google_already_linked")
		return
	}
	s.startGoogleFlow(w, r, googleFlow{Mode: "link_user", UserID: id, ActorID: u.ID})
}

// handleGoogleCallback finishes the flow: verifies the state, exchanges the
// code, finds or creates the account and signs the user in or links Google.
func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request, _ *User) {
	if !s.googleEnabled() {
		s.googleError(w, r, "google_disabled")
		return
	}
	flow, ok := s.readGoogleFlow(r)
	if !s.limiter.allow("google-callback:"+s.clientIP(r), time.Second) {
		s.googleFlowError(w, r, flow, "rate_limited")
		return
	}
	// The state must match the cookie set at the start of the flow.
	if !ok || r.URL.Query().Get("state") != flow.State {
		s.googleFlowError(w, r, flow, "google_state")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		s.googleFlowError(w, r, flow, "google_failed")
		return
	}
	s.clearGoogleFlow(w)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	gu, err := s.googleUserInfo(ctx, code)
	if err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(gu.Email))
	if email == "" || !gu.EmailVerified {
		s.googleFlowError(w, r, flow, "google_email")
		return
	}

	switch flow.Mode {
	case "", "login":
		s.googleSignIn(ctx, w, r, flow, gu, email)
	case "invite":
		s.googleInvite(ctx, w, r, flow, gu, email)
	case "link":
		s.googleLinkSelf(ctx, w, r, flow, gu, email)
	case "link_user":
		s.googleLinkUser(ctx, w, r, flow, gu, email)
	default:
		s.googleFlowError(w, r, flow, "google_failed")
	}
}

// googleUser is the part of Google's userinfo response that is used here.
type googleUser struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	FamilyName    string `json:"family_name"`
	GivenName     string `json:"given_name"`
}

// googleUserInfo exchanges the one-time code and loads the profile.
func (s *Server) googleUserInfo(ctx context.Context, code string) (*googleUser, error) {
	form := url.Values{
		"client_id":     {s.cfg.GoogleClientID},
		"client_secret": {s.cfg.GoogleClientSecret},
		"code":          {code},
		"redirect_uri":  {s.googleRedirectURI()},
		"grant_type":    {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("token endpoint: " + res.Status)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, err
	}
	if tr.AccessToken == "" {
		return nil, errors.New("empty access token")
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, googleUserURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tr.AccessToken)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("userinfo endpoint: " + res.Status)
	}
	var gu googleUser
	if err := json.Unmarshal(body, &gu); err != nil {
		return nil, err
	}
	return &gu, nil
}

func (s *Server) googleFinishSignIn(ctx context.Context, w http.ResponseWriter, r *http.Request, flow *googleFlow, u *User) {
	if !u.IsActive {
		s.googleFlowError(w, r, flow, "account_blocked")
		return
	}
	if err := s.startSession(ctx, w, u.ID); err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	target := "/"
	if u.Role == RoleParticipant && u.Course == nil {
		target = "/google"
	}
	http.Redirect(w, r, s.googleAppURL(target), http.StatusFound)
}

// googleSignIn signs in an existing account (any role) or creates a new
// participant, linking Google to an existing account with the same e-mail.
func (s *Server) googleSignIn(ctx context.Context, w http.ResponseWriter, r *http.Request, flow *googleFlow, gu *googleUser, email string) {
	// 1. An account already linked to this Google identity.
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.google_id = $1`, gu.Sub))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// 2. An existing account with the same e-mail: link Google to it.
		u, err = scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.email = $1`, email))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			s.internalGoogleFlow(w, r, flow, err)
			return
		}
		if err == nil {
			if !u.IsActive {
				s.googleFlowError(w, r, flow, "account_blocked")
				return
			}
			if u.GoogleLinked {
				s.googleFlowError(w, r, flow, "google_already_linked")
				return
			}
			_, err = s.db.Exec(ctx,
				`UPDATE users SET google_id = $1, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $2`, gu.Sub, u.ID)
			if isUniqueViolation(err) { // someone raced us to this Google identity
				s.googleFlowError(w, r, flow, "google_already_linked")
				return
			}
			if err != nil {
				s.internalGoogleFlow(w, r, flow, err)
				return
			}
			s.sessions.clear()
			u.GoogleLinked = true
		} else {
			// 3. A brand-new participant; the profile is completed on the next page.
			if code := s.registrationError(email); code != "" {
				s.googleFlowError(w, r, flow, code)
				return
			}
			var id int64
			err = s.db.QueryRow(ctx,
				`INSERT INTO users (email, google_id, role, last_name, first_name, email_verified_at)
				 VALUES ($1, $2, 'participant', $3, $4, now()) RETURNING id`,
				email, gu.Sub, strings.TrimSpace(gu.FamilyName), strings.TrimSpace(gu.GivenName)).Scan(&id)
			if isUniqueViolation(err) {
				s.googleFlowError(w, r, flow, "email_taken")
				return
			}
			if err != nil {
				s.internalGoogleFlow(w, r, flow, err)
				return
			}
			u, err = scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id))
			if err != nil {
				s.internalGoogleFlow(w, r, flow, err)
				return
			}
			slog.Info("account created via google", "email", email)
		}
	}
	s.googleFinishSignIn(ctx, w, r, flow, u)
}

// googleInvite creates an account with the role of an unused invite and
// consumes the invite in the same transaction. Participant accounts finish
// their profile on the /google page.
func (s *Server) googleInvite(ctx context.Context, w http.ResponseWriter, r *http.Request, flow *googleFlow, gu *googleUser, email string) {
	if flow.Invite == "" {
		s.googleFlowError(w, r, flow, "invalid_invite")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	defer tx.Rollback(ctx)
	var inviteID int64
	var role string
	err = tx.QueryRow(ctx,
		`SELECT id, role FROM invites WHERE code = $1 AND used_at IS NULL FOR UPDATE`, normalizeCode(flow.Invite)).Scan(&inviteID, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		s.googleFlowError(w, r, flow, "invalid_invite")
		return
	}
	if err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	var other int64
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE google_id = $1`, gu.Sub).Scan(&other)
	if err == nil {
		s.googleFlowError(w, r, flow, "google_already_linked")
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&other)
	if err == nil {
		s.googleFlowError(w, r, flow, "email_taken")
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	var id int64
	err = tx.QueryRow(ctx,
		`INSERT INTO users (email, google_id, role, last_name, first_name, email_verified_at)
		 VALUES ($1, $2, $3, $4, $5, now()) RETURNING id`,
		email, gu.Sub, role, strings.TrimSpace(gu.FamilyName), strings.TrimSpace(gu.GivenName)).Scan(&id)
	if isUniqueViolation(err) {
		s.googleFlowError(w, r, flow, "email_taken")
		return
	}
	if err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE invites SET used_by = $1, used_at = now() WHERE id = $2`, id, inviteID); err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id))
	if err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	}
	slog.Info("account created via invite and google", "role", role, "email", email)
	s.googleFinishSignIn(ctx, w, r, flow, u)
}

// googleLinkSelf links Google to the currently signed-in staff account.
func (s *Server) googleLinkSelf(ctx context.Context, w http.ResponseWriter, r *http.Request, flow *googleFlow, gu *googleUser, email string) {
	u := s.currentUser(r)
	if u == nil {
		s.googleErrorAt(w, r, "/login", "unauthorized")
		return
	}
	if !u.IsStaff() {
		s.googleFlowError(w, r, flow, "staff_only")
		return
	}
	if flow.ActorID != 0 && flow.ActorID != u.ID {
		s.googleFlowError(w, r, flow, "google_state")
		return
	}
	if _, code, err := s.linkGoogleAccount(ctx, u.ID, gu, email, false); err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	} else if code != "" {
		s.googleFlowError(w, r, flow, code)
		return
	}
	http.Redirect(w, r, s.googleAppURL("/?googleLinked=1"), http.StatusFound)
}

// googleLinkUser links Google to a staff account without e-mail chosen by an
// administrator.
func (s *Server) googleLinkUser(ctx context.Context, w http.ResponseWriter, r *http.Request, flow *googleFlow, gu *googleUser, email string) {
	u := s.currentUser(r)
	if u == nil {
		s.googleErrorAt(w, r, "/login", "unauthorized")
		return
	}
	if u.Role != RoleAdmin {
		s.googleFlowError(w, r, flow, "forbidden")
		return
	}
	if flow.ActorID != 0 && flow.ActorID != u.ID {
		s.googleFlowError(w, r, flow, "google_state")
		return
	}
	if flow.UserID <= 0 {
		s.googleFlowError(w, r, flow, "not_found")
		return
	}
	if _, code, err := s.linkGoogleAccount(ctx, flow.UserID, gu, email, true); err != nil {
		s.internalGoogleFlow(w, r, flow, err)
		return
	} else if code != "" {
		s.googleFlowError(w, r, flow, code)
		return
	}
	http.Redirect(w, r, s.googleAppURL("/admin/users?googleLinked=1"), http.StatusFound)
}

// linkGoogleAccount attaches a Google identity to a staff account. The target
// is re-read and checked under a row lock. An account without e-mail gets the
// Google e-mail; an existing e-mail is kept.
func (s *Server) linkGoogleAccount(ctx context.Context, targetID int64, gu *googleUser, email string, requireNoEmail bool) (*User, string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback(ctx)
	u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1 FOR UPDATE`, targetID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "not_found", nil
	}
	if err != nil {
		return nil, "", err
	}
	switch {
	case !u.IsStaff():
		return nil, "staff_only", nil
	case u.GoogleLinked:
		return nil, "google_already_linked", nil
	case requireNoEmail && u.Email != "":
		return nil, "user_has_email", nil
	}
	var other int64
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE google_id = $1 AND id <> $2`, gu.Sub, targetID).Scan(&other)
	switch {
	case err == nil:
		return nil, "google_already_linked", nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, "", err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email = $1 AND id <> $2`, email, targetID).Scan(&other)
	switch {
	case err == nil:
		return nil, "email_taken", nil
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, "", err
	}
	nextEmail := u.Email
	if nextEmail == "" {
		nextEmail = email
	}
	verify := u.Email == "" || strings.EqualFold(u.Email, email)
	if _, err := tx.Exec(ctx,
		`UPDATE users SET google_id = $1, email = $2,
		        email_verified_at = CASE WHEN $3 THEN COALESCE(email_verified_at, now()) ELSE email_verified_at END
		 WHERE id = $4`,
		gu.Sub, nextEmail, verify, targetID); err != nil {
		if isUniqueViolation(err) {
			return nil, "google_already_linked", nil
		}
		return nil, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", err
	}
	s.sessions.clear()
	u.Email = nextEmail
	u.GoogleLinked = true
	if verify {
		u.EmailVerified = true
	}
	return u, "", nil
}

// handleGoogleProfile completes the profile after the first Google sign-in.
func (s *Server) handleGoogleProfile(w http.ResponseWriter, r *http.Request, u *User) {
	if u == nil || u.Role != RoleParticipant {
		fail(w, http.StatusForbidden, "participants_only")
		return
	}
	var q struct {
		LastName   string `json:"lastName"`
		FirstName  string `json:"firstName"`
		MiddleName string `json:"middleName"`
		Course     *int   `json:"course"`
		Group      string `json:"group"`
	}
	if !decodeLimit(w, r, &q, maxAuthBody) {
		return
	}
	q.LastName, q.FirstName, q.MiddleName = strings.TrimSpace(q.LastName), strings.TrimSpace(q.FirstName), strings.TrimSpace(q.MiddleName)
	q.Group = strings.TrimSpace(q.Group)
	switch {
	case q.LastName == "" || q.FirstName == "" || len(q.LastName) > 100 || len(q.FirstName) > 100 || len(q.MiddleName) > 100:
		fail(w, http.StatusBadRequest, "invalid_name")
		return
	case q.Course == nil || *q.Course < 1 || *q.Course > 6:
		fail(w, http.StatusBadRequest, "invalid_course")
		return
	case q.Group == "" || len(q.Group) > 50:
		fail(w, http.StatusBadRequest, "invalid_group")
		return
	}
	if _, err := s.db.Exec(r.Context(),
		`UPDATE users SET last_name = $1, first_name = $2, middle_name = $3, course = $4, study_group = $5 WHERE id = $6`,
		q.LastName, q.FirstName, q.MiddleName, *q.Course, q.Group, u.ID); err != nil {
		internal(w, r, err)
		return
	}
	u.LastName, u.FirstName, u.MiddleName, u.Course, u.Group = q.LastName, q.FirstName, q.MiddleName, q.Course, q.Group
	writeJSON(w, http.StatusOK, u)
}
