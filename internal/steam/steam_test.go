package steam

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// write creates a file (and its parent directories) under a test temp dir.
func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func manifest(appID, name, installDir string) string {
	return "\"AppState\"\n{\n\t\"appid\"\t\t\"" + appID + "\"\n\t\"name\"\t\t\"" + name +
		"\"\n\t\"installdir\"\t\t\"" + installDir + "\"\n\t\"StateFlags\"\t\t\"4\"\n}\n"
}

// resolved returns path with symlinks resolved (t.TempDir can itself sit
// behind a symlink on some systems).
func resolved(t *testing.T, path string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDetectNativeOnly(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".local", "share", "Steam")
	mkdir(t, filepath.Join(root, "steamapps"))
	// The usual ~/.steam/steam symlink must not produce a second install.
	mkdir(t, filepath.Join(home, ".steam"))
	if err := os.Symlink(root, filepath.Join(home, ".steam", "steam")); err != nil {
		t.Fatal(err)
	}

	got := Detect(home)
	want := []Install{{Kind: Native, Root: resolved(t, root)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Detect() = %+v, want %+v", got, want)
	}
}

func TestDetectFlatpakOnly(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".var", "app", FlatpakAppID, ".local", "share", "Steam")
	mkdir(t, filepath.Join(root, "steamapps"))

	got := Detect(home)
	want := []Install{{Kind: Flatpak, Root: resolved(t, root)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Detect() = %+v, want %+v", got, want)
	}
}

// On Fedora Atomic and similar, /home is a symlink to /var/home, so the home
// directory steamy is given resolves somewhere else. A flatpak Steam found
// through it must still be classed as flatpak, or launch would run the wrong
// launcher.
func TestDetectFlatpakThroughSymlinkedHome(t *testing.T) {
	base := t.TempDir()
	realHome := filepath.Join(base, "var", "home", "me")
	root := filepath.Join(realHome, ".var", "app", FlatpakAppID, ".local", "share", "Steam")
	mkdir(t, filepath.Join(root, "steamapps"))
	linkHome := filepath.Join(base, "home")
	if err := os.Symlink(filepath.Join(base, "var", "home"), linkHome); err != nil {
		t.Fatal(err)
	}

	got := Detect(filepath.Join(linkHome, "me"))
	if len(got) != 1 || got[0].Kind != Flatpak || got[0].Root != resolved(t, root) {
		t.Errorf("Detect(symlinked home) = %+v, want one flatpak install at %s", got, resolved(t, root))
	}
}

func TestDetectSymlinkIntoFlatpakCountsAsFlatpak(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".var", "app", FlatpakAppID, ".local", "share", "Steam")
	mkdir(t, filepath.Join(root, "steamapps"))
	mkdir(t, filepath.Join(home, ".steam"))
	if err := os.Symlink(root, filepath.Join(home, ".steam", "steam")); err != nil {
		t.Fatal(err)
	}
	got := Detect(home)
	if len(got) != 1 || got[0].Kind != Flatpak {
		t.Errorf("Detect() = %+v, want one flatpak install", got)
	}
}

func TestDetectNothing(t *testing.T) {
	if got := Detect(t.TempDir()); len(got) != 0 {
		t.Errorf("Detect() = %+v, want none", got)
	}
}

func bothInstalls(t *testing.T) (home, native, flatpak string) {
	t.Helper()
	home = t.TempDir()
	native = filepath.Join(home, ".local", "share", "Steam")
	flatpak = filepath.Join(home, ".var", "app", FlatpakAppID, ".local", "share", "Steam")
	write(t, filepath.Join(native, "config", "config.vdf"), `"InstallConfigStore" {}`)
	write(t, filepath.Join(flatpak, "config", "config.vdf"), `"InstallConfigStore" {}`)
	mkdir(t, filepath.Join(native, "steamapps"))
	mkdir(t, filepath.Join(flatpak, "steamapps"))
	return home, resolved(t, native), resolved(t, flatpak)
}

