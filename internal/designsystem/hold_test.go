package designsystem

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestHoldDeleteRequiresContinuousPress(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		calls := 0
		disabled, shown := ui.NewSignal(false), ui.NewSignal(true)
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Padding(10)).Children(func() {
				ui.Show(shown.Get, func() {
					HoldDelete("Delete", disabled.Get, func() { calls++ })
				})
				ui.Button("Cancel")
			})
		}, 300, 140)
		tt.SetReduceMotion(reduce)
		r, ok := tt.Find("Delete")
		if !ok {
			t.Fatal("missing named delete button")
		}
		at := r.Center()
		const frame = 16 * time.Millisecond
		pressed := tt.Now()
		tt.Press(at, 0)
		tt.Advance(DeleteHold - time.Millisecond - tt.Now().Sub(pressed) - frame)
		if elapsed := tt.Now().Sub(pressed); elapsed != 1999*time.Millisecond {
			t.Fatalf("early release after %v", elapsed)
		}
		tt.Release(at)
		tt.Advance(deleteReset)
		tt.Press(at, 0)
		tt.Advance(300 * time.Millisecond)
		tt.MoveTo(ui.Point{X: 290, Y: 130})
		tt.MoveTo(at)
		tt.Advance(DeleteHold)
		tt.Release(at)
		tt.Press(at, 0)
		tt.Advance(time.Second)
		tt.SetFocused(false)
		tt.Advance(DeleteHold)
		tt.SetFocused(true)
		tt.Release(at)
		tt.Press(at, 0)
		disabled.Set(true)
		tt.Frame()
		disabled.Set(false)
		tt.Advance(DeleteHold)
		tt.Release(at)
		tt.Press(at, 0)
		shown.Set(false)
		tt.Frame()
		tt.Advance(DeleteHold)
		tt.Release(at)
		shown.Set(true)
		tt.Frame()
		if calls != 0 {
			t.Fatalf("short, exited, unfocused, disabled or unmounted press submitted %d times (reduced %t)", calls, reduce)
		}
		tt.Press(at, 0)
		tt.Advance(1800 * time.Millisecond)
		if calls != 0 {
			t.Fatal("submitted early")
		}
		tt.Advance(250 * time.Millisecond)
		if calls != 1 {
			t.Fatalf("no submit after 2s (reduced %t)", reduce)
		}
		tt.Advance(DeleteHold)
		tt.Release(at)
		if calls != 1 {
			t.Fatal("continued press or release submitted twice")
		}
		tt.Close()
	}
}

func TestHoldDeleteKeyboardCancelAndRepeat(t *testing.T) {
	for _, key := range []ui.Key{ui.KeySpace, ui.KeyEnter} {
		calls := 0
		tt := ui.NewTester(func() {
			HoldDelete("Delete", nil, func() { calls++ })
			ui.Button("Cancel")
		}, 300, 120)
		if err := tt.Focus("Delete"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, key)
		tt.KeyPress(0, key)
		tt.Advance(time.Second)
		if err := tt.Focus("Cancel"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(DeleteHold)
		tt.KeyRelease(0, key)
		if calls != 0 {
			t.Fatalf("key %v submitted after losing focus", key)
		}
		if err := tt.Focus("Delete"); err != nil {
			t.Fatal(err)
		}
		tt.KeyPress(0, key)
		tt.Advance(time.Second)
		tt.KeyRepeat(0, key)
		tt.Advance(time.Second)
		tt.KeyRelease(0, key)
		if calls != 1 {
			t.Fatalf("key %v submitted %d times", key, calls)
		}
		tt.Close()
	}
}

func TestHoldDeleteEnterCanceledOnWindowBlur(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		calls := 0
		tt := ui.NewTester(func() { HoldDelete("Delete", nil, func() { calls++ }) }, 300, 120)
		tt.SetReduceMotion(reduce)
		if err := tt.Focus("Delete"); err != nil {
			t.Fatal(err)
		}
		tt.KeyPress(0, ui.KeyEnter)
		tt.Advance(450 * time.Millisecond)
		tt.SetFocused(false)
		tt.Advance(DeleteHold)
		tt.SetFocused(true)
		if calls != 0 {
			t.Fatalf("blur submitted a deletion (reduce %t)", reduce)
		}
		tt.KeyPress(0, ui.KeyEnter)
		tt.Advance(DeleteHold + time.Millisecond*100)
		tt.KeyRelease(0, ui.KeyEnter)
		if calls != 1 {
			t.Fatalf("fresh press submitted %d times", calls)
		}
		tt.Close()
	}
}
