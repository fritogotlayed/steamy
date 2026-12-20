package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/selfupdate"
	"github.com/fritogotlayed/steamy/internal/ui"
	"github.com/fritogotlayed/steamy/internal/version"
	"github.com/spf13/cobra"
)

func newUpdateCmd(app *App, o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Update steamy to the latest version.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return app.selfUpdate(cmd.Context(), o)
		},
	}
}

func (a *App) selfUpdate(ctx context.Context, o *options) error {
	log := a.logger(o)
	current := version.Version
	log.Info("Current version: %s", current)
	log.Info("Checking for updates...")

	rel, err := a.GitHub.Latest(ctx, selfupdate.RepoOwner, selfupdate.RepoName)
	if err != nil {
		return apperr.New(apperr.ExternalDependency, "Failed to check for updates. Please try again later.").Wrap(err)
	}
	selfupdate.WriteCache(a.cacheDir(), selfupdate.CacheData{
		LastChecked: time.Now(), LatestVersion: rel.TagName, ReleaseURL: rel.HTMLURL,
	})

	if _, ok := selfupdate.ParseSemver(current); !ok {
		// The original compared "dev" as never older and reported "already
		// on the latest version", which was misleading.
		log.Info("This is a development build (%s), so it cannot be compared with releases.", current)
		log.Info("The latest release is %s: %s", rel.TagName, rel.HTMLURL)
		return nil
	}
	if !selfupdate.IsNewer(current, rel.TagName) {
		log.Info("You are already on the latest version (%s).", current)
		return nil
	}
	log.Info("New version available: %s -> %s", current, rel.TagName)

	exe, err := a.Executable()
	if err != nil {
		return err
	}
	// Replace the real file, not a symlink pointing at it.
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	if selfupdate.IsSourceInstall(exe) {
		log.Info(`This appears to be a source-built binary. You may want to use "make build" instead.`)
		proceed, err := a.Prompt.Confirm("Proceed with update anyway?")
		if errors.Is(err, ui.ErrCancelled) || (err == nil && !proceed) {
			log.Info("Update cancelled.")
			return nil
		}
		if err != nil {
			return err
		}
	}

	ctx, stop := interruptible(ctx)
	defer stop()
	log.Info("Downloading %s...", rel.TagName)
	spin := ui.StartSpinner(a.Out, a.IsTerminal, "Downloading")
	u := selfupdate.Updater{
		HTTP: a.HTTP,
		Exe:  exe,
		Progress: func(n int64) {
			spin.SetText(fmt.Sprintf("Downloading %s", ui.HumanSize(n)))
		},
	}
	err = u.Apply(ctx, rel, a.GOOS, a.GOARCH)
	spin.Stop()
	if err != nil {
		return err
	}
	log.Info("Updated to %s!", rel.TagName)
	return nil
}
