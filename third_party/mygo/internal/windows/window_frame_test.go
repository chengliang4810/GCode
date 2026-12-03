//go:build windows && (amd64 || arm64)

package windows

import (
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

func TestWindowRedirectionBitmap(t *testing.T) {
	build := windowsBuild
	t.Cleanup(func() { windowsBuild = build })
	for _, test := range []struct {
		name        string
		build       uint32
		opts        platform.WindowOptions
		hiddenTitle bool
		composes    bool
		want        bool
		wantCompose bool
	}{
		{name: "opaque web page", build: 19045},
		{name: "opaque native UI", build: 19045, opts: platform.WindowOptions{Surface: true}},
		{name: "transparent web page on Windows 10", build: 19045, opts: platform.WindowOptions{Transparent: true}, want: true},
		{name: "transparent web page on Windows 11", build: 22621, opts: platform.WindowOptions{Transparent: true}, want: true},
		{name: "transparent hidden title bar", build: 19045, opts: platform.WindowOptions{Transparent: true}, hiddenTitle: true, want: true},
		{name: "native UI without composition", build: 19045, opts: platform.WindowOptions{Transparent: true, Surface: true}, wantCompose: true},
		{name: "native UI with composition", build: 19045, opts: platform.WindowOptions{Transparent: true, Surface: true}, composes: true, want: true, wantCompose: true},
		{name: "flyout without composition", build: 19045, opts: platform.WindowOptions{Flyout: &platform.Flyout{}}, wantCompose: true},
		{name: "flyout with composition", build: 19045, opts: platform.WindowOptions{Flyout: &platform.Flyout{}}, composes: true, want: true, wantCompose: true},
		{name: "material on Windows 10", build: 19045, opts: platform.WindowOptions{Vibrancy: "mica"}},
		{name: "material on Windows 11", build: 22621, opts: platform.WindowOptions{Vibrancy: "mica"}, want: true},
		{name: "material controls without composition", build: 22621, opts: platform.WindowOptions{Vibrancy: "mica"}, hiddenTitle: true, wantCompose: true},
		{name: "material controls with composition", build: 22621, opts: platform.WindowOptions{Vibrancy: "mica"}, hiddenTitle: true, composes: true, want: true, wantCompose: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			windowsBuild = func() uint32 { return test.build }
			w := &window{opts: &test.opts, hiddenTitleBar: test.hiddenTitle}
			calls := 0
			compose := func() *composition {
				calls++
				if test.composes {
					return &composition{}
				}
				return nil
			}
			if got := w.needsNoRedirect(compose); got != test.want {
				t.Errorf("needsNoRedirect = %v, want %v", got, test.want)
			}
			wantCalls := 0
			if test.wantCompose {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Errorf("composition initialized %d times, want %d", calls, wantCalls)
			}
		})
	}
}

func TestTransparentWebWindowSuppressesNativeFramePainting(t *testing.T) {
	for _, test := range []struct {
		name        string
		transparent bool
		frameless   bool
		shadow      bool
		surface     bool
		vibrancy    string
		handled     bool
	}{
		{"transparent frameless web page", true, true, false, false, "", true},
		{"opaque frameless window", false, true, false, false, "", false},
		{"transparent framed window", true, false, false, false, "", false},
		{"transparent window with shadow", true, true, true, false, "", false},
		{"transparent native UI", true, true, false, true, "", false},
		{"transparent material window", true, true, false, false, "acrylic", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := &window{
				b:         New(),
				opts:      &platform.WindowOptions{Transparent: test.transparent, Surface: test.surface},
				frameless: test.frameless,
				shadow:    test.shadow,
				vibrancy:  test.vibrancy,
				minW:      640,
				minH:      140,
				maxW:      1400,
				maxH:      360,
			}
			for _, message := range []struct {
				id   uint32
				want uintptr
			}{{wmNCPaint, 0}, {wmNCActivate, 1}} {
				result, handled := w.message(message.id, 0, 0)
				if handled != test.handled || handled && result != message.want {
					t.Fatalf("message %#x: result=%d handled=%v", message.id, result, handled)
				}
			}
			if w.minW != 640 || w.minH != 140 || w.maxW != 1400 || w.maxH != 360 {
				t.Fatal("frame painting changed the sizing constraints")
			}
		})
	}
}

