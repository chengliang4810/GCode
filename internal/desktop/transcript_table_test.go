package desktop

import (
	"encoding/csv"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const transcriptTableFixture = `| 支柱 | 当前状态 |
| --- | --- |
| 修订感知 | ` + "`internal/storage/store.go`" + ` 已有 **revision + CAS** |
| 事件日志 | [说明][docs] 与 ` + "`Runtime.Events()`" + ` 可读回 |
| 中文与转义 | A\|B、逗号,以及"引号" |
| Supervisor 交接 | 长内容会在本列中自动换行，保持行内代码、链接、强调和完整文本。 |

[docs]: https://example.com/docs
`

func TestCollapsedUserTableDoesNotFloatScrollbarAboveComposer(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{380, 900} {
			t.Run(fmt.Sprintf("dark=%t/width=%d", dark, width), func(t *testing.T) {
				app := testApp(t)
				app.palette = design.Palette("gcode", dark)
				source := "| Column 1 | Column 2 | Column 3 | Column 4 | Column 5 |\n|---|---|---|---|---|\n"
				source += strings.Repeat("| long-cell-abcdefghijklmnopqrstuvwxyz | first | second | third | long-cell-abcdefghijklmnopqrstuvwxyz |\n", 24)
				message := contracts.Message{ID: "user-table", SessionID: app.sessionID, Role: "user",
					Blocks: []contracts.Block{{ID: "table", Kind: "text", Text: source}}}
				var composer ui.Rect
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					app.prepareTranscriptMarkdown()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).DrawOver(func(_ *ui.Painter, bounds ui.Rect) { app.conversationViewport = bounds }).Children(func() {
						app.userMessage(message)
						ui.Spacer().Style(s.Grow(1))
						ui.Box().Style(s.Width(s.Fill), s.Height(60)).Draw(func(_ *ui.Painter, bounds ui.Rect) { app.composerSurface = bounds })
					})
					composer = app.composerSurface
				}, float32(width), 600)
				tt.Advance(time.Second)
				for range 3 {
					tt.Frame()
				}
				if bar, ok := tt.Find("Scroll table horizontally"); ok && bar.Y < composer.Y && bar.Y+bar.H > composer.Y-40 {
					t.Fatalf("collapsed user table leaked scrollbar above composer: bar=%+v composer=%+v", bar, composer)
				}
				if app.nestedMarkdownTable {
					t.Fatal("user table changed the following assistant table scope")
				}
				if _, ok := tt.Find("Use conversation width"); ok {
					t.Fatal("user table offered to expand outside its bubble")
				}
				writeTranscriptTableEvidence(t, tt, fmt.Sprintf("collapsed-user-table-%t-%d", dark, width))
			})
		}
	}
}

func parsedTranscriptTable(t testing.TB, source string) transcriptTableData {
	t.Helper()
	document := parser.New(parser.Default | parser.ExtDollarMath)
	document.Set(source)
	for index := range document.Children(0) {
		if document.Block(index).Kind == parser.Table {
			return readTranscriptTable(document, index)
		}
	}
	t.Fatal("fixture has no parsed Markdown table")
	return transcriptTableData{}
}

