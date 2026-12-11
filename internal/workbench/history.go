package workbench

import (
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The topological lane transition follows Zeron's history.rs layout_graph.
// Lane identities survive merges independently of their current screen column.
type historyLane struct {
	id, color int
	target    string
}
type historySegment struct {
	from, to, color int
	shape           string
}
type historyRow struct {
	column, color int
	segments      []historySegment
}

func layoutHistory(commits []contracts.Commit) ([]historyRow, int) {
	var lanes []historyLane
	nextID, nextColor, maxColumns := 0, 0, 0
	rows := make([]historyRow, 0, len(commits))
	indexOf := func(lanes []historyLane, id int) int {
		for i, l := range lanes {
			if l.id == id {
				return i
			}
		}
		return 0
	}
	for _, commit := range commits {
		before := slices.Clone(lanes)
		var incoming []int
		resolved := map[int]bool{}
		for i, l := range before {
			if l.target == commit.SHA {
				incoming = append(incoming, i)
				resolved[l.id] = true
			}
		}
		column, color := len(before), nextColor
		primaryID := -1
		if len(incoming) > 0 {
			column = incoming[0]
			color = before[column].color
			primaryID = before[column].id
		} else {
			nextColor++
		}
		next := make([]historyLane, 0, len(before)+len(commit.Parents))
		for _, l := range before {
			if !resolved[l.id] {
				next = append(next, l)
			}
		}
		var outgoing []historyLane
		if len(commit.Parents) > 0 {
			if primaryID < 0 {
				primaryID = nextID
				nextID++
			}
			l := historyLane{primaryID, color, commit.Parents[0]}
			next = slices.Insert(next, min(column, len(next)), l)
			outgoing = append(outgoing, l)
		}
		offset := 1
		for _, parent := range commit.Parents[min(1, len(commit.Parents)):] {
			found := false
			for _, l := range next {
				if l.target == parent {
					outgoing = append(outgoing, l)
					found = true
					break
				}
			}
			if found {
				continue
			}
			l := historyLane{nextID, nextColor, parent}
			nextID++
			nextColor++
			primary := min(column, len(next))
			if primaryID >= 0 {
				primary = indexOf(next, primaryID)
			}
			next = slices.Insert(next, min(primary+offset, len(next)), l)
			offset++
			outgoing = append(outgoing, l)
		}
		row := historyRow{column: column, color: color}
		for from, l := range before {
			if !resolved[l.id] {
				row.segments = append(row.segments, historySegment{from, indexOf(next, l.id), l.color, "through"})
			}
		}
		for _, from := range incoming {
			row.segments = append(row.segments, historySegment{from, column, before[from].color, "incoming"})
		}
		for _, l := range outgoing {
			row.segments = append(row.segments, historySegment{column, indexOf(next, l.id), l.color, "outgoing"})
		}
		maxColumns = max(maxColumns, len(before), len(next), column+1)
		rows = append(rows, row)
		lanes = next
	}
	return rows, maxColumns
}

func historyGraph(row historyRow, columns int, head bool, p design.Tokens) {
	colors := []style.Color{p.Accent, p.ANSI[6], p.Success, p.Warning, p.Danger, p.ANSI[5]}
	width := max(float32(48), float32(columns)*12+18)
	// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Width(width), style.Height(36)).Draw(func(painter *ui.Painter, r ui.Rect) {
		x := func(lane int) float32 { return r.X + 12 + float32(lane)*12 }
		for _, segment := range row.segments {
			y0, y1 := r.Y, r.Y+36
			if segment.shape == "incoming" {
				y1 = r.Y + 18
			}
			if segment.shape == "outgoing" {
				y0 = r.Y + 18
			}
			line := (&ui.Path{}).MoveTo(x(segment.from), y0)
			middle := (y0 + y1) / 2
			line.CubeTo(x(segment.from), middle, x(segment.to), middle, x(segment.to), y1)
			painter.StrokePath(line, 1.5, colors[segment.color%len(colors)])
		}
		cx, cy := x(row.column), r.Y+18
		painter.Fill(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, colors[row.color%len(colors)], 3)
		if head {
			painter.Border(ui.Rect{X: cx - 5, Y: cy - 5, W: 10, H: 10}, colors[row.color%len(colors)], 1.5, 5)
		}
	})
}

