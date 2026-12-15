package tmdb

import (
	"reflect"
	"testing"
)

func img(path, lang string, votes float64, width int) Image {
	return Image{FilePath: path, Language: lang, VoteAverage: votes, Width: width}
}

func TestSelectBestPrefersLanguagesInOrder(t *testing.T) {
	images := []Image{
		img("/en.jpg", "en", 9, 100),
		img("/zh.jpg", "zh", 5, 100),
		img("/none.jpg", "", 10, 100),
	}
	cases := []struct {
		langs []string
		want  string
	}{
		{[]string{"zh", "en"}, "/zh.jpg"},
		{[]string{"ja", "en"}, "/en.jpg"},
		{[]string{"ja"}, "/none.jpg"},
		{nil, "/none.jpg"},
	}
	for _, c := range cases {
		if got := BestPath(images, c.langs); got != c.want {
			t.Errorf("langs %v: got %s, want %s", c.langs, got, c.want)
		}
	}
}

func TestSelectBestFallsBackToAnyLanguage(t *testing.T) {
	images := []Image{img("/fr.jpg", "fr", 1, 100), img("/de.jpg", "de", 2, 100)}
	if got := BestPath(images, []string{"zh"}); got != "/de.jpg" {
		t.Fatalf("got %s", got)
	}
}

func TestSelectBestTieBreaks(t *testing.T) {
	byWidth := []Image{img("/small.jpg", "", 5, 100), img("/big.jpg", "", 5, 2000)}
	if got := BestPath(byWidth, nil); got != "/big.jpg" {
		t.Fatalf("width tiebreak: got %s", got)
	}
	fullTie := []Image{img("/first.jpg", "", 5, 100), img("/last.jpg", "", 5, 100)}
	if got := BestPath(fullTie, nil); got != "/last.jpg" {
		t.Fatalf("full tie should pick the later image, got %s", got)
	}
}

func TestSelectBestEmpty(t *testing.T) {
	if _, ok := SelectBest(nil, []string{"en"}); ok {
		t.Fatal("empty input should report false")
	}
	if BestPath(nil, nil) != "" {
		t.Fatal("empty input should give empty path")
	}
}

func TestRasterOnly(t *testing.T) {
	logos := []Image{img("/a.SVG", "", 9, 1), img("/b.png", "", 1, 1)}
	if got := RasterOnly(logos); !reflect.DeepEqual(got, []Image{logos[1]}) {
		t.Fatalf("got %v", got)
	}
	if got := BestPath(RasterOnly(logos), nil); got != "/b.png" {
		t.Fatalf("got %s", got)
	}
}

func TestImageURL(t *testing.T) {
	if got := ImageURL("w500", "/x.jpg"); got != "https://image.tmdb.org/t/p/w500/x.jpg" {
		t.Fatalf("got %s", got)
	}
}

func TestLanguageFilters(t *testing.T) {
	if got := videoFilter("zh-CN"); got != "zh,en,null" {
		t.Errorf("videoFilter(zh-CN) = %s", got)
	}
	if got := videoFilter("en-US"); got != "en,null" {
		t.Errorf("videoFilter(en-US) = %s", got)
	}
	if got := dedupJoin([]string{"en", "zh", "en", "null"}); got != "en,zh,null" {
		t.Errorf("dedupJoin = %s", got)
	}
	c := New(nil, Settings{ImageLanguages: []string{"zh", "en"}})
	if got := c.imageFilter("zh-CN"); got != "zh,en,null" {
		t.Errorf("imageFilter = %s", got)
	}
}

func TestErrorMessage(t *testing.T) {
	if got := errorMessage([]byte(`{"status_code":7,"status_message":"Invalid API key","success":false}`)); got != "Invalid API key" {
		t.Errorf("got %q", got)
	}
	if got := errorMessage([]byte("oops\n")); got != "oops" {
		t.Errorf("got %q", got)
	}
}
