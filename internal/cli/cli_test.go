package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/release"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
	"github.com/fritogotlayed/steamy/internal/version"
)

// fakeRunner records commands instead of running them. Only `tar` is passed
// through to the real binary, so download tests exercise real extraction.
type fakeRunner struct {
	running    bool
	runningErr error // returned by ProcessRunning
	missing    map[string]bool
	started    [][]string
	ran        [][]string
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.missing[name] {
		return "", exec.ErrNotFound
	}
	return "/usr/bin/" + name, nil
}

func (f *fakeRunner) Start(name string, args ...string) error {
	f.started = append(f.started, append([]string{name}, args...))
	return nil
}

func (f *fakeRunner) Run(name string, args ...string) error {
	f.ran = append(f.ran, append([]string{name}, args...))
	if name == "tar" {
		return exec.Command(name, args...).Run()
	}
	return nil
}

// ProcessRunning reports f.running for "steam" only, so a check for any
// other process name makes the launch tests fail.
func (f *fakeRunner) ProcessRunning(name string) (bool, error) {
	return f.running && name == "steam", f.runningErr
}

type fakePrompter struct {
	selects    []string
	multi      []string
	multiErr   error
	inputs     []string
	confirm    bool
	confirmErr error
}

func (f *fakePrompter) Select(string, []ui.Option) (string, error) {
	if len(f.selects) == 0 {
		return "", ui.ErrCancelled
	}
	v := f.selects[0]
	f.selects = f.selects[1:]
	return v, nil
}

func (f *fakePrompter) MultiSelect(string, []ui.Option) ([]string, error) { return f.multi, f.multiErr }
func (f *fakePrompter) Confirm(string) (bool, error)                      { return f.confirm, f.confirmErr }

func (f *fakePrompter) Input(string, func(string) error) (string, error) {
	v := f.inputs[0]
	f.inputs = f.inputs[1:]
	return v, nil
}

// fixture is a fake home directory with a flatpak Steam install.
type fixture struct {
	home, root, lib2 string
	app              *App
	runner           *fakeRunner
	prompt           *fakePrompter
	out, err         *bytes.Buffer
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func acf(id, name, dir string) string {
	return fmt.Sprintf("\"AppState\"\n{\n\t\"appid\"\t\t\"%s\"\n\t\"name\"\t\t\"%s\"\n\t\"installdir\"\t\t\"%s\"\n}\n", id, name, dir)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, ".var", "app", steam.FlatpakAppID, ".local", "share", "Steam")
	lib2 := filepath.Join(home, "SecondDrive")
	writeFile(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		`"libraryfolders" { "0" { "path" "`+root+`" } "1" { "path" "`+lib2+`" } }`)
	writeFile(t, filepath.Join(root, "steamapps", "appmanifest_1174180.acf"), acf("1174180", "Red Dead Redemption 2", "Red Dead Redemption 2"))
	writeFile(t, filepath.Join(root, "steamapps", "appmanifest_10.acf"), acf("10", "Counter-Strike", "Half-Life"))
	writeFile(t, filepath.Join(lib2, "steamapps", "appmanifest_20.acf"), acf("20", "Team Fortress Classic", "Half-Life"))
	writeFile(t, filepath.Join(lib2, "steamapps", "appmanifest_30.acf"), acf("30", "Counter-Strike: Source", "css"))
	writeFile(t, filepath.Join(root, "config", "config.vdf"), `"InstallConfigStore" { "Software" { "Valve" { "Steam" {
		"CompatToolMapping" {
			"0" { "name" "GE-Proton11-1" }
			"10" { "name" "GE-Proton10-25" }
			"20" { "name" "GE-Proton10-25" }
		}
	} } } }`)
	for _, tool := range []string{"GE-Proton10-25", "GE-Proton11-1", "GE-Proton9-1", "LegacyRuntime"} {
		writeFile(t, filepath.Join(root, "compatibilitytools.d", tool, "proton"), strings.Repeat("x", 2048))
	}

	runner := &fakeRunner{running: true}
	prompt := &fakePrompter{}
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	cache := t.TempDir()
	app := &App{
		Out: out, Err: errOut,
		Getenv: func(k string) string {
			switch k {
			case "STEAMY_NO_UPDATE_CHECK":
				return "1"
			case "XDG_CACHE_HOME":
				return cache // never the real cache
			}
			return ""
		},
		Home:   home,
		GOOS:   "linux",
		GOARCH: runtime.GOARCH,
		HTTP:   http.DefaultClient,
		Prompt: prompt,
		Runner: runner,
	}
	return &fixture{home: home, root: root, lib2: lib2, app: app, runner: runner, prompt: prompt, out: out, err: errOut}
}

