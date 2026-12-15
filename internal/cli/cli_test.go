package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/0xtaichim/mget/internal/tmdbtest"
)

// harness runs the CLI end to end against a fake TMDB server, with an
// isolated config file and captured output.
type harness struct {
	t      *testing.T
	srv    *tmdbtest.Server
	env    map[string]string
	config string
}

type result struct {
	code   int
	stdout string
	stderr string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.toml")
	return &harness{
		t:      t,
		srv:    tmdbtest.NewServer(t),
		config: cfg,
		env:    map[string]string{"MGET_CONFIG": cfg, "TMDB_API_KEY": "test-key"},
	}
}

func (h *harness) run(args ...string) result {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, Env{
		Stdout:    &stdout,
		Stderr:    &stderr,
		Getenv:    func(k string) string { return h.env[k] },
		Now:       func() time.Time { return time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC) },
		Transport: h.srv.Transport(),
		Version:   "test",
	})
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func (h *harness) mustRun(args ...string) result {
	h.t.Helper()
	r := h.run(args...)
	if r.code != 0 {
		h.t.Fatalf("mget %v exited %d\nstderr:\n%s", args, r.code, r.stderr)
	}
	return r
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestSearchMovieJSON(t *testing.T) {
	h := newHarness(t)
	r := h.mustRun("search", "The Matrix", "--year", "1999")

	want := `{
  "results": [
    {
      "id": 603,
      "title": "黑客帝国",
      "original_title": "The Matrix",
      "year": "1999",
      "overview": "尼奥……",
      "poster_url": "https://image.tmdb.org/t/p/w500/p603.jpg",
      "vote_average": 8.2
    },
    {
      "id": 9999,
      "title": "无日期",
      "original_title": "No Date",
      "year": null,
      "overview": "",
      "poster_url": null,
      "vote_average": null
    }
  ],
  "total_results": 2
}
`
	if r.stdout != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", r.stdout, want)
	}
	q := h.srv.Requests()[0].Query()
	if q.Get("language") != "zh-CN" || q.Get("year") != "1999" {
		t.Fatalf("query = %v", q)
	}
}

func TestSearchTVWithLanguage(t *testing.T) {
	h := newHarness(t)
	r := h.mustRun("search", "Breaking Bad", "-t", "tv", "-l", "en", "-y", "2008")
	var out searchOutput
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatal(err)
	}
	if out.Results[0].ID != 1396 || *out.Results[0].Year != "2008" {
		t.Fatalf("out = %+v", out)
	}
	u := h.srv.Requests()[0]
	if u.Path != "/3/search/tv" || u.Query().Get("language") != "en" || u.Query().Get("first_air_date_year") != "2008" {
		t.Fatalf("request = %s", u)
	}
}

