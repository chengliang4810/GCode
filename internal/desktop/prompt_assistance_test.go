package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type assistanceFixture struct {
	contracts.Service
	run func(context.Context, contracts.PromptAssistanceRequest) (contracts.PromptAssistanceResult, error)
}

func TestAppGuideSavesLanguageAppearanceAndLocalCompletion(t *testing.T) {
	a, backend := settingsTestApp(t)
	marker := filepath.Join(t.TempDir(), "desktop-guide-completed")
	if err := a.guide.load(marker); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(a.palette.UI()); a.appGuideDialog() }, 900, 640)
	for _, label := range []string{"Next", "Back", "Choose Color scheme", "Dark", "Choose Language", "简体中文"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	state, err := backend.Snapshot(t.Context())
	if err != nil || state.Settings.General.Language != "zh-CN" || state.Settings.Appearance.Mode != "dark" {
		t.Fatalf("guide preferences: language=%q, mode=%q, err=%v", state.Settings.General.Language, state.Settings.Appearance.Mode, err)
	}
	a.guide.open.Set(false)
	tt.Frame()
	var next appGuide
	if err := next.load(marker); err != nil || next.open.Peek() {
		t.Fatalf("completion was not saved locally: open=%t, err=%v", next.open.Peek(), err)
	}
}

func (f assistanceFixture) AssistPrompt(ctx context.Context, in contracts.PromptAssistanceRequest, _ func(string) error) (contracts.PromptAssistanceResult, error) {
	return f.run(ctx, in)
}

func TestPromptPredictionKeyboardAndDismissal(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.General.PromptPrediction = true
	id := a.sessionID
	predict := func() {
		a.predictions = map[string]*promptPrediction{id: {turn: "turn", choices: []string{"查看改动", "运行测试"}}}
		a.publishTranscriptUpdates()
	}
	predict()
	sends, stops := 0, 0
	tt := promptTester(t, a, 480, &sends, &stops)
	if !tt.HasText("查看改动  ⇥") {
		t.Fatal("inline suggestion is missing")
	}
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if a.draft != "查看改动" || sends != 0 {
		t.Fatalf("Tab must fill without submitting: %q, sends=%d", a.draft, sends)
	}
	a.draft = ""
	a.syncPrompt(&a.prompt, a.draft)
	predict()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if !a.predictions[id].dismissed || a.draft != "" || stops != 0 {
		t.Fatal("Escape failed to dismiss the suggestion")
	}
	if tt.HasText("查看改动  ⇥") {
		t.Fatal("dismissed suggestion is still visible")
	}
	predict()
	tt.Type("自己的草稿")
	tt.Frame()
	a.draft = ""
	a.syncPrompt(&a.prompt, a.draft)
	tt.Frame()
	if !a.predictions[id].dismissed {
		t.Fatal("suggestion came back after editing")
	}
	predict()
	a.attachments = []contracts.Attachment{{Name: "reference.txt"}}
	a.refreshStagedComposer()
	tt.Frame()
	if !a.predictions[id].dismissed {
		t.Fatal("attachment did not dismiss prediction")
	}
	a.observePromptPrediction(contracts.Event{Kind: "run.started", SessionID: id})
	if a.predictions[id] != nil {
		t.Fatal("old suggestion survived a new run")
	}
}

func TestPromptOptimizerProtectsDraftAndSelectsSuccessfulCandidates(t *testing.T) {
	a := testApp(t, "default")
	a.draft = "original"
	p := composerSurfaceProps{draft: &a.draft, controls: a.centralControls()}
	svc := assistanceFixture{Service: a.service}
	svc.run = func(_ context.Context, in contracts.PromptAssistanceRequest) (contracts.PromptAssistanceResult, error) {
		if in.Draft != "original" {
			t.Fatalf("unexpected source: %q", in.Draft)
		}
		a.draft = "edited while generating"
		return contracts.PromptAssistanceResult{Text: "rewritten"}, nil
	}
	a.service = svc
	a.startRewrite(p)
	if a.draft != "edited while generating" || a.rewrite == nil || !a.rewrite.open {
		t.Fatal("overwrote newer draft or did not offer the result")
	}
	a.cancelRewrite()
	if a.draft != "edited while generating" {
		t.Fatal("cancel lost the new draft")
	}

	settings := &a.state.Settings.PromptOptimizer
	settings.ResultCount, settings.ChoosePreset = 3, true
	settings.Presets = []contracts.OptimizePreset{{Name: "unfinished"}, {Name: "clarify", Guidance: "be precise"}}
	a.state.Messages[a.sessionID] = []contracts.Message{{Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: "visible at click"}}}}
	calls := 0
	svc.run = func(_ context.Context, in contracts.PromptAssistanceRequest) (contracts.PromptAssistanceResult, error) {
		calls++
		if in.Guidance != "be precise" {
			t.Fatalf("guidance was %q", in.Guidance)
		}
		if in.Conversation != "[assistant]\nvisible at click" {
			t.Fatalf("candidate used later conversation text: %q", in.Conversation)
		}
		if calls == 1 {
			return contracts.PromptAssistanceResult{}, errors.New("unavailable")
		}
		return contracts.PromptAssistanceResult{Text: "selected rewrite"}, nil
	}
	a.service = svc
	a.startRewrite(p)
	s := a.rewrite
	if s == nil || !s.choosing || len(s.settings.Presets) != 1 || calls != 0 {
		t.Fatalf("invalid preset stage: %+v", s)
	}
	a.state.Messages[a.sessionID][0].Blocks[0].Text = "later update"
	a.generateRewrites(s, s.settings.Presets[0].Guidance)
	if s.selected != 1 || !s.open || calls != 3 || a.draft != "edited while generating" {
		t.Fatalf("candidate selection: %+v, calls=%d", s, calls)
	}
	a.applyRewrite(s)
	if a.draft != "selected rewrite" || a.rewrite != nil {
		t.Fatal("selected candidate wasn't applied")
	}
}

func TestPromptOptimizerCancellationIgnoresLateResults(t *testing.T) {
	a := testApp(t, "default")
	a.draft = "leave this here"
	a.service = assistanceFixture{Service: a.service, run: func(ctx context.Context, _ contracts.PromptAssistanceRequest) (contracts.PromptAssistanceResult, error) {
		a.cancelRewrite()
		if ctx.Err() == nil {
			t.Fatal("provider request was not canceled")
		}
		return contracts.PromptAssistanceResult{Text: "late result"}, nil
	}}
	a.startRewrite(composerSurfaceProps{draft: &a.draft, controls: a.centralControls()})
	if a.draft != "leave this here" || a.rewrite != nil {
		t.Fatal("late result applied after cancel")
	}
}
