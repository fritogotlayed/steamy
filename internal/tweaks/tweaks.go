// Package tweaks holds per-game fixes applied by `steamy gameTweaks`.
//
// Each game has a menu function (which asks the user what to do) built on
// small functions that do the actual file work. The file functions take plain
// paths, so tests run them against temp directories and never touch real
// game files.
package tweaks

import (
	"errors"

	"github.com/fritogotlayed/steamy/internal/logx"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
)

// Env is what a tweak needs from the outside world.
type Env struct {
	Log       *logx.Logger
	Prompt    ui.Prompter
	Libraries []steam.Library
	Apps      []steam.App
}

// Tweak shows a game's tweak menu and applies the user's choice.
type Tweak func(env Env, app steam.App) error

// registry maps app ids to their tweak menus. A map literal like this is the
// Go equivalent of the original's TweakHandlers record.
var registry = map[string]Tweak{
	RDR2AppID:          RedDeadRedemption2,
	AbioticFactorAppID: AbioticFactor,
}

// Lookup returns the tweak menu for an app id.
func Lookup(appID string) (Tweak, bool) {
	t, ok := registry[appID]
	return t, ok
}

const cancelValue = "cancel"

// choose shows a menu with Cancel first, as the original did. A cancelled
// prompt (Ctrl+C) counts as choosing Cancel.
func choose(p ui.Prompter, options ...ui.Option) (string, error) {
	all := append([]ui.Option{{Label: "Cancel", Value: cancelValue}}, options...)
	v, err := p.Select("Pick a tweak", all)
	if errors.Is(err, ui.ErrCancelled) {
		return cancelValue, nil
	}
	return v, err
}
