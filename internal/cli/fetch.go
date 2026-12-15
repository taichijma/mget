package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/0xtaichim/mget/internal/apperr"
	"github.com/0xtaichim/mget/internal/config"
	"github.com/0xtaichim/mget/internal/fetch"
	"github.com/0xtaichim/mget/internal/plan"
)

// fetchFlags are shared by `fetch movie` and `fetch tv`.
type fetchFlags struct {
	noImages   bool
	imagesOnly bool
	force      bool
	format     string
	dryRun     bool
	imageSize  string
	lang       string
}

func (ff *fetchFlags) register(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&ff.noImages, "no-images", false, "only generate NFO, skip image downloads")
	f.BoolVar(&ff.imagesOnly, "images-only", false, "only download images, skip NFO generation")
	f.BoolVarP(&ff.force, "force", "f", false, "overwrite existing files")
	f.StringVar(&ff.format, "format", "", "also write a machine-readable result to stdout: json")
	f.BoolVar(&ff.dryRun, "dry-run", false, "show what would be done without writing files")
	f.StringVar(&ff.imageSize, "image-size", "", "override image size (e.g. w500, w780, original)")
	f.StringVarP(&ff.lang, "lang", "l", "", "language override")
	cmd.MarkFlagsMutuallyExclusive("no-images", "images-only")
	_ = cmd.RegisterFlagCompletionFunc("format", cobra.FixedCompletions([]string{"json"}, cobra.ShellCompDirectiveNoFileComp))
}

func (ff *fetchFlags) validate() error {
	if ff.format != "" && ff.format != "json" {
		return apperr.New(apperr.KindUsage, "invalid --format %q (valid: json)", ff.format)
	}
	return nil
}

// fetchOutput is the `--format json` schema: id, title, then the report fields.
type fetchOutput struct {
	ID    int64   `json:"id"`
	Title *string `json:"title"`
	*plan.Report
}

func newFetchCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Fetch metadata and images for a movie or TV show",
	}
	cmd.AddCommand(newFetchMovieCmd(a), newFetchTVCmd(a))
	return cmd
}

func newFetchMovieCmd(a *app) *cobra.Command {
	var (
		id     int64
		output string
		ff     fetchFlags
	)
	cmd := &cobra.Command{
		Use:     "movie --id ID --output MEDIA_FILE",
		Short:   "Fetch movie metadata and images",
		Example: `  mget fetch movie --id 603 --output "/media/movies/The Matrix (1999)/The Matrix (1999).mkv"`,
		Args:    cobra.NoArgs,
		RunE: handler(func(cmd *cobra.Command, _ []string) error {
			return a.runFetch(cmd.Context(), ff, func(p *fetch.Planner) (*fetch.Result, error) {
				return p.Movie(cmd.Context(), id, output)
			})
		}),
	}
	cmd.Flags().Int64Var(&id, "id", 0, "TMDB movie ID")
	cmd.Flags().StringVarP(&output, "output", "o", "", "path to the source media file (.strm or video file)")
	_ = cmd.MarkFlagRequired("id")
	_ = cmd.MarkFlagRequired("output")
	ff.register(cmd)
	return cmd
}

func newFetchTVCmd(a *app) *cobra.Command {
	var (
		id     int64
		output string
		season int
		ff     fetchFlags
	)
	cmd := &cobra.Command{
		Use:   "tv --id ID --output SHOW_DIR",
		Short: "Fetch TV show metadata and images",
		Example: `  mget fetch tv --id 1396 --output "/media/tv/Breaking Bad"
  mget fetch tv --id 1396 --output "/media/tv/Breaking Bad" --season 1`,
		Args: cobra.NoArgs,
		RunE: handler(func(cmd *cobra.Command, _ []string) error {
			req := fetch.TVRequest{ID: id, Dir: output}
			if cmd.Flags().Changed("season") {
				if season < 0 {
					return apperr.New(apperr.KindUsage, "--season must not be negative")
				}
				req.Season = &season
			}
			return a.runFetch(cmd.Context(), ff, func(p *fetch.Planner) (*fetch.Result, error) {
				return p.TV(cmd.Context(), req)
			})
		}),
	}
	cmd.Flags().Int64Var(&id, "id", 0, "TMDB TV show ID")
	cmd.Flags().StringVarP(&output, "output", "o", "", "path to the TV show root directory")
	cmd.Flags().IntVar(&season, "season", 0, "only fetch a specific season (skips show-level files)")
	_ = cmd.MarkFlagRequired("id")
	_ = cmd.MarkFlagRequired("output")
	_ = cmd.MarkFlagDirname("output")
	ff.register(cmd)
	return cmd
}

// runFetch resolves config and flags, plans with build, executes the plan and
// reports. It returns an Incomplete error when any file failed.
func (a *app) runFetch(ctx context.Context, ff fetchFlags, build func(*fetch.Planner) (*fetch.Result, error)) error {
	if err := ff.validate(); err != nil {
		return err
	}
	cfg, err := a.store().Load()
	if err != nil {
		return err
	}
	client, hc, err := a.tmdbClient(cfg)
	if err != nil {
		return err
	}
	planner := &fetch.Planner{
		Source:  client,
		Options: planOptions(cfg, ff),
		Now:     a.env.Now,
		Log:     a.env.Stderr,
	}
	res, err := build(planner)
	if err != nil {
		return err
	}

	exec := &plan.Executor{
		Downloader:  plan.HTTPDownloader{Client: hc},
		Overwrite:   ff.force || cfg.Defaults.Overwrite,
		DryRun:      ff.dryRun,
		Concurrency: cfg.Concurrency(),
		Log:         a.env.Stderr,
	}
	report := exec.Execute(ctx, res.Plan)
	fmt.Fprintf(a.env.Stderr, "\n%s\n", report.Summary())

	if ff.format == "json" {
		if err := a.printJSON(fetchOutput{ID: res.ID, Title: nullable(res.Title), Report: report}); err != nil {
			return err
		}
	}
	if n := len(report.Errors); n > 0 {
		return apperr.Incomplete(n)
	}
	return nil
}

func planOptions(cfg config.Config, ff fetchFlags) fetch.Options {
	opts := fetch.Options{
		Language:       cfg.Defaults.Language,
		ImageSize:      cfg.Defaults.ImageSize,
		ImageLanguages: cfg.ImageLanguages(),
		WriteNFO:       !ff.imagesOnly,
		WriteImages:    !ff.noImages,
		Concurrency:    cfg.Concurrency(),
	}
	if ff.lang != "" {
		opts.Language = ff.lang
	}
	if ff.imageSize != "" {
		opts.ImageSize = ff.imageSize
	}
	return opts
}