func (s *State) historyView() {
	c := ui.Current()
	p := s.palette()
	rows, columns := layoutHistory(s.gitHistory.result.Commits)
	graphWidth := max(float32(48), float32(columns)*12+18)
	viewport := ui.Column().Key("history-surface").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	width := viewport.Bounds().W
	if width <= 0 {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, _ = c.Size()
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	lastWidth := ui.Local(viewport, "width", func() float32 { return -1 })
	if *lastWidth != width {
		*lastWidth = width
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Millisecond)
	}
	// Leave metadata in the commit details when the tools pane is narrow.
	compact := width > 0 && width < 400
	viewport.Children(func() {
		ui.Row().Style(style.Height(36), style.Padding(0, 12), style.Align(style.Center), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !compact {
				ui.Text(tr("History")).Style(style.FontWeight(500))
			}
			ui.Spacer()
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.TextButton(c.Key("history-refresh"), tr("Refresh"), designsystem.ButtonPlain).Disabled(s.gitHistory.loading).OnClick(func() { s.refreshGitHistory(true) })
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep s.historySearch in a *ui.Signal and pass it
			// TODO(mygo 1.0): .Background(p.Input) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.TextInputBase(&s.historySearch).Placeholder(tr("Search commits")).Label(tr("Search commits")).
				Style(style.Width(196), style.MinWidth(0), style.Shrink(1), style.Padding(5, 8), style.Radius(6), style.Background(p.Input))
		})
		// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(28), style.Padding(0, 8), style.TextColor(p.Muted), style.FontSize(design.TextSize(design.TextSmall)), style.BorderColor(p.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			// TODO(mygo 1.0): .Width(graphWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(graphWidth))
			ui.Text(tr("Commit")).Style(style.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !compact {
				ui.Text(tr("Author")).Style(style.Width(88))
				ui.Text(tr("Date")).Style(style.Width(88))
				ui.Text(tr("SHA")).Style(style.Width(74))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.gitHistory.loading {
			ui.Text(tr("Loading Git history…"))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.gitHistory.error != "" {
			// TODO(mygo 1.0): .TextColor(p.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Could not load Git history")).Style(style.TextColor(p.Danger))
			ui.Text(s.gitHistory.error)
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !s.gitHistory.result.Repository {
			ui.Text(tr("The current directory is not a Git repository."))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(s.gitHistory.result.Commits) == 0 {
			ui.Text(tr("This repository has no commits yet."))
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.gitHistory.result.Truncated {
			ui.Text(tr("Showing the latest 500 commits."))
		}
		matched := false
		for _, commit := range s.gitHistory.result.Commits {
			if strings.Contains(strings.ToLower(commit.SHA+commit.Subject+commit.Author), strings.ToLower(s.historySearch)) {
				matched = true
				break
			}
		}
		if !matched {
			ui.Text(tr("No matching commits."))
			return
		}
		ui.ScrollView().Style(style.Grow(1), style.Width(style.Fill), style.Padding(0, 8)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, commit := range s.gitHistory.result.Commits {
				if !strings.Contains(strings.ToLower(commit.SHA+commit.Subject+commit.Author), strings.ToLower(s.historySearch)) {
					continue
				}
				row := ui.ButtonBase().Key(commit.SHA).Label(commit.Subject).Style(style.Width(style.Fill), style.Height(36)).
					OnClick(func() { s.commitID = commit.SHA; s.commitOpen = true })
				row.Children(func() {
					historyGraph(rows[i], columns, commitIsHead(commit), p)
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center)).Children(func() {
						if !compact {
							for _, ref := range commit.Refs {
								// TODO(mygo 1.0): .Background(p.Active) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								// TODO(mygo 1.0): .TextColor(p.Readable(p.Accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(ref).Style(style.FontSize(design.TextSize(design.TextSmall)), style.Padding(2, 5), style.Radius(4), style.Background(p.Active), style.TextColor(p.Readable(p.Accent)), style.SingleLine(true), style.MaxWidth(112))
							}
						}
						title := ui.Text(commit.Subject).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
						ui.TooltipWhenTruncated(row, title, commit.Subject)
					})
					if !compact {
						// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(commit.Author).Style(style.Width(88), style.SingleLine(true), style.TextColor(p.Muted), style.FontSize(design.TextSize(design.TextSmall)))
						// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(date(commit.AuthoredAt, "Jan 2")).Style(style.Width(88), style.SingleLine(true), style.TextColor(p.Muted), style.FontSize(design.TextSize(design.TextSmall)))
						// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(shortSHA(commit.SHA)).Style(style.Width(74), style.Font("Geist Mono"), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(p.Muted))
					}
				}).ContextMenu(func(m *ui.Menu) {
					m.Item(tr("Copy commit SHA")).OnClick(func() {
						// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
						c.Services().WriteClipboard(commit.SHA)
					})
				})
			}
		})
	})
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep s.commitOpen in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&s.commitOpen, func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, commit := range s.gitHistory.result.Commits {
			if commit.SHA != s.commitID {
				continue
			}
			ui.Text(commit.Subject).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(600))
			ui.Text(commit.SHA).Style(style.Font("Geist Mono"), style.FontSize(design.TextSize(design.TextSmall))).Selectable()
			if len(commit.Refs) > 0 {
				refs := strings.Join(commit.Refs, ", ")
				label := ui.Text(refs).Style(style.MaxLines(3)).Selectable()
				ui.TooltipWhenTruncated(label, label, refs)
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(commit.Author)
				ui.Text(tr(date(commit.AuthoredAt, "Jan 2, 2006 15:04")))
			})
			ui.Text(tr("Parents: ") + tr(strings.Join(commit.Parents, ", "))).Style(style.FontSize(design.TextSize(design.TextSmall))).Selectable()
			ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
				designsystem.TextButton(tr("Copy SHA"), designsystem.ButtonPlain).OnClick(func() { c.Services().WriteClipboard(commit.SHA) })
				designsystem.TextButton(tr("Close"), designsystem.ButtonPlain).OnClick(func() { s.commitOpen = false })
			})
		}
	})
}

func commitIsHead(commit contracts.Commit) bool {
	for _, ref := range commit.Refs {
		if ref == "HEAD" || strings.HasPrefix(ref, "HEAD -> ") {
			return true
		}
	}
	return false
}
