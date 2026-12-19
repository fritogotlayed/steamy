### Reviewers

Thank you for contributing to the project! Your reviews are invaluable in ensuring the fixes and features you review
work as intended. We appreciate your time and effort in helping us improve the project.

- `make build` - Builds `bin/steamy` for your machine.
- `install -m 755 bin/steamy ~/.local/bin/steamy-dev` - Installs it next to your regular `steamy` so you can compare.

When reviewing pull requests, please ensure that:

- The code follows the project's coding standards and conventions.
- The code is well-documented and includes appropriate comments.
- The code is tested and passes all existing tests.
- The code does not introduce any new bugs or regressions.

A quick checklist for reviewing pull requests:

- Stash or commit any unstaged changes for any work you are doing!
- Check out the branch for the pull request and run / execute any new functionality
    - Make sure to make any backups of configuration files that are touched as part of the pull request!
- If all looks good, comment on the pull request and tag a reviewer.
- If there are any issues, comment including relevant details:
    - If it's a code or output issue, please include what appears incorrect to you and how you would like it fixed.

### Development

Install [Go](https://go.dev/dl/) (the version in `go.mod` or newer) and
[golangci-lint](https://golangci-lint.run/) v2.

| Task | Command |
|---|---|
| Run locally | `go run ./cmd/steamy [command] <args>` |
| Build | `make build` |
| All tests (race detector) | `make test` |
| One package's tests | `go test ./internal/ini/` |
| Lint | `make lint` |
| Format | `make fmt` |
| Everything CI checks | `make qa` |
| Release binaries | `make build-all` |

Conventions:

- Tests sit next to the code (`foo_test.go`) and use only the standard `testing` package.
- Tests must never touch real Steam or game files: build fixtures under `t.TempDir()`.
- User-facing failures return an `*apperr.Error` with a code and, where useful, a hint.
- Commands get their dependencies (output, prompts, HTTP, running programs) from `cli.App`, so tests can pass fakes.

See the layout in the README and the design notes in PORTING_NOTES.md.
