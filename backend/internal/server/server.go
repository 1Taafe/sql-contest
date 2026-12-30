// Package server implements the HTTP API and serves the web interface.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sqlcontest/internal/config"
	"sqlcontest/internal/mail"
	"sqlcontest/internal/sandbox"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Server struct {
	cfg    *config.Config
	db     *pgxpool.Pool
	sb     *sandbox.Manager
	mailer mail.Mailer

	sessions    sessionCache
	limiter     limiter
	authWindows windowLimiter
	loginFails  failureLimiter
	bcryptSem   chan struct{}

	lbCache    sync.Map // contest id -> *lbEntry
	taskCache  sync.Map // task id -> *taskInfo
	submitting busySet

	defaultLimits            limits                 // from the environment
	lim                      atomic.Pointer[limits] // in force: the defaults or the ones saved by an administrator
	limitsSaved              atomic.Bool            // an administrator saved limits (settings table)
	proctorRetention         atomic.Int64           // saved retention days; 0 means the environment default
	proctorVideoQuality      atomic.Value           // saved video quality preset key
	proctorVideoQualitySaved atomic.Bool            // an administrator saved the video quality
	proctorVideoLocks        sync.Map               // proctor session id -> *sync.Mutex for video merging

	proctorLiveOnce     sync.Once
	proctorLive         *proctorLiveHub
	proctorJobsPending  atomic.Int64
	proctorJobsRunning  atomic.Int64
	proctorFFmpegErrors atomic.Int64
	proctorFFmpegMu     sync.Mutex
	proctorFFmpegLast   proctorFFmpegFailure
	startedAt           time.Time

	webAuthnOnce      sync.Once
	webAuthn          *webauthn.WebAuthn
	webAuthnErr       error
	passkeyMu         sync.Mutex
	passkeyCeremonies map[string]passkeyCeremony
}

func New(cfg *config.Config, db *pgxpool.Pool, sb *sandbox.Manager, mailer mail.Mailer) *Server {
	s := &Server{
		cfg: cfg, db: db, sb: sb, mailer: mailer,
		sessions:      sessionCache{m: map[[32]byte]cachedSession{}},
		limiter:       limiter{m: map[string]time.Time{}},
		bcryptSem:     make(chan struct{}, max(2, runtime.NumCPU())),
		submitting:    busySet{m: map[int64]bool{}},
		defaultLimits: defaultLimits(cfg, sb.Names()),
		startedAt:     time.Now(),
	}
	l := s.defaultLimits.clone()
	s.lim.Store(&l)
	s.proctorVideoQuality.Store(defaultProctorVideoQuality)
	return s
}

// Migrate applies the embedded SQL migrations that have not been applied yet.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	conn, err := db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(727274)"); err != nil {
		return err
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(727274)")
	if _, err := conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())"); err != nil {
		return err
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, e := range entries { // ReadDir sorts by name
		var done bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)", e.Name()).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		body, _ := migrationsFS.ReadFile("migrations/" + e.Name())
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (name) VALUES ($1)", e.Name()); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		slog.Info("migration applied", "name", e.Name())
	}
	return nil
}

// Bootstrap prepares a fresh installation and starts background jobs. It
// applies the limits saved by administrators, so it runs before the sandbox
// connects to the DBMS.
func (s *Server) Bootstrap(ctx context.Context) error {
	if err := s.loadLimits(ctx); err != nil {
		return err
	}
	if err := s.ensureProctorDir(); err != nil {
		return fmt.Errorf("proctoring directory: %w", err)
	}
	if err := s.loadProctorRetention(ctx); err != nil {
		return fmt.Errorf("proctoring retention: %w", err)
	}
	if err := s.loadProctorVideoQuality(ctx); err != nil {
		return fmt.Errorf("proctoring video quality: %w", err)
	}
	if err := s.purgeExpiredProctoring(ctx); err != nil {
		slog.Warn("proctoring cleanup failed", "err", err)
	}
	go s.mergeLegacyProctorVideos(ctx)
	// Sandbox accounts must not be able to connect to the application database.
	var db string
	if err := s.db.QueryRow(ctx, "SELECT current_database()").Scan(&db); err == nil {
		if _, err := s.db.Exec(ctx, "REVOKE CONNECT ON DATABASE "+pgx.Identifier{db}.Sanitize()+" FROM PUBLIC"); err != nil {
			slog.Warn("cannot revoke public access to the application database", "err", err)
		}
	}
	if err := s.ensureAdminInvite(ctx); err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		lastProctorCleanup := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.sessions.sweep()
				s.limiter.sweep()
				s.authWindows.sweep()
				s.loginFails.sweep()
				if _, err := s.db.Exec(ctx, "DELETE FROM sessions WHERE expires_at < now()"); err != nil && ctx.Err() == nil {
					slog.Warn("session cleanup failed", "err", err)
				}
				if err := s.sweepStaleProctorSessions(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("proctoring stale-session sweep failed", "err", err)
				}
				if time.Since(lastProctorCleanup) >= 30*time.Minute {
					if err := s.purgeExpiredProctoring(ctx); err != nil && ctx.Err() == nil {
						slog.Warn("proctoring cleanup failed", "err", err)
					}
					lastProctorCleanup = time.Now()
				}
			}
		}
	}()
	return nil
}

