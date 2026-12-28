package desktop

import (
	"gcode/internal/assets"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTranscriptMarkdownImageOpensOriginal(t *testing.T) {
	const relative = "app-icon.png"
	const description = "应用图标"
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := linkTestApp(t)
			child := a.state.Sessions[1]
			data, err := assets.Read(relative)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(child.CWD, relative)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			message := contracts.Message{ID: "markdown-image", SessionID: a.state.Sessions[1].ID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: "![" + description + "](" + relative + ")"}}}
			a.palette = design.Palette("gcode-"+mode, mode == "dark")
			view := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.prepareTranscriptMarkdown()
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(12)).Children(func() { a.transcriptMessageForTest(message) })
				a.imageDialog()
			}, 270, 520)
			label := "Open " + description
			image, ok := view.AccessByRole(ui.RoleButton, label)
			if !ok || !image.Focusable || image.Bounds.W <= 0 || image.Bounds.H <= 0 || image.Bounds.X+image.Bounds.W > 270 {
				t.Fatalf("thumbnail does not fit or accept focus: %+v, found=%v", image, ok)
			}
			if a.imageOpen {
				t.Fatal("image dialog opened before activation")
			}
			view.ClickAt(ui.Point{X: image.Bounds.X + image.Bounds.W/2, Y: image.Bounds.Y + image.Bounds.H/2})
			if !a.imageOpen || a.imageRef == "" || !hasMedia(a.imageRef) || hasMediaError(a.imageRef) {
				t.Fatalf("click did not open the decoded original: open=%v, ref=%q", a.imageOpen, a.imageRef)
			}
			view.Key(0, ui.KeyEscape)
			if a.imageOpen || !view.Focused(label) {
				t.Fatalf("Escape did not restore thumbnail focus: open=%v", a.imageOpen)
			}
			view.Key(0, ui.KeyEnter)
			if !a.imageOpen {
				t.Fatal("Enter did not reopen the large image")
			}
			// Keep the process-wide attachment cache isolated from the next subtest.
			cacheKeyboardTestImage(t, a.imageRef)
		})
	}
}

func hasMediaError(ref string) bool {
	return loadMedia(ref).source() == nil
}

func TestTranscriptMarkdownImageFallbackIsExplicit(t *testing.T) {
	a := linkTestApp(t)
	message := contracts.Message{ID: "image-fallback", SessionID: a.state.Sessions[1].ID, Role: "assistant", Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: strings.Join([]string{
		"![Missing screen](missing.webp)",
		"![External screen](https://example.com/remote.webp)",
		"![Outside workspace](/D:/private/outside.webp)",
	}, "\n\n")}}}
	view := linkMessageTester(t, a, message, false)
	for _, label := range []string{"Missing screen", "External screen", "Outside workspace"} {
		button, ok := view.AccessByRole(ui.RoleButton, label)
		if !ok || !button.Focusable {
			t.Fatalf("fallback %q is not actionable: %+v, found=%v", label, button, ok)
		}
	}
	if a.imageOpen || len(view.OpenedURLs()) != 0 {
		t.Fatal("fallback opened image or URL without activation")
	}
	if err := view.Click("Missing screen"); err != nil {
		t.Fatal(err)
	}
	if a.latestToast().kind != toastError {
		t.Fatalf("explicit open must report the ordinary file error: toast=%q", a.latestToast().message)
	}
}
