package cli

import (
	"github.com/spf13/cobra"

	"github.com/0xtaichim/mget/internal/apperr"
	"github.com/0xtaichim/mget/internal/tmdb"
)

// searchOutput is the `mget search` JSON schema.
type searchOutput struct {
	Results      []searchHit `json:"results"`
	TotalResults int         `json:"total_results"`
}

type searchHit struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title"`
	Year          *string  `json:"year"`
	Overview      string   `json:"overview"`
	PosterURL     *string  `json:"poster_url"`
	VoteAverage   *float64 `json:"vote_average"`
}

func newSearchCmd(a *app) *cobra.Command {
	var (
		mediaType string
		year      int
		lang      string
	)
	cmd := &cobra.Command{
		Use:   "search QUERY",
		Short: "Search for movies or TV shows on TMDB",
		Example: `  mget search "The Matrix"
  mget search "The Matrix" --type movie --year 1999
  mget search "Breaking Bad" --type tv --lang zh-CN`,
		Args: cobra.ExactArgs(1),
		RunE: handler(func(cmd *cobra.Command, args []string) error {
			mt, err := tmdb.ParseMediaType(mediaType)
			if err != nil {
				return err
			}
			cfg, err := a.store().Load()
			if err != nil {
				return err
			}
			client, _, err := a.tmdbClient(cfg)
			if err != nil {
				return err
			}
			if lang == "" {
				lang = cfg.Defaults.Language
			}
			found, err := client.Search(cmd.Context(), args[0], mt, year, lang)
			if err != nil {
				return err
			}
			if len(found.Results) == 0 {
				return apperr.New(apperr.KindNotFound, "No results found for '%s'", args[0])
			}
			return a.printJSON(toSearchOutput(found))
		}),
	}
	f := cmd.Flags()
	f.StringVarP(&mediaType, "type", "t", string(tmdb.MediaMovie), "media type: movie or tv")
	f.IntVarP(&year, "year", "y", 0, "filter by release year (movies) or first air year (TV)")
	f.StringVarP(&lang, "lang", "l", "", "language override (e.g. zh-CN, en)")
	_ = cmd.RegisterFlagCompletionFunc("type", cobra.FixedCompletions([]string{"movie", "tv"}, cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func toSearchOutput(found *tmdb.SearchResults) searchOutput {
	out := searchOutput{Results: make([]searchHit, 0, len(found.Results)), TotalResults: found.TotalResults}
	for _, r := range found.Results {
		hit := searchHit{
			ID:            r.ID,
			Title:         r.Title,
			OriginalTitle: r.OriginalTitle,
			Overview:      r.Overview,
			VoteAverage:   r.VoteAverage,
		}
		if len(r.ReleaseDate) >= 4 {
			hit.Year = nullable(r.ReleaseDate[:4])
		}
		if r.PosterPath != "" {
			hit.PosterURL = nullable(tmdb.ImageURL("w500", r.PosterPath))
		}
		out.Results = append(out.Results, hit)
	}
	return out
}
