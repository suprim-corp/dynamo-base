// Package adminui serves the embedded DynamoBase administration SPA.
package adminui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// BasePath is the URL prefix under which the admin SPA is served.
const BasePath = "/_/"

// ContentSecurityPolicy allows same-origin scripts, styles and API calls while
// blocking inline code, plugins and third-party resources.
const ContentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

//go:embed all:dist
var defaultFS embed.FS

// ErrMissingIndex is returned when the embedded build lacks index.html.
var ErrMissingIndex = errors.New("adminui: embedded build has no index.html")

type asset struct {
	name        string
	data        []byte
	etag        string
	contentType string
}

type handler struct {
	assets map[string]asset
	index  asset
}

// Handler returns the HTTP handler for the embedded production build.
func Handler() http.Handler {
	sub, err := fs.Sub(defaultFS, "dist")
	if err != nil {
		panic(err)
	}
	h, err := New(sub)
	if err != nil {
		panic(err)
	}
	return h
}

// New builds a handler from a filesystem containing the built SPA
// (index.html and hashed assets).
func New(fsys fs.FS) (http.Handler, error) {
	h := &handler{assets: make(map[string]asset)}
	err := fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		data, readErr := fs.ReadFile(fsys, name)
		if readErr != nil {
			return readErr
		}
		sum := sha256.Sum256(data)
		a := asset{
			name:        name,
			data:        data,
			etag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
			contentType: contentType(name),
		}
		h.assets[name] = a
		if name == "index.html" {
			h.index = a
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if h.index.data == nil {
		return nil, ErrMissingIndex
	}
	return h, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Content-Security-Policy", ContentSecurityPolicy)
	header.Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		header.Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !strings.HasPrefix(r.URL.Path, BasePath) {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, BasePath)
	if rel == "" {
		h.serve(w, r, h.index)
		return
	}
	if strings.HasSuffix(rel, "/") {
		trimmed := strings.TrimSuffix(rel, "/")
		if trimmed == "assets" || strings.HasPrefix(trimmed, "assets/") ||
			path.Ext(trimmed) != "" || !validPath(trimmed) {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, h.index)
		return
	}
	if !validPath(rel) {
		http.NotFound(w, r)
		return
	}
	if a, ok := h.assets[rel]; ok {
		h.serve(w, r, a)
		return
	}
	if rel == "assets" || strings.HasPrefix(rel, "assets/") || path.Ext(rel) != "" {
		http.NotFound(w, r)
		return
	}
	h.serve(w, r, h.index)
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request, a asset) {
	header := w.Header()
	header.Set("Content-Type", a.contentType)
	header.Set("ETag", a.etag)
	if strings.HasPrefix(a.name, "assets/") {
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, a.name, time.Time{}, bytes.NewReader(a.data))
}

func validPath(rel string) bool {
	if strings.ContainsAny(rel, "\\\x00") {
		return false
	}
	for segment := range strings.SplitSeq(rel, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func contentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	}
	if detected := mime.TypeByExtension(path.Ext(name)); detected != "" {
		return detected
	}
	return "application/octet-stream"
}
