package desktop

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/linkui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type transcriptTableState struct {
	rows, previewRows                 transcriptTableRowsState
	dataSource                        string
	dataIndex                         int
	data                              transcriptTableData
	dataGeneration, measureGeneration uint64
	measureFont                       ui.Font
	id                                string
	source                            string
	root, frame                       ui.Handle
	scroll, preview                   ui.ScrollState
	widths                            []float32
	measurement                       ui.Rect
	expanded, opened, downloadOpen    bool
	position                          float64
	lastScroll                        float32
}

func (a *App) transcriptMarkdownBlock(document *parser.Document, index int) bool {
	if a.transcriptTableBlock(document, index) {
		return true
	}
	if a.state.Settings.Appearance.RenderMath && a.mathMarkdownBlock(document, index) {
		return true
	}
	return a.linkMarkdownBlock(document, index, a.md.Theme)
}

func (a *App) transcriptTableBlock(document *parser.Document, index int) bool {
	c := ui.Current()
	if document.Block(index).Kind != parser.Table {
		return false
	}
	root := ui.Column().Key(fmt.Sprintf("markdown-table:%d", document.Block(index).Start)).Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Gap(8)).
		Label(tr("Markdown table")).Focusable()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	state := ui.Local(root, "state", func() transcriptTableState { return transcriptTableState{} })
	if state.dataGeneration == 0 || state.dataSource != document.Source() || state.dataIndex != index || state.data.live != (document.Streaming() && document.Block(index).Open) {
		// Streaming text outside this table can move an enclosing following List.
		// Measure all rows for that layout, then resume visible-row construction.
		state.rows.data, state.previewRows.data = nil, nil
		state.dataSource, state.dataIndex = document.Source(), index
		data := readTranscriptTable(document, index)
		if state.dataGeneration == 0 || !reflect.DeepEqual(state.data, data) {
			state.data = data
			state.dataGeneration++
		}
	}
	table := state.data
	state.id = strconv.FormatUint(root.ID(), 10)
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	root.Bind(&state.root)
	bounds := state.root.Bounds()
	source := document.Source()[document.Block(index).Start:document.Block(index).End]
	if bounds.W <= 0 || state.measurement != bounds || state.source != source {
		state.measurement = bounds
		state.source = source
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Millisecond)
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	windowWidth, windowHeight := c.Size()
	width := bounds.W
	if width <= 0 {
		width = max(64, min(736, windowWidth-64))
	}
	natural := a.measureTranscriptTable(table, state)
	viewport := a.conversationViewport.Bounds()
	if viewport.W <= 0 {
		viewport = ui.Rect{W: windowWidth}
	}
	reserve, _ := a.infoVisibility()
	viewport.W = max(float32(0), viewport.W-reserve)
	left, expandedWidth := tableExpandedGeometry(bounds, viewport)
	if layout := a.transcriptTableLayout; layout.viewport > 0 && document.Block(index).Parent == 0 {
		// The split and centered row already know this build's width, even
		// when a panel transition remounts the table and clears its bounds.
		width = max(0, min(layout.width, layout.viewport)-2*layout.padding)
		left = max(0, (layout.viewport-width)/2-16)
		expandedWidth = width + 2*left
	}
	canExpand := !a.nestedMarkdownTable && sumTableWidths(natural) > width+1 && expandedWidth > width+16
	drawWidth := width
	expanded := state.expanded && canExpand
	if expanded {
		drawWidth = expandedWidth
	} else {
		left = 0
	}
	widths := fitTranscriptTableWidths(natural, drawWidth)
	root.Children(func() {
		container := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true))
		if expanded {
			// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			container.Width(drawWidth).Margin(0, 0, 0, -left)
		}
		container.Children(func() {
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			frame := ui.Column().Key(state.key("table-frame")).Bind(&state.frame).Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Background), s.Overflow(s.Clip)).Selectable().Role(ui.RoleTable).Label(tr("Table frame"))
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			services := c.Services()
			frame.PopoverMenu(func(menu *ui.Menu) {
				menu.Item(tr("Copy table as Markdown")).OnClick(func() {
					services.WriteClipboard(table.markdownText())
					a.notification(toastSuccess, a.t("Table copied"))
				})
				if canExpand {
					label := "Use conversation width"
					if state.expanded {
						label = "Restore table width"
					}
					// TODO(mygo 1.0): this handler changes state.expanded, state.measurement, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					menu.Item(tr(label)).OnClick(func() {
						state.expanded = !state.expanded
						state.measurement = ui.Rect{}
					})
				}
				menu.EditItems()
			})
			frame.Children(func() {
				previous := a.linkSelection
				a.linkSelection = linkui.BeginSelection(frame)
				defer func() { a.linkSelection = previous }()
				scroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.NoShrink(true), s.Width(s.Fill)).Key(state.key("table-content")).TrackScroll(&state.scroll).Scrollbars(false).
					Label(tr("Table contents"))
				scroll.Children(func() {
					a.transcriptTableRows(table, widths, true, &state.rows)
				})
			})
			// The overlay lives outside the table's normal tab order.
			// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
			enterActions := root.Focused() && root.Shortcut(0, ui.KeyTab)
			ui.Overlay(func() {
				actions := ui.Row().Key(state.key("table-actions")).Style(s.Position(s.Absolute))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if !root.Hovered() && !root.FocusWithin() && !actions.Hovered() && !actions.FocusWithin() && !state.downloadOpen {
					return
				}
				frameBounds := state.frame.Bounds()
				if frameBounds.W <= 0 {
					return
				}
				controls := design.Controls()
				toolbarHeight := max(controls.ButtonHeight, design.TextSize(controls.FontSize)*1.5+2*controls.ButtonPaddingY) + 2*controls.BorderWidth
				bottom := frameBounds.Y + frameBounds.H
				// Keep the toolbar outside the table even when its top is near
				// the window edge, where AttachTo could flip or clamp it.
				if frameBounds.Y < toolbarHeight && windowHeight-bottom >= toolbarHeight {
					// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
					actions.Top(bottom)
				} else {
					// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
					actions.Bottom(windowHeight - frameBounds.Y)
				}
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				actions.Right(windowWidth-frameBounds.X-frameBounds.W).
					AlignItems(s.Center).Padding(0, 2).Radius(controls.ButtonRadius).
					Border(controls.BorderWidth, a.palette.Border).Background(a.palette.Card).Children(func() {
					a.transcriptTableActions(table, state, widths, drawWidth, root, enterActions)
				})
			})
			a.tableEdgeShadows(frame, state.scroll.X, state.scroll.MaxX)
			sticky, y := a.tableStickyScrollbar(state)
			sticky = sticky && !a.nestedMarkdownTable
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.scroll.MaxX > 1 {
				if sticky && !state.opened {
					// Keep its normal slot, so scrolling cannot change message height.
					// TODO(mygo 1.0): .Height(design.Controls().ScrollbarHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Height(design.Controls().ScrollbarHeight))
					ui.Overlay(func() {
						// TODO(mygo 1.0): .Left(bounds.X - left) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Width(drawWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Key(state.key("table-sticky-scrollbar")).Style(s.Position(s.Absolute), s.Left(bounds.X-left), s.Top(y), s.Width(drawWidth), s.Background(a.palette.Background)).Children(func() { a.transcriptTableScrollbar(state, drawWidth) })
					})
				} else {
					a.transcriptTableScrollbar(state, drawWidth)
				}
			}
		})
	})
	a.transcriptTablePreview(table, state, natural)
	return true
}

