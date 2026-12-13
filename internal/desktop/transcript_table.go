package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/linkui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type transcriptTableState struct {
	rows, previewRows                 transcriptTableRowsState
	dataGeneration, measureGeneration uint64
	measureFont                       ui.Font
	id                                string
	scroll, preview                   *ui.ScrollState
	widths                            []float32
	opened, downloadOpen              *ui.Signal[bool]
	frame                             *ui.Signal[ui.Rect]
}

func (state *transcriptTableState) previewOpen() *ui.Signal[bool] {
	if state.opened == nil {
		state.opened = ui.NewSignal(false)
	}
	return state.opened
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
	state := &transcriptTableState{id: strconv.FormatUint(root.ID(), 10), dataGeneration: 1,
		scroll: ui.NewScrollState(), downloadOpen: ui.NewSignal(false), frame: ui.NewSignal(ui.Rect{})}
	table := readTranscriptTable(document, index)
	natural := a.measureTranscriptTable(table, state)
	viewport := c.Size()
	rootSize := root.Size()
	source, selection := a.linkSource, a.linkSelection
	layout, nested := a.transcriptTableLayout, a.nestedMarkdownTable
	expanded := ui.NewSignal(false)
	hovered := ui.NewSignal(false)
	focusActions := ui.NewSignal(false)
	var cancelHoverExit func()
	clearHoverExit := func() {
		if cancelHoverExit != nil {
			cancelHoverExit()
			cancelHoverExit = nil
		}
	}
	ui.OnCleanup(clearHoverExit)
	root.OnHover(func(inside bool) {
		clearHoverExit()
		if inside {
			hovered.Set(true)
			return
		}
		// The attached toolbar receives its own hover event after the table's.
		cancelHoverExit = c.After(0, func() {
			cancelHoverExit = nil
			hovered.Set(false)
		})
	}).OnShortcut(0, ui.KeyTab, func() {
		if root.Focused() {
			focusActions.Set(true)
		}
	})
	type geometry struct {
		width, left, full float32
		canExpand         bool
	}
	root.Children(func() {
		ui.DynamicOn(func() geometry {
			bounds := root.Bounds()
			window := viewport.Get()
			width := rootSize.Get().Width
			if width <= 0 {
				width = max(64, min(736, window.Width-64))
			}
			room := a.conversationViewport
			if room.W <= 0 {
				room.W = window.Width
			}
			reserve, _ := a.infoVisibility()
			room.W = max(0, room.W-reserve)
			left, full := tableExpandedGeometry(bounds, room)
			if layout.viewport > 0 && document.Block(index).Parent == 0 {
				width = max(0, min(layout.width, layout.viewport)-2*layout.padding)
				left = max(0, (layout.viewport-width)/2-16)
				full = width + 2*left
			}
			canExpand := !nested && sumTableWidths(natural) > width+1 && full > width+16
			if expanded.Get() && canExpand {
				return geometry{full, left, full, canExpand}
			}
			return geometry{width, 0, full, canExpand}
		}, func(g geometry) {
			prevSource, prevSelection := a.linkSource, a.linkSelection
			a.linkSource, a.linkSelection = source, selection
			defer func() { a.linkSource, a.linkSelection = prevSource, prevSelection }()
			widths := fitTranscriptTableWidths(natural, g.width)
			container := ui.Column().Style(s.Width(g.width), s.MinWidth(0), s.NoShrink(true))
			if g.left > 0 {
				container.Style(s.Margin(0, 0, 0, -g.left))
			}
			container.Children(func() {
				frame := ui.Column().Key(state.key("table-frame")).Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Background), s.Overflow(s.Clip)).Selectable().Role(ui.RoleTable).Label(tr("Table frame"))
				frame.PopoverMenu(func(menu *ui.Menu) {
					menu.Item(tr("Copy table as Markdown")).OnClick(func() {
						c.WriteClipboard(table.markdownText())
						a.notification(toastSuccess, a.t("Table copied"))
					})
					if g.canExpand {
						label := "Use conversation width"
						if expanded.Peek() {
							label = "Restore table width"
						}
						menu.Item(tr(label)).OnClick(func() { expanded.Set(!expanded.Peek()) })
					}
					menu.EditItems()
				})
				frame.Children(func() {
					previous := a.linkSelection
					a.linkSelection = linkui.BeginSelection(frame)
					defer func() { a.linkSelection = previous }()
					ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.NoShrink(true), s.Width(s.Fill)).
						Key(state.key("table-content")).TrackScroll(state.scroll).Scrollbars(false).Label(tr("Table contents")).
						Children(func() { a.transcriptTableRows(table, widths, true, &state.rows) })
				})
				a.tableEdgeShadows(frame, state)
				toolsHover := ui.NewSignal(false)
				toolsFocus := ui.NewSignal(false)
				ui.Show(func() bool {
					return hovered.Get() || root.FocusWithin() || toolsHover.Get() || toolsFocus.Get() || focusActions.Get() || state.downloadOpen.Get()
				}, func() {
					ui.AttachTo(frame, ui.Placement{Side: ui.SideTop, Align: s.End, EdgeMargin: 8}, func(panel ui.Element) {
						spec := design.Controls()
						panel.Key(state.key("table-actions")).OnHover(toolsHover.Set).Style(s.Direction(s.Horizontal),
							s.Align(s.Center), s.Padding(0, 2), s.Radius(spec.ButtonRadius), s.BorderWidth(spec.BorderWidth),
							s.BorderColor(a.palette.Border), s.Background(a.palette.Card))
						ui.Watch(panel.FocusWithin, func(on, _ bool) { toolsFocus.Set(on) })
						a.transcriptTableActions(table, state, widths, g.width, root, focusActions, toolsFocus, source)
					})
				})
				ui.Show(func() bool { return state.scroll.MaxX() > 1 }, func() {
					sticky := func() bool {
						show, _ := a.tableStickyScrollbar(state)
						return show && !nested && !state.previewOpen().Get()
					}
					ui.Show(sticky, func() {
						ui.Box().Style(s.Height(design.Controls().ScrollbarHeight))
						ui.Overlay(func() {
							ui.Column().Key(state.key("table-sticky-scrollbar")).Style(s.Position(s.Absolute),
								s.Left(func() float32 { return state.frame.Get().X }),
								s.Top(func() float32 { _, y := a.tableStickyScrollbar(state); return y }),
								s.Width(g.width), s.Background(a.palette.Background)).
								Children(func() { a.transcriptTableScrollbar(state, g.width) })
						})
					}, func() { a.transcriptTableScrollbar(state, g.width) })
				})
			})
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
			width := c.ShapeText(cell.text, s.Of(s.Font(font), s.FontSize(size)), 0).Width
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
	data               [][]transcriptTableCell
	dynamic, ready     bool
	first, last, built int
}

func (a *App) transcriptTableRows(table transcriptTableData, widths []float32, header bool, state *transcriptTableRowsState) {
	c := ui.Current()
	viewport := c.Size()
	source, selection := a.linkSource, a.linkSelection
	root := ui.Column().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true))
	n := len(table.rows)
	start := 0
	if !header && n > 0 {
		start = 1
	}
	dynamic := state.dynamic
	for _, row := range table.rows {
		for _, cell := range row {
			if strings.Contains(cell.markdown, "![") || a.state.Settings.Appearance.RenderMath && strings.Contains(cell.markdown, "$") {
				dynamic = true
			}
		}
	}
	*state = transcriptTableRowsState{data: table.rows, dynamic: dynamic}
	heights, offsets := make([]float32, n), make([]float32, n+1)
	type rowRange struct{ first, last int }
	visible := ui.NewSignal(rowRange{start, n})
	measured := start
	state.ready = measured == n
	var bounds ui.Rect
	var cancel func()
	updateRange := func() {
		cancel = nil
		if !state.ready || dynamic || bounds.H <= 0 {
			return
		}
		for i, height := range heights {
			offsets[i+1] = offsets[i] + height
		}
		first := max(start, sort.Search(n, func(i int) bool { return offsets[i+1] >= -bounds.Y })-2)
		last := min(n, sort.Search(n, func(i int) bool { return offsets[i] > viewport.Get().Height-bounds.Y })+2)
		visible.Set(rowRange{first, max(first, last)})
	}
	schedule := func() {
		if cancel == nil && !dynamic {
			cancel = c.After(0, updateRange)
		}
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	root.DrawOver(func(_ *ui.Painter, _ ui.Rect) {
		next := root.Bounds()
		if bounds != next {
			bounds = next
			schedule()
		}
	})
	ui.Watch(viewport.Get, func(_, _ ui.Size) { schedule() })
	root.Children(func() {
		ui.DynamicOn(visible.Get, func(r rowRange) {
			previousSource, previousSelection := a.linkSource, a.linkSelection
			a.linkSource, a.linkSelection = source, selection
			defer func() { a.linkSource, a.linkSelection = previousSource, previousSelection }()
			state.first, state.last, state.built = r.first, r.last, r.last-r.first
			if r.first > start {
				ui.Box().Key("table-rows-before").Style(s.Height(offsets[r.first]), s.NoShrink(true))
			}
			for i := r.first; i < r.last; i++ {
				row := a.transcriptTableRow(table.rows[i], widths, table.align, i == 0, i == n-1).Key(i)
				ui.Watch(row.Size().Get, func(size, _ ui.Size) {
					if size.Height <= 0 || size.Height == heights[i] {
						return
					}
					if heights[i] == 0 {
						measured++
						state.ready = measured == n
					}
					heights[i] = size.Height
					schedule()
				})
			}
			if r.last < n {
				ui.Box().Key("table-rows-after").Style(s.Height(offsets[n]-offsets[r.last]), s.NoShrink(true))
			}
		})
	})
}

