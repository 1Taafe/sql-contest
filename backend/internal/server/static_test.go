package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticHandlerUsesPrecompressedAsset(t *testing.T) {
	raw := []byte(strings.Repeat("console.log('sql');\n", 100))
	var compressed strings.Builder
	zw := gzip.NewWriter(&compressed)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	gz := compressed.String()

	h := &staticHandler{files: fstest.MapFS{
		"assets/app.js":    {Data: raw},
		"assets/app.js.gz": {Data: []byte(gz)},
	}}
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("precompressed response: status=%d headers=%v", rec.Code, rec.Header())
	}
	if rec.Header().Get("Content-Length") != itoa(int64(len(gz))) {
		t.Fatalf("Content-Length = %q, want %d", rec.Header().Get("Content-Length"), len(gz))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("open gzip: %v", err)
	}
	got, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(got) != string(raw) {
		t.Fatalf("decoded body mismatch: err=%v len=%d", err, len(got))
	}
}
