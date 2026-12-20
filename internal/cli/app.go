// Package cli wires steamy's commands together with cobra, the most widely
// used Go CLI library (kubectl, gh and hugo use it).
//
// Everything a command touches in the outside world (output streams,
// environment, prompts, HTTP, running programs) comes from the App struct.
// main fills it with the real thing; tests fill it with fakes. This is plain
// dependency injection: no framework, just a struct of fields.
package cli

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/logx"
	"github.com/fritogotlayed/steamy/internal/release"
	"github.com/fritogotlayed/steamy/internal/selfupdate"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
	"golang.org/x/term"
)

// Runner starts other programs.
type Runner interface {
	// LookPath reports where an executable is, like `which`.
	LookPath(name string) (string, error)
	// Start launches a program without waiting for it.
	Start(name string, args ...string) error
	// Run runs a program to completion with its output shown to the user.
	Run(name string, args ...string) error
	// ProcessRunning reports whether a process with exactly this name exists.
	ProcessRunning(name string) (bool, error)
}

// App holds the dependencies shared by all commands.
type App struct {
	Out, Err   io.Writer
	IsTerminal bool // whether Out is a terminal (enables the spinner)
	Getenv     func(string) string
	Home       string
	GOOS       string
	GOARCH     string
	GitHub     *release.Client
	HTTP       *http.Client
	Prompt     ui.Prompter
	Runner     Runner
	Executable func() (string, error)
}

// NewApp returns an App wired to the real system.
func NewApp() *App {
	home, _ := os.UserHomeDir()
	// Downloads (Proton is ~500 MB) must not time out, but API calls should.
	downloads := &http.Client{}
	api := &http.Client{Timeout: 15 * time.Second}
	return &App{
		Out:        os.Stdout,
		Err:        os.Stderr,
		IsTerminal: term.IsTerminal(int(os.Stdout.Fd())),
		Getenv:     os.Getenv,
		Home:       home,
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		GitHub:     release.NewClient(api),
		HTTP:       downloads,
		Prompt:     ui.Terminal{},
		Runner:     execRunner{out: os.Stdout, err: os.Stderr},
		Executable: os.Executable,
	}
}

// cacheDir is where the update check is cached, for this App's OS and
// environment.
func (a *App) cacheDir() string { return selfupdate.CacheDir(a.GOOS, a.Getenv) }

// options are the flags every command shares.
type options struct {
	verbose bool
	steam   string
}

func (a *App) logger(o *options) *logx.Logger { return logx.New(a.Out, a.Err, o.verbose) }

// requireLinux mirrors the original's requireOsHandler: only Linux has
// handlers for the Steam commands.
func (a *App) requireLinux() error {
	if a.GOOS != "linux" {
		return apperr.New(apperr.UnsupportedOS, "Unsupported OS: "+a.GOOS)
	}
	return nil
}

// steamEnv is the located Steam install and what it has installed.
type steamEnv struct {
	install steam.Install
	libs    []steam.Library
	apps    []steam.App
}

// locateSteam finds the Steam install to use. It does not scan games.
func (a *App) locateSteam(o *options, log *logx.Logger) (steam.Install, error) {
	pref := o.steam
	if pref == "" {
		pref = a.Getenv("STEAMY_STEAM_INSTALL")
	}
	p, err := steam.ParsePreference(pref)
	if err != nil {
		// A bad --steam or STEAMY_STEAM_INSTALL value is a usage error.
		return steam.Install{}, usageError{err}
	}
	in, all, err := steam.Locator{Home: a.Home, RootEnv: a.Getenv("STEAMY_STEAM_ROOT"), Preference: p}.Locate()
	if err != nil {
		hint := "Ensure Steam is installed and has been run at least once. Set STEAMY_STEAM_ROOT to point at a non-standard location."
		if errors.Is(err, steam.ErrNotFound) && len(all) > 0 {
			hint = fmt.Sprintf("Found %s instead; use --steam auto.", all[0])
		}
		return steam.Install{}, apperr.New(apperr.SteamNotFound, err.Error()).WithHint(hint)
	}
	log.Debug("Using %s", in)
	for _, other := range all {
		if other.Root != in.Root {
			log.Debug("Also found %s (choose it with --steam %s)", other, other.Kind)
		}
	}
	return in, nil
}

// loadSteam locates Steam and scans every library for installed apps.
func (a *App) loadSteam(o *options, log *logx.Logger) (*steamEnv, error) {
	in, err := a.locateSteam(o, log)
	if err != nil {
		return nil, err
	}
	warn := func(err error) { log.Debug("Warning: %v", err) }
	libs := in.Libraries(warn)
	for _, l := range libs {
		log.Debug("Library: %s", l.Path)
	}
	apps, err := steam.ScanApps(libs, warn)
	if err != nil {
		return nil, steamReadError(err)
	}
	return &steamEnv{install: in, libs: libs, apps: apps}, nil
}

func steamReadError(err error) error {
	return apperr.New(apperr.SteamNotFound, "Failed to access Steam directory").Wrap(err).
		WithHint("Ensure Steam is installed and you have read permissions to the SteamApps directory")
}

// execRunner is the real Runner.
type execRunner struct {
	out, err io.Writer
}

func (execRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (r execRunner) Start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	// Leaving Stdin/Stdout/Stderr nil connects them to /dev/null, so the
	// child keeps running happily after steamy exits.
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func (r execRunner) Run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = r.out, r.err
	return cmd.Run()
}

func (execRunner) ProcessRunning(name string) (bool, error) {
	err := exec.Command("pgrep", "-x", name).Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 1:
		return false, nil // pgrep: no process matched
	default:
		return false, apperr.New(apperr.ExternalDependency,
			fmt.Sprintf("Failed to check for running process with pgrep: '%s'", name)).Wrap(err)
	}
}
