package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/selfupdate"
	"github.com/fritogotlayed/steamy/internal/version"
	"github.com/spf13/cobra"
)

// errMissingSubcommand matches the original's "Missing sub-command" error.
var errMissingSubcommand = errors.New("missing sub-command")

// NewRootCmd builds the command tree.
func NewRootCmd(app *App) *cobra.Command {
	o := &options{}
	root := &cobra.Command{
		Use:   "steamy",
		Short: "Steam CLI wrapper to make launching games from terminal easy",
		// We print errors ourselves (with hints), so cobra should not.
		SilenceErrors: true,
		SilenceUsage:  true,
		Version:       version.String(),
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_ = cmd.Help()
			return errMissingSubcommand
		},
	}
	root.SetOut(app.Out)
	root.SetErr(app.Err)
	root.SetVersionTemplate("{{.Version}}\n")
	// Persistent flags are inherited by every sub-command, so -v works
	// everywhere as it did in the original.
	root.PersistentFlags().BoolVarP(&o.verbose, "verbose", "v", false, "Show verbose output")
	root.PersistentFlags().StringVar(&o.steam, "steam", "",
		"Steam install to use: auto, native or flatpak (default auto, or $STEAMY_STEAM_INSTALL)")
	// Cobra's default version flag is -v; the original used -V and -v for
	// verbose. Defining "version" ourselves makes cobra use our shorthand.
	root.Flags().BoolP("version", "V", false, "Show the version number for this program")

	root.AddCommand(
		newLaunchCmd(app, o),
		newOpenPrefixCmd(app, o),
		newGameTweaksCmd(app, o),
		newProtonCmd(app, o),
		newUpdateCmd(app, o),
	)
	return root
}

// Main runs steamy with the given arguments and returns the exit code.
func Main(app *App, args []string) int {
	root := NewRootCmd(app)
	root.SetArgs(args)

	// Start the update check in the background while the command runs, as
	// the original did. A buffered channel lets the goroutine finish even if
	// nobody reads its result.
	notices := make(chan *selfupdate.Notice, 1)
	checking := shouldCheckForUpdate(app, args)
	// Ctrl+C keeps its default behaviour (exit at once) except while a
	// download runs; see interruptible.
	ctx := context.Background()
	if checking {
		go func() {
			c := selfupdate.Checker{Client: app.GitHub, CacheDir: selfupdate.DefaultCacheDir(), Current: version.Version}
			n, _ := c.Check(ctx)
			notices <- n
		}()
	}

	err := root.ExecuteContext(ctx)
	if err != nil {
		printError(app, err)
		return apperr.ExitCode(err)
	}

	if checking {
		select {
		case n := <-notices:
			if n != nil {
				_, _ = fmt.Fprintf(app.Err, "\nA new version of steamy is available: %s -> %s\n", n.CurrentVersion, n.LatestVersion)
				_, _ = fmt.Fprintf(app.Err, "Run \"steamy update\" to update, or download from: %s\n", n.ReleaseURL)
				_, _ = fmt.Fprintln(app.Err, "To suppress this notice, set STEAMY_NO_UPDATE_CHECK=1")
			}
		case <-time.After(2 * time.Second):
			// Never hold up the user for the notice.
		}
	}
	return 0
}

// interruptible returns a context that the first Ctrl+C cancels, so a
// download can stop and remove its temp files. Use it only around code that
// watches ctx: anywhere else, catching the signal would just swallow it. Once
// ctx is cancelled, default handling is restored so a second Ctrl+C exits.
func interruptible(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	context.AfterFunc(ctx, stop)
	return ctx, stop
}

// shouldCheckForUpdate skips the check for `update` itself, when disabled by
// STEAMY_NO_UPDATE_CHECK=1, and for development builds, which have no
// release version to compare against.
func shouldCheckForUpdate(app *App, args []string) bool {
	if len(args) > 0 && args[0] == "update" {
		return false
	}
	if app.Getenv("STEAMY_NO_UPDATE_CHECK") == "1" {
		return false
	}
	_, ok := selfupdate.ParseSemver(version.Version)
	return ok
}

func printError(app *App, err error) {
	var e *apperr.Error
	if errors.As(err, &e) {
		_, _ = fmt.Fprintf(app.Err, "❌ %s\n", e.Error())
		if e.Hint != "" {
			_, _ = fmt.Fprintf(app.Err, "💡 %s\n", e.Hint)
		}
		return
	}
	_, _ = fmt.Fprintf(app.Err, "❌ %s\n", err)
	if !errors.Is(err, errMissingSubcommand) {
		_, _ = fmt.Fprintln(app.Err, "💡 Run with --help for usage.")
	}
}