func TestTranscriptTableCopyAndCSVKeepCellContents(t *testing.T) {
	table := parsedTranscriptTable(t, transcriptTableFixture)
	if len(table.rows) != 5 || len(table.align) != 2 || table.rows[3][1].text != `A|B、逗号,以及"引号"` {
		t.Fatalf("parsed cells changed: %+v", table.rows)
	}
	if !strings.Contains(table.rows[2][1].markdown, "https://example.com/docs") ||
		!strings.Contains(table.rows[1][1].markdown, "**revision") {
		t.Fatal("cell normalization lost resolved links or inline styling")
	}
	copied := table.markdownText()
	if !strings.Contains(copied, `A\|B`) || strings.Contains(copied, "**") || strings.Contains(copied, "https://") {
		t.Fatalf("copy must use displayed text and escape table separators: %q", copied)
	}
	roundtrip := parsedTranscriptTable(t, copied)
	for i := range table.rows {
		for j := range table.rows[i] {
			if roundtrip.rows[i][j].text != table.rows[i][j].text {
				t.Fatalf("Markdown copy changed cell %d/%d", i, j)
			}
		}
	}
	csvText := table.csvText()
	if !strings.HasPrefix(csvText, "\ufeff") || !strings.Contains(csvText, "\r\n") {
		t.Fatal("CSV must use a UTF-8 BOM and CRLF rows")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvText, "\ufeff"))).ReadAll()
	if err != nil || records[3][1] != table.rows[3][1].text {
		t.Fatalf("CSV quoting changed cell content: records=%v error=%v", records, err)
	}
	for _, value := range []string{"=HYPERLINK(\"x\")", "+cmd", "-1+1", "@SUM(A1)", "  =1", "\tunsafe"} {
		data := transcriptTableData{rows: [][]transcriptTableCell{{{text: value}}}}
		if !strings.HasPrefix(data.csvText(), "\ufeff'") && !strings.HasPrefix(data.csvText(), "\ufeff\"'") {
			t.Fatalf("CSV retained a formula prefix: %q", data.csvText())
		}
	}
}

func TestTranscriptTablePNGPreservesDisplayGeometry(t *testing.T) {
	app := testApp(t)
	var export transcriptTableImage
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.prepareTranscriptMarkdown()
		markdown.View(transcriptTableFixture, &app.md)
	}, 852, 500)
	defer tt.Close()
	tt.Frame()
	frame, ok := tt.Find("Table frame")
	if !ok {
		t.Fatal("missing table frame")
	}
	left, ok := tt.Find("支柱")
	if !ok {
		t.Fatal("missing first cell")
	}
	right, ok := tt.Find("当前状态")
	if !ok {
		t.Fatal("missing second cell")
	}
	export = app.tableImage([]float32{left.W, right.W})
	image := export.render(parsedTranscriptTable(t, transcriptTableFixture))
	if image == nil {
		t.Fatal("table did not render as an image")
	}
	got := image.Bounds().Size()
	if math.Abs(float64(got.X)-float64(frame.W)) > 2 || math.Abs(float64(got.Y)-float64(frame.H)) > 2 {
		t.Fatalf("PNG bounds %v do not match table bounds %+v", got, frame)
	}
}

func TestTranscriptTableNativeActionsAndPreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			app := testApp(t)
			app.palette = design.Palette("gcode", dark)
			export := filepath.Join(t.TempDir(), "table.png")
			app.chooseTableExportPath = func() (string, error) { return export, nil }
			language := "en"
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				c.Root().Style(s.Background(app.palette.Background), s.TextColor(app.palette.Text))
				app.prepareTranscriptMarkdown()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(64, 24, 24, 24)).Children(func() {
					markdown.View(transcriptTableFixture, &app.md)
					ui.Button("Continue")
				})
			}, 900, 700)
			tt.SetLocale(language)
			tt.Advance(time.Second)
			for _, text := range []string{"修订感知", "当前状态", "internal/storage/store.go", "说明"} {
				if !tt.HasText(text) {
					t.Fatalf("native table lost %q: %v", text, tt.Texts())
				}
			}
			frame, ok := tt.Find("Markdown table")
			if !ok || frame.X < 0 || frame.X+frame.W > 901 {
				t.Fatalf("table escaped viewport: %+v", frame)
			}
			if _, ok := tt.Find("Download"); ok {
				t.Fatal("toolbar visible before hover")
			}
			tableFrame, _ := tt.Find("Table frame")
			if tableFrame.Y != frame.Y {
				t.Fatalf("space above the table: card=%+v table=%+v", frame, tableFrame)
			}
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if after, _ := tt.Find("Table frame"); after != tableFrame {
				t.Fatalf("toolbar shifted the table: before=%+v after=%+v", tableFrame, after)
			}
			app.draft = "Existing draft"
			add, addOK := tt.Find("Add table to conversation")
			download, downloadOK := tt.Find("Download")
			zoom, zoomOK := tt.Find("Zoom in")
			if !addOK || !downloadOK || !zoomOK || !(add.X < download.X && download.X < zoom.X) {
				t.Fatalf("unexpected toolbar order: add=%+v download=%+v zoom=%+v", add, download, zoom)
			}
			if download.Y+download.H > tableFrame.Y {
				t.Fatalf("toolbar covers table: button=%+v table=%+v", download, tableFrame)
			}
			tt.MoveTo(ui.Point{X: download.X + download.W/2, Y: download.Y + download.H/2})
			if _, ok := tt.Find("Download"); !ok {
				t.Fatal("toolbar disappeared when pointer entered the toolbar outside the table")
			}
			if err := tt.Click("Add table to conversation"); err != nil {
				t.Fatal(err)
			}
			if want := "Existing draft\n\n" + parsedTranscriptTable(t, transcriptTableFixture).markdownText() + "\n\n"; app.draft != want {
				t.Fatalf("table not appended to the draft: %q", app.draft)
			}
			if err := tt.Click("Download"); err != nil {
				t.Fatal(err)
			}
			item, ok := tt.Find("Download image")
			csv, csvOK := tt.Find("Download CSV")
			if !ok || !csvOK || csv.Y >= item.Y {
				t.Fatalf("unexpected download menu: csv=%+v image=%+v", csv, item)
			}
			tt.MoveTo(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
			if _, ok := tt.Find("Download"); !ok {
				t.Fatal("toolbar disappeared while the download menu was open")
			}
			// Match the native window: render after the menu's event batch.
			var pendingExport func()
			app.scheduleTableExport = func(run func()) { pendingExport = run }
			if err := tt.Click("Download image"); err != nil {
				t.Fatal(err)
			}
			if pendingExport == nil {
				t.Fatal("download did not schedule an export")
			}
			app.scheduleTableExport = nil
			pendingExport()
			file, err := os.Open(export)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			image, err := png.Decode(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := image.Bounds().Size(); math.Abs(float64(got.X)-float64(tableFrame.W)) > 2 ||
				math.Abs(float64(got.Y)-float64(tableFrame.H)) > 2 {
				t.Fatalf("PNG bounds %v do not match table bounds %+v", got, tableFrame)
			}
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if err := tt.Click("Zoom in"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.Find("Close table preview"); !ok {
				t.Fatal("preview did not open")
			}
			if err := tt.Click("Close table preview"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.Find("Close table preview"); ok {
				t.Fatal("preview did not close")
			}
			cell, ok := tt.Find("修订感知")
			if !ok {
				t.Fatal("table cell missing")
			}
			y := cell.Y + cell.H/2
			tt.Press(ui.Point{X: cell.X + 13, Y: y}, 0)
			tt.MoveTo(ui.Point{X: cell.X + 88, Y: y})
			tt.Release(ui.Point{X: cell.X + 88, Y: y})
			tt.Key(ui.Cmd, ui.KeyC)
			if got := strings.TrimSpace(tt.Clipboard()); got != "修订感知" {
				t.Fatalf("selected table text copy = %q", got)
			}
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if err := tt.RightClick("修订感知"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Copy table as Markdown"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != parsedTranscriptTable(t, transcriptTableFixture).markdownText() {
				t.Fatal("copy action did not publish rendered table Markdown")
			}
			csvPath := filepath.Join(t.TempDir(), "table.csv")
			app.chooseTableExportPath = func() (string, error) { return csvPath, nil }
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if err := tt.Click("Download"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Download CSV"); err != nil {
				t.Fatal(err)
			}
			payload, err := os.ReadFile(csvPath)
			if err != nil || string(payload) != parsedTranscriptTable(t, transcriptTableFixture).csvText() {
				t.Fatalf("CSV action did not write its selected path: %v", err)
			}
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			writeTranscriptTableEvidence(t, tt, "table-"+map[bool]string{false: "light", true: "dark"}[dark])
			if err := tt.Click("Continue"); err != nil {
				t.Fatal(err)
			}
			tt.MoveTo(ui.Point{X: 0, Y: 0})
			if _, ok := tt.Find("Download"); ok {
				t.Fatal("toolbar stayed visible after pointer and focus left")
			}
			language = "zh-CN"
			tt.SetLocale(language)
			tt.Frame()
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if err := tt.Click("下载"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("下载 CSV") || !tt.HasText("下载图片") {
				t.Fatal("Chinese download menu is missing an action")
			}
			writeTranscriptTableEvidence(t, tt, "table-download-"+map[bool]string{false: "light", true: "dark"}[dark])
		})
	}
}

func TestTranscriptTableColumnsFollowPanelWidthOnFirstFrame(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			app := testApp(t)
			app.palette = design.Palette("gcode", dark)
			layout := transcriptRowLayout{width: func() float32 { return 736 }, padding: 24, viewport: func() float32 { return 900 }}
			mount := 0
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.prepareTranscriptMarkdown()
				app.transcriptTableLayout = layout
				ui.Row().Key(mount).Style(s.Width(layout.viewport), s.Justify(s.Center)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(layout.width), s.Padding(0, layout.padding)).Children(func() {
						markdown.View("| First | Last |\n|---|---|\n| one | two |", &app.md)
					})
				})
			}, 1000, 600)
			for _, step := range []struct {
				width   float32
				remount bool
			}{{900, false}, {640, true}, {520, false}, {380, false}, {560, true}, {900, false}} {
				layout.viewport = func() float32 { return step.width }
				if step.remount {
					mount++
				}
				tt.Frame()
				frame, frameOK := tt.Find("Table frame")
				last, lastOK := tt.Find("Last")
				if !frameOK || !lastOK || math.Abs(float64(frame.X+frame.W-last.X-last.W)) > 3 {
					t.Fatalf("viewport %v, remount %t: table frame=%+v, last column=%+v", step.width, step.remount, frame, last)
				}
			}
		})
	}
}

