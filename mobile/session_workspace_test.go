package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func TestConversationWorkAreaOpensExactSessionAndBackPreservesConversation(t *testing.T) {
	for _, size := range []struct {
		name  string
		width int
	}{{"phone", 360}, {"wide", 800}} {
		t.Run(size.name, func(t *testing.T) {
			a := newApp()
			a.language = "en"
			a.openSession, a.screen = "worktree-chat", screenTranscript
			a.link.phase = phaseLive
			a.link.scope = []string{a.openSession}
			position := a.conversationNavigation(a.openSession)
			position.draftSignal().Set("keep my draft")
			a.link.mirror.state.Sessions = []contracts.Session{
				{ID: a.openSession, Title: "Repair tests", ProjectID: "project", CWD: "/worktrees/repair"},
			}
			a.link.mirror.state.Messages = map[string][]contracts.Message{
				a.openSession: {{
					ID: "message", Role: "assistant",
					Blocks: []contracts.Block{{Kind: "text", Text: "The repair is ready to review."}},
				}},
			}
			a.fileProjectID, a.fileDir = "unrelated-project", "saved-dir"
			var requested []contracts.SessionPathRequest
			savedList, savedPreview := sessionDirectoryFor, sessionPreviewFor
			t.Cleanup(func() { sessionDirectoryFor, sessionPreviewFor = savedList, savedPreview })
			sessionDirectoryFor = func(l *link, _ context.Context, req contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
				if l != a.link {
					t.Fatal("directory request used a different host")
				}
				requested = append(requested, req)
				result := contracts.ProjectFilesResult{Root: "/worktrees/repair"}
				if req.Path == "" {
					result.Files = []contracts.File{{Path: "src", Kind: "directory"}}
				} else {
					result.Files = []contracts.File{{Path: "src/fix.go", Kind: "file"}}
				}
				return result, nil
			}
			sessionPreviewFor = func(l *link, _ context.Context, req contracts.SessionPathRequest) (contracts.ProjectFilePreview, error) {
				if l != a.link {
					t.Fatal("preview request used a different host")
				}
				requested = append(requested, req)
				return contracts.ProjectFilePreview{Content: "package fix"}, nil
			}
			tt := ui.NewTester(func() { a.view() }, float32(size.width), 800)
			click := func(name string) {
				t.Helper()
				b := buttonBox(t, tt, name)
				tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
				tt.Frame()
				tt.Advance(500 * time.Millisecond)
			}
			click("Work area")
			if !a.workspace.open.Get() || !tt.HasText("/worktrees/repair") {
				t.Fatalf("workspace did not open the session directory: %v", tt.Texts())
			}
			click("src")
			click("fix.go")
			if !tt.HasText("package fix") {
				t.Fatalf("workspace preview did not render: %v", tt.Texts())
			}
			want := []contracts.SessionPathRequest{
				{SessionID: "worktree-chat"},
				{SessionID: "worktree-chat", Path: "src"},
				{SessionID: "worktree-chat", Path: "src/fix.go"},
			}
			if !slices.Equal(requested, want) {
				t.Fatalf("workspace requests = %+v, want %+v", requested, want)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			if a.workspace.open.Get() || a.screen != screenTranscript || a.openSession != "worktree-chat" ||
				position.draftSignal().Peek() != "keep my draft" || !tt.HasText("The repair is ready to review.") {
				t.Fatalf("Back did not restore the same conversation with its draft: %v", tt.Texts())
			}
			if len(a.link.scope) != 1 || a.link.scope[0] != a.openSession ||
				a.fileProjectID != "unrelated-project" || a.fileDir != "saved-dir" {
				t.Fatal("workspace changed the conversation subscription or independent files tab")
			}
		})
	}
}

func TestWorkAreaDropsAReplacedDirectoryResponse(t *testing.T) {
	a := newApp()
	a.openSession, a.screen = "session", screenTranscript
	a.link.phase = phaseLive
	saved := sessionDirectoryFor
	t.Cleanup(func() { sessionDirectoryFor = saved })
	sessionDirectoryFor = func(_ *link, ctx context.Context, req contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
		if req.Path == "" {
			a.openSessionDirectory("next")
			if ctx.Err() == nil {
				t.Fatal("replacement did not cancel the old operation")
			}
			return contracts.ProjectFilesResult{Root: "/stale"}, nil
		}
		return contracts.ProjectFilesResult{Root: "/new"}, nil
	}
	a.openSessionWorkspace()
	if a.workspace.dir != "next" || a.workspace.listing.root != "/new" {
		t.Fatal("the old directory response replaced the current listing")
	}
}
