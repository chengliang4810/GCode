package designsystem

import (
	"math"
	"testing"
)

func TestSwitchThumbTravel(t *testing.T) {
	var previous float32
	for n := 0; n <= 100; n++ {
		x, y, w, h := switchThumb(float32(n) / 100)
		if x < 0 || y < 4 || x+w > 44.8 || y+h > 24.8 || x+w/2 < previous {
			t.Fatalf("thumb escaped or reversed at %d: %v %v %v %v", n, x, y, w, h)
		}
		if math.Abs(float64(w*h-24*17.6)) > .001 {
			t.Fatalf("area changed at %d", n)
		}
		if (n == 0 || n == 100) && (w != 24 || h != 17.6 || math.Abs(float64(y-5.6)) > .001) {
			t.Fatalf("wrong resting shape at %d", n)
		}
		if n == 50 && (w <= 24 || y+h/2 >= 14.4) {
			t.Fatal("missing stretch or arc")
		}
		previous = x + w/2
	}
}
