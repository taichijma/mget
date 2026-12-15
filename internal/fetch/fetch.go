// Package fetch turns TMDB metadata plus local media into a plan.Plan.
//
// It decides which files should exist and where; it never writes them. The
// caller executes the plan with plan.Executor, which keeps --dry-run exact
// and makes this package testable with a fake Source and a temp directory.
package fetch

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xtaichim/mget/internal/media"
	"github.com/0xtaichim/mget/internal/nfo"
	"github.com/0xtaichim/mget/internal/parallel"
	"github.com/0xtaichim/mget/internal/plan"
	"github.com/0xtaichim/mget/internal/tmdb"
)

// originalTitleLanguage is the language whose episode titles fill
// <originaltitle> in episode NFOs.
const originalTitleLanguage = "en"

// Source is the TMDB data the planner needs. *tmdb.Client implements it.
type Source interface {
	Movie(ctx context.Context, id int64, language string) (*tmdb.Movie, error)
	Collection(ctx context.Context, id int64, language string) (*tmdb.Collection, error)
	TVShow(ctx context.Context, id int64, language string) (*tmdb.TVShow, error)
	Season(ctx context.Context, tvID int64, season int, language string) (*tmdb.Season, error)
	EpisodeTitles(ctx context.Context, tvID int64, season int, language string) (map[int]string, error)
}

var _ Source = (*tmdb.Client)(nil)

// Options are the per-run choices resolved from config and flags.
type Options struct {
	Language       string
	ImageSize      string
	ImageLanguages []string
	WriteNFO       bool
	WriteImages    bool
	// Concurrency bounds parallel season fetches (minimum 1).
	Concurrency int
}

// Planner builds plans. Now stamps <dateadded>; Log receives progress lines.
type Planner struct {
	Source  Source
	Options Options
	Now     func() time.Time
	Log     io.Writer
}

// Result is a planned fetch: what TMDB returned and the files to produce.
type Result struct {
	ID    int64
	Title string
	Plan  *plan.Plan
}

// artwork is a show- or movie-level image kind.
type artwork struct{ name, ext string }

var artworks = []artwork{{"poster", "jpg"}, {"fanart", "jpg"}, {"clearlogo", "png"}}

// Movie plans the NFO and artwork for the movie file at mediaPath.
func (p *Planner) Movie(ctx context.Context, id int64, mediaPath string) (*Result, error) {
	m, err := p.Source.Movie(ctx, id, p.Options.Language)
	if err != nil {
		return nil, err
	}
	pl := &plan.Plan{}

	if p.Options.WriteNFO {
		var coll *tmdb.Collection
		if m.Collection != nil {
			// Optional enrichment: without it the NFO still names the set.
			coll, _ = p.Source.Collection(ctx, m.Collection.ID, p.Options.Language)
		}
		pl.AddNFO(media.NFOPath(mediaPath), nfo.Movie(m, coll, p.now()))
	}
	if p.Options.WriteImages {
		p.planArtwork(pl, m.Images, m.PosterPath, m.BackdropPath, func(a artwork) (string, string) {
			return media.SidecarPath(mediaPath, "-"+a.name, a.ext), a.name
		})
	}
	return &Result{ID: m.ID, Title: m.Title, Plan: pl}, nil
}

// TVRequest selects a show and the local directory to populate.
type TVRequest struct {
	ID  int64
	Dir string
	// Season limits the run to one season and skips show-level files; nil
	// means every season (specials only when local S00 files exist).
	Season *int
}

// TV plans tvshow.nfo, show artwork, season posters and per-episode NFOs and
// thumbnails for every local episode file under req.Dir.
func (p *Planner) TV(ctx context.Context, req TVRequest) (*Result, error) {
	local, err := media.ScanTVDirectory(req.Dir)
	if err != nil {
		return nil, err
	}
	show, err := p.Source.TVShow(ctx, req.ID, p.Options.Language)
	if err != nil {
		return nil, err
	}
	pl := &plan.Plan{}

	if req.Season == nil {
		if p.Options.WriteNFO {
			pl.AddNFO(filepath.Join(req.Dir, "tvshow.nfo"), nfo.TVShow(show, p.now()))
		}
		if p.Options.WriteImages {
			p.planArtwork(pl, show.Images, show.PosterPath, show.BackdropPath, func(a artwork) (string, string) {
				return filepath.Join(req.Dir, a.name+"."+a.ext), "show " + a.name
			})
		}
	}

	numbers := seasonNumbers(show, local, req.Season)
	seasons := parallel.Map(ctx, p.Options.Concurrency, numbers, func(ctx context.Context, n int) seasonResult {
		return p.fetchSeason(ctx, show.ID, n)
	})
	for _, s := range seasons {
		p.logf("Processing Season %d...", s.number)
		if s.err != nil {
			p.logf("Warning: Failed to fetch Season %d: %v", s.number, s.err)
			pl.Fail(fmt.Sprintf("Season %d", s.number), s.err)
			continue
		}
		p.planSeason(pl, req.Dir, local, show, s)
	}
	return &Result{ID: show.ID, Title: show.Name, Plan: pl}, nil
}

