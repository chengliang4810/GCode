package worklayout

import "gcode/internal/design"

// Documented defaults from docs/workspace-split.md sections 3 and 14.
const (
	// SessionMinWidth and SessionMinHeight bound a conversation leaf.
	SessionMinWidth  = 360
	SessionMinHeight = 280
	// TerminalMinWidth and TerminalMinHeight bound a terminal leaf.
	TerminalMinWidth  = 360
	TerminalMinHeight = 280
	// TerminalMinColumns is the column floor a terminal leaf must keep.
	TerminalMinColumns = 60
	// EdgeBandFraction is the share of a leaf's width and height that counts as
	// an edge band on each side.
	EdgeBandFraction = 0.25
	// MiddleZonePoints is the smallest center area that still means "center".
	MiddleZonePoints = 160
	// HandlePoints is the visual handle length and HandleHitPoints the
	// perpendicular hit width of a seam.
	HandlePoints    = float64(design.WorkspaceHandleLength)
	HandleHitPoints = float64(design.WorkspaceHandleHit)
	// WorkspaceMinWidth reuses the existing workbench panel minimum; the height
	// floor matches the leaves it sits next to.
	WorkspaceMinWidth  = float64(design.FilesMin)
	WorkspaceMinHeight = 280
)

// Constraints bound every split decision. Sizes are logical points.
type Constraints struct {
	Visible Tree // Optional projection for hit testing edits on a partially collapsed tree.
	// Area is the rect the tree currently fills. SplitAt measures the target leaf
	// in it, because the minimum sizes only apply to real extents.
	Area Rect
	// SessionMin, TerminalMin and WorkspaceMin are the per-kind floors.
	SessionMin   Size
	TerminalMin  Size
	WorkspaceMin Size
	// TerminalColumns is the column floor and CellWidth the width of one
	// terminal cell. CellWidth 0 means the terminal's own minimum width alone
	// applies; a measured cell width tightens it to columns*CellWidth.
	TerminalColumns int
	CellWidth       float64
	// EdgeBand is the share of width and height that counts as an edge band,
	// MiddleZone the smallest usable center area.
	EdgeBand   float64
	MiddleZone float64
}

// DefaultConstraints returns the documented defaults with no area, because the
// caller is the only one that knows the current workbench size.
func DefaultConstraints() Constraints {
	return Constraints{
		SessionMin:      Size{W: SessionMinWidth, H: SessionMinHeight},
		TerminalMin:     Size{W: TerminalMinWidth, H: TerminalMinHeight},
		WorkspaceMin:    Size{W: WorkspaceMinWidth, H: WorkspaceMinHeight},
		TerminalColumns: TerminalMinColumns,
		EdgeBand:        EdgeBandFraction,
		MiddleZone:      MiddleZonePoints,
	}
}

// MinSize reports the floor for one leaf kind.
func (c Constraints) MinSize(kind PaneKind) Size {
	switch kind {
	case PaneKindSession:
		return c.SessionMin
	case PaneKindTerminal:
		floor := c.TerminalMin
		if c.CellWidth > 0 {
			floor.W = max(floor.W, float64(c.TerminalColumns)*c.CellWidth)
		}
		return floor
	case PaneKindWorkspace:
		return c.WorkspaceMin
	}
	return Size{}
}