const (
	accPublic = iota
	accAuthed
	accStaff
	accAdmin
)

type handler func(w http.ResponseWriter, r *http.Request, u *User)

func (s *Server) h(access int, fn handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
			// Browsers cannot send JSON (or a binary chunk) cross-site without a
			// CORS preflight, which together with SameSite cookies rules out CSRF.
			ct := r.Header.Get("Content-Type")
			if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/octet-stream") {
				fail(w, http.StatusUnsupportedMediaType, "bad_request")
				return
			}
		}
		u := s.currentUser(r)
		switch {
		case access >= accAuthed && u == nil:
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		case access == accStaff && !u.IsStaff(), access == accAdmin && u.Role != RoleAdmin:
			fail(w, http.StatusForbidden, "forbidden")
			return
		}
		fn(w, r, u)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(pattern string, access int, fn handler) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api"+path, s.h(access, fn))
	}

	api("POST /auth/register", accPublic, s.handleRegister)
	api("POST /auth/login", accPublic, s.handleLogin)
	api("POST /auth/logout", accPublic, s.handleLogout)
	api("GET /auth/me", accPublic, s.handleMe)
	api("POST /auth/invite/check", accPublic, s.handleInviteCheck)
	api("POST /auth/invite/register", accPublic, s.handleInviteRegister)
	api("POST /auth/verify", accPublic, s.handleVerifyEmail)
	api("POST /auth/verification/resend", accPublic, s.handleResendVerification)
	api("POST /auth/password/forgot", accPublic, s.handleForgotPassword)
	api("POST /auth/password/reset", accPublic, s.handlePasswordReset)
	api("GET /auth/google/start", accPublic, s.handleGoogleStart)
	api("GET /auth/google/invite", accPublic, s.handleGoogleInviteStart)
	api("GET /auth/google/callback", accPublic, s.handleGoogleCallback)
	api("GET /auth/google/link", accStaff, s.handleGoogleLinkStart)
	api("GET /auth/google/link-user/{id}", accAdmin, s.handleGoogleLinkUserStart)
	api("POST /auth/google/profile", accAuthed, s.handleGoogleProfile)
	api("POST /auth/change-password", accAuthed, s.handleChangePassword)
	api("POST /auth/passkeys/login/begin", accPublic, s.handlePasskeyLoginBegin)
	api("POST /auth/passkeys/login/finish", accPublic, s.handlePasskeyLoginFinish)
	api("POST /auth/passkeys/register/begin", accAuthed, s.handlePasskeyRegisterBegin)
	api("POST /auth/passkeys/register/finish", accAuthed, s.handlePasskeyRegisterFinish)
	api("GET /auth/passkeys", accAuthed, s.handlePasskeysList)
	api("DELETE /auth/passkeys/{id}", accAuthed, s.handlePasskeyDelete)
	api("POST /auth/passkeys/prompted", accAuthed, s.handlePasskeyPrompted)
	api("POST /error-reports", accPublic, s.handleErrorReportCreate)

	api("GET /contests", accPublic, s.handleContests)
	api("GET /contests/{id}", accPublic, s.handleContest)
	api("GET /contests/{id}/leaderboard", accPublic, s.handleLeaderboard)
	api("GET /schemas/{id}/image", accAuthed, s.handleSchemaImage)
	api("GET /tasks/{id}/submissions", accAuthed, s.handleMySubmissions)
	api("POST /tasks/{id}/run", accAuthed, s.handleRun)
	api("POST /tasks/{id}/submit", accAuthed, s.handleSubmit)

	api("POST /contests/{id}/finish", accAuthed, s.handleContestFinish)
	api("POST /contests/{id}/proctor/start", accAuthed, s.handleProctorStart)
	api("POST /contests/{id}/proctor/stop", accAuthed, s.handleProctorStop)
	api("POST /contests/{id}/proctor/heartbeat", accAuthed, s.handleProctorHeartbeat)
	api("POST /contests/{id}/proctor/snapshots", accAuthed, s.handleProctorSnapshot)
	api("POST /contests/{id}/proctor/frame", accAuthed, s.handleProctorFrame)
	api("POST /contests/{id}/proctor/videos", accAuthed, s.handleProctorVideoCreate)
	api("POST /contests/{id}/proctor/videos/{videoId}/chunk", accAuthed, s.handleProctorVideoChunk)
	api("POST /contests/{id}/proctor/videos/{videoId}/finish", accAuthed, s.handleProctorVideoFinish)
	api("GET /contests/{id}/proctor", accStaff, s.handleProctorOverview)
	api("GET /contests/{id}/proctor/{sessionId}", accStaff, s.handleProctorSession)
	api("GET /contests/{id}/proctor/{sessionId}/thumbnail", accStaff, s.handleProctorThumbnail)
	api("POST /contests/{id}/proctor/ack", accStaff, s.handleProctorAck)
	api("GET /proctor/snapshots/{id}", accStaff, s.handleProctorSnapshotImage)
	api("GET /proctor/videos/{id}", accStaff, s.handleProctorVideo)
	api("GET /proctor/videos/{id}/live", accStaff, s.handleProctorVideoLive)
	api("GET /proctor/alerts", accStaff, s.handleProctorAlerts)
	api("GET /admin/proctoring/storage", accAdmin, s.handleAdminProctorStorage)
	api("DELETE /admin/proctoring/snapshots", accAdmin, s.handleAdminProctorClearAll)
	api("DELETE /admin/contests/{id}/proctor/snapshots", accAdmin, s.handleAdminProctorClearContest)
	api("PUT /admin/proctoring/retention", accAdmin, s.handleProctorRetentionSave)
	api("DELETE /admin/proctoring/retention", accAdmin, s.handleProctorRetentionReset)
	api("PUT /admin/proctoring/video-quality", accAdmin, s.handleProctorVideoQualitySave)
	api("DELETE /admin/proctoring/video-quality", accAdmin, s.handleProctorVideoQualityReset)

	api("GET /contests/{id}/submissions", accStaff, s.handleSubmissions)
	api("GET /submissions/{id}", accStaff, s.handleSubmission)
	api("PUT /contests/{id}/results/{userId}/{taskId}", accStaff, s.handleGrade)
	api("POST /contests/{id}/results/{userId}/reset", accStaff, s.handleResetParticipantResults)
	api("GET /contests/{id}/plagiarism", accStaff, s.handlePlagiarism)
	api("GET /contests/{id}/leaderboard/export", accStaff, s.handleLeaderboardExport)

	api("GET /admin/schemas", accAdmin, s.handleSchemas)
	api("GET /admin/schemas/{id}", accAdmin, s.handleSchema)
	api("POST /admin/schemas", accAdmin, s.handleSchemaSave)
	api("PUT /admin/schemas/{id}", accAdmin, s.handleSchemaSave)
	api("DELETE /admin/schemas/{id}", accAdmin, s.handleSchemaDelete)
	api("POST /admin/schemas/{id}/deploy", accAdmin, s.handleSchemaDeploy)
	api("POST /admin/schemas/{id}/query", accAdmin, s.handleSchemaQuery)
	api("POST /admin/schemas/{id}/script", accAdmin, s.handleSchemaScript)
	api("POST /admin/contests", accAdmin, s.handleContestSave)
	api("POST /admin/contests/{id}/copy", accAdmin, s.handleContestCopy)
	api("PUT /admin/contests/{id}", accAdmin, s.handleContestSave)
	api("DELETE /admin/contests/{id}", accAdmin, s.handleContestDelete)
	api("POST /admin/contests/{id}/tasks", accAdmin, s.handleTaskSave)
	api("PUT /admin/tasks/{id}", accAdmin, s.handleTaskSave)
	api("DELETE /admin/tasks/{id}", accAdmin, s.handleTaskDelete)
	api("POST /admin/contests/{id}/tasks/from-archive", accAdmin, s.handleArchiveAdd)
	api("GET /admin/contests/{id}/variants", accAdmin, s.handleVariantsAdmin)
	api("POST /admin/contests/{id}/variants", accAdmin, s.handleVariantCreate)
	api("PUT /admin/variants/{id}", accAdmin, s.handleVariantUpdate)
	api("DELETE /admin/variants/{id}", accAdmin, s.handleVariantDelete)
	api("PUT /admin/contests/{id}/assignments/{userId}", accAdmin, s.handleVariantAssign)
	api("GET /admin/archive", accAdmin, s.handleArchive)
	api("GET /admin/archive/{id}", accAdmin, s.handleArchiveTask)
	api("DELETE /admin/archive/{id}", accAdmin, s.handleArchiveDelete)
	api("GET /admin/users", accAdmin, s.handleUsers)
	api("PATCH /admin/users/{id}", accAdmin, s.handleUserUpdate)
	api("POST /admin/users/{id}/reset-password", accAdmin, s.handleAdminResetPassword)
	api("POST /admin/users/{id}/reset-password/email", accAdmin, s.handleAdminSendPasswordReset)
	api("GET /admin/user-changes", accAdmin, s.handleUserChanges)
	api("GET /admin/invites", accAdmin, s.handleInvites)
	api("POST /admin/invites", accAdmin, s.handleInviteCreate)
	api("DELETE /admin/invites/{id}", accAdmin, s.handleInviteDelete)
	api("GET /admin/error-reports", accAdmin, s.handleAdminErrorReports)
	api("GET /admin/error-reports/{id}/image", accAdmin, s.handleAdminErrorReportImage)
	api("PATCH /admin/error-reports/{id}", accAdmin, s.handleAdminErrorReportUpdate)
	api("DELETE /admin/error-reports/{id}", accAdmin, s.handleAdminErrorReportDelete)
	api("GET /admin/status", accAdmin, s.handleStatus)
	api("PUT /admin/limits", accAdmin, s.handleLimitsSave)
	api("DELETE /admin/limits", accAdmin, s.handleLimitsReset)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "not_found") })
	mux.Handle("/", newStaticHandler())
	return s.securityHeaders(gzipAPI(mux))
}

