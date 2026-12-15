package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xtaichim/mget/internal/apperr"
	"github.com/0xtaichim/mget/internal/plan"
	"github.com/0xtaichim/mget/internal/tmdb"
	"github.com/0xtaichim/mget/internal/tmdbtest"
)

// fakeSource serves tmdbtest fixtures and records calls.
type fakeSource struct {
	t          *testing.T
	mu         sync.Mutex
	calls      []string
	seasonErr  map[int]error
	collErr    error
	titlesErr  error
	notFoundID int64
}

func (f *fakeSource) record(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakeSource) Movie(_ context.Context, id int64, lang string) (*tmdb.Movie, error) {
	f.record("movie %d %s", id, lang)
	if id == f.notFoundID {
		return nil, apperr.New(apperr.KindNotFound, "movie %d", id)
	}
	var m tmdb.Movie
	tmdbtest.Decode(f.t, fmt.Sprintf("movie_%d", id), &m)
	return &m, nil
}

func (f *fakeSource) Collection(_ context.Context, id int64, lang string) (*tmdb.Collection, error) {
	f.record("collection %d %s", id, lang)
	if f.collErr != nil {
		return nil, f.collErr
	}
	var c tmdb.Collection
	tmdbtest.Decode(f.t, fmt.Sprintf("collection_%d", id), &c)
	return &c, nil
}

func (f *fakeSource) TVShow(_ context.Context, id int64, lang string) (*tmdb.TVShow, error) {
	f.record("tv %d %s", id, lang)
	var s tmdb.TVShow
	tmdbtest.Decode(f.t, fmt.Sprintf("tv_%d", id), &s)
	return &s, nil
}

func (f *fakeSource) Season(_ context.Context, tvID int64, n int, lang string) (*tmdb.Season, error) {
	f.record("season %d %s", n, lang)
	if err := f.seasonErr[n]; err != nil {
		return nil, err
	}
	var s tmdb.Season
	tmdbtest.Decode(f.t, fmt.Sprintf("tv_%d_season_%d", tvID, n), &s)
	return &s, nil
}

func (f *fakeSource) EpisodeTitles(_ context.Context, tvID int64, n int, lang string) (map[int]string, error) {
	f.record("titles %d %s", n, lang)
	if f.titlesErr != nil {
		return nil, f.titlesErr
	}
	if n != 1 {
		return map[int]string{}, nil
	}
	return map[int]string{1: "Pilot", 2: "Cat's in the Bag..."}, nil
}

func (f *fakeSource) sortedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]string(nil), f.calls...)
	slices.Sort(out)
	return out
}

var fixedNow = func() time.Time { return time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC) }

func newPlanner(t *testing.T, src *fakeSource, mutate func(*Options)) (*Planner, *bytes.Buffer) {
	t.Helper()
	opts := Options{
		Language:       "zh-CN",
		ImageSize:      "w780",
		ImageLanguages: []string{"zh"},
		WriteNFO:       true,
		WriteImages:    true,
		Concurrency:    2,
	}
	if mutate != nil {
		mutate(&opts)
	}
	var log bytes.Buffer
	return &Planner{Source: src, Options: opts, Now: fixedNow, Log: &log}, &log
}

// summarize renders plan items as "nfo <path>" / "img <path> <url> (<label>)"
// with paths relative to root, for compact assertions.
func summarize(root string, p *plan.Plan) []string {
	var out []string
	for _, it := range p.Items() {
		rel, _ := filepath.Rel(root, it.Path)
		rel = filepath.ToSlash(rel)
		if it.IsImage() {
			out = append(out, fmt.Sprintf("img %s %s (%s)", rel, strings.TrimPrefix(it.URL(), tmdb.ImageBaseURL), it.Label))
		} else {
			out = append(out, "nfo "+rel)
		}
	}
	return out
}

