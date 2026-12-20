package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/logx"
	"github.com/fritogotlayed/steamy/internal/release"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
	"github.com/spf13/cobra"
)

// Where GE-Proton is published.
const (
	protonOwner = "GloriousEggroll"
	protonRepo  = "proton-ge-custom"
)

func newProtonCmd(app *App, o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proton <sub-command> [OPTIONS]",
		Short: "Helpers to manage Proton versions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_ = cmd.Help()
			return errMissingSubcommand
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "Lists installed Proton versions and which games are using them",
			Args:  cobra.NoArgs,
			RunE:  func(*cobra.Command, []string) error { return app.protonList(o) },
		},
		&cobra.Command{
			Use:   "prune",
			Short: "Removes unused Proton versions to save disk space.",
			Args:  cobra.NoArgs,
			RunE:  func(*cobra.Command, []string) error { return app.protonPrune(o) },
		},
		&cobra.Command{
			Use:   "download",
			Short: "Checks for newer released versions of GE Proton and downloads them.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return app.protonDownload(cmd.Context(), o)
			},
		},
	)
	return cmd
}

// protonState is what list and prune both need.
type protonState struct {
	dir    string
	tools  []steam.CompatTool
	usages []steam.ToolUsage
}

func (a *App) loadProtonState(o *options, log *logx.Logger, announce func(dir string)) (*protonState, error) {
	if err := a.requireLinux(); err != nil {
		return nil, err
	}
	env, err := a.loadSteam(o, log)
	if err != nil {
		return nil, err
	}
	dir := env.install.CompatToolsDir()
	announce(dir)
	tools, err := steam.InstalledCompatTools(dir)
	if err != nil {
		return nil, steamReadError(err)
	}
	mappings, err := env.install.CompatToolMappings()
	if err != nil {
		return nil, steamReadError(err)
	}
	return &protonState{dir: dir, tools: tools, usages: steam.ToolUsages(env.apps, mappings)}, nil
}

func (a *App) protonList(o *options) error {
	log := a.logger(o)
	st, err := a.loadProtonState(o, log, func(dir string) {
		log.Info("Listing Proton versions installed in %s...", dir)
	})
	if err != nil {
		return err
	}

	log.Info("Found %d Proton versions:", len(st.tools))
	foundUnused := false
	for _, tool := range st.tools {
		if o.verbose {
			if size, err := steam.DirSize(tool.Path); err == nil {
				log.Debug("Found Proton version %s @ %s", tool.Dir, ui.HumanSize(size))
			}
		}
		users := steam.UsersOf(tool, st.usages)
		if len(users) == 0 {
			foundUnused = true
			log.Info("  %s (no games using this version)", tool.Dir)
			continue
		}
		rows := make([][]string, len(users))
		for i, u := range users {
			rows[i] = []string{strconv.Itoa(i + 1), u.Name}
		}
		log.Info("%s", ui.Table([]string{"", tool.Dir}, rows))
	}
	if foundUnused {
		log.Info("Some Proton versions are not used by any games. You can remove them to save disk space with `steamy proton prune`.")
	}
	return nil
}

