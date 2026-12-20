package main

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func draftTargetTestProject() contracts.Project {
	return contracts.Project{
		ID: "tools", Name: "工具箱", DeviceID: "local", Path: "/work/tools", GitDetected: true,
		Branch: "main", Branches: []string{"main", "review", "topic"},
		Worktrees: []contracts.Worktree{{ID: "w1", Branch: "review", Path: "/work/review"}},
	}
}

func TestDraftTargetCheckoutPlans(t *testing.T) {
	project := draftTargetTestProject()
	for _, tc := range []struct {
		name, branch string
		newWorktree  bool
		want         *contracts.CheckoutPlan
		available    bool
	}{
		{name: "default follows HEAD", want: &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent}, available: true},
		{name: "explicit current ref", branch: "main", want: &contracts.CheckoutPlan{Kind: contracts.CheckoutCurrent, Branch: "main"}, available: true},
		{name: "reuse", branch: "review", want: &contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Branch: "review", Path: "/work/review", WorktreeID: "w1"}, available: true},
		{name: "new from HEAD", newWorktree: true, want: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew}, available: true},
		{name: "new from branch", branch: "topic", newWorktree: true, want: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "topic"}, available: true},
		{name: "needs worktree", branch: "topic"},
		{name: "ref no longer listed", branch: "old", newWorktree: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := newConversationDraft{projectID: project.ID, branch: tc.branch, newWorktree: map[string]bool{project.ID: tc.newWorktree}}
			got, available := draft.checkoutPlan(project)
			if available != tc.available || !sameDraftSend(contracts.SendMessage{Checkout: got}, contracts.SendMessage{Checkout: tc.want}) {
				t.Fatalf("checkout=%+v available=%v, want %+v and %v", got, available, tc.want, tc.available)
			}
		})
	}
	draft := newConversationDraft{projectID: "plain"}
	if got, available := draft.checkoutPlan(contracts.Project{ID: "plain"}); got != nil || !available {
		t.Fatalf("plain directory checkout = %+v, %v", got, available)
	}
	unchanged := contracts.SendMessage{ProjectID: project.ID, Checkout: &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "topic"}}
	changed := unchanged
	changed.Checkout = &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "review"}
	if sameDraftSend(unchanged, changed) {
		t.Fatal("retry ID would be reused after changing checkout")
	}
}

func TestDraftTargetCheckoutTravelsWithFirstSend(t *testing.T) {
	a := newApp()
	a.screen, a.drafting = screenTranscript, true
	a.link.phase = phaseLive
	project := draftTargetTestProject()
	a.link.mirror.state.Projects = []contracts.Project{project}
	a.link.mirror.state.Models = []contracts.Model{{ID: "provider/model"}}
	commands := make(chan contracts.SendMessage, 1)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			CommandID string
			Command   struct {
				Kind string
				contracts.SendMessage
			}
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if body.Command.Kind != "message.send" {
			t.Errorf("unexpected request: %s", body.Command.Kind)
		}
		commands <- body.Command.SendMessage
		http.Error(w, "fixture refusal", http.StatusBadRequest)
	}))
	defer host.Close()
	client, err := remote.NewClient(host.URL, rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	a.link.client = client
	draft := &a.deviceNavigation().newChat
	a.setDraftProject(draft, project.ID)
	draft.setNewWorktree(project, true)
	draft.branch, draft.modelID = "topic", "provider/model"
	draft.position.draftSignal().Set("First message")
	a.sendDraft()
	select {
	case command := <-commands:
		if command.SessionID != "" || command.ProjectID != project.ID {
			t.Fatalf("unexpected first command: %+v", command)
		}
		if plan := command.Checkout; plan == nil || plan.Kind != contracts.CheckoutNew || plan.Base != "topic" {
			t.Fatalf("first send checkout = %+v", plan)
		}
	default:
		t.Fatal("the first send never reached the host")
	}
	if draft.position.draftSignal().Peek() == "" || draft.submitting {
		t.Fatal("host refusal did not preserve the editable draft")
	}
}

