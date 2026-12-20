## Release Process

1. Checkout main and ensure you are sync'd with origin main
2. Run `git tag -a v0.0.0` and `git push --tags`
3. GitHub Actions handles QA, build, and release automatically

Tags with a suffix (`v0.2.0-rc1`) are published as pre-releases. Installed
copies of steamy only ever update to full releases, so a release candidate is a
safe way to check a build before everyone gets it.

The release must keep these asset names: `steamy-linux-x86_64`,
`steamy-linux-arm64`, `steamy-mac-x86_64`, `steamy-mac-arm64`. Every
installed steamy, Deno builds included, downloads its update by those names
and runs it with `--version` before swapping it in. The release workflow
checks this.

To add custom notes, edit the release in the GitHub UI after the workflow completes.

## v0.2.0: the Go rewrite (draft)

Steamy is now written in Go. Running `steamy update` on v0.1.x installs it.
Commands, flags, aliases and exit codes are the same, with these changes:

**New**
- Works with flatpak Steam as well as native Steam. When both are installed,
  the one Steam last ran from is used; choose with `--steam native|flatpak` or
  `STEAMY_STEAM_INSTALL`, or point `STEAMY_STEAM_ROOT` at a custom location.
- Games are found in every Steam library, not only the main one.
- `proton download` verifies the download against GE-Proton's sha512 checksum
  (and says so when a release publishes none).
- Releases include a `SHA256SUMS` file.

**Changed**
- `launch` exits with code 2 when Steam is not running (it exited 0).
- `proton prune` no longer offers the Proton version Steam uses by default for
  all titles, and `proton list` shows it as "Steam default (all other titles)".
- `proton prune` also keeps versions forced on games steamy cannot see:
  non-Steam games, games on an unplugged drive, or games uninstalled since.
- `update` on a locally built binary says it is a development build.

**Fixed**
- Abiotic Factor tweaks crashed when the game's `Config/Windows` folder did not
  exist yet.
- `proton download` downloaded GE-Proton 11-4 and later again on every run.
- `proton download` could save an HTTP error page as the tarball, and an
  interrupted extraction left a half-installed Proton behind.
- `proton list/prune/download` failed when `compatibilitytools.d` did not exist.
- One corrupt app manifest no longer breaks every command.
- Settings file edits are safer: no key glued onto the last line, `$` in values
  kept literally, and atomic writes.

The full list, with the reasoning, is in PORTING_NOTES.md.
