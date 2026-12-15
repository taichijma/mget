// Package nfo renders Emby/Kodi NFO documents from TMDB data.
//
// Every function is pure: the same inputs (including now) always produce
// the same bytes, which is what the golden tests in testdata/ rely on.
package nfo

import (
	"fmt"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/taichijma/mget/internal/tmdb"
)

const (
	actorThumbSize = "h632"
	artSize        = "original"
	dateAddedFmt   = "2006-01-02 15:04:05"
	outlineMaxRune = 200
)

// Movie renders movie.nfo. collection, when non-nil, enriches <set> with the
// collection overview; otherwise the movie's own collection reference is used.
func Movie(m *tmdb.Movie, collection *tmdb.Collection, now time.Time) string {
	return document("movie", func(x *xmlWriter) {
		x.text("title", m.Title).
			text("originaltitle", m.OriginalTitle).
			text("tagline", m.Tagline).
			text("outline", outline(m.Overview)).
			text("plot", m.Overview)

		uniqueIDs(x, m.ID, m.IMDbID)
		x.text("id", m.IMDbID).text("tmdbid", itoa(m.ID))

		ratings(x, m.VoteAverage, m.VoteCount)
		x.text("year", year(m.ReleaseDate)).text("premiered", m.ReleaseDate)
		if m.Runtime > 0 {
			x.text("runtime", strconv.Itoa(m.Runtime))
		}
		certification(x, movieCertification(m))

		names(x, "genre", m.Genres)
		names(x, "country", m.ProductionCountries)
		for _, lang := range m.SpokenLanguages {
			x.text("language", firstNonEmpty(lang.EnglishName, lang.Name))
		}
		names(x, "studio", m.ProductionCompanies)
		names(x, "tag", m.Keywords.Keywords)

		switch {
		case collection != nil:
			x.block("set", nil, func(x *xmlWriter) {
				x.text("name", collection.Name).
					text("overview", collection.Overview).
					text("tmdbid", itoa(collection.ID))
			})
		case m.Collection != nil:
			x.block("set", nil, func(x *xmlWriter) {
				x.text("name", m.Collection.Name).text("tmdbid", itoa(m.Collection.ID))
			})
		}

		crew(x, m.Credits.Crew, true)
		for _, member := range m.Credits.Cast {
			actor(x, member, true)
		}
		x.text("dateadded", now.UTC().Format(dateAddedFmt))
		trailer(x, m.Videos)
		poster(x, m.PosterPath)
		fanart(x, m.BackdropPath)
	})
}

// TVShow renders tvshow.nfo.
func TVShow(s *tmdb.TVShow, now time.Time) string {
	return document("tvshow", func(x *xmlWriter) {
		x.text("title", s.Name).
			text("originaltitle", s.OriginalName).
			text("showtitle", s.Name).
			text("plot", s.Overview).
			text("year", year(s.FirstAirDate))
		ratings(x, s.VoteAverage, s.VoteCount)

		poster(x, s.PosterPath)
		for _, season := range s.Seasons {
			if season.Name != "" {
				x.element("namedseason", []attr{{"number", strconv.Itoa(season.SeasonNumber)}}, season.Name)
			}
		}
		for _, season := range s.Seasons {
			if season.PosterPath != "" {
				x.element("thumb", []attr{
					{"aspect", "poster"},
					{"season", strconv.Itoa(season.SeasonNumber)},
					{"type", "season"},
				}, tmdb.ImageURL(artSize, season.PosterPath))
			}
		}
		fanart(x, s.BackdropPath)
		certification(x, usFirst(s.ContentRatings.Results,
			func(r tmdb.ContentRating) bool { return r.Country == "US" },
			func(r tmdb.ContentRating) string { return r.Rating }))

		// The API key is deliberately left out: NFO files end up in
		// libraries, backups and cloud sync where it would leak.
		lang := firstNonEmpty(s.OriginalLanguage, "en")
		x.block("episodeguide", nil, func(x *xmlWriter) {
			x.text("url", fmt.Sprintf("http://api.themoviedb.org/3/tv/%d?language=%s", s.ID, lang))
		})

		var tvdb string
		if s.ExternalIDs.TVDBID > 0 {
			tvdb = itoa(s.ExternalIDs.TVDBID)
		}
		imdb := s.ExternalIDs.IMDbID
		x.text("id", tvdb).text("imdbid", imdb).text("tmdbid", itoa(s.ID))
		uniqueIDs(x, s.ID, imdb)
		if tvdb != "" {
			x.element("uniqueid", []attr{{"type", "tvdb"}}, tvdb)
		}

		x.text("premiered", s.FirstAirDate).text("status", s.Status)
		if len(s.EpisodeRunTime) > 0 && s.EpisodeRunTime[0] > 0 {
			x.text("runtime", strconv.Itoa(s.EpisodeRunTime[0]))
		}
		names(x, "genre", s.Genres)
		studios(x, s)
		for _, country := range s.OriginCountry {
			x.text("country", country)
		}
		names(x, "tag", s.Keywords.Results)

		crew(x, s.Credits.Crew, true)
		for _, member := range s.Credits.Cast {
			actor(x, member, true)
		}
		trailer(x, s.Videos)
		x.text("dateadded", now.UTC().Format(dateAddedFmt))
	})
}

