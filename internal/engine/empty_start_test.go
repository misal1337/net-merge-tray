package engine

import (
	"testing"

	"net-merge/internal/nics"
)

// The tray can start before Windows has any adapter up: the scheduler starts empty and the
// rescan's Update brings the adapters in.
func TestSchedulerStartsEmptyThenGetsAdapters(t *testing.T) {
	s := NewScheduler(nil)
	if n := len(s.Snapshot()); n != 0 {
		t.Fatalf("want 0 slots, got %d", n)
	}
	s.Update([]nics.Nic{nic("A", "10.0.0.1", 1), nic("B", "10.0.0.2", 1)})
	snap := s.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("want 2 slots after Update, got %d", len(snap))
	}
	for _, st := range snap {
		if !st.Present {
			t.Fatalf("%s not present", st.Name)
		}
	}
}
