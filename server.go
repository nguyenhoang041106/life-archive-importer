package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed web
var web embed.FS

type Server struct {
	app     *App
	handler http.Handler
	stay    stay
}

const policy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// NewServer serves the page and its data. host is the only address it answers
// to, so another website cannot reach the chats through the browser.
func NewServer(host string, a *App) *Server {
	s := &Server{app: a}
	pages, _ := fs.Sub(web, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("GET /api/stay", s.stay.serve)
	mux.HandleFunc("GET /api/step", func(w http.ResponseWriter, _ *http.Request) { send(w, a.Step(), nil) })
	mux.HandleFunc("GET /api/state", s.one(func(*http.Request) (any, error) { return a.State() }))
	mux.HandleFunc("GET /api/search", s.one(func(r *http.Request) (any, error) { return a.Search(r.URL.Query().Get("q")), nil }))
	mux.HandleFunc("GET /api/chat", s.one(func(r *http.Request) (any, error) { return a.Chat(r.URL.Query().Get("key")) }))
	mux.HandleFunc("POST /api/look", s.one(func(r *http.Request) (any, error) {
		q, err := body[Ask](r)
		if err != nil {
			return nil, err
		}
		return a.Look(q)
	}))
	mux.HandleFunc("POST /api/plan", s.one(func(r *http.Request) (any, error) {
		q, err := body[Ask](r)
		if err != nil {
			return nil, err
		}
		return a.Plan(q)
	}))
	mux.HandleFunc("POST /api/import", s.one(func(r *http.Request) (any, error) {
		q, err := body[struct{ Number int }](r)
		if err != nil {
			return nil, err
		}
		return a.Import(q.Number)
	}))
	mux.HandleFunc("POST /api/undo", s.one(func(r *http.Request) (any, error) {
		q, err := body[struct{ Latest bool }](r)
		if err != nil {
			return nil, err
		}
		return a.Undo(q.Latest)
	}))
	mux.HandleFunc("POST /api/show", s.one(func(r *http.Request) (any, error) {
		q, err := body[struct{ What string }](r)
		if err != nil {
			return nil, err
		}
		return true, a.Show(q.What)
	}))
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != host || strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-Importer") != "1" {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// one lets requests use the app one after the other.
func (s *Server) one(do func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.app.mu.Lock()
		defer s.app.mu.Unlock()
		value, err := do(r)
		send(w, value, err)
	}
}

func body[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<20)).Decode(&v); err != nil {
		return v, errors.New("the page sent something that cannot be read")
	}
	return v, nil
}

func send(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch {
	case errors.Is(err, errOldPreview):
		w.WriteHeader(http.StatusConflict)
	case err != nil:
		w.WriteHeader(http.StatusBadRequest)
	}
	if err != nil {
		value = map[string]string{"Error": err.Error()}
	}
	json.NewEncoder(w).Encode(value)
}
