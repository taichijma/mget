package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/0xtaichim/mget/internal/apperr"
)

func mustKey(t *testing.T, name string) Key {
	t.Helper()
	k, err := LookupKey(name)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEveryKeyRoundTrips(t *testing.T) {
	cfg := Default()
	for _, k := range Keys() {
		sample := "value"
		switch k.Name {
		case "defaults.overwrite":
			sample = "true"
		case "network.concurrent_downloads", "network.timeout":
			sample = "7"
		}
		if err := cfg.Set(k, sample); err != nil {
			t.Fatalf("%s: %v", k.Name, err)
		}
		if got := cfg.Get(k); got != sample {
			t.Errorf("%s = %q, want %q", k.Name, got, sample)
		}
	}
}

func TestKeyNamesAreUniqueAndDotted(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range KeyNames() {
		if seen[name] {
			t.Errorf("duplicate key %s", name)
		}
		seen[name] = true
		if !strings.Contains(name, ".") {
			t.Errorf("key %s is not dotted", name)
		}
	}
}

func TestRejectsInvalidValues(t *testing.T) {
	cfg := Default()
	cases := map[string]string{
		"network.concurrent_downloads": "0",
		"network.timeout":              "abc",
		"defaults.overwrite":           "yes",
		"defaults.language":            " ",
	}
	for name, value := range cases {
		err := cfg.Set(mustKey(t, name), value)
		if !apperr.Is(err, apperr.KindConfig) {
			t.Errorf("Set(%s, %q) err = %v, want config error", name, value, err)
		}
	}
	if err := cfg.Set(mustKey(t, "defaults.overwrite"), "1"); err == nil {
		t.Error("non-canonical bool should be rejected")
	}
}

func TestEmptyValueClearsOptionalKeys(t *testing.T) {
	cfg := Default()
	proxy := mustKey(t, "network.proxy")
	_ = cfg.Set(proxy, "http://p:1")
	_ = cfg.Set(proxy, "")
	if cfg.Network.Proxy != "" || cfg.Display(proxy) != notSet {
		t.Fatalf("proxy not cleared: %q / %q", cfg.Network.Proxy, cfg.Display(proxy))
	}
}

func TestDisplayMasksSecrets(t *testing.T) {
	cfg := Default()
	k := mustKey(t, "tmdb.api_key")
	if got := cfg.Display(k); got != notSet {
		t.Fatalf("unset key displayed as %q", got)
	}
	_ = cfg.Set(k, "  abc  ")
	if got := cfg.Display(k); got != masked {
		t.Fatalf("secret displayed as %q", got)
	}
	if cfg.Get(k) != "abc" {
		t.Fatalf("api key not trimmed: %q", cfg.Get(k))
	}
}

func TestImageLanguages(t *testing.T) {
	cfg := Default()
	_ = cfg.Set(mustKey(t, "defaults.image_language"), " zh, en ,,ja")
	if got, want := cfg.ImageLanguages(), []string{"zh", "en", "ja"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if langs := Default().ImageLanguages(); len(langs) != 0 {
		t.Fatalf("default image languages = %v", langs)
	}
}

func TestLookupUnknownKeyIsUsageError(t *testing.T) {
	if _, err := LookupKey("nope"); !apperr.Is(err, apperr.KindUsage) {
		t.Fatalf("err = %v", err)
	}
}

func TestRequireAPIKey(t *testing.T) {
	cfg := Default()
	if _, err := cfg.RequireAPIKey(); !apperr.Is(err, apperr.KindConfig) {
		t.Fatalf("err = %v", err)
	}
	cfg.TMDB.APIKey = "k"
	if key, err := cfg.RequireAPIKey(); err != nil || key != "k" {
		t.Fatalf("key=%q err=%v", key, err)
	}
}

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestStoreMissingFileUsesDefaults(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "none.toml"), Getenv: env(nil)}
	cfg, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v", cfg)
	}
}

func TestStorePartialFileKeepsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[defaults]\nlanguage = \"en\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := (&Store{Path: path}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Defaults.Language != "en" || cfg.Defaults.ImageSize != "original" || cfg.Network.ConcurrentDownloads != 4 {
		t.Fatalf("got %+v", cfg)
	}
}

func TestStoreSaveLoadRoundTrip(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "nested", "config.toml")}
	cfg := Default()
	cfg.TMDB.APIKey = "secret"
	cfg.Defaults.ImageLanguage = "zh,en"
	cfg.Network.Timeout = 9
	if err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("got %+v, want %+v", got, cfg)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(s.Path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("perm = %o", info.Mode().Perm())
		}
	}
}

func TestStoreEnvOverridesOnlyOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	s := &Store{Path: path, Getenv: env(map[string]string{APIKeyEnv: "from-env"})}
	cfg, _ := s.Load()
	if cfg.TMDB.APIKey != "from-env" {
		t.Fatalf("env override not applied: %q", cfg.TMDB.APIKey)
	}
	file, _ := s.LoadFile()
	if file.TMDB.APIKey != "" {
		t.Fatalf("LoadFile must ignore env, got %q", file.TMDB.APIKey)
	}
}

func TestStoreInvalidFileIsConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(path, []byte("not = [valid"), 0o600)
	if _, err := (&Store{Path: path}).Load(); !apperr.Is(err, apperr.KindConfig) {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultPathHonoursEnv(t *testing.T) {
	if got := DefaultPath(env(map[string]string{PathEnv: "/x/c.toml"})); got != "/x/c.toml" {
		t.Fatalf("got %q", got)
	}
	if got := DefaultPath(env(nil)); !strings.HasSuffix(got, filepath.Join("mget", "config.toml")) {
		t.Fatalf("got %q", got)
	}
}
