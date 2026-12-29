package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipAPIJSONResponses(t *testing.T) {
	handler := gzipAPI(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"message": strings.Repeat("данные ", 200)})
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/contests", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("json gzip response: status=%d headers=%v", rec.Code, rec.Header())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("open gzip body: %v", err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	_ = zr.Close()
	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &body); err != nil || body.Message != strings.Repeat("данные ", 200) {
		t.Fatalf("decoded gzip body = %q, err = %v", data, err)
	}

	// Without gzip support the same response stays plain JSON.
	req = httptest.NewRequest(http.MethodGet, "/api/contests", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("unexpected encoding without Accept-Encoding: %q", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Body.String(), "данные") {
		t.Fatalf("plain JSON body = %q", rec.Body.String())
	}
}

func TestGzipAPISkipsBinaryResponses(t *testing.T) {
	handler := gzipAPI(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10})
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/proctor/snapshots/1", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 6 {
		t.Fatalf("binary response: status=%d headers=%v len=%d", rec.Code, rec.Header(), rec.Body.Len())
	}
}
