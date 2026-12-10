package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestPromptPredictionKeyboardAndDismissal(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.General.PromptPrediction = true
	id := a.sessionID
	predict := func() {
		a.predictions = map[string]*promptPrediction{id: {turn: "turn", choices: []string{"查看改动", "运行测试"}}}
	}
	predict()
	sends, stops := 0, 0
	tt := promptTester(t, a, 480, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if a.draft != "查看改动" || sends != 0 {
		t.Fatalf("Tab must fill without submitting: %q, sends=%d", a.draft, sends)
	}
	a.draft = ""
	predict()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if !a.predictions[id].dismissed || a.draft != "" || stops != 0 {
		t.Fatal("Escape failed to dismiss the suggestion")
	}
	predict()
	tt.Type("自己的草稿")
	tt.Frame()
	a.draft = ""
	tt.Frame()
	if !a.predictions[id].dismissed {
		t.Fatal("suggestion came back after editing")
	}
	predict()
	a.attachments = []contracts.Attachment{{Name: "reference.txt"}}
	tt.Frame()
	if !a.predictions[id].dismissed {
		t.Fatal("attachment did not dismiss prediction")
	}
	a.observePromptPrediction(contracts.Event{Kind: "run.started", SessionID: id})
	if a.predictions[id] != nil {
		t.Fatal("old suggestion survived a new run")
	}
}
