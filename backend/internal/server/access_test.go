package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSchemaImageIsHiddenAfterContestEnds(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	img := []byte("schema-diagram-bytes")
	var schemaID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO db_schemas (name, diagram_type, diagram_image, diagram_mime)
		 VALUES ($1, 'image', $2, 'image/png') RETURNING id`, fmt.Sprintf("access-test-%d", time.Now().UnixNano()), img).Scan(&schemaID); err != nil {
		t.Fatalf("insert schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE schema_id = $1", schemaID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM db_schemas WHERE id = $1", schemaID)
	})
	contestID := func(starts, ends time.Duration) int64 {
		var id int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO contests (title, schema_id, starts_at, ends_at, is_published)
			 VALUES ('access test', $1, now() + $2::interval, now() + $3::interval, true) RETURNING id`,
			schemaID, starts.String(), ends.String()).Scan(&id); err != nil {
			t.Fatalf("insert contest: %v", err)
		}
		return id
	}
	s := &Server{db: pool}
	participant := &User{ID: 1, Role: RoleParticipant}
	admin := &User{ID: 2, Role: RoleAdmin}
	request := func(u *User) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/schemas/%d/image", schemaID), nil)
		req.SetPathValue("id", fmt.Sprint(schemaID))
		s.handleSchemaImage(rec, req, u)
		return rec
	}

	finished := contestID(-2*time.Hour, -time.Minute)
	if rec := request(participant); rec.Code != http.StatusNotFound {
		t.Fatalf("finished contest image: status %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec := request(admin); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatalf("staff image after contest: status %d, body %q", rec.Code, rec.Body.Bytes())
	}

	// A running contest opens the image to participants; deleting it closes access again.
	running := contestID(-time.Hour, time.Hour)
	if rec := request(participant); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatalf("running contest image: status %d, body %q", rec.Code, rec.Body.Bytes())
	} else if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("participant image Cache-Control %q, want private, no-store", cc)
	}
	for _, id := range []int64{finished, running} {
		if _, err := pool.Exec(ctx, "DELETE FROM contests WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	if rec := request(participant); rec.Code != http.StatusNotFound {
		t.Fatalf("image without a contest: status %d, want %d", rec.Code, http.StatusNotFound)
	}
}
