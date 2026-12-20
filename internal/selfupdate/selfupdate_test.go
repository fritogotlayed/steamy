package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fritogotlayed/steamy/internal/release"
)

// Ported from version-compare.test.ts.
func TestParseSemver(t *testing.T) {
	tests := map[string]struct {
		want SemVer
		ok   bool
	}{
		"v1.2.3":            {SemVer{1, 2, 3}, true},
		"1.2.3":             {SemVer{1, 2, 3}, true},
		"v0.1.6-1-g07d4545": {SemVer{0, 1, 6}, true},
		"not-a-version":     {SemVer{}, false},
		"":                  {SemVer{}, false},
		"dev":               {SemVer{}, false},
	}
	for in, tt := range tests {
		got, ok := ParseSemver(in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ParseSemver(%q) = %v, %v; want %v, %v", in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestIsNewer(t *testing.T) {
	tests := []struct {
		cur, lat string
		want     bool
	}{
		{"v0.1.0", "v1.0.0", true},
		{"v0.1.0", "v0.2.0", true},
		{"v0.1.0", "v0.1.1", true},
		{"v0.1.6", "v0.1.6", false},
		{"v1.0.0", "v0.9.0", false},
		{"v0.1.6-1-g07d4545", "v0.2.0", true},
		{"v0.1.6-1-g07d4545", "v0.1.6", false},
		{"invalid", "v1.0.0", false},
		{"v1.0.0", "invalid", false},
		{"v0.10.0", "v0.9.0", false}, // numeric, not string, comparison
		{"v0.2.0-rc1", "v0.2.0", true},
		{"v0.2.0-RC2-3-gabc123", "v0.2.0", true},
		{"v0.2.0", "v0.2.0-rc1", false},
		{"v0.2.0-rc1", "v0.2.0-rc2", false}, // candidates are not compared with each other
		{"v0.1.10", "v0.2.0-rc1", true},
		{"v0.2.0-beta1", "v0.2.0", true},
		{"v0.2.0-alpha.1", "v0.2.0", true},
		{"v0.2.0-pre1", "v0.2.0", true},
	}
	for _, tt := range tests {
		if got := IsNewer(tt.cur, tt.lat); got != tt.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tt.cur, tt.lat, got, tt.want)
		}
	}
}

func TestCacheDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"linux", map[string]string{"HOME": "/h", "XDG_CACHE_HOME": "/x"}, "/x/steamy"},
		{"linux", map[string]string{"HOME": "/h"}, "/h/.cache/steamy"},
		{"linux", map[string]string{}, ""},
		{"darwin", map[string]string{"HOME": "/h", "XDG_CACHE_HOME": "/x"}, "/h/Library/Caches/steamy"},
	}
	for _, tt := range tests {
		if got := CacheDir(tt.goos, env(tt.env)); got != tt.want {
			t.Errorf("CacheDir(%s, %v) = %q, want %q", tt.goos, tt.env, got, tt.want)
		}
	}
}

func TestCacheRoundTripAndTTL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "steamy")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	WriteCache(dir, CacheData{LastChecked: now, LatestVersion: "v1.0.0", ReleaseURL: "u"})

	if d, ok := ReadCache(dir, DefaultTTL, now.Add(time.Hour)); !ok || d.LatestVersion != "v1.0.0" {
		t.Errorf("ReadCache(fresh) = %+v, %v", d, ok)
	}
	if _, ok := ReadCache(dir, DefaultTTL, now.Add(DefaultTTL)); !ok {
		t.Error("ReadCache treated an entry exactly DefaultTTL old as stale")
	}
	if _, ok := ReadCache(dir, DefaultTTL, now.Add(DefaultTTL+time.Second)); ok {
		t.Error("ReadCache returned an entry older than DefaultTTL")
	}
	if _, ok := ReadCache(dir, DefaultTTL, now.Add(25*time.Hour)); ok {
		t.Error("ReadCache returned a stale entry")
	}
	if _, ok := ReadCache("", DefaultTTL, now); ok {
		t.Error("ReadCache with no dir returned data")
	}
}

// The cache file written by the TypeScript build must stay readable.
func TestCacheReadsOriginalFormat(t *testing.T) {
	dir := t.TempDir()
	raw := `{"lastChecked":"2026-12-19T10:00:00.000Z","latestVersion":"v0.2.0","releaseUrl":"https://example.com"}`
	if err := os.WriteFile(filepath.Join(dir, cacheFile), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	d, ok := ReadCache(dir, DefaultTTL, time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC))
	if !ok || d.LatestVersion != "v0.2.0" {
		t.Errorf("ReadCache() = %+v, %v", d, ok)
	}
}

func releaseServer(t *testing.T, tag string, hits *int) *release.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*hits++
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example.com/%s"}`, tag, tag)
	}))
	t.Cleanup(srv.Close)
	return &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
}

func TestCheckerUsesCache(t *testing.T) {
	hits := 0
	c := Checker{Client: releaseServer(t, "v0.3.0", &hits), CacheDir: t.TempDir(), Current: "v0.2.0"}

	n := c.Check(context.Background())
	if n == nil || n.LatestVersion != "v0.3.0" {
		t.Fatalf("Check() = %+v", n)
	}
	if n := c.Check(context.Background()); n == nil || hits != 1 {
		t.Errorf("second Check() hit the network (%d hits) or lost the notice", hits)
	}

	c.Current = "v0.3.0"
	if n := c.Check(context.Background()); n != nil {
		t.Error("Check() offered an update to the same version")
	}
	c.Current = "dev"
	if n := c.Check(context.Background()); n != nil {
		t.Error("Check() offered an update to a dev build")
	}
}

