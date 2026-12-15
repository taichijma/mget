package config

import (
	"strconv"
	"strings"

	"github.com/0xtaichim/mget/internal/apperr"
)

const (
	notSet = "(not set)"
	masked = "********"
)

// Key describes one user-settable configuration key.
type Key struct {
	// Name is the dotted name used on the command line, e.g. "defaults.language".
	Name   string
	Help   string
	Secret bool
	get    func(*Config) string
	set    func(*Config, string) error
}

// keys is the single source of truth for settable keys, in display order.
// Adding a key means adding a field to Config and an entry here.
var keys = []Key{
	{
		Name: "tmdb.api_key", Help: "TMDB v3 API key or v4 read token", Secret: true,
		get: func(c *Config) string { return c.TMDB.APIKey },
		set: func(c *Config, v string) error { c.TMDB.APIKey = strings.TrimSpace(v); return nil },
	},
	{
		Name: "defaults.language", Help: "metadata language",
		get: func(c *Config) string { return c.Defaults.Language },
		set: required("defaults.language", func(c *Config) *string { return &c.Defaults.Language }),
	},
	{
		Name: "defaults.fallback_language", Help: "language tried when the overview is empty",
		get: func(c *Config) string { return c.Defaults.FallbackLanguage },
		set: required("defaults.fallback_language", func(c *Config) *string { return &c.Defaults.FallbackLanguage }),
	},
	{
		Name: "defaults.image_size", Help: "image size, e.g. w780 or original",
		get: func(c *Config) string { return c.Defaults.ImageSize },
		set: required("defaults.image_size", func(c *Config) *string { return &c.Defaults.ImageSize }),
	},
	{
		Name: "defaults.image_language", Help: "comma-separated image language preference",
		get: func(c *Config) string { return c.Defaults.ImageLanguage },
		set: optional(func(c *Config) *string { return &c.Defaults.ImageLanguage }),
	},
	{
		Name: "defaults.overwrite", Help: "overwrite existing files by default",
		get: func(c *Config) string { return strconv.FormatBool(c.Defaults.Overwrite) },
		set: func(c *Config, v string) error {
			b, err := strconv.ParseBool(strings.TrimSpace(v))
			if err != nil || !isCanonicalBool(v) {
				return invalid("defaults.overwrite", v)
			}
			c.Defaults.Overwrite = b
			return nil
		},
	},
	{
		Name: "network.proxy", Help: "HTTP/HTTPS proxy URL",
		get: func(c *Config) string { return c.Network.Proxy },
		set: optional(func(c *Config) *string { return &c.Network.Proxy }),
	},
	{
		Name: "network.concurrent_downloads", Help: "parallel downloads",
		get: func(c *Config) string { return strconv.Itoa(c.Network.ConcurrentDownloads) },
		set: positive("network.concurrent_downloads", func(c *Config) *int { return &c.Network.ConcurrentDownloads }),
	},
	{
		Name: "network.timeout", Help: "request timeout in seconds",
		get: func(c *Config) string { return strconv.Itoa(c.Network.Timeout) },
		set: positive("network.timeout", func(c *Config) *int { return &c.Network.Timeout }),
	},
}

// Keys returns every settable key in display order.
func Keys() []Key { return append([]Key(nil), keys...) }

// KeyNames returns every key name in display order.
func KeyNames() []string {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.Name
	}
	return names
}

// LookupKey finds a key by its dotted name.
func LookupKey(name string) (Key, error) {
	for _, k := range keys {
		if k.Name == name {
			return k, nil
		}
	}
	return Key{}, apperr.New(apperr.KindUsage, "unknown config key %q (valid: %s)", name, strings.Join(KeyNames(), ", "))
}

// Get returns the raw value of k.
func (c Config) Get(k Key) string { return k.get(&c) }

// Display returns k's value for humans: secrets are masked and empty values
// shown as "(not set)".
func (c Config) Display(k Key) string {
	switch v := k.get(&c); {
	case v == "":
		return notSet
	case k.Secret:
		return masked
	default:
		return v
	}
}

// Set parses and stores value for k. An empty value clears optional keys.
func (c *Config) Set(k Key, value string) error { return k.set(c, value) }

func required(name string, field func(*Config) *string) func(*Config, string) error {
	return func(c *Config, v string) error {
		v = strings.TrimSpace(v)
		if v == "" {
			return apperr.New(apperr.KindConfig, "%s cannot be empty", name)
		}
		*field(c) = v
		return nil
	}
}

func optional(field func(*Config) *string) func(*Config, string) error {
	return func(c *Config, v string) error {
		*field(c) = strings.TrimSpace(v)
		return nil
	}
}

func positive(name string, field func(*Config) *int) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return invalid(name, v)
		}
		if n <= 0 {
			return apperr.New(apperr.KindConfig, "%s must be greater than 0", name)
		}
		*field(c) = n
		return nil
	}
}

// isCanonicalBool rejects the "1"/"t"/"F" spellings strconv.ParseBool accepts,
// so the stored value always round-trips as "true" or "false".
func isCanonicalBool(v string) bool {
	switch strings.TrimSpace(v) {
	case "true", "false":
		return true
	}
	return false
}

func invalid(name, v string) error {
	return apperr.New(apperr.KindConfig, "Invalid value for %s: %s", name, v)
}