func (a *App) protonPrune(o *options) error {
	log := a.logger(o)
	st, err := a.loadProtonState(o, log, func(dir string) {
		log.Info("Scanning for unused Proton versions in %s...", dir)
	})
	if err != nil {
		return err
	}

	unused := steam.UnusedTools(st.tools, st.usages)
	if len(unused) == 0 {
		log.Info("No unused Proton versions found!")
		return nil
	}
	log.Info("Found %d unused Proton versions. Calculating size(s)...", len(unused))

	sizes := map[string]int64{}
	options := make([]ui.Option, len(unused))
	for i, tool := range unused {
		size, err := steam.DirSize(tool.Path)
		if err != nil {
			log.Debug("Could not size %s: %v", tool.Dir, err)
		}
		sizes[tool.Dir] = size
		options[i] = ui.Option{Label: fmt.Sprintf("%s - %s", tool.Dir, ui.HumanSize(size)), Value: tool.Dir}
	}

	selected, err := a.Prompt.MultiSelect("Use space to toggle, Enter to confirm. Select the Proton versions to remove:", options)
	if errors.Is(err, ui.ErrCancelled) || (err == nil && len(selected) == 0) {
		log.Info("Nothing removed.")
		return nil
	}
	if err != nil {
		return err
	}

	// Defence in depth: only ever delete a direct child of
	// compatibilitytools.d that was offered as unused. Check every selection
	// before deleting any, so a bad one does not leave a partial removal.
	var total int64
	for _, v := range selected {
		path := filepath.Join(st.dir, v)
		if filepath.Dir(path) != st.dir || !containsDir(unused, v) {
			return fmt.Errorf("refusing to remove %s: it was not offered as unused", path)
		}
		total += sizes[v]
	}
	log.Info("Removing Proton versions: %s for a total recovery of %s", strings.Join(selected, ", "), ui.HumanSize(total))
	for _, v := range selected {
		path := filepath.Join(st.dir, v)
		log.Debug("Removing Proton version %s @ %s", v, path)
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

func containsDir(tools []steam.CompatTool, dir string) bool {
	for _, t := range tools {
		if t.Dir == dir {
			return true
		}
	}
	return false
}

func (a *App) protonDownload(ctx context.Context, o *options) error {
	if err := a.requireLinux(); err != nil {
		return err
	}
	log := a.logger(o)
	in, err := a.locateSteam(o, log)
	if err != nil {
		return err
	}
	dir := in.CompatToolsDir()

	log.Info("Discovering the locally installed Proton versions...")
	tools, err := steam.InstalledCompatTools(dir)
	if err != nil {
		return steamReadError(err)
	}

	log.Info("Acquiring the latest GE proton releases list from GitHub...")
	rel, err := a.GitHub.Newest(ctx, protonOwner, protonRepo)
	if err != nil {
		return apperr.New(apperr.ExternalDependency, "Failed to fetch releases from GitHub").Wrap(err).
			WithHint("Check your internet connection, or try again later if GitHub is rate-limiting requests.")
	}

	arch := release.Arch(a.GOARCH)
	asset, ok := release.SelectProtonTarball(rel.Assets, rel.TagName, arch)
	if !ok {
		return apperr.New(apperr.ExternalDependency, fmt.Sprintf("No Proton tarball found for %s matching %s!", rel.TagName, arch)).
			WithHint(fmt.Sprintf("The release may not ship a %s build. Check %s for the available assets.", arch, rel.HTMLURL))
	}

	if alreadyInstalled(tools, rel.TagName, asset) {
		log.Info("The latest Proton %s released on %s is already installed!", rel.TagName, rel.PublishedAt.Format("2006-01-02"))
		return nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// From here on Ctrl+C cancels the download and checksum fetch cleanly.
	// tar gets the signal too and stops, and extractInto removes its scratch
	// directory.
	ctx, stop := interruptible(ctx)
	defer stop()

	log.Info("Downloading Proton %s from GitHub...", rel.TagName)
	tarball, sum, err := a.downloadTarball(ctx, dir, asset, log)
	if err != nil {
		return err
	}
	// Always remove the tarball, whether we succeed or fail.
	defer func() { _ = os.Remove(tarball) }()

	if err := a.verifyChecksum(ctx, rel, asset, sum, log); err != nil {
		return err
	}

	log.Info("Extracting Proton %s to %s...", rel.TagName, dir)
	spin := ui.StartSpinner(a.Out, a.IsTerminal, "Extracting")
	err = a.extractInto(tarball, dir)
	spin.Stop()
	if err != nil {
		return err
	}

	log.Info("Proton %s successfully downloaded and extracted!", rel.TagName)
	log.Info("Restart Steam to make it available in the compatibility settings.")
	return nil
}

// alreadyInstalled reports whether tools already holds the release tag.
// Newer GE tarballs unpack to "<tag>-x86_64", not "<tag>". The original only
// compared against the tag, so it re-downloaded those every time.
func alreadyInstalled(tools []steam.CompatTool, tag string, asset release.Asset) bool {
	extractedName := release.ExtractedDirName(asset.Name)
	for _, t := range tools {
		if t.Matches(tag) || t.Dir == extractedName {
			return true
		}
	}
	return false
}

// downloadTarball downloads asset to a temporary file in dir, showing a
// spinner with progress, and returns the file's path and SHA-512. On success
// the caller removes the file.
func (a *App) downloadTarball(ctx context.Context, dir string, asset release.Asset, log *logx.Logger) (path, sum string, err error) {
	log.Debug("Downloading tarball of size %s from %s", ui.HumanSize(asset.Size), asset.BrowserDownloadURL)
	spin := ui.StartSpinner(a.Out, a.IsTerminal, "Downloading")
	path, sum, err = release.DownloadToTemp(ctx, a.HTTP, asset.BrowserDownloadURL, dir, ".steamy-download-*.tar.gz", func(n int64) {
		spin.SetText(fmt.Sprintf("Downloading %s / %s", ui.HumanSize(n), ui.HumanSize(asset.Size)))
	})
	spin.Stop()
	if err != nil {
		return "", "", apperr.New(apperr.ExternalDependency, "Download failed").Wrap(err)
	}
	return path, sum, nil
}

// extractInto unpacks tarball into a scratch directory inside dir, then moves
// its top-level entries into place. If extraction fails or is interrupted,
// nothing half-extracted is left where Steam (or the "already installed"
// check) would see it; the original extracted straight into place.
func (a *App) extractInto(tarball, dir string) error {
	scratch, err := os.MkdirTemp(dir, ".steamy-extract-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	if err := a.Runner.Run("tar", "-xzf", tarball, "-C", scratch); err != nil {
		return apperr.New(apperr.ExternalDependency, "tar extraction failed").Wrap(err)
	}
	entries, err := os.ReadDir(scratch)
	if err != nil {
		return err
	}
	for _, e := range entries {
		target := filepath.Join(dir, e.Name())
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%s already exists; remove it and try again", target)
		}
		if err := os.Rename(filepath.Join(scratch, e.Name()), target); err != nil {
			return err
		}
	}
	return nil
}

// verifyChecksum checks the download against the .sha512sum GE-Proton
// publishes with each tarball (the original did not verify downloads).
func (a *App) verifyChecksum(ctx context.Context, rel *release.Release, asset release.Asset, sum string, log *logx.Logger) error {
	sumAsset, ok := rel.FindAsset(release.ChecksumAssetName(asset.Name))
	if !ok {
		// Say so plainly: the user should know the download was not checked.
		log.Info("No checksum published for %s; skipping verification.", asset.Name)
		return nil
	}
	want, err := release.FetchChecksum(ctx, a.HTTP, sumAsset.BrowserDownloadURL)
	if err != nil {
		return apperr.New(apperr.ExternalDependency, "Could not fetch the checksum").Wrap(err)
	}
	if want != sum {
		return apperr.New(apperr.ExternalDependency, "Checksum mismatch: the download is corrupt").
			WithHint("Try again; if it keeps failing, report it to the Proton GE project.")
	}
	log.Debug("Checksum verified (sha512).")
	return nil
}
