// Package fsutil holds filesystem helpers shared by every writer in mget.
package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrEmpty is returned by WriteAtomic when the reader produced no bytes.
var ErrEmpty = errors.New("empty content")

// WriteFile atomically replaces path with data. See WriteAtomic.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	_, err := writeAtomic(path, func(w io.Writer) (int64, error) {
		n, err := w.Write(data)
		return int64(n), err
	}, perm, true)
	return err
}

// WriteAtomic streams r into path via a sibling temp file and rename, so
// readers and interrupted runs never observe a partially written file.
// Missing parent directories are created. perm is subject to the umask.
// An empty r is rejected with ErrEmpty and leaves path untouched.
func WriteAtomic(path string, r io.Reader, perm fs.FileMode) (int64, error) {
	return writeAtomic(path, func(w io.Writer) (int64, error) { return io.Copy(w, r) }, perm, false)
}

func writeAtomic(path string, fill func(io.Writer) (int64, error), perm fs.FileMode, allowEmpty bool) (n int64, err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	f, err := createTemp(dir, filepath.Base(path), perm)
	if err != nil {
		return 0, err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()

	if n, err = fill(f); err != nil {
		return n, err
	}
	if n == 0 && !allowEmpty {
		return 0, ErrEmpty
	}
	if err = f.Sync(); err != nil {
		return n, err
	}
	if err = f.Close(); err != nil {
		return n, err
	}
	return n, os.Rename(tmp, path)
}

// createTemp is os.CreateTemp with a caller-chosen mode: os.CreateTemp always
// uses 0600, which would hide media artwork from a media server running as
// another user.
func createTemp(dir, base string, perm fs.FileMode) (*os.File, error) {
	for range 10 {
		var suffix [6]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			return nil, err
		}
		name := filepath.Join(dir, fmt.Sprintf(".%s.%s.mget-tmp", base, hex.EncodeToString(suffix[:])))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, err
	}
	return nil, fmt.Errorf("could not create a temp file in %s", dir)
}
