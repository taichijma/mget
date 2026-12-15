package tmdb

import "strings"

// ImageBaseURL is the TMDB image CDN prefix.
const ImageBaseURL = "https://image.tmdb.org/t/p/"

// ImageURL is the CDN URL for path rendered at size (e.g. "w500", "original").
func ImageURL(size, path string) string {
	return ImageBaseURL + size + path
}

// SelectBest picks the best image for the preferred languages (in order),
// then language-neutral images, then anything. Within a group, higher votes
// win, with width as the tiebreaker; on a full tie the later image wins.
// It returns false when images is empty.
func SelectBest(images []Image, languages []string) (Image, bool) {
	if len(languages) > 0 {
		for _, lang := range languages {
			if img, ok := bestWhere(images, func(i Image) bool { return i.Language == lang }); ok {
				return img, true
			}
		}
		if img, ok := bestWhere(images, func(i Image) bool { return i.Language == "" }); ok {
			return img, true
		}
	}
	return bestWhere(images, func(Image) bool { return true })
}

// BestPath is SelectBest returning only the file path ("" when none).
func BestPath(images []Image, languages []string) string {
	img, _ := SelectBest(images, languages)
	return img.FilePath
}

// RasterOnly drops SVG images: Emby/Kodi expect raster clearlogos.
func RasterOnly(images []Image) []Image {
	out := make([]Image, 0, len(images))
	for _, img := range images {
		if !strings.HasSuffix(strings.ToLower(img.FilePath), ".svg") {
			out = append(out, img)
		}
	}
	return out
}

func bestWhere(images []Image, keep func(Image) bool) (Image, bool) {
	var best Image
	found := false
	for _, img := range images {
		if !keep(img) {
			continue
		}
		if !found || !betterThan(best, img) {
			best, found = img, true
		}
	}
	return best, found
}

// betterThan reports whether a ranks strictly above b.
func betterThan(a, b Image) bool {
	if a.VoteAverage != b.VoteAverage {
		return a.VoteAverage > b.VoteAverage
	}
	return a.Width > b.Width
}
