package media

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/taichijma/mget/internal/apperr"
)

func TestParseSeasonEpisode(t *testing.T) {
	cases := []struct {
		in   string
		want EpisodeKey
		ok   bool
	}{
		{"Show.S01E02.1080p", EpisodeKey{1, 2}, true},
		{"show s1e10", EpisodeKey{1, 10}, true},
		{"剧名 S02E03 中字", EpisodeKey{2, 3}, true},
		{"Sherlock S03E01", EpisodeKey{3, 1}, true},
		{"SS01E05", EpisodeKey{1, 5}, true},
		{"Show S01E02 S01E03", EpisodeKey{1, 2}, true},
		{"S99999999999999999999E01 S01E04", EpisodeKey{1, 4}, true},
		{"Series Episode 1", EpisodeKey{}, false},
		{"S01", EpisodeKey{}, false},
		{"SE01", EpisodeKey{}, false},
	}
	for _, c := range cases {
		got, ok := ParseSeasonEpisode(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseSeasonEpisode(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestIsMediaFile(t *testing.T) {
	for path, want := range map[string]bool{
		"a/b.MKV": true, "b.strm": true, "x.m2ts": true,
		"b.nfo": false, "mkv": false, "dir.mkv/file": false,
	} {
		if got := IsMediaFile(path); got != want {
			t.Errorf("IsMediaFile(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestSidecarPaths(t *testing.T) {
	m := filepath.FromSlash("/m/Movie (2024).mkv")
	cases := map[string]string{
		NFOPath(m):                          "/m/Movie (2024).nfo",
		SidecarPath(m, "-clearlogo", "png"): "/m/Movie (2024)-clearlogo.png",
		EpisodeThumbPath(m):                 "/m/Movie (2024).jpg",
		NFOPath("/m/Show.S01E01.1080p.mkv"): "/m/Show.S01E01.1080p.nfo",
		NFOPath("/m/noext"):                 "/m/noext.nfo",
		SeasonPosterPath("/tv", 3):          "/tv/season03-poster.jpg",
		SeasonPosterPath("/tv", 12):         "/tv/season12-poster.jpg",
		SeasonPosterPath("/tv", 0):          "/tv/season-specials-poster.jpg",
	}
	for got, want := range cases {
		if got != filepath.FromSlash(want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func writeTree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanSkipsHiddenAndSystemEntries(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root,
		"Season 1/Show S01E01.mkv",
		"Season 1/._Show S01E01.mkv",
		"Season 1/Show S01E01.2160p.mkv",
		"Season 1/Show S01E02.nfo",
		"@eaDir/Show S01E03.mkv",
		".hidden/Show S01E04.mkv",
		"Show S00E01.strm",
		"Extras/Behind the scenes.mkv",
	)
	ix, err := ScanTVDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ix.Keys(), []EpisodeKey{{0, 1}, {1, 1}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	wantFiles := []string{
		filepath.Join(root, "Season 1", "Show S01E01.2160p.mkv"),
		filepath.Join(root, "Season 1", "Show S01E01.mkv"),
	}
	if got := ix.Files(1, 1); !reflect.DeepEqual(got, wantFiles) {
		t.Fatalf("files = %v, want sorted %v", got, wantFiles)
	}
	if !ix.HasSeason(0) || ix.HasSeason(2) {
		t.Fatal("HasSeason mismatch")
	}
}

func TestScanDepthLimitStopsSymlinkCycles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	root := t.TempDir()
	writeTree(t, root, "a/Show S01E01.mkv")
	if err := os.Symlink(root, filepath.Join(root, "a", "loop")); err != nil {
		t.Fatal(err)
	}
	ix, err := ScanTVDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(ix.Files(1, 1)); n == 0 || n > maxScanDepth+1 {
		t.Fatalf("found %d copies; depth limit not applied", n)
	}
}

func TestScanMissingDirectory(t *testing.T) {
	_, err := ScanTVDirectory(filepath.Join(t.TempDir(), "nope"))
	if !apperr.Is(err, apperr.KindFS) {
		t.Fatalf("err = %v, want FS error", err)
	}
	file := filepath.Join(t.TempDir(), "file.mkv")
	_ = os.WriteFile(file, nil, 0o644)
	if _, err := ScanTVDirectory(file); !apperr.Is(err, apperr.KindFS) {
		t.Fatalf("file as dir: err = %v", err)
	}
}

func TestEpisodeKeyString(t *testing.T) {
	if got := (EpisodeKey{1, 2}).String(); got != "S01E02" {
		t.Fatalf("got %s", got)
	}
}
