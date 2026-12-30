package lab

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/lab"
	"github.com/amberpixels/f10/cli/internal/labui"
	"github.com/amberpixels/f10/cli/internal/webui/webuitest"
)

func runSource(t *testing.T) lab.Source {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "feature")
	for name, body := range map[string]string{"before/a.txt": "a", "after/a.txt": "b"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	src, err := lab.OpenPath(dir)
	if err != nil {
		t.Fatal(err)
	}

	return src
}

// The page, the API and the Host check, through a real listener, and the
// server stops when its context ends.
func TestServe(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	out, w := io.Pipe()
	opened := make(chan string, 1)
	done := make(chan error, 1)

	go func() {
		done <- serve(ctx, w, io.Discard, runSource(t), 0, func(_ context.Context, url string) error {
			opened <- url

			return nil
		})
	}()

	url, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	url = strings.TrimSpace(url)
	if got := <-opened; got != url {
		t.Errorf("opened %q, printed %q", got, url)
	}

	for _, c := range []struct {
		path, host string
		code       int
		body       string
	}{
		{"api/runs", "", http.StatusOK, `"id":"feature"`},
		{"api/runs/feature/files", "", http.StatusOK, `"status":"modified"`},
		{"api/runs", "localhost" + url[len("http://127.0.0.1"):len(url)-1], http.StatusOK, `"id":"feature"`},
		{"api/runs", "evil.example", http.StatusForbidden, ""},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+c.path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		if c.host != "" {
			req.Host = c.host
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != c.code || !strings.Contains(string(body), c.body) {
			t.Errorf("GET /%s (host %q) = %d %.80q, want %d %q", c.path, c.host, resp.StatusCode, body, c.code, c.body)
		}
	}

	t.Run("the page", func(t *testing.T) {
		webuitest.NeedsPages(t, labui.Handler())

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `id="app"`) {
			t.Errorf("GET / = %d %.80q", resp.StatusCode, body)
		}
	})

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve after cancel = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop on cancel")
	}
}
