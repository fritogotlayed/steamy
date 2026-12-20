// Package version holds build metadata. The Makefile fills these in at link
// time with -ldflags "-X ...", the Go equivalent of the original's generated
// src/version.ts.
package version

var (
	// Version is the release tag, e.g. "v0.2.0". "dev" for local builds.
	Version = "dev"
	// Commit is the short git commit hash.
	Commit = "unknown"
	// BuiltAt is the build time in RFC 3339 format.
	BuiltAt = "unknown"
)

// String is the text shown by `steamy --version`.
func String() string {
	return Version + " (" + Commit + ") built at " + BuiltAt
}
