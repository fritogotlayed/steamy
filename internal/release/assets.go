package release

import "strings"

// knownArches are the architecture markers GE-Proton uses in tarball names.
var knownArches = []string{"x86_64", "aarch64"}

// Arch converts a Go GOARCH value to the name release assets use.
func Arch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	default:
		return goarch
	}
}

func hasArchMarker(name string) bool {
	for _, a := range knownArches {
		if strings.HasSuffix(name, "-"+a+".tar.gz") {
			return true
		}
	}
	return false
}

// SelectProtonTarball picks the Proton tarball for arch from a release's assets.
//
// GE-Proton's asset naming has changed over time:
//   - Through GE-Proton11-2: a single <tag>.tar.gz (x86_64 only).
//   - GE-Proton11-3: <tag>.tar.gz (x86_64) plus <tag>-aarch64.tar.gz.
//   - GE-Proton11-4 onward: <tag>-x86_64.tar.gz and <tag>-aarch64.tar.gz.
func SelectProtonTarball(assets []Asset, tag, arch string) (Asset, bool) {
	var tarballs []Asset
	for _, a := range assets {
		if strings.HasSuffix(a.Name, ".tar.gz") {
			tarballs = append(tarballs, a)
		}
	}
	if len(tarballs) == 0 {
		return Asset{}, false
	}
	find := func(match func(string) bool) (Asset, bool) {
		for _, a := range tarballs {
			if match(a.Name) {
				return a, true
			}
		}
		return Asset{}, false
	}
	exactly := func(name string) func(string) bool { return func(s string) bool { return s == name } }

	// Multi-architecture releases: never fall back to another architecture's
	// build, or the download "succeeds" and the game fails at launch.
	if _, multi := find(hasArchMarker); multi {
		if a, ok := find(exactly(tag + "-" + arch + ".tar.gz")); ok {
			return a, true
		}
		if a, ok := find(func(s string) bool { return strings.HasSuffix(s, "-"+arch+".tar.gz") }); ok {
			return a, true
		}
		// Hybrid releases name the x86_64 build after the tag alone.
		if arch == "x86_64" {
			return find(exactly(tag + ".tar.gz"))
		}
		return Asset{}, false
	}

	// Legacy single-architecture releases carry no marker at all.
	if len(tarballs) == 1 {
		return tarballs[0], true
	}
	return find(exactly(tag + ".tar.gz"))
}

// ChecksumAssetName returns the name of the .sha512sum file GE-Proton
// publishes next to a tarball.
func ChecksumAssetName(tarball string) string {
	return ExtractedDirName(tarball) + ".sha512sum"
}

// ExtractedDirName returns the directory a GE-Proton tarball unpacks to: its
// name without ".tar.gz".
func ExtractedDirName(tarball string) string {
	return strings.TrimSuffix(tarball, ".tar.gz")
}
