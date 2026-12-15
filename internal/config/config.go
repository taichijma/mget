// Package config loads, validates and persists mget's user configuration.
//
// Every user-settable key is declared once in the keys table (keys.go); the
// CLI, `config list` and validation are all driven from that table.
package config

import (
	"strings"

	"github.com/0xtaichim/mget/internal/apperr"
)

// APIKeyEnv overrides tmdb.api_key at load time. It is never persisted.
const APIKeyEnv = "TMDB_API_KEY"

// Config mirrors the TOML file layout.
type Config struct {
	TMDB     TMDB     `toml:"tmdb"`
	Defaults Defaults `toml:"defaults"`
	Network  Network  `toml:"network"`
}

type TMDB struct {
	APIKey string `toml:"api_key"`
}

type Defaults struct {
	Language         string `toml:"language"`
	FallbackLanguage string `toml:"fallback_language"`
	ImageSize        string `toml:"image_size"`
	// ImageLanguage is a comma-separated preference list; empty means unset.
	ImageLanguage string `toml:"image_language,omitempty"`
	Overwrite     bool   `toml:"overwrite"`
}

type Network struct {
	Proxy               string `toml:"proxy,omitempty"`
	ConcurrentDownloads int    `toml:"concurrent_downloads"`
	// Timeout is the per-request timeout in seconds.
	Timeout int `toml:"timeout"`
}

// Default returns the configuration used when no file exists. Fields missing
// from a config file also keep these values.
func Default() Config {
	return Config{
		Defaults: Defaults{
			Language:         "zh-CN",
			FallbackLanguage: "en",
			ImageSize:        "original",
		},
		Network: Network{
			ConcurrentDownloads: 4,
			Timeout:             30,
		},
	}
}

// RequireAPIKey returns the TMDB key, or a config error explaining how to set it.
func (c Config) RequireAPIKey() (string, error) {
	if c.TMDB.APIKey == "" {
		return "", apperr.New(apperr.KindConfig,
			"TMDB API key not set. Use 'mget config set tmdb.api_key YOUR_KEY' or set %s env var.", APIKeyEnv)
	}
	return c.TMDB.APIKey, nil
}

// ImageLanguages is the parsed image language preference, most preferred first.
func (c Config) ImageLanguages() []string {
	var langs []string
	for _, part := range strings.Split(c.Defaults.ImageLanguage, ",") {
		if part = strings.TrimSpace(part); part != "" {
			langs = append(langs, part)
		}
	}
	return langs
}

// Concurrency is the bounded worker count for downloads and season fetches.
func (c Config) Concurrency() int {
	return max(c.Network.ConcurrentDownloads, 1)
}
