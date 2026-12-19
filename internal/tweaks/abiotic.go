package tweaks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/ini"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
)

// AbioticFactorAppID is Abiotic Factor's Steam app id.
const AbioticFactorAppID = "427410"

const (
	aaSection = "Settings"
	aaKey     = "Video.AntiAliasingMethod"
	aaOff     = "0"
	aaDefault = "1"
)

// AbioticSettingsPath returns Settings.ini inside a Proton prefix.
func AbioticSettingsPath(compatData string) string {
	return filepath.Join(compatData, "pfx", "drive_c", "users", "steamuser", "AppData", "Local",
		"AbioticFactor", "Saved", "Config", "Windows", "Settings.ini")
}

// AntiAliasDisabled reports whether Settings.ini turns anti-aliasing off.
//
// It reads the key's actual value. The original searched the text for
// "Video.AntiAliasingMethod=0", which missed "= 0" and matched "=01".
func AntiAliasDisabled(settings string) (bool, error) {
	v, ok, err := ini.GetKey(settings, aaSection, aaKey)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return ok && v == aaOff, err
}

// DisableAntiAlias sets the anti-aliasing method to 0, creating Settings.ini
// and its folders if needed. It returns the backup path ("" when the file did
// not exist before, so there was nothing to back up).
//
// The original crashed when the Config/Windows folder did not exist yet.
func DisableAntiAlias(settings string, opts ini.Options) (string, error) {
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(settings, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	switch {
	case err == nil:
		// Fresh empty file: a backup of nothing is noise.
		opts.Backup = false
		if err := f.Close(); err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrExist):
		return "", err
	}
	_, backup, err := ini.SetKey(settings, aaSection, aaKey, aaOff, opts)
	return backup, err
}

// RestoreAntiAlias sets the anti-aliasing method back to the default, 1. It
// returns false when there was no Settings.ini to change.
func RestoreAntiAlias(settings string, opts ini.Options) (bool, string, error) {
	if _, err := os.Stat(settings); errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	_, backup, err := ini.SetKey(settings, aaSection, aaKey, aaDefault, opts)
	return err == nil, backup, err
}

// AbioticFactor toggles anti-aliasing in the game's Settings.ini.
func AbioticFactor(env Env, app steam.App) error {
	compat, err := steam.FindCompatData(env.Libraries, env.Apps, app.AppID)
	if err == nil {
		if _, statErr := os.Stat(filepath.Join(compat, "pfx")); statErr != nil {
			err = statErr
		}
	}
	if err != nil {
		return apperr.New(apperr.GameNotFound, "no Proton prefix found for Abiotic Factor").
			WithHint("Launch the game once through Steam so Proton creates its prefix, then try again.")
	}
	settings := AbioticSettingsPath(compat)
	env.Log.Debug("Using %s", settings)

	disabled, err := AntiAliasDisabled(settings)
	if err != nil {
		return err
	}
	option := uiOption("Disable Anti-Alias Mode", "disable")
	if disabled {
		option = uiOption("Reset Anti-Alias to Default", "default")
	}
	choice, err := choose(env.Prompt, option)
	if err != nil {
		return err
	}

	opts := ini.Options{Backup: true}
	switch choice {
	case "disable":
		backup, err := DisableAntiAlias(settings, opts)
		if err != nil {
			return err
		}
		logBackup(env, backup)
		env.Log.Info("%s set to 0 in Settings.ini so Anti-Aliasing will be disabled.", aaKey)
	case "default":
		changed, backup, err := RestoreAntiAlias(settings, opts)
		if err != nil {
			return err
		}
		if !changed {
			env.Log.Info("%s not found in Settings.ini so default value will be used.", aaKey)
			return nil
		}
		logBackup(env, backup)
		env.Log.Info("%s restored in Settings.ini to default value of 1.", aaKey)
	default:
		env.Log.Info("Cancelled tweak")
	}
	return nil
}

func logBackup(env Env, backup string) {
	if backup != "" {
		env.Log.Debug("Backed up the original to %s", backup)
	}
}

func uiOption(label, value string) ui.Option { return ui.Option{Label: label, Value: value} }

// Compile-time checks that both menus match the Tweak signature.
var (
	_ Tweak = AbioticFactor
	_ Tweak = RedDeadRedemption2
)