// seasonNumbers is the requested season, or every TMDB season with specials
// (season 0) included only when there are local files for them.
func seasonNumbers(show *tmdb.TVShow, local media.Index, only *int) []int {
	if only != nil {
		return []int{*only}
	}
	hasSpecials := local.HasSeason(0)
	var out []int
	for _, s := range show.Seasons {
		if s.SeasonNumber > 0 || hasSpecials {
			out = append(out, s.SeasonNumber)
		}
	}
	return out
}

type seasonResult struct {
	number int
	detail *tmdb.Season
	// originalTitles maps episode number to its originalTitleLanguage title.
	originalTitles map[int]string
	err            error
}

// fetchSeason loads a season and, concurrently, its original-language
// episode titles. Missing original titles are not an error.
func (p *Planner) fetchSeason(ctx context.Context, tvID int64, number int) seasonResult {
	titles := make(chan map[int]string, 1)
	go func() {
		if tmdb.PrimarySubtag(p.Options.Language) == originalTitleLanguage {
			titles <- nil
			return
		}
		t, _ := p.Source.EpisodeTitles(ctx, tvID, number, originalTitleLanguage)
		titles <- t
	}()
	detail, err := p.Source.Season(ctx, tvID, number, p.Options.Language)
	return seasonResult{number: number, detail: detail, originalTitles: <-titles, err: err}
}

func (p *Planner) planSeason(pl *plan.Plan, dir string, local media.Index, show *tmdb.TVShow, s seasonResult) {
	if p.Options.WriteImages {
		// TMDB's default season poster is usually the best curated one.
		poster := s.detail.PosterPath
		if poster == "" {
			poster = tmdb.BestPath(s.detail.Images.Posters, p.Options.ImageLanguages)
		}
		if poster != "" {
			pl.AddImage(media.SeasonPosterPath(dir, s.number), p.imageURL(poster), fmt.Sprintf("season %d poster", s.number))
		}
	}

	var missing []string
	for i := range s.detail.Episodes {
		ep := &s.detail.Episodes[i]
		files := local.Files(ep.SeasonNumber, ep.EpisodeNumber)
		if len(files) == 0 {
			missing = append(missing, fmt.Sprintf("E%02d", ep.EpisodeNumber))
			continue
		}
		var doc string
		if p.Options.WriteNFO {
			doc = nfo.Episode(ep, show, s.originalTitles[ep.EpisodeNumber], p.now())
		}
		for _, file := range files {
			if p.Options.WriteNFO {
				pl.AddNFO(media.NFOPath(file), doc)
			}
			if p.Options.WriteImages && ep.StillPath != "" {
				label := media.EpisodeKey{Season: ep.SeasonNumber, Episode: ep.EpisodeNumber}.String() + " thumb"
				pl.AddImage(media.EpisodeThumbPath(file), p.imageURL(ep.StillPath), label)
			}
		}
	}
	if len(missing) > 0 {
		p.logf("Season %d: no local file for %s, skipping", s.number, strings.Join(missing, ", "))
	}
}

// planArtwork adds poster, fanart and clearlogo downloads, preferring the
// best-rated image in the preferred languages over TMDB's default.
// target maps an artwork kind to its output path and log label.
func (p *Planner) planArtwork(pl *plan.Plan, imgs tmdb.ImageResults, defaultPoster, defaultBackdrop string, target func(artwork) (string, string)) {
	langs := p.Options.ImageLanguages
	sources := map[string]string{
		"poster":    firstNonEmpty(tmdb.BestPath(imgs.Posters, langs), defaultPoster),
		"fanart":    firstNonEmpty(tmdb.BestPath(imgs.Backdrops, langs), defaultBackdrop),
		"clearlogo": tmdb.BestPath(tmdb.RasterOnly(imgs.Logos), langs),
	}
	for _, a := range artworks {
		if src := sources[a.name]; src != "" {
			path, label := target(a)
			pl.AddImage(path, p.imageURL(src), label)
		}
	}
}

func (p *Planner) imageURL(path string) string { return tmdb.ImageURL(p.Options.ImageSize, path) }

func (p *Planner) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Planner) logf(format string, args ...any) {
	if p.Log != nil {
		fmt.Fprintf(p.Log, format+"\n", args...)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
