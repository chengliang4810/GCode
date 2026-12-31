package transcript

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
)

func TestEntriesRestartAfterEarlyStopAndKeepContinuationOwnership(t *testing.T) {
	backing := []contracts.Block{{Kind: "text", Text: "甲"}, {Text: "保留"}}
	messages := []contracts.Message{
		{ID: "a", TurnID: "one", Role: "assistant", Blocks: backing[:1], DurationMS: 12,
			Usage: contracts.Usage{InputTokens: 8, ContextTokens: 10}},
		{ID: "b", TurnID: "two", ContinuationOf: "a", Role: "assistant",
			Blocks: []contracts.Block{{Kind: "text", Text: "乙"}}, DurationMS: 36,
			FileChanges: []contracts.ReplyFileChange{{Path: "one.go"}}, Usage: contracts.Usage{OutputTokens: 5}},
		{ID: "c", TurnID: "three", ContinuationOf: "b", Role: "assistant", Streaming: true,
			Usage: contracts.Usage{CachedTokens: 6, ContextTokens: 20, ContextLimit: 100}},
		{ID: "user", Role: "user"},
		{ID: "d", TurnID: "one", ContinuationOf: "c", Role: "assistant"},
	}
	entries := Entries(messages)
	for item := range entries {
		if item.ID != "a" || !item.Streaming || item.DurationMS != 36 ||
			len(item.FileChanges) != 1 || item.FileChanges[0].Path != "one.go" {
			t.Fatalf("joined metadata = %+v", item)
		}
		want := contracts.Usage{InputTokens: 8, OutputTokens: 5, CachedTokens: 6, ContextTokens: 20, ContextLimit: 100}
		if item.Usage != want || len(item.Blocks) != 2 || item.Blocks[1].Text != "乙" {
			t.Fatalf("joined usage or blocks = %+v", item)
		}
		item.Blocks[0].Text = "已改"
		break
	}
	got := slices.Collect(entries)
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "user" || got[2].ID != "d" {
		t.Fatalf("repeated iteration crossed a user message: %+v", got)
	}
	if got[0].Blocks[0].Text != "甲" || backing[0].Text != "甲" || backing[1].Text != "保留" {
		t.Fatalf("joined blocks modified snapshot: %+v", backing)
	}
}
