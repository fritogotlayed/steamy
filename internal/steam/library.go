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

// Library is one Steam library folder. Games, their manifests and their Proton
// prefixes (compatdata) all live inside the library the game was installed to.
type Library struct {
	Path string
}

// SteamApps returns the library's steamapps directory.
func (l Library) SteamApps() string { return filepath.Join(l.Path, "steamapps") }

// Libraries returns the install's libraries, the main one first. Libraries
// listed in libraryfolders.vdf but not currently present (an unmounted drive,
// say) are skipped.
func (i Install) Libraries() ([]Library, error) {
	paths := []string{i.Root}

	obj, err := vdf.ParseFile(filepath.Join(i.SteamApps(), "libraryfolders.vdf"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Older or freshly installed Steam: only the main library.
	case err != nil:
		return nil, fmt.Errorf("reading library folders: %w", err)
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
		if info, err := os.Stat(filepath.Join(resolved, "steamapps")); err != nil || !info.IsDir() {
			continue
		}
		seen[resolved] = true
		libs = append(libs, Library{Path: resolved})
	}
	return libs, nil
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
