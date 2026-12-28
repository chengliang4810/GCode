package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) latestToast() toastNotice {
	if items := a.toastStack().Peek(); len(items) > 0 {
		return *items[0]
	}
	return toastNotice{}
}

func TestToastStackKeepsSeparateExpiriesAndDeduplicates(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(a.toastView, 360, 580)
	defer tt.Close()
	a.notification(toastInfo, "old")
	tt.Frame()
	tt.Advance(time.Second)
	for _, message := range []string{"first", "second", "third", "second"} {
		a.notification(toastSuccess, message)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	entries := a.toastStack().Peek()
	if len(entries) != 3 || entries[0].message != "second" || entries[1].message != "third" || entries[2].message != "first" || tt.HasText("old") {
		t.Fatalf("wrong stack: %v", tt.Texts())
	}
	top := float32(48)
	for _, item := range entries {
		r, ok := tt.Find(item.message)
		if !ok || r.Y < top || r.X < 16 || r.X+r.W > 344 {
			t.Fatalf("toast outside stack: %v %v", item, r)
		}
		top = r.Y + r.H
	}
	tt.Advance(time.Second)
	a.notification(toastError, "last")
	tt.Frame()
	tt.Advance(2 * time.Second)
	if !tt.HasText("last") || tt.HasText("second") || len(a.toastStack().Peek()) != 1 {
		t.Fatalf("timer removed wrong toast: %v", tt.Texts())
	}
	tt.Advance(toastLifetime)
	if len(a.toastStack().Peek()) != 0 || tt.HasText("last") {
		t.Fatal("toast survived expiry")
	}
}

func TestToastTypesLayoutAndExpiry(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{320, 900} {
			for _, kind := range []toastKind{toastInfo, toastSuccess, toastWarning, toastError} {
				t.Run(fmt.Sprintf("dark=%t/width=%d/kind=%d", dark, width, kind), func(t *testing.T) {
					app, _ := settingsTestApp(t)
					message := "已保存"
					if width == 320 {
						message = strings.Repeat("保存失败，请检查文件权限。", 6)
					}
					app.notification(kind, message)
					if app.latestToast().kind != kind || app.latestToast().until.Before(time.Now().Add(2*time.Second)) {
						t.Fatal("notification did not retain its type or lifetime")
					}
					tt := ui.NewTester(func() {
						c := ui.Current()
						theme := ui.LightTheme()
						if dark {
							theme = ui.DarkTheme()
						}
						c.SetTheme(theme)
						c.Root().Style(s.Background(theme.Background))
						app.toastView()
					}, float32(width), 600)
					box, ok := tt.Find(message)
					if !ok || box.Y < 48 || box.Y > 64 || box.X < 15 || box.X+box.W > float32(width)-15 {
						t.Fatalf("toast is not near the top within the viewport: %+v", box)
					}
					if box.X+box.W/2 < float32(width)/2-2 || box.X+box.W/2 > float32(width)/2+2 {
						t.Fatalf("toast is not horizontally centered: %+v", box)
					}
					if dir := os.Getenv("GCODE_TOAST_EVIDENCE"); dir != "" {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("toast-%t-%d-%d.png", dark, width, kind)))
						if err != nil {
							t.Fatal(err)
						}
						defer f.Close()
						if err := png.Encode(f, tt.Image()); err != nil {
							t.Fatal(err)
						}
					}
					tt.Advance(toastLifetime)
					if tt.HasText(message) {
						t.Fatal("expired toast is still visible")
					}
					app.notification(toastSuccess, "替换后的提示")
					tt.Frame()
					if tt.HasText(message) || !tt.HasText("替换后的提示") {
						t.Fatal("new toast did not replace expired message")
					}
				})
			}
		}
	}
}
