package main

import (
	"slices"
	"testing"
)

func TestSaveMovesTheCount(t *testing.T) {
	st := newStore()
	st.save("work", "a")

	if got := st.changed(map[string]int{}); !slices.Equal(got, []string{"work"}) {
		t.Fatalf("changed = %v", got)
	}

	if got := st.changed(map[string]int{"work": 1}); len(got) != 0 {
		t.Fatalf("changed after sync = %v", got)
	}
}

func TestRemoveMovesTheCount(t *testing.T) {
	st := newStore()
	st.save("work", "a")
	st.save("work", "b")

	if !st.remove("work", 0) {
		t.Fatal("remove found nothing")
	}

	if got := st.changed(map[string]int{"work": 2}); !slices.Equal(got, []string{"work"}) {
		t.Fatalf("changed = %v", got)
	}
}

func TestReconcile(t *testing.T) {
	st := newStore()
	st.save("work", "a")
	st.noteCount["work"] = 7
	st.reconcile()

	if st.noteCount["work"] != 1 {
		t.Fatalf("count = %d", st.noteCount["work"])
	}
}
