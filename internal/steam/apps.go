package steam

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fritogotlayed/steamy/internal/vdf"
)

// App is an installed Steam app, read from its appmanifest_<id>.acf.
type App struct {
	AppID      string
	Name       string
	InstallDir string
	Library    Library
}

// InstallPath returns the app's game directory (steamapps/common/<installdir>).
func (a App) InstallPath() string {
	return filepath.Join(a.Library.SteamApps(), "common", a.InstallDir)
}

// CompatDataPath returns the app's Proton prefix directory.
func (a App) CompatDataPath() string {
	return filepath.Join(a.Library.SteamApps(), "compatdata", a.AppID)
}

// ScanApps reads every app manifest in the given libraries.
//
// A manifest that cannot be parsed is reported to warn and skipped. The
// original stopped with an error on the first bad file, which made one corrupt
// manifest break every command. If two libraries hold a manifest for the same
// app, the first library wins.
func ScanApps(libs []Library, warn func(error)) ([]App, error) {
	var apps []App
	seen := map[string]bool{}
	for i, lib := range libs {
		entries, err := os.ReadDir(lib.SteamApps())
		if err != nil {
			if i == 0 {
				// The main library must be readable; others may be flaky drives.
				return nil, fmt.Errorf("reading %s: %w", lib.SteamApps(), err)
			}
			warnf(warn, "skipping library %s: %w", lib.Path, err)
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasPrefix(name, "appmanifest_") || !strings.HasSuffix(name, ".acf") {
				continue
			}
			app, err := readManifest(filepath.Join(lib.SteamApps(), name))
			if err != nil {
				warnf(warn, "skipping %s: %w", name, err)
				continue
			}
			if seen[app.AppID] {
				continue
			}
			seen[app.AppID] = true
			app.Library = lib
			apps = append(apps, app)
		}
	}
	return apps, nil
}

func warnf(warn func(error), format string, args ...any) {
	if warn != nil {
		warn(fmt.Errorf(format, args...))
	}
}

func readManifest(path string) (App, error) {
	obj, err := vdf.ParseFile(path)
	if err != nil {
		return App{}, err
	}
	state, ok := obj.Lookup("AppState")
	if !ok {
		return App{}, errors.New("no AppState block")
	}
	appID, _ := state.String("appid")
	name, _ := state.String("name")
	installDir, _ := state.String("installdir")
	if appID == "" {
		return App{}, errors.New("manifest has no appid")
	}
	return App{AppID: appID, Name: name, InstallDir: installDir}, nil
}

// MatchByName returns the apps whose name contains query, ignoring case,
// sorted by name so the output is stable.
func MatchByName(apps []App, query string) []App {
	q := strings.ToUpper(strings.TrimSpace(query))
	var out []App
	for _, a := range apps {
		if q != "" && strings.Contains(strings.ToUpper(a.Name), q) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// FindByID returns the app with the given id.
func FindByID(apps []App, appID string) (App, bool) {
	for _, a := range apps {
		if a.AppID == appID {
			return a, true
		}
	}
	return App{}, false
}

// FindCompatData returns the Proton prefix directory for appID. Prefixes
// usually live in the library the game is installed in, so that is checked
// first. Steam does not always move the prefix with the game, so every library
// is checked after that (the main library first). It returns fs.ErrNotExist
// when no library has one.
func FindCompatData(libs []Library, apps []App, appID string) (string, error) {
	if app, ok := FindByID(apps, appID); ok {
		p := app.CompatDataPath()
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p, nil
		}
	}
	for _, lib := range libs {
		p := filepath.Join(lib.SteamApps(), "compatdata", appID)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return p, nil
		}
	}
	return "", fs.ErrNotExist
}
