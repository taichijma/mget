package nfo

import (
	"encoding/xml"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xtaichim/mget/internal/tmdb"
	"github.com/0xtaichim/mget/internal/tmdbtest"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

var fixedNow = time.Date(2024, 2, 29, 1, 1, 1, 0, time.FixedZone("UTC+8", 8*3600))

// golden compares got with testdata/<name>, rewriting it under -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run `go test ./internal/nfo -update` to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch (run with -update after verifying the change)\n--- got ---\n%s", name, got)
	}
	assertWellFormed(t, got)
}

func assertWellFormed(t *testing.T, doc string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(doc))
	for {
		_, err := d.Token()
		if err != nil {
			if err.Error() == "EOF" {
				return
			}
			t.Fatalf("not well-formed XML: %v\n%s", err, doc)
		}
	}
}

func TestMovieGolden(t *testing.T) {
	var m tmdb.Movie
	var c tmdb.Collection
	tmdbtest.Decode(t, "movie_603", &m)
	tmdbtest.Decode(t, "collection_2344", &c)
	golden(t, "movie_603.nfo", Movie(&m, &c, fixedNow))
}

func TestMovieWithoutCollectionDetailUsesReference(t *testing.T) {
	var m tmdb.Movie
	tmdbtest.Decode(t, "movie_603", &m)
	doc := Movie(&m, nil, fixedNow)
	want := "<set>\n    <name>黑客帝国（系列）</name>\n    <tmdbid>2344</tmdbid>\n  </set>"
	if !strings.Contains(doc, want) {
		t.Fatalf("missing collection reference:\n%s", doc)
	}
}

func TestSparseMovieGolden(t *testing.T) {
	var m tmdb.Movie
	tmdbtest.Decode(t, "movie_604", &m)
	golden(t, "movie_604.nfo", Movie(&m, nil, fixedNow))
}

func TestTVShowGolden(t *testing.T) {
	var s tmdb.TVShow
	tmdbtest.Decode(t, "tv_1396", &s)
	golden(t, "tvshow_1396.nfo", TVShow(&s, fixedNow))
}

func TestEpisodeGolden(t *testing.T) {
	var s tmdb.TVShow
	var season tmdb.Season
	tmdbtest.Decode(t, "tv_1396", &s)
	tmdbtest.Decode(t, "tv_1396_season_1", &season)
	golden(t, "episode_s01e01.nfo", Episode(&season.Episodes[0], &s, "Pilot", fixedNow))
}

func TestEpisodeOriginalTitleFallsBackToName(t *testing.T) {
	ep := &tmdb.Episode{ID: 1, Name: "第三集", SeasonNumber: 1, EpisodeNumber: 3}
	doc := Episode(ep, &tmdb.TVShow{}, "", fixedNow)
	if !strings.Contains(doc, "<originaltitle>第三集</originaltitle>") {
		t.Fatalf("original title fallback missing:\n%s", doc)
	}
	if strings.Contains(doc, "<ratings>") || strings.Contains(doc, "<runtime>") {
		t.Fatalf("absent rating/runtime must be omitted:\n%s", doc)
	}
}

func TestXMLWriterEscapesAndIndents(t *testing.T) {
	doc := document("movie", func(x *xmlWriter) {
		x.text("title", `Tom & "Jerry"`).text("empty", "")
		x.block("set", []attr{{"id", `1"2`}}, func(x *xmlWriter) {
			x.text("name", "<A>")
		})
		x.element("uniqueid", []attr{{"type", "tmdb"}}, "")
		x.block("nothing", nil, func(*xmlWriter) {})
	})
	want := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<movie>
  <title>Tom &amp; "Jerry"</title>
  <set id="1&quot;2">
    <name>&lt;A&gt;</name>
  </set>
  <uniqueid type="tmdb"></uniqueid>
  <nothing></nothing>
</movie>
`
	if doc != want {
		t.Fatalf("got:\n%s\nwant:\n%s", doc, want)
	}
	assertWellFormed(t, doc)
}

func TestXMLWriterDropsInvalidCharacters(t *testing.T) {
	doc := document("r", func(x *xmlWriter) { x.text("plot", "a\x00b\x0bc\td\ne\uFFFEf") })
	if !strings.Contains(doc, "<plot>abc\td\nef</plot>") {
		t.Fatalf("got:\n%s", doc)
	}
	assertWellFormed(t, doc)
}

func TestOutline(t *testing.T) {
	cases := map[string]string{
		"一句。两句。三句。":                             "一句。两句。",
		"It costs 3.5 dollars. Then more. End.": "It costs 3.5 dollars. Then more.",
		"Only one.":                             "Only one.",
		"Wow! Really? Yes.":                     "Wow! Really?",
		"":                                      "",
		"No boundary at all":                    "No boundary at all",
	}
	for in, want := range cases {
		if got := outline(in); got != want {
			t.Errorf("outline(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("字", 300)
	if got := outline(long); len([]rune(got)) != 200 {
		t.Errorf("long outline has %d runes, want 200", len([]rune(got)))
	}
}

func TestYear(t *testing.T) {
	for in, want := range map[string]string{"1999-03-31": "1999", "99": "", "": "", "abcd-01": ""} {
		if got := year(in); got != want {
			t.Errorf("year(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCrewIsDeduplicatedAndFiltered(t *testing.T) {
	members := []tmdb.CrewMember{
		{ID: 1, Name: "A", Job: "Writer"},
		{ID: 1, Name: "A", Job: "Screenplay"},
		{ID: 2, Name: "B", Job: "Director"},
		{ID: 3, Name: "C", Job: "Producer"},
		{ID: 3, Name: "C", Job: "Executive Producer"},
		{ID: 4, Name: "D", Job: "Gaffer"},
	}
	with := document("r", func(x *xmlWriter) { crew(x, members, true) })
	if n := strings.Count(with, "<credits"); n != 1 {
		t.Errorf("credits count = %d, want 1", n)
	}
	if n := strings.Count(with, "<producer>"); n != 1 {
		t.Errorf("producer count = %d, want 1", n)
	}
	if !strings.Contains(with, `<director tmdbid="2">B</director>`) || strings.Contains(with, ">D<") {
		t.Errorf("unexpected crew output:\n%s", with)
	}
	without := document("r", func(x *xmlWriter) { crew(x, members, false) })
	if strings.Contains(without, "producer") {
		t.Errorf("producers must be excluded:\n%s", without)
	}
}

func TestMovieCertificationPrefersUS(t *testing.T) {
	var m tmdb.Movie
	tmdbtest.Decode(t, "movie_603", &m)
	if got := movieCertification(&m); got != "R" {
		t.Fatalf("got %q, want R", got)
	}
	m.ReleaseDates.Results = m.ReleaseDates.Results[:1]
	if got := movieCertification(&m); got != "16" {
		t.Fatalf("without US got %q, want 16", got)
	}
	m.ReleaseDates.Results = nil
	if got := movieCertification(&m); got != "" {
		t.Fatalf("empty got %q", got)
	}
}

func TestDateAddedIsUTC(t *testing.T) {
	doc := Movie(&tmdb.Movie{ID: 1}, nil, fixedNow)
	if !strings.Contains(doc, "<dateadded>2024-02-28 17:01:01</dateadded>") {
		t.Fatalf("dateadded not converted to UTC:\n%s", doc)
	}
}
