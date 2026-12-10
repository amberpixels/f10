package edition

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ReleaseRepoEnv names the repo whose releases the shim and PinnedBinary
// download from, as the shim reads it.
const ReleaseRepoEnv = "F10_RELEASE_REPO"

// FirstManifestRelease is the first release that builds an edition from a
// manifest and carries its own plugin source, so no pin may go below it.
const FirstManifestRelease = "0.100.0"

// IsRelease reports whether v is a release version, X.Y.Z.
func IsRelease(v string) bool { return releaseRe.MatchString(v) }

// OlderRelease reports whether release a comes before release b. A version
// that is not a release orders as neither.
func OlderRelease(a, b string) bool {
	x, okA := releaseParts(a)
	y, okB := releaseParts(b)

	if !okA || !okB {
		return false
	}

	for i := range x {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}

	return false
}

func releaseParts(v string) ([3]int, bool) {
	var out [3]int

	if !IsRelease(v) {
		return out, false
	}

	for i, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}

		out[i] = n
	}

	return out, true
}

// ReleaseBase is the url a release's assets live under, as the shim builds it.
func ReleaseBase(repo, version string) string {
	if repo == "" {
		repo = "amberpixels/f10"
	}

	return "https://github.com/" + repo + "/releases/download/cli/v" + version
}

// PinnedBinary is the path of release version's binary in cache, the slot the
// shim keeps it in (f10-<version>). A missing one is downloaded from base
// and checked against the release's checksums.txt, as the shim does, so the
// two share the slot and neither trusts an unchecked binary.
func PinnedBinary(ctx context.Context, client *http.Client, base, version, cache string) (string, error) {
	bin := filepath.Join(cache, DefaultName+"-"+version)
	if info, err := os.Stat(bin); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o100 != 0 {
		return bin, nil
	}

	asset := fmt.Sprintf("%s_%s_%s_%s", DefaultName, version, runtime.GOOS, runtime.GOARCH)

	data, err := fetch(ctx, client, base+"/"+asset)
	if err != nil {
		return "", err
	}

	sums, err := fetch(ctx, client, base+"/checksums.txt")
	if err != nil {
		return "", err
	}

	want, ok := checksumOf(sums, asset)
	if !ok {
		return "", fmt.Errorf("%s/checksums.txt lists no %s", base, asset)
	}

	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("%s does not match checksums.txt; not running it", asset)
	}

	if err := os.MkdirAll(cache, 0o750); err != nil {
		return "", err
	}

	// written beside its slot and renamed in, so a shim never runs half a file
	tmp, err := os.CreateTemp(cache, ".download.")
	if err != nil {
		return "", err
	}

	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}

	if err := tmp.Close(); err != nil {
		return "", err
	}

	if err := os.Chmod(tmp.Name(), 0o755); err != nil { //nolint:gosec // an executable, checked above
		return "", err
	}

	if err := os.Rename(tmp.Name(), bin); err != nil {
		return "", err
	}

	return bin, nil
}

func fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}

	return io.ReadAll(resp.Body)
}

// checksumOf is asset's sum in a sha256sum listing.
func checksumOf(sums []byte, asset string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return f[0], true
		}
	}

	return "", false
}