// TestFramelessWindowDrawingAll checks which windows are popups, without
// the caption Windows gives overlapped windows and the size it keeps for
// it, and which panels keep Windows 11's rounded corners.
func TestFramelessWindowDrawingAll(t *testing.T) {
	for _, test := range []struct {
		name   string
		opts   platform.WindowOptions
		popup  bool
		rounds bool
	}{
		{name: "frameless, shadowless, fixed", opts: platform.WindowOptions{Frameless: true}, popup: true},
		{name: "panel drawing all", opts: platform.WindowOptions{Frameless: true, Panel: true}, popup: true},
		{name: "panel with a shadow", opts: platform.WindowOptions{Frameless: true, Panel: true, HasShadow: true}, rounds: true},
		{name: "resizable panel", opts: platform.WindowOptions{Frameless: true, Panel: true, Resizable: true}, rounds: true},
		{name: "framed panel", opts: platform.WindowOptions{Panel: true}, rounds: true},
		{name: "frameless with a shadow", opts: platform.WindowOptions{Frameless: true, HasShadow: true}},
		{name: "frameless, resizable", opts: platform.WindowOptions{Frameless: true, Resizable: true}},
		{name: "rounded frameless", opts: platform.WindowOptions{Frameless: true, CornerRadius: 12}, rounds: true},
		{name: "rounded panel", opts: platform.WindowOptions{Frameless: true, Panel: true, CornerRadius: 12}, rounds: true},
		{name: "framed", opts: platform.WindowOptions{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := &window{opts: &test.opts, frameless: test.opts.Frameless, shadow: test.opts.HasShadow}
			style, _ := w.styles()
			if popup := style&wsPopup != 0; popup != test.popup || popup && style&wsCaption != 0 {
				t.Errorf("style %#x: popup %v, want %v, without a caption", style, popup, test.popup)
			}
			if rounds := w.roundsCorners(test.opts.Resizable); rounds != test.rounds {
				t.Errorf("rounds corners %v, want %v", rounds, test.rounds)
			}
		})
	}
}

func TestFixedFramelessPanelKeepsSmallBounds(t *testing.T) {
	for _, test := range []struct {
		name                        string
		panel, frameless, resizable bool
		handled                     bool
	}{
		{"fixed frameless panel", true, true, false, true},
		{"resizable frameless panel", true, true, true, false},
		{"framed fixed panel", true, false, false, false},
		{"ordinary frameless window", false, true, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := &window{b: New(), opts: &platform.WindowOptions{Panel: test.panel, Resizable: test.resizable}, frameless: test.frameless, movable: true}
			pos := windowPos{CX: 298, CY: 32}
			_, handled := w.message(wmWindowPosChanging, 0, uintptr(unsafe.Pointer(&pos)))
			if handled != test.handled {
				t.Fatalf("handled=%t want=%t", handled, test.handled)
			}
			if pos.CX != 298 || pos.CY != 32 {
				t.Fatalf("small panel bounds changed: %+v", pos)
			}
		})
	}
}

func TestFixedPanelPositionHonorsExplicitLimits(t *testing.T) {
	w := &window{minW: 210, minH: 28, maxW: 440, maxH: 400}
	for _, dpi := range []int{96, 144, 192} {
		pos := windowPos{CX: 1, CY: 1}
		w.constrainPanelPosition(&pos, dpi)
		if pos.CX != toPx(210, dpi) || pos.CY != toPx(28, dpi) {
			t.Fatalf("minimum at dpi %d: %+v", dpi, pos)
		}
		pos = windowPos{CX: 5000, CY: 5000}
		w.constrainPanelPosition(&pos, dpi)
		if pos.CX != toPx(440, dpi) || pos.CY != toPx(400, dpi) {
			t.Fatalf("maximum at dpi %d: %+v", dpi, pos)
		}
	}
	pos := windowPos{CX: 1, CY: 1, Flags: swpNoSize}
	w.constrainPanelPosition(&pos, 96)
	if pos.CX != 1 || pos.CY != 1 {
		t.Fatal("move-only request changed size")
	}
	w.fullScreen = true
	pos = windowPos{CX: 1920, CY: 1080}
	w.constrainPanelPosition(&pos, 96)
	if pos.CX != 1920 || pos.CY != 1080 {
		t.Fatal("fullscreen constrained")
	}
}