func TestCheckerNetworkFailureMeansNoNotice(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	dir := t.TempDir()
	c := Checker{Client: &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}, CacheDir: dir, Current: "v0.2.0"}
	if n := c.Check(context.Background()); n != nil {
		t.Errorf("Check() = %+v; want no notice", n)
	}
	// A failed check is not cached, so the next run tries again.
	if _, ok := ReadCache(dir, DefaultTTL, time.Now()); ok {
		t.Error("a failed check was cached")
	}
}

func TestAssetName(t *testing.T) {
	if n, err := AssetName("linux", "amd64"); err != nil || n != "steamy-linux-x86_64" {
		t.Errorf("AssetName(linux/amd64) = %s, %v", n, err)
	}
	if _, err := AssetName("windows", "amd64"); err == nil {
		t.Error("AssetName(windows) should be unsupported")
	}
}

func TestIsSourceInstall(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !IsSourceInstall(filepath.Join(repo, "bin", "steamy")) {
		t.Error("binary in repo/bin not detected as a source install")
	}
	// Three directories are checked: the binary's own and two above it.
	if !IsSourceInstall(filepath.Join(repo, "a", "b", "steamy")) {
		t.Error("binary in repo/a/b not detected as a source install")
	}
	if IsSourceInstall(filepath.Join(repo, "a", "b", "c", "steamy")) {
		t.Error("binary four levels down detected as a source install")
	}
	if IsSourceInstall(filepath.Join(t.TempDir(), "steamy")) {
		t.Error("plain directory detected as a source install")
	}
}

func TestApply(t *testing.T) {
	newBinary := "#!/bin/sh\necho new\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, newBinary)
	}))
	defer srv.Close()

	setup := func(t *testing.T, size int64) (string, *release.Release) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "steamy")
		if err := os.WriteFile(exe, []byte("old"), 0o700); err != nil {
			t.Fatal(err)
		}
		rel := &release.Release{TagName: "v9.9.9", Assets: []release.Asset{
			{Name: "steamy-linux-x86_64", BrowserDownloadURL: srv.URL + "/bin", Size: size},
		}}
		return exe, rel
	}

	t.Run("makes the new binary executable", func(t *testing.T) {
		exe, rel := setup(t, int64(len(newBinary)))
		if err := os.Chmod(exe, 0o644); err != nil {
			t.Fatal(err)
		}
		u := Updater{HTTP: srv.Client(), Exe: exe, Validate: func(string) error { return nil }}
		if err := u.Apply(context.Background(), rel, "linux", "amd64"); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(exe); info.Mode().Perm() != 0o755 {
			t.Errorf("mode = %v, want 0755", info.Mode().Perm())
		}
	})

	t.Run("replaces the binary", func(t *testing.T) {
		exe, rel := setup(t, int64(len(newBinary)))
		u := Updater{HTTP: srv.Client(), Exe: exe, Validate: func(string) error { return nil }}
		if err := u.Apply(context.Background(), rel, "linux", "amd64"); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(exe)
		info, _ := os.Stat(exe)
		if string(got) != newBinary || info.Mode().Perm()&0o111 == 0 {
			t.Errorf("binary = %q mode %v", got, info.Mode())
		}
		assertOnlyFile(t, filepath.Dir(exe))
	})

	t.Run("validation failure keeps the old binary", func(t *testing.T) {
		exe, rel := setup(t, 0)
		u := Updater{HTTP: srv.Client(), Exe: exe, Validate: func(string) error { return errors.New("bad") }}
		if err := u.Apply(context.Background(), rel, "linux", "amd64"); err == nil {
			t.Fatal("Apply() should fail")
		}
		if got, _ := os.ReadFile(exe); string(got) != "old" {
			t.Errorf("binary changed to %q", got)
		}
		assertOnlyFile(t, filepath.Dir(exe))
	})

	t.Run("size mismatch is rejected", func(t *testing.T) {
		exe, rel := setup(t, 12345)
		u := Updater{HTTP: srv.Client(), Exe: exe, Validate: func(string) error { return nil }}
		if err := u.Apply(context.Background(), rel, "linux", "amd64"); err == nil {
			t.Fatal("Apply() should fail on a short download")
		}
		assertOnlyFile(t, filepath.Dir(exe))
	})

	t.Run("download failure keeps the old binary", func(t *testing.T) {
		exe, rel := setup(t, 0)
		rel.Assets[0].BrowserDownloadURL = srv.URL + "/missing"
		failing := httptest.NewServer(http.NotFoundHandler())
		defer failing.Close()
		rel.Assets[0].BrowserDownloadURL = failing.URL + "/bin"
		u := Updater{HTTP: failing.Client(), Exe: exe, Validate: func(string) error { return nil }}
		if err := u.Apply(context.Background(), rel, "linux", "amd64"); err == nil {
			t.Fatal("Apply() should fail when the download fails")
		}
		if got, _ := os.ReadFile(exe); string(got) != "old" {
			t.Errorf("binary changed to %q", got)
		}
		assertOnlyFile(t, filepath.Dir(exe))
	})

	t.Run("missing asset", func(t *testing.T) {
		exe, rel := setup(t, 0)
		u := Updater{HTTP: srv.Client(), Exe: exe}
		if err := u.Apply(context.Background(), rel, "darwin", "arm64"); err == nil {
			t.Fatal("Apply() should fail without a matching asset")
		}
	})
}

// assertOnlyFile checks no temporary files were left in dir.
func assertOnlyFile(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("leftover files: %v", names)
	}
}
