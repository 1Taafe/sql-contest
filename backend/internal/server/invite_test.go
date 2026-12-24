package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sqlcontest/internal/config"
)

func TestInviteRegistrationParticipantAndObserver(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	s := &Server{
		db:        pool,
		cfg:       &config.Config{SessionTTL: time.Hour},
		bcryptSem: make(chan struct{}, 1),
	}
	prefix := fmt.Sprintf("invite-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE email LIKE $1", prefix+"%")
	})
	requests := 0
	register := func(role, code, body string) *httptest.ResponseRecorder {
		if _, err := pool.Exec(ctx, "INSERT INTO invites (code, role) VALUES ($1, $2)", code, role); err != nil {
			t.Fatalf("insert invite: %v", err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), "DELETE FROM invites WHERE code = $1", code) })
		requests++
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/invite/register", strings.NewReader(body))
		// Separate client addresses: the handler allows one registration per second per IP.
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", requests)
		s.handleInviteRegister(rec, req, nil)
		return rec
	}

	participantCode := newInviteCode()
	participantEmail := prefix + "-participant@example.org"
	rec := register(RoleParticipant, participantCode,
		fmt.Sprintf(`{"code":%q,"email":%q,"password":"password1","lastName":"Иванов","firstName":"Иван","course":2,"group":" ИТ-21 "}`,
			participantCode, participantEmail))
	if rec.Code != http.StatusOK {
		t.Fatalf("participant invite: status %d, body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), sessionCookie+"=") {
		t.Fatalf("participant invite did not start a session: %q", rec.Header().Get("Set-Cookie"))
	}
	var id int64
	var role, group string
	var course *int
	var usedBy *int64
	if err := pool.QueryRow(ctx,
		`SELECT u.id, u.role, u.course, u.study_group, i.used_by
		 FROM users u JOIN invites i ON i.used_by = u.id WHERE u.email = $1 AND i.code = $2`,
		participantEmail, participantCode).Scan(&id, &role, &course, &group, &usedBy); err != nil {
		t.Fatalf("load participant: %v", err)
	}
	if role != RoleParticipant || course == nil || *course != 2 || group != "ИТ-21" || usedBy == nil || *usedBy != id {
		t.Fatalf("participant: role=%q course=%v group=%q usedBy=%v id=%d", role, course, group, usedBy, id)
	}

	// A staff invite keeps the old flow without participant fields.
	observerCode := newInviteCode()
	observerEmail := prefix + "-observer@example.org"
	rec = register(RoleObserver, observerCode,
		fmt.Sprintf(`{"code":%q,"email":%q,"password":"password1","lastName":"Петров","firstName":"Пётр"}`,
			observerCode, observerEmail))
	if rec.Code != http.StatusOK {
		t.Fatalf("observer invite: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := pool.QueryRow(ctx, `SELECT role, course, study_group FROM users WHERE email = $1`, observerEmail).
		Scan(&role, &course, &group); err != nil {
		t.Fatalf("load observer: %v", err)
	}
	if role != RoleObserver || course != nil || group != "" {
		t.Fatalf("observer: role=%q course=%v group=%q", role, course, group)
	}
}

func TestGoogleInviteParticipantFinishesProfile(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	s := &Server{
		db:        pool,
		cfg:       &config.Config{SessionTTL: time.Hour, PublicURL: "http://localhost:8080"},
		bcryptSem: make(chan struct{}, 1),
	}
	prefix := fmt.Sprintf("google-invite-test-%d", time.Now().UnixNano())
	code := newInviteCode()
	email := prefix + "@example.org"
	sub := prefix + "-sub"
	if _, err := pool.Exec(ctx, "INSERT INTO invites (code, role) VALUES ($1, $2)", code, RoleParticipant); err != nil {
		t.Fatalf("insert invite: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM invites WHERE code = $1", code)
		_, _ = pool.Exec(context.Background(), "DELETE FROM users WHERE email = $1", email)
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/google/callback", nil)
	flow := &googleFlow{Mode: "invite", Invite: code}
	gu := &googleUser{Sub: sub, FamilyName: "Сидоров", GivenName: "Сидор"}
	s.googleInvite(ctx, rec, req, flow, gu, email)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "http://localhost:8080/google" {
		t.Fatalf("google invite response: %d, location %q, body %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	var role, email2, group string
	var course *int
	var googleID string
	if err := pool.QueryRow(ctx,
		`SELECT role, email, google_id, course, study_group FROM users WHERE google_id = $1`, sub).
		Scan(&role, &email2, &googleID, &course, &group); err != nil {
		t.Fatalf("load google participant: %v", err)
	}
	if role != RoleParticipant || email2 != email || googleID != sub || course != nil || group != "" {
		t.Fatalf("google participant: role=%q email=%q google=%q course=%v group=%q", role, email2, googleID, course, group)
	}
	var used bool
	if err := pool.QueryRow(ctx, "SELECT used_at IS NOT NULL FROM invites WHERE code = $1", code).Scan(&used); err != nil || !used {
		t.Fatalf("invite used=%v err=%v", used, err)
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), sessionCookie+"=") {
		t.Fatalf("google invite did not start a session: %q", rec.Header().Get("Set-Cookie"))
	}
}
