# Steamy

Steamy started as a CLI wrapper for Steam that makes launching games from the
terminal easy. It has grown into a general-purpose helper for Steam, Proton and
other game-related chores: launch games, open Proton prefixes, apply game
tweaks and manage Proton GE versions.

It works with both a **native** Steam install (`~/.steam/steam`,
`~/.local/share/Steam`) and the **flatpak** one
(`~/.var/app/com.valvesoftware.Steam/...`), and finds games in **every Steam
library**, not only the main one.

Steamy is written in Go. Versions up to v0.1.x were written in Deno/TypeScript;
`steamy update` moves an existing install to the Go build.

## Installation

On Linux (x86_64), download the latest release straight into `~/.local/bin`:

```bash
curl -L -o ~/.local/bin/steamy https://github.com/fritogotlayed/steamy/releases/latest/download/steamy-linux-x86_64 && chmod +x ~/.local/bin/steamy
```

For other platforms, swap the file name for `steamy-linux-arm64`,
`steamy-mac-x86_64` or `steamy-mac-arm64`, or download it from the
[releases page](https://github.com/fritogotlayed/steamy/releases). Make sure
`~/.local/bin` is on your `PATH`.

Each release includes a `SHA256SUMS` file to verify the download. Once
installed, `steamy update` keeps it current, and replaces the binary where it
is.

On an immutable distro with distrobox (Fedora Atomic, Bazzite, ...), install it
on the host: Steam, `flatpak` and `xdg-open` all live there.

### Building from source

Requires Go (see `go.mod` for the version).

```bash
make build        # bin/steamy
make test         # tests with the race detector
make lint         # golangci-lint
make build-all    # all release binaries
make install      # build and install to ~/.local/bin/steamy
make              # list every target
```

`make install` is the quick way to try unreleased changes: it overwrites your
installed `steamy` with a build of the current checkout. Install somewhere
else with `make install BINDIR=/some/dir` (or `PREFIX=/usr/local`). The build
reports version `dev` plus its commit, and it never offers or installs a
self-update, so it stays in place until you install a release again.

### Update notifications

Steamy checks for a new release at most once a day and mentions it after a
command finishes. Set `STEAMY_NO_UPDATE_CHECK=1` to turn this off. Local
builds (`make build`, `go build`) report version `dev` and never check.

## Usage

Same commands and flags as the original:

| Command | What it does |
|---|---|
| `steamy launch <name>` | Launch a game if the name matches one installed game |
| `steamy launch ascent -a 979690` | Pick a game by AppId when the name is ambiguous |
| `steamy openPrefix <name>` | Open the game's Proton prefix (`open-prefix` works too) |
| `steamy gameTweaks <name>` | Game-specific tweaks (`game-tweaks` works too) |
| `steamy proton list` | Installed Proton versions and the games using them |
| `steamy proton prune` | Remove Proton versions no game uses |
| `steamy proton download` | Install the latest GE-Proton |
| `steamy update` | Update steamy to the latest release |

Every command accepts `-v/--verbose`. `-V/--version` prints the version.

### Choosing a Steam install

By default steamy picks the install Steam last ran from. Override it with:

- `--steam native|flatpak|auto`, or `STEAMY_STEAM_INSTALL=...`
- `STEAMY_STEAM_ROOT=/path/to/Steam` for a non-standard location

`--verbose` shows which install and libraries were used.

### Game tweaks

- **Red Dead Redemption 2** (1174180): toggle a private multiplayer lobby
  shared by everyone using the same code word (`x64/data/startup.meta`).
- **Abiotic Factor** (427410): toggle anti-aliasing in the prefix's
  `Settings.ini`. The original file is backed up as
  `Settings.ini.bak.<timestamp>` before every change.

### Environment variables

| Variable | Effect |
|---|---|
| `STEAMY_NO_UPDATE_CHECK=1` | Don't check for new steamy versions |
| `STEAMY_STEAM_INSTALL` | `native`, `flatpak` or `auto` |
| `STEAMY_STEAM_ROOT` | Explicit Steam root directory |

## Exit codes

| Code | Meaning |
|---|---|
| 1 | Other error |
| 2 | Steam not found (or not running, for `launch`), or a usage error such as an unknown command or flag |
| 3 | Game name is ambiguous |
| 4 | Unsupported OS |
| 5 | Game (or its Proton prefix) not found |
| 6 | External tool or download failed |

## Layout

```
cmd/steamy/          main package: just calls cli.Main
internal/cli/        cobra commands
internal/steam/      Steam installs, libraries, app manifests, compat tools
internal/vdf/        Valve KeyValues (.vdf/.acf) parser
internal/ini/        formatting-preserving INI editing
internal/tweaks/     per-game tweaks
internal/release/    GitHub releases client, downloads, Proton asset selection
internal/selfupdate/ version comparison, update check cache, binary replacement
internal/ui/         spinner, tables, prompts
internal/apperr/     user-facing errors and exit codes
internal/logx/       info/debug logging that honours --verbose
internal/version/    build metadata injected by the Makefile
```

See [PORTING_NOTES.md](PORTING_NOTES.md) for the design decisions behind the
Go rewrite and the issues it fixed relative to the Deno version, and
[CONTRIBUTING.md](CONTRIBUTING.md) to help out.