func TestSearchNoResultsExitsOne(t *testing.T) {
	h := newHarness(t)
	h.srv.Handle("/3/search/movie", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"total_results":0,"results":[]}`))
	})
	r := h.run("search", "zzz")
	if r.code != 1 || !strings.Contains(r.stderr, "Not found: No results found for 'zzz'") || r.stdout != "" {
		t.Fatalf("result = %+v", r)
	}
}

func TestMissingAPIKeyExitsThree(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "TMDB_API_KEY")
	for _, args := range [][]string{
		{"search", "x"},
		{"fetch", "movie", "--id", "603", "-o", filepath.Join(t.TempDir(), "x.mkv")},
	} {
		if r := h.run(args...); r.code != 3 || !strings.Contains(r.stderr, "TMDB API key not set") {
			t.Fatalf("%v: result = %+v", args, r)
		}
	}
	if len(h.srv.Requests()) != 0 {
		t.Fatal("no request should be sent without a key")
	}
}

func TestAPIKeyFromConfigFile(t *testing.T) {
	h := newHarness(t)
	delete(h.env, "TMDB_API_KEY")
	h.mustRun("config", "set", "tmdb.api_key", "file-key")
	h.mustRun("search", "x")
	if got := h.srv.Requests()[0].Query().Get("api_key"); got != "file-key" {
		t.Fatalf("api_key = %q", got)
	}
}

func TestTMDBErrorsExitTwo(t *testing.T) {
	h := newHarness(t)
	h.srv.Fail("/3/search/movie", http.StatusUnauthorized)
	r := h.run("search", "x")
	if r.code != 2 || !strings.Contains(r.stderr, "API error: TMDB API error 401 Unauthorized") {
		t.Fatalf("result = %+v", r)
	}
}

func TestFetchMovieEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.mustRun("config", "set", "defaults.image_language", "zh")
	dir := t.TempDir()
	media := filepath.Join(dir, "The Matrix (1999).mkv")

	r := h.mustRun("fetch", "movie", "--id", "603", "-o", media, "--format", "json")

	wantFiles := []string{
		"The Matrix (1999)-clearlogo.png",
		"The Matrix (1999)-fanart.jpg",
		"The Matrix (1999)-poster.jpg",
		"The Matrix (1999).nfo",
	}
	if got := listFiles(t, dir); !reflect.DeepEqual(got, wantFiles) {
		t.Fatalf("files = %v", got)
	}
	if got := readFile(t, filepath.Join(dir, "The Matrix (1999)-poster.jpg")); got != tmdbtest.ImageBody("/poster-zh.jpg") {
		t.Fatalf("poster body = %q", got)
	}
	nfo := readFile(t, filepath.Join(dir, "The Matrix (1999).nfo"))
	for _, want := range []string{"<title>黑客帝国</title>", "<overview>黑客帝国三部曲。</overview>", "<dateadded>2024-01-02 03:04:05</dateadded>"} {
		if !strings.Contains(nfo, want) {
			t.Errorf("nfo missing %s", want)
		}
	}

	var out struct {
		ID           int64    `json:"id"`
		Title        string   `json:"title"`
		FilesWritten []string `json:"files_written"`
		FilesSkipped []string `json:"files_skipped"`
		FilesPlanned []string `json:"files_planned"`
		Errors       []any    `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("%v\n%s", err, r.stdout)
	}
	if out.ID != 603 || out.Title != "黑客帝国" || len(out.FilesWritten) != 4 || out.FilesSkipped == nil || out.Errors == nil || out.FilesPlanned != nil {
		t.Fatalf("json = %s", r.stdout)
	}
	if !strings.Contains(r.stderr, "Done: 4 written, 0 skipped, 0 errors") {
		t.Fatalf("stderr = %s", r.stderr)
	}

	again := h.mustRun("fetch", "movie", "--id", "603", "-o", media)
	if !strings.Contains(again.stderr, "Done: 0 written, 4 skipped, 0 errors") || again.stdout != "" {
		t.Fatalf("rerun = %+v", again)
	}

	_ = os.WriteFile(filepath.Join(dir, "The Matrix (1999).nfo"), []byte("stale"), 0o644)
	h.mustRun("fetch", "movie", "--id", "603", "-o", media, "--force", "--no-images")
	if readFile(t, filepath.Join(dir, "The Matrix (1999).nfo")) == "stale" {
		t.Fatal("--force should overwrite the NFO")
	}
}

func TestFetchMovieDryRunWritesNothing(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	r := h.mustRun("fetch", "movie", "--id", "603", "-o", filepath.Join(dir, "m.mkv"), "--dry-run", "--format", "json", "--image-size", "w500")
	if files := listFiles(t, dir); len(files) != 0 {
		t.Fatalf("dry run wrote %v", files)
	}
	var out struct {
		FilesPlanned []string `json:"files_planned"`
	}
	_ = json.Unmarshal([]byte(r.stdout), &out)
	if len(out.FilesPlanned) != 4 || !strings.Contains(r.stderr, "Dry run: 4 planned") {
		t.Fatalf("result = %+v", r)
	}
	if !strings.Contains(r.stderr, "[dry-run] Would download poster -> ") {
		t.Fatalf("stderr = %s", r.stderr)
	}
	for _, u := range h.srv.Requests() {
		if strings.HasPrefix(u.Path, "/t/p/") {
			t.Fatal("dry run must not download images")
		}
	}
}

