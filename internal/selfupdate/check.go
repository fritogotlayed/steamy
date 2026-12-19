package selfupdate

import (
	"context"
	"time"

	"github.com/fritogotlayed/steamy/internal/release"
)

// Repository is where steamy's own releases are published. They are
// variables so a fork, or the Go port while it is on trial, can point
// elsewhere at build time with -ldflags "-X ...".
var (
	RepoOwner = "fritogotlayed"
	RepoName  = "steamy"
)

// Notice describes an available update.
type Notice struct {
	CurrentVersion string
	LatestVersion  string
	ReleaseURL     string
}

// Checker decides whether to show the "new version available" notice.
type Checker struct {
	Client   *release.Client
	CacheDir string
	Current  string
	Now      func() time.Time
}

// Check returns a Notice when a newer release exists, using the cached answer
// when it is fresh. Any failure simply means no notice.
func (c Checker) Check(ctx context.Context) (*Notice, bool) {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	latest, url := "", ""
	if cached, ok := ReadCache(c.CacheDir, DefaultTTL, now()); ok {
		latest, url = cached.LatestVersion, cached.ReleaseURL
	} else {
		r, err := c.Client.Latest(ctx, RepoOwner, RepoName)
		if err != nil {
			return nil, false
		}
		latest, url = r.TagName, r.HTMLURL
		WriteCache(c.CacheDir, CacheData{LastChecked: now(), LatestVersion: latest, ReleaseURL: url})
	}
	if !IsNewer(c.Current, latest) {
		return nil, false
	}
	return &Notice{CurrentVersion: c.Current, LatestVersion: latest, ReleaseURL: url}, true
}