func TestLocatePrefersMostRecentlyUsed(t *testing.T) {
	home, native, flatpak := bothInstalls(t)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(native, "config", "config.vdf"), old, old); err != nil {
		t.Fatal(err)
	}

	in, all, err := Locator{Home: home, Preference: PreferAuto}.Locate()
	if err != nil {
		t.Fatal(err)
	}
	if in.Root != flatpak || in.Kind != Flatpak {
		t.Errorf("Locate() = %+v, want the flatpak install", in)
	}
	if len(all) != 2 {
		t.Errorf("Locate() found %d installs, want 2", len(all))
	}

	in, _, err = Locator{Home: home, Preference: PreferNative}.Locate()
	if err != nil || in.Root != native {
		t.Errorf("Locate(native) = %+v, %v; want %s", in, err, native)
	}
}

// Without config.vdf, an install's last use falls back to its steamapps
// folder's modification time.
func TestLocateFallsBackToSteamAppsTime(t *testing.T) {
	home, native, flatpak := bothInstalls(t)
	if err := os.Remove(filepath.Join(native, "config", "config.vdf")); err != nil {
		t.Fatal(err)
	}
	old, recent := time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(flatpak, "config", "config.vdf"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(native, "steamapps"), recent, recent); err != nil {
		t.Fatal(err)
	}
	in, _, err := Locator{Home: home, Preference: PreferAuto}.Locate()
	if err != nil || in.Root != native {
		t.Errorf("Locate() = %+v, %v; want the native install (newer steamapps)", in, err)
	}
}

func TestLocateExplicitRoot(t *testing.T) {
	home, native, _ := bothInstalls(t)
	in, _, err := Locator{Home: home, RootEnv: native, Preference: PreferFlatpak}.Locate()
	if err != nil || in.Root != native {
		t.Errorf("Locate() = %+v, %v; want explicit root %s", in, err, native)
	}

	_, _, err = Locator{Home: home, RootEnv: filepath.Join(home, "nope")}.Locate()
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Locate(bad root) error = %v, want ErrNotFound", err)
	}
}

func TestLocateNothingInstalled(t *testing.T) {
	if _, _, err := (Locator{Home: t.TempDir()}).Locate(); !errors.Is(err, ErrNotFound) {
		t.Errorf("Locate() error = %v, want ErrNotFound", err)
	}
}

func TestLocateMissingPreference(t *testing.T) {
	home := t.TempDir()
	mkdir(t, filepath.Join(home, ".local", "share", "Steam", "steamapps"))
	_, _, err := Locator{Home: home, Preference: PreferFlatpak}.Locate()
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Locate(flatpak) error = %v, want ErrNotFound", err)
	}
}

