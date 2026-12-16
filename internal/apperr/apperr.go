// Package apperr defines the error kinds mget reports and the process exit
// code each one maps to. The exit codes are a public contract (see README).
package apperr

import (
	"errors"
	"fmt"
)

// Kind classifies an error for exit-code and message purposes.
type Kind int

const (
	// KindUnknown is used for errors that were never classified.
	KindUnknown Kind = iota
	KindNotFound
	KindNetwork
	KindAPI
	KindConfig
	KindFS
	KindIncomplete
	KindUsage
)

// ExitCode is the process exit code for errors of this kind.
func (k Kind) ExitCode() int {
	switch k {
	case KindNotFound:
		return 1
	case KindNetwork, KindAPI, KindUsage:
		return 2
	case KindConfig:
		return 3
	case KindFS:
		return 4
	case KindIncomplete:
		return 5
	default:
		return 1
	}
}

func (k Kind) prefix() string {
	switch k {
	case KindNotFound:
		return "Not found"
	case KindNetwork:
		return "Network error"
	case KindAPI:
		return "API error"
	case KindConfig:
		return "Config error"
	case KindFS:
		return "File system error"
	default:
		return ""
	}
}

// Error is a classified error. Msg is the human-readable detail; Err, when
// set, is the underlying cause and is included after Msg.
type Error struct {
	Kind Kind
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	detail := e.Msg
	switch {
	case detail == "" && e.Err != nil:
		detail = e.Err.Error()
	case e.Err != nil:
		detail += ": " + e.Err.Error()
	}
	if p := e.Kind.prefix(); p != "" {
		return p + ": " + detail
	}
	return detail
}

func (e *Error) Unwrap() error { return e.Err }

// New returns a classified error with a formatted message.
func New(kind Kind, format string, args ...any) error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// Wrap classifies err. It returns nil when err is nil and leaves errors that
// are already classified untouched, so the innermost classification wins.
func Wrap(kind Kind, err error) error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		return err
	}
	return &Error{Kind: kind, Err: err}
}

// Incomplete reports that a fetch finished but n items failed.
func Incomplete(n int) error {
	return &Error{Kind: KindIncomplete, Msg: fmt.Sprintf("%d item(s) failed", n)}
}

// KindOf returns the kind of the outermost classified error in err's chain.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindUnknown
}

// Is reports whether err is classified as kind.
func Is(err error, kind Kind) bool { return KindOf(err) == kind }

// ExitCode maps err to the process exit code; nil maps to 0.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	return KindOf(err).ExitCode()
}
