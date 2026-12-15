package tmdb_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/0xtaichim/mget/internal/apperr"
	"github.com/0xtaichim/mget/internal/tmdb"
	"github.com/0xtaichim/mget/internal/tmdbtest"
)

func newClient(t *testing.T, s tmdb.Settings) (*tmdb.Client, *tmdbtest.Server) {
	t.Helper()
	srv := tmdbtest.NewServer(t)
	if s.APIKey == "" {
		s.APIKey = "test-key"
	}
	s.BaseURL = srv.APIBaseURL()
	return tmdb.New(srv.Client(), s), srv
}

func TestMovieDecodesFullDetail(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{FallbackLanguage: "en", ImageLanguages: []string{"zh"}})
	m, err := c.Movie(context.Background(), 603, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "黑客帝国" || m.Collection == nil || m.Collection.ID != 2344 {
		t.Fatalf("unexpected movie: %+v", m)
	}
	if len(m.Credits.Cast) != 2 || len(m.Images.Posters) != 3 || len(m.ReleaseDates.Results) != 2 {
		t.Fatalf("appended data missing: %+v", m)
	}
	if m.Credits.Cast[0].Order == nil || *m.Credits.Cast[0].Order != 0 {
		t.Fatal("cast order 0 must be preserved as present")
	}

	u := srv.Requests()[0]
	q := u.Query()
	if u.Path != "/3/movie/603" ||
		q.Get("append_to_response") != "credits,videos,images,release_dates,keywords" ||
		q.Get("include_image_language") != "zh,null" ||
		q.Get("include_video_language") != "zh,en,null" ||
		q.Get("api_key") != "test-key" {
		t.Fatalf("unexpected request %s", u)
	}
	if len(srv.Requests()) != 1 {
		t.Fatal("non-blank overview must not trigger a fallback request")
	}
}

func TestMovieFallsBackForBlankOverview(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{FallbackLanguage: "en"})
	m, err := c.Movie(context.Background(), 604, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(m.Overview, "Neo and the rebel") || m.Tagline != "Free your mind." {
		t.Fatalf("fallback not applied: overview=%q tagline=%q", m.Overview, m.Tagline)
	}
	if m.Title != "黑客帝国2：重装上阵" {
		t.Fatalf("title must stay in the requested language, got %q", m.Title)
	}
	want := []string{"/3/movie/604?language=zh-CN", "/3/movie/604?language=en"}
	if got := srv.RequestPaths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
}

func TestNullCollectionsDecodeAsEmpty(t *testing.T) {
	c, _ := newClient(t, tmdb.Settings{})
	m, err := c.Movie(context.Background(), 604, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if m.Genres != nil || m.Credits.Cast != nil || m.Collection != nil || m.VoteAverage == nil {
		t.Fatalf("unexpected decoding of nulls: %+v", m)
	}
}

func TestNoFallbackWhenSameLanguageOrDisabled(t *testing.T) {
	for _, s := range []tmdb.Settings{{FallbackLanguage: "zh-CN"}, {FallbackLanguage: ""}} {
		c, srv := newClient(t, s)
		if _, err := c.Movie(context.Background(), 604, "zh-CN"); err != nil {
			t.Fatal(err)
		}
		if n := len(srv.Requests()); n != 1 {
			t.Fatalf("fallback %q: %d requests, want 1", s.FallbackLanguage, n)
		}
	}
}

func TestBearerTokenUsesHeader(t *testing.T) {
	srv := tmdbtest.NewServer(t)
	var auth, apiKey string
	srv.Handle("/3/collection/1", func(w http.ResponseWriter, r *http.Request) {
		auth, apiKey = r.Header.Get("Authorization"), r.URL.Query().Get("api_key")
		_, _ = w.Write([]byte(`{"id":1,"name":"c"}`))
	})
	c := tmdb.New(srv.Client(), tmdb.Settings{APIKey: "eyJtoken", BaseURL: srv.APIBaseURL()})
	if _, err := c.Collection(context.Background(), 1, "en"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer eyJtoken" || apiKey != "" {
		t.Fatalf("auth=%q api_key=%q", auth, apiKey)
	}
}

func TestErrorClassification(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{})
	srv.Fail("/3/movie/500", http.StatusBadRequest)
	srv.Handle("/3/movie/501", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not json")) })

	_, err := c.Movie(context.Background(), 1, "en")
	if !apperr.Is(err, apperr.KindNotFound) || !strings.Contains(err.Error(), "/movie/1") {
		t.Errorf("missing movie: %v", err)
	}
	_, err = c.Movie(context.Background(), 500, "en")
	if !apperr.Is(err, apperr.KindAPI) || !strings.Contains(err.Error(), "400 Bad Request: Bad Request") {
		t.Errorf("api error: %v", err)
	}
	_, err = c.Movie(context.Background(), 501, "en")
	if !apperr.Is(err, apperr.KindAPI) || !strings.Contains(err.Error(), "Unexpected TMDB response") {
		t.Errorf("decode error: %v", err)
	}
}

func TestNetworkErrorsDoNotLeakAPIKey(t *testing.T) {
	srv := tmdbtest.NewServer(t)
	base := srv.APIBaseURL()
	srv.Close()
	c := tmdb.New(http.DefaultClient, tmdb.Settings{APIKey: "SUPERSECRET", BaseURL: base})
	_, err := c.Movie(context.Background(), 603, "en")
	if !apperr.Is(err, apperr.KindNetwork) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "SUPERSECRET") {
		t.Fatalf("API key leaked: %v", err)
	}
}

