//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalTranscriptLinks(t *testing.T) {
	requireNativeDesktop(t)
	testTranscriptLinks(t, true)
}

func TestDesktopLocalTranscriptFiles(t *testing.T) {
	testTranscriptLinks(t, false)
}

func testTranscriptLinks(t *testing.T, webViews bool) {
	t.Helper()
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(filepath.Join(workspace, "示例"), 0700); err != nil {
				t.Fatal(err)
			}
			const source = "package main\n\n// 中文🙂 TARGET\nfunc main() {}\n"
			const textContent = "安全感知能力缺口说明\n这是有效 UTF-8 文本。\n"
			sourcePath := filepath.Join(workspace, "示例", "source.go")
			for name, contents := range map[string]string{
				"README.MARKDOWN": "# NATIVE README PREVIEW\n\n[Preview source](示例/source.go:3:8) <b>Native inline formatting</b>\n\n```js\n\tconsole.log('native tabs');\n```\n",
				"缺口说明.txt":        textContent,
				"示例/source.go":    source,
				"icon.svg":        `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="40" height="40" fill="#c23668"/></svg>`,
			} {
				if err := os.WriteFile(filepath.Join(workspace, filepath.FromSlash(name)), []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var pngData bytes.Buffer
			bitmap := image.NewNRGBA(image.Rect(0, 0, 40, 40))
			for y := range 40 {
				for x := range 40 {
					bitmap.SetNRGBA(x, y, color.NRGBA{R: 42, G: 132, B: 208, A: 255})
				}
			}
			if err := png.Encode(&pngData, bitmap); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workspace, "image.png"), pngData.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			gifColors := []color.NRGBA{{R: 210, G: 30, B: 60, A: 255}, {R: 20, G: 180, B: 80, A: 255}}
			clip := &gif.GIF{Config: image.Config{Width: 40, Height: 40}}
			for _, value := range gifColors {
				clip.Image = append(clip.Image, image.NewPaletted(bitmap.Bounds(), color.Palette{value}))
				clip.Delay = append(clip.Delay, 35)
			}
			var gifData bytes.Buffer
			if err := gif.EncodeAll(&gifData, clip); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workspace, "animated.gif"), gifData.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			var pageRequests atomic.Int32
			var viewport atomic.Value
			page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/viewport-proof" {
					viewport.Store(r.URL.RawQuery)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if r.URL.Path != "/links-proof" {
					http.NotFound(w, r)
					return
				}
				pageRequests.Add(1)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				fmt.Fprint(w, `<!doctype html><html><head><title>NATIVE LOCAL LINK PAGE</title><link rel="icon" href="data:,"></head><body><h1>Loopback link opened inside GCode</h1><script>
// Native WebView bounds are rounded to physical pixels at fractional DPI.
function nearSize(width, height) {
  return Math.abs(innerWidth - width) <= 1 && Math.abs(innerHeight - height) <= 1;
}
function updateRoute() {
  const next = nearSize(390, 844) ? '#phone' : nearSize(820, 1180) ? '#tablet' : '#desktop';
  if (location.hash !== next) history.pushState(null, '', next);
}
function reportViewport() {
  fetch('/viewport-proof?' + new URLSearchParams({
    width: window.innerWidth, height: window.innerHeight, dpr: window.devicePixelRatio,
    hash: location.hash
  }));
}
window.addEventListener('resize', () => { updateRoute(); reportViewport(); });
reportViewport();
</script></body></html>`)
			}))
			defer page.Close()
			pageURL := page.URL + "/links-proof"
			const pageHTML = `<!doctype html>
<html><head><title>NATIVE PREVIEW DOCUMENT</title><link rel="stylesheet" href="preview.css"><link rel="icon" href="data:,"></head><body><h1>Embedded HTML preview</h1><img src="preview.png"><p class="relative">Relative stylesheet and image load beside the document.</p></body></html>`
			for name, contents := range map[string][]byte{
				"preview.html": []byte(pageHTML),
				"preview.css":  []byte("h1 { color: #c23668; } p.relative { font-size: 14px; }"),
				"preview.png":  pngData.Bytes(),
				"manual.pdf":   minimalPDF("NATIVE PDF PREVIEW"),
			} {
				if err := os.WriteFile(filepath.Join(workspace, name), contents, 0600); err != nil {
					t.Fatal(err)
				}
			}
			imagePath := filepath.ToSlash(filepath.Join(workspace, "image.png"))
			if filepath.VolumeName(workspace) != "" {
				imagePath = "/" + imagePath
			}
			reply := fmt.Sprintf("[Open README](README.MARKDOWN)\n\n![Inline fixture image](<%s>)\n\n![GIF fixture](animated.gif)\n\n[Missing file](missing-file.txt) · [UTF-8 text](缺口说明.txt)\n\n[Source line](<%s:3:8>)\n\n[PNG image](image.png)\n\n[SVG image](icon.svg)\n\n[HTML source](preview.html:2) · [Rendered page](preview.html)\n\n[PDF report](manual.pdf)\n\n[Local web page](%s)",
				imagePath, filepath.ToSlash(sourcePath), pageURL)
			var modelRequests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				number := modelRequests.Add(1)
				if err := os.WriteFile(filepath.Join(artifacts, fmt.Sprintf("provider-request-%02d.json", number)), body, 0600); err != nil {
					t.Error(err)
				}
				payload, err := json.Marshal(map[string]any{"choices": []any{map[string]any{
					"delta": map[string]any{"content": reply}, "finish_reason": "stop",
				}}})
				if err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", payload)
			}))
			defer provider.Close()
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionCore(t, engine.Options{Storage: store})
			if err != nil {
				_ = store.Close()
				t.Fatal(err)
			}
			defer core.Close()
			snapshot, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			settings := snapshot.Settings
			settings.Appearance.ReduceMotion = false
			settings.Appearance.MotionPreference = "off"
			settings.Appearance.PauseInBackground = false
			settings.General.CompactMode = false
			settings.General.ThreadNamingModel = "first-message"
			settings.General.OpenLinksExternally = false
			settings.Appearance.FontSize, settings.Appearance.CodeFontSize = 14, 12
			config := model.Provider{ID: "links", Name: "Local links", Protocol: model.Chat,
				BaseURL: provider.URL, Models: []model.Model{{ID: "test"}}}
			for _, command := range []contracts.Operation{
				contracts.UpdateSettings{Settings: &settings},
				contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}},
				contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Links"}},
			} {
				if err := command.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err = core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := core.SendMessage(t.Context(), contracts.SendMessage{Send: &contracts.SendRequest{
				RequestID: "links-seed", ProjectID: snapshot.Projects[0].ID, ModelID: "links/test", Text: "Show the local files.",
			}}); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(stateTimeout)
			for {
				snapshot, err = core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(snapshot.Sessions) == 1 && snapshot.Sessions[0].Status == contracts.Idle && snapshot.Sessions[0].LastOutcome == "completed" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("link request did not complete")
				}
				time.Sleep(20 * time.Millisecond)
			}
			sessionID := snapshot.Sessions[0].ID
			snapshot, err = core.Snapshot(t.Context(), sessionID)
			if err != nil {
				t.Fatal(err)
			}
			messageCount := len(snapshot.Messages[sessionID])
			if modelRequests.Load() != 1 {
				t.Fatalf("model endpoint received %d requests, want 1", modelRequests.Load())
			}
			var persistedReply bool
			for _, message := range snapshot.Messages[sessionID] {
				for _, block := range message.Blocks {
					persistedReply = persistedReply || block.Kind == "text" && block.Text == reply
				}
			}
			if !persistedReply {
				t.Fatal("real provider reply is absent from the core transcript")
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}

			app := startApp(t, binary, artifacts, "links", data, "--local", "--appearance", appearance,
				"--language", "en", "--width", "900", "--height", "880")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			// The new-conversation canvas already has an "input" key. Wait
			// for the requested conversation, rather than typing into that
			// previous canvas while the sidebar action is still queued.
			app.waitKey("titlebar-session-info")
			app.await("requested conversation and its real transcript are active before typing", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Role == "link" && node.Label == "Open README" {
						return nil
					}
				}
				return fmt.Errorf("requested source transcript has not appeared")
			})
			const draft = "KEEP CENTRAL LINK DRAFT"
			app.act("input", "setValue", draft)
			app.assertLinkDraft(draft)
			app.await("central draft has committed to the application before changing pane layout", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				send, err := tree.findKey("send")
				if err != nil {
					return err
				}
				if !slices.Contains(send.Actions, "press") {
					return fmt.Errorf("central draft is visible but its business-bound send action is not enabled")
				}
				return nil
			})
			app.capture("committed-central-draft")

			app.pressLinkLabel("button", "Open Inline fixture image")
			app.await("transcript image opens the native viewer", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Role == "button" && node.Label == "Close image" {
						return nil
					}
				}
				return fmt.Errorf("the image viewer did not open")
			})
			app.capture("transcript-image-original")
			app.pressLinkLabel("button", "Close image")
			app.assertLinkDraft(draft)

			app.pressLinkLabel("button", "Open GIF fixture")
			app.captureGIFColor("gif-first-frame", gifColors[0])
			app.captureGIFColor("gif-second-frame", gifColors[1])
			app.captureGIFColor("gif-looped-first-frame", gifColors[0])
			app.pressLinkLabel("button", "Close image")
			app.assertLinkDraft(draft)

			// A newly created browser tab must stay blank and must not create a
			// WebView or load go.dev before the user supplies an address.
			app.act("titlebar-right-pane", "press", "")
			app.act("browser", "press", "")
			app.await("new native browser tab is blank", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				var addresses int
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "go.dev") || strings.Contains(node.Value, "go.dev") {
						return fmt.Errorf("new browser exposes the removed go.dev default")
					}
					if node.WebView {
						return fmt.Errorf("blank browser created a WebView")
					}
					if node.Label == "Website address" {
						addresses++
						if node.Value != "" {
							return fmt.Errorf("new browser address=%q, want empty", node.Value)
						}
					}
				}
				if addresses != 1 || pageRequests.Load() != 0 {
					return fmt.Errorf("blank browser addresses=%d page requests=%d", addresses, pageRequests.Load())
				}
				return nil
			})
			app.capture("blank-browser")
			app.assertLinkDraft(draft)

			app.pressLinkLabel("link", "Missing file")
			app.await("missing file exposes the read error", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "missing-file.txt") && (strings.Contains(node.Label, "no such file") || strings.Contains(node.Label, "cannot find")) {
						return nil
					}
				}
				return fmt.Errorf("missing file read error is missing")
			})
			app.capture("missing-file-read-error")
			app.pressLinkLabel("link", "UTF-8 text")
			app.await("valid UTF-8 text opens without the previous missing-file error", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				var text bool
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "missing-file.txt") && (strings.Contains(node.Label, "no such file") || strings.Contains(node.Label, "cannot find")) {
						return fmt.Errorf("previous missing-file error remains above the valid text")
					}
					text = text || node.Role == "textField" && node.Label == "缺口说明.txt" && node.Value == textContent
				}
				if !text {
					return fmt.Errorf("valid UTF-8 editor is missing")
				}
				return nil
			})
			app.capture("utf8-text-without-stale-error")
			app.assertLinkDraft(draft)

			app.pressLinkLabel("link", "Open README")
			app.await("uppercase MARKDOWN file opens native preview", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				var heading, edit, tabs bool
				for _, node := range tree.Nodes {
					heading = heading || node.Role == "heading" && node.Label == "NATIVE README PREVIEW"
					edit = edit || node.Role == "button" && node.Label == "Edit"
					tabs = tabs || strings.Contains(node.Label, "\tconsole.log('native tabs');")
					if node.Role == "textField" && node.Label == "README.MARKDOWN" {
						return fmt.Errorf("Markdown opened an editor instead of its preview")
					}
				}
				if !heading || !edit || !tabs {
					return fmt.Errorf("preview heading=%t edit action=%t native code tabs=%t", heading, edit, tabs)
				}
				return nil
			})
			app.capture("markdown-default-preview")
			app.assertLinkDraft(draft)

			// The relative preview link and the absolute transcript link must
			// both navigate to line 3, character column 8 after Chinese/emoji.
			selection := utf8.RuneCountInString("package main\n\n") + 7
			app.pressLinkLabel("link", "Preview source")
			app.assertLinkSource("source.go", source, selection)
			app.capture("preview-relative-source-location")
			app.pressLinkLabel("link", "Source line")
			app.assertLinkSource("source.go", source, selection)
			app.capture("transcript-absolute-source-location")
			app.pressLinkLabel("link", "HTML source")
			app.assertLinkSource("preview.html", pageHTML, utf8.RuneCountInString("<!doctype html>\n"))
			app.capture("html-source-location")
			app.assertLinkDraft(draft)

			for _, name := range []string{"PNG image", "SVG image"} {
				app.pressLinkLabel("link", name)
				app.await("native "+name+" preview decodes", func() error {
					tree, err := app.linkTree()
					if err != nil {
						return err
					}
					var preview bool
					for _, node := range tree.Nodes {
						if node.Label == "Unable to open image." {
							return fmt.Errorf("native image has not decoded")
						}
						preview = preview || node.Label == "Image preview"
					}
					if !preview {
						return fmt.Errorf("native image preview is missing")
					}
					return nil
				})
				app.capture(strings.ToLower(strings.Fields(name)[0]) + "-native-image")
				app.assertLinkDraft(draft)
			}
			var rendered []string
			if webViews {
				rendered = []string{"preview.html", "manual.pdf"}
				for _, test := range []struct {
					label, file, capture, title string
				}{
					{"Rendered page", "preview.html", "html-file-preview", "NATIVE PREVIEW DOCUMENT"},
					{"PDF report", "manual.pdf", "pdf-file-preview", ""},
				} {
					app.pressLinkLabel("link", test.label)
					app.await(test.label+" renders in the embedded browser", func() error {
						tree, err := app.linkTree()
						if err != nil {
							return err
						}
						var webview, tab, address, title bool
						for _, node := range tree.Nodes {
							if node.Label == "This page could not be loaded." {
								return fmt.Errorf("preview reported a load error")
							}
							// A preview has no editable address: the header shows the
							// host path and keeps the file name as the tab title.
							if node.Label == "Website address" || node.Label == "Enter URL" || node.Label == "Open in default browser" {
								return fmt.Errorf("preview kept the web browser controls")
							}
							address = address || strings.Contains(node.Label, test.file)
							if test.title != "" && strings.Contains(node.Label, test.title) {
								title = true
							}
							webview = webview || node.WebView
							tab = tab || node.Role == "tab" && node.Label == test.file
						}
						if !webview || !tab || !address || !title && test.title != "" {
							return fmt.Errorf("%s preview WebView=%t tab=%t hostPath=%t title=%t", test.file, webview, tab, address, title)
						}
						return nil
					})
					app.capture(test.capture)
					app.assertLinkDraft(draft)
				}
				app.pressLinkLabel("link", "Local web page")
				app.await("URL opens the loopback page in the native browser pane", func() error {
					tree, err := app.linkTree()
					if err != nil {
						return err
					}
					var address, webview, title bool
					for _, node := range tree.Nodes {
						// The fixture can report the default viewport before the first tree is read.
						if node.Label == "Website address" {
							address = address || node.Value == pageURL || node.Value == pageURL+"#desktop"
						}
						webview = webview || node.WebView
						title = title || node.Role == "tab" && node.Label == "NATIVE LOCAL LINK PAGE"
					}
					if !address || !webview || !title || pageRequests.Load() < 1 {
						return fmt.Errorf("browser address=%t WebView=%t title=%t loopback requests=%d", address, webview, title, pageRequests.Load())
					}
					return nil
				})
				app.capture("loopback-browser")
				app.act("expand-workspace", "press", "")
				mobileKey := app.awaitKeyPrefix("browser-mobile:")
				for _, device := range []struct{ label, hash string }{
					{"iPhone 13 / 14 (390 × 844)", "#phone"},
					{"iPad Air 11″ (820 × 1180)", "#tablet"},
					{"Desktop viewport", "#desktop"},
				} {
					app.act(mobileKey, "press", "")
					app.pressLinkLabel("menuItemRadio", device.label)
					app.await("webpage viewport and address bar reflect "+device.hash, func() error {
						tree, err := app.linkTree()
						if err != nil {
							return err
						}
						for _, node := range tree.Nodes {
							if node.Label == "Website address" && node.Value == pageURL+device.hash {
								return nil
							}
						}
						return fmt.Errorf("address bar did not show %s (page reported viewport %v)", pageURL+device.hash, viewport.Load())
					})
					app.capture("loopback-" + device.hash[1:])
				}
				if got := pageRequests.Load(); got != 1 {
					t.Fatalf("switching viewport reloaded the page: %d requests", got)
				}
				app.act("expand-workspace", "press", "")
				app.assertLinkDraft(draft)
			} else if pageRequests.Load() != 0 {
				t.Fatal("opening source links launched a web page")
			}
			app.await("link actions preserve the central session and its history", func() error {
				current, err := activityDiskSnapshot(data)
				if err != nil {
					return err
				}
				if len(current.Sessions) != 1 || current.Sessions[0].ID != sessionID ||
					len(current.Messages[sessionID]) != messageCount || modelRequests.Load() != 1 {
					return fmt.Errorf("link actions changed session/history or requested the model")
				}
				return nil
			})
			if err := storage.WriteJSON(filepath.Join(artifacts, "link-result.json"), map[string]any{
				"sessionId": sessionID, "appearance": appearance, "providerRequests": modelRequests.Load(),
				"loopbackPageRequests": pageRequests.Load(), "sourceSelectionRunes": selection,
				"previewFiles": rendered, "previewWebViews": len(rendered),
				"realLocalCore": true, "externalProvider": false, "blankBrowserURL": "",
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type transcriptLinkNode struct {
	accessNode
	Selection *[2]int `json:"selection,omitempty"`
	WebView   bool    `json:"webView,omitempty"`
}

type transcriptLinkTree struct {
	Nodes []transcriptLinkNode `json:"nodes"`
}

func (app *nativeApp) linkTree() (transcriptLinkTree, error) {
	var tree transcriptLinkTree
	err := app.client.call("tree", nil, &tree)
	return tree, err
}

func (app *nativeApp) captureGIFColor(name string, want color.NRGBA) {
	app.t.Helper()
	app.await("GIF shows "+name, func() error {
		var capture struct {
			PNG []byte `json:"png"`
		}
		if err := app.client.call("capture", nil, &capture); err != nil {
			return err
		}
		frame, err := png.Decode(bytes.NewReader(capture.PNG))
		if err != nil {
			return err
		}
		bounds := frame.Bounds()
		pixel := color.NRGBAModel.Convert(frame.At(bounds.Dx()/2, bounds.Dy()/2)).(color.NRGBA)
		if pixel != want {
			return fmt.Errorf("center pixel = %v, want %v", pixel, want)
		}
		return os.WriteFile(filepath.Join(app.artifacts, name+".png"), capture.PNG, 0600)
	})
}

func (app *nativeApp) pressLinkLabel(role, label string) {
	app.t.Helper()
	// Resolve the current node immediately before acting. Never keep numeric
	// IDs between frames; these inline links expose their authored labels.
	app.await("activate "+role+" "+label, func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		var matched []accessNode
		for _, node := range tree.Nodes {
			if node.Role == role && node.Label == label && slices.Contains(node.Actions, "press") {
				matched = append(matched, node)
			}
		}
		if len(matched) != 1 {
			return fmt.Errorf("%s %q has %d actionable nodes", role, label, len(matched))
		}
		return app.client.call("act", map[string]any{"id": matched[0].ID, "action": "press"}, nil)
	})
}

func (app *nativeApp) assertLinkDraft(want string) {
	app.t.Helper()
	app.await("central composer preserves its draft while opening links", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		input, err := tree.findKey("input")
		if err != nil {
			return err
		}
		if input.Value != want {
			return fmt.Errorf("central draft=%q, want %q", input.Value, want)
		}
		return nil
	})
}

func (app *nativeApp) assertLinkSource(name, content string, selection int) {
	app.t.Helper()
	app.await("Unicode source opens in code mode at the linked character column", func() error {
		tree, err := app.linkTree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Role == "textField" && node.Label == name {
				if node.Value != content || node.Selection == nil ||
					node.Selection[0] != selection || node.Selection[1] != selection {
					return fmt.Errorf("source editor content=%t selection=%v, want [%d,%d]",
						node.Value == content, node.Selection, selection, selection)
				}
				return nil
			}
		}
		return fmt.Errorf("native source editor is missing")
	})
}

// minimalPDF builds a one-page document so a platform WebView renders the file
// instead of reporting damaged content; byte offsets are computed, not guessed.
func minimalPDF(title string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 120] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(pdfContent(title)), pdfContent(title)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "000000%04d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

func pdfContent(title string) string {
	return fmt.Sprintf("BT /F1 18 Tf 20 70 Td (%s) Tj ET", title)
}
