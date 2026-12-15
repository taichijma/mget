// Package tmdbtest provides recorded TMDB responses and a fake TMDB API and
// image CDN for tests. Production code must not import it.
//
// Fixtures live in testdata/ and are named after the API path with "/"
// replaced by "_"; a language-specific variant adds "@<language>", e.g.
// "tv_1396_season_1@en.json" answers /3/tv/1396/season/1?language=en.
package tmdbtest

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

//go:embed testdata/*.json
var fixtures embed.FS

// Fixture returns the raw bytes of testdata/<name>.json.
func Fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := fixtures.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return data
}

// Decode unmarshals fixture name into out.
func Decode(t testing.TB, name string, out any) {
	t.Helper()
	if err := json.Unmarshal(Fixture(t, name), out); err != nil {
		t.Fatalf("decode fixture %s: %v", name, err)
	}
}

// ImageBody is the fake body served for an image path.
func ImageBody(path string) string { return "IMG:" + path }

// Server is a fake TMDB API (under /3/) and image CDN (under /t/p/).
type Server struct {
	*httptest.Server

	mu        sync.Mutex
	requests  []*url.URL
	overrides map[string]http.HandlerFunc
}

// NewServer starts a fake server that is closed when the test ends.
func NewServer(t testing.TB) *Server {
	s := &Server{overrides: map[string]http.HandlerFunc{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// APIBaseURL is the value to use as tmdb.Settings.BaseURL.
func (s *Server) APIBaseURL() string { return s.URL + "/3" }

// Handle overrides the response for an exact request path (e.g. "/3/tv/1/season/2").
func (s *Server) Handle(path string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.overrides[path] = h
}

// Fail makes path answer with status and a TMDB-style error body.
func (s *Server) Fail(path string, status int) {
	s.Handle(path, func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, status, http.StatusText(status))
	})
}

// Requests returns a copy of every request URL received so far.
func (s *Server) Requests() []*url.URL {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*url.URL(nil), s.requests...)
}

// RequestPaths returns path?language for every API request, in arrival order.
func (s *Server) RequestPaths() []string {
	var out []string
	for _, u := range s.Requests() {
		if strings.HasPrefix(u.Path, "/3/") {
			out = append(out, u.Path+"?language="+u.Query().Get("language"))
		}
	}
	return out
}

// Transport routes every request, whatever its host, to this server. Use it
// to exercise production URLs (api.themoviedb.org, image.tmdb.org) offline.
func (s *Server) Transport() http.RoundTripper {
	target, _ := url.Parse(s.URL)
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
		return http.DefaultTransport.RoundTrip(r)
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL)
	override := s.overrides[r.URL.Path]
	s.mu.Unlock()

	switch {
	case override != nil:
		override(w, r)
	case strings.HasPrefix(r.URL.Path, "/t/p/"):
		_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/t/p/"), "/")
		_, _ = fmt.Fprint(w, ImageBody("/"+path))
	case strings.HasPrefix(r.URL.Path, "/3/"):
		s.serveAPI(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("api_key") == "" && r.Header.Get("Authorization") == "" {
		writeError(w, http.StatusUnauthorized, "Invalid API key: You must be granted a valid key.")
		return
	}
	base := strings.ReplaceAll(strings.Trim(strings.TrimPrefix(r.URL.Path, "/3/"), "/"), "/", "_")
	candidates := []string{base}
	if lang := r.URL.Query().Get("language"); lang != "" {
		candidates = []string{base + "@" + lang, base}
	}
	for _, name := range candidates {
		data, err := fixtures.ReadFile("testdata/" + name + ".json")
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
			return
		}
		if !errors.Is(err, fs.ErrNotExist) {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeError(w, http.StatusNotFound, "The resource you requested could not be found.")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "status_code": status, "status_message": msg})
}