func TestTranscriptTablePNGContainsRowsAndColumnsOutsideViewport(t *testing.T) {
	app := testApp(t)
	app.palette = design.Palette("gcode", true)
	source := "| Heading | Second | Third |\n|---|---|---|\n"
	for i := 0; i < 80; i++ {
		source += fmt.Sprintf("| Row %03d | Side text abcdefghijklmnopqrstuvwxyz | Right column %03d |\n", i, i)
	}
	var render transcriptTableImage
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.prepareTranscriptMarkdown()
		render = app.tableImage([]float32{90, 320, 180})
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { markdown.View(source, &app.md) })
	}, 320, 240)
	const tail = "Right column 079"
	tt.Advance(time.Second)
	if tt.HasText(tail) {
		t.Fatal("test fixture's last row unexpectedly mounted in the transcript")
	}
	image := render.render(parsedTranscriptTable(t, source))
	if image == nil || image.Bounds().Dx() != 592 || image.Bounds().Dy() < 81*16 {
		t.Fatalf("export did not include all rows and columns: %v", image != nil)
	}
	short := render.render(parsedTranscriptTable(t, strings.TrimSuffix(source, "| Row 079 | Side text abcdefghijklmnopqrstuvwxyz | Right column 079 |\n")))
	if short == nil || short.Bounds().Dy() >= image.Bounds().Dy() {
		t.Fatal("removing the last row did not shorten the PNG")
	}
}

