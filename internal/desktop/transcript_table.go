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
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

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

func (a *App) transcriptMarkdownBlock(c *ui.Context, document *parser.Document, index int) bool {
	if a.transcriptTableBlock(c, document, index) {
		return true
	}
	if a.state.Settings.Appearance.RenderMath && a.mathMarkdownBlock(c, document, index) {
		return true
	}
	return a.linkMarkdownBlock(c, document, index, a.md.Theme)
}

func (a *App) transcriptTableBlock(c *ui.Context, document *parser.Document, index int) bool {
	if document.Block(index).Kind != parser.Table {
		return false
	}
	root := ui.Column(c.Key(fmt.Sprintf("markdown-table:%d", document.Block(index).Start))).FillWidth().MinWidth(0).Shrink(0).Gap(8).
		Label(tr(c, "Markdown table")).Focusable()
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
	root.Bind(&state.root)
	bounds := state.root.Bounds(c)
	source := document.Source()[document.Block(index).Start:document.Block(index).End]
	if bounds.W <= 0 || state.measurement != bounds || state.source != source {
		state.measurement = bounds
		state.source = source
		c.After(time.Millisecond)
	}
	windowWidth, windowHeight := c.Size()
	width := bounds.W
	if width <= 0 {
		width = max(64, min(736, windowWidth-64))
	}
	natural := a.measureTranscriptTable(c, table, state)
	viewport := a.conversationViewport.Bounds(c)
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
		container := ui.Column(c).FillWidth().MinWidth(0).Shrink(0)
		if expanded {
			container.Width(drawWidth).Margin(0, 0, 0, -left)
		}
		container.Children(func() {
			frame := ui.Column(c.Key(state.key("table-frame"))).Bind(&state.frame).FillWidth().MinWidth(0).Shrink(0).
				Radius(12).Border(1, a.palette.Border).Background(a.palette.Background).Clip().Selectable().Role(ui.RoleTable).Label(tr(c, "Table frame"))
			services := c.Services()
			frame.PopoverMenu(func(menu *ui.Menu) {
				if menu.Item(tr(c, "Copy table as Markdown")).Chosen() {
					services.WriteClipboard(table.markdownText())
					a.notification(toastSuccess, a.t("Table copied"))
				}
				if canExpand {
					label := "Use conversation width"
					if state.expanded {
						label = "Restore table width"
					}
					if menu.Item(tr(c, label)).Chosen() {
						state.expanded = !state.expanded
						state.measurement = ui.Rect{}
					}
				}
				menu.EditItems()
			})
			frame.Children(func() {
				previous := a.linkSelection
				a.linkSelection = linkui.BeginSelection(frame)
				defer func() { a.linkSelection = previous }()
				scroll := ui.ScrollHorizontal(c.Key(state.key("table-content"))).TrackScroll(&state.scroll).Scrollbars(false).Shrink(0).
					FillWidth().Label(tr(c, "Table contents"))
				scroll.Children(func() {
					a.transcriptTableRows(c, table, widths, true, &state.rows)
				})
			})
			// The overlay lives outside the table's normal tab order.
			enterActions := root.Focused() && root.Shortcut(0, ui.KeyTab)
			ui.Overlay(c, func() {
				actions := ui.Row(c.Key(state.key("table-actions"))).Absolute()
				if !root.Hovered() && !root.FocusWithin() && !actions.Hovered() && !actions.FocusWithin() && !state.downloadOpen {
					return
				}
				frameBounds := state.frame.Bounds(c)
				if frameBounds.W <= 0 {
					return
				}
				controls := design.Controls()
				toolbarHeight := max(controls.ButtonHeight, design.TextSize(c, controls.FontSize)*1.5+2*controls.ButtonPaddingY) + 2*controls.BorderWidth
				bottom := frameBounds.Y + frameBounds.H
				// Keep the toolbar outside the table even when its top is near
				// the window edge, where AttachTo could flip or clamp it.
				if frameBounds.Y < toolbarHeight && windowHeight-bottom >= toolbarHeight {
					actions.Top(bottom)
				} else {
					actions.Bottom(windowHeight - frameBounds.Y)
				}
				actions.Right(windowWidth-frameBounds.X-frameBounds.W).
					AlignItems(ui.Center).Padding(0, 2).Radius(controls.ButtonRadius).
					Border(controls.BorderWidth, a.palette.Border).Background(a.palette.Card).Children(func() {
					a.transcriptTableActions(c, table, state, widths, drawWidth, root, enterActions)
				})
			})
			a.tableEdgeShadows(frame, state.scroll.X, state.scroll.MaxX)
			sticky, y := a.tableStickyScrollbar(c, state)
			sticky = sticky && !a.nestedMarkdownTable
			if state.scroll.MaxX > 1 {
				if sticky && !state.opened {
					// Keep its normal slot, so scrolling cannot change message height.
					ui.Box(c).Height(design.Controls().ScrollbarHeight)
					ui.Overlay(c, func() {
						ui.Column(c.Key(state.key("table-sticky-scrollbar"))).Absolute().Left(bounds.X - left).Top(y).Width(drawWidth).
							Background(a.palette.Background).Children(func() { a.transcriptTableScrollbar(c, state, drawWidth) })
					})
				} else {
					a.transcriptTableScrollbar(c, state, drawWidth)
				}
			}
		})
	})
	a.transcriptTablePreview(c, table, state, natural)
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

