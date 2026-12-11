package main

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTranscriptImageRequest(t *testing.T) {
	for _, dest := range []string{"/D:/projects/GCode/output/ui-audit/annotated.png", "output/ui-audit/annotated.png"} {
		request, ok := transcriptImageRequest(dest, "project", "D:/projects/GCode")
		if !ok || request.ProjectID != "project" || request.Path != "output/ui-audit/annotated.png" {
			t.Errorf("%q: got %+v, %v", dest, request, ok)
		}
	}
	for _, dest := range []string{"/D:/outside.png", "../outside.png", "https://example.com/image.png", "output/image.png:1"} {
		if _, ok := transcriptImageRequest(dest, "project", "D:/projects/GCode"); ok {
			t.Errorf("unexpected image request for %q", dest)
		}
	}
}

func TestAssistantReplyRendersMarkdownImage(t *testing.T) {
	const dest = "/D:/projects/GCode/output/ui-audit/annotated.png"
	const label = "界面审查标注图"
	requested := make(chan string, 1)
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		assistantMessage(phoneTokens(), "!["+label+"]("+dest+")", false, nil, nil,
			func(path string) (ui.ImageSource, error) {
				requested <- path
				return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 80))), nil
			})
	}, 360, 600)
	tt.Frame()
	select {
	case path := <-requested:
		if path != dest {
			t.Fatalf("image requested %q, want %q", path, dest)
		}
	case <-time.After(time.Second):
		t.Fatal("Markdown renderer did not request the image")
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if node, ok := tt.AccessByRole(ui.RoleImage, label); ok && node.Bounds.H >= 80 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("Markdown renderer did not display the loaded image")
}
