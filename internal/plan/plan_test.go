package plan

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/taichijma/mget/internal/apperr"
)

// fakeDownloader writes "img:<url>" or returns a configured error per URL.
type fakeDownloader struct {
	mu    sync.Mutex
	fail  map[string]error
	calls []string
}

func (f *fakeDownloader) Download(_ context.Context, url, path string) error {
	f.mu.Lock()
	f.calls = append(f.calls, url)
	err := f.fail[url]
	f.mu.Unlock()
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte("img:"+url), 0o644)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExecuteWritesSkipsAndDryRuns(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "old.nfo")
	fresh := filepath.Join(dir, "sub", "new.nfo")
	if err := os.WriteFile(existing, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	makePlan := func() *Plan {
		p := &Plan{}
		p.AddNFO(existing, "new")
		p.AddNFO(fresh, "new")
		p.Fail("Season 9", errors.New("boom"))
		return p
	}

	var log bytes.Buffer
	dry := (&Executor{DryRun: true, Log: &log}).Execute(context.Background(), makePlan())
	if len(dry.FilesSkipped) != 1 || len(dry.FilesPlanned) != 1 || len(dry.FilesWritten) != 0 || len(dry.Errors) != 1 {
		t.Fatalf("dry run report = %+v", dry)
	}
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("dry run must not write")
	}
	if !strings.Contains(log.String(), "[dry-run] Would write: "+fresh) || !strings.Contains(log.String(), "Skipped (exists): "+existing) {
		t.Fatalf("log = %s", log.String())
	}
	if dry.Summary() != "Dry run: 1 planned, 1 skipped, 1 errors" {
		t.Fatalf("summary = %q", dry.Summary())
	}

	real := (&Executor{}).Execute(context.Background(), makePlan())
	if len(real.FilesWritten) != 1 || read(t, fresh) != "new" || read(t, existing) != "old" {
		t.Fatalf("real report = %+v", real)
	}
	if real.Summary() != "Done: 1 written, 1 skipped, 1 errors" {
		t.Fatalf("summary = %q", real.Summary())
	}

	forced := (&Executor{Overwrite: true}).Execute(context.Background(), makePlan())
	if len(forced.FilesWritten) != 2 || read(t, existing) != "new" {
		t.Fatalf("forced report = %+v", forced)
	}
}

func TestExecuteDownloadsConcurrentlyInOrder(t *testing.T) {
	dir := t.TempDir()
	dl := &fakeDownloader{fail: map[string]error{"u2": errors.New("HTTP 404 Not Found")}}
	p := &Plan{}
	p.AddImage(filepath.Join(dir, "1.jpg"), "u1", "poster")
	p.AddNFO(filepath.Join(dir, "a.nfo"), "x")
	p.AddImage(filepath.Join(dir, "2.jpg"), "u2", "fanart")
	p.AddImage(filepath.Join(dir, "3.jpg"), "u3", "clearlogo")

	var log bytes.Buffer
	r := (&Executor{Downloader: dl, Concurrency: 3, Log: &log}).Execute(context.Background(), p)

	wantWritten := []string{filepath.Join(dir, "a.nfo"), filepath.Join(dir, "1.jpg"), filepath.Join(dir, "3.jpg")}
	if strings.Join(r.FilesWritten, "|") != strings.Join(wantWritten, "|") {
		t.Fatalf("written = %v, want NFOs first then images in plan order %v", r.FilesWritten, wantWritten)
	}
	if len(r.Errors) != 1 || r.Errors[0].File != filepath.Join(dir, "2.jpg") || r.Errors[0].Error != "HTTP 404 Not Found" {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if !strings.Contains(log.String(), "Failed: fanart - HTTP 404 Not Found") || !strings.Contains(log.String(), "Downloaded: poster -> ") {
		t.Fatalf("log = %s", log.String())
	}
}

func TestExecuteDryRunNeverDownloads(t *testing.T) {
	dl := &fakeDownloader{}
	p := &Plan{}
	p.AddImage(filepath.Join(t.TempDir(), "1.jpg"), "u1", "poster")
	var log bytes.Buffer
	r := (&Executor{Downloader: dl, DryRun: true, Log: &log}).Execute(context.Background(), p)
	if len(dl.calls) != 0 || len(r.FilesPlanned) != 1 {
		t.Fatalf("calls=%v report=%+v", dl.calls, r)
	}
	if !strings.Contains(log.String(), "[dry-run] Would download poster -> ") {
		t.Fatalf("log = %s", log.String())
	}
}

func TestReportSlicesAreNeverNil(t *testing.T) {
	r := (&Executor{}).Execute(context.Background(), &Plan{})
	if r.FilesWritten == nil || r.FilesSkipped == nil || r.Errors == nil {
		t.Fatal("JSON output requires [] rather than null")
	}
}

func TestPlanAccessors(t *testing.T) {
	p := &Plan{}
	p.AddImage("/a.jpg", "https://x/a.jpg", "poster")
	p.AddNFO("/a.nfo", "doc")
	items := p.Items()
	if len(items) != 2 || !items[0].IsImage() || items[0].URL() != "https://x/a.jpg" || items[1].IsImage() {
		t.Fatalf("items = %+v", items)
	}
	p.Fail("Season 1", errors.New("x"))
	if f := p.Failures(); len(f) != 1 || f[0].File != "Season 1" {
		t.Fatalf("failures = %+v", f)
	}
}

func TestHTTPDownloader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.jpg":
			_, _ = w.Write([]byte("jpeg"))
		case "/empty.jpg":
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	d := HTTPDownloader{Client: srv.Client()}
	ctx := context.Background()

	target := filepath.Join(dir, "nested", "ok.jpg")
	if err := d.Download(ctx, srv.URL+"/ok.jpg", target); err != nil {
		t.Fatal(err)
	}
	if read(t, target) != "jpeg" {
		t.Fatal("content mismatch")
	}

	err := d.Download(ctx, srv.URL+"/missing.jpg", filepath.Join(dir, "m.jpg"))
	if !apperr.Is(err, apperr.KindAPI) || err.Error() != "API error: HTTP 404 Not Found" {
		t.Fatalf("404 err = %v", err)
	}
	err = d.Download(ctx, srv.URL+"/empty.jpg", filepath.Join(dir, "e.jpg"))
	if !apperr.Is(err, apperr.KindAPI) || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("empty err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "e.jpg")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("empty download must not create the file")
	}

	srv.Close()
	if err := d.Download(ctx, srv.URL+"/ok.jpg?api_key=SECRET", filepath.Join(dir, "x.jpg")); !apperr.Is(err, apperr.KindNetwork) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("network err = %v", err)
	}
}
