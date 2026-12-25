package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	maxErrorReportMessage  = 4000
	maxErrorReportComment  = 2000
	maxErrorReportPageURL  = 2000
	maxErrorReportBodySize = 6 << 20
)

type errorReportDTO struct {
	ID         int64      `json:"id"`
	UserID     *int64     `json:"userId,omitempty"`
	UserName   string     `json:"userName,omitempty"`
	UserEmail  string     `json:"userEmail,omitempty"`
	UserRole   string     `json:"userRole,omitempty"`
	Message    string     `json:"message"`
	Comment    string     `json:"comment,omitempty"`
	PageURL    string     `json:"pageUrl,omitempty"`
	HasImage   bool       `json:"hasImage"`
	ImageURL   string     `json:"imageUrl,omitempty"`
	ImageBytes int        `json:"imageBytes,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	ResolvedAt *time.Time `json:"resolvedAt"`
}

func runeLen(s string) int { return len([]rune(s)) }

func (s *Server) handleErrorReportCreate(w http.ResponseWriter, r *http.Request, u *User) {
	ip := s.clientIP(r)
	if !s.limiter.allow("error-report:"+ip, time.Second) {
		fail(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if ok, wait := s.authWindows.allow("error-report:"+ip, 10, 10*time.Minute); !ok {
		failTooMany(w, wait)
		return
	}
	var q struct {
		Message string `json:"message"`
		Comment string `json:"comment"`
		PageURL string `json:"pageUrl"`
		Image   string `json:"image"`
	}
	if !decodeLimit(w, r, &q, maxErrorReportBodySize) {
		return
	}
	message := strings.TrimSpace(q.Message)
	comment := strings.TrimSpace(q.Comment)
	pageURL := strings.TrimSpace(q.PageURL)
	if message == "" {
		fail(w, http.StatusBadRequest, "report_message_required")
		return
	}
	if runeLen(message) > maxErrorReportMessage {
		fail(w, http.StatusBadRequest, "report_message_too_long")
		return
	}
	if runeLen(comment) > maxErrorReportComment {
		fail(w, http.StatusBadRequest, "report_comment_too_long")
		return
	}
	if runeLen(pageURL) > maxErrorReportPageURL {
		fail(w, http.StatusBadRequest, "report_page_too_long")
		return
	}
	var image []byte
	var mime string
	if q.Image != "" {
		var ok bool
		image, mime, ok = parseDataURL(q.Image)
		if !ok {
			fail(w, http.StatusBadRequest, "invalid_image")
			return
		}
	}
	var userID *int64
	if u != nil {
		id := u.ID
		userID = &id
	}
	var imageBytes int
	if len(image) > 0 {
		imageBytes = len(image)
	}
	var id int64
	err := s.db.QueryRow(r.Context(),
		`INSERT INTO error_reports (user_id, message, comment, page_url, image, image_mime, image_bytes)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		userID, message, comment, pageURL, image, mime, imageBytes).Scan(&id)
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleAdminErrorReports(w http.ResponseWriter, r *http.Request, _ *User) {
	rows, err := s.db.Query(r.Context(),
		`SELECT e.id, e.user_id, COALESCE(u.last_name || ' ' || u.first_name || ' ' || u.middle_name, ''),
		        COALESCE(u.email, ''), COALESCE(u.role, ''), e.message, e.comment, e.page_url,
		        e.image_bytes, e.created_at, e.resolved_at
		 FROM error_reports e LEFT JOIN users u ON u.id = e.user_id
		 ORDER BY e.created_at DESC, e.id DESC LIMIT 500`)
	if err != nil {
		internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []errorReportDTO{}
	for rows.Next() {
		var e errorReportDTO
		if err := rows.Scan(&e.ID, &e.UserID, &e.UserName, &e.UserEmail, &e.UserRole, &e.Message, &e.Comment, &e.PageURL,
			&e.ImageBytes, &e.CreatedAt, &e.ResolvedAt); err != nil {
			internal(w, r, err)
			return
		}
		if e.ImageBytes > 0 {
			e.HasImage = true
			e.ImageURL = "/api/admin/error-reports/" + itoa(e.ID) + "/image"
		}
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleAdminErrorReportImage(w http.ResponseWriter, r *http.Request, _ *User) {
	var img []byte
	var mime string
	err := s.db.QueryRow(r.Context(),
		"SELECT image, image_mime FROM error_reports WHERE id = $1", pathID(r, "id")).Scan(&img, &mime)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (len(img) == 0 || !imageMimes[mime])) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", "inline")
	_, _ = w.Write(img)
}

func (s *Server) handleAdminErrorReportUpdate(w http.ResponseWriter, r *http.Request, _ *User) {
	var q struct {
		Resolved bool `json:"resolved"`
	}
	if !decodeLimit(w, r, &q, 1024) {
		return
	}
	tag, err := s.db.Exec(r.Context(),
		`UPDATE error_reports SET resolved_at = CASE WHEN $2 THEN COALESCE(resolved_at, now()) ELSE NULL END
		 WHERE id = $1`, pathID(r, "id"), q.Resolved)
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

func (s *Server) handleAdminErrorReportDelete(w http.ResponseWriter, r *http.Request, _ *User) {
	tag, err := s.db.Exec(r.Context(), "DELETE FROM error_reports WHERE id = $1", pathID(r, "id"))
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
