// Package steam finds Steam installations and reads what they have installed:
// library folders, app manifests, Proton prefixes and compatibility tools.
//
// The original CLI assumed a native install at ~/.steam/steam and only looked
// in the main library. Here an Install can be native or flatpak, and games are
// looked up across every library listed in libraryfolders.vdf.
package steam

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Kind says how Steam was installed.
type Kind string

// The kinds of Steam install steamy understands.
const (
	Native  Kind = "native"
	Flatpak Kind = "flatpak"
)

// FlatpakAppID is the flatpak application id of Steam on Flathub.
const FlatpakAppID = "com.valvesoftware.Steam"

// Install is one Steam installation. Root is the directory holding steamapps/,
// config/ and compatibilitytools.d/.
type Install struct {
	Kind Kind
	Root string
}

// SteamApps returns the main library's steamapps directory.
func (i Install) SteamApps() string { return filepath.Join(i.Root, "steamapps") }

// CompatToolsDir returns the directory custom Proton builds are installed in.
func (i Install) CompatToolsDir() string { return filepath.Join(i.Root, "compatibilitytools.d") }

// ConfigVDF returns the path of Steam's config.vdf.
func (i Install) ConfigVDF() string { return filepath.Join(i.Root, "config", "config.vdf") }

// String describes the install for log output.
func (i Install) String() string { return fmt.Sprintf("%s Steam at %s", i.Kind, i.Root) }

// flatpakDataDir is where flatpak keeps the Steam app's home directory.
func flatpakDataDir(home string) string {
	return filepath.Join(home, ".var", "app", FlatpakAppID)
}

// candidateRoots lists the places Steam is known to live, most common first.
// Several usually point at the same directory through symlinks
// (~/.steam/steam -> ~/.local/share/Steam), which Detect collapses.
func candidateRoots(home string) []string {
	fp := flatpakDataDir(home)
	return []string{
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "root"),
		filepath.Join(fp, ".local", "share", "Steam"),
		filepath.Join(fp, ".steam", "steam"),
	}
}

// classify decides the Kind from where the (symlink-resolved) root lives, so a
// ~/.steam/steam symlink into the flatpak directory still counts as flatpak.
func classify(home, resolvedRoot string) Kind {
	fp, err := filepath.EvalSymlinks(flatpakDataDir(home))
	if err != nil {
		fp = flatpakDataDir(home)
	}
	if resolvedRoot == fp || strings.HasPrefix(resolvedRoot, fp+string(filepath.Separator)) {
		return Flatpak
	}
	return Native
}

// isSteamRoot reports whether dir looks like a Steam root.
func isSteamRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "steamapps"))
	return err == nil && info.IsDir()
}

// Detect returns every distinct Steam install found under home.
func Detect(home string) []Install {
	var found []Install
	seen := map[string]bool{}
	for _, root := range candidateRoots(home) {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil || seen[resolved] || !isSteamRoot(resolved) {
			continue
		}
		seen[resolved] = true
		found = append(found, Install{Kind: classify(home, resolved), Root: resolved})
	}
	return found
}

// ErrNotFound is returned by Locator.Locate when no install matches.
var ErrNotFound = errors.New("no Steam installation found")

// Preference selects which install to use when more than one exists.
type Preference string

// Preferences accepted by --steam.
const (
	PreferAuto    Preference = "auto"
	PreferNative  Preference = "native"
	PreferFlatpak Preference = "flatpak"
)

// ParsePreference validates a --steam flag or STEAMY_STEAM_INSTALL value.
func ParsePreference(s string) (Preference, error) {
	switch p := Preference(strings.ToLower(strings.TrimSpace(s))); p {
	case "", PreferAuto:
		return PreferAuto, nil
	case PreferNative, PreferFlatpak:
		return p, nil
	default:
		return "", fmt.Errorf("unknown Steam install type %q (want auto, native or flatpak)", s)
	}
}

// Locator finds the Steam install to work with.
type Locator struct {
	Home       string
	RootEnv    string     // STEAMY_STEAM_ROOT: an explicit root, wins over everything
	Preference Preference // --steam / STEAMY_STEAM_INSTALL
}

// Locate returns the install to use, and every install it found so callers can
// mention the alternatives.
//
// With an explicit root, that root is used. Otherwise, when both a native and
// a flatpak install exist and no preference is given, the one whose config.vdf
// changed most recently wins: that is the one Steam last ran from.
func (l Locator) Locate() (Install, []Install, error) {
	if l.RootEnv != "" {
		resolved, err := filepath.EvalSymlinks(l.RootEnv)
		if err != nil || !isSteamRoot(resolved) {
			return Install{}, nil, fmt.Errorf("%w: STEAMY_STEAM_ROOT=%s has no steamapps folder", ErrNotFound, l.RootEnv)
		}
		in := Install{Kind: classify(l.Home, resolved), Root: resolved}
		return in, []Install{in}, nil
	}

	all := Detect(l.Home)
	candidates := all
	if l.Preference == PreferNative || l.Preference == PreferFlatpak {
		candidates = nil
		for _, in := range all {
			if string(in.Kind) == string(l.Preference) {
				candidates = append(candidates, in)
			}
		}
	}
	if len(candidates) == 0 {
		if l.Preference == PreferNative || l.Preference == PreferFlatpak {
			return Install{}, all, fmt.Errorf("%w (looked for a %s install)", ErrNotFound, l.Preference)
		}
		return Install{}, all, ErrNotFound
	}

	best := candidates[0]
	bestTime := lastUsed(best)
	for _, in := range candidates[1:] {
		if t := lastUsed(in); t.After(bestTime) {
			best, bestTime = in, t
		}
	}
	return best, all, nil
}

// lastUsed approximates when Steam last ran from an install.
func lastUsed(in Install) time.Time {
	for _, p := range []string{in.ConfigVDF(), in.SteamApps()} {
		if info, err := os.Stat(p); err == nil {
			return info.ModTime()
		}
	}
	return time.Time{}
}
