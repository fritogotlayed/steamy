# Porting notes

Ported from the Deno/TypeScript steamy at commit `4480692`. This file explains
the main design decisions (with the Go ideas behind them) and lists what
changed on purpose compared with the original.

## Design decisions

**Packages under `internal/`.** Go code under `internal/` can only be imported
by this module, so nothing here becomes public API by accident. Each package
has one job (see the layout in the README), which replaces the original's
`core/` and `commands/` split.

**Errors are values.** Go has no exceptions. Functions return `error` as their
last result, and callers wrap it with context (`fmt.Errorf("reading x: %w",
err)`). `apperr.Error` plays the role of `SteamyError`: a code, a message and a
hint. `cli.Main` finds it anywhere in the wrap chain with `errors.As` and maps
it to the same exit codes as before.

**Dependency injection without a framework.** Everything a command touches in
the outside world lives in the `cli.App` struct: output writers, environment,
HTTP client, prompts and a `Runner` that starts programs. `main` fills it
with real implementations; tests fill it with fakes. That replaces the
original's `stub(Deno, 'readTextFile', ...)` approach, which Go cannot do.

**Pure functions plus thin file wrappers.** The INI editor is
`SetKeyInText(text, ...)` (pure, easy to test) wrapped by `SetKey(path, ...)`.
Tweaks follow the same idea: `EnablePrivateMP(dataDir, code)` does the work
and `RedDeadRedemption2(env, app)` only asks questions. Every test writes into
`t.TempDir()`, so no test touches real game files.

**Small interfaces.** `cli.Runner` is defined where it is consumed, and
`ui.Prompter` next to its terminal implementation so both `cli` and `tweaks`
can share it. Go interfaces are satisfied implicitly, so the fakes in tests
need no `implements` keyword.

**Libraries.** `cobra` for commands (the de facto standard: kubectl, gh and
hugo use it), `charmbracelet/huh` for prompts and `lipgloss` for tables. The
VDF and INI parsers are hand-written, as in the original.

**A real VDF tokenizer.** The original parser worked line by line and needed
every brace on its own line. Real files break that: `compatibilitytool.vdf`
has `//` comments, Windows paths are escaped (`\\`), and keys can be followed
by `[$WIN32]` conditionals. The new parser tokenizes the input and handles all
of these; the original's test cases are kept.

**Sequential manifest scanning.** The original read manifests 8 at a time.
Reading ~100 small files takes milliseconds, so the Go version reads them in a
loop. Goroutines appear where they earn their keep: the background update
check and the spinner.

**Context for cancellation.** While a download runs, `Ctrl+C` cancels a
`context.Context` passed into it, and deferred cleanups remove temporary files
on the way out; a second `Ctrl+C` exits at once. Everywhere else `Ctrl+C`
keeps its default behaviour and exits immediately, since catching the signal
in code that never checks the context would only swallow it.

## Native and flatpak Steam

`steam.Detect` checks `~/.steam/steam`, `~/.local/share/Steam`,
`~/.steam/root` and the flatpak locations under
`~/.var/app/com.valvesoftware.Steam/`. Symlinks are resolved so one install is
not found twice. A root that resolves into the flatpak directory counts as
flatpak.

When both kinds exist, the one whose `config/config.vdf` changed most recently
wins. `--steam` / `STEAMY_STEAM_INSTALL` force a kind and `STEAMY_STEAM_ROOT`
names a directory.

What differs between the two:

- **launch**: native runs `steam -applaunch <id>`; flatpak runs
  `flatpak run com.valvesoftware.Steam -applaunch <id>`. When that binary is
  missing (inside a distrobox container, say), steamy tries
  `distrobox-host-exec <same command>`, then `xdg-open steam://rungameid/<id>`.
- **Everything else** only depends on the root directory.

## Multiple libraries

`libraryfolders.vdf` is read in both its current form (numbered blocks with a
`path` key) and the legacy one (numbered keys whose value is the path).
Libraries that are not currently present, like an unplugged drive, are
skipped. If the file is empty or corrupt (Steam killed mid-write), steamy warns
in verbose mode and carries on with the main library alone. Game manifests and
game files are looked up in the library the game is installed in. Proton
prefixes (`compatdata`) are looked for there first and then in every other
library, because Steam does not always move a prefix along with its game.

## Issues fixed relative to the original

Behaviour changes, each covered by a test:

1. **Abiotic Factor crashed when `Config/Windows` did not exist.** The folders
   are now created. When the game has no Proton prefix at all, steamy says to
   launch it once first, rather than building a prefix by hand, which could
   confuse Proton.
