package designsystem

import "testing"

func TestActivityShimmerAmount(t *testing.T) {
	if got := activityShimmerAmount(0.5, 0.5); got != 1 {
		t.Fatalf("peak %v, want 1 at the sweep center", got)
	}
	if got := activityShimmerAmount(0, 0); got != 0 {
		t.Fatalf("leading edge %v, want dark before the sweep arrives", got)
	}
	if got := activityShimmerAmount(0.68, 0.5); got <= 0 || got >= 1 {
		t.Fatalf("shoulder %v, want part of the triangular peak", got)
	}
	if got := activityShimmerAmount(10, 0.5); got != 0 {
		t.Fatalf("beyond the copies %v, want dark", got)
	}
}
