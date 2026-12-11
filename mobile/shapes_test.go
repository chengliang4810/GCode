package main

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// TestRenderShapes writes what the four screens look like at the three shapes an
// acceptance run has to cover: portrait, landscape and a tablet, in DIPs, at the
// density of the phone the run uses.
//
// What this proves is geometry: the screens build, the controls a thumb needs are
// there, and the composer row reaches across the window in every shape. What it
// does not prove is how the pixels land on a real display: the tester draws with
// its own text system and no device font metrics, and a golden image made here is
// not visual evidence (AGENTS.md §5).
//
//	GCODE_SHAPES_DIR=docs/investigations/<topic>/evidence/shapes \
//	  go test ./mobile -run TestRenderShapes -count=1
func TestRenderShapes(t *testing.T) {
	dir := os.Getenv("GCODE_SHAPES_DIR")
	if dir == "" {
		t.Skip("set GCODE_SHAPES_DIR to write the shape evidence images")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shapes := []struct {
		name string
		w, h int
	}{
		// OPPO PDKM00: 1080x2400 at 480 dpi.
		{"portrait-1080x2400", 360, 800},
		{"landscape-2400x1080", 800, 360},
		// A 1600x2560 tablet at 320 dpi.
		{"tablet-1600x2560", 800, 1280},
	}
	screens := []struct {
		name  string
		value int
	}{
		{"settings", screenSettings},
		{"sessions", screenSessions},
		{"transcript", screenTranscript},
		{"files", screenFiles},
		{"gate", screenGate},
	}
	// The system's two appearances: a face that only works in one of them is a
	// face that fails on a phone in dark mode half the day.
	appearances := []struct {
		name string
		dark bool
	}{
		{"light", false},
		{"dark", true},
	}

	type shot struct {
		Shape      string            `json:"shape"`
		Screen     string            `json:"screen"`
		Appearance string            `json:"appearance"`
		DIP        [2]int            `json:"dip"`
		Pixels     [2]int            `json:"pixels"`
		File       string            `json:"file"`
		Controls   map[string][4]int `json:"controls,omitempty"`
		ComposerOK *bool             `json:"composerReachesMiddle,omitempty"`
	}
	var report []shot

	for _, shape := range shapes {
		for _, screen := range screens {
			for _, appearance := range appearances {
				a := newApp()
				a.language = i18n.Chinese
				a.link.host = "wss://gcode.yixi.top:27656#wpocworx"
				a.link.mirror.state = contracts.Snapshot{
					Sessions: []contracts.Session{
						{ID: "s1", Title: "在当前工作目录用 python3 建一个最小图书管理系统", ModelID: "deepseek-v4.1-flash", UpdatedAt: time.Now().Add(-52 * time.Minute)},
						{ID: "s2", Title: "New conversation", ModelID: "deepseek-v4.1-flash", UpdatedAt: time.Now().Add(-9 * time.Hour)},
					},
					Messages: map[string][]contracts.Message{
						"s1": {
							{ID: "m1", SessionID: "s1", Role: "user", Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "list the books"}}},
							// 一轮真实形状的回答：思考一行、两步各一行、正文一段、
							// 末尾一行本轮读数。这就是「一行一步」在证据图里的样子。
							{ID: "m2", SessionID: "s1", Role: "assistant", TurnID: "turn1", DurationMS: 65000,
								Usage: contracts.Usage{InputTokens: 1200, OutputTokens: 380},
								Blocks: []contracts.Block{
									{ID: "r1", Kind: "reasoning", Text: "先看工作目录里有什么。\n再跑一遍清单脚本。"},
									{ID: "c1", Kind: "tool", Tool: &contracts.ToolCall{
										ID: "tool1", Kind: contracts.ToolDirectory, Path: "/srv/books",
										Summary: "books.py, 3 books in the list", Status: "completed",
									}},
									{ID: "c2", Kind: "tool", Tool: &contracts.ToolCall{
										ID: "tool2", Kind: contracts.ToolExec, Command: "python3 books.py list",
										Output: "1  The Little Prince — Antoine · available\n2  Dune — Frank Herbert · available\n3  Neuromancer — William Gibson · available\n\n3 books",
										Status: "completed", ExitCode: ptr(0),
									}},
									{ID: "b2", Kind: "text", Text: "三本书都在架上，没有借出记录。"},
								}},
						},
					},
					Metrics: map[string]contracts.ConversationMetrics{
						"s1": {OwnTurns: map[string]contracts.ExecutionMetrics{
							"turn1": {Totals: contracts.ModelRequestTotals{Requests: 1, DecodeTokens: 380, DecodeDuration: 4 * time.Second}},
						}},
					},
					Queue: []contracts.QueuedMessage{{ID: "q1", SessionID: "s1", Text: "and then borrow one"}},
				}
				a.screen = screen.value
				// The list screen shows the wide layout before anything is
				// open, which is the one state the transcript shape cannot
				// show: the right-hand pane saying what it wants.
				if screen.value != screenSessions {
					a.openSession = "s1"
				}
				// The Files tab lists a working directory; the host is what
				// walks it, so the picture needs the answer it would have sent.
				a.fileProjectID = "books"
				a.files = filesState{
					root: "/srv/books", loaded: true,
					files: []contracts.File{
						{ID: "f1", Path: "src", Name: "src", Kind: "directory"},
						{ID: "f2", Path: "src/main.go", Name: "main.go", Kind: "file", Modified: true, ParentID: "f1"},
						{ID: "f3", Path: "README.md", Name: "README.md", Kind: "file"},
					},
				}
				// One failure notice, so the pictures also show how an error reads in
				// the interface's language (failure.go).
				a.notice = a.describe(fail("Not connected to a host."))

				tt := ui.NewTester(func() { a.view() }, shape.w, shape.h)
				tt.SetScale(3)
				tt.SetDark(appearance.dark)
				tt.Frame()

				// The light pictures keep the names the baseline already used, so
				// the two runs line up file for file.
				file := screen.name + "-" + shape.name
				if appearance.dark {
					file += "-dark"
				}
				file += ".png"
				path := filepath.Join(dir, file)
				var img image.Image = tt.Image()
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, img); err != nil {
					_ = f.Close()
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}

				entry := shot{
					Shape:      shape.name,
					Screen:     screen.name,
					Appearance: appearance.name,
					DIP:        [2]int{shape.w, shape.h},
					Pixels:     [2]int{img.Bounds().Dx(), img.Bounds().Dy()},
					File:       file,
					Controls:   map[string][4]int{},
				}
				for _, label := range []string{a.t("Connect"), a.t("Message the host"), a.t("Open the frame gate"), a.t("Conversations")} {
					if r, ok := tt.Find(label); ok {
						entry.Controls[label] = [4]int{int(r.X), int(r.Y), int(r.W), int(r.H)}
					}
				}
				if screen.value == screenTranscript {
					if input, ok := tt.Find(a.t("Message the host")); ok {
						// The middle of the conversation pane: the middle of
						// the window when the list is not shown, and of the
						// right-hand pane when it is.
						// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
						tt.ClickAt(paneCentre(phoneTokens(), shape.w), input.Y+input.H/2)
						tt.Frame()
						active, _ := tt.TextInputActive()
						entry.ComposerOK = &active
						if !active {
							t.Errorf("%s/%s/%s: the composer does not reach the middle of the row", appearance.name, shape.name, screen.name)
						}
					}
				}
				report = append(report, entry)
			}
		}
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shapes.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