func TestFetchMovieDefaultOverwriteFromConfig(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	nfoPath := filepath.Join(dir, "m.nfo")
	_ = os.WriteFile(nfoPath, []byte("old"), 0o644)
	h.mustRun("config", "set", "defaults.overwrite", "true")
	h.mustRun("fetch", "movie", "--id", "603", "-o", filepath.Join(dir, "m.mkv"), "--no-images")
	if readFile(t, nfoPath) == "old" {
		t.Fatal("defaults.overwrite=true should overwrite")
	}
}

func TestFetchMovieNotFoundExitsOne(t *testing.T) {
	h := newHarness(t)
	r := h.run("fetch", "movie", "--id", "1", "-o", filepath.Join(t.TempDir(), "m.mkv"))
	if r.code != 1 || !strings.Contains(r.stderr, "Resource not found on TMDB: /movie/1") {
		t.Fatalf("result = %+v", r)
	}
}

func TestFetchTVEndToEnd(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	for _, f := range []string{"Season 1/BB S01E01.mkv", "Season 1/BB S01E02.mkv", "Season 2/BB S02E01.mkv"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, nil, 0o644)
	}

	r := h.mustRun("fetch", "tv", "--id", "1396", "-o", dir)
	want := []string{
		"Season 1/BB S01E01.jpg", "Season 1/BB S01E01.mkv", "Season 1/BB S01E01.nfo",
		"Season 1/BB S01E02.jpg", "Season 1/BB S01E02.mkv", "Season 1/BB S01E02.nfo",
		"Season 2/BB S02E01.jpg", "Season 2/BB S02E01.mkv", "Season 2/BB S02E01.nfo",
		"clearlogo.png", "fanart.jpg", "poster.jpg",
		"season01-poster.jpg", "season02-poster.jpg", "tvshow.nfo",
	}
	if got := listFiles(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("files:\n%s", strings.Join(got, "\n"))
	}
	ep := readFile(t, filepath.Join(dir, "Season 1", "BB S01E01.nfo"))
	if !strings.Contains(ep, "<originaltitle>Pilot</originaltitle>") {
		t.Fatalf("episode nfo:\n%s", ep)
	}
	if !strings.Contains(r.stderr, "Season 1: no local file for E03, skipping") {
		t.Fatalf("stderr = %s", r.stderr)
	}
	if strings.Contains(r.stderr, "test-key") {
		t.Fatal("API key leaked into output")
	}
}