func (a *App) transcriptTableRow(cells []transcriptTableCell, widths []float32, aligns []parser.Align, header, last bool) ui.Element {
	c := ui.Current()
	theme := *a.md.Theme
	if header {
		theme.Text, theme.Strong, theme.Link = a.palette.Muted, a.palette.Muted, a.palette.Muted
	}
	sourceSession := a.linkSource
	options := &markdown.Options{Theme: &theme, Extensions: a.md.Extensions, ShareSelection: true,
		OnLink: func(raw string) { a.openTranscriptLink(sourceSession, raw) }, LoadImage: a.md.LoadImage,
		Math: a.md.Math, InlineMath: a.md.InlineMath,
		LinkMenu: linkui.MarkdownMenu(a.linkConfig(sourceSession, "", c.OpenURL))}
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
	row := ui.Row().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true), s.Align(s.Stretch)).Role(ui.RoleRow)
	if !last {
		row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(palette.Border))
	}
	if header {
		row.Style(s.Background(palette.Background))
	} else {
		row.Style(s.Background(palette.Card))
		if interactive {
			row.Style(s.Hover(s.Background(palette.Hover.Alpha(.2))))
		}
	}
	row.Children(func() {
		for col, cell := range cells {
			role, color := ui.RoleCell, palette.Text
			if header {
				role, color = ui.RoleColumnHeader, palette.Muted
			}
			box := ui.Column().Key(col).Style(s.Width(widths[col]), s.NoShrink(true), s.Padding(8, 12), s.TextColor(color)).Role(role).Label(cell.text)
			if col < len(cells)-1 {
				box.Style(s.BorderWidth(0, 1, 0, 0), s.BorderColor(palette.Border))
			}
			align := s.Start
			if aligns[col] == parser.AlignCenter {
				align = s.Center
			} else if aligns[col] == parser.AlignRight {
				align = s.End
			}
			box.Children(func() {
				markdown.View(cell.markdown, options).Style(s.Width(s.Fill), s.TextAlign(align))
			})
		}
	})
	return row
}