// Episode renders an episode NFO. originalTitle is the episode title in the
// original-title language; "" falls back to the episode's own title.
func Episode(ep *tmdb.Episode, show *tmdb.TVShow, originalTitle string, now time.Time) string {
	return document("episodedetails", func(x *xmlWriter) {
		season, number, id := strconv.Itoa(ep.SeasonNumber), strconv.Itoa(ep.EpisodeNumber), itoa(ep.ID)

		x.text("title", ep.Name).
			text("originaltitle", firstNonEmpty(originalTitle, ep.Name)).
			text("showtitle", show.Name).
			text("season", season).
			text("episode", number).
			text("displayseason", season).
			text("displayepisode", number).
			text("id", id).
			element("uniqueid", []attr{{"type", "tmdb"}, {"default", "true"}}, id)
		ratings(x, ep.VoteAverage, ep.VoteCount)
		x.text("plot", ep.Overview)
		if ep.Runtime > 0 {
			x.text("runtime", strconv.Itoa(ep.Runtime))
		}
		if ep.StillPath != "" {
			x.text("thumb", tmdb.ImageURL(artSize, ep.StillPath))
		}
		x.text("premiered", ep.AirDate).text("aired", ep.AirDate)
		studios(x, show)

		crew(x, ep.Crew, false)
		for _, member := range show.Credits.Cast {
			actor(x, member, true)
		}
		for _, guest := range ep.GuestStars {
			actor(x, guest, false)
		}
		x.text("dateadded", now.UTC().Format(dateAddedFmt))
	})
}

func uniqueIDs(x *xmlWriter, tmdbID int64, imdbID string) {
	x.element("uniqueid", []attr{{"type", "tmdb"}, {"default", "true"}}, itoa(tmdbID))
	if imdbID != "" {
		x.element("uniqueid", []attr{{"type", "imdb"}}, imdbID)
	}
}

func ratings(x *xmlWriter, average *float64, votes *int64) {
	if average == nil {
		return
	}
	x.block("ratings", nil, func(x *xmlWriter) {
		x.block("rating", []attr{{"name", "tmdb"}, {"default", "true"}, {"max", "10"}}, func(x *xmlWriter) {
			x.text("value", strconv.FormatFloat(*average, 'f', 1, 64))
			if votes != nil {
				x.text("votes", strconv.FormatInt(*votes, 10))
			}
		})
	})
}

func certification(x *xmlWriter, cert string) {
	x.text("mpaa", cert).text("certification", cert)
}

// movieCertification is the US certification if available, otherwise the
// first country that has one.
func movieCertification(m *tmdb.Movie) string {
	return usFirst(m.ReleaseDates.Results,
		func(c tmdb.ReleaseDateCountry) bool { return c.Country == "US" },
		func(c tmdb.ReleaseDateCountry) string {
			for _, d := range c.ReleaseDates {
				if d.Certification != "" {
					return d.Certification
				}
			}
			return ""
		})
}

