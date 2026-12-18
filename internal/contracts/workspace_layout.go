package contracts

// WorkspaceLayout is the conversation column's split tree for one project
// (docs/workspace-split.md section 9). It is a display projection: the core owns
// sessions, tasks and files, while this records how the window arranges the
// leaves it shows and what each of them carries (a conversation, a terminal or
// a workspace leaf).
//
// Ratios are relative, never pixels, so a saved layout restores at any window
// size or DPI. The tree is stored as nested nodes rather than as an opaque
// blob: a reader can tell a leaf from a split, and a damaged layout is refused
// instead of crashing the column.
type WorkspaceLayout struct {
	// Version guards the encoding: a layout from a newer build is ignored
	// rather than half-read.
	Version int `json:"version,omitempty"`
	// Root is the tree; a single leaf is a root with no children.
	Root WorkspaceLayoutNode `json:"root"`
	// Active is the pane that held the focus, which is what a restore
	// re-selects. Empty means the first leaf.
	Active string `json:"active,omitempty"`
}

// WorkspaceLayoutVersion is the encoding this build writes and accepts.
const WorkspaceLayoutVersion = 1

// WorkspaceLayoutNode is one node of a saved tree: a leaf when Pane is set, a
// split when First and Second are.
type WorkspaceLayoutNode struct {
	// Pane is the leaf's stable identifier, unique within the layout.
	Pane string `json:"pane,omitempty"`
	// Kind is the leaf's kind: session, terminal or workspace. A saved layout
	// keeps only the kinds this build can draw.
	Kind string `json:"kind,omitempty"`
	// Session is the conversation a session leaf shows; empty is the
	// new-conversation canvas, which is a conversation too.
	Session string `json:"session,omitempty"`
	// Terminal is the host terminal a terminal leaf shows. A terminal leaf
	// without one is refused: closing the process leaves a dangling leaf to
	// the running window, not to a saved layout.
	Terminal string `json:"terminal,omitempty"`
	// Tabs and ActiveTab are what a workspace leaf holds: the surfaces its own
	// workbench shows, in tab order, and the index of the one it displays.
	Tabs      []WorkspaceLayoutTab `json:"tabs,omitempty"`
	ActiveTab int                  `json:"activeTab,omitempty"`
	// Axis is horizontal when the children sit side by side and vertical when
	// they stack; Ratio is the first child's share.
	Axis  string  `json:"axis,omitempty"`
	Ratio float64 `json:"ratio,omitempty"`

	First  *WorkspaceLayoutNode `json:"first,omitempty"`
	Second *WorkspaceLayoutNode `json:"second,omitempty"`
}

// WorkspaceLayoutTab is one surface a workspace leaf holds: the kind names the
// surface (files, changes, history, file, terminal, ...) and the ID its subject
// (a file or terminal ID, or the surface's own name for a singleton).
type WorkspaceLayoutTab struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// Clone copies a layout deeply enough that a snapshot and a draft cannot share
// tree nodes: the settings clone runs on every command, and one layout edit must
// never reach another project's saved entry.
func (l WorkspaceLayout) Clone() WorkspaceLayout {
	l.Root = *l.Root.Clone()
	return l
}

// CloneWorkspaceLayouts copies the per-project layout map and every tree in
// it. A command or snapshot that crosses a goroutine boundary owns its copy:
// the window keeps editing layouts while the worker reads settings.
func CloneWorkspaceLayouts(src map[string]WorkspaceLayout) map[string]WorkspaceLayout {
	if src == nil {
		return nil
	}
	out := make(map[string]WorkspaceLayout, len(src))
	for project, layout := range src {
		out[project] = layout.Clone()
	}
	return out
}

// Clone copies one node and everything under it.
func (n WorkspaceLayoutNode) Clone() *WorkspaceLayoutNode {
	clone := WorkspaceLayoutNode{
		Pane: n.Pane, Kind: n.Kind, Session: n.Session, Terminal: n.Terminal,
		Tabs: nil, ActiveTab: n.ActiveTab,
		Axis: n.Axis, Ratio: n.Ratio,
	}
	if n.Tabs != nil {
		clone.Tabs = append([]WorkspaceLayoutTab(nil), n.Tabs...)
	}
	if n.First != nil {
		clone.First = n.First.Clone()
	}
	if n.Second != nil {
		clone.Second = n.Second.Clone()
	}
	return &clone
}
