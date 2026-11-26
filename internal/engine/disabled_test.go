package engine

import (
	"testing"

	"net-merge/internal/nics"
)

func TestDisabledAdapterGetsNoFlows(t *testing.T) {
	s := NewScheduler([]nics.Nic{nic("A", "10.0.0.1", 1), nic("B", "10.0.0.2", 1)})
	s.SetDisabled("B", true)
	for i := 0; i < 50; i++ {
		sl := s.Acquire(nil)
		if sl == nil || sl.Name != "A" {
			t.Fatalf("pick %d: got %v, want A only", i, sl)
		}
		s.Release(sl)
	}
	for _, st := range s.Snapshot() {
		if st.Disabled != (st.Name == "B") {
			t.Errorf("%s: Disabled = %v", st.Name, st.Disabled)
		}
	}
	s.SetDisabled("B", false)
	seenB := false
	for i := 0; i < 50 && !seenB; i++ {
		sl := s.Acquire(nil)
		seenB = sl.Name == "B"
		s.Release(sl)
	}
	if !seenB {
		t.Fatal("B should get flows again once enabled")
	}
	if len(s.Disabled()) != 0 {
		t.Fatalf("Disabled() = %v, want none", s.Disabled())
	}
}
