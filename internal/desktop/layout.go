package desktop

import (
	"gcode/internal/design"
	"gcode/internal/worklayout"
)

type panelAllocation struct {
	Sidebar, Right, Files bool
	SidebarLimit          float32
}

type panelWidths struct {
	Sidebar, Chat, Right, Files float32
}

// The workspace's four regions are leaves of one horizontal split tree
// (docs/workspace-split.md sections 3 and 12): sidebar, conversation, tools
// workspace and files dock, left to right. worklayout.Layout is the single
// source of the columns' rectangles; the ratios follow the widths the columns
// take this frame, so a preference the window cannot honour is squeezed without
// ever being overwritten.
const (
	columnSidebar worklayout.PaneID = "sidebar"
	columnChat    worklayout.PaneID = "chat"
	columnRight   worklayout.PaneID = "right"
	columnFiles   worklayout.PaneID = "files"
)

// panelMinimums is the one table of column floors: the panel minimums the
// window has always enforced, in the shape the split tree and the settled
// allocation both read.
type panelMinimums struct {
	Sidebar, Chat, Right, Files float32
}

// panelFloors are the settled minimums, reused unchanged from design.
var panelFloors = panelMinimums{
	Sidebar: design.SidebarMin,
	Chat:    design.ChatMin,
	Right:   design.RightMin,
	Files:   design.FilesMin,
}

// of reports the floor of one column.
func (m panelMinimums) of(id worklayout.PaneID) float32 {
	switch id {
	case columnSidebar:
		return m.Sidebar
	case columnChat:
		return m.Chat
	case columnRight:
		return m.Right
	case columnFiles:
		return m.Files
	}
	return 0
}

// constraints folds the same floors into the tree's own minimum table, so a
// split decision (SplitAt, DropZone) reads the window's minimums rather than a
// second copy of them. The sidebar and the files dock are workspace leaves to
// the geometry layer, which only feeds minimum sizes; their own floors are
// spelled out here.
func (m panelMinimums) constraints(area worklayout.Rect) worklayout.Constraints {
	c := worklayout.DefaultConstraints()
	c.Area = area
	c.SessionMin.W = float64(m.Chat)
	c.WorkspaceMin.W = float64(min(m.Right, m.Files))
	return c
}

// panelColumn is one visible leaf and the width it takes this frame.
type panelColumn struct {
	ID    worklayout.PaneID
	Kind  worklayout.PaneKind
	Width float32
}

// columns lists the leaves the fit shows, in window order. A collapse still
// easing to zero keeps its leaf until its column reaches zero, with the width
// the frame paints.
func (w panelWidths) columns(fit panelAllocation) []panelColumn {
	var cols []panelColumn
	add := func(id worklayout.PaneID, kind worklayout.PaneKind, width float32, shown bool) {
		if !shown || width <= 0 {
			return
		}
		cols = append(cols, panelColumn{ID: id, Kind: kind, Width: width})
	}
	// The sidebar and the files dock are lists, not split payloads; the
	// geometry layer's kinds only bound a SplitAt, which never runs on them.
	add(columnSidebar, worklayout.PaneKindWorkspace, w.Sidebar, fit.Sidebar)
	add(columnChat, worklayout.PaneKindSession, w.Chat, true)
	add(columnRight, worklayout.PaneKindWorkspace, w.Right, fit.Right)
	add(columnFiles, worklayout.PaneKindWorkspace, w.Files, fit.Files)
	return cols
}

// panelTree chains the columns into a left-to-right split tree. Each split's
// ratio is the share its first child takes of the remaining width, which is
// exactly the share the settled allocation gave it.
func panelTree(cols []panelColumn) worklayout.Tree {
	if len(cols) == 0 {
		return nil
	}
	last := cols[len(cols)-1]
	var node worklayout.Tree = &worklayout.Leaf{Kind: last.Kind, ID: last.ID}
	rest := float64(last.Width)
	for i := len(cols) - 2; i >= 0; i-- {
		width := float64(cols[i].Width)
		node = &worklayout.Split{
			Axis:   worklayout.AxisHorizontal,
			Ratio:  width / (width + rest),
			First:  &worklayout.Leaf{Kind: cols[i].Kind, ID: cols[i].ID},
			Second: node,
		}
		rest += width
	}
	return node
}

// panelFrame is one frame's allocation: the tree, the leaf rectangles the
// renderer places the columns in, and the widths the rest of the window reads.
type panelFrame struct {
	Widths  panelWidths
	Tree    worklayout.Tree
	Rects   map[worklayout.PaneID]worklayout.Rect
	Columns []panelColumn
}

