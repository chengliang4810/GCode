package main

import (
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func reasoningTestCatalog() []contracts.Model {
	return []contracts.Model{
		{ID: "provider/first", Label: "First model", ReasoningLevels: []string{"Low", "High", "Extra high"}},
		{ID: "provider/second", Label: "Second model", ReasoningLevels: []string{"Medium", "High"}},
		{ID: "provider/basic", Label: "Plain model"},
	}
}

func clickComposerChoice(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string, checked bool) {
	t.Helper()
	node, ok := tt.AccessByRole(role, label)
	if !ok || node.Disabled || node.Checked != checked || node.Bounds.W <= 0 || node.Bounds.H <= 0 {
		t.Fatalf("choice %q unavailable: %+v; visible=%v", label, node, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
	tt.Advance(time.Second)
}

func TestDraftComposerSelectsModelAndReasoningLocally(t *testing.T) {
	for _, shape := range []struct {
		name          string
		width, height int
		dark          bool
	}{
		{name: "narrow light", width: 320, height: 720},
		{name: "landscape dark", width: 800, height: 360, dark: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.deviceAddress = "https://example.invalid"
			a.screen, a.drafting = screenTranscript, true
			a.link.phase = phaseLive
			a.link.mirror.state.Models = reasoningTestCatalog()
			draft := &a.deviceNavigation().newChat
			draft.position.draftSignal().Set("First message")
			tt := ui.NewTesterWith(a.view, float32(shape.width), float32(shape.height), ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			chooseEffort := a.t("Select reasoning effort")
			clickComposerChoice(t, tt, ui.RoleButton, chooseEffort, false)
			if low, ok := tt.AccessByRole(ui.RoleRadio, "Low"); !ok || !low.Checked {
				t.Fatal("the first configured effort should be selected for a fresh draft")
			}
			clickComposerChoice(t, tt, ui.RoleRadio, "Extra high", false)
			if draft.modelID != "provider/first" || draft.reasoningLevel != "Extra high" || !tt.HasText("Extra high") {
				t.Fatalf("effort choice did not reach the draft: model=%q effort=%q", draft.modelID, draft.reasoningLevel)
			}
			clickComposerChoice(t, tt, ui.RoleButton, "First model", false)
			clickComposerChoice(t, tt, ui.RoleRadio, "Second model", false)
			if draft.modelID != "provider/second" || draft.reasoningLevel != "Medium" || !tt.HasText("Medium") {
				t.Fatalf("changing model retained the old effort: model=%q effort=%q", draft.modelID, draft.reasoningLevel)
			}
			clickComposerChoice(t, tt, ui.RoleButton, "Second model", false)
			clickComposerChoice(t, tt, ui.RoleRadio, "Plain model", false)
			if _, ok := tt.AccessByRole(ui.RoleButton, chooseEffort); ok || draft.reasoningLevel != "" {
				t.Fatal("a model without thinking levels still offers or retains a level")
			}
			if len(a.link.mirror.state.Sessions) != 0 || a.openSession != "" || draft.position.draftSignal().Peek() != "First message" || a.notice != "" {
				t.Fatal("choosing a model or thinking level changed the draft text or tried to write a session")
			}
			*draft = newConversationDraft{}
			if got := a.currentComposerMetadata().selectedModel.ID; got != "provider/basic" {
				t.Fatalf("new draft selected %q instead of the last model", got)
			}
		})
	}
}

func TestExistingComposerSendsReasoningUpdateAndFollowsHostProjection(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	synctest.Test(t, func(t *testing.T) {
		a := conversationActionApp(t)
		state := &a.link.mirror.state
		state.Models = reasoningTestCatalog()
		state.Sessions[0].ModelID = "provider/first"
		state.Sessions[0].ReasoningLevel = "low"
		submissions := make(chan contracts.UpdateSession, 1)
		accept := make(chan struct{}, 1)
		defer close(accept)
		host := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				CommandID string
				Command   struct {
					Kind string
					contracts.UpdateSession
				}
			}
			if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			if body.Command.Kind != "session.update" {
				t.Errorf("unexpected request: %s", body.Command.Kind)
			}
			submissions <- body.Command.UpdateSession
			select {
			case <-accept:
				writeCommandAccepted(w, body.CommandID)
			case <-r.Context().Done():
			}
		}))
		client, err := remote.NewClientVia("https://example.com", strings.Repeat("x", 24),
			host.Client().Transport.(*http.Transport).DialTLSContext)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		a.link.client = client
		tt := build(t, a)
		chooseEffort := a.t("Select reasoning effort")
		clickComposerChoice(t, tt, ui.RoleButton, chooseEffort, false)
		if low, ok := tt.AccessByRole(ui.RoleRadio, "Low"); !ok || !low.Checked {
			t.Fatal("the picker should mark the host's current effort")
		}
		clickComposerChoice(t, tt, ui.RoleRadio, "High", false)
		command := <-submissions
		change := command
		if change.ID != a.openSession ||
			change.ModelID != nil || change.ReasoningLevel == nil || *change.ReasoningLevel != "High" {
			t.Fatalf("unexpected reasoning update: %+v", change)
		}
		if state.Sessions[0].ReasoningLevel != "low" || !tt.HasText("Low") {
			t.Fatal("the client changed its projection before a host frame")
		}
		a.link.mu.Lock()
		state.Sessions[0].ReasoningLevel = "High"
		a.link.mu.Unlock()
		a.hostProjectionChanged()
		tt.Frame()
		if current, ok := tt.AccessByRole(ui.RoleButton, chooseEffort); !ok || current.Value != "High" {
			t.Fatalf("effort trigger did not follow the host projection: %+v", current)
		}
		accept <- struct{}{}
		synctest.Wait()
		if a.notice != "" {
			t.Fatalf("accepted reasoning update left an error: %q", a.notice)
		}
	})
}

