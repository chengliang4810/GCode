package main

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func TestMobileSideChatReopensExistingThreadAndRestoresDrafts(t *testing.T) {
	for _, shape := range []struct {
		name          string
		width, height int
		dark          bool
	}{
		{name: "narrow light", width: 320, height: 720},
		{name: "landscape dark", width: 800, height: 360, dark: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			a := conversationActionApp(t)
			a.link.mirror.state.Sessions = append(a.link.mirror.state.Sessions,
				contracts.Session{ID: "side", ParentSessionID: "s1", SideChat: true, Title: "Check one detail"},
				contracts.Session{ID: "archived", ParentSessionID: "s1", SideChat: true, Archived: true, Title: "Archived side chat"},
				contracts.Session{ID: "agent", ParentSessionID: "s1", SideChat: true, SubagentType: "Explore", Title: "Agent thread"},
				contracts.Session{ID: "other", ParentSessionID: "another", SideChat: true, Title: "Another parent's thread"},
			)
			parent := a.conversationNavigation("s1")
			parent.draft = "Parent draft"
			parent.attachments = []contracts.Attachment{{ID: "parent-file", Name: "parent.txt"}}
			a.openConversationPanel(conversationMore)
			tt := ui.NewTesterWith(func(c *ui.Context) {
				if a.chatPanel.open {
					session, _ := a.link.session(a.openSession)
					a.sideChatPickerRows(c, a.phoneTokens(c), session, a.link.connected())
					return
				}
				a.view(c)
			}, shape.width, shape.height, ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			if row, ok := tt.AccessByRole(ui.RoleButton, "New"); !ok || row.Disabled {
				t.Fatalf("expected a creation action in the parent conversation: %+v", row)
			}

			pending := &conversationBranchRequest{
				owner: a.link, panelID: a.chatPanel.panelID, panelKind: a.chatPanel.kind,
				command: contracts.Command{Kind: "session.sidechat", SessionID: "s1", RequestID: "pending"},
			}
			a.chatPanel.branch.pending = pending
			tt.Frame()
			if row, ok := tt.AccessByRole(ui.RoleButton, "New"); !ok || !row.Disabled || !tt.HasText("Creating…") {
				t.Fatalf("a second creation was available while waiting: %+v", row)
			}
			for _, label := range []string{"Archived side chat", "Agent thread", "Another parent's thread"} {
				if _, exists := tt.AccessByRole(ui.RoleButton, label); exists {
					t.Fatalf("unrelated conversation offered in picker: %q", label)
				}
			}
			clickComposerChoice(t, tt, ui.RoleButton, "Check one detail", false)
			a.link.mu.Lock()
			a.link.mirror.state.Sessions = append(a.link.mirror.state.Sessions, contracts.Session{
				ID: "late", ParentSessionID: "s1", SideChat: true, CreationRequestID: "pending",
			})
			a.link.mu.Unlock()
			a.settleRelatedConversation(pending, nil)
			if a.openSession != "side" || a.composerPosition() == parent || a.composerPosition().draft != "" ||
				len(a.composerPosition().attachments) != 0 {
				t.Fatal("opening a side chat reused the parent's composer")
			}
			if _, exists := tt.AccessByRole(ui.RoleHeading, "Original title"); exists || !tt.HasText("Check one detail") {
				t.Fatalf("side chat did not replace the parent transcript: %v", tt.Texts())
			}
			if err := tt.Click("Message the host"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Side draft")
			if a.composerPosition().draft != "Side draft" {
				t.Fatal("the side chat composer did not accept text")
			}
			if shape.dark {
				tt.Key(0, ui.KeyBack)
			} else {
				clickComposerChoice(t, tt, ui.RoleButton, "Back", false)
			}
			if a.openSession != "s1" || a.composerPosition().draft != "Parent draft" || len(a.composerPosition().attachments) != 1 {
				t.Fatal("returning from a side chat did not restore the parent composer")
			}
			a.openConversationPanel(conversationMore)
			tt.Frame()
			clickComposerChoice(t, tt, ui.RoleButton, "Check one detail", false)
			if a.openSession != "side" || a.composerPosition().draft != "Side draft" || len(a.link.sessions()) != 1 {
				t.Fatal("reopening did not restore the side chat or exposed it in the top-level list")
			}
		})
	}
}

func TestMobileSideChatCreatesHostOwnedThread(t *testing.T) {
	a := conversationActionApp(t)
	core, parent := mountConversationCreationHost(t, a)
	a.openConversationPanel(conversationMore)
	a.submitSideChat(a.chatPanel.panelID, a.chatPanel.kind)

	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 2 {
		t.Fatalf("expected one parent and one side chat: %d, %v", len(state.Sessions), err)
	}
	child := state.Sessions[0]
	if a.chatPanel.open || a.openSession != child.ID || child.CreationRequestID == "" || sideChatParentID(child) != parent.ID {
		t.Fatalf("mobile did not open the matching host side chat: %q, %+v, notice=%q", a.openSession, child, a.chatPanel.notice)
	}
	if child.Title != "Side chat" || child.CWD != parent.CWD || child.WorktreeID != parent.WorktreeID || child.ModelID != parent.ModelID {
		t.Fatalf("host side chat did not inherit the parent workspace and model: %+v", child)
	}
	state, err = core.Snapshot(t.Context(), child.ID)
	if err != nil || len(state.Messages[child.ID]) != 0 {
		t.Fatalf("new side chat did not start with a clean transcript: %v, %v", state.Messages[child.ID], err)
	}
}

func TestMobileSideChatRetainsCreationIDAfterHostRefusal(t *testing.T) {
	a := conversationActionApp(t)
	commands := make(chan contracts.Command, 2)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body contracts.CommandSubmission
		if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		commands <- body.Command
		http.Error(w, "fixture refused the side chat", http.StatusBadRequest)
	}))
	t.Cleanup(host.Close)
	attachBranchTestClient(t, a.link, host.URL, rand.Text())
	a.openConversationPanel(conversationMore)
	var requestID string
	for range 2 {
		a.submitSideChat(a.chatPanel.panelID, a.chatPanel.kind)
		select {
		case command := <-commands:
			if command.Kind != "session.sidechat" || command.SessionID != "s1" || command.Checkout != nil || command.Name != "Side chat" {
				t.Fatalf("wrong host command: %+v", command)
			}
			if command.RequestID == "" || requestID != "" && requestID != command.RequestID {
				t.Fatalf("retry used %q after %q", command.RequestID, requestID)
			}
			requestID = command.RequestID
		default:
			t.Fatal("host received no creation command")
		}
		if !a.chatPanel.open || a.chatPanel.branch.pending != nil || !strings.Contains(a.chatPanel.notice, "fixture refused") {
			t.Fatal("host refusal did not leave the picker open with an error")
		}
	}
}

func TestMobileSideChatMatchesOnlyRequestedParentAndThread(t *testing.T) {
	r := conversationBranchRequest{command: contracts.Command{
		Kind: "session.sidechat", SessionID: "source", RequestID: "wanted",
	}}
	for _, tc := range []struct {
		name string
		row  contracts.Session
		want bool
	}{
		{name: "branch", row: contracts.Session{ID: "branch", CreationRequestID: "wanted"}},
		{name: "different parent", row: contracts.Session{ID: "side", ParentSessionID: "other", SideChat: true, CreationRequestID: "wanted"}},
		{name: "other phone", row: contracts.Session{ID: "side", ParentSessionID: "source", SideChat: true, CreationRequestID: "other"}},
		{name: "agent", row: contracts.Session{ID: "side", ParentSessionID: "source", SideChat: true, SubagentType: "Explore", CreationRequestID: "wanted"}},
		{name: "matching side chat", row: contracts.Session{ID: "side", ParentSessionID: "source", SideChat: true, CreationRequestID: "wanted"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := r.matches(tc.row); got != tc.want {
				t.Fatalf("matched row = %t, want %t", got, tc.want)
			}
		})
	}
}