func TestParsePreference(t *testing.T) {
	tests := []struct {
		in   string
		want Preference
	}{{"", PreferAuto}, {"AUTO", PreferAuto}, {"native", PreferNative}, {" flatpak ", PreferFlatpak}}
	for _, tt := range tests {
		if got, err := ParsePreference(tt.in); err != nil || got != tt.want {
			t.Errorf("ParsePreference(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	if _, err := ParsePreference("snap"); err == nil {
		t.Error("ParsePreference(snap) expected an error")
	}
}

// fakeSteam builds a root with two extra libraries (one missing) and returns
// the install and the second library's path.
func fakeSteam(t *testing.T) (Install, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "Steam")
	lib2 := filepath.Join(base, "Games")
	mkdir(t, filepath.Join(lib2, "steamapps"))
	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"), `"libraryfolders"
{
	"0"
	{
		"path"		"`+root+`"
		"apps" { "1" "2" }
	}
	"2"
	{
		"path"		"`+filepath.Join(base, "unplugged")+`"
	}
	"1"
	{
		"path"		"`+lib2+`"
	}
}`)
	write(t, filepath.Join(root, "steamapps", "appmanifest_1174180.acf"), manifest("1174180", "Red Dead Redemption 2", "Red Dead Redemption 2"))
	write(t, filepath.Join(root, "steamapps", "appmanifest_99.acf"), "this is not { valid")
	write(t, filepath.Join(root, "steamapps", "notes.acf"), manifest("1", "Not a manifest name", "x"))
	write(t, filepath.Join(lib2, "steamapps", "appmanifest_427410.acf"), manifest("427410", "Abiotic Factor", "AbioticFactor"))
	return Install{Kind: Native, Root: resolved(t, root)}, resolved(t, lib2)
}

func TestLibraries(t *testing.T) {
	in, lib2 := fakeSteam(t)
	libs := in.Libraries(nil)
	want := []Library{{Path: in.Root}, {Path: lib2}}
	if !reflect.DeepEqual(libs, want) {
		t.Errorf("Libraries() = %+v, want %+v", libs, want)
	}
}

func TestLibrariesLegacyFormatAndMissingFile(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "Steam")
	other := filepath.Join(base, "Other")
	mkdir(t, filepath.Join(root, "steamapps"))
	mkdir(t, filepath.Join(other, "steamapps"))
	in := Install{Root: resolved(t, root)}

	libs := in.Libraries(nil)
	if len(libs) != 1 {
		t.Fatalf("Libraries() without libraryfolders.vdf = %+v", libs)
	}

	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		`"LibraryFolders" { "TimeNextStatsReport" "123" "contentstatsid" "-1" "1" "`+other+`" }`)
	libs = in.Libraries(nil)
	if len(libs) != 2 || libs[1].Path != resolved(t, other) {
		t.Errorf("Libraries() legacy = %+v", libs)
	}
}

func TestLibrariesCorruptFileFallsBackToMainLibrary(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "truncated": `"libraryfolders" { "0" { "path"`} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "Steam")
			write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"), body)
			in := Install{Root: resolved(t, root)}
			var warnings []error
			libs := in.Libraries(func(err error) { warnings = append(warnings, err) })
			if want := []Library{{Path: in.Root}}; !reflect.DeepEqual(libs, want) {
				t.Errorf("Libraries() = %+v, want %+v", libs, want)
			}
			if len(warnings) != 1 {
				t.Errorf("warnings = %v, want one about libraryfolders.vdf", warnings)
			}
		})
	}
}

func TestScanAppsAcrossLibraries(t *testing.T) {
	in, lib2 := fakeSteam(t)
	libs := in.Libraries(nil)
	var warnings []error
	apps, err := ScanApps(libs, func(err error) { warnings = append(warnings, err) })
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatalf("ScanApps() = %+v, want 2 apps", apps)
	}
	if len(warnings) != 1 {
		t.Errorf("warnings = %v, want one for the corrupt manifest", warnings)
	}
	af, ok := FindByID(apps, "427410")
	if !ok {
		t.Fatal("Abiotic Factor not found")
	}
	if want := filepath.Join(lib2, "steamapps", "common", "AbioticFactor"); af.InstallPath() != want {
		t.Errorf("InstallPath() = %s, want %s", af.InstallPath(), want)
	}
	if want := filepath.Join(lib2, "steamapps", "compatdata", "427410"); af.CompatDataPath() != want {
		t.Errorf("CompatDataPath() = %s, want %s", af.CompatDataPath(), want)
	}
}

func TestScanAppsSkipsMissingSecondaryLibrary(t *testing.T) {
	in, _ := fakeSteam(t)
	libs := []Library{{Path: in.Root}, {Path: filepath.Join(t.TempDir(), "gone")}}
	var warnings []error
	apps, err := ScanApps(libs, func(err error) { warnings = append(warnings, err) })
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := FindByID(apps, "1174180"); !ok || len(apps) != 1 {
		t.Errorf("ScanApps() = %+v, want only the main library's app", apps)
	}
	// One for the corrupt manifest, one for the missing library.
	if len(warnings) != 2 {
		t.Errorf("warnings = %v, want 2", warnings)
	}
}

func TestScanAppsSkipsIncompleteManifests(t *testing.T) {
	in, _ := fakeSteam(t)
	sa := filepath.Join(in.Root, "steamapps")
	write(t, filepath.Join(sa, "appmanifest_5.acf"), `"SomethingElse" { "appid" "5" }`)
	write(t, filepath.Join(sa, "appmanifest_6.acf"), `"AppState" { "name" "No id" }`)
	var warnings []error
	apps, err := ScanApps([]Library{{Path: in.Root}}, func(err error) { warnings = append(warnings, err) })
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 || apps[0].AppID != "1174180" {
		t.Errorf("ScanApps() = %+v, want only the valid manifest", apps)
	}
	// The corrupt manifest from fakeSteam plus these two.
	if len(warnings) != 3 {
		t.Errorf("warnings = %v, want 3", warnings)
	}
}

func TestScanAppsFirstLibraryWins(t *testing.T) {
	in, lib2 := fakeSteam(t)
	write(t, filepath.Join(in.Root, "steamapps", "appmanifest_427410.acf"), manifest("427410", "Abiotic Factor", "AF-main"))
	apps, err := ScanApps(in.Libraries(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	var found []App
	for _, a := range apps {
		if a.AppID == "427410" {
			found = append(found, a)
		}
	}
	if len(found) != 1 || found[0].Library.Path != in.Root || found[0].InstallDir != "AF-main" {
		t.Errorf("apps for 427410 = %+v, want one from the main library (not %s)", found, lib2)
	}
}

func TestScanAppsMainLibraryUnreadable(t *testing.T) {
	_, err := ScanApps([]Library{{Path: filepath.Join(t.TempDir(), "gone")}}, nil)
	if err == nil {
		t.Error("ScanApps() expected an error for a missing main library")
	}
}

// Ported from match.test.ts: case-insensitive substring match.
func TestMatchByName(t *testing.T) {
	apps := []App{{AppID: "123", Name: "The Witcher 3"}, {AppID: "456", Name: "Cyberpunk 2077"}, {AppID: "789", Name: "Witcher 2"}}
	tests := []struct {
		query string
		want  []string
	}{
		{"witcher 3", []string{"123"}},
		{"CYBER", []string{"456"}},
		{"witcher", []string{"123", "789"}},
		{"portal", nil},
		{"  ", nil},
	}
	for _, tt := range tests {
		var got []string
		for _, a := range MatchByName(apps, tt.query) {
			got = append(got, a.AppID)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("MatchByName(%q) = %v, want %v", tt.query, got, tt.want)
		}
	}
}

func TestFindCompatData(t *testing.T) {
	in, lib2 := fakeSteam(t)
	libs := in.Libraries(nil)
	apps, _ := ScanApps(libs, nil)
	mkdir(t, filepath.Join(lib2, "steamapps", "compatdata", "427410"))
	mkdir(t, filepath.Join(lib2, "steamapps", "compatdata", "555"))

	if p, err := FindCompatData(libs, apps, "427410"); err != nil || p != filepath.Join(lib2, "steamapps", "compatdata", "427410") {
		t.Errorf("FindCompatData(known) = %s, %v", p, err)
	}
	// Not installed, but a prefix exists in some library.
	if p, err := FindCompatData(libs, apps, "555"); err != nil || p != filepath.Join(lib2, "steamapps", "compatdata", "555") {
		t.Errorf("FindCompatData(unknown) = %s, %v", p, err)
	}
	if _, err := FindCompatData(libs, apps, "1174180"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("FindCompatData(no prefix) error = %v, want ErrNotExist", err)
	}
	// Installed in the main library, but Steam kept its prefix in another one.
	mkdir(t, filepath.Join(lib2, "steamapps", "compatdata", "1174180"))
	if p, err := FindCompatData(libs, apps, "1174180"); err != nil || p != filepath.Join(lib2, "steamapps", "compatdata", "1174180") {
		t.Errorf("FindCompatData(prefix in other library) = %s, %v", p, err)
	}
	// A file where the prefix directory should be does not count.
	write(t, filepath.Join(in.Root, "steamapps", "compatdata", "777"), "")
	if _, err := FindCompatData(libs, apps, "777"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("FindCompatData(no prefix) error = %v, want ErrNotExist", err)
	}
}

// Ported from proton.test.ts (getCompatToolMappings).
func TestCompatToolMappings(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "config.vdf"), `"InstallConfigStore"
{
	"Software"
	{
		"valve"
		{
			"Steam"
			{
				"CompatToolMapping"
				{
					"0" { "name" "GE-Proton11-1" "config" "" "priority" "75" }
					"12345" { "name" "proton-8.0" "config" "" "priority" "250" }
					"99999" { "name" "GE-Proton9-2" }
					"777" { "name" "" }
				}
			}
		}
	}
}`)
	got, err := Install{Root: root}.CompatToolMappings()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"0": "GE-Proton11-1", "12345": "proton-8.0", "99999": "GE-Proton9-2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CompatToolMappings() = %v, want %v", got, want)
	}
}

func TestCompatToolMappingsNoSection(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "config.vdf"), `"InstallConfigStore" { "Software" {} }`)
	got, err := Install{Root: root}.CompatToolMappings()
	if err != nil || len(got) != 0 {
		t.Errorf("CompatToolMappings() = %v, %v; want empty", got, err)
	}
	if _, err := (Install{Root: t.TempDir()}).CompatToolMappings(); err == nil {
		t.Error("CompatToolMappings() expected an error without config.vdf")
	}
}

// Ported from proton.test.ts (getInstalledProtonVersions).
func TestInstalledCompatTools(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "Proton-9.0"))
	mkdir(t, filepath.Join(dir, "LegacyRuntime"))
	write(t, filepath.Join(dir, "stray-file.tar.gz"), "x")
	// Symlinks count when they point at a directory, not at a file.
	elsewhere := t.TempDir()
	mkdir(t, filepath.Join(elsewhere, "real-proton"))
	if err := os.Symlink(filepath.Join(elsewhere, "real-proton"), filepath.Join(dir, "Linked-Proton")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "stray-file.tar.gz"), filepath.Join(dir, "linked-file")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "GE-Proton11-11-x86_64", "compatibilitytool.vdf"), `"compatibilitytools"
{
  "compat_tools"
  {
    "GE-Proton11-11" // Internal name of this tool
    {
      "install_path" "."
    }
  }
}`)

	tools, err := InstalledCompatTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, tool := range tools {
		dirs = append(dirs, tool.Dir)
	}
	if want := []string{"GE-Proton11-11-x86_64", "Linked-Proton", "Proton-9.0"}; !reflect.DeepEqual(dirs, want) {
		t.Errorf("dirs = %v, want %v", dirs, want)
	}
	if !tools[0].Matches("GE-Proton11-11") || !tools[0].Matches("GE-Proton11-11-x86_64") {
		t.Errorf("tool should match both its internal and directory name: %+v", tools[0])
	}
}

func TestInstalledCompatToolsMissingDir(t *testing.T) {
	tools, err := InstalledCompatTools(filepath.Join(t.TempDir(), "compatibilitytools.d"))
	if err != nil || tools != nil {
		t.Errorf("InstalledCompatTools(missing) = %v, %v; want nil, nil", tools, err)
	}
}

// Ported from proton.test.ts (getProtonMappings / getUnusedProtonVersions),
// plus the global-default case the original missed.
func TestToolUsagesAndUnused(t *testing.T) {
	apps := []App{{AppID: "1", Name: "Game A"}, {AppID: "2", Name: "Game B"}, {AppID: "3", Name: "Game C"}}
	mappings := map[string]string{"0": "GE-Default", "1": "Proton-8.0", "3": "Proton-8.0", "404": "Proton-6.0"}

	usages := ToolUsages(apps, mappings)
	if len(usages) != 5 || usages[0].AppID != "0" || usages[4].AppID != "404" {
		t.Fatalf("ToolUsages() = %+v", usages)
	}

	tools := []CompatTool{{Dir: "Proton-8.0"}, {Dir: "Proton-7.0"}, {Dir: "GE-Default"}, {Dir: "Proton-6.0"}}
	var unused []string
	for _, tool := range UnusedTools(tools, usages) {
		unused = append(unused, tool.Dir)
	}
	// Proton-6.0 is mapped by an app steamy cannot see (uninstalled, on an
	// unplugged drive, or a non-Steam game), so it is kept. The original
	// offered it for removal.
	if want := []string{"Proton-7.0"}; !reflect.DeepEqual(unused, want) {
		t.Errorf("UnusedTools() = %v, want %v", unused, want)
	}

	users := UsersOf(tools[0], usages)
	if len(users) != 2 || users[0].Name != "Game A" || users[1].Name != "Game C" {
		t.Errorf("UsersOf(Proton-8.0) = %+v", users)
	}
}

func TestDirSize(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "12345")
	write(t, filepath.Join(dir, "sub", "b"), "123")
	if err := os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	size, err := DirSize(dir)
	if err != nil || size != 8 {
		t.Errorf("DirSize() = %d, %v; want 8", size, err)
	}
}