func TestTranscriptWideTableScrollAndPreviewHeader(t *testing.T) {
	app := testApp(t)
	nestedTable := ui.NewSignal(false)
	app.palette = design.Palette("gcode-light", false)
	source := "| Column 1 | Column 2 | Column 3 | Column 4 | Column 5 |\n|---|---|---|---|---|\n"
	for i := 0; i < 24; i++ {
		source += "| long-cell-abcdefghijklmnopqrstuvwxyz | first | second | third | long-cell-abcdefghijklmnopqrstuvwxyz |\n"
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		c.Root().Style(s.Background(app.palette.Background), s.TextColor(app.palette.Text))
		app.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(64, 20, 20, 20)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(400)).DrawOver(func(_ *ui.Painter, bounds ui.Rect) { app.conversationViewport = bounds }).Children(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(320)).Children(func() {
						ui.DynamicOn(nestedTable.Get, func(nested bool) {
							app.nestedMarkdownTable = nested
							defer func() { app.nestedMarkdownTable = false }()
							markdown.View(source, &app.md)
						})
					})
				})
			})
		})
	}, 900, 600)
	tt.Advance(time.Second)
	bar, ok := tt.Find("Scroll table horizontally")
	if !ok || bar.W <= 0 {
		writeTranscriptTableEvidence(t, tt, "wide-missing-scrollbar")
		for _, label := range []string{"Markdown table", "Table contents", "Column 1", "Use conversation width"} {
			r, yes := tt.Find(label)
			t.Logf("%s=%+v found=%t", label, r, yes)
		}
		t.Fatalf("wide table has no operable horizontal scrollbar; texts=%v", tt.Texts())
	}
	if err := tt.Click("Scroll table horizontally"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	card, _ := tt.Find("Markdown table")
	tt.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + 20})
	tableFrame, _ := tt.Find("Table frame")
	tt.RightClickAt(ui.Point{X: tableFrame.X + 4, Y: tableFrame.Y + 16})
	if err := tt.Click("Use conversation width"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	widened, _ := tt.Find("Table frame")
	if widened.W <= tableFrame.W {
		t.Fatalf("wide table did not expand into the conversation: before=%+v after=%+v room=%+v", tableFrame, widened, app.conversationViewport)
	}
	nestedTable.Set(true)
	tt.Frame()
	tt.Frame()
	nested, _ := tt.Find("Table frame")
	if nested.W != tableFrame.W {
		t.Fatal("nested table borrowed the main conversation's width")
	}
	nestedTable.Set(false)
	tt.Frame()
	tt.Frame()
	tt.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + 20})
	zoom, ok := tt.Find("Zoom in")
	if !ok {
		t.Fatal("wide table toolbar missing")
	}
	tt.MoveTo(ui.Point{X: zoom.X + zoom.W/2, Y: zoom.Y + zoom.H/2})
	if err := tt.Click("Zoom in"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(designsystem.DialogEnterDuration + time.Second/30)
	before, ok := tt.Find("Table preview header")
	if !ok {
		t.Fatal("preview header missing")
	}
	content, ok := tt.Find("Table preview contents")
	if !ok {
		t.Fatal("preview scroll container missing")
	}
	tt.Scroll(ui.Point{X: content.X + content.W/2, Y: content.Y + content.H/2}, 0, 200)
	tt.Advance(time.Second)
	after, ok := tt.Find("Table preview header")
	if !ok || math.Abs(float64(after.Y-before.Y)) > 1 {
		t.Fatalf("preview header scrolled away: before=%+v after=%+v", before, after)
	}
	tt.Resize(360, 550)
	resized, ok := tt.Find("Table preview contents")
	if !ok || resized.W >= content.W || resized.X+resized.W > 360 || resized.Y+resized.H > 550 {
		t.Fatalf("table preview did not fit the resized window: before=%+v after=%+v", content, resized)
	}
	writeTranscriptTableEvidence(t, tt, "wide-table-preview")
}

