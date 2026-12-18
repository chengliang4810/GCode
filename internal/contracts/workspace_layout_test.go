package contracts

import "testing"

// workspaceLayoutFixture is a two-level tree: one conversation leaf beside a
// vertical split holding a conversation and a terminal.
func workspaceLayoutFixture() WorkspaceLayout {
	return WorkspaceLayout{
		Version: WorkspaceLayoutVersion,
		Active:  "conversation-1",
		Root: WorkspaceLayoutNode{
			Axis:  "horizontal",
			Ratio: .5,
			First: &WorkspaceLayoutNode{Pane: "conversation-1", Kind: "session", Session: "chat-0"},
			Second: &WorkspaceLayoutNode{
				Axis:   "vertical",
				Ratio:  .5,
				First:  &WorkspaceLayoutNode{Pane: "conversation-2", Kind: "session", Session: "chat-1"},
				Second: &WorkspaceLayoutNode{Pane: "conversation-3", Kind: "terminal"},
			},
		},
	}
}

// Cloning a settings command owns the workspace layouts: the command crosses
// to the worker while the window keeps editing project trees, so the map and
// every node under it belong to the clone alone.
func TestCommandCloneOwnsWorkspaceLayouts(t *testing.T) {
	original := workspaceLayoutFixture()
	command := Command{Kind: "settings.update", Settings: &Settings{WorkspaceLayouts: map[string]WorkspaceLayout{"fieldnotes": original}}}
	clone := command.Clone()
	if clone.Settings == nil || clone.Settings.WorkspaceLayouts == nil {
		t.Fatal("cloning dropped the workspace layouts")
	}
	if clone.Settings == command.Settings {
		t.Fatal("the clone shares the settings struct")
	}
	cloned := clone.Settings.WorkspaceLayouts["fieldnotes"]
	if cloned.Root.First == original.Root.First || cloned.Root.Second == original.Root.Second ||
		cloned.Root.Second.First == original.Root.Second.First || cloned.Root.Second.Second == original.Root.Second.Second {
		t.Fatal("the clone shares a layout tree node with the original")
	}
	// Editing the original map and its tree leaves the clone untouched.
	command.Settings.WorkspaceLayouts["gcode"] = workspaceLayoutFixture()
	delete(command.Settings.WorkspaceLayouts, "fieldnotes")
	original.Root.First.Session = "chat-edited"
	original.Root.Second.Ratio = .25
	original.Root.Second.First.Session = "chat-edited-deep"
	original.Root.Second.Second.Kind = "workspace"
	if _, ok := clone.Settings.WorkspaceLayouts["fieldnotes"]; !ok {
		t.Fatal("editing the original map changed the clone's entries")
	}
	if _, ok := clone.Settings.WorkspaceLayouts["gcode"]; ok {
		t.Fatal("adding to the original map leaked into the clone")
	}
	cloned = clone.Settings.WorkspaceLayouts["fieldnotes"]
	if cloned.Root.First.Session != "chat-0" || cloned.Root.Second.Ratio != .5 ||
		cloned.Root.Second.First.Session != "chat-1" || cloned.Root.Second.Second.Kind != "terminal" {
		t.Fatalf("editing the original tree reached the clone: first=%+v second=%+v", cloned.Root.First, cloned.Root.Second)
	}
	if cloned.Active != "conversation-1" || cloned.Version != WorkspaceLayoutVersion {
		t.Fatalf("cloning changed the layout header: %+v", cloned)
	}
}

func TestCommandCloneKeepsNilWorkspaceLayouts(t *testing.T) {
	command := Command{Kind: "settings.update", Settings: &Settings{}}
	clone := command.Clone()
	if clone.Settings == nil || clone.Settings.WorkspaceLayouts != nil {
		t.Fatalf("a nil layout map did not stay nil: %+v", clone.Settings)
	}
}

// The snapshot read back into the window clones the same map, so a layout
// edit on the UI side never reaches the copy the host delivered.
func TestSnapshotCloneOwnsWorkspaceLayouts(t *testing.T) {
	original := workspaceLayoutFixture()
	snapshot := Snapshot{Settings: Settings{WorkspaceLayouts: map[string]WorkspaceLayout{"fieldnotes": original}}}
	clone := CloneSnapshot(snapshot)
	if clone.Settings.WorkspaceLayouts == nil {
		t.Fatal("cloning dropped the workspace layouts")
	}
	cloned := clone.Settings.WorkspaceLayouts["fieldnotes"]
	if cloned.Root.First == original.Root.First || cloned.Root.Second == original.Root.Second {
		t.Fatal("the snapshot clone shares a layout tree node with the original")
	}
	delete(snapshot.Settings.WorkspaceLayouts, "fieldnotes")
	snapshot.Settings.WorkspaceLayouts["gcode"] = workspaceLayoutFixture()
	original.Root.First.Session = "chat-edited"
	kept, ok := clone.Settings.WorkspaceLayouts["fieldnotes"]
	if !ok {
		t.Fatal("editing the original map changed the snapshot clone's entries")
	}
	if _, ok := clone.Settings.WorkspaceLayouts["gcode"]; ok {
		t.Fatal("adding to the original map leaked into the snapshot clone")
	}
	if kept.Root.First.Session != "chat-0" {
		t.Fatalf("editing the original tree reached the snapshot clone: %+v", kept.Root)
	}
}
