//go:build unix

package daemon

import (
	"crypto/tls"
	"net"
	"os"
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

// heldRemote keeps a copy of the first listener's descriptor past its close,
// as a child process does between fork and exec.
type heldRemote struct {
	retryRemote

	held *os.File
}

func (f *heldRemote) Listen(ln net.Listener) net.Listener {
	if tcp, ok := ln.(*net.TCPListener); ok && f.held == nil {
		f.held, _ = tcp.File()
	}

	return ln
}

func (f *heldRemote) RetryTLS() (*tls.Config, string, string) {
	time.AfterFunc(50*time.Millisecond, func() { _ = f.held.Close() })

	return f.retryRemote.RetryTLS()
}

// A process spawned as the listener closes holds its port for a moment, and
// the rebind waits that out.
func TestRebindWaitsOutAHeldPort(t *testing.T) {
	t.Parallel()

	_, cert := testCert(t)
	fr := &heldRemote{}
	fr.addr, fr.on = freeAddr(t), true
	fr.next = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}

	s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild, Remote: fr, Tick: time.Hour}
	serve(t, s)

	st, err := RetryCertificate(t.Context(), s.Dir)
	if err != nil {
		t.Fatal(err)
	}

	if !st.HTTPS {
		t.Errorf("after the retry = %+v, want the listener back over HTTPS", st)
	}
}
