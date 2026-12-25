package main

import "testing"

func TestGreeting(t *testing.T) {
	if got := greeting("Ada", false); got != "Hello, Ada!" {
		t.Errorf("greeting = %q", got)
	}

	if got := greeting("  ", false); got != "Hello, world!" {
		t.Errorf("blank greeting = %q", got)
	}

	if got := greeting("Ada", true); got != "HELLO, ADA!" {
		t.Errorf("shouted greeting = %q", got)
	}
}
