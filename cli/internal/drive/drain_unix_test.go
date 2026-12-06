//go:build unix

package drive

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// Unwatching ends the goroutine that ranges over the drain channel, so a
// drive leaves nothing behind once it returns.
func TestUnwatchEndsTheDrainLoop(t *testing.T) {
	drain, unwatch := WatchDrain(true)

	done := make(chan struct{})

	go func() {
		defer close(done)

		for range drain {
		}
	}()

	unwatch()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the drain loop still runs after unwatch")
	}
}

// A nudge reaches a watching drive, and one landing after unwatch is
// dropped: an exiting drive must not die to SIGUSR2's default action.
func TestNudgeAfterUnwatchIsIgnored(t *testing.T) {
	nudged, unwatch := WatchNudge(true)

	if err := syscall.Kill(os.Getpid(), syscall.SIGUSR2); err != nil {
		t.Fatal(err)
	}

	select {
	case <-nudged:
	case <-time.After(time.Second):
		t.Fatal("the nudge never reached the channel")
	}

	unwatch()

	if err := syscall.Kill(os.Getpid(), syscall.SIGUSR2); err != nil {
		t.Fatal(err)
	}

	// the process would be gone by now under the default action
	time.Sleep(50 * time.Millisecond)
}

// A nudge ends a wait long before its deadline, with no file written.
func TestWakeReturnsOnANudge(t *testing.T) {
	nudge := make(chan os.Signal, 1)
	in := &DriveInput{}
	in.StateDir, in.WakeStep, in.Nudged = t.TempDir(), time.Hour, nudge

	go func() {
		time.Sleep(20 * time.Millisecond)
		nudge <- syscall.SIGUSR2
	}()

	started := time.Now()
	if err := in.Wake(t.Context(), 5*time.Second); err != nil {
		t.Fatal(err)
	}

	if took := time.Since(started); took > time.Second {
		t.Errorf("wake took %s with a nudge after 20ms", took)
	}
}
