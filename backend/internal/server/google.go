package server

import (
	"context"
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
// parameter against forgery. Participants only: staff accounts keep the invite
// flow. A Google identity is linked to the existing participant with the same
// e-mail, so both password and Google sign-in keep working.

const (
	googleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL = "https://oauth2.googleapis.com/token"
	googleUserURL  = "https://openidconnect.googleapis.com/v1/userinfo"

	oauthStateCookie = "oauth_state"
	oauthStateTTL    = 10 * time.Minute
)

func (s *Server) googleEnabled() bool {
	return s.cfg.GoogleClientID != "" && s.cfg.GoogleClientSecret != ""
}

// handleGoogleStart sends the participant to Google's consent screen.
func (s *Server) handleGoogleStart(w http.ResponseWriter, r *http.Request, _ *User) {
	if !s.googleEnabled() {
		fail(w, http.StatusBadRequest, "google_disabled")
		return
	}
	if !s.limiter.allow("google:"+s.clientIP(r), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	state := randomToken()
	http.SetCookie(w, &http.Cookie{
		Name: oauthStateCookie, Value: state, Path: "/api/auth/google", HttpOnly: true,
		Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(oauthStateTTL.Seconds()),
	})
	q := url.Values{
		"client_id":     {s.cfg.GoogleClientID},
		"redirect_uri":  {s.googleRedirectURI()},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"prompt":        {"select_account"},
	}
	http.Redirect(w, r, googleAuthURL+"?"+q.Encode(), http.StatusFound)
}

func (s *Server) googleRedirectURI() string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/api/auth/google/callback"
}

func (s *Server) googleAppURL(path string) string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + path
}

// googleError sends the browser back to the login page with a code to show.
func (s *Server) googleError(w http.ResponseWriter, r *http.Request, code string) {
	http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Path: "/api/auth/google", MaxAge: -1})
	http.Redirect(w, r, s.googleAppURL("/login?googleError="+code), http.StatusFound)
}

func (s *Server) internalGoogle(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("google sign-in failed", "err", err)
	s.googleError(w, r, "google_failed")
}

// handleGoogleCallback finishes the flow: verifies the state, exchanges the
// code, finds or creates the account and signs the participant in.
func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request, _ *User) {
	if !s.googleEnabled() {
		s.googleError(w, r, "google_disabled")
		return
	}
	if !s.limiter.allow("google:"+s.clientIP(r), time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	// The state must match the cookie set at the start of the flow.
	c, err := r.Cookie(oauthStateCookie)
	if err != nil || c.Value == "" || r.URL.Query().Get("state") != c.Value {
		s.googleError(w, r, "google_state")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		s.googleError(w, r, "google_failed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	gu, err := s.googleUserInfo(ctx, code)
	if err != nil {
		s.internalGoogle(w, r, err)
		return
	}
	if gu.Email == "" || !gu.EmailVerified {
		s.googleError(w, r, "google_email")
		return
	}

	// 1. An account already linked to this Google identity.
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.google_id = $1`, gu.Sub))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.internalGoogle(w, r, err)
		return
	}
	if err != nil {
		// 2. An existing participant with the same e-mail: link Google to it.
		u, err = scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.email = $1`, gu.Email))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			s.internalGoogle(w, r, err)
			return
		}
		if err == nil {
			if u.Role != RoleParticipant {
				s.googleError(w, r, "google_not_allowed")
				return
			}
			_, err = s.db.Exec(ctx,
				`UPDATE users SET google_id = $1, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $2`, gu.Sub, u.ID)
			if isUniqueViolation(err) { // someone raced us to this Google identity
				s.googleError(w, r, "email_taken")
				return
			}
			if err != nil {
				s.internalGoogle(w, r, err)
				return
			}
		} else {
			// 3. A brand-new participant; the profile is completed on the next page.
			var id int64
			err = s.db.QueryRow(ctx,
				`INSERT INTO users (email, google_id, role, last_name, first_name, email_verified_at)
				 VALUES ($1, $2, 'participant', $3, $4, now()) RETURNING id`,
				gu.Email, gu.Sub, gu.FamilyName, gu.GivenName).Scan(&id)
			if isUniqueViolation(err) {
				s.googleError(w, r, "email_taken")
				return
			}
			if err != nil {
				s.internalGoogle(w, r, err)
				return
			}
			u, err = scanUser(s.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE u.id = $1`, id))
			if err != nil {
				s.internalGoogle(w, r, err)
				return
			}
			slog.Info("account created via google", "email", gu.Email)
		}
	}
	if !u.IsActive {
		s.googleError(w, r, "account_blocked")
		return
	}
	if err := s.startSession(r.Context(), w, u.ID); err != nil {
		s.internalGoogle(w, r, err)
		return
	}
	http.Redirect(w, r, s.googleAppURL("/google"), http.StatusFound)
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
	if !decode(w, r, &q) {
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