// securityHeaders adds the browser security policy to every response. The
// reverse proxy must not duplicate these headers, should disable its version
// banner (server_tokens off), and must not add its own HSTS header: HSTS with
// includeSubDomains is sent here whenever PUBLIC_URL uses HTTPS.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'self'; form-action 'self'; " +
		"script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; " +
		"connect-src 'self'; worker-src 'self' blob:; manifest-src 'self'"
	const permissions = "accelerometer=(), autoplay=(), camera=(), display-capture=(self), encrypted-media=(), " +
		"fullscreen=(self), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), midi=(), payment=(), " +
		"picture-in-picture=(), usb=()"
	hsts := s.cfg != nil && strings.HasPrefix(strings.ToLower(s.cfg.PublicURL), "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", csp)
		h.Set("Permissions-Policy", permissions)
		if hsts {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail writes an error with a stable code (translated by the client) and an
// optional free-form detail such as a DBMS error message.
func fail(w http.ResponseWriter, status int, code string, detail ...string) {
	body := map[string]string{"error": code}
	if len(detail) > 0 && detail[0] != "" {
		body["detail"] = detail[0]
	}
	writeJSON(w, status, body)
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	fail(w, http.StatusInternalServerError, "internal")
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeLimit(w, r, v, 24<<20)
}

func pathID(r *http.Request, name string) int64 {
	id, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id
}

func queryInt(r *http.Request, name string, def int64) int64 {
	if v, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64); err == nil {
		return v
	}
	return def
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return ip
		}
		if ip, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); ip != "" {
			return strings.TrimSpace(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// invalidate drops cached contest data after an administrative change.
func (s *Server) invalidate() {
	s.taskCache.Clear()
	s.lbCache.Clear()
}

// limiter enforces a minimum interval between actions identified by a key.
type limiter struct {
	mu sync.Mutex
	m  map[string]time.Time
}

// allow reports whether the action may run now and, if so, books the next slot.
func (l *limiter) allow(key string, interval time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]time.Time{}
	}
	if next, ok := l.m[key]; ok && now.Before(next) {
		return false
	}
	l.m[key] = now.Add(interval)
	return true
}

func (l *limiter) sweep() {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, t := range l.m {
		if now.After(t) {
			delete(l.m, k)
		}
	}
}