// usFirst returns value(US item) when non-empty, else the first non-empty value.
func usFirst[T any](items []T, isUS func(T) bool, value func(T) string) string {
	for _, item := range items {
		if isUS(item) {
			if v := value(item); v != "" {
				return v
			}
			break
		}
	}
	for _, item := range items {
		if v := value(item); v != "" {
			return v
		}
	}
	return ""
}

func names(x *xmlWriter, tag string, items []tmdb.Named) {
	for _, item := range items {
		x.text(tag, item.Name)
	}
}

func studios(x *xmlWriter, show *tmdb.TVShow) {
	names(x, "studio", show.Networks)
	names(x, "studio", show.ProductionCompanies)
}

// crewTag maps a TMDB job to its NFO element, or "" when it is not exported.
func crewTag(job string, includeProducers bool) string {
	switch job {
	case "Director":
		return "director"
	case "Writer", "Screenplay", "Story", "Teleplay":
		return "credits"
	case "Producer", "Executive Producer":
		if includeProducers {
			return "producer"
		}
	}
	return ""
}

func crew(x *xmlWriter, members []tmdb.CrewMember, includeProducers bool) {
	type key struct {
		tag string
		id  int64
	}
	seen := map[key]bool{}
	for _, m := range members {
		tag := crewTag(m.Job, includeProducers)
		if tag == "" || seen[key{tag, m.ID}] {
			continue
		}
		seen[key{tag, m.ID}] = true
		if tag == "producer" {
			x.text(tag, m.Name)
		} else {
			x.element(tag, []attr{{"tmdbid", itoa(m.ID)}}, m.Name)
		}
	}
}

func actor(x *xmlWriter, m tmdb.CastMember, withOrder bool) {
	x.block("actor", nil, func(x *xmlWriter) {
		x.text("name", m.Name).text("role", m.Character)
		if m.ProfilePath != "" {
			x.text("thumb", tmdb.ImageURL(actorThumbSize, m.ProfilePath))
		}
		x.text("profile", fmt.Sprintf("https://www.themoviedb.org/person/%d", m.ID)).
			text("tmdbid", itoa(m.ID))
		if withOrder && m.Order != nil {
			x.text("order", strconv.Itoa(*m.Order))
		}
	})
}

func trailer(x *xmlWriter, videos tmdb.VideoResults) {
	for _, v := range videos.Results {
		if v.Site == "YouTube" && (v.Type == "Trailer" || v.Type == "Teaser") {
			x.text("trailer", "plugin://plugin.video.youtube/?action=play_video&videoid="+v.Key)
			return
		}
	}
}

func poster(x *xmlWriter, path string) {
	if path != "" {
		x.element("thumb", []attr{{"aspect", "poster"}}, tmdb.ImageURL(artSize, path))
	}
}

func fanart(x *xmlWriter, path string) {
	if path != "" {
		x.block("fanart", nil, func(x *xmlWriter) {
			x.text("thumb", tmdb.ImageURL(artSize, path))
		})
	}
}

// year returns the leading four-digit year of a TMDB date, or "".
func year(date string) string {
	if len(date) < 4 {
		return ""
	}
	for _, c := range date[:4] {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return date[:4]
}

// outline is the short synopsis for <outline>: the first two sentences of the
// plot, or its first 200 characters when it has no sentence boundary. A '.'
// only ends a sentence when followed by whitespace or the end, so "3.5" does not.
func outline(plot string) string {
	firstEnd := -1
	for i, r := range plot {
		end := i + utf8.RuneLen(r)
		boundary := false
		switch r {
		case '。', '！', '？', '!', '?':
			boundary = true
		case '.':
			next, _ := utf8.DecodeRuneInString(plot[end:])
			boundary = end == len(plot) || unicode.IsSpace(next)
		}
		if !boundary {
			continue
		}
		if firstEnd >= 0 {
			return plot[:end]
		}
		firstEnd = end
	}
	if firstEnd >= 0 {
		return plot[:firstEnd]
	}
	return truncateRunes(plot, outlineMaxRune)
}

func truncateRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
