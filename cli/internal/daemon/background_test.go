//go:build unix

package daemon

import (
	"errors"
	"testing"
	"time"
)

// Work that outlives its call holds a drain back, and a stop --now ends it
// before the daemon goes.
func TestBackgroundWork(t *testing.T) {
	for name, now := range map[string]bool{"a drain waits": false, "a stop now cancels": true} {
		t.Run(name, func(t *testing.T) {
			s := &Server{Dir: runDir(t), Version: "v1", Child: shellChild}
			done := serve(t, s)

			ctx, end, err := s.Background("explain")
			if err != nil {
				t.Fatal(err)
			}

			ended := make(chan struct{})

			go func() {
				// last, because the daemon may go as soon as the work has ended
				defer end()
				defer close(ended)

				if now {
					<-ctx.Done()
				} else {
					time.Sleep(200 * time.Millisecond)
				}
			}()

			s.Stop(true, false)

			if _, _, err := s.Background("explain"); !errors.Is(err, ErrStopping) {
				t.Errorf("work taken during a drain: %v", err)
			}

			if now {
				s.Stop(false, false)
			}

			if err := <-done; err != nil {
				t.Fatal(err)
			}

			select {
			case <-ended:
			default:
				t.Error("the daemon went before its work ended")
			}

			if !now && ctx.Err() == nil {
				t.Error("the context outlives the daemon")
			}
		})
	}
}
