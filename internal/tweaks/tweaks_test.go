package tweaks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/ini"
	"github.com/fritogotlayed/steamy/internal/logx"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
)

// fakePrompter answers prompts from a script and records what it was shown.
type fakePrompter struct {
	selects []string
	inputs  []string
	shown   [][]ui.Option
}

func (f *fakePrompter) Select(_ string, options []ui.Option) (string, error) {
	f.shown = append(f.shown, options)
	if len(f.selects) == 0 {
		return "", ui.ErrCancelled
	}
	v := f.selects[0]
	f.selects = f.selects[1:]
	return v, nil
}

func (f *fakePrompter) MultiSelect(string, []ui.Option) ([]string, error) { return nil, nil }
func (f *fakePrompter) Confirm(string) (bool, error)                      { return false, nil }

func (f *fakePrompter) Input(_ string, validate func(string) error) (string, error) {
	if len(f.inputs) == 0 {
		return "", ui.ErrCancelled
	}
	v := f.inputs[0]
	f.inputs = f.inputs[1:]
	if validate != nil {
		if err := validate(v); err != nil {
			return "", err
		}
	}
	return v, nil
}

func testEnv(p ui.Prompter, libs []steam.Library, apps []steam.App) (Env, *bytes.Buffer) {
	var out bytes.Buffer
	return Env{Log: logx.New(&out, &out, true), Prompt: p, Libraries: libs, Apps: apps}, &out
}

func TestLookup(t *testing.T) {
	if _, ok := Lookup(RDR2AppID); !ok {
		t.Error("RDR2 tweak missing")
	}
	if _, ok := Lookup(AbioticFactorAppID); !ok {
		t.Error("Abiotic Factor tweak missing")
	}
	if _, ok := Lookup("1"); ok {
		t.Error("unexpected tweak for app 1")
	}
}

func rdr2Fixture(t *testing.T) (steam.App, string) {
	t.Helper()
	lib := steam.Library{Path: t.TempDir()}
	app := steam.App{AppID: RDR2AppID, Name: "Red Dead Redemption 2", InstallDir: "Red Dead Redemption 2", Library: lib}
	dataDir := RDR2DataDir(app)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return app, dataDir
}

func TestPrivateMPFileFunctions(t *testing.T) {
	_, dataDir := rdr2Fixture(t)

	if on, err := PrivateMPEnabled(dataDir); err != nil || on {
		t.Fatalf("PrivateMPEnabled() = %v, %v", on, err)
	}
	if err := EnablePrivateMP(dataDir, "  "); err == nil {
		t.Error("EnablePrivateMP accepted an empty code word")
	}
	if err := EnablePrivateMP(dataDir, " howdy "); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(dataDir, "startup.meta"))
	if !strings.HasPrefix(string(body), "<?xml") || !strings.HasSuffix(string(body), "</CDataFileMgr__ContentsOfDataFileXml>howdy") {
		t.Errorf("startup.meta has unexpected content: ...%s", body[len(body)-60:])
	}
	if on, _ := PrivateMPEnabled(dataDir); !on {
		t.Error("PrivateMPEnabled() = false after enabling")
	}
	if err := DisablePrivateMP(dataDir); err != nil {
		t.Fatal(err)
	}
	if err := DisablePrivateMP(dataDir); err != nil {
		t.Errorf("second DisablePrivateMP() = %v, want nil", err)
	}
}

func TestRDR2Menu(t *testing.T) {
	app, dataDir := rdr2Fixture(t)

	p := &fakePrompter{selects: []string{"enable"}, inputs: []string{"secret"}}
	env, _ := testEnv(p, nil, nil)
	if err := RedDeadRedemption2(env, app); err != nil {
		t.Fatal(err)
	}
	if on, _ := PrivateMPEnabled(dataDir); !on {
		t.Fatal("menu did not enable private MP")
	}
	if p.shown[0][1].Label != "Enable Private MP" {
		t.Errorf("menu showed %+v", p.shown[0])
	}

	p = &fakePrompter{selects: []string{"disable"}}
	env, _ = testEnv(p, nil, nil)
	if err := RedDeadRedemption2(env, app); err != nil {
		t.Fatal(err)
	}
	if p.shown[0][1].Label != "Disable Private MP" {
		t.Errorf("menu showed %+v", p.shown[0])
	}
	if on, _ := PrivateMPEnabled(dataDir); on {
		t.Fatal("menu did not disable private MP")
	}

	// Ctrl+C at the code word prompt cancels without error or changes.
	env, out := testEnv(&fakePrompter{selects: []string{"enable"}}, nil, nil)
	if err := RedDeadRedemption2(env, app); err != nil || !strings.Contains(out.String(), "Cancelled") {
		t.Errorf("cancel at code word: err=%v out=%q", err, out)
	}
	if on, _ := PrivateMPEnabled(dataDir); on {
		t.Error("cancelling at the code word enabled private MP")
	}

	// Ctrl+C at the menu cancels without error.
	env, out = testEnv(&fakePrompter{}, nil, nil)
	if err := RedDeadRedemption2(env, app); err != nil || !strings.Contains(out.String(), "Cancelled") {
		t.Errorf("cancel: err=%v out=%q", err, out)
	}
}