func TestComposerMissingModelPromptsBeforeSend(t *testing.T) {
	for _, tc := range []struct {
		name, modelID string
		width, height int
		dark          bool
	}{
		{name: "unselected", width: 360, height: 740},
		{name: "phone-light", modelID: "removed/model", width: 360, height: 740},
		{name: "tablet-dark", modelID: "removed/model", width: 800, height: 760, dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := conversationActionApp(t)
			a.language = i18n.Chinese
			state := &a.link.mirror.state
			state.Models = reasoningTestCatalog()
			state.Sessions[0].ModelID = tc.modelID
			a.composerPosition().draftSignal().Set("保留已经输入的草稿")
			tt := ui.NewTesterWith(a.view, float32(tc.width), float32(tc.height), ui.TesterOptions{Dark: tc.dark})
			defer tt.Close()
			if _, ok := tt.AccessByRole(ui.RoleButton, "请选择模型"); !ok {
				t.Fatalf("missing model did not prompt on opening: %v", tt.Texts())
			}
			send, ok := tt.AccessByRole(ui.RoleButton, a.t("Send"))
			if !ok || !send.Disabled {
				t.Fatalf("missing model left send enabled: %+v", send)
			}
			a.send("")
			if got := a.composerPosition().draftSignal().Peek(); got != "保留已经输入的草稿" {
				t.Fatalf("invalid send discarded the draft: %q", got)
			}
			if out := os.Getenv("GCODE_MISSING_MODEL_EVIDENCE"); out != "" {
				if err := os.MkdirAll(out, 0755); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(out, "mobile-"+tc.name+"-missing-model.png"))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, tt.Image())
				if closeErr := file.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestComposerEmptyCatalogKeepsDraftAndOffersConfiguration(t *testing.T) {
	for _, draft := range []bool{false, true} {
		a := conversationActionApp(t)
		a.drafting = draft
		if draft {
			a.openSession = ""
			a.deviceNavigation().newChat.modelID = "removed/model"
		}
		state := &a.link.mirror.state
		state.Sessions[0].ModelID = "removed/model"
		state.ModelCatalog.State = contracts.CatalogEmpty
		a.composerPosition().draftSignal().Set("keep this draft")
		tt := ui.NewTester(a.view, 360, 740)
		if send, ok := tt.AccessByRole(ui.RoleButton, a.t("Send")); !ok || !send.Disabled {
			t.Fatalf("draft=%v: empty catalog left send enabled", draft)
		}
		if !draft {
			if goal, ok := tt.AccessByRole(ui.RoleButton, a.t("Start a goal")); !ok || !goal.Disabled {
				t.Fatal("goal creation enabled without a model")
			}
		}
		a.send("")
		if a.composerPosition().draftSignal().Peek() != "keep this draft" {
			t.Fatal("empty catalog lost input")
		}
		if err := tt.Click(a.t("Configure models")); err != nil || a.phone.panel.Get() != panelModels || !a.phone.panelOpen.Get() {
			t.Fatalf("draft=%v: no model management action: %v", draft, err)
		}
	}
}