func (state *transcriptTableState) key(name string) string { return name + ":" + state.id }

func tableExpandedGeometry(frame, viewport ui.Rect) (left, width float32) {
	if frame.W <= 0 || viewport.W <= 0 {
		return 0, frame.W
	}
	left = max(0, frame.X-viewport.X-16)
	right := max(0, viewport.X+viewport.W-frame.X-frame.W-16)
	return left, frame.W + left + right
}

func (a *App) measureTranscriptTable(table transcriptTableData, state *transcriptTableState) []float32 {
	c := ui.Current()
	font, size := design.Font(a.state.Settings.Appearance.Font), design.TextSize(design.TextBase)
	measureFont := ui.Font{Family: font, Size: size}
	if state.dataGeneration > 0 && state.measureGeneration == state.dataGeneration && state.measureFont == measureFont {
		return state.widths
	}
	widths := make([]float32, len(table.align))
	if table.live {
		copy(widths, state.widths)
	}
	for _, row := range table.rows {
		for col, cell := range row {
			// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
			width, _ := c.MeasureText(0, ui.Span{Text: cell.text, Style: s.Of(s.Font(font), s.FontSize(size))})
			widths[col] = max(widths[col], min(float32(448), max(float32(64), width+24)))
		}
	}
	state.widths = append(state.widths[:0], widths...)
	state.measureGeneration, state.measureFont = state.dataGeneration, measureFont
	return widths
}