2. **Abiotic Factor's "is anti-aliasing off" check** searched the text for
   `Video.AntiAliasingMethod=0`, so it missed `= 0` and matched `=01`. It now
   reads the key's real value in `[Settings]`.
3. **No pointless backups.** Disabling anti-aliasing with no `Settings.ini` used
   to create an empty file and then back it up. Now there is no backup when
   the file is new. (The original also leaked the file handle from
   `Deno.create`.)
4. **`proton download` re-downloaded current releases every time.** GE-Proton
   11-4 and later unpack to `<tag>-x86_64`, but "already installed" only
   compared against `<tag>`. Both names are checked now.
5. **`proton download` saved HTTP error pages as tarballs.** It never checked
   the response status. Non-200 responses are errors now.
6. **Downloads are verified** against the `.sha512sum` GE-Proton publishes for
   each tarball. If a release has none, steamy says it is skipping
   verification.
7. **Interrupted extraction left a half-installed Proton**, which then counted
   as "already installed". steamy now extracts into a scratch folder and moves
   the result into place, and deletes the downloaded tarball even on failure.
8. **`proton prune` could offer the global default Proton for deletion.**
   Steam stores the tool chosen for all titles under app id `0` in
   `CompatToolMapping`. It is now counted as in use, and `proton list` shows it
   as "Steam default (all other titles)".
9. **Compat tools are matched by their internal name** from
   `compatibilitytool.vdf` as well as their folder name, since config.vdf uses
   the internal name. They match for GE builds today, but nothing guarantees
   it.
10. **A missing `compatibilitytools.d` crashed `proton list/prune/download`.**
    It now means "nothing installed", and `download` creates the folder.
11. **One corrupt `appmanifest` broke every command.** It is now skipped, with a
    note shown under `--verbose`.
12. **INI: a new key at the end of a file with no trailing newline was glued
    to the previous line** (`A=1K=v`). Fixed.
13. **INI: a new section in an empty file started with a blank line.** Fixed.
    Likewise, a missing global key was appended at the end of the file, inside
    the last section; it now goes before the first section header. And when a
    section appears twice with the key only in the later copy, the earlier
    copy no longer gets a second one.
14. **INI: values containing `$`** were mangled by JavaScript's
    `String.replace` (`$1`, `$&`). Go builds the line by concatenation.
15. **INI writes are atomic.** The file is written to a temp file and renamed,
    and its permissions are kept. A crash mid-write cannot truncate a config.
16. **RDR2 accepted an empty code word**, which put the player in a lobby with
    everyone else who left it blank. It is now rejected. A missing game folder
    gives a clear error instead of a crash.
17. **`launch` when Steam is not running** printed a message and exited 0. It
    now exits 2 (Steam not found) with the same hint, so scripts can notice.
18. **`update` on a dev build** said "already on the latest version". It now
    says it is a development build and shows the latest release.
19. **Self-update checks the download size** before validating and swapping
    the binary, and resolves symlinks so it replaces the real file, not the
    link.
20. **API requests time out after 15 seconds**, so a hung GitHub connection
    cannot hang the CLI.
21. **`proton prune` could delete a Proton version still in use** by a game
    steamy cannot see: a non-Steam shortcut, a game on an unplugged drive.
    Every tool mapping in `config.vdf` now counts as a user, and a selection
    is checked in full before anything is deleted.

Kept as they were, on purpose:

- The INI rules: case-insensitive matching, new keys appended at the end of
  their section (after any trailing blank line, as the original's tests
  expect), and backups named `<file>.bak.<ISO timestamp>`.
- Exit codes (usage errors exit 2, as cliffy did), command names and aliases, the `-a/--appId`, `-v/--verbose` and
  `-V/--version` flags, and the update cache file format, so the Go and Deno
  builds can share the cache.
- `proton download` takes the newest release including pre-releases, as the
  original did.

## Not ported

- `removeIniKey` (remove-ini-key.ts): no command used it in the original, so
  it was left out. It can be ported when a tweak needs to remove a key.
- Windows: every command except `update` needs Linux, and the Deno
  self-update had no Windows asset either. A Windows `.exe` is still published
  with each release, as before.

## Releasing over the Deno version

Installed Deno builds update by fetching `/releases/latest`, picking the
asset named `steamy-<os>-<arch>` and running it with `--version`. The Go
release keeps those names, and the release workflow checks them, so `steamy
update` on v0.1.x installs the Go build. Pre-release tags (`v0.2.0-rc1`) are
skipped by `/releases/latest`, so a candidate can be checked first. The Go
updater also treats `v0.2.0` as newer than `v0.2.0-rc1`.
