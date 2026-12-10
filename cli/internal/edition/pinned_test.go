package edition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// release serves one binary and a checksums.txt whose sum is sum ("" for the
// real one), counting the requests.
func release(t *testing.T, sum string, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	body := []byte("#!/bin/sh\necho pinned\n")
	if sum == "" {
		h := sha256.Sum256(body)
		sum = hex.EncodeToString(h[:])
	}

	asset := fmt.Sprintf("f10_1.2.3_%s_%s", runtime.GOOS, runtime.GOARCH)

	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)

		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}

		switch r.URL.Path {
		case "/" + asset:
			_, _ = w.Write(body)
		case "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", sum, asset)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, &hits
}

func TestPinnedBinary(t *testing.T) {
	t.Parallel()

	t.Run("downloads, checks and caches it in the shim's slot", func(t *testing.T) {
		t.Parallel()

		srv, hits := release(t, "", http.StatusOK)
		cache := t.TempDir()

		bin, err := PinnedBinary(context.Background(), srv.Client(), srv.URL, "1.2.3", cache)
		if err != nil {
			t.Fatal(err)
		}

		if bin != filepath.Join(cache, "f10-1.2.3") {
			t.Errorf("bin = %s, want the shim's f10-<version> slot", bin)
		}

		if info, err := os.Stat(bin); err != nil || info.Mode().Perm()&0o100 == 0 {
			t.Fatalf("not an executable: %v %v", info, err)
		}

		before := hits.Load()
		if _, err := PinnedBinary(context.Background(), srv.Client(), srv.URL, "1.2.3", cache); err != nil {
			t.Fatal(err)
		}

		if hits.Load() != before {
			t.Error("a cached binary was downloaded again")
		}
	})

	t.Run("a checksum mismatch caches nothing", func(t *testing.T) {
		t.Parallel()

		srv, _ := release(t, strings.Repeat("0", 64), http.StatusOK)
		cache := t.TempDir()

		_, err := PinnedBinary(context.Background(), srv.Client(), srv.URL, "1.2.3", cache)
		if err == nil || !strings.Contains(err.Error(), "does not match checksums.txt") {
			t.Fatalf("err = %v", err)
		}

		if entries, _ := os.ReadDir(cache); len(entries) != 0 {
			t.Errorf("left %v in the cache", entries)
		}
	})

	t.Run("a missing release names the status", func(t *testing.T) {
		t.Parallel()

		srv, _ := release(t, "", http.StatusNotFound)

		_, err := PinnedBinary(context.Background(), srv.Client(), srv.URL, "1.2.3", t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestOlderRelease(t *testing.T) {
	t.Parallel()

	cases := []struct {
		a, b string
		want bool
	}{
		{"0.77.0", "0.100.0", true},
		{"0.100.0", "0.100.0", false},
		{"1.0.0", "0.100.0", false},
		{"devel abc", "0.100.0", false},
	}

	for _, c := range cases {
		if got := OlderRelease(c.a, c.b); got != c.want {
			t.Errorf("OlderRelease(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