// panelFrameOf lays the settled widths out through the tree.
func panelFrameOf(viewport, sidebar, files, right float32, fit panelAllocation, expanded bool) panelFrame {
	widths := settledWidths(viewport, sidebar, files, right, fit, expanded)
	return panelFrameOfWidths(widths, fit, float64(max(viewport, 0)), 0)
}

// panelFrameOfWidths lays out the widths a frame paints, which during an open
// or close animation are the ones being tweened rather than the settled ones.
// The tree's ratios are derived from the widths this frame, not stored, so the
// allocation stays the authority on a preference while worklayout owns the
// geometry.
func panelFrameOfWidths(widths panelWidths, fit panelAllocation, viewport, height float64) panelFrame {
	cols := widths.columns(fit)
	tree := panelTree(cols)
	rects := worklayout.Layout(tree, worklayout.Rect{W: viewport, H: height})
	return panelFrame{Widths: widthsOf(cols, rects), Tree: tree, Rects: rects, Columns: cols}
}

// widthsOf reads the columns back from the tree's rectangles. Rounding is left
// to the renderer: the values sum to the viewport because the last column is
// derived by subtraction.
func widthsOf(cols []panelColumn, rects map[worklayout.PaneID]worklayout.Rect) panelWidths {
	var widths panelWidths
	for _, col := range cols {
		width := float32(rects[col.ID].W)
		switch col.ID {
		case columnSidebar:
			widths.Sidebar = width
		case columnChat:
			widths.Chat = width
		case columnRight:
			widths.Right = width
		case columnFiles:
			widths.Files = width
		}
	}
	return widths
}

// settledWidths ports the settled files_panel_layout/right_target allocation.
// Fitting may squeeze a preferred width, but never overwrites that preference.
func settledWidths(viewport, sidebar, files, right float32, fit panelAllocation, expanded bool) panelWidths {
	var width panelWidths
	if fit.Sidebar {
		width.Sidebar = min(max(sidebar, panelFloors.Sidebar), min(design.SidebarMax, fit.SidebarLimit))
	}
	available := max(0, viewport-width.Sidebar)
	if fit.Files {
		floor := panelFloors.Chat
		if fit.Right {
			floor += panelFloors.Right
		}
		width.Files = min(max(files, panelFloors.Files), min(design.FilesMax, max(0, available-floor)))
	}
	available -= width.Files
	if fit.Right {
		if expanded {
			width.Right = available
		} else {
			width.Right = min(max(right, panelFloors.Right), max(0, available-panelFloors.Chat))
		}
	}
	width.Chat = max(0, available-width.Right)
	return width
}

// allocatePanels is the settled allocation every reader of the widths asks for:
// the tree's geometry, resolved into the columns the frame paints.
func allocatePanels(viewport, sidebar, files, right float32, fit panelAllocation, expanded bool) panelWidths {
	return panelFrameOf(viewport, sidebar, files, right, fit, expanded).Widths
}

// fitPanels ports horizontal_panel_fit from the frozen GPUI implementation.
// Visibility never changes the user's open flags; fit-hidden panes return later.
func fitPanels(viewport, sidebarWidth float32, open [3]bool, opened [3]uint64, expanded bool) panelAllocation {
	visible := open
	narrow := expanded && open[1] && viewport < panelFloors.Chat+panelFloors.Right
	if narrow {
		visible[0] = false
		visible[2] = false
	}
	for {
		chat := panelFloors.Chat
		if visible[1] && narrow {
			chat = 0
		}
		minimum := chat
		if visible[0] {
			minimum += panelFloors.Sidebar
		}
		if visible[1] {
			minimum += panelFloors.Right
		}
		if visible[2] {
			minimum += panelFloors.Files
		}
		if minimum <= max(viewport, 0) {
			available := viewport - chat
			if visible[1] {
				available -= panelFloors.Right
			}
			if visible[2] {
				available -= panelFloors.Files
			}
			return panelAllocation{visible[0], visible[1], visible[2], min(sidebarWidth, available)}
		}
		victim := -1
		for i, v := range visible {
			if !v {
				continue
			}
			if victim < 0 || (expanded && victim == 1 && i != 1) || ((!expanded || i != 1) && (opened[i] < opened[victim])) {
				victim = i
			}
		}
		if victim < 0 {
			return panelAllocation{}
		}
		visible[victim] = false
	}
}
