// Package selfupdate checks for new steamy releases and replaces the running
// binary with a newer one.
package selfupdate

import (
	"regexp"
	"strconv"
)

// SemVer is a major.minor.patch version.
type SemVer struct{ Major, Minor, Patch int }

var (
	semverRe     = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)
	prereleaseRe = regexp.MustCompile(`(?i)^v?\d+\.\d+\.\d+-(rc|alpha|beta|pre)`)
)

// isPrerelease reports whether a version is a release candidate or similar,
// such as "v0.2.0-rc1". Git-describe suffixes ("-3-gabc123") do not count.
func isPrerelease(s string) bool { return prereleaseRe.MatchString(s) }

// ParseSemver reads the leading version from strings such as "v1.2.3" or
// git-describe output like "v0.1.6-1-g07d4545".
func ParseSemver(s string) (SemVer, bool) {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return SemVer{}, false
	}
	// The regexp guarantees digits, so Atoi only fails on absurdly long
	// numbers; treat that as unparseable.
	var v [3]int
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return SemVer{}, false
		}
		v[i] = n
	}
	return SemVer{v[0], v[1], v[2]}, true
}

// IsNewer reports whether latest is a newer version than current. Unparseable
// versions (such as "dev") never compare as newer.
func IsNewer(current, latest string) bool {
	cur, ok1 := ParseSemver(current)
	lat, ok2 := ParseSemver(latest)
	if !ok1 || !ok2 {
		return false
	}
	if lat.Major != cur.Major {
		return lat.Major > cur.Major
	}
	if lat.Minor != cur.Minor {
		return lat.Minor > cur.Minor
	}
	if lat.Patch != cur.Patch {
		return lat.Patch > cur.Patch
	}
	// Same numbers: the final release is newer than its release candidates,
	// so people testing v0.2.0-rc1 are offered v0.2.0.
	return isPrerelease(current) && !isPrerelease(latest)
}