func (f *fixture) run(args ...string) int {
	f.out.Reset()
	f.err.Reset()
	return Main(f.app, args)
}

func TestLaunch(t *testing.T) {
	f := newFixture(t)
	if code := f.run("launch", "red", "dead"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	want := [][]string{{"flatpak", "run", steam.FlatpakAppID, "-applaunch", "1174180"}}
	if !reflect.DeepEqual(f.runner.started, want) {
		t.Errorf("started %v, want %v", f.runner.started, want)
	}
	if !strings.Contains(f.out.String(), "Launching Red Dead Redemption 2...") {
		t.Errorf("output: %s", f.out)
	}
}

func TestLaunchFindsGamesInOtherLibraries(t *testing.T) {
	f := newFixture(t)
	if code := f.run("launch", "fortress"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if got := f.runner.started[0]; got[len(got)-1] != "20" {
		t.Errorf("started %v, want app 20", got)
	}
}

func TestLaunchVerboseWaitsForSteam(t *testing.T) {
	f := newFixture(t)
	// With -v the launcher runs in the foreground so its output is shown.
	if code := f.run("launch", "-v", "red", "dead"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	want := [][]string{{"flatpak", "run", steam.FlatpakAppID, "-applaunch", "1174180"}}
	if !reflect.DeepEqual(f.runner.ran, want) || len(f.runner.started) != 0 {
		t.Errorf("ran %v, started %v; want ran %v", f.runner.ran, f.runner.started, want)
	}
}

func TestLaunchErrors(t *testing.T) {
	f := newFixture(t)
	if code := f.run("launch", "counter"); code != 3 {
		t.Errorf("ambiguous: exit %d, want 3", code)
	}
	for _, want := range []string{"Counter-Strike: Source", "AppId", "Use --appId"} {
		if !strings.Contains(f.out.String()+f.err.String(), want) {
			t.Errorf("ambiguous output missing %q:\n%s%s", want, f.out, f.err)
		}
	}

	if code := f.run("launch", "portal"); code != 5 {
		t.Errorf("not found: exit %d, want 5", code)
	}
	if code := f.run("launch"); code != 2 {
		t.Errorf("no name: exit %d, want 2 (usage error)", code)
	}

	f.runner.running = false
	if code := f.run("launch", "red"); code != 2 || !strings.Contains(f.err.String(), "not running") {
		t.Errorf("steam not running: exit %d, stderr %s", code, f.err)
	}
	if len(f.runner.started) != 0 {
		t.Errorf("started %v although nothing should launch", f.runner.started)
	}

	// pgrep failing (missing or broken) is an external dependency error.
	f.runner.running = true
	f.runner.runningErr = apperr.New(apperr.ExternalDependency, "pgrep failed")
	if code := f.run("launch", "red"); code != 6 || len(f.runner.started) != 0 {
		t.Errorf("pgrep error: exit %d, started %v; want 6 and nothing started", code, f.runner.started)
	}
	f.runner.runningErr = nil

	f.app.GOOS = "windows"
	if code := f.run("launch", "red"); code != 4 {
		t.Errorf("windows: exit %d, want 4", code)
	}
}

func TestLaunchByAppID(t *testing.T) {
	f := newFixture(t)
	if code := f.run("launch", "--appId", "30"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	want := []string{"flatpak", "run", steam.FlatpakAppID, "-applaunch", "30"}
	if len(f.runner.started) != 1 || !reflect.DeepEqual(f.runner.started[0], want) {
		t.Fatalf("started %v, want [%v]", f.runner.started, want)
	}
	if !strings.Contains(f.out.String(), "Launching Counter-Strike: Source...") {
		t.Errorf("output missing the game name:\n%s", f.out)
	}
	if code := f.run("launch", "-a", "999"); code != 0 { // not installed: still allowed
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if got := f.runner.started[1]; got[len(got)-1] != "999" {
		t.Errorf("started %v", got)
	}
}

func TestLaunchCommand(t *testing.T) {
	look := func(missing ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, m := range missing {
				if m == name {
					return "", exec.ErrNotFound
				}
			}
			return name, nil
		}
	}
	tests := []struct {
		kind    steam.Kind
		missing []string
		want    []string
	}{
		{steam.Native, nil, []string{"steam", "-applaunch", "1"}},
		{steam.Flatpak, nil, []string{"flatpak", "run", steam.FlatpakAppID, "-applaunch", "1"}},
		{steam.Flatpak, []string{"flatpak"}, []string{"distrobox-host-exec", "flatpak", "run", steam.FlatpakAppID, "-applaunch", "1"}},
		{steam.Native, []string{"steam", "distrobox-host-exec"}, []string{"xdg-open", "steam://rungameid/1"}},
	}
	for _, tt := range tests {
		got, err := launchCommand(tt.kind, "1", look(tt.missing...))
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("launchCommand(%s, missing %v) = %v, %v; want %v", tt.kind, tt.missing, got, err, tt.want)
		}
	}
	if _, err := launchCommand(steam.Native, "1", look("steam", "distrobox-host-exec", "xdg-open")); err == nil {
		t.Error("launchCommand with nothing available should fail")
	}
}

func TestOpenPrefix(t *testing.T) {
	f := newFixture(t)
	if code := f.run("openPrefix", "fortress"); code != 5 {
		t.Errorf("no prefix: exit %d, want 5 (%s)", code, f.err)
	}

	prefix := filepath.Join(f.lib2, "steamapps", "compatdata", "20")
	if err := os.MkdirAll(prefix, 0o755); err != nil {
		t.Fatal(err)
	}
	if code := f.run("open-prefix", "fortress"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	want := [][]string{{"xdg-open", prefix}}
	if !reflect.DeepEqual(f.runner.started, want) {
		t.Errorf("started %v, want %v", f.runner.started, want)
	}
}

func TestGameTweaks(t *testing.T) {
	f := newFixture(t)
	if code := f.run("gameTweaks", "-a", "10"); code != 0 || !strings.Contains(f.out.String(), "No tweaks found for Counter-Strike (10)") {
		t.Errorf("exit %d, out %s", code, f.out)
	}

	dataDir := filepath.Join(f.root, "steamapps", "common", "Red Dead Redemption 2", "x64", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.prompt.selects = []string{"enable"}
	f.prompt.inputs = []string{"cowboys"}
	if code := f.run("game-tweaks", "red", "dead"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	body, err := os.ReadFile(filepath.Join(dataDir, "startup.meta"))
	if err != nil || !strings.HasSuffix(string(body), "cowboys") {
		t.Errorf("startup.meta = %q, %v", body, err)
	}
}

func TestProtonList(t *testing.T) {
	f := newFixture(t)
	if code := f.run("proton", "list"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	out := f.out.String()
	for _, want := range []string{
		"Found 3 Proton versions:",
		"GE-Proton10-25",
		"Counter-Strike",
		"Team Fortress Classic",
		"Steam default (all other titles)",
		"GE-Proton9-1 (no games using this version)",
		"steamy proton prune",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "LegacyRuntime") {
		t.Error("LegacyRuntime should be ignored")
	}
}

func TestProtonPrune(t *testing.T) {
	f := newFixture(t)
	tools := filepath.Join(f.root, "compatibilitytools.d")

	f.prompt.multi = nil
	if code := f.run("proton", "prune"); code != 0 || !strings.Contains(f.out.String(), "Nothing removed") {
		t.Fatalf("exit %d, out %s", code, f.out)
	}

	f.prompt.multi = []string{"GE-Proton9-1"}
	if code := f.run("proton", "prune"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if !strings.Contains(f.out.String(), "total recovery of 2.00 KB") {
		t.Errorf("output: %s", f.out)
	}
	for tool, wantExists := range map[string]bool{"GE-Proton9-1": false, "GE-Proton10-25": true, "GE-Proton11-1": true, "LegacyRuntime": true} {
		_, err := os.Stat(filepath.Join(tools, tool))
		if exists := err == nil; exists != wantExists {
			t.Errorf("%s exists = %v, want %v", tool, exists, wantExists)
		}
	}

	if code := f.run("proton", "prune"); code != 0 || !strings.Contains(f.out.String(), "No unused Proton versions found!") {
		t.Errorf("second prune: exit %d, out %s", code, f.out)
	}

	// A selection that was never offered is refused, and nothing is removed,
	// not even the valid selection that came before it.
	writeFile(t, filepath.Join(tools, "Unused", "proton"), "x")
	f.prompt.multi = []string{"Unused", "GE-Proton11-1"}
	if code := f.run("proton", "prune"); code == 0 || !strings.Contains(f.err.String(), "refusing to remove") {
		t.Errorf("in-use selection: exit %d, stderr %s", code, f.err)
	}
	for _, tool := range []string{"Unused", "GE-Proton11-1"} {
		if _, err := os.Stat(filepath.Join(tools, tool, "proton")); err != nil {
			t.Errorf("%s was removed: %v", tool, err)
		}
	}

	// Ctrl+C or Esc at the prompt removes nothing and is not an error.
	f.prompt.multi, f.prompt.multiErr = []string{"Unused"}, ui.ErrCancelled
	if code := f.run("proton", "prune"); code != 0 || !strings.Contains(f.out.String(), "Nothing removed") {
		t.Errorf("cancelled prompt: exit %d, out %s", code, f.out)
	}
	if _, err := os.Stat(filepath.Join(tools, "Unused")); err != nil {
		t.Errorf("Unused removed after cancelling: %v", err)
	}

	// A prompt that fails for another reason (no TTY, say) is an error.
	f.prompt.multi, f.prompt.multiErr = []string{"Unused"}, errors.New("no tty")
	if code := f.run("proton", "prune"); code == 0 || strings.Contains(f.out.String(), "Nothing removed") {
		t.Errorf("failed prompt: exit %d, out %s", code, f.out)
	}
	if _, err := os.Stat(filepath.Join(tools, "Unused")); err != nil {
		t.Errorf("Unused removed after a failed prompt: %v", err)
	}
}

func TestProtonPruneKeepsToolsOfGamesSteamyCannotSee(t *testing.T) {
	f := newFixture(t)
	// GE-Proton9-1 is forced on an app with no manifest here (a non-Steam
	// shortcut, or a game on an unplugged drive).
	writeFile(t, filepath.Join(f.root, "config", "config.vdf"), `"InstallConfigStore" { "Software" { "Valve" { "Steam" {
		"CompatToolMapping" {
			"10" { "name" "GE-Proton10-25" }
			"20" { "name" "GE-Proton11-1" }
			"3000000000" { "name" "GE-Proton9-1" }
		}
	} } } }`)
	if code := f.run("proton", "prune"); code != 0 || !strings.Contains(f.out.String(), "No unused Proton versions found!") {
		t.Errorf("exit %d, out %s", code, f.out)
	}
	if code := f.run("proton", "list"); code != 0 || !strings.Contains(f.out.String(), "App 3000000000") {
		t.Errorf("list: exit %d, out %s", code, f.out)
	}
}

func TestProtonCorruptConfig(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.root, "config", "config.vdf"), `"InstallConfigStore" { "Software" {`)
	if code := f.run("proton", "list"); code != 2 || !strings.Contains(f.err.String(), "Failed to access Steam directory") {
		t.Errorf("exit %d, stderr %s", code, f.err)
	}
}

// protonTarball builds a GE-style tarball containing one directory.
func protonTarball(t *testing.T, dir string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\n")
	for _, h := range []*tar.Header{
		{Name: dir + "/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: dir + "/proton", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Special checksum values for protonServer.
const (
	noChecksumAsset = ""    // the release publishes no .sha512sum
	checksumMissing = "404" // the .sha512sum asset is listed but returns 404
)

func protonServer(t *testing.T, tag string, tarball []byte, checksum string) *httptest.Server {
	t.Helper()
	arch := release.Arch(runtime.GOARCH)
	name := tag + "-" + arch
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GloriousEggroll/proton-ge-custom/releases":
			sumAsset := ""
			if checksum != noChecksumAsset {
				sumAsset = fmt.Sprintf(`,{"name":"%s.sha512sum","browser_download_url":"%s/dl/sum"}`, name, srv.URL)
			}
			fmt.Fprintf(w, `[{"tag_name":%q,"published_at":"2026-12-01T00:00:00Z","html_url":"x","assets":[
				{"name":"%s.tar.gz","browser_download_url":"%s/dl/tarball","size":%d}%s]}]`,
				tag, name, srv.URL, len(tarball), sumAsset)
		case "/dl/tarball":
			_, _ = w.Write(tarball)
		case "/dl/sum":
			if checksum == checksumMissing {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, "%s  %s.tar.gz\n", checksum, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProtonDownload(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-1"
	dir := tag + "-" + release.Arch(runtime.GOARCH)
	tarball := protonTarball(t, dir)
	sum := sha512.Sum512(tarball)
	srv := protonServer(t, tag, tarball, hex.EncodeToString(sum[:]))
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	if code := f.run("proton", "download"); code != 0 {
		t.Fatalf("exit %d: %s%s", code, f.out, f.err)
	}
	tools := filepath.Join(f.root, "compatibilitytools.d")
	if _, err := os.Stat(filepath.Join(tools, dir, "proton")); err != nil {
		t.Errorf("not extracted: %v", err)
	}
	entries, _ := os.ReadDir(tools)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".steamy-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}

	// The extracted directory carries the arch suffix; it must still count as
	// installed (the original re-downloaded here every time).
	if code := f.run("proton", "download"); code != 0 || !strings.Contains(f.out.String(), "already installed") {
		t.Errorf("second download: exit %d, out %s", code, f.out)
	}
}

func TestProtonDownloadChecksumMismatch(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-2"
	srv := protonServer(t, tag, protonTarball(t, tag), strings.Repeat("0", 128))
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	if code := f.run("proton", "download"); code != 6 || !strings.Contains(f.err.String(), "Checksum mismatch") {
		t.Fatalf("exit %d, stderr %s", code, f.err)
	}
	if len(f.runner.ran) != 0 {
		t.Errorf("tar ran on a corrupt download: %v", f.runner.ran)
	}
}

func TestProtonDownloadAlreadyInstalledUnderTagName(t *testing.T) {
	f := newFixture(t)
	// Older GE tarballs unpack to the bare tag; it must count as installed.
	tag := "GE-Proton10-25"
	srv := protonServer(t, tag, protonTarball(t, tag), noChecksumAsset)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()
	if code := f.run("proton", "download"); code != 0 || !strings.Contains(f.out.String(), "already installed") {
		t.Errorf("exit %d, out %s", code, f.out)
	}
	if len(f.runner.ran) != 0 {
		t.Errorf("tar ran for an installed release: %v", f.runner.ran)
	}
}

func TestProtonDownloadWithoutPublishedChecksum(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-6"
	dir := tag + "-" + release.Arch(runtime.GOARCH)
	srv := protonServer(t, tag, protonTarball(t, dir), noChecksumAsset)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	// Older GE releases have no checksum file: install without verifying.
	if code := f.run("proton", "download"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if !strings.Contains(f.out.String(), "skipping verification") {
		t.Errorf("expected a note about skipped verification: %s", f.out)
	}
	if _, err := os.Stat(filepath.Join(f.root, "compatibilitytools.d", dir, "proton")); err != nil {
		t.Errorf("not extracted: %v", err)
	}
}

func TestProtonDownloadChecksumFetchFails(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-7"
	srv := protonServer(t, tag, protonTarball(t, tag), checksumMissing)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	if code := f.run("proton", "download"); code != 6 || !strings.Contains(f.err.String(), "Could not fetch the checksum") {
		t.Fatalf("exit %d, stderr %s", code, f.err)
	}
	if len(f.runner.ran) != 0 {
		t.Errorf("tar ran on an unverified download: %v", f.runner.ran)
	}
}

func TestProtonDownloadRefusesToOverwrite(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-8"
	// The tarball unpacks to a directory that already exists but is not
	// recognised as this release (a hand-made folder, say).
	existing := "MyCustomProton"
	tarball := protonTarball(t, existing)
	sum := sha512.Sum512(tarball)
	srv := protonServer(t, tag, tarball, hex.EncodeToString(sum[:]))
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()
	tools := filepath.Join(f.root, "compatibilitytools.d")
	marker := filepath.Join(tools, existing, "keep-me")
	writeFile(t, marker, "mine")

	if code := f.run("proton", "download"); code == 0 || !strings.Contains(f.err.String(), "already exists") {
		t.Fatalf("exit %d, stderr %s", code, f.err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "mine" {
		t.Errorf("existing directory changed: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(tools, existing, "proton")); err == nil {
		t.Error("tarball contents were written into the existing directory")
	}
	entries, _ := os.ReadDir(tools)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".steamy-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestProtonDownloadFailures(t *testing.T) {
	arch := release.Arch(runtime.GOARCH)
	tests := []struct {
		name     string
		releases string // body of the releases list; "" means HTTP 500
		wantErr  string
	}{
		{"release list unavailable", "", "Failed to fetch releases from GitHub"},
		{"no tarball for this machine", `[{"tag_name":"GE-Proton12-9","published_at":"2026-12-01T00:00:00Z","html_url":"x","assets":[
			{"name":"GE-Proton12-9.zip","browser_download_url":"/dl/zip"}]}]`, "No Proton tarball found"},
		{"tarball download fails", `[{"tag_name":"GE-Proton12-9","published_at":"2026-12-01T00:00:00Z","html_url":"x","assets":[
			{"name":"GE-Proton12-9-` + arch + `.tar.gz","browser_download_url":"URL/dl/tarball"}]}]`, "Download failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/GloriousEggroll/proton-ge-custom/releases" && tt.releases != "" {
					fmt.Fprint(w, strings.ReplaceAll(tt.releases, "URL", srv.URL))
					return
				}
				http.Error(w, "nope", http.StatusInternalServerError)
			}))
			t.Cleanup(srv.Close)
			f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
			f.app.HTTP = srv.Client()

			if code := f.run("proton", "download"); code != 6 || !strings.Contains(f.err.String(), tt.wantErr) {
				t.Fatalf("exit %d, stderr %s", code, f.err)
			}
			entries, _ := os.ReadDir(filepath.Join(f.root, "compatibilitytools.d"))
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".steamy-") {
					t.Errorf("temporary file left behind: %s", e.Name())
				}
			}
		})
	}
}

// cancelOnFirstRead calls cancel as soon as a response body returns data.
type cancelOnFirstRead struct {
	base   http.RoundTripper
	cancel context.CancelFunc
}

func (c cancelOnFirstRead) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(r)
	if err == nil {
		resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: c.cancel}
	}
	return resp, err
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.cancel()
	}
	return n, err
}

func TestProtonDownloadCancelledMidway(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-10"
	name := tag + "-" + release.Arch(runtime.GOARCH)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GloriousEggroll/proton-ge-custom/releases":
			fmt.Fprintf(w, `[{"tag_name":%q,"published_at":"2026-12-01T00:00:00Z","html_url":"x","assets":[
				{"name":"%s.tar.gz","browser_download_url":"%s/dl/tarball","size":1000000}]}]`, tag, name, srv.URL)
		case "/dl/tarball":
			// Send part of the file, then stall until the client gives up.
			_, _ = w.Write(bytes.Repeat([]byte("x"), 4096))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	// Cancel (as Ctrl+C would) once part of the body has been read, so the
	// cancel lands in the middle of copying the body.
	f.app.HTTP = &http.Client{Transport: cancelOnFirstRead{base: srv.Client().Transport, cancel: cancel}}

	err := f.app.protonDownload(ctx, &options{})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("protonDownload() error = %v, want context.Canceled", err)
	}
	tools := filepath.Join(f.root, "compatibilitytools.d")
	entries, _ := os.ReadDir(tools)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".steamy-") || e.Name() == name {
			t.Errorf("left behind after cancelling: %s", e.Name())
		}
	}
	if len(f.runner.ran) != 0 {
		t.Errorf("tar ran after cancelling: %v", f.runner.ran)
	}
}

func TestProtonDownloadBrokenTarballLeavesNothing(t *testing.T) {
	f := newFixture(t)
	tag := "GE-Proton12-4"
	broken := []byte("this is not gzip")
	sum := sha512.Sum512(broken)
	srv := protonServer(t, tag, broken, hex.EncodeToString(sum[:]))
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	tools := filepath.Join(f.root, "compatibilitytools.d")
	before, _ := os.ReadDir(tools)
	if code := f.run("proton", "download"); code != 6 {
		t.Fatalf("exit %d, want 6: %s", code, f.err)
	}
	after, _ := os.ReadDir(tools)
	if len(after) != len(before) {
		t.Errorf("compatibilitytools.d changed: %d entries before, %d after", len(before), len(after))
	}
}

func TestProtonDownloadIntoFreshInstall(t *testing.T) {
	f := newFixture(t)
	if err := os.RemoveAll(filepath.Join(f.root, "compatibilitytools.d")); err != nil {
		t.Fatal(err)
	}
	tag := "GE-Proton12-3"
	dir := tag + "-" + release.Arch(runtime.GOARCH)
	tarball := protonTarball(t, dir)
	sum := sha512.Sum512(tarball)
	srv := protonServer(t, tag, tarball, hex.EncodeToString(sum[:]))
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	if code := f.run("proton", "download"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
}

// steamyServer serves a fake steamy release v9.0.0 whose binary is body.
func steamyServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/fritogotlayed/steamy/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.0.0","html_url":"https://example.com","assets":[
				{"name":"steamy-linux-x86_64","browser_download_url":"%[1]s/bin"},
				{"name":"steamy-linux-arm64","browser_download_url":"%[1]s/bin"}]}`, srv.URL)
		case "/bin":
			fmt.Fprint(w, body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdate(t *testing.T) {
	f := newFixture(t)
	binary := "#!/bin/sh\nexit 0\n"
	srv := steamyServer(t, binary)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	exe := filepath.Join(t.TempDir(), "steamy")
	writeFile(t, exe, "old")
	f.app.Executable = func() (string, error) { return exe, nil }

	// Restore the package-level version after the test.
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })

	version.Version = "dev"
	if code := f.run("update"); code != 0 || !strings.Contains(f.out.String(), "development build") {
		t.Errorf("dev: exit %d, out %s", code, f.out)
	}

	version.Version = "v9.0.0"
	if code := f.run("update"); code != 0 || !strings.Contains(f.out.String(), "already on the latest") {
		t.Errorf("same: exit %d, out %s", code, f.out)
	}

	version.Version = "v1.0.0"
	if code := f.run("update"); code != 0 {
		t.Fatalf("update: exit %d, %s", code, f.err)
	}
	if got, _ := os.ReadFile(exe); string(got) != binary {
		t.Errorf("binary not replaced: %q", got)
	}
}

func TestUpdateReplacesSymlinkTarget(t *testing.T) {
	f := newFixture(t)
	binary := "#!/bin/sh\nexit 0\n"
	srv := steamyServer(t, binary)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	dir := t.TempDir()
	target := filepath.Join(dir, "steamy-real")
	link := filepath.Join(dir, "steamy")
	writeFile(t, target, "old")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	f.app.Executable = func() (string, error) { return link, nil }
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "v1.0.0"

	if code := f.run("update"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if got, _ := os.ReadFile(target); string(got) != binary {
		t.Errorf("symlink target not replaced: %q", got)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink itself was replaced: %v, %v", info, err)
	}
}

func TestUpdateCheckFails(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	if code := f.run("update"); code != 6 || !strings.Contains(f.err.String(), "Failed to check for updates") {
		t.Errorf("exit %d, stderr %s", code, f.err)
	}
}

func TestUpdateSourceBuildAsksFirst(t *testing.T) {
	f := newFixture(t)
	binary := "#!/bin/sh\nexit 0\n"
	srv := steamyServer(t, binary)
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	f.app.HTTP = srv.Client()

	// A binary inside a source checkout (go.mod and .git next to bin/).
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "go.mod"), "module x\n")
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(repo, "bin", "steamy")
	writeFile(t, exe, "old")
	f.app.Executable = func() (string, error) { return exe, nil }
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "v1.0.0"

	f.prompt.confirm = false
	if code := f.run("update"); code != 0 || !strings.Contains(f.out.String(), "Update cancelled.") {
		t.Errorf("declined: exit %d, out %s", code, f.out)
	}
	f.prompt.confirmErr = ui.ErrCancelled
	if code := f.run("update"); code != 0 || !strings.Contains(f.out.String(), "Update cancelled.") {
		t.Errorf("aborted prompt: exit %d, out %s", code, f.out)
	}
	// A prompt that fails (no TTY, say) is an error, not a cancel.
	f.prompt.confirmErr = errors.New("no tty")
	if code := f.run("update"); code == 0 || strings.Contains(f.out.String(), "Update cancelled.") {
		t.Errorf("failed prompt: exit %d, out %s", code, f.out)
	}
	f.prompt.confirmErr = nil
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("binary replaced without confirmation: %q", got)
	}

	f.prompt.confirm = true
	if code := f.run("update"); code != 0 {
		t.Fatalf("accepted: exit %d, %s", code, f.err)
	}
	if got, _ := os.ReadFile(exe); string(got) != binary {
		t.Errorf("binary not replaced after accepting: %q", got)
	}
}

func TestMainShowsUpdateNotice(t *testing.T) {
	f := newFixture(t)
	srv := steamyServer(t, "")
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	cache := t.TempDir()
	f.app.Getenv = func(k string) string { // update check on
		if k == "XDG_CACHE_HOME" {
			return cache
		}
		return ""
	}
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	version.Version = "v1.0.0"

	if code := f.run("proton", "list"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if !strings.Contains(f.err.String(), "A new version of steamy is available: v1.0.0 -> v9.0.0") {
		t.Errorf("no update notice on stderr: %s", f.err)
	}
	if strings.Contains(f.out.String(), "new version") {
		t.Errorf("notice must go to stderr, not stdout: %s", f.out)
	}
}

// A slow update check must not hold up the command for longer than
// noticeWait.
func TestMainDoesNotWaitForSlowUpdateCheck(t *testing.T) {
	f := newFixture(t)
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) }) // runs first, unblocking the handler
	f.app.GitHub = &release.Client{HTTP: srv.Client(), BaseURL: srv.URL}
	cache := t.TempDir()
	f.app.Getenv = func(k string) string { // update check on
		if k == "XDG_CACHE_HOME" {
			return cache
		}
		return ""
	}
	orig, origWait := version.Version, noticeWait
	t.Cleanup(func() { version.Version, noticeWait = orig, origWait })
	version.Version, noticeWait = "v1.0.0", 50*time.Millisecond

	start := time.Now()
	if code := f.run("proton", "list"); code != 0 {
		t.Fatalf("exit %d: %s", code, f.err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Main took %v waiting for the update check", took)
	}
	if strings.Contains(f.err.String(), "new version") {
		t.Errorf("unexpected update notice: %s", f.err)
	}
}

func TestSteamInstallFromEnvironment(t *testing.T) {
	f := newFixture(t)
	env := map[string]string{"STEAMY_NO_UPDATE_CHECK": "1"}
	f.app.Getenv = func(k string) string { return env[k] }

	// The fixture only has flatpak Steam, so asking for native fails...
	env["STEAMY_STEAM_INSTALL"] = "native"
	if code := f.run("launch", "red", "dead"); code != 2 || !strings.Contains(f.err.String(), "native") {
		t.Errorf("STEAMY_STEAM_INSTALL=native: exit %d, stderr %s", code, f.err)
	}
	// ...--steam overrides the variable...
	if code := f.run("launch", "--steam", "flatpak", "red", "dead"); code != 0 {
		t.Errorf("--steam flatpak over env: exit %d, stderr %s", code, f.err)
	}
	// ...and a bad value is a usage error.
	env["STEAMY_STEAM_INSTALL"] = "snap"
	if code := f.run("launch", "red", "dead"); code != 2 {
		t.Errorf("STEAMY_STEAM_INSTALL=snap: exit %d, stderr %s", code, f.err)
	}
}

func TestExecRunnerProcessRunning(t *testing.T) {
	if _, err := exec.LookPath("pgrep"); err != nil {
		t.Skip("pgrep not installed")
	}
	r := execRunner{}
	if running, err := r.ProcessRunning("steamy-no-such-process-xyz"); err != nil || running {
		t.Errorf("ProcessRunning(missing) = %v, %v; want false, nil", running, err)
	}
	// Start a process with a known name and look for it.
	sleeper := exec.Command("sleep", "30")
	if err := sleeper.Start(); err != nil {
		t.Skip("cannot start sleep:", err)
	}
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })
	if running, err := r.ProcessRunning("sleep"); err != nil || !running {
		t.Errorf("ProcessRunning(sleep) = %v, %v; want true, nil", running, err)
	}
}

func TestMainMisc(t *testing.T) {
	f := newFixture(t)
	// Usage errors exit 2, like the original's cliffy ValidationError.
	if code := f.run(); code != 2 || !strings.Contains(f.err.String(), "missing sub-command") {
		t.Errorf("no args: exit %d, stderr %s", code, f.err)
	}
	// Plain errors get a --help hint; the missing sub-command error does not.
	if strings.Contains(f.err.String(), "Run with --help") {
		t.Errorf("no args: unexpected --help hint:\n%s", f.err)
	}
	if f.run("bogus"); !strings.Contains(f.err.String(), "Run with --help for usage.") {
		t.Errorf("bogus: missing --help hint:\n%s", f.err)
	}
	for _, args := range [][]string{{"proton"}, {"bogus"}, {"launch"}, {"proton", "list", "--bogus"}, {"update", "extra"}} {
		if code := f.run(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2 (stderr %s)", args, code, f.err)
		}
	}
	if code := f.run("-V"); code != 0 || !strings.Contains(f.out.String(), version.Version) {
		t.Errorf("-V: exit %d, out %s", code, f.out)
	}
	if code := f.run("launch", "--steam", "snap", "x"); code != 2 {
		t.Errorf("bad --steam: exit %d", code)
	}
	if code := f.run("launch", "--steam", "native", "x"); code != 2 || !strings.Contains(f.err.String(), "flatpak Steam") {
		t.Errorf("--steam native: exit %d, stderr %s", code, f.err)
	}
}

func TestShouldCheckForUpdate(t *testing.T) {
	orig := version.Version
	t.Cleanup(func() { version.Version = orig })
	app := &App{Getenv: func(string) string { return "" }, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}
	root := NewRootCmd(app)

	version.Version = "v1.0.0"
	if !shouldCheckForUpdate(app, root, []string{"launch"}) {
		t.Error("release build should check")
	}
	for _, args := range [][]string{{"update"}, {"-v", "update"}, {"--steam", "native", "update"}} {
		if shouldCheckForUpdate(app, root, args) {
			t.Errorf("%v should not check (it would announce the version just installed)", args)
		}
	}
	app.Getenv = func(k string) string {
		if k == "STEAMY_NO_UPDATE_CHECK" {
			return "1"
		}
		return ""
	}
	if shouldCheckForUpdate(app, root, nil) {
		t.Error("STEAMY_NO_UPDATE_CHECK=1 should disable the check")
	}
	version.Version = "dev"
	app.Getenv = func(string) string { return "" }
	if shouldCheckForUpdate(app, root, nil) {
		t.Error("dev build should not check")
	}
}