func TestSearch(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{})
	movies, err := c.Search(context.Background(), "The Matrix", tmdb.MediaMovie, 1999, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if movies.TotalResults != 2 || movies.Results[0].Title != "黑客帝国" {
		t.Fatalf("movies = %+v", movies)
	}
	shows, err := c.Search(context.Background(), "Breaking Bad", tmdb.MediaTV, 2008, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	hit := shows.Results[0]
	if hit.Title != "绝命毒师" || hit.OriginalTitle != "Breaking Bad" || hit.ReleaseDate != "2008-01-20" {
		t.Fatalf("tv fields not folded onto movie fields: %+v", hit)
	}

	reqs := srv.Requests()
	if q := reqs[0].Query(); q.Get("year") != "1999" || q.Get("query") != "The Matrix" {
		t.Fatalf("movie query = %v", q)
	}
	if q := reqs[1].Query(); q.Get("first_air_date_year") != "2008" || q.Has("year") {
		t.Fatalf("tv query = %v", q)
	}
}

func TestSearchWithoutYear(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{})
	if _, err := c.Search(context.Background(), "x", tmdb.MediaMovie, 0, "en"); err != nil {
		t.Fatal(err)
	}
	if srv.Requests()[0].Query().Has("year") {
		t.Fatal("year must be omitted when zero")
	}
}

func TestSeasonAndEpisodeTitles(t *testing.T) {
	c, srv := newClient(t, tmdb.Settings{ImageLanguages: []string{"zh", "en"}})
	season, err := c.Season(context.Background(), 1396, 1, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if len(season.Episodes) != 3 || season.Episodes[0].Name != "试播集" {
		t.Fatalf("season = %+v", season)
	}
	if q := srv.Requests()[0].Query(); q.Get("include_image_language") != "zh,en,null" || q.Get("append_to_response") != "images" {
		t.Fatalf("season query = %v", q)
	}

	titles, err := c.EpisodeTitles(context.Background(), 1396, 1, "en")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{1: "Pilot", 2: "Cat's in the Bag..."}
	if !reflect.DeepEqual(titles, want) {
		t.Fatalf("titles = %v, want %v", titles, want)
	}
}

func TestContextCancellation(t *testing.T) {
	c, _ := newClient(t, tmdb.Settings{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Movie(ctx, 603, "en"); !apperr.Is(err, apperr.KindNetwork) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseMediaType(t *testing.T) {
	if mt, err := tmdb.ParseMediaType("tv"); err != nil || mt != tmdb.MediaTV {
		t.Fatalf("mt=%v err=%v", mt, err)
	}
	if _, err := tmdb.ParseMediaType("anime"); !apperr.Is(err, apperr.KindUsage) {
		t.Fatalf("err = %v", err)
	}
}

func TestPrimarySubtag(t *testing.T) {
	for in, want := range map[string]string{"zh-CN": "zh", "en": "en", "": "", "pt-BR-x": "pt"} {
		if got := tmdb.PrimarySubtag(in); got != want {
			t.Errorf("PrimarySubtag(%q) = %q, want %q", in, got, want)
		}
	}
}
