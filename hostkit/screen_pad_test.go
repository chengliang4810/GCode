package hostkit

import (
	"reflect"
	"strings"
	"testing"
)

func TestScreenKeyboardCommit(t *testing.T) {
	var p ScreenPad
	p.Key("text", "你")
	p.Key("text", "好🙂\r\nA\t")
	p.Key("backspace", "")
	long := strings.Repeat("中", 342)
	p.Key("text", long)
	want := []string{"text", "enter", "text", "tab", "backspace", "text", "text"}
	var got []string
	for _, a := range p.pending {
		got = append(got, a.Action)
	}
	if !reflect.DeepEqual(got, want) || p.pending[0].Text != "你好🙂" || p.pending[2].Text != "A" ||
		len(p.pending[5].Text) != 1023 || p.pending[5].Text+p.pending[6].Text != long {
		t.Fatalf("unexpected keyboard sequence %v", got)
	}
}

func TestScreenPad(t *testing.T) {
	tests := []struct {
		name    string
		pointer bool
		events  []contact
		actions []string
	}{
		{"tap", false, []contact{{25, 75, 0, 0}}, []string{"click"}},
		{"black bar", false, []contact{{25, 10, 0, 0}}, nil},
		{"pointer uses black bars", true, []contact{{25, 10, 0, 0}}, []string{"click"}},
		{"two finger right", false, []contact{{25, 75, 0, 0}, {40, 80, 30, 10}, {20, 75, 0, 80}}, []string{"right"}},
		{"scroll", true, []contact{{25, 75, 40, 0}, {26, 50, 42, 15}, {24, 25, 41, 25}, {26, 20, 0, 35}}, []string{"wheel"}},
		{"pinch", false, []contact{{50, 100, 40, 0}, {50, 100, 80, 30}, {45, 90, 0, 60}}, nil},
		{"move", true, []contact{{25, 10, 0, 0}, {50, 15, 0, 20}, {55, 20, 0, 30}}, []string{"move"}},
		{"pan", false, []contact{{25, 75, 0, 0}, {35, 95, 0, 20}}, nil},
		{"drag", false, []contact{{25, 75, 0, 0}, {35, 95, 0, 500}, {75, 100, 0, 600}}, []string{"down", "move", "up"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p ScreenPad
			p.Layout(100, 200, 100, 100, tt.pointer, 0)
			for _, c := range tt.events {
				count := 1
				if c.span > 0 {
					count = 2
				}
				p.Touch(count, c.x, c.y, c.span, c.at)
			}
			p.Touch(0, 0, 0, 0, tt.events[len(tt.events)-1].at+10)
			var got []string
			for _, a := range p.pending {
				got = append(got, a.Action)
			}
			if !reflect.DeepEqual(got, tt.actions) {
				t.Fatalf("got %v want %v", got, tt.actions)
			}
			switch tt.name {
			case "tap":
				if p.pending[0].X != 0.25 || p.pending[0].Y != 0.25 {
					t.Fatal(p.pending)
				}
			case "scroll":
				if p.pending[0].Text != "-2" {
					t.Fatal(p.pending)
				}
			case "pinch":
				if p.Width != 200 || p.Left != -50 || p.Top != 0 {
					t.Fatalf("unexpected zoom %g at (%g,%g)", p.Width, p.Left, p.Top)
				}
			case "drag":
				if p.pending[0].X != 0.25 || p.pending[1].X != 0.75 {
					t.Fatal(p.pending)
				}
			}
		})
	}
}

func TestScreenPadCancelAndOrdering(t *testing.T) {
	var p ScreenPad
	p.Layout(320, 600, 1200, 600, true, 0)
	p.Touch(1, 100, 100, 0, 0)
	p.Touch(1, 300, 200, 0, 550)
	if !p.Dragging || p.CursorX > 320 || !p.BeginFlush() || p.BeginFlush() {
		t.Fatal("drag or coalescing failed")
	}
	p.Touch(-1, 0, 0, 0, 600)
	p.Key("enter", "")
	if p.Dragging || len(p.pending) != 4 || p.pending[2].Action != "up" || p.pending[3].Action != "enter" {
		t.Fatal(p.pending)
	}
}

func TestScreenPadResizeKeepsZoomUntilExplicitReset(t *testing.T) {
	var p ScreenPad
	p.Layout(360, 400, 360, 240, true, 0)
	p.Touch(2, 180, 550, 40, 1)
	p.Touch(2, 180, 550, 80, 15)
	p.Touch(0, 0, 0, 0, 20)
	p.Layout(360, 280, 360, 240, true, 0)
	if p.Width != 720 || p.CursorX != 180 || p.CursorY != 140 || len(p.pending) != 0 {
		t.Fatalf("resized zoom width %g cursor (%g,%g)", p.Width, p.CursorX, p.CursorY)
	}
	p.Layout(360, 280, 360, 240, true, 1)
	if p.Width != 360 || p.Left != 0 || p.Top != 20 {
		t.Fatal("explicit reset did not restore fit")
	}
}
