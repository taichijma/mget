package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/taichijma/mget/internal/apperr"
)

// recordSleep returns a Sleep func that records delays instead of waiting.
func recordSleep(delays *[]time.Duration) func(context.Context, time.Duration) error {
	return func(ctx context.Context, d time.Duration) error {
		*delays = append(*delays, d)
		return ctx.Err()
	}
}

func newTestClient(delays *[]time.Duration) *http.Client {
	return &http.Client{Transport: &RetryTransport{
		MaxRetries: 3,
		Timeout:    2 * time.Second,
		UserAgent:  "mget/test",
		Sleep:      recordSleep(delays),
	}}
}

func TestRetriesServerErrorsThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	var delays []time.Duration
	resp, err := newTestClient(&delays).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" || calls.Load() != 3 {
		t.Fatalf("body=%q calls=%d", body, calls.Load())
	}
	if want := []time.Duration{500 * time.Millisecond, time.Second}; !equalDurations(delays, want) {
		t.Fatalf("delays = %v, want %v", delays, want)
	}
}

func TestHonoursRetryAfterWithCap(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	var delays []time.Duration
	resp, err := newTestClient(&delays).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if want := []time.Duration{2 * time.Second, maxRetryAfter}; !equalDurations(delays, want) {
		t.Fatalf("delays = %v, want %v", delays, want)
	}
}

func TestReturnsLastErrorResponseAfterRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	var delays []time.Duration
	resp, err := newTestClient(&delays).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || calls.Load() != 4 {
		t.Fatalf("status=%d calls=%d", resp.StatusCode, calls.Load())
	}
}

func TestDoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	var delays []time.Duration
	resp, err := newTestClient(&delays).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls.Load() != 1 || len(delays) != 0 {
		t.Fatalf("calls=%d delays=%v", calls.Load(), delays)
	}
}

func TestRetriesTransportErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()

	var delays []time.Duration
	_, err := newTestClient(&delays).Get(addr)
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if len(delays) != 3 {
		t.Fatalf("delays = %v, want 3 retries", delays)
	}
}

func TestStopsWhenContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := &http.Client{Transport: &RetryTransport{
		MaxRetries: 3,
		Sleep: func(context.Context, time.Duration) error {
			cancel()
			return context.Canceled
		},
	}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if _, err := client.Do(req); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestPerAttemptTimeoutCoversBody(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	client := &http.Client{Transport: &RetryTransport{Timeout: 50 * time.Millisecond}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestSetsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.UserAgent()
	}))
	defer srv.Close()
	var delays []time.Duration
	resp, err := newTestClient(&delays).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got != "mget/test" {
		t.Fatalf("user agent = %q", got)
	}
}

func TestNewClientValidatesProxy(t *testing.T) {
	if _, err := NewClient(Options{Proxy: "::bad"}); !apperr.Is(err, apperr.KindConfig) {
		t.Fatalf("err = %v", err)
	}
	if _, err := NewClient(Options{Proxy: "http://127.0.0.1:8080"}); err != nil {
		t.Fatal(err)
	}
}

func TestRedactStripsQuery(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://api.example.com/3/movie/1?api_key=SECRET", Err: errors.New("boom")}
	got := Redact(err).Error()
	if strings.Contains(got, "SECRET") || !strings.Contains(got, "/3/movie/1") {
		t.Fatalf("redacted = %q", got)
	}
	plain := errors.New("x")
	if Redact(plain) != plain {
		t.Fatal("non-url errors should pass through")
	}
}

func equalDurations(a, b []time.Duration) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