func (a *App) transcriptTableActions(table transcriptTableData, state *transcriptTableState, widths []float32, width float32, root ui.Element, enterActions, toolsFocus *ui.Signal[bool], session string) {
	c := ui.Current()
	const add, download, expand = "Add table to conversation", "Download", "Zoom in"
	controls := design.Controls()
	required := float32(6) // Group border and padding.
	for _, label := range []string{add, download, expand} {
		textWidth := c.ShapeText(tr(label), s.FontSize(design.TextSize(controls.FontSize)), 0).Width
		required += textWidth + controls.IconSize + controls.ButtonGap + 2*controls.ButtonPaddingX
	}
	button := func(key, glyph, label string) ui.Element {
		label = tr(label)
		if width < required {
			return iconButton(glyph, label).Key(state.key(key))
		}
		return buttonWithIcon(label, glyph, designsystem.ButtonPlain).Key(state.key(key))
	}
	addButton := button("table-add", "plus", add)
	ui.Watch(enterActions.Get, func(enter, _ bool) {
		if enter {
			cancel := c.After(0, func() {
				addButton.Focus(ui.FocusOptions{PreventScroll: true, FocusVisible: true})
				toolsFocus.Set(addButton.Focused())
				enterActions.Set(false)
			})
			ui.OnCleanup(cancel)
		}
	})
	addButton.OnShortcut(ui.Shift, ui.KeyTab, func() {
		root.Focus(ui.FocusOptions{PreventScroll: true, FocusVisible: true})
	})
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
		Placement: ui.Placement{Side: ui.SideBottom, Align: s.End}, Open: state.downloadOpen,
	})
	button("table-preview", "expand-arrows", expand).OnClick(func() {
		state.previewOpen().Set(true)
	})
}

