package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sqlcontest/internal/config"
)

func TestErrorReportFlowIntegration(t *testing.T) {
	s, pool, prefix := newVariantTestServer(t)
	s.cfg = &config.Config{}
	ctx := context.Background()
	authorID := insertVariantUser(t, ctx, pool, prefix+"-author@example.test", RoleParticipant, "Автор")
	author := &User{ID: authorID, Email: prefix + "-author@example.test", Role: RoleParticipant}
	admin := &User{ID: 1, Role: RoleAdmin}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM error_reports WHERE message LIKE $1", prefix+"%")
	})

	img := []byte("test-report-image-bytes")
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)
	guestMessage := prefix + "-guest error"
	rec := invokeHandler(s.handleErrorReportCreate, nil, http.MethodPost, "/api/error-reports", jsonBody(t, map[string]any{
		"message": "  " + guestMessage + "  ",
		"comment": "  подробности  ",
		"pageUrl": "/contests/1/tasks",
		"image":   dataURL,
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("guest report: status %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode guest report: %v, body %s", err, rec.Body.String())
	}
	guestID := created.ID
	var userID *int64
	var message, comment, pageURL, mime string
	var stored []byte
	var imageBytes int
	if err := pool.QueryRow(ctx,
		`SELECT user_id, message, comment, page_url, COALESCE(image, ''::bytea), image_mime, image_bytes
		 FROM error_reports WHERE id = $1`, guestID).
		Scan(&userID, &message, &comment, &pageURL, &stored, &mime, &imageBytes); err != nil {
		t.Fatalf("read guest report: %v", err)
	}
	if userID != nil || message != guestMessage || comment != "подробности" || pageURL != "/contests/1/tasks" ||
		!bytes.Equal(stored, img) || mime != "image/png" || imageBytes != len(img) {
		t.Fatalf("stored guest report = user=%v message=%q comment=%q page=%q bytes=%d mime=%q", userID, message, comment, pageURL, len(stored), mime)
	}

	// A signed-in user can report without an image.
	resetProctorLimiter(s)
	userMessage := prefix + "-user error"
	rec = invokeHandler(s.handleErrorReportCreate, author, http.MethodPost, "/api/error-reports", jsonBody(t, map[string]any{
		"message": userMessage,
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("user report: status %d, body %s", rec.Code, rec.Body.String())
	}
	created.ID = 0
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode user report: %v, body %s", err, rec.Body.String())
	}
	userReportID := created.ID
	if err := pool.QueryRow(ctx, "SELECT user_id, image_mime, image_bytes FROM error_reports WHERE id = $1", userReportID).
		Scan(&userID, &mime, &imageBytes); err != nil || userID == nil || *userID != authorID || mime != "" || imageBytes != 0 {
		t.Fatalf("stored user report: user=%v mime=%q bytes=%d err=%v", userID, mime, imageBytes, err)
	}

	// Validation: empty and too long messages, bad images.
	for name, tc := range map[string]struct {
		body   map[string]any
		code   string
		status int
	}{
		"empty":        {map[string]any{"message": "   "}, "report_message_required", http.StatusBadRequest},
		"long message": {map[string]any{"message": string(bytes.Repeat([]byte("x"), maxErrorReportMessage+1))}, "report_message_too_long", http.StatusBadRequest},
		"long comment": {map[string]any{"message": "ok", "comment": string(bytes.Repeat([]byte("x"), maxErrorReportComment+1))}, "report_comment_too_long", http.StatusBadRequest},
		"bad image":    {map[string]any{"message": "ok", "image": "data:image/svg+xml;base64,PHN2Zz4="}, "invalid_image", http.StatusBadRequest},
	} {
		_, _ = pool.Exec(ctx, "DELETE FROM error_reports WHERE message = 'ok'")
		resetProctorLimiter(s)
		rec := invokeHandler(s.handleErrorReportCreate, nil, http.MethodPost, "/api/error-reports", jsonBody(t, tc.body))
		if rec.Code != tc.status || responseError(t, rec) != tc.code {
			t.Errorf("%s: status %d body %s, want %d %s", name, rec.Code, rec.Body.String(), tc.status, tc.code)
		}
	}
	_, _ = pool.Exec(ctx, "DELETE FROM error_reports WHERE message = 'ok'")

	// The admin list includes both reports with author/attachment metadata.
	rec = invokeHandler(s.handleAdminErrorReports, admin, http.MethodGet, "/api/admin/error-reports", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin reports: status %d, body %s", rec.Code, rec.Body.String())
	}
	var list []errorReportDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode reports: %v", err)
	}
	byID := map[int64]errorReportDTO{}
	for _, r := range list {
		byID[r.ID] = r
	}
	guest := byID[guestID]
	if guest.Message != guestMessage || guest.Comment != "подробности" || guest.PageURL != "/contests/1/tasks" ||
		!guest.HasImage || guest.ImageBytes != len(img) || guest.ImageURL == "" || guest.UserID != nil || guest.ResolvedAt != nil {
		t.Fatalf("admin guest report = %+v", guest)
	}
	userReport := byID[userReportID]
	if userReport.Message != userMessage || userReport.HasImage || userReport.UserID == nil || *userReport.UserID != authorID ||
		userReport.UserName == "" || userReport.UserEmail != author.Email || userReport.UserRole != RoleParticipant {
		t.Fatalf("admin user report = %+v", userReport)
	}

	// The attachment is available to an administrator, and only for reports with an image.
	rec = invokeHandler(s.handleAdminErrorReportImage, admin, http.MethodGet, "/api/admin/error-reports/x/image", "", "id", itoa(guestID))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatalf("report image: status %d type %q body %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("report image Cache-Control %q", cc)
	}
	rec = invokeHandler(s.handleAdminErrorReportImage, admin, http.MethodGet, "/api/admin/error-reports/x/image", "", "id", itoa(userReportID))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("report without image: status %d, want 404", rec.Code)
	}

	// Mark resolved, reopen, then delete.
	rec = invokeHandler(s.handleAdminErrorReportUpdate, admin, http.MethodPatch, "/api/admin/error-reports/x", `{"resolved":true}`, "id", itoa(guestID))
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve report: status %d, body %s", rec.Code, rec.Body.String())
	}
	var resolvedAt *string
	if err := pool.QueryRow(ctx, "SELECT resolved_at::text FROM error_reports WHERE id = $1", guestID).Scan(&resolvedAt); err != nil || resolvedAt == nil {
		t.Fatalf("resolved_at after resolve: %v err=%v", resolvedAt, err)
	}
	rec = invokeHandler(s.handleAdminErrorReportUpdate, admin, http.MethodPatch, "/api/admin/error-reports/x", `{"resolved":false}`, "id", itoa(guestID))
	if rec.Code != http.StatusOK {
		t.Fatalf("reopen report: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := pool.QueryRow(ctx, "SELECT resolved_at::text FROM error_reports WHERE id = $1", guestID).Scan(&resolvedAt); err != nil || resolvedAt != nil {
		t.Fatalf("resolved_at after reopen: %v err=%v", resolvedAt, err)
	}
	rec = invokeHandler(s.handleAdminErrorReportDelete, admin, http.MethodDelete, "/api/admin/error-reports/x", "", "id", itoa(guestID))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete report: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = invokeHandler(s.handleAdminErrorReportDelete, admin, http.MethodDelete, "/api/admin/error-reports/x", "", "id", itoa(guestID))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing report: status %d, want 404", rec.Code)
	}
}
