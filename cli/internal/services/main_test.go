package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amberpixels/f10/cli/internal/facts"
)

// The test binary stands in for three programs, by its first argument. A
// spec's path makes it the wrapper. serve* makes it a server a service's
// command runs. starter makes it a process that starts a service and is
// then killed.
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 {
		switch arg := os.Args[1]; {
		case strings.HasSuffix(arg, "spec.json"):
			if d, err := time.ParseDuration(os.Getenv("F10_SERVICES_TEST_GRACE")); err == nil {
				StopGrace = d
			}

			code, err := Exec(context.Background(), arg, ExecOpts{
				Peers: func() map[string]int { return map[string]int{"renderer": 9100, "web": 1} },
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}

			os.Exit(code)
		case strings.HasPrefix(arg, "serve"):
			serve(arg)
		case arg == "starter":
			starter(os.Args[2], os.Args[3])
		}
	}

	os.Exit(m.Run())
}

// serve listens on $PORT and answers /up. serve-deaf ignores SIGTERM, and
// serve-away hands the listening to a child in a session of its own.
func serve(mode string) {
	if mode == "serve-away" {
		child := exec.Command(os.Args[0], "serve")
		child.Env = os.Environ()
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

		if err := child.Start(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}

		_ = child.Wait()

		os.Exit(0)
	}

	if mode == "serve-deaf" {
		signal.Ignore(syscall.SIGTERM)
	}

	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("PORT"))
	if err != nil {
		fmt.Println("cannot listen:", err)
		os.Exit(3)
	}

	fmt.Printf("listening on %s; peer %s; own %q; extra %s\n",
		os.Getenv("PORT"), os.Getenv("PORT_RENDERER"), os.Getenv("PORT_WEB"), os.Getenv("EXTRA"))

	mux := http.NewServeMux()
	mux.HandleFunc("/up", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })

	_ = http.Serve(l, mux)
}

// starter starts the web service from a registry and waits to be killed.
func starter(reg, checkout string) {
	sup := Supervisor{Reg: Registry{Dir: reg}, Wrapper: []string{os.Args[0]}}

	run, _, err := sup.Start(
		context.Background(),
		StartRequest{Service: webService(), Task: "FT-1", Checkout: checkout},
	)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	fmt.Println(run.ID)

	time.Sleep(time.Hour)
}

func webService() facts.Service {
	return facts.Service{
		Name: "web", Command: fmt.Sprintf("exec %q serve", os.Args[0]),
		PortKind: facts.PortFree, ReadyKind: facts.ReadyPort,
	}
}
