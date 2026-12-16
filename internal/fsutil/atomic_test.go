package fsutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteFileCreatesParentsAndReplaces(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a", "b", "file.txt")

	for _, content := range []string{"hello", "world"} {
		if err := WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != content {
			t.Fatalf("content = %q, want %q", got, content)
		}
	}
	assertNoTempFiles(t, filepath.Dir(target))
}

func TestWriteFileAllowsEmpty(t *testing.T) {
	target := filepath.Join(t.TempDir(), "empty")
	if err := WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(target); err != nil || info.Size() != 0 {
		t.Fatalf("stat = %v, %v", info, err)
	}
}

func TestWriteAtomicStreams(t *testing.T) {
	target := filepath.Join(t.TempDir(), "img.jpg")
	n, err := WriteAtomic(target, strings.NewReader("jpegdata"), 0o644)
	if err != nil || n != 8 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestWriteAtomicRejectsEmptyAndKeepsOld(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "img.jpg")
	if err := WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteAtomic(target, strings.NewReader(""), 0o644); !errors.Is(err, ErrEmpty) {
		t.Fatalf("err = %v, want ErrEmpty", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "old" {
		t.Fatalf("old content clobbered: %q", got)
	}
	assertNoTempFiles(t, dir)
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestWriteAtomicCleansUpOnReadError(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "img.jpg")
	if _, err := WriteAtomic(target, failingReader{}, 0o644); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("target should not exist after a failed write")
	}
	assertNoTempFiles(t, dir)
}

func TestWriteFileHonoursPerm(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	target := filepath.Join(t.TempDir(), "secret.toml")
	if err := WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm = %o, want 600", perm)
	}
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".mget-tmp") {
			t.Fatalf("leftover temp file %s", e.Name())
		}
	}
}
