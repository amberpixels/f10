package services

import "testing"

// BenchmarkListeners times one read of the machine's listening ports, the
// number that decides whether a list keeps the last read.
func BenchmarkListeners(b *testing.B) {
	for b.Loop() {
		if _, err := Listeners(b.Context()); err != nil {
			b.Skip(err)
		}
	}
}
