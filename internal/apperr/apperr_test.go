package apperr

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func TestExitCodes(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{New(KindNotFound, "x"), 1},
		{New(KindNetwork, "x"), 2},
		{New(KindAPI, "x"), 2},
		{New(KindUsage, "x"), 2},
		{New(KindConfig, "x"), 3},
		{New(KindFS, "x"), 4},
		{Incomplete(3), 5},
		{errors.New("plain"), 1},
		{fmt.Errorf("context: %w", New(KindConfig, "x")), 3},
	}
	for _, c := range cases {
		if got := ExitCode(c.err); got != c.want {
			t.Errorf("ExitCode(%v) = %d, want %d", c.err, got, c.want)
		}
	}
}

func TestMessages(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{New(KindNotFound, "No results found for '%s'", "x"), "Not found: No results found for 'x'"},
		{Wrap(KindFS, fs.ErrNotExist), "File system error: file does not exist"},
		{&Error{Kind: KindAPI, Msg: "decode", Err: errors.New("bad")}, "API error: decode: bad"},
		{Incomplete(2), "2 item(s) failed"},
	}
	for _, c := range cases {
		if got := c.err.Error(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestWrapKeepsInnermostKind(t *testing.T) {
	inner := New(KindNotFound, "gone")
	if got := Wrap(KindNetwork, inner); KindOf(got) != KindNotFound {
		t.Fatalf("kind = %v, want NotFound", KindOf(got))
	}
	if Wrap(KindFS, nil) != nil {
		t.Fatal("Wrap(nil) should be nil")
	}
	wrapped := Wrap(KindFS, fs.ErrPermission)
	if !errors.Is(wrapped, fs.ErrPermission) {
		t.Fatal("Wrap should preserve the cause for errors.Is")
	}
	if !Is(wrapped, KindFS) {
		t.Fatal("Is should report the wrapped kind")
	}
}
