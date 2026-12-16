// Package plan collects the files a fetch should produce and then writes them
// in one pass.
//
// Separating planning from execution keeps the TMDB-to-file mapping free of
// I/O, lets --dry-run report exactly what would happen (including skips), and
// lets every image download run concurrently.
package plan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/taichijma/mget/internal/fsutil"
	"github.com/taichijma/mget/internal/parallel"
)

// FilePerm is the mode for written NFO and image files (subject to umask).
const FilePerm fs.FileMode = 0o644

type itemKind int

const (
	kindNFO itemKind = iota
	kindImage
)

// Item is one planned output file.
type Item struct {
	Path  string
	Label string
	kind  itemKind
	nfo   string
	url   string
}

// IsImage reports whether the item is an image download.
func (it Item) IsImage() bool { return it.kind == kindImage }

// URL is the download source of an image item.
func (it Item) URL() string { return it.url }

// Plan is an ordered list of output files plus failures found while planning.
// The zero value is ready to use.
type Plan struct {
	items    []Item
	failures []Failure
}

// AddNFO plans writing content to path.
func (p *Plan) AddNFO(path, content string) {
	p.items = append(p.items, Item{Path: path, Label: "nfo", kind: kindNFO, nfo: content})
}

// AddImage plans downloading url to path; label describes it in logs.
func (p *Plan) AddImage(path, url, label string) {
	p.items = append(p.items, Item{Path: path, Label: label, kind: kindImage, url: url})
}

// Fail records a failure that happened while planning (e.g. a season that
// could not be fetched). It is reported alongside execution failures.
func (p *Plan) Fail(target string, err error) {
	p.failures = append(p.failures, Failure{File: target, Error: err.Error()})
}

// Items returns the planned files in order.
func (p *Plan) Items() []Item { return append([]Item(nil), p.items...) }

// Failures returns the planning failures in order.
func (p *Plan) Failures() []Failure { return append([]Failure(nil), p.failures...) }

// Failure is one file (or planning target) that could not be produced.
type Failure struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// Report is the outcome of executing a plan. Its JSON form is part of the
// `--format json` contract.
type Report struct {
	FilesWritten []string  `json:"files_written"`
	FilesSkipped []string  `json:"files_skipped"`
	FilesPlanned []string  `json:"files_planned,omitempty"`
	Errors       []Failure `json:"errors"`
	DryRun       bool      `json:"-"`
}

// Summary is the one-line human summary printed after a run.
func (r *Report) Summary() string {
	if r.DryRun {
		return fmt.Sprintf("Dry run: %d planned, %d skipped, %d errors", len(r.FilesPlanned), len(r.FilesSkipped), len(r.Errors))
	}
	return fmt.Sprintf("Done: %d written, %d skipped, %d errors", len(r.FilesWritten), len(r.FilesSkipped), len(r.Errors))
}

// Downloader fetches url into path atomically.
type Downloader interface {
	Download(ctx context.Context, url, path string) error
}

// Executor writes a plan to disk.
type Executor struct {
	Downloader Downloader
	// Overwrite replaces existing files; otherwise they are skipped.
	Overwrite bool
	// DryRun reports what would be written without touching the filesystem.
	DryRun bool
	// Concurrency bounds parallel downloads (minimum 1).
	Concurrency int
	// Log receives one human-readable line per file; nil discards.
	Log io.Writer
}

// Execute writes NFOs in plan order, then downloads images concurrently.
// Per-file failures are collected in the report, never returned.
func (e *Executor) Execute(ctx context.Context, p *Plan) *Report {
	r := &Report{
		FilesWritten: []string{},
		FilesSkipped: []string{},
		Errors:       append([]Failure{}, p.failures...),
		DryRun:       e.DryRun,
	}
	var downloads []Item

	for _, it := range p.items {
		if !e.Overwrite && exists(it.Path) {
			e.logf("Skipped (exists): %s", it.Path)
			r.FilesSkipped = append(r.FilesSkipped, it.Path)
			continue
		}
		if e.DryRun {
			if it.IsImage() {
				e.logf("[dry-run] Would download %s -> %s", it.Label, it.Path)
			} else {
				e.logf("[dry-run] Would write: %s", it.Path)
			}
			r.FilesPlanned = append(r.FilesPlanned, it.Path)
			continue
		}
		if it.IsImage() {
			downloads = append(downloads, it)
			continue
		}
		if err := fsutil.WriteFile(it.Path, []byte(it.nfo), FilePerm); err != nil {
			e.recordFailure(r, it, err)
			continue
		}
		e.logf("Written: %s", it.Path)
		r.FilesWritten = append(r.FilesWritten, it.Path)
	}

	errs := parallel.Map(ctx, e.Concurrency, downloads, func(ctx context.Context, it Item) error {
		return e.Downloader.Download(ctx, it.url, it.Path)
	})
	for i, err := range errs {
		it := downloads[i]
		if err != nil {
			e.recordFailure(r, it, err)
			continue
		}
		e.logf("Downloaded: %s -> %s", it.Label, it.Path)
		r.FilesWritten = append(r.FilesWritten, it.Path)
	}
	return r
}

func (e *Executor) recordFailure(r *Report, it Item, err error) {
	e.logf("Failed: %s - %v", it.Label, err)
	r.Errors = append(r.Errors, Failure{File: it.Path, Error: err.Error()})
}

func (e *Executor) logf(format string, args ...any) {
	if e.Log != nil {
		fmt.Fprintf(e.Log, format+"\n", args...)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil || !errors.Is(err, fs.ErrNotExist)
}