func TestTranscriptTableStreamingAndWidthAllocation(t *testing.T) {
	app := testApp(t)
	app.palette = design.Palette("gcode-light", false)
	source := ui.NewSignal("| A | B |\n|---|---|\n| value | data |")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.prepareTranscriptMarkdown()
		app.md.Reveal = &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
		markdown.Stream(source.Get, false, &app.md)
	}, 500, 300)
	tt.Advance(2 * time.Second)
	card, _ := tt.Find("Markdown table")
	tt.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + 20})
	if _, ok := tt.Find("Download"); !ok {
		t.Fatal("streamed table did not gain native actions")
	}
	source.Set(source.Peek() + "\n| longer value | more |")
	tt.Frame()
	tt.Advance(2 * time.Second)
	if !tt.HasText("longer value") {
		t.Fatalf("streamed row not rendered: %v", tt.Texts())
	}
	table := parsedTranscriptTable(t, source.Peek())
	fitted := fitTranscriptTableWidths([]float32{64, 128}, []float32{64, 128}, 500)
	if sumTableWidths(fitted) < 497 || !slices.Equal(table.align, []parser.Align{parser.AlignNone, parser.AlignNone}) {
		t.Fatal("table widths or alignment changed")
	}
}

func writeTranscriptTableEvidence(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GCODE_TABLE_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTablePreservesMentionAndIssueReferences(t *testing.T) {
	table := parsedTranscriptTable(t, "| Who | Issues |\n| --- | --- |\n| @octocat | #123 GH-123 |\n")
	if table.rows[1][0].text != "@octocat" || table.rows[1][1].text != "#123 GH-123" || !strings.Contains(table.markdownText(), "@octocat") || !strings.Contains(table.csvText(), "'@octocat,#123 GH-123") {
		t.Fatalf("lost references: %s", table.csvText())
	}
}

func TestTranscriptReadingLayout(t *testing.T) {
	for _, test := range []struct {
		name, density              string
		dark                       bool
		width, size, line, spacing float32
	}{
		{"light", "comfortable", false, 800, 15, 1.74, .85}, {"dark", "compact", true, 480, 15, 1.58, .55}, {"large", "relaxed", false, 360, 22, 1.92, 1.15},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := testApp(t)
			app.palette = design.Palette("gcode-"+map[bool]string{true: "dark", false: "light"}[test.dark], test.dark)
			app.state.Settings.Appearance.TranscriptDensity = test.density
			app.state.Settings.Appearance.TranscriptFontSize = float64(test.size)
			app.state.Settings.Appearance.ReduceMotion = true
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				c.Root().Style(s.Background(app.palette.Background), s.TextColor(app.palette.Text))
				app.prepareTranscriptMarkdown()
				ui.Column().Style(s.Width(s.Fill), s.Padding(16)).Children(func() {
					markdown.View("## 阅读与代码\n\n在 `chat.go` 中调用 `render()`，检查 Markdown 内容与中文混排。\n\n> 保存后，原有的对话宽度保持不变。\n\n### 代码示例\n\n```go\nfunc greet(name string) string {\n\treturn \"你好，\" + name\n}\n```\n\n| 项目 | 说明 |\n|---|---|\n| 字号 | 长文本随窗口宽度自动换行，保留列标题与数据的对应关系。 |", &app.md)
				})
			}, test.width, 920)
			tt.Advance(time.Second)
			theme := app.md.Theme
			if theme.FontSize != test.size || theme.LineHeight != test.line || theme.BlockSpacing != test.spacing || !theme.QuoteBackground.IsSet() {
				t.Fatalf("wrong typography: %+v", theme)
			}
			frame, ok := tt.Find("Table frame")
			if !ok || frame.X < 0 || frame.X+frame.W > test.width+1 {
				t.Fatalf("table out of bounds: %+v", frame)
			}
			if bar, ok := tt.Find("Scroll table horizontally"); ok && bar.W > 0 {
				t.Fatalf("prose failed to wrap: %+v", bar)
			}
			writeTranscriptTableEvidence(t, tt, "reading-"+test.name)
			if header, ok := tt.Find("项目"); !ok || header.H > test.size*test.line+20 {
				t.Fatalf("short heading wrapped: %+v", header)
			}
		})
	}
}