func touch(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMoviePlansNFOAndPreferredArtwork(t *testing.T) {
	root := t.TempDir()
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, nil)

	res, err := pl.Movie(context.Background(), 603, filepath.Join(root, "The Matrix (1999).mkv"))
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != 603 || res.Title != "黑客帝国" {
		t.Fatalf("result = %+v", res)
	}
	want := []string{
		"nfo The Matrix (1999).nfo",
		"img The Matrix (1999)-poster.jpg w780/poster-zh.jpg (poster)",
		"img The Matrix (1999)-fanart.jpg w780/backdrop-none.jpg (fanart)",
		"img The Matrix (1999)-clearlogo.png w780/logo-en.png (clearlogo)",
	}
	if got := summarize(root, res.Plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !reflect.DeepEqual(src.sortedCalls(), []string{"collection 2344 zh-CN", "movie 603 zh-CN"}) {
		t.Fatalf("calls = %v", src.sortedCalls())
	}
}

func TestMovieCollectionFailureIsTolerated(t *testing.T) {
	src := &fakeSource{t: t, collErr: errors.New("boom")}
	pl, _ := newPlanner(t, src, func(o *Options) { o.WriteImages = false })
	res, err := pl.Movie(context.Background(), 603, "/m/x.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if items := res.Plan.Items(); len(items) != 1 || items[0].IsImage() {
		t.Fatalf("items = %+v", items)
	}
}

func TestMovieImagesOnlySkipsNFOAndCollection(t *testing.T) {
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, func(o *Options) { o.WriteNFO = false; o.ImageLanguages = nil })
	res, err := pl.Movie(context.Background(), 603, "/m/x.mkv")
	if err != nil {
		t.Fatal(err)
	}
	got := summarize("/m", res.Plan)
	want := []string{
		"img x-poster.jpg w780/poster-none.jpg (poster)",
		"img x-fanart.jpg w780/backdrop-none.jpg (fanart)",
		// SVG logos are filtered out even when they rank highest.
		"img x-clearlogo.png w780/logo-en.png (clearlogo)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %v", got)
	}
	for _, c := range src.sortedCalls() {
		if strings.HasPrefix(c, "collection") {
			t.Fatal("collection must not be fetched when NFOs are disabled")
		}
	}
}

func TestMovieFallsBackToDefaultArtwork(t *testing.T) {
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, nil)
	res, err := pl.Movie(context.Background(), 604, "/m/r.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if got := summarize("/m", res.Plan); !reflect.DeepEqual(got, []string{"nfo r.nfo"}) {
		t.Fatalf("plan = %v (no images available, none should be planned)", got)
	}
}

func TestMovieNotFoundPropagates(t *testing.T) {
	src := &fakeSource{t: t, notFoundID: 1}
	pl, _ := newPlanner(t, src, nil)
	if _, err := pl.Movie(context.Background(), 1, "/m/x.mkv"); !apperr.Is(err, apperr.KindNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestTVPlansShowSeasonsAndEpisodes(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"Season 1/Breaking Bad S01E01.mkv",
		"Season 1/Breaking Bad S01E01.2160p.mkv",
		"Season 1/Breaking Bad S01E02.mkv",
		"Season 2/Breaking Bad S02E01.strm",
	)
	src := &fakeSource{t: t}
	pl, log := newPlanner(t, src, nil)

	res, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"nfo tvshow.nfo",
		"img poster.jpg w780/show-poster-zh.jpg (show poster)",
		"img fanart.jpg w780/show-backdrop.jpg (show fanart)",
		"img clearlogo.png w780/show-logo.png (show clearlogo)",
		"img season01-poster.jpg w780/season1-default.jpg (season 1 poster)",
		"nfo Season 1/Breaking Bad S01E01.2160p.nfo",
		"img Season 1/Breaking Bad S01E01.2160p.jpg w780/s01e01.jpg (S01E01 thumb)",
		"nfo Season 1/Breaking Bad S01E01.nfo",
		"img Season 1/Breaking Bad S01E01.jpg w780/s01e01.jpg (S01E01 thumb)",
		"nfo Season 1/Breaking Bad S01E02.nfo",
		"img Season 1/Breaking Bad S01E02.jpg w780/s01e02.jpg (S01E02 thumb)",
		"img season02-poster.jpg w780/season2.jpg (season 2 poster)",
		"nfo Season 2/Breaking Bad S02E01.nfo",
		"img Season 2/Breaking Bad S02E01.jpg w780/s02e01.jpg (S02E01 thumb)",
	}
	if got := summarize(root, res.Plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range src.sortedCalls() {
		if strings.Contains(c, "season 0") {
			t.Fatal("specials must not be fetched without local S00 files")
		}
	}
	if !strings.Contains(log.String(), "Season 1: no local file for E03, skipping") {
		t.Fatalf("log = %s", log.String())
	}
	if strings.Index(log.String(), "Processing Season 1") > strings.Index(log.String(), "Processing Season 2") {
		t.Fatal("seasons must be processed in order")
	}
}

func TestTVEpisodeNFOUsesOriginalTitle(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "S01E01.mkv")
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, func(o *Options) { o.WriteImages = false })
	s := 1
	res, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root, Season: &s})
	if err != nil {
		t.Fatal(err)
	}
	items := res.Plan.Items()
	if len(items) != 1 {
		t.Fatalf("items = %v", summarize(root, res.Plan))
	}
	if report := (&plan.Executor{}).Execute(context.Background(), res.Plan); len(report.Errors) != 0 {
		t.Fatal(report.Errors)
	}
	doc, _ := os.ReadFile(filepath.Join(root, "S01E01.nfo"))
	if !strings.Contains(string(doc), "<originaltitle>Pilot</originaltitle>") || !strings.Contains(string(doc), "<dateadded>2024-01-02 03:04:05</dateadded>") {
		t.Fatalf("episode nfo:\n%s", doc)
	}
}

