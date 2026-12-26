package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPerDBMSDiagramsIntegration(t *testing.T) {
	pool := testDB(t)
	ctx := context.Background()
	s := &Server{db: pool}
	name := fmt.Sprintf("diagram-test-%d", time.Now().UnixNano())
	img := []byte("oracle-diagram-bytes")
	admin := &User{ID: 1, Role: RoleAdmin}
	body := map[string]any{
		"name":        name,
		"description": "per-dbms diagrams",
		"diagramMode": "per-dbms",
		"diagrams": map[string]any{
			"postgres": map[string]any{
				"diagramType":    "mermaid",
				"diagramMermaid": "erDiagram\n  A ||--o{ B : has",
			},
			"oracle": map[string]any{
				"diagramType":  "image",
				"diagramImage": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img),
			},
		},
		"scripts": map[string]string{},
	}
	rec := invokeHandler(s.handleSchemaSave, admin, http.MethodPost, "/api/admin/schemas", jsonBody(t, body))
	if rec.Code != http.StatusOK {
		t.Fatalf("create per-dbms schema: status %d, body %s", rec.Code, rec.Body.String())
	}
	var saved schemaDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode saved schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM contests WHERE schema_id = $1", saved.ID)
		_, _ = pool.Exec(context.Background(), "DELETE FROM db_schemas WHERE id = $1", saved.ID)
	})
	if saved.DiagramMode != "per-dbms" {
		t.Fatalf("diagramMode = %q, want per-dbms", saved.DiagramMode)
	}
	if d := saved.Diagrams["postgres"]; d.DiagramType != "mermaid" || !strings.Contains(d.DiagramMermaid, "A ||--o{ B") {
		t.Fatalf("postgres diagram = %+v", d)
	}
	if d := saved.Diagrams["oracle"]; d.DiagramType != "image" || !strings.Contains(d.ImageURL, "dbms=oracle") {
		t.Fatalf("oracle diagram = %+v", d)
	}

	// Per-DBMS images are served by ?dbms= and follow the same contest access rules.
	imageReq := func(u *User, dbms string) *http.Response {
		t.Helper()
		rec := invokeHandler(s.handleSchemaImage, u, http.MethodGet,
			fmt.Sprintf("/api/schemas/%d/image?dbms=%s", saved.ID, dbms), "", "id", fmt.Sprint(saved.ID))
		return rec.Result()
	}
	if res := imageReq(admin, "oracle"); res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("admin oracle image: status %d, content-type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res := imageReq(admin, "postgres"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("postgres image should be absent: status %d", res.StatusCode)
	}
	participant := &User{ID: 999999, Role: RoleParticipant}
	if res := imageReq(participant, "oracle"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("participant image before contest: status %d, want %d", res.StatusCode, http.StatusNotFound)
	}
	var contestID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO contests (title, schema_id, starts_at, ends_at, is_published)
		 VALUES ($1, $2, now() - interval '1 hour', now() + interval '1 hour', true) RETURNING id`,
		name+" contest", saved.ID).Scan(&contestID); err != nil {
		t.Fatalf("insert contest: %v", err)
	}
	if res := imageReq(participant, "oracle"); res.StatusCode != http.StatusOK {
		t.Fatalf("participant image in running contest: status %d", res.StatusCode)
	}
	rec = invokeHandler(s.handleSchemaImage, participant, http.MethodGet,
		fmt.Sprintf("/api/schemas/%d/image?dbms=oracle", saved.ID), "", "id", fmt.Sprint(saved.ID))
	if !bytes.Equal(rec.Body.Bytes(), img) {
		t.Fatalf("participant oracle image body = %q", rec.Body.Bytes())
	}
	if _, err := pool.Exec(ctx, "DELETE FROM contests WHERE id = $1", contestID); err != nil {
		t.Fatal(err)
	}
	if res := imageReq(participant, "oracle"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("participant image after contest: status %d, want %d", res.StatusCode, http.StatusNotFound)
	}

	// Switching back to the common diagram keeps per-DBMS diagrams for a later edit.
	body = map[string]any{
		"name":           name,
		"description":    "common diagram",
		"diagramMode":    "single",
		"diagramType":    "mermaid",
		"diagramMermaid": "erDiagram\n  X {}",
		"scripts":        map[string]string{},
	}
	rec = invokeHandler(s.handleSchemaSave, admin, http.MethodPut, "/api/admin/schemas/x", jsonBody(t, body), "id", fmt.Sprint(saved.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("save single diagram: status %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode updated schema: %v", err)
	}
	if saved.DiagramMode != "single" || saved.DiagramType != "mermaid" || saved.Diagrams["oracle"].DiagramType != "image" {
		t.Fatalf("updated schema = %+v", saved)
	}
}