func (a *App) measureTranscriptTable(c *ui.Context, table transcriptTableData, state *transcriptTableState) []float32 {
	font, size := design.Font(a.state.Settings.Appearance.Font), design.TextSize(c, design.TextBase)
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
			width, _ := c.MeasureText(0, ui.Span{Text: cell.text, Font: font, Size: size})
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

func (a *App) transcriptTableRows(c *ui.Context, table transcriptTableData, widths []float32, header bool, state *transcriptTableRowsState) {
	root := ui.Column(c).Width(sumTableWidths(widths)).Shrink(0).Bind(&state.root)
	n := len(table.rows)
	appearance := a.state.Settings.Appearance
	windowWidth, windowHeight := c.Size()
	sameRows := len(state.data) == n && (n == 0 || &state.data[0] == &table.rows[0])
	if !sameRows || state.windowWidth != windowWidth || state.windowHeight != windowHeight || state.zoom != c.Zoom() || !slices.Equal(state.widths, widths) || !reflect.DeepEqual(state.theme, *a.md.Theme) || state.mathFont != appearance.MathFont || state.mathScale != appearance.MathScale || state.renderMath != appearance.RenderMath {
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
		if height := state.handles[i].Bounds(c).H; height > 0 && height != state.heights[i] {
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
	bounds := state.root.ScrolledBounds(c)
	if state.ready && !state.dynamic && bounds.H > 0 {
		first = max(0, sort.Search(n, func(i int) bool { return state.offsets[i+1] >= -bounds.Y })-2)
		last = min(n, sort.Search(n, func(i int) bool { return state.offsets[i] > windowHeight-bounds.Y })+2)
	}
	state.first, state.last, state.built = first, last, 0
	root.Children(func() {
		if state.ready && first > 0 {
			ui.Box(c.Key("table-rows-before")).Height(state.offsets[first]).Shrink(0)
		}
		for i := first; i < last; i++ {
			if i == 0 && !header {
				continue
			}
			c.Key(i)
			a.transcriptTableRow(c, table.rows[i], widths, table.align, i == 0, i == len(table.rows)-1).Bind(&state.handles[i])
			state.built++
		}
		if state.ready && last < n {
			ui.Box(c.Key("table-rows-after")).Height(state.offsets[n] - state.offsets[last]).Shrink(0)
		}
	})
	if !state.ready {
		c.After(time.Millisecond)
	}
}

func (a *App) transcriptTableRow(c *ui.Context, cells []transcriptTableCell, widths []float32, aligns []parser.Align, header, last bool) ui.Element {
	theme := *a.md.Theme
	if header {
		theme.Text, theme.Strong, theme.Link = a.palette.Muted, a.palette.Muted, a.palette.Muted
	}
	sourceSession := a.linkSource
	options := &markdown.Options{Theme: &theme, Extensions: a.md.Extensions, ShareSelection: true,
		OnLink: func(raw string) { a.openTranscriptLink(sourceSession, raw) }, LoadImage: a.md.LoadImage,
		Math: a.md.Math, InlineMath: a.md.InlineMath,
		LinkMenu: linkui.MarkdownMenu(c, a.linkConfig(sourceSession, "", c.Services()))}
	options.Block = func(c *ui.Context, document *parser.Document, index int) bool {
		previous := a.linkSource
		a.linkSource = sourceSession
		defer func() { a.linkSource = previous }()
		if a.state.Settings.Appearance.RenderMath && a.mathMarkdownBlock(c, document, index) {
			return true
		}
		return a.linkMarkdownBlock(c, document, index, &theme)
	}
	return drawTranscriptTableRow(c, cells, widths, aligns, header, last, a.palette, options, true)
}

func drawTranscriptTableRow(c *ui.Context, cells []transcriptTableCell, widths []float32, aligns []parser.Align, header, last bool, palette design.Tokens, options *markdown.Options, interactive bool) ui.Element {
	row := ui.Row(c).Width(sumTableWidths(widths)).Shrink(0).AlignItems(ui.Stretch).Role(ui.RoleRow)
	if !last {
		row.BorderWidth(0, 0, 1, 0).BorderColor(palette.Border)
	}
	if header {
		row.Background(palette.Background)
	} else if interactive && row.Hovered() {
		row.Background(palette.Hover.Alpha(.2))
	} else {
		row.Background(palette.Card)
	}
	row.Children(func() {
		for col, cell := range cells {
			c.Key(col)
			role, color := ui.RoleCell, palette.Text
			if header {
				role, color = ui.RoleColumnHeader, palette.Muted
			}
			box := ui.Column(c).Width(widths[col]).Shrink(0).Padding(8, 12).TextColor(color).Role(role).Label(cell.text)
			if col < len(cells)-1 {
				box.BorderWidth(0, 1, 0, 0).BorderColor(palette.Border)
			}
			align := ui.Start
			if aligns[col] == parser.AlignCenter {
				align = ui.Center
			} else if aligns[col] == parser.AlignRight {
				align = ui.End
			}
			box.Children(func() {
				markdown.View(c, cell.markdown, options).FillWidth().TextAlign(align)
			})
		}
	})
	return row
}

func (a *App) transcriptTableActions(c *ui.Context, table transcriptTableData, state *transcriptTableState, widths []float32, width float32, root ui.Element, enterActions bool) {
	const add, download, expand = "Add table to conversation", "Download", "Zoom in"
	controls := design.Controls()
	required := float32(6) // Group border and padding.
	for _, label := range []string{add, download, expand} {
		textWidth, _ := c.MeasureText(0, ui.Span{Text: tr(c, label), Size: design.TextSize(c, controls.FontSize)})
		required += textWidth + controls.IconSize + controls.ButtonGap + 2*controls.ButtonPaddingX
	}
	button := func(key, glyph, label string) ui.Element {
		label = tr(c, label)
		if width < required {
			return iconButton(c.Key(state.key(key)), glyph, label)
		}
		return buttonWithIcon(c.Key(state.key(key)), label, glyph, designsystem.ButtonPlain)
	}
	session := a.linkSource
	addButton := button("table-add", "plus", add)
	if enterActions {
		addButton.Focus()
	} else if addButton.Focused() && addButton.Shortcut(ui.Shift, ui.KeyTab) {
		root.Focus()
	}
	addButton.OnClick(func() {
		a.addTranscriptTableToDraft(session, table.markdownText())
	})
	image := transcriptTableImage{
		widths: widths, palette: a.palette, theme: *a.md.Theme, extensions: a.md.Extensions,
	}
	button("table-export", "arrow-down", download).PopoverMenuButton(func(menu *ui.Menu) {
		if menu.Item(tr(c, "Download CSV")).Chosen() {
			a.exportTranscriptTable(table, nil)
		}
		if menu.Item(tr(c, "Download image")).Chosen() {
			a.exportTranscriptTable(table, &image)
		}
	}, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &state.downloadOpen,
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

func (a *App) tableStickyScrollbar(c *ui.Context, state *transcriptTableState) (bool, float32) {
	bounds := state.frame.Bounds(c)
	viewport := a.conversationViewport.Bounds(c)
	if viewport.H <= 0 || bounds.H <= 0 {
		return false, 0
	}
	bottom := viewport.Y + viewport.H - 16
	if composer := a.composerSurface.Bounds(c); composer.H > 0 {
		bottom = min(bottom, composer.Y-8)
	}
	height := design.Controls().ScrollbarHeight
	return bounds.Y < bottom-height && bounds.Y+bounds.H > bottom && bounds.H > bottom-viewport.Y,
		bottom - height
}

func (a *App) transcriptTableScrollbar(c *ui.Context, state *transcriptTableState, width float32) {
	state.scroll.X = clampTableScroll(state.scroll.X, state.scroll.MaxX)
	if state.scroll.X != state.lastScroll {
		state.position = float64(state.scroll.X)
	}
	state.lastScroll = state.scroll.X
	designsystem.HorizontalScrollbar(c.Key(state.key("table-horizontal-scroll")), &state.position, state.scroll.MaxX, width).
		FillWidth().Label(tr(c, "Scroll table horizontally")).OnChange(func() {
		state.scroll.X = float32(state.position)
		state.lastScroll = state.scroll.X
	})
}

func (a *App) transcriptTablePreview(c *ui.Context, table transcriptTableData, state *transcriptTableState, natural []float32) {
	ui.DialogBase(c.Key(state.key("table-preview-dialog")), &state.opened, func(backdrop, panel ui.Element) {
		width, height := c.Size()
		backdrop.Background(ui.RGBA(0, 0, 0, .45))
		panel.Width(max(0, width-48)).Height(max(0, height-48)).Padding(16).Gap(12).Radius(12).
			Background(a.palette.Background).Border(1, a.palette.Border).Label(tr(c, "Table preview"))
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tr(c, "Table preview")).Grow(1).FontWeight(600)
			iconButton(c.Key(state.key("table-preview-close")), "close", tr(c, "Close table preview")).OnClick(func() { state.opened = false })
		})
		widths := fitTranscriptTableWidths(natural, width-82)
		scope := ui.Column(c).FillWidth().Grow(1).MinHeight(0).Border(1, a.palette.Border).Radius(12).Clip().Selectable().Role(ui.RoleTable)
		previous := a.linkSelection
		a.linkSelection = linkui.BeginSelection(scope)
		defer func() { a.linkSelection = previous }()
		scope.Children(func() {
			if len(table.rows) > 0 {
				ui.Column(c.Key(state.key("table-preview-header"))).FillWidth().ClipX().Label(tr(c, "Table preview header")).Children(func() {
					ui.Column(c).Width(sumTableWidths(widths)).Shrink(0).Margin(0, 0, 0, -state.preview.X).Children(func() {
						a.transcriptTableRow(c, table.rows[0], widths, table.align, true, false)
					})
				})
			}
			ui.ScrollBoth(c.Key(state.key("table-preview-content"))).TrackScroll(&state.preview).FillWidth().Grow(1).MinHeight(0).
				Label(tr(c, "Table preview contents")).Children(func() { a.transcriptTableRows(c, table, widths, false, &state.previewRows) })
		})
		a.linkSelection.Menu(c, scope)
	})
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
