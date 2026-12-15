package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/taichijma/mget/internal/apperr"
	"github.com/taichijma/mget/internal/fsutil"
)

// PathEnv overrides the config file location.
const PathEnv = "MGET_CONFIG"

// Store reads and writes the config file at Path. Getenv supplies environment
// overrides; tests inject a fake instead of mutating the process environment.
type Store struct {
	Path   string
	Getenv func(string) string
}

// DefaultPath is $MGET_CONFIG, or <user config dir>/mget/config.toml.
func DefaultPath(getenv func(string) string) string {
	if p := getenv(PathEnv); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "mget", "config.toml")
}

// NewStore returns a store at the default path that reads the given environment.
func NewStore(getenv func(string) string) *Store {
	return &Store{Path: DefaultPath(getenv), Getenv: getenv}
}

// Load reads the file (or defaults) and applies environment overrides.
func (s *Store) Load() (Config, error) {
	cfg, err := s.LoadFile()
	if err != nil {
		return cfg, err
	}
	if s.Getenv != nil {
		if key := s.Getenv(APIKeyEnv); key != "" {
			cfg.TMDB.APIKey = key
		}
	}
	return cfg, nil
}

// LoadFile reads only the persisted file, without environment overrides, so
// that `config set` never writes an env-provided key to disk.
func (s *Store) LoadFile() (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, apperr.Wrap(apperr.KindFS, err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, &apperr.Error{Kind: apperr.KindConfig, Msg: "invalid " + s.Path, Err: err}
	}
	return cfg, nil
}

// Save writes cfg atomically with owner-only permissions, since it may hold
// the API key.
func (s *Store) Save(cfg Config) error {
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if err := enc.Encode(cfg); err != nil {
		return apperr.Wrap(apperr.KindConfig, err)
	}
	if err := fsutil.WriteFile(s.Path, buf.Bytes(), 0o600); err != nil {
		return apperr.Wrap(apperr.KindFS, err)
	}
	return nil
}