func TestTVSingleSeasonSkipsShowLevelFiles(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "S02E01.mkv", "S01E01.mkv")
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, nil)
	s := 2
	res, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root, Season: &s})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"img season02-poster.jpg w780/season2.jpg (season 2 poster)",
		"nfo S02E01.nfo",
		"img S02E01.jpg w780/s02e01.jpg (S02E01 thumb)",
	}
	if got := summarize(root, res.Plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %v", got)
	}
}

func TestTVSpecialsWhenLocalS00Exists(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Specials/Show S00E01.mkv")
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, func(o *Options) { o.WriteNFO = false })
	s := 0
	res, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root, Season: &s})
	if err != nil {
		t.Fatal(err)
	}
	// Season 0 has no default poster, so the best image is used; the special has no still.
	want := []string{"img season-specials-poster.jpg w780/specials-best.jpg (season 0 poster)"}
	if got := summarize(root, res.Plan); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan = %v", got)
	}

	all, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, line := range summarize(root, all.Plan) {
		found = found || strings.Contains(line, "season-specials-poster.jpg")
	}
	if !found {
		t.Fatal("specials should be included in a full run when S00 files exist")
	}
}

func TestTVSeasonFailureIsRecordedNotFatal(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "S01E01.mkv", "S02E01.mkv")
	src := &fakeSource{t: t, seasonErr: map[int]error{2: apperr.New(apperr.KindAPI, "TMDB API error 500")}}
	pl, log := newPlanner(t, src, func(o *Options) { o.WriteImages = false })
	res, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root})
	if err != nil {
		t.Fatal(err)
	}
	failures := res.Plan.Failures()
	if len(failures) != 1 || failures[0].File != "Season 2" || !strings.Contains(failures[0].Error, "500") {
		t.Fatalf("failures = %+v", failures)
	}
	if !strings.Contains(log.String(), "Warning: Failed to fetch Season 2") {
		t.Fatalf("log = %s", log.String())
	}
	if got := summarize(root, res.Plan); !reflect.DeepEqual(got, []string{"nfo tvshow.nfo", "nfo S01E01.nfo"}) {
		t.Fatalf("plan = %v", got)
	}
}

func TestTVOriginalTitlesSkippedForEnglishAndTolerated(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "S01E01.mkv")
	s := 1

	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, func(o *Options) { o.Language = "en-US" })
	if _, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root, Season: &s}); err != nil {
		t.Fatal(err)
	}
	for _, c := range src.sortedCalls() {
		if strings.HasPrefix(c, "titles") {
			t.Fatal("english runs must not fetch original titles")
		}
	}

	failing := &fakeSource{t: t, titlesErr: errors.New("boom")}
	pl, _ = newPlanner(t, failing, nil)
	if _, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: root, Season: &s}); err != nil {
		t.Fatalf("title failure must be tolerated: %v", err)
	}
}

func TestTVMissingDirectory(t *testing.T) {
	src := &fakeSource{t: t}
	pl, _ := newPlanner(t, src, nil)
	_, err := pl.TV(context.Background(), TVRequest{ID: 1396, Dir: filepath.Join(t.TempDir(), "nope")})
	if !apperr.Is(err, apperr.KindFS) {
		t.Fatalf("err = %v", err)
	}
	if len(src.sortedCalls()) != 0 {
		t.Fatal("TMDB must not be called when the directory is missing")
	}
}