func sumTableWidths(widths []float32) float32 {
	var total float32
	for _, width := range widths {
		total += width
	}
	return total
}

func fitTranscriptTableWidths(natural []float32, available float32) []float32 {
	widths := append([]float32(nil), natural...)
	total := sumTableWidths(widths)
	if total > 0 && total < available-2 {
		for i := range widths {
			widths[i] *= (available - 2) / total
		}
	}
	return widths
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type transcriptTableRowsState struct {
	root                            ui.Handle
	handles                         []ui.Handle
	heights, offsets, widths        []float32
	windowWidth, windowHeight, zoom float32
	data                            [][]transcriptTableCell
	theme                           markdown.Theme
	mathFont                        string
	mathScale                       float64
	dynamic                         bool
	renderMath, ready               bool
	first, last                     int
	built                           int
}

func (a *App) transcriptTableRows(table transcriptTableData, widths []float32, header bool, state *transcriptTableRowsState) {
	c := ui.Current()
	// TODO(mygo 1.0): .Width(sumTableWidths(widths)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	root := ui.Column().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true)).Bind(&state.root)
	n := len(table.rows)
	appearance := a.state.Settings.Appearance
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	windowWidth, windowHeight := c.Size()
	sameRows := len(state.data) == n && (n == 0 || &state.data[0] == &table.rows[0])
	if !sameRows || state.windowWidth != windowWidth || state.windowHeight != windowHeight || state.zoom != c.Zoom() || !slices.Equal(state.widths, widths) || !reflect.DeepEqual(state.theme, *a.md.Theme) || state.mathFont != appearance.MathFont || state.mathScale != appearance.MathScale || state.renderMath != appearance.RenderMath {
		// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
		*state = transcriptTableRowsState{root: state.root, handles: make([]ui.Handle, n), heights: make([]float32, n), offsets: make([]float32, n+1), ready: n == 0 || (n == 1 && !header), windowWidth: windowWidth, windowHeight: windowHeight, zoom: c.Zoom(), widths: slices.Clone(widths), data: table.rows, theme: *a.md.Theme, mathFont: appearance.MathFont, mathScale: appearance.MathScale, renderMath: appearance.RenderMath, first: 0, last: 0}
	}
	// Images and rendered math can acquire a different intrinsic height after
	// their asynchronous resources resolve. Keep those tables fully mounted.
	if state.first == 0 && state.last == 0 {
		for _, row := range table.rows {
			for _, cell := range row {
				state.dynamic = state.dynamic || strings.Contains(cell.markdown, "![") || (appearance.RenderMath && strings.Contains(cell.markdown, "$"))
			}
		}
	}
	changed := false
	for i := state.first; i < state.last; i++ {
		if height := state.handles[i].Bounds().H; height > 0 && height != state.heights[i] {
			state.heights[i] = height
			changed = true
		}
	}
	if changed {
		state.offsets = make([]float32, n+1)
		state.ready = true
		for i, height := range state.heights {
			if i == 0 && !header {
				continue
			}
			state.ready = state.ready && height > 0
			state.offsets[i+1] = state.offsets[i] + height
		}
	}
	first, last := 0, n
	bounds := state.root.ScrolledBounds()
	if state.ready && !state.dynamic && bounds.H > 0 {
		first = max(0, sort.Search(n, func(i int) bool { return state.offsets[i+1] >= -bounds.Y })-2)
		last = min(n, sort.Search(n, func(i int) bool { return state.offsets[i] > windowHeight-bounds.Y })+2)
	}
	state.first, state.last, state.built = first, last, 0
	root.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.ready && first > 0 {
			// TODO(mygo 1.0): .Height(state.offsets[first]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("table-rows-before").Style(s.Height(state.offsets[first]), s.NoShrink(true))
		}
		for i := first; i < last; i++ {
			if i == 0 && !header {
				continue
			}
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(i)
			a.transcriptTableRow(table.rows[i], widths, table.align, i == 0, i == len(table.rows)-1).Bind(&state.handles[i])
			state.built++
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.ready && last < n {
			// TODO(mygo 1.0): .Height(state.offsets[n] - state.offsets[last]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("table-rows-after").Style(s.Height(state.offsets[n]-state.offsets[last]), s.NoShrink(true))
		}
	})
	if !state.ready {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Millisecond)
	}
}