func (a *App) addTranscriptTableToDraft(sessionID, table string) {
	draft, focus := &a.draft, &a.focusComposer
	if side := a.sideComposers[sessionID]; sessionID != a.sessionID && side != nil {
		for _, session := range a.state.Sessions {
			if session.ID == sessionID && !session.ManagedExecution() {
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

func (a *App) tableEdgeShadows(frame ui.Element, state *transcriptTableState) {
	c := ui.Current()
	ui.Effect(func() { state.scroll.X(); state.scroll.MaxX(); frame.Repaint() })
	color := a.palette.Text.Alpha(.1)
	frame.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if state.frame.Peek() != r {
			c.After(0, func() {
				if frame.Valid() {
					state.frame.Set(r)
				}
			})
		}
		offset, maximum := state.scroll.X(), state.scroll.MaxX()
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
	bounds := state.frame.Get()
	viewport := a.conversationViewport
	if viewport.H <= 0 || bounds.H <= 0 {
		return false, 0
	}
	bottom := viewport.Y + viewport.H - 16
	if composer := a.composerSurface; composer.H > 0 {
		bottom = min(bottom, composer.Y-8)
	}
	height := design.Controls().ScrollbarHeight
	return bounds.Y < bottom-height && bounds.Y+bounds.H > bottom && bounds.H > bottom-viewport.Y,
		bottom - height
}

func (a *App) transcriptTableScrollbar(state *transcriptTableState, width float32) {
	ui.DynamicOn(state.scroll.MaxX, func(maximum float32) {
		position := ui.NewSignal(float64(state.scroll.X()))
		ui.Watch(state.scroll.X, func(x, _ float32) { position.Set(float64(x)) })
		designsystem.HorizontalScrollbarSignal(position, maximum, width).Key(state.key("table-horizontal-scroll")).
			Style(s.Width(s.Fill)).Label(tr("Scroll table horizontally")).OnChange(func() {
			state.scroll.ScrollTo(float32(position.Peek()), state.scroll.Y())
		})
	})
}

func (a *App) transcriptTablePreview(table transcriptTableData, state *transcriptTableState, natural []float32) {
	viewport := ui.Current().Size()
	if state.preview == nil {
		state.preview = ui.NewScrollState()
	}
	ui.DialogBase(state.previewOpen(), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .45)))
		panel.Key(state.key("table-preview-dialog")).Style(
			s.Width(func() float32 { return max(0, viewport.Get().Width-48) }),
			s.Height(func() float32 { return max(0, viewport.Get().Height-48) }), s.Padding(16), s.Gap(12), s.Radius(12),
			s.Background(a.palette.Background), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Label(tr("Table preview"))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(tr("Table preview")).Style(s.Grow(1), s.FontWeight(600))
			iconButton("close", tr("Close table preview")).Key(state.key("table-preview-close")).OnClick(func() { state.previewOpen().Set(false) })
		})
		scope := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Radius(12), s.Overflow(s.Clip)).Selectable().Role(ui.RoleTable)
		selection := linkui.BeginSelection(scope)
		scope.Children(func() {
			ui.DynamicOn(func() float32 { return viewport.Get().Width }, func(width float32) {
				previous := a.linkSelection
				a.linkSelection = selection
				defer func() { a.linkSelection = previous }()
				widths := fitTranscriptTableWidths(natural, width-82)
				if len(table.rows) > 0 {
					ui.Column().Key(state.key("table-preview-header")).Style(s.Width(s.Fill), s.Overflow(s.ClipX)).Label(tr("Table preview header")).Children(func() {
						ui.Column().Style(s.Width(sumTableWidths(widths)), s.NoShrink(true), s.MarginLeft(func() float32 { return -state.preview.X() })).Children(func() {
							a.transcriptTableRow(table.rows[0], widths, table.align, true, false)
						})
					})
				}
				ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Key(state.key("table-preview-content")).TrackScroll(state.preview).
					Label(tr("Table preview contents")).Children(func() { a.transcriptTableRows(table, widths, false, &state.previewRows) })
			})
		})
		selection.Menu(scope)
	})

}

func (a *App) exportTranscriptTable(table transcriptTableData, exportImage *transcriptTableImage) {
	window, choose := a.win, a.chooseTableExportPath
	extension, format := "csv", "CSV"
	if exportImage != nil {
		extension, format = "png", "PNG"
	}
	title := a.t("Download table as CSV")
	if exportImage != nil {
		title = a.t("Download table as PNG")
	}
	tooLarge := a.t("This table is too large to export as a PNG")
	work := func() func() {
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
			if exportImage == nil {
				content = []byte(table.csvText())
			} else {
				var rendered *image.RGBA
				render := func() { rendered = exportImage.render(table) }
				if window != nil {
					// A detached render uses MyGo's UI graph. Run it on the
					// main thread outside the originating input event.
					mygo.RunOnMain(render)
				} else {
					render()
				}
				if rendered == nil {
					err = fmt.Errorf("%s", tooLarge)
				} else {
					var encoded bytes.Buffer
					err = png.Encode(&encoded, rendered)
					content = encoded.Bytes()
				}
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
	}
	if a.scheduleTableExport != nil {
		a.scheduleTableExport(func() { a.backgroundTask(work) })
		return
	}
	a.backgroundTask(work)
}

// Keep floating point scroll positions finite when content shrinks mid-stream.
func clampTableScroll(value, maximum float32) float32 {
	if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
		return 0
	}
	return min(max(float32(0), value), max(float32(0), maximum))
}
