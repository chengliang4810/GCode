package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestConversationBranchPicker(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		dark, git     bool
	}{
		{name: "narrow light", width: 320, height: 740},
		{name: "landscape dark", width: 800, height: 360, dark: true, git: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := conversationActionApp(t)
			a.language = i18n.Chinese
			a.link.mirror.state.Projects[0].GitDetected = tc.git
			tt := ui.NewTesterWith(a.view, float32(tc.width), float32(tc.height), ui.TesterOptions{Dark: tc.dark})
			tt.Frame()
			clickComposerChoice(t, tt, ui.RoleButton, a.t("Conversation actions"), false)
			clickComposerChoice(t, tt, ui.RoleButton, a.t("Branch chat"), false)
			if a.chatPanel.kind != conversationBranchPicker || a.openSession != "s1" || len(a.link.sessions()) != 1 {
				t.Fatal("opening the branch picker modified the source conversation")
			}
			if row, ok := tt.AccessByRole(ui.RoleButton, a.t("Current checkout")); !ok || row.Disabled || row.Bounds.H <= 0 {
				t.Fatalf("missing checkout choice: %+v", row)
			}
			if row, ok := tt.AccessByRole(ui.RoleButton, a.t("New worktree")); ok != tc.git || ok && row.Disabled {
				t.Fatalf("worktree option availability for git=%v: %+v", tc.git, row)
			}
			a.chatPanel.branch.pending = &conversationBranchRequest{owner: a.link, panelID: a.chatPanel.panelID}
			a.refreshConversationPanel()
			tt.Frame()
			if row, ok := tt.AccessByRole(ui.RoleButton, a.t("Current checkout")); !ok || !row.Disabled || !tt.HasText(a.t("Creating…")) {
				t.Fatalf("the waiting picker allows duplicate submission or hides progress: %v", tt.Texts())
			}
			clickComposerChoice(t, tt, ui.RoleButton, a.t("Done"), false)
			if a.chatPanelOpen.Get() || a.openSession != "s1" {
				t.Fatal("dismissing a pending operation left the source conversation")
			}
		})
	}
}

func TestConversationBranchRejectsArchivedAndChildSources(t *testing.T) {
	for _, session := range []contracts.Session{
		{ID: "s1", Archived: true},
		{ID: "s1", ParentSessionID: "parent", SideChat: true},
		{ID: "s1", ParentSessionID: "parent", SubagentType: "Explore"},
		{ID: "s1", SubagentType: "Explore"},
	} {
		a := conversationActionApp(t)
		a.link.mirror.state.Sessions[0] = session
		a.openConversationPanel(conversationMore)
		tt := build(t, a)
		if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Branch chat")); ok {
			t.Fatalf("branch offered for %+v", session)
		}
		a.openConversationPanel(conversationBranchPicker)
		a.submitConversationBranch(a.chatPanel.panelID, branchCurrent)
		if a.chatPanel.branch.requestIDs[branchCurrent] != "" || a.chatPanel.notice != "" {
			t.Fatalf("a stale picker prepared a branch for %+v", session)
		}
	}
}

func TestConversationBranchSurvivesRefusalAndReusesRequestID(t *testing.T) {
	a := conversationActionApp(t)
	a.link.mirror.state.Projects[0].GitDetected = true
	commands := make(chan contracts.ForkSession, 2)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			CommandID string
			Command   struct {
				Kind string
				contracts.ForkSession
			}
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if body.Command.Kind != "session.branch" {
			t.Errorf("unexpected request: %s", body.Command.Kind)
		}
		commands <- body.Command.ForkSession
		http.Error(w, "fixture refused the branch", http.StatusBadRequest)
	}))
	t.Cleanup(host.Close)
	attachBranchTestClient(t, a.link, host.URL, rand.Text())
	a.openConversationPanel(conversationBranchPicker)
	tt := build(t, a)
	var requestID string
	for range 2 {
		clickComposerChoice(t, tt, ui.RoleButton, a.t("New worktree"), false)
		select {
		case command := <-commands:
			if command.SessionID != "s1" || command.Name != "Branch of Original title" ||
				command.Checkout == nil || command.Checkout.Kind != contracts.CheckoutNew || command.Checkout.Base != "" {
				t.Fatalf("wrong host command: %+v", command)
			}
			if command.RequestID == "" || requestID != "" && requestID != command.RequestID {
				t.Fatalf("retry used request ID %q after %q", command.RequestID, requestID)
			}
			requestID = command.RequestID
		default:
			t.Fatal("the host received no command")
		}
		if !a.chatPanelOpen.Get() || a.chatPanel.branch.pending != nil || !strings.Contains(a.chatPanel.notice, "fixture refused") {
			t.Fatalf("the failed request did not leave an error and allow retry: %+v", a.chatPanel)
		}
	}
}

