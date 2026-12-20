package steam

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fritogotlayed/steamy/internal/vdf"
)

// Library is one Steam library folder. Games and their manifests live inside
// the library the game was installed to, and usually so does its Proton prefix
// (compatdata); see FindCompatData.
type Library struct {
	Path string
}

// SteamApps returns the library's steamapps directory.
func (l Library) SteamApps() string { return filepath.Join(l.Path, "steamapps") }

// CompatDataPath returns the Proton prefix directory for appID in this library.
func (l Library) CompatDataPath(appID string) string {
	return filepath.Join(l.SteamApps(), "compatdata", appID)
}

// Libraries returns the install's libraries, the main one first. Libraries
// listed in libraryfolders.vdf but not currently present (an unmounted drive,
// say) are skipped. If libraryfolders.vdf cannot be read or parsed (Steam
// was killed mid-write, say), the error goes to warn and only the main
// library is used, so one bad file does not break every command.
func (i Install) Libraries(warn func(error)) []Library {
	paths := []string{i.Root}

	obj, err := vdf.ParseFile(filepath.Join(i.SteamApps(), "libraryfolders.vdf"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Older or freshly installed Steam: only the main library.
	case err != nil:
		warnf(warn, "reading library folders, using only the main library: %w", err)
	default:
		paths = append(paths, libraryPaths(obj)...)
	}

	var libs []Library
	seen := map[string]bool{}
	for _, p := range paths {
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil || seen[resolved] {
			continue
		}
		if !isSteamRoot(resolved) {
			continue
		}
		seen[resolved] = true
		libs = append(libs, Library{Path: resolved})
	}
	return libs
}

// libraryPaths extracts folder paths from libraryfolders.vdf. Two layouts
// exist: the current one, where each numbered entry is a block with a "path"
// key, and the legacy one, where the numbered entry's value is the path.
func libraryPaths(obj *vdf.Object) []string {
	root, ok := obj.Lookup("libraryfolders")
	if !ok {
		return nil
	}
	type numbered struct {
		n    int
		path string
	}
	var entries []numbered
	for _, e := range root.Entries {
		var n int
		if _, err := fmt.Sscanf(e.Key, "%d", &n); err != nil {
			continue // "contentstatsid", "TimeNextStatsReport", ...
		}
		path := e.Value
		if e.Object != nil {
			path, _ = e.Object.String("path")
		}
		if strings.TrimSpace(path) != "" {
			entries = append(entries, numbered{n, path})
		}
	}
	sort.SliceStable(entries, func(a, b int) bool { return entries[a].n < entries[b].n })
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.path
	}
	return out
}
