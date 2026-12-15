// Package media discovers local episode files and applies Emby/Kodi sidecar
// naming conventions. It performs no network I/O.
package media

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/taichijma/mget/internal/apperr"
)

var mediaExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".wmv": true, ".flv": true, ".mov": true,
	".ts": true, ".m2ts": true, ".webm": true, ".rmvb": true, ".rm": true, ".mpg": true,
	".mpeg": true, ".iso": true, ".strm": true,
}

// ignoredDirs are created by NAS software and never contain real episodes.
var ignoredDirs = map[string]bool{"@eaDir": true, "#recycle": true, "$RECYCLE.BIN": true, "lost+found": true}

// maxScanDepth bounds recursion; symlinks are followed, so it also stops cycles.
const maxScanDepth = 8

var seasonEpisodeRE = regexp.MustCompile(`[Ss](\d+)[Ee](\d+)`)

// EpisodeKey identifies an episode by season and episode number.
type EpisodeKey struct{ Season, Episode int }

func (k EpisodeKey) String() string { return fmt.Sprintf("S%02dE%02d", k.Season, k.Episode) }

// Index maps episodes to local files. Several files may share an episode
// (different editions or resolutions); each list is sorted.
type Index map[EpisodeKey][]string

// Files returns the local files for an episode, or nil.
func (ix Index) Files(season, episode int) []string { return ix[EpisodeKey{season, episode}] }

// HasSeason reports whether any local file belongs to season.
func (ix Index) HasSeason(season int) bool {
	for k := range ix {
		if k.Season == season {
			return true
		}
	}
	return false
}

// Keys returns every indexed episode in season/episode order.
func (ix Index) Keys() []EpisodeKey {
	keys := make([]EpisodeKey, 0, len(ix))
	for k := range ix {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b EpisodeKey) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode))
	})
	return keys
}

// IsMediaFile reports whether path has a known video (or .strm) extension.
func IsMediaFile(path string) bool {
	return mediaExtensions[strings.ToLower(filepath.Ext(path))]
}

// ParseSeasonEpisode finds the first S<season>E<episode> marker
// (case-insensitive) in name.
func ParseSeasonEpisode(name string) (EpisodeKey, bool) {
	for _, m := range seasonEpisodeRE.FindAllStringSubmatch(name, -1) {
		season, err1 := strconv.Atoi(m[1])
		episode, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil {
			return EpisodeKey{season, episode}, true
		}
	}
	return EpisodeKey{}, false
}

// ScanTVDirectory recursively indexes media files named with SxxEyy under
// dir. Dotfiles (including macOS "._" companions) and NAS system directories
// are skipped.
func ScanTVDirectory(dir string) (Index, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, apperr.New(apperr.KindFS, "Directory not found: %s", dir)
	}
	ix := Index{}
	if err := scanDir(dir, 0, ix); err != nil {
		return nil, apperr.Wrap(apperr.KindFS, err)
	}
	for k := range ix {
		slices.Sort(ix[k])
	}
	return ix, nil
}

func scanDir(dir string, depth int, ix Index) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path) // follows symlinks
		if err != nil {
			continue
		}
		if info.IsDir() {
			if depth < maxScanDepth && !ignoredDirs[name] {
				if err := scanDir(path, depth+1, ix); err != nil {
					return err
				}
			}
			continue
		}
		if !IsMediaFile(name) {
			continue
		}
		if key, ok := ParseSeasonEpisode(strings.TrimSuffix(name, filepath.Ext(name))); ok {
			ix[key] = append(ix[key], path)
		}
	}
	return nil
}

func stem(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) }

// NFOPath: "movie.mkv" → "movie.nfo".
func NFOPath(mediaPath string) string { return stem(mediaPath) + ".nfo" }

// SidecarPath: ("movie.mkv", "-poster", "jpg") → "movie-poster.jpg".
func SidecarPath(mediaPath, suffix, ext string) string { return stem(mediaPath) + suffix + "." + ext }

// EpisodeThumbPath: "episode.mkv" → "episode.jpg".
func EpisodeThumbPath(mediaPath string) string { return stem(mediaPath) + ".jpg" }

// SeasonPosterPath is "season01-poster.jpg" in the show root, or
// "season-specials-poster.jpg" for season 0.
func SeasonPosterPath(showDir string, season int) string {
	if season == 0 {
		return filepath.Join(showDir, "season-specials-poster.jpg")
	}
	return filepath.Join(showDir, fmt.Sprintf("season%02d-poster.jpg", season))
}
