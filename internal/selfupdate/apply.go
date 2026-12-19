package selfupdate

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/release"
)

// assetNames maps GOOS/GOARCH to the binary names published on releases.
var assetNames = map[string]string{
	"linux/amd64":  "steamy-linux-x86_64",
	"linux/arm64":  "steamy-linux-arm64",
	"darwin/amd64": "steamy-mac-x86_64",
	"darwin/arm64": "steamy-mac-arm64",
}

// AssetName returns the release asset holding the binary for goos/goarch.
func AssetName(goos, goarch string) (string, error) {
	name, ok := assetNames[goos+"/"+goarch]
	if !ok {
		return "", apperr.New(apperr.UnsupportedOS, fmt.Sprintf("unsupported platform: %s/%s", goos, goarch))
	}
	return name, nil
}

// IsSourceInstall reports whether exe looks like it was built from a checkout
// (a go.mod and .git within three directories up), in which case updating
// from a release may not be what the user wants.
func IsSourceInstall(exe string) bool {
	dir := filepath.Dir(exe)
	for range 3 {
		if fileExists(filepath.Join(dir, "go.mod")) && dirExists(filepath.Join(dir, ".git")) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

func fileExists(p string) bool { i, err := os.Stat(p); return err == nil && i.Mode().IsRegular() }
func dirExists(p string) bool  { i, err := os.Stat(p); return err == nil && i.IsDir() }

// Updater replaces the running binary with a release build.
type Updater struct {
	HTTP *http.Client
	// Exe is the path of the binary to replace.
	Exe string
	// Validate checks a downloaded binary before it is installed. The default
	// runs it with --version.
	Validate func(path string) error
	// Progress, if set, receives the downloaded byte count.
	Progress func(int64)
}

// Apply downloads the release's binary for goos/goarch and swaps it in.
//
// The new binary is written next to the old one and renamed over it. A
// rename within one directory is atomic, and Linux keeps the running
// program's old file alive until it exits, so replacing ourselves is safe.
func (u Updater) Apply(ctx context.Context, rel *release.Release, goos, goarch string) (err error) {
	name, err := AssetName(goos, goarch)
	if err != nil {
		return err
	}
	asset, ok := rel.FindAsset(name)
	if !ok {
		return apperr.New(apperr.ExternalDependency, fmt.Sprintf("no %s binary in release %s", name, rel.TagName))
	}

	info, err := os.Stat(u.Exe)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(u.Exe), ".steamy-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to %s: %w", u.Exe, err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()

	written := int64(0)
	progress := func(n int64) {
		written = n
		if u.Progress != nil {
			u.Progress(n)
		}
	}
	_, err = release.Download(ctx, u.HTTP, asset.BrowserDownloadURL, tmp, progress)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return apperr.New(apperr.ExternalDependency, "failed to download update").Wrap(err)
	}
	if asset.Size > 0 && written != asset.Size {
		return apperr.New(apperr.ExternalDependency,
			fmt.Sprintf("download incomplete: got %d of %d bytes", written, asset.Size))
	}

	// Keep the old binary's permission bits, but always make it executable.
	if err = os.Chmod(tmp.Name(), info.Mode().Perm()|0o755); err != nil {
		return err
	}
	validate := u.Validate
	if validate == nil {
		validate = runVersion
	}
	if err = validate(tmp.Name()); err != nil {
		return apperr.New(apperr.ExternalDependency, "downloaded binary failed validation").Wrap(err)
	}
	return os.Rename(tmp.Name(), u.Exe)
}

func runVersion(path string) error {
	return exec.Command(path, "--version").Run()
}