func TestFetchTVPartialFailureExitsFive(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "S01E01.mkv"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "S02E01.mkv"), nil, 0o644)
	h.srv.Fail("/3/tv/1396/season/2", http.StatusNotFound)
	h.srv.Fail("/t/p/original/s01e01.jpg", http.StatusNotFound)

	r := h.run("fetch", "tv", "--id", "1396", "-o", dir, "--format", "json")
	if r.code != 5 || !strings.Contains(r.stderr, "Error: 2 item(s) failed") {
		t.Fatalf("result = %+v", r)
	}
	var out struct {
		Errors []struct{ File, Error string } `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Errors) != 2 || out.Errors[0].File != "Season 2" || out.Errors[1].Error != "API error: HTTP 404 Not Found" {
		t.Fatalf("errors = %+v", out.Errors)
	}
	if _, err := os.Stat(filepath.Join(dir, "S01E01.nfo")); err != nil {
		t.Fatal("successful files must still be written")
	}
}

func TestFetchTVSeasonFlag(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "S00E01.mkv"), nil, 0o644)
	h.mustRun("fetch", "tv", "--id", "1396", "-o", dir, "--season", "0", "--no-images")
	if got := listFiles(t, dir); !reflect.DeepEqual(got, []string{"S00E01.mkv", "S00E01.nfo"}) {
		t.Fatalf("files = %v", got)
	}
}

func TestFetchTVMissingDirectoryExitsFour(t *testing.T) {
	h := newHarness(t)
	r := h.run("fetch", "tv", "--id", "1396", "-o", filepath.Join(t.TempDir(), "nope"))
	if r.code != 4 || !strings.Contains(r.stderr, "Directory not found") {
		t.Fatalf("result = %+v", r)
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	h := newHarness(t)
	cases := [][]string{
		{"search"},
		{"search", "x", "--type", "anime"},
		{"search", "x", "--bogus"},
		{"fetch", "movie", "--id", "1"},
		{"fetch", "movie", "--id", "abc", "-o", "x.mkv"},
		{"fetch", "movie", "--id", "1", "-o", "x.mkv", "--no-images", "--images-only"},
		{"fetch", "movie", "--id", "1", "-o", "x.mkv", "--format", "yaml"},
		{"fetch", "tv", "--id", "1", "-o", ".", "--season", "-1"},
		{"config", "get", "nope"},
		{"nonexistent"},
	}
	for _, args := range cases {
		if r := h.run(args...); r.code != 2 || !strings.HasPrefix(r.stderr, "Error: ") {
			t.Errorf("%v: code=%d stderr=%q", args, r.code, r.stderr)
		}
	}
	if len(h.srv.Requests()) != 0 {
		t.Fatal("usage errors must not hit the network")
	}
}

func TestConfigCommands(t *testing.T) {
	h := newHarness(t)
	h.env["TMDB_API_KEY"] = "env-key"

	r := h.mustRun("config", "path")
	if strings.TrimSpace(r.stdout) != h.config {
		t.Fatalf("path = %q", r.stdout)
	}

	r = h.mustRun("config", "set", "defaults.language", "en")
	if !strings.Contains(r.stderr, "Set defaults.language = en") {
		t.Fatalf("stderr = %q", r.stderr)
	}
	if got := strings.TrimSpace(h.mustRun("config", "get", "defaults.language").stdout); got != "en" {
		t.Fatalf("get = %q", got)
	}

	r = h.mustRun("config", "set", "tmdb.api_key", "file-key")
	if !strings.Contains(r.stderr, "Set tmdb.api_key = ********") || strings.Contains(r.stderr, "file-key") {
		t.Fatalf("set must mask the key: %q", r.stderr)
	}
	if got := strings.TrimSpace(h.mustRun("config", "get", "tmdb.api_key").stdout); got != "env-key" {
		t.Fatalf("env must override file on get, got %q", got)
	}

	var listed map[string]string
	if err := json.Unmarshal([]byte(h.mustRun("config", "list").stdout), &listed); err != nil {
		t.Fatal(err)
	}
	if listed["tmdb.api_key"] != "********" || listed["defaults.language"] != "en" || len(listed) != 9 {
		t.Fatalf("list = %v", listed)
	}

	h.mustRun("config", "set", "defaults.image_language", "zh,en")
	file := readFile(t, h.config)
	if strings.Contains(file, "env-key") || !strings.Contains(file, `api_key = "file-key"`) {
		t.Fatalf("env key must never be persisted:\n%s", file)
	}

	if r := h.run("config", "set", "network.timeout", "0"); r.code != 3 {
		t.Fatalf("invalid value: %+v", r)
	}

	h.mustRun("config", "reset")
	if got := strings.TrimSpace(h.mustRun("config", "get", "defaults.language").stdout); got != "zh-CN" {
		t.Fatalf("after reset = %q", got)
	}
}

func TestHelpAndVersion(t *testing.T) {
	h := newHarness(t)
	if r := h.mustRun("--version"); !strings.Contains(r.stdout, "mget version test") {
		t.Fatalf("version = %q", r.stdout)
	}
	r := h.mustRun("config", "--help")
	for _, name := range []string{"tmdb.api_key", "network.concurrent_downloads"} {
		if !strings.Contains(r.stdout, name) {
			t.Errorf("config help missing %s", name)
		}
	}
	if r := h.mustRun("fetch", "tv", "--help"); !strings.Contains(r.stdout, "--season") {
		t.Fatalf("tv help = %s", r.stdout)
	}
}