func TestDraftTargetSelectsProjectAndCheckoutLocally(t *testing.T) {
	for _, shape := range []struct {
		name          string
		width, height int
		dark          bool
	}{
		{name: "portrait light", width: 320, height: 760},
		{name: "landscape dark", width: 800, height: 360, dark: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.screen, a.drafting = screenTranscript, true
			a.link.phase = phaseLive
			project := draftTargetTestProject()
			a.link.mirror.state.Projects = []contracts.Project{project, {ID: "plain", Name: "Plain"}}
			a.link.mirror.state.Models = []contracts.Model{{ID: "provider/model", ReasoningLevels: []string{"high"}}}
			draft := &a.deviceNavigation().newChat
			draft.position.draftSignal().Set("First message")
			draft.position.attachments = []contracts.Attachment{{ID: "upload"}}
			draft.modelID, draft.reasoningLevel = "provider/model", "high"
			tt := ui.NewTesterWith(a.view, float32(shape.width), float32(shape.height), ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			click := func(role ui.AccessRole, label string) {
				t.Helper()
				item, ok := tt.AccessByRole(role, label)
				if !ok || item.Disabled || item.Bounds.W <= 0 || item.Bounds.H <= 0 {
					t.Fatalf("%q unavailable: %+v; visible: %v", label, item, tt.Texts())
				}
				tt.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
				tt.Advance(300 * time.Millisecond)
			}
			click(ui.RoleButton, "Project, No project")
			if !a.draftTargetSheetOpen() {
				t.Fatal("draft project sheet did not open")
			}
			click(ui.RoleTextField, "Search projects")
			tt.Type("工具")
			if _, ok := tt.AccessByRole(ui.RoleRadio, "Plain"); ok {
				t.Fatal("project search did not limit results")
			}
			click(ui.RoleRadio, "工具箱, /work/tools")
			if a.draftTargetSheetOpen() || draft.projectID != project.ID {
				t.Fatalf("project selection: %+v", draft)
			}
			click(ui.RoleButton, "Branch, main")
			if item, ok := tt.AccessByRole(ui.RoleRadio, "topic, New worktree"); ok && !item.Disabled {
				t.Fatal("branch without a worktree could use the project's checkout")
			}
			click(ui.RoleSwitch, "New worktree")
			if !draft.newWorktree[project.ID] {
				t.Fatal("new worktree mode did not reach the draft")
			}
			// Search to keep the target in view in short windows.
			click(ui.RoleTextField, "Search refs")
			tt.Type("TOPIC")
			click(ui.RoleRadio, "topic")
			if draft.branch != "topic" || a.draftTargetSheetOpen() {
				t.Fatalf("branch selection: %+v", draft)
			}
			click(ui.RoleButton, "Project, 工具箱")
			click(ui.RoleRadio, "No project")
			if draft.projectID != "" || draft.branch != "" || a.draftTargetSheetOpen() {
				t.Fatalf("clearing project left its branch active: %+v", draft)
			}
			click(ui.RoleButton, "Project, No project")
			tt.Key(0, ui.KeyEscape)
			tt.Advance(300 * time.Millisecond)
			if a.draftTargetSheetOpen() || !a.drafting || !draft.newWorktree[project.ID] {
				t.Fatal("Escape did not close just the target picker or the project lost its worktree preference")
			}
			if draft.pending != nil || draft.position.draftSignal().Peek() != "First message" || len(draft.position.attachments) != 1 ||
				draft.modelID != "provider/model" || draft.reasoningLevel != "high" || len(a.link.mirror.state.Sessions) != 0 {
				t.Fatalf("changing target changed or submitted other draft data: %+v", draft)
			}
		})
	}
}

func TestProjectScopesMobileDraftAndConversationModels(t *testing.T) {
	a := newApp()
	a.link.phase = phaseLive
	a.drafting = true
	state := &a.link.mirror.state
	state.Models = []contracts.Model{{ID: "all/default", Label: "Default"}}
	state.Projects = []contracts.Project{
		{ID: "left", ModelChoices: &contracts.ModelChoices{Models: []contracts.Model{{ID: "local/chat", Label: "Local", ReasoningLevels: []string{"Low"}}}}},
		{ID: "right", ModelChoices: &contracts.ModelChoices{Models: []contracts.Model{{ID: "local/chat", Label: "Other", ReasoningLevels: []string{"High"}}}}},
	}
	draft := &a.deviceNavigation().newChat
	a.setDraftProject(draft, "left")
	if got := a.currentComposerMetadata(); got.selectedModel.Label != "Local" || got.effort != "Low" || !got.canPickModel {
		t.Fatalf("draft: %+v", got)
	}
	draft.modelID, draft.reasoningLevel = "local/chat", "Low"
	a.setDraftProject(draft, "right")
	if got := a.currentComposerMetadata(); got.selectedModel.Label != "Other" || got.effort != "High" || draft.reasoningLevel != "" {
		t.Fatalf("other draft: %+v", got)
	}
	a.setDraftProject(draft, "")
	if got := a.currentComposerMetadata(); got.selectedModel.Label != "Default" || draft.modelID != "" {
		t.Fatalf("outside project: %+v", got)
	}
	a.drafting, a.openSession = false, "s"
	state.Sessions = []contracts.Session{{ID: "s", ProjectID: "left", ModelID: "local/chat"}}
	if got := a.currentComposerMetadata(); got.selectedModel.Label != "Local" || len(a.composerModels()) != 1 || a.composerModels()[0].Label != "Local" {
		t.Fatalf("selected conversation: %+v", got)
	}
}
