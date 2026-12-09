package desktop

import (
	"math"
	"testing"
	"time"
)

// Spring motion: the critically damped glide approaches its target without
// passing it and without reversing, and a target that changes mid-flight keeps
// the position and velocity it had instead of restarting from zero.
func TestGlideApproachesWithoutOvershootOrReversal(t *testing.T) {
	var g glide
	const frame = float32(1.0 / 60)
	var last float32
	var lastVelocity float32
	for i := 0; i < 120; i++ {
		g.advance(1, frame, float32((300 * time.Millisecond).Seconds()))
		if g.value < last-1e-6 {
			t.Fatalf("frame %d went backwards: %g then %g", i, last, g.value)
		}
		if g.value > 1+1e-4 {
			t.Fatalf("frame %d overshot the target: %g", i, g.value)
		}
		if g.velocity < -1e-6 {
			t.Fatalf("frame %d reversed while approaching: velocity %g", i, g.velocity)
		}
		last, lastVelocity = g.value, g.velocity
	}
	if last < 0.99 {
		t.Fatalf("the spring did not arrive: %g", last)
	}
	if math.Abs(float64(lastVelocity)) > 0.01 {
		t.Fatalf("the spring arrived still moving at %g", lastVelocity)
	}
}

func TestGlideKeepsItsMomentumWhenTheTargetMoves(t *testing.T) {
	var g glide
	const frame = float32(1.0 / 60)
	for i := 0; i < 6; i++ {
		g.advance(1, frame, 0.3)
	}
	moved, speed := g.value, g.velocity
	if moved <= 0 || speed <= 0 {
		t.Fatalf("the spring should be travelling toward 1, got value %g velocity %g", moved, speed)
	}
	g.advance(0, 0, 0.3)
	if math.Abs(float64(g.value-moved)) > 1e-6 {
		t.Fatalf("retargeting jumped the position from %g to %g", moved, g.value)
	}
	if math.Abs(float64(g.velocity-speed)) > 1e-6 {
		t.Fatalf("retargeting reset the velocity from %g to %g", speed, g.velocity)
	}
	// It keeps going the old way for a moment, then turns without a jump.
	previousValue := g.value
	var turned bool
	for i := 0; i < 120; i++ {
		g.advance(0, frame, 0.3)
		if math.Abs(float64(g.value-previousValue)) > 0.25 {
			t.Fatalf("position jumped from %g to %g", previousValue, g.value)
		}
		previousValue = g.value
		if g.velocity < 0 {
			turned = true
		}
	}
	if !turned {
		t.Fatal("the spring never reversed toward the new target")
	}
}
