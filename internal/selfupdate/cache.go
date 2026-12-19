package selfupdate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const (
	cacheFile = "update-check.json"
	// DefaultTTL is how long a cached update check stays valid.
	DefaultTTL = 24 * time.Hour
)

// CacheData is what the update check remembers between runs. The JSON field
// names match the original so both builds can share the file.
type CacheData struct {
	LastChecked   time.Time `json:"lastChecked"`
	LatestVersion string    `json:"latestVersion"`
	ReleaseURL    string    `json:"releaseUrl"`
}

// CacheDir returns steamy's cache directory, or "" if it cannot be worked out.
// getenv is passed in (rather than calling os.Getenv) so tests control it.
func CacheDir(goos string, getenv func(string) string) string {
	home := getenv("HOME")
	if goos == "darwin" {
		if home == "" {
			return ""
		}
		return filepath.Join(home, "Library", "Caches", "steamy")
	}
	if xdg := getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "steamy")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".cache", "steamy")
}

// DefaultCacheDir is CacheDir for the running system.
func DefaultCacheDir() string { return CacheDir(runtime.GOOS, os.Getenv) }

// ReadCache returns the cached check if it is younger than ttl.
func ReadCache(dir string, ttl time.Duration, now time.Time) (CacheData, bool) {
	if dir == "" {
		return CacheData{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, cacheFile))
	if err != nil {
		return CacheData{}, false
	}
	var d CacheData
	if err := json.Unmarshal(raw, &d); err != nil || now.Sub(d.LastChecked) > ttl {
		return CacheData{}, false
	}
	return d, true
}

// WriteCache stores a check result. Failures are ignored: the cache is only
// an optimisation.
func WriteCache(dir string, d CacheData) {
	if dir == "" {
		return
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, cacheFile), raw, 0o644)
}
