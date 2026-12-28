package design

import s "github.com/egoist/mygo/style"

// The workspace shell owns the corners and the seams of the split layout
// (docs/workspace-split.md section 2): leaves stay square, one seam separates
// them, and the shell's outline uses the same width and colour as the seams, so
// no divider ever reads as two lines.
const (
	// WorkspaceShellRadius is the shell's corner radius. It is PanelRadius:
	// the shell is one more panel surface, not a new shape.
	WorkspaceShellRadius float32 = PanelRadius
	// WorkspaceShellBorder is the outline's width, and the width of every seam
	// between two leaves.
	WorkspaceShellBorder float32 = 1
	// WorkspaceHandleLength is the seam handle's visual length and
	// WorkspaceHandleHit the perpendicular width the pointer grabs it with.
	WorkspaceHandleLength float32 = 48
	WorkspaceHandleHit    float32 = 6
	WorkspaceHandleWidth  float32 = 3
	// WorkspaceAnchorLength is the cross anchor drawn where two seams meet:
	// its two arms, end to end. It never responds to the pointer.
	WorkspaceAnchorLength float32 = 7
	// WorkspaceCornerInset is the extra content inset a leaf touching a shell
	// corner keeps on that side, so text never runs into the arc.
	WorkspaceCornerInset float32 = WorkspaceShellRadius
)

// A leaf's header (docs/workspace-split.md section 5) sits above its content:
// the session name, its activity, its close control and its drag grip.
const (
	// WorkspacePaneHeaderHeight is the header band. It is one row of the
	// sidebar's own rhythm, so a pane header and a conversation row agree.
	WorkspacePaneHeaderHeight float32 = 28
	// WorkspacePaneHeaderPadding is the header's horizontal padding.
	WorkspacePaneHeaderPadding float32 = 8
	// WorkspacePaneGripSize is the grip glyph's square and
	// WorkspacePaneGripHit the pointer target it takes: the documented 24pt
	// minimum, wider than the glyph, so a finger or a shaky hand still grabs
	// it.
	WorkspacePaneGripSize float32 = 16
	WorkspacePaneGripHit  float32 = 24
	// WorkspacePanePlaceholderIcon is the glyph an inactive leaf shows for the
	// conversation it holds.
	WorkspacePanePlaceholderIcon float32 = 20
	// WorkspacePaneNarrowWidth is the leaf width below which a header drops its
	// branch and keeps the conversation name and the grip (section 5). A
	// conversation leaf never goes below SessionMinWidth, so the value sits
	// just above it: a leaf at its own minimum is the narrow case, and it must
	// still name itself.
	WorkspacePaneNarrowWidth float32 = 380
)

// A drop preview (docs/workspace-split.md section 6) paints two shapes that must
// never be mistaken for one another: an edge band with the line the split would
// take, and a center box with the reference glyph. Both sit on the theme's
// accent, dimmed for a drop the leaf cannot honour.
const (
	// WorkspaceDropLine is the preview line's thickness, and
	// WorkspaceDropInset how far the center box sits inside the leaf.
	WorkspaceDropLine  float32 = 3
	WorkspaceDropInset float32 = 8
	// WorkspaceDropRadius is the center box's corner radius.
	WorkspaceDropRadius float32 = 8
	// WorkspaceDropFill and WorkspaceDropDim are the alpha values of the band
	// fill and of the wash a disabled preview keeps.
	WorkspaceDropFill float32 = .14
	WorkspaceDropDim  float32 = .05
)

// WorkspaceDropBand is the accent a preview paints with, or the muted ink of a
// disabled drop: a band the leaf cannot honour keeps its shape and loses its
// colour, so the pointer's "no" reads as "not here" rather than "nothing".
func WorkspaceDropBand(t Tokens, enabled bool) s.Color {
	if enabled {
		return t.Accent
	}
	return t.Faint
}

// WorkspaceDropTint is the translucent fill under a preview: the accent at the
// documented alpha for a drop the leaf honours, and a faint wash for a disabled
// one.
func WorkspaceDropTint(t Tokens, enabled bool) s.Color {
	alpha := WorkspaceDropDim
	color := t.Faint
	if enabled {
		alpha, color = WorkspaceDropFill, t.Accent
	}
	return s.RGBA(color.R, color.G, color.B, alpha)
}

// WorkspaceSeam is the colour of both the shell outline and the leaf seams: the
// existing border token, never a new shade, so they match exactly.
func WorkspaceSeam(t Tokens) s.Color { return t.Border }