func TestRDR2NotInstalled(t *testing.T) {
	env, _ := testEnv(&fakePrompter{}, nil, nil)
	err := RedDeadRedemption2(env, steam.App{AppID: RDR2AppID})
	if apperr.ExitCode(err) != 5 {
		t.Errorf("err = %v, want GameNotFound", err)
	}
	app := steam.App{AppID: RDR2AppID, InstallDir: "RDR2", Library: steam.Library{Path: t.TempDir()}}
	if err := RedDeadRedemption2(env, app); apperr.ExitCode(err) != 5 {
		t.Errorf("missing data dir: err = %v, want GameNotFound", err)
	}
}

var fixedNow = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

func TestAntiAliasFileFunctions(t *testing.T) {
	compat := t.TempDir()
	settings := AbioticSettingsPath(compat)

	// The Config/Windows folder does not exist yet: the original crashed here.
	if off, err := AntiAliasDisabled(settings); err != nil || off {
		t.Fatalf("AntiAliasDisabled(missing) = %v, %v", off, err)
	}
	if changed, _, err := RestoreAntiAlias(settings, ini.Options{Backup: true}); err != nil || changed {
		t.Fatalf("RestoreAntiAlias(missing) = %v, %v", changed, err)
	}

	backup, err := DisableAntiAlias(settings, ini.Options{Backup: true, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	if backup != "" {
		t.Errorf("backup of a new empty file was made: %s", backup)
	}
	assertFile(t, settings, "[Settings]\nVideo.AntiAliasingMethod=0\n")
	if off, _ := AntiAliasDisabled(settings); !off {
		t.Error("AntiAliasDisabled() = false after disabling")
	}

	changed, backup, err := RestoreAntiAlias(settings, ini.Options{Backup: true, Now: fixedNow})
	if err != nil || !changed || backup == "" {
		t.Fatalf("RestoreAntiAlias() = %v, %q, %v", changed, backup, err)
	}
	assertFile(t, settings, "[Settings]\nVideo.AntiAliasingMethod=1\n")
	assertFile(t, backup, "[Settings]\nVideo.AntiAliasingMethod=0\n")
}

// The original searched the text for "Video.AntiAliasingMethod=0", so it
// missed "= 0" and wrongly matched "=01". AntiAliasDisabled reads the value.
func TestAntiAliasDisabledReadsValue(t *testing.T) {
	tests := []struct {
		name, content string
		want          bool
	}{
		{"spaced zero", "[Settings]\nVideo.AntiAliasingMethod = 0\n", true},
		{"zero one", "[Settings]\nVideo.AntiAliasingMethod=01\n", false},
		{"one", "[Settings]\nVideo.AntiAliasingMethod=1\n", false},
		{"other section", "[Other]\nVideo.AntiAliasingMethod=0\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := filepath.Join(t.TempDir(), "Settings.ini")
			if err := os.WriteFile(settings, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if got, err := AntiAliasDisabled(settings); err != nil || got != tt.want {
				t.Errorf("AntiAliasDisabled() = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestAntiAliasKeepsExistingSettings(t *testing.T) {
	settings := AbioticSettingsPath(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "[Settings]\r\nVideo.Resolution=1920x1080\r\nVideo.AntiAliasingMethod = 2\r\n"
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	backup, err := DisableAntiAlias(settings, ini.Options{Backup: true, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	assertFile(t, settings, "[Settings]\r\nVideo.Resolution=1920x1080\r\nVideo.AntiAliasingMethod = 0\r\n")
	assertFile(t, backup, original)
}

func TestAbioticMenu(t *testing.T) {
	lib := steam.Library{Path: t.TempDir()}
	compat := filepath.Join(lib.SteamApps(), "compatdata", AbioticFactorAppID)
	app := steam.App{AppID: AbioticFactorAppID, Name: "Abiotic Factor"}
	env, _ := testEnv(&fakePrompter{}, []steam.Library{lib}, nil)

	// No prefix yet: a helpful error rather than creating one by hand.
	if err := AbioticFactor(env, app); apperr.ExitCode(err) != 5 {
		t.Fatalf("no prefix: err = %v, want GameNotFound", err)
	}

	// A compatdata folder without pfx is not a usable prefix either.
	if err := os.MkdirAll(compat, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AbioticFactor(env, app); apperr.ExitCode(err) != 5 {
		t.Fatalf("no pfx: err = %v, want GameNotFound", err)
	}
	if _, err := os.Stat(AbioticSettingsPath(compat)); err == nil {
		t.Fatal("Settings.ini was created without a prefix")
	}

	if err := os.MkdirAll(filepath.Join(compat, "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &fakePrompter{selects: []string{"disable"}}
	env, _ = testEnv(p, []steam.Library{lib}, nil)
	if err := AbioticFactor(env, app); err != nil {
		t.Fatal(err)
	}
	if off, _ := AntiAliasDisabled(AbioticSettingsPath(compat)); !off {
		t.Fatal("menu did not disable anti-aliasing")
	}

	p = &fakePrompter{selects: []string{"default"}}
	env, _ = testEnv(p, []steam.Library{lib}, nil)
	if err := AbioticFactor(env, app); err != nil {
		t.Fatal(err)
	}
	if p.shown[0][1].Label != "Reset Anti-Alias to Default" {
		t.Errorf("menu showed %+v", p.shown[0])
	}
	if off, _ := AntiAliasDisabled(AbioticSettingsPath(compat)); off {
		t.Error("menu did not restore anti-aliasing")
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", filepath.Base(path), got, want)
	}
}
