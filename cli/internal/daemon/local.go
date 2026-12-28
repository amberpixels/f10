//go:build unix

package daemon

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"
)

// localServer is the loopback listener once f10 dashboard asked for it.
type localServer struct {
	addr string
	srv  *http.Server
}

// openDashboard binds the loopback listener on the first ask and returns
// its address with a code to sign a browser in. A machine that never asks
// gains no listener, and a bind that fails leaves the daemon as it was: the
// reason comes back, logged once.
func (s *Server) openDashboard() (string, string, string) {
	if s.Local == nil {
		return "", "", "this daemon serves no web client"
	}

	s.lmu.Lock()
	defer s.lmu.Unlock()

	if s.local == nil {
		l, err := s.listenLocal()
		if err != nil {
			if why := err.Error(); why != s.localWhy {
				s.Log.Printf("local listener down: %s", why)
				s.localWhy = why
			}

			return "", "", err.Error()
		}

		s.local, s.localWhy = l, ""
		s.Log.Printf("local listener on http://%s/", l.addr)
	}

	code, err := s.Local.Code()
	if err != nil {
		return "", "", err.Error()
	}

	return s.local.addr, code, ""
}

// listenLocal serves the API and the web client on 127.0.0.1, on the port
// Local names. When another program holds that port it takes a free one,
// since the address is asked over the socket and nothing else needs it.
func (s *Server) listenLocal() (*localServer, error) {
	listen := func(port int) (net.Listener, error) {
		return (&net.ListenConfig{}).Listen(s.ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}

	ln, err := listen(s.Local.Port())
	if errors.Is(err, syscall.EADDRINUSE) {
		ln, err = listen(0)
	}

	if err != nil {
		return nil, fmt.Errorf("listening on 127.0.0.1: %w", err)
	}

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()

		return nil, fmt.Errorf("listening on %s, not TCP", ln.Addr())
	}

	h := s.Local.Handler(s.api, addr.Port)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(withLoopback(r.Context())))
		}),
		ReadHeaderTimeout: callTimeout,
		IdleTimeout:       time.Minute,
	}

	go func() { _ = srv.Serve(ln) }()

	return &localServer{addr: addr.String(), srv: srv}, nil
}

// closeLocal ends the loopback listener with the daemon.
func (s *Server) closeLocal() {
	s.lmu.Lock()
	l := s.local
	s.local = nil
	s.lmu.Unlock()

	if l != nil {
		_ = l.srv.Close()
	}
}
