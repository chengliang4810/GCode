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
	// WorkspaceAnchorLength is the cross anchor drawn where two seams meet:
	// its two arms, end to end. It never responds to the pointer.
	WorkspaceAnchorLength float32 = 7
	// WorkspaceCornerInset is the extra content inset a leaf touching a shell
	// corner keeps on that side, so text never runs into the arc.
	WorkspaceCornerInset float32 = WorkspaceShellRadius
)

// WorkspaceSeam is the colour of both the shell outline and the leaf seams: the
// existing border token, never a new shade, so they match exactly.
func WorkspaceSeam(t Tokens) s.Color { return t.Border }
