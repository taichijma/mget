// Package cli wires the cobra command tree to the internal packages. It owns
// flag parsing, dependency construction and output formatting; behaviour
// lives in fetch, plan, tmdb and config.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/taichijma/mget/internal/apperr"
	"github.com/taichijma/mget/internal/config"
	"github.com/taichijma/mget/internal/httpx"
	"github.com/taichijma/mget/internal/tmdb"
)

// Env is everything the CLI takes from the outside world. Tests construct it
// directly; main uses OSEnv.
type Env struct {
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	Now    func() time.Time
	// Transport, when set, replaces the network transport under the retry
	// layer (tests route every request to a fake TMDB server).
	Transport http.RoundTripper
	Version   string
}

// OSEnv is the production environment.
func OSEnv(version string) Env {
	return Env{Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv, Now: time.Now, Version: version}
}

// Run executes the command line args (without the program name) and returns
// the process exit code. Errors are printed to Env.Stderr.
func Run(ctx context.Context, args []string, env Env) int {
	root := newRoot(&app{env: env})
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}
	var classified *apperr.Error
	if !errors.As(err, &classified) {
		// Only cobra's own argument and flag parsing returns unclassified errors.
		err = &apperr.Error{Kind: apperr.KindUsage, Err: err}
		fmt.Fprintf(env.Stderr, "Error: %v\nRun '%s --help' for usage.\n", err, cmd.CommandPath())
		return apperr.ExitCode(err)
	}
	fmt.Fprintf(env.Stderr, "Error: %v\n", err)
	return apperr.ExitCode(err)
}

// app carries the environment into command handlers.
type app struct {
	env Env
}

func (a *app) store() *config.Store { return config.NewStore(a.env.Getenv) }

// handler adapts a command function so that every error it returns is
// classified, which lets Run tell handler failures from usage errors.
func handler(f func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := f(cmd, args)
		var classified *apperr.Error
		if err != nil && !errors.As(err, &classified) {
			return &apperr.Error{Kind: apperr.KindUnknown, Err: err}
		}
		return err
	}
}

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:           "mget",
		Short:         "Media metadata scraper for Emby/Kodi",
		Long:          "mget fetches TMDB metadata and writes Emby/Kodi compatible NFO files and artwork next to local media.",
		Version:       a.env.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(a.env.Stdout)
	root.SetErr(a.env.Stderr)
	root.AddCommand(newSearchCmd(a), newFetchCmd(a), newConfigCmd(a))
	return root
}

// tmdbClient builds the shared HTTP client and a TMDB client from cfg.
func (a *app) tmdbClient(cfg config.Config) (*tmdb.Client, *http.Client, error) {
	key, err := cfg.RequireAPIKey()
	if err != nil {
		return nil, nil, err
	}
	hc, err := httpx.NewClient(httpx.Options{
		Timeout:   time.Duration(cfg.Network.Timeout) * time.Second,
		Proxy:     cfg.Network.Proxy,
		UserAgent: "mget/" + a.env.Version,
		Base:      a.env.Transport,
	})
	if err != nil {
		return nil, nil, err
	}
	client := tmdb.New(hc, tmdb.Settings{
		APIKey:           key,
		FallbackLanguage: cfg.Defaults.FallbackLanguage,
		ImageLanguages:   cfg.ImageLanguages(),
	})
	return client, hc, nil
}

// printJSON writes v to stdout as indented JSON.
func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(a.env.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return apperr.Wrap(apperr.KindFS, err)
	}
	return nil
}

// nullable maps "" to JSON null, matching the documented output schema.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