func (a *App) transcriptTableRow(cells []transcriptTableCell, widths []float32, aligns []parser.Align, header, last bool) ui.Element {
	c := ui.Current()
	theme := *a.md.Theme
	if header {
		theme.Text, theme.Strong, theme.Link = a.palette.Muted, a.palette.Muted, a.palette.Muted
	}
	sourceSession := a.linkSource
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	options := &markdown.Options{Theme: &theme, Extensions: a.md.Extensions, ShareSelection: true,
		OnLink: func(raw string) { a.openTranscriptLink(sourceSession, raw) }, LoadImage: a.md.LoadImage,
		Math: a.md.Math, InlineMath: a.md.InlineMath,
		LinkMenu: linkui.MarkdownMenu(a.linkConfig(sourceSession, "", c.Services()))}
	options.Block = func(document *parser.Document, index int) bool {
		previous := a.linkSource
		a.linkSource = sourceSession
		defer func() { a.linkSource = previous }()
		if a.state.Settings.Appearance.RenderMath && a.mathMarkdownBlock(document, index) {
			return true
		}
		return a.linkMarkdownBlock(document, index, &theme)
	}
	return drawTranscriptTableRow(cells, widths, aligns, header, last, a.palette, options, true)
}

func drawTranscriptTableRow(cells []transcriptTableCell, widths []float32, aligns []parser.Align, header, last bool, palette design.Tokens, options *markdown.Options, interactive bool) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .Width(sumTableWidths(widths)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true), s.Align(s.Stretch)).Role(ui.RoleRow)
	if !last {
		// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		row.BorderWidth(0, 0, 1, 0).BorderColor(palette.Border)
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if header {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(palette.Background)
	} else if interactive && row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(palette.Hover.Alpha(.2))
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(palette.Card)
	}
	row.Children(func() {
		for col, cell := range cells {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(col)
			role, color := ui.RoleCell, palette.Text
			if header {
				role, color = ui.RoleColumnHeader, palette.Muted
			}
			// TODO(mygo 1.0): .Width(widths[col]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Column().Style(s.Width(widths[col]), s.NoShrink(true), s.Padding(8, 12), s.TextColor(color)).Role(role).Label(cell.text)
			if col < len(cells)-1 {
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
				box.BorderWidth(0, 1, 0, 0).BorderColor(palette.Border)
			}
			align := s.Start
			if aligns[col] == parser.AlignCenter {
				align = s.Center
			} else if aligns[col] == parser.AlignRight {
				align = s.End
			}
			box.Children(func() {
				markdown.View(cell.markdown, options).FillWidth().TextAlign(align)
			})
		}
	})
	return row
}

