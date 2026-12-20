package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/logx"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/tweaks"
	"github.com/fritogotlayed/steamy/internal/ui"
	"github.com/spf13/cobra"
)

// gameAction is what a game command does once the game is known.
type gameAction func(env *steamEnv, game steam.App, log *logx.Logger) error

// newGameCmd builds a command that takes a game name (or --appId) and runs
// action on the single matching game. launch, openPrefix and gameTweaks all
// share this shape, as they did in the original.
func newGameCmd(app *App, o *options, use, short string, aliases []string, action gameAction) *cobra.Command {
	var appID string
	cmd := &cobra.Command{
		Use:     use + " <name...>",
		Short:   short,
		Aliases: aliases,
		// The name may be left out when --appId is given.
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 && appID == "" {
				return errors.New("requires a game name (or --appId)")
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			if err := app.requireLinux(); err != nil {
				return err
			}
			log := app.logger(o)
			env, err := app.loadSteam(o, log)
			if err != nil {
				return err
			}
			game, err := resolveGame(env, appID, strings.Join(args, " "), log)
			if err != nil {
				return err
			}
			return action(env, game, log)
		},
	}
	cmd.Flags().StringVarP(&appID, "appId", "a", "", "The AppId to use when filtering by name is ambiguous")
	return cmd
}

// resolveGame picks the game a command should act on.
//
// With --appId the id is used even if no manifest is found (the original
// allowed this too), filling in details when the app is installed.
func resolveGame(env *steamEnv, appID, name string, log *logx.Logger) (steam.App, error) {
	if appID != "" {
		if game, ok := steam.FindByID(env.apps, appID); ok {
			return game, nil
		}
		log.Debug("App %s has no manifest in any library; using it as given.", appID)
		if name == "" {
			name = "app " + appID
		}
		return steam.App{AppID: appID, Name: name}, nil
	}

	matches := steam.MatchByName(env.apps, name)
	switch len(matches) {
	case 0:
		return steam.App{}, apperr.New(apperr.GameNotFound, "No matches found for "+name).
			WithHint("Are you sure it is installed?")
	case 1:
		return matches[0], nil
	default:
		log.Info("Multiple matches found for %s.", name)
		log.Info("%s", matchesTable(matches))
		return steam.App{}, apperr.New(apperr.GameAmbiguous, "Multiple matches found for "+name).
			WithHint("Use --appId to specify the game.")
	}
}

func matchesTable(apps []steam.App) string {
	rows := make([][]string, len(apps))
	for i, a := range apps {
		rows[i] = []string{a.AppID, a.Name}
	}
	return ui.Table([]string{"AppId", "Name"}, rows)
}

func newLaunchCmd(app *App, o *options) *cobra.Command {
	return newGameCmd(app, o, "launch", "Attempts to launch a steam game by name", nil,
		func(env *steamEnv, game steam.App, log *logx.Logger) error {
			running, err := app.Runner.ProcessRunning("steam")
			if err != nil {
				return err
			}
			if !running {
				// The original printed this and exited 0; an error code lets
				// scripts notice.
				return apperr.New(apperr.SteamNotFound, "Steam is not running").
					WithHint("Please start Steam and try again.")
			}
			argv, err := launchCommand(env.install.Kind, game.AppID, app.Runner.LookPath)
			if err != nil {
				return err
			}
			log.Info("Launching %s...", game.Name)
			log.Debug("Running: %s", strings.Join(argv, " "))
			if o.verbose {
				// Show Steam's output when debugging, as the original did.
				return app.Runner.Run(argv[0], argv[1:]...)
			}
			return app.Runner.Start(argv[0], argv[1:]...)
		})
}

// launchCommand returns the command that asks the running Steam to start a
// game. A flatpak Steam has no `steam` binary on the host, so it is reached
// through `flatpak run`, which hands the request to the running instance.
// Inside a distrobox container neither may be available, so the host is
// tried next, then the steam:// URL handler.
func launchCommand(kind steam.Kind, appID string, lookPath func(string) (string, error)) ([]string, error) {
	var direct []string
	if kind == steam.Flatpak {
		direct = []string{"flatpak", "run", steam.FlatpakAppID, "-applaunch", appID}
	} else {
		direct = []string{"steam", "-applaunch", appID}
	}
	candidates := [][]string{
		direct,
		append([]string{"distrobox-host-exec"}, direct...),
		{"xdg-open", "steam://rungameid/" + appID},
	}
	for _, c := range candidates {
		if _, err := lookPath(c[0]); err == nil {
			return c, nil
		}
	}
	return nil, apperr.New(apperr.ExternalDependency, fmt.Sprintf("cannot find %q to launch the game", direct[0])).
		WithHint("Make sure Steam's launcher is on your PATH.")
}

func newOpenPrefixCmd(app *App, o *options) *cobra.Command {
	return newGameCmd(app, o, "openPrefix", "Open the prefix folder", []string{"open-prefix"},
		func(env *steamEnv, game steam.App, log *logx.Logger) error {
			dir, err := steam.FindCompatData(env.libs, env.apps, game.AppID)
			if err != nil {
				return apperr.New(apperr.GameNotFound, "No Proton prefix found for "+game.Name).
					WithHint("Launch the game once through Steam so Proton creates its prefix.")
			}
			log.Info("Opening prefix for %s...", game.Name)
			log.Debug("Prefix: %s", dir)
			return app.Runner.Start("xdg-open", dir)
		})
}

func newGameTweaksCmd(app *App, o *options) *cobra.Command {
	return newGameCmd(app, o, "gameTweaks", "Tweaks for a specific games", []string{"game-tweaks"},
		func(env *steamEnv, game steam.App, log *logx.Logger) error {
			tweak, ok := tweaks.Lookup(game.AppID)
			if !ok {
				log.Info("No tweaks found for %s (%s)", game.Name, game.AppID)
				return nil
			}
			log.Info("Applying tweaks for %s (%s)...", game.Name, game.AppID)
			return tweak(tweaks.Env{Log: log, Prompt: app.Prompt, Libraries: env.libs, Apps: env.apps}, game)
		})
}
