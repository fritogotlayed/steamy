package steam

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/fritogotlayed/steamy/internal/vdf"
)

// DefaultToolAppID is the CompatToolMapping key Steam uses for the
// compatibility tool selected for all titles in Settings > Compatibility.
const DefaultToolAppID = "0"

// IgnoredToolDirs are compatibilitytools.d entries steamy never lists or prunes.
var IgnoredToolDirs = []string{"LegacyRuntime"}

// CompatToolMappings reads which compatibility tool each app is forced to use
// from config.vdf, keyed by app id. Key "0" is the global default.
func (i Install) CompatToolMappings() (map[string]string, error) {
	obj, err := vdf.ParseFile(i.ConfigVDF())
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	mapping, ok := obj.Lookup("InstallConfigStore", "Software", "Valve", "Steam", "CompatToolMapping")
	if !ok {
		return out, nil // no tool ever forced: nothing mapped
	}
	for _, e := range mapping.Entries {
		if e.Object == nil {
			continue
		}
		if name, ok := e.Object.String("name"); ok && name != "" {
			out[e.Key] = name
		}
	}
	return out, nil
}

// CompatTool is a compatibility tool (usually a custom Proton build) installed
// in compatibilitytools.d.
type CompatTool struct {
	// Dir is the directory name, e.g. "GE-Proton11-11-x86_64".
	Dir string
	// Path is the full path to the directory.
	Path string
	// Names are the internal names registered in compatibilitytool.vdf. These
	// are what config.vdf refers to; they usually, but need not, equal Dir.
	Names []string
}

// Matches reports whether name refers to this tool.
func (t CompatTool) Matches(name string) bool {
	return name == t.Dir || slices.Contains(t.Names, name)
}

// InstalledCompatTools lists the tool directories in dir, sorted by name.
// A missing directory means nothing is installed yet, not an error (the
// original crashed here on a fresh Steam install).
func InstalledCompatTools(dir string, ignore []string) ([]CompatTool, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tools []CompatTool
	for _, entry := range entries {
		if slices.Contains(ignore, entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		// os.Stat follows symlinks, so a symlinked tool directory counts.
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			continue
		}
		tools = append(tools, CompatTool{Dir: entry.Name(), Path: path, Names: toolNames(path)})
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Dir < tools[j].Dir })
	return tools, nil
}

// toolNames reads the internal names a tool registers. Errors are ignored:
// the directory name is still used as a fallback.
func toolNames(dir string) []string {
	obj, err := vdf.ParseFile(filepath.Join(dir, "compatibilitytool.vdf"))
	if err != nil {
		return nil
	}
	tools, ok := obj.Lookup("compatibilitytools", "compat_tools")
	if !ok {
		return nil
	}
	var names []string
	for _, e := range tools.Entries {
		if e.Object != nil {
			names = append(names, e.Key)
		}
	}
	return names
}

// ToolUsage records which tool an installed app (or the global default) uses.
type ToolUsage struct {
	AppID string
	Name  string
	Tool  string // empty when the app has no forced tool
}

// ToolUsages joins installed apps with the configured tool mappings. When a
// global default tool is set, it is included as a usage with AppID "0", so
// that the tool Steam falls back to is never considered unused.
//
// Mappings for apps steamy cannot see are kept too: non-Steam shortcuts, games
// in a library on an unplugged drive, or games uninstalled since. Pruning a
// tool one of them uses would break it, so they count as users. (The original
// ignored them.)
func ToolUsages(apps []App, mappings map[string]string) []ToolUsage {
	var out []ToolUsage
	if tool, ok := mappings[DefaultToolAppID]; ok {
		out = append(out, ToolUsage{AppID: DefaultToolAppID, Name: "Steam default (all other titles)", Tool: tool})
	}
	known := map[string]bool{DefaultToolAppID: true}
	for _, a := range apps {
		known[a.AppID] = true
		out = append(out, ToolUsage{AppID: a.AppID, Name: a.Name, Tool: mappings[a.AppID]})
	}
	var others []string
	for id, tool := range mappings {
		if !known[id] && tool != "" {
			others = append(others, id)
		}
	}
	sort.Strings(others) // map order is random; keep the output stable
	for _, id := range others {
		out = append(out, ToolUsage{AppID: id, Name: "App " + id + " (not installed, or a non-Steam game)", Tool: mappings[id]})
	}
	return out
}

// UsersOf returns the usages that refer to tool, sorted by name.
func UsersOf(tool CompatTool, usages []ToolUsage) []ToolUsage {
	var out []ToolUsage
	for _, u := range usages {
		if u.Tool != "" && tool.Matches(u.Tool) {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// UnusedTools returns the tools no usage refers to.
func UnusedTools(tools []CompatTool, usages []ToolUsage) []CompatTool {
	var out []CompatTool
	for _, t := range tools {
		if len(UsersOf(t, usages)) == 0 {
			out = append(out, t)
		}
	}
	return out
}

// DirSize returns the total size in bytes of the regular files under dir.
// Symlinks are not followed, so shared files are not double counted.
func DirSize(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// HumanSize formats a byte count like the original: "1.50 GB".
func HumanSize(size int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(size)
	i := 0
	for f > 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.2f %s", f, units[i])
}
