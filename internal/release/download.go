package release

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Download streams url into w and returns the SHA-512 of what it wrote, so
// the caller can check it without reading the file again. progress, if not
// nil, is called with the running byte count.
//
// Unlike the original, a non-200 response is an error: before, an HTML error
// page could be saved as the "tarball" and fail later in tar.
func Download(ctx context.Context, client *http.Client, url string, w io.Writer, progress func(written int64)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "steamy")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", url, resp.Status)
	}

	hash := sha512.New()
	// io.MultiWriter fans each write out to the file and the hash at once.
	dst := io.MultiWriter(w, hash)
	if progress != nil {
		dst = io.MultiWriter(dst, &progressWriter{report: progress})
	}
	if _, err := io.Copy(dst, resp.Body); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// DownloadToTemp downloads url into a new temporary file in dir (named from
// pattern, as in os.CreateTemp) and returns its path and SHA-512. On error
// no file is left behind; on success the caller owns, and must remove, it.
func DownloadToTemp(ctx context.Context, client *http.Client, url, dir, pattern string, progress func(written int64)) (path, sum string, err error) {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", "", err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	sum, err = Download(ctx, client, url, tmp, progress)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", "", err
	}
	return tmp.Name(), sum, nil
}

type progressWriter struct {
	total  int64
	report func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.total += int64(len(b))
	p.report(p.total)
	return len(b), nil
}

// FetchChecksum downloads a "<hex digest>  <file name>" checksum file and
// returns the digest.
func FetchChecksum(ctx context.Context, client *http.Client, url string) (string, error) {
	var sb strings.Builder
	if _, err := Download(ctx, client, url, &sb, nil); err != nil {
		return "", err
	}
	fields := strings.Fields(sb.String())
	if len(fields) == 0 {
		return "", fmt.Errorf("checksum file %s is empty", url)
	}
	return strings.ToLower(fields[0]), nil
}
