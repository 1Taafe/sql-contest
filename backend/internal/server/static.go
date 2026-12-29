package server

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"sqlcontest/internal/web"
)

type staticHandler struct {
	files fs.FS
	gz    sync.Map // file name -> gzipped content, compressed once on first use
}

func newStaticHandler() http.Handler {
	sub, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	return &staticHandler{files: sub}
}

func contentType(name string) string {
	switch ext := path.Ext(name); ext {
	case ".woff2":
		return "font/woff2"
	case ".ico":
		return "image/x-icon"
	case ".map":
		return "application/json"
	default:
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
		return "application/octet-stream"
	}
}

func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".css", ".html", ".svg", ".json", ".map", ".txt":
		return true
	}
	return false
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	body, err := fs.ReadFile(h.files, name)
	if err != nil {
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		// Any other path is a client-side route: serve the application shell.
		name = "index.html"
		if body, err = fs.ReadFile(h.files, name); err != nil {
			http.Error(w, "frontend is not built", http.StatusNotFound)
			return
		}
	}
	hdr := w.Header()
	hdr.Set("Content-Type", contentType(name))
	if strings.HasPrefix(name, "assets/") {
		hdr.Set("Cache-Control", "public, max-age=31536000, immutable") // file names contain content hashes
	} else {
		hdr.Set("Cache-Control", "no-cache")
	}
	if compressible(name) && len(body) > 1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		gz, ok := h.gz.Load(name)
		if !ok {
			// Production builds ship precompressed .gz files next to assets.
			// The in-memory fallback still supports a plain local build.
			if pre, err := fs.ReadFile(h.files, name+".gz"); err == nil && len(pre) > 0 {
				gz = pre
			} else {
				var buf bytes.Buffer
				zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
				_, _ = zw.Write(body)
				_ = zw.Close()
				gz = buf.Bytes()
			}
			h.gz.Store(name, gz)
		}
		body = gz.([]byte)
		hdr.Set("Content-Encoding", "gzip")
		hdr.Set("Vary", "Accept-Encoding")
	}
	hdr.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}