func (a *App) transcriptTableActions(table transcriptTableData, state *transcriptTableState, widths []float32, width float32, root ui.Element, enterActions bool) {
	c := ui.Current()
	const add, download, expand = "Add table to conversation", "Download", "Zoom in"
	controls := design.Controls()
	required := float32(6) // Group border and padding.
	for _, label := range []string{add, download, expand} {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		textWidth, _ := c.MeasureText(0, ui.Span{Text: tr(label), Style: s.FontSize(design.TextSize(controls.FontSize))})
		required += textWidth + controls.IconSize + controls.ButtonGap + 2*controls.ButtonPaddingX
	}
	button := func(key, glyph, label string) ui.Element {
		label = tr(label)
		if width < required {
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			return iconButton(glyph, label)
		}
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		return buttonWithIcon(label, glyph, designsystem.ButtonPlain)
	}
	session := a.linkSource
	addButton := button("table-add", "plus", add)
	if enterActions {
		addButton.Focus()
	} else if addButton.Focused() && addButton.Shortcut(ui.Shift, ui.KeyTab) {
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		root.Focus()
	}
	addButton.OnClick(func() {
		a.addTranscriptTableToDraft(session, table.markdownText())
	})
	image := transcriptTableImage{
		widths: widths, palette: a.palette, theme: *a.md.Theme, extensions: a.md.Extensions,
	}
	button("table-export", "arrow-down", download).PopoverMenuButton(func(menu *ui.Menu) {
		menu.Item(tr("Download CSV")).OnClick(func() {
			a.exportTranscriptTable(table, nil)
		})
		menu.Item(tr("Download image")).OnClick(func() {
			a.exportTranscriptTable(table, &image)
		})
	}, ui.PopoverMenuButtonOptions{
		At: s.AnchorBottomEnd, Self: s.AnchorTopEnd, Open: &state.downloadOpen,
	})
	button("table-preview", "expand-arrows", expand).OnClick(func() {
		state.opened = true
		state.preview.X, state.preview.Y = 0, 0
	})
}

func (a *App) addTranscriptTableToDraft(sessionID, table string) {
	draft, focus := &a.draft, &a.focusComposer
	if side := a.sideComposers[sessionID]; sessionID != a.sessionID && side != nil {
		for _, session := range a.state.Sessions {
			if session.ID == sessionID && session.SubagentType == "" {
				draft, focus = &side.Draft, &side.FocusPending
				break
			}
		}
	}
	if *draft != "" {
		*draft = strings.TrimRight(*draft, "\n") + "\n\n"
	}
	*draft += table + "\n\n"
	*focus = true
}

func (a *App) tableEdgeShadows(frame ui.Element, offset, maximum float32) {
	color := a.palette.Text.Alpha(.1)
	frame.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if offset > 1 {
			p.FillGradient(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: 14, H: max(0, r.H-2)},
				ui.LinearGradient{Angle: 0, From: color, To: color.Alpha(0)}, 0)
		}
		if maximum-offset > 1 {
			p.FillGradient(ui.Rect{X: r.X + r.W - 15, Y: r.Y + 1, W: 14, H: max(0, r.H-2)},
				ui.LinearGradient{Angle: 0, From: color.Alpha(0), To: color}, 0)
		}
	})
}

func (a *App) tableStickyScrollbar(state *transcriptTableState) (bool, float32) {
	bounds := state.frame.Bounds()
	viewport := a.conversationViewport.Bounds()
	if viewport.H <= 0 || bounds.H <= 0 {
		return false, 0
	}
	bottom := viewport.Y + viewport.H - 16
	if composer := a.composerSurface.Bounds(); composer.H > 0 {
		bottom = min(bottom, composer.Y-8)
	}
	height := design.Controls().ScrollbarHeight
	return bounds.Y < bottom-height && bounds.Y+bounds.H > bottom && bounds.H > bottom-viewport.Y,
		bottom - height
}

