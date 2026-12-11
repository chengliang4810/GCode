package desktop

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type transcriptImageService struct {
	contracts.Service
	files     []contracts.LinkedFileRequest
	downloads []string
}

func (s *transcriptImageService) ReadLinkedFile(_ context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	s.files = append(s.files, request)
	name := path.Base(request.Path)
	if name == "missing.webp" {
		return contracts.LinkedFileResult{}, fs.ErrNotExist
	}
	return contracts.LinkedFileResult{File: contracts.File{Kind: "image", Name: name, AssetRef: "test://markdown/" + name}}, nil
}

func (s *transcriptImageService) ReadResource(_ context.Context, ref string) ([]byte, error) {
	s.downloads = append(s.downloads, ref)
	return os.ReadFile(filepath.Join("..", "..", "docs", "investigations", "mobile-conversation-2026-12-04", "evidence", path.Base(ref)))
}

func imageTestApp(t *testing.T) (*App, *transcriptImageService) {
	t.Helper()
	a := linkTestApp(t)
	a.state.Sessions[1].CWD = "D:/projects/GCode"
	service := &transcriptImageService{Service: a.service}
	a.service = service
	a.workspace = workbench.New(nil, service)
	a.workspace.Update(a.state)
	a.workspace.SwitchSession(a.sessionID)
	a.configureWorkspaceLinks()
	return a, service
}

func TestTranscriptMarkdownImageOpensOriginal(t *testing.T) {
	const relative = "docs/investigations/mobile-conversation-2026-12-04/evidence/android-first-send.webp"
	const description = "Android 真机新建草稿、单次点按发送和完成回复"
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a, service := imageTestApp(t)
			message := contracts.Message{ID: "markdown-image", SessionID: "child-links", Role: "assistant",
				Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: "![" + description + "](/D:/projects/GCode/" + relative + ")"}}}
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
			if len(service.files) != 1 || service.files[0] != (contracts.LinkedFileRequest{SessionID: "child-links", Path: relative}) {
				t.Fatalf("thumbnail requested paths %+v", service.files)
			}
			if len(service.downloads) != 1 || hasMedia(service.downloads[0]) {
				t.Fatalf("full media cache was populated before activation: %v", service.downloads)
			}
			view.ClickAt(ui.Point{X: image.Bounds.X + image.Bounds.W/2, Y: image.Bounds.Y + image.Bounds.H/2})
			if !a.imageOpen || a.imageRef != service.downloads[0] || !hasMedia(a.imageRef) || hasMediaError(a.imageRef) {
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
	a, service := imageTestApp(t)
	message := contracts.Message{ID: "image-fallback", SessionID: "child-links", Role: "assistant", Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: strings.Join([]string{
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
	if len(service.files) != 1 || service.files[0].Path != "missing.webp" || len(service.downloads) != 0 {
		t.Fatalf("unexpected passive reads: files=%+v, downloads=%v", service.files, service.downloads)
	}
	if err := view.Click("Missing screen"); err != nil {
		t.Fatal(err)
	}
	if a.toastKind != toastError || len(service.files) != 2 {
		t.Fatalf("explicit open must report the ordinary file error: toast=%q, reads=%+v", a.toast, service.files)
	}
}
