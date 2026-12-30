// Package web holds the HTTP helpers, common routes and SPA handler shared by Studio and Hosting.
package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// MaxJSONBody is the default limit for JSON request bodies.
const MaxJSONBody = 1 << 20

// Router is the subset of http.ServeMux used to register routes.
type Router interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// RegisterCommon registers GET /healthz and GET /api/info. extra fields are added to /api/info.
func RegisterCommon(mux Router, version, mode string, extra map[string]any) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, _ *http.Request) {
		info := map[string]any{
			"name":    "audiobook",
			"version": version,
			"mode":    mode,
		}
		for k, v := range extra {
			info[k] = v
		}
		WriteJSON(w, http.StatusOK, info)
	})
}

// RegisterFallback ensures unknown API paths return JSON 404 and, when webFS is non-nil, serves the SPA.
func RegisterFallback(mux Router, webFS fs.FS) {
	// Unknown API paths never fall through to the single-page app.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if webFS != nil {
		mux.Handle("/", SPAHandler(webFS))
	}
}

// SecurityHeaders adds baseline response headers to every answer.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// SPAHandler serves files from webFS and falls back to index.html for client-side routes.
func SPAHandler(webFS fs.FS) http.Handler {
	files := http.FileServerFS(webFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(webFS, name); err == nil && !info.IsDir() {
			switch {
			case name == "sw.js":
				// The browser must always re-check the service worker for updates.
				w.Header().Set("Cache-Control", "no-cache")
			case name == "manifest.webmanifest":
				w.Header().Set("Content-Type", "application/manifest+json")
				w.Header().Set("Cache-Control", "no-cache")
			}
			if strings.HasPrefix(name, "assets/") {
				// Vite fingerprints everything under assets/, so it can be cached for good.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		// A missing file with an extension is a stale asset reference, not a client route.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(webFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

// WriteJSON encodes v as JSON with the given HTTP status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError sends a JSON object with an "error" field.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// DecodeJSON decodes up to MaxJSONBody bytes of JSON into v, rejecting unknown fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return DecodeUpTo(w, r, v, MaxJSONBody)
}

// DecodeUpTo decodes up to limit bytes of JSON into v, writing 400 on failure.
func DecodeUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	err := DecodeBody(w, r, v, limit)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid JSON body")
	}
	return err == nil
}

// DecodeBody decodes up to limit bytes of JSON into v, rejecting unknown fields.
func DecodeBody(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