func (a *App) transcriptTableScrollbar(state *transcriptTableState, width float32) {
	c := ui.Current()
	state.scroll.X = clampTableScroll(state.scroll.X, state.scroll.MaxX)
	if state.scroll.X != state.lastScroll {
		state.position = float64(state.scroll.X)
	}
	state.lastScroll = state.scroll.X
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.HorizontalScrollbar(c.Key(state.key("table-horizontal-scroll")), &state.position, state.scroll.MaxX, width).
		FillWidth().Label(tr("Scroll table horizontally")).OnChange(func() {
		state.scroll.X = float32(state.position)
		state.lastScroll = state.scroll.X
	})
}

func (a *App) transcriptTablePreview(table transcriptTableData, state *transcriptTableState, natural []float32) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep state.opened in a *ui.Signal and pass it
	ui.DialogBase(&state.opened, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, .45))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(max(0, width-48)).Height(max(0, height-48)).Padding(16).Gap(12).Radius(12).
			Background(a.palette.Background).Border(1, a.palette.Border).Label(tr("Table preview"))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(tr("Table preview")).Style(s.Grow(1), s.FontWeight(600))
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("close", tr("Close table preview")).OnClick(func() { state.opened = false })
		})
		widths := fitTranscriptTableWidths(natural, width-82)
		// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		scope := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Radius(12), s.Overflow(s.Clip)).Selectable().Role(ui.RoleTable)
		previous := a.linkSelection
		a.linkSelection = linkui.BeginSelection(scope)
		defer func() { a.linkSelection = previous }()
		scope.Children(func() {
			if len(table.rows) > 0 {
				ui.Column().Key(state.key("table-preview-header")).Style(s.Width(s.Fill), s.Overflow(s.ClipX)).Label(tr("Table preview header")).Children(func() {
					// TODO(mygo 1.0): .Width(sumTableWidths(widths)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Margin(-state.preview.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true), s.Margin(0, 0, 0, -state.preview.X)).Children(func() {
						a.transcriptTableRow(table.rows[0], widths, table.align, true, false)
					})
				})
			}
			ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Key(state.key("table-preview-content")).TrackScroll(&state.preview).
				Label(tr("Table preview contents")).Children(func() { a.transcriptTableRows(table, widths, false, &state.previewRows) })
		})
		a.linkSelection.Menu(scope)
	}).Key(state.key("table-preview-dialog"))

}

func (a *App) exportTranscriptTable(table transcriptTableData, image *transcriptTableImage) {
	window, choose := a.win, a.chooseTableExportPath
	extension, format := "csv", "CSV"
	if image != nil {
		extension, format = "png", "PNG"
	}
	title := a.t("Download table as CSV")
	if image != nil {
		title = a.t("Download table as PNG")
	}
	tooLarge := a.t("This table is too large to export as a PNG")
	a.backgroundTask(func() func() {
		var path string
		var err error
		if choose != nil {
			path, err = choose()
		} else if window != nil {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: title, DefaultPath: "table." + extension,
				Filters: []mygo.FileFilter{{Name: format, Extensions: []string{extension}}}})
		}
		if err == nil && path != "" {
			var content []byte
			if image == nil {
				content = []byte(table.csvText())
			} else if rendered := image.render(table); rendered != nil {
				var encoded bytes.Buffer
				err = png.Encode(&encoded, rendered)
				content = encoded.Bytes()
			} else {
				err = fmt.Errorf("%s", tooLarge)
			}
			if err == nil {
				err = os.WriteFile(path, content, 0600)
			}
		}
		return func() {
			if err != nil {
				a.notification(toastError, err.Error())
			} else if path != "" {
				a.notification(toastSuccess, a.t("Table exported"))
			}
		}
	})
}

// Keep floating point scroll positions finite when content shrinks mid-stream.
func clampTableScroll(value, maximum float32) float32 {
	if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
		return 0
	}
	return min(max(float32(0), value), max(float32(0), maximum))
}
