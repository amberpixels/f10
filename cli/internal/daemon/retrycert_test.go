//go:build unix

package daemon

import (
	"crypto/tls"
	"net"
	"testing"
	"time"
)

// retryRemote is a tlsRemote whose certificate lands only on a retry.
type retryRemote struct {
	tlsRemote

	next    *tls.Config
	retries int
}

func (f *retryRemote) RetryTLS() (*tls.Config, string, string) {
	f.mu.Lock()
	f.cfg, f.retries = f.next, f.retries+1
	f.mu.Unlock()

	return f.TLS()
}

// FT-817: RetryCertificate fetches now and rebinds the listener over HTTPS
// in the same call, with no tick in between.
func TestRetryCertificateRebindsNow(t *testing.T) {
	t.Parallel()

	addr := freeAddr(t)
	_, cert := testCert(t)
	fr := &retryRemote{
		addr: addr, on: true,
		next: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
	}

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Remote: fr, Tick: time.Hour}
	serve(t, s)

	if st := s.Status(); st.Remote.HTTPS {
		t.Fatalf("remote before the retry = %+v, want plain HTTP", st.Remote)
	}

	st, err := RetryCertificate(t.Context(), s.Dir)
	if err != nil {
		t.Fatal(err)
	}

	_, port, _ := net.SplitHostPort(addr)
	if !st.HTTPS || st.URL != "https://box.tail.ts.net:"+port+"/" || fr.retries != 1 {
		t.Errorf("after the retry = %+v after %d retries, want the https address after one", st, fr.retries)
	}
}
