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
var errMissingSubcommand = usageError{errors.New("missing sub-command")}

// usageError is a command-line mistake: an unknown command or flag, a missing
// argument or sub-command. Like the original's cliffy ValidationError, it
// exits with code 2.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// markUsageErrors makes every argument and flag error in the command tree a
// usageError.
func markUsageErrors(cmd *cobra.Command) {
	if validate := cmd.Args; validate != nil {
		cmd.Args = func(c *cobra.Command, args []string) error {
			if err := validate(c, args); err != nil {
				return usageError{err}
			}
			return nil
		}
	}
	for _, sub := range cmd.Commands() {
		markUsageErrors(sub)
	}
}

// exitCode is apperr.ExitCode plus code 2 for usage errors.
func exitCode(err error) int {
	var u usageError
	if errors.As(err, &u) {
		return 2
	}
	return apperr.ExitCode(err)
}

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
	markUsageErrors(root)
	// Sub-commands inherit this.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	return root
}

// noticeWait is how long Main waits, after the command finishes, for the
// background update check. Tests shorten it.
var noticeWait = 2 * time.Second

// Main runs steamy with the given arguments and returns the exit code.
func Main(app *App, args []string) int {
	root := NewRootCmd(app)
	root.SetArgs(args)

	// Start the update check in the background while the command runs, as
	// the original did. A buffered channel lets the goroutine finish even if
	// nobody reads its result.
	notices := make(chan *selfupdate.Notice, 1)
	checking := shouldCheckForUpdate(app, root, args)
	// Ctrl+C keeps its default behaviour (exit at once) except while a
	// download runs; see interruptible.
	ctx := context.Background()
	if checking {
		go func() {
			c := selfupdate.Checker{Client: app.GitHub, CacheDir: app.cacheDir(), Current: version.Version}
			notices <- c.Check(ctx)
		}()
	}

	err := root.ExecuteContext(ctx)
	if err != nil {
		printError(app, err)
		return exitCode(err)
	}

	if checking {
		select {
		case n := <-notices:
			if n != nil {
				_, _ = fmt.Fprintf(app.Err, "\nA new version of steamy is available: %s -> %s\n", n.CurrentVersion, n.LatestVersion)
				_, _ = fmt.Fprintf(app.Err, "Run \"steamy update\" to update, or download from: %s\n", n.ReleaseURL)
				_, _ = fmt.Fprintln(app.Err, "To suppress this notice, set STEAMY_NO_UPDATE_CHECK=1")
			}
		case <-time.After(noticeWait):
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
func shouldCheckForUpdate(app *App, root *cobra.Command, args []string) bool {
	// Resolve the command rather than looking at args[0], so flags before it
	// (`steamy -v update`) do not hide it. Checking during `update` would
	// announce the version just installed as new.
	if cmd, _, err := root.Find(args); err == nil && cmd.Name() == "update" {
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