func TestConversationBranchWaitsForMatchingProjection(t *testing.T) {
	posted := make(chan struct{}, 1)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var submission struct {
			CommandID string
			Command   struct {
				Kind string
				contracts.ForkSession
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&submission); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeCommandAccepted(w, submission.CommandID)
		posted <- struct{}{}
	}))
	t.Cleanup(host.Close)
	owner := newLink()
	client := attachBranchTestClient(t, owner, host.URL, rand.Text())
	request := &conversationBranchRequest{owner: owner, client: client, command: contracts.ForkSession{
		Action: contracts.ForkBranch, SessionID: "source", RequestID: "wanted",
	}}
	owner.mirror.state.Sessions = []contracts.Session{
		{ID: "source", CreationRequestID: "wanted"},
		{ID: "child", ParentSessionID: "source", CreationRequestID: "wanted"},
		{ID: "another-branch", CreationRequestID: "unrelated"},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- request.execute(ctx) }()
	select {
	case <-posted:
	case <-ctx.Done():
		t.Fatal("the host did not receive the request")
	}
	if id, err := request.result(); id != "" || err != nil {
		t.Fatalf("accepted an unrelated row: %q, %v", id, err)
	}
	owner.mu.Lock()
	owner.mirror.state.Sessions = append(owner.mirror.state.Sessions, contracts.Session{ID: "branch", CreationRequestID: "wanted"})
	owner.mu.Unlock()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if id, err := request.result(); id != "branch" || err != nil {
		t.Fatalf("matching branch = %q, %v", id, err)
	}
}

func TestConversationBranchCompletionCannotTakeOverAnotherPanel(t *testing.T) {
	for _, leave := range []func(*app){
		func(a *app) { a.chatPanelOpen.Set(false) },
		func(a *app) { a.openConversationPanel(conversationRename) },
		func(a *app) { a.screen = screenSettings },
		func(a *app) { a.link = newLink() },
	} {
		a := conversationActionApp(t)
		a.openConversationPanel(conversationBranchPicker)
		request := &conversationBranchRequest{
			owner: a.link, panelID: a.chatPanel.panelID, panelKind: conversationBranchPicker,
			command: contracts.ForkSession{Action: contracts.ForkBranch, SessionID: a.openSession, RequestID: "wanted"},
		}
		a.chatPanel.branch.pending = request
		a.link.mirror.state.Sessions = append(a.link.mirror.state.Sessions, contracts.Session{ID: "branch", CreationRequestID: "wanted"})
		leave(a)
		screen, panel := a.screen, a.chatPanel.kind
		a.settleRelatedConversation(request, nil)
		if a.openSession != "s1" || a.screen != screen || a.chatPanel.kind != panel || a.chatPanel.branch.pending != nil {
			t.Fatalf("stale branch completion took over the screen: %+v", a.chatPanel)
		}
	}
}

func TestConversationBranchOpensAHostCreatedConversation(t *testing.T) {
	a := conversationActionApp(t)
	core, source := mountConversationCreationHost(t, a)
	tt := build(t, a)
	clickComposerChoice(t, tt, ui.RoleButton, a.t("Conversation actions"), false)
	clickComposerChoice(t, tt, ui.RoleButton, a.t("Branch chat"), false)
	clickComposerChoice(t, tt, ui.RoleButton, a.t("Current checkout"), false)
	if a.chatPanelOpen.Get() || a.openSession == source.ID || a.chatPanel.notice != "" {
		t.Fatalf("phone did not navigate to the new conversation: %q, %+v", a.openSession, a.chatPanel)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 2 {
		t.Fatalf("expected the source and one branch on the host: %d, %v", len(state.Sessions), err)
	}
	branch := state.Sessions[0]
	if branch.ID != a.openSession || branch.CreationRequestID == "" || !branch.TopLevel() || branch.CWD != source.CWD ||
		branch.WorktreeID != source.WorktreeID || branch.Title != "Branch of Source conversation" {
		t.Fatalf("wrong host branch: %+v", branch)
	}
}

func mountConversationCreationHost(t *testing.T, a *app) (*gcodehost.Host, contracts.Session) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "Source conversation"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("expected one source conversation: %d, %v", len(state.Sessions), err)
	}
	source := state.Sessions[0]
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "test phone")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices, BootID: "branch-test"}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	a.link = newLink()
	attachBranchTestClient(t, a.link, host.URL, token)
	if err := a.link.watch(source.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "source session on the scoped mobile stream", func() bool {
		_, ok := a.link.session(source.ID)
		return ok
	})
	a.openSession = source.ID
	return core, source
}

func attachBranchTestClient(t *testing.T, owner *link, address, token string) *remote.Client {
	t.Helper()
	client, err := remote.NewClient(address, token)
	if err != nil {
		t.Fatal(err)
	}
	owner.client = client
	owner.conn, owner.cancel = context.WithCancel(t.Context())
	owner.phase = phaseLive
	t.Cleanup(owner.stop)
	return client
}

func TestConversationBranchConnectionReplacement(t *testing.T) {
	owner := newLink()
	client := attachBranchTestClient(t, owner, "http://127.0.0.1:1", rand.Text())
	request := &conversationBranchRequest{owner: owner, client: client}
	owner.stop()
	var problem *failure
	if err := request.execute(t.Context()); !errors.As(err, &problem) || problem.message != "Not connected to a host." {
		t.Fatalf("the disconnected request was not settled: %v", err)
	}
}
