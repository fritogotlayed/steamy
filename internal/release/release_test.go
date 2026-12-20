package release

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func makeAsset(name string) Asset {
	return Asset{Name: name, ContentType: "application/octet-stream", BrowserDownloadURL: "https://example.com/" + name, Size: 100}
}

// Ported from asset-selection.test.ts.
func TestSelectProtonTarball(t *testing.T) {
	perArch := []Asset{
		makeAsset("GE-Proton11-6-aarch64.sha512sum"), makeAsset("GE-Proton11-6-aarch64.tar.gz"),
		makeAsset("GE-Proton11-6-x86_64.sha512sum"), makeAsset("GE-Proton11-6-x86_64.tar.gz"),
	}
	hybrid := []Asset{
		makeAsset("GE-Proton11-3-aarch64.tar.gz"), makeAsset("GE-Proton11-3.sha512sum"), makeAsset("GE-Proton11-3.tar.gz"),
	}
	tests := []struct {
		name   string
		assets []Asset
		tag    string
		arch   string
		want   string // "" means no match
	}{
		{"single tarball among mixed assets", []Asset{makeAsset("GE-Proton10-34.sha512sum"), makeAsset("GE-Proton10-34.tar.gz")}, "GE-Proton10-34", "x86_64", "GE-Proton10-34.tar.gz"},
		{"single tarball even if name does not match tag", []Asset{makeAsset("some-other-name.sha512sum"), makeAsset("some-other-name.tar.gz")}, "GE-Proton10-34", "x86_64", "some-other-name.tar.gz"},
		{"prefers tag-matching tarball", []Asset{makeAsset("unrelated.tar.gz"), makeAsset("GE-Proton10-34.tar.gz")}, "GE-Proton10-34", "x86_64", "GE-Proton10-34.tar.gz"},
		{"no tarballs", []Asset{makeAsset("GE-Proton10-34.sha512sum"), makeAsset("GE-Proton10-34.sig")}, "GE-Proton10-34", "x86_64", ""},
		{"empty assets", nil, "GE-Proton10-34", "x86_64", ""},
		{"multiple tarballs and none match tag", []Asset{makeAsset("foo.tar.gz"), makeAsset("bar.tar.gz")}, "GE-Proton10-34", "x86_64", ""},
		{"per-arch x86_64", perArch, "GE-Proton11-6", "x86_64", "GE-Proton11-6-x86_64.tar.gz"},
		{"per-arch aarch64", perArch, "GE-Proton11-6", "aarch64", "GE-Proton11-6-aarch64.tar.gz"},
		{"per-arch no build for arch", perArch, "GE-Proton11-6", "riscv64", ""},
		{"arch suffix when tag prefix differs", []Asset{makeAsset("proton-ge-aarch64.tar.gz"), makeAsset("proton-ge-x86_64.tar.gz")}, "GE-Proton11-6", "x86_64", "proton-ge-x86_64.tar.gz"},
		{"hybrid falls back to bare tag for x86_64", hybrid, "GE-Proton11-3", "x86_64", "GE-Proton11-3.tar.gz"},
		{"hybrid suffixed build for aarch64", hybrid, "GE-Proton11-3", "aarch64", "GE-Proton11-3-aarch64.tar.gz"},
		{"hybrid never hands another arch the bare build", []Asset{makeAsset("GE-Proton11-3-aarch64.tar.gz"), makeAsset("GE-Proton11-3.tar.gz")}, "GE-Proton11-3", "riscv64", ""},
		{"lone build for another arch ignored", []Asset{makeAsset("GE-Proton11-6-aarch64.tar.gz")}, "GE-Proton11-6", "x86_64", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := SelectProtonTarball(tt.assets, tt.tag, tt.arch)
			if tt.want == "" {
				if ok {
					t.Errorf("got %s, want no match", got.Name)
				}
				return
			}
			if !ok || got.Name != tt.want {
				t.Errorf("got %q (ok=%v), want %q", got.Name, ok, tt.want)
			}
		})
	}
}

func TestArchAndChecksumName(t *testing.T) {
	if Arch("amd64") != "x86_64" || Arch("arm64") != "aarch64" || Arch("riscv64") != "riscv64" {
		t.Error("Arch mapping wrong")
	}
	if got := ChecksumAssetName("GE-Proton11-6-x86_64.tar.gz"); got != "GE-Proton11-6-x86_64.sha512sum" {
		t.Errorf("ChecksumAssetName() = %s", got)
	}
}

func TestClientLatestAndNewest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent")
		}
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprint(w, `{"tag_name":"v1.2.3","html_url":"https://x/v1.2.3","published_at":"2026-01-01T00:00:00Z","assets":[{"name":"a","browser_download_url":"u","size":3}]}`)
		case "/repos/o/r/releases":
			fmt.Fprint(w, `[{"tag_name":"old","published_at":"2026-01-01T00:00:00Z"},{"tag_name":"new","published_at":"2026-03-01T00:00:00Z"},{"tag_name":"mid","published_at":"2026-02-01T00:00:00Z"}]`)
		case "/repos/o/empty/releases":
			fmt.Fprint(w, `[]`)
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	ctx := context.Background()

	r, err := c.Latest(ctx, "o", "r")
	if err != nil || r.TagName != "v1.2.3" || len(r.Assets) != 1 {
		t.Fatalf("Latest() = %+v, %v", r, err)
	}
	if a, ok := r.FindAsset("a"); !ok || a.Size != 3 {
		t.Errorf("FindAsset() = %+v, %v", a, ok)
	}

	r, err = c.Newest(ctx, "o", "r")
	if err != nil || r.TagName != "new" {
		t.Errorf("Newest() = %+v, %v; want tag new", r, err)
	}
	if _, err := c.Newest(ctx, "o", "empty"); err == nil {
		t.Error("Newest() on a repo with no releases should fail")
	}
	if _, err := c.Latest(ctx, "o", "missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("Latest() on 404 error = %v", err)
	}
}

func TestDownloadAndChecksum(t *testing.T) {
	payload := strings.Repeat("proton", 1000)
	sum := sha512.Sum512([]byte(payload))
	digest := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file":
			fmt.Fprint(w, payload)
		case "/file.sha512sum":
			fmt.Fprintf(w, "%s  file\n", strings.ToUpper(digest))
		case "/empty.sha512sum":
			fmt.Fprint(w, "  \n")
		default:
			http.Error(w, "gone", http.StatusGone)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	var sb strings.Builder
	var last int64
	got, err := Download(ctx, srv.Client(), srv.URL+"/file", &sb, func(n int64) { last = n })
	if err != nil {
		t.Fatal(err)
	}
	if got != digest || sb.String() != payload || last != int64(len(payload)) {
		t.Errorf("Download() digest/payload/progress mismatch: %s %d", got, last)
	}

	want, err := FetchChecksum(ctx, srv.Client(), srv.URL+"/file.sha512sum")
	if err != nil || want != digest {
		t.Errorf("FetchChecksum() = %s, %v", want, err)
	}

	// An empty checksum file must not count as a match for anything.
	if got, err := FetchChecksum(ctx, srv.Client(), srv.URL+"/empty.sha512sum"); err == nil {
		t.Errorf("FetchChecksum(empty) = %q, want an error", got)
	}

	if _, err := Download(ctx, srv.Client(), srv.URL+"/missing", &sb, nil); err == nil {
		t.Error("Download() should fail on a non-200 response")
	}
}
