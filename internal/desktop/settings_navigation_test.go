package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSettingsReturnPreservesConversation(t *testing.T) {
	for _, entry := range []string{"Settings", "Usage statistics"} {
		for _, selected := range []bool{false, true} {
			for _, dark := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/selected=%v/dark=%v", entry, selected, dark), func(t *testing.T) {
					a := testApp(t)
					firstID := a.state.Sessions[0].ID
					a.state.Settings.Appearance.Mode = "light"
					if dark {
						a.state.Settings.Appearance.Mode = "dark"
					}
					id := ""
					if selected {
						id = firstID
						a.navigate("chat/" + id)
					}
					a.draft = "未发送的草稿"
					tt := ui.NewTester(a.View, 900, 700)
					if err := tt.Click(a.t(entry)); err != nil {
						t.Fatal(err)
					}
					if a.route != "settings" {
						t.Fatal("settings entry did not open settings")
					}
					if err := tt.Click(a.t("Back to conversations")); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if a.route != "chat" || a.sessionID != id || a.draft != "未发送的草稿" {
						t.Fatalf("return lost conversation or draft: route=%q id=%q draft=%q", a.route, a.sessionID, a.draft)
					}
					a.back(-1)
					a.back(1)
					if a.route != "chat" || a.sessionID != id {
						t.Fatal("history lost the returned conversation")
					}
					a.OpenRoute("settings")
					a.newConversation()
					want := ""
					if !selected {
						want = "未发送的草稿"
					}
					if a.route != "chat" || a.sessionID != "" || a.draft != want {
						t.Fatalf("canvas draft %q, want %q", a.draft, want)
					}
				})
			}
		}
	}
}

func TestSettingsReturnAfterConversationDeleted(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.OpenRoute("settings")
	a.dispatch(contracts.DeleteSession{ID: firstID})
	tt := ui.NewTester(a.View, 900, 700)
	if err := tt.Click(a.t("Back to conversations")); err != nil {
		t.Fatal(err)
	}
	if a.route != "chat" || a.sessionID != "" {
		t.Fatal("return retained deleted conversation")
	}
}

func TestDeferredNewConversationKeepsOriginalDraft(t *testing.T) {
	for _, success := range []bool{false, true} {
		a := testApp(t)
		id := a.state.Sessions[0].ID
		a.selectSession(id)
		a.draft = "keep me"
		a.annotations = []contracts.Annotation{{}}
		a.attachments = []contracts.Attachment{{}}
		a.OpenRoute("settings/Model settings")
		s := &a.modelsUI
		s.inlineID, s.inlinePendingKey = "p", "save"
		s.inlineDirty, s.inlineSaving = true, true
		a.newConversation()
		if a.sessionID != id || a.draft != "keep me" || a.route != "settings" || len(a.attachments) != 1 || len(a.annotations) != 1 {
			t.Fatal("premature reset")
		}
		input := &contracts.ProviderInput{}
		input.Provider.ID = "p"
		var err error
		if !success {
			err = fmt.Errorf("save rejected")
		}
		a.modelSettingsCommandFinished(contracts.SaveProvider{ID: "save", Provider: input}, err)
		if success {
			if a.sessionID != "" || a.route != "chat" || a.draft != "" {
				t.Fatal("new conversation did not resume")
			}
			a.selectSession(id)
		} else if a.route != "settings" || s.resumeNavigation != nil {
			t.Fatal("rejected save still navigated")
		}
		if a.sessionID != id || a.draft != "keep me" || len(a.attachments) != 1 || len(a.annotations) != 1 {
			t.Fatal("lost previous conversation draft")
		}
	}
}
