// Package httpx builds the single HTTP client shared by TMDB API calls and
// image downloads, with retries implemented as an http.RoundTripper.
package httpx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/taichijma/mget/internal/apperr"
)

const (
	defaultMaxRetries = 3
	maxRetryAfter     = 10 * time.Second
	connectTimeout    = 10 * time.Second
)

// Options configures NewClient.
type Options struct {
	// Timeout bounds each attempt, including reading the response body.
	Timeout time.Duration
	// Proxy is an explicit proxy URL. Empty falls back to the standard
	// HTTP_PROXY / HTTPS_PROXY / NO_PROXY environment variables.
	Proxy     string
	UserAgent string
	// Base replaces the underlying transport (tests route requests to a fake
	// server with it); Proxy is ignored when Base is set.
	Base http.RoundTripper
}

// NewClient returns a client whose transport retries transient failures.
// The client itself has no overall timeout: Options.Timeout is applied per
// attempt so that retries are not starved by an earlier slow attempt.
func NewClient(opts Options) (*http.Client, error) {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.DialContext = (&net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}).DialContext
	if opts.Proxy != "" {
		u, err := url.Parse(opts.Proxy)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return nil, apperr.New(apperr.KindConfig, "invalid network.proxy %q", opts.Proxy)
		}
		base.Proxy = http.ProxyURL(u)
	}
	var rt http.RoundTripper = base
	if opts.Base != nil {
		rt = opts.Base
	}
	return &http.Client{Transport: &RetryTransport{
		Base:       rt,
		MaxRetries: defaultMaxRetries,
		Timeout:    opts.Timeout,
		UserAgent:  opts.UserAgent,
	}}, nil
}

// RetryTransport retries connection errors, per-attempt timeouts, 429 and 5xx
// with exponential backoff, honouring Retry-After (capped at 10s). The last
// response is returned even when its status is an error; callers decide what
// it means.
type RetryTransport struct {
	Base       http.RoundTripper
	MaxRetries int
	Timeout    time.Duration
	UserAgent  string
	// Sleep waits between attempts; nil uses a context-aware timer.
	Sleep func(ctx context.Context, d time.Duration) error
}

func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	replayable := req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
	for attempt := 0; ; attempt++ {
		retriesLeft := replayable && attempt < t.MaxRetries
		resp, err := t.attempt(req)
		if err != nil {
			if !retriesLeft || req.Context().Err() != nil {
				return nil, err
			}
			if err := t.sleep(req.Context(), backoff(attempt)); err != nil {
				return nil, err
			}
			continue
		}
		if !retriesLeft || !retryableStatus(resp.StatusCode) {
			return resp, nil
		}
		delay, ok := retryAfter(resp.Header)
		if !ok {
			delay = backoff(attempt)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		if err := t.sleep(req.Context(), delay); err != nil {
			return nil, err
		}
	}
}

func (t *RetryTransport) attempt(req *http.Request) (*http.Response, error) {
	ctx, cancel := req.Context(), context.CancelFunc(func() {})
	if t.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, t.Timeout)
	}
	r := req.Clone(ctx)
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			cancel()
			return nil, err
		}
		r.Body = body
	}
	if t.UserAgent != "" && r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", t.UserAgent)
	}
	resp, err := t.base().RoundTrip(r)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

func (t *RetryTransport) base() http.RoundTripper {
	if t.Base != nil {
		return t.Base
	}
	return http.DefaultTransport
}

func (t *RetryTransport) sleep(ctx context.Context, d time.Duration) error {
	if t.Sleep != nil {
		return t.Sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// cancelOnClose keeps the per-attempt context alive until the body is consumed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func retryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func backoff(attempt int) time.Duration {
	return 500 * time.Millisecond << attempt
}

func retryAfter(h http.Header) (time.Duration, bool) {
	secs, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || secs < 0 {
		return 0, false
	}
	return min(time.Duration(secs)*time.Second, maxRetryAfter), true
}

// Redact strips the query string from a *url.Error so that an API key passed
// as a query parameter never reaches logs or terminal output.
func Redact(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	shown := "(redacted)"
	if u, perr := url.Parse(ue.URL); perr == nil {
		u.RawQuery = ""
		shown = u.Redacted()
	}
	return &url.Error{Op: ue.Op, URL: shown, Err: ue.Err}
}
