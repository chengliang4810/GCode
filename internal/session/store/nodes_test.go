package store

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestSelectNodeAfterBranchRestart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		finalID string
		want    int
	}{
		{"same reply", "inspect", 4},
		{"separate reply", "answer", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := storage.Options{Home: t.TempDir()}
			roots, err := storage.Open(options)
			if err != nil {
				t.Fatal(err)
			}
			defer roots.Close()
			state := contracts.Snapshot{Messages: make(map[string][]contracts.Message)}
			repo := New(roots, &state)
			parent, err := repo.Create(contracts.CreateSession{Name: "parent"}, "")
			if err != nil {
				t.Fatal(err)
			}
			appendMessage := func(id, role, text string) {
				state.Messages[parent.ID] = append(state.Messages[parent.ID], contracts.Message{
					ID: id, SessionID: parent.ID, Role: role, Blocks: []contracts.Block{{Kind: "text", Text: text}},
				})
			}
			appendMessage("question", "user", "inspect")
			appendMessage("inspect", "assistant", "checking")
			if tc.finalID != "inspect" {
				appendMessage(tc.finalID, "assistant", "done")
			}
			appendMessage("next", "user", "next")
			transcript := repo.Transcripts[parent.ID]
			transcript.Append(model.Message{Role: "user", UserInput: true, InputIDs: []string{"question"}, Text: "inspect"})
			transcript.Append(model.Message{Role: "assistant", ReplyID: "inspect", Calls: []model.Call{{ID: "read1", Name: "read", Arguments: "{}"}}})
			transcript.Append(model.Message{Role: "tool", CallID: "read1", Text: "evidence"})
			transcript.Append(model.Message{Role: "assistant", ReplyID: tc.finalID, Text: "done"})
			transcript.Append(model.Message{Role: "user", UserInput: true, InputIDs: []string{"next"}, Text: "next"})
			child, err := repo.Create(contracts.CreateSession{Name: "branch"}, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.Inherit(parent, child, "", nil); err != nil {
				t.Fatal(err)
			}
			selected := state.Messages[child.ID][1].ID
			if err := repo.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := roots.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := storage.Open(options)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			reader := New(reopened, &contracts.Snapshot{})
			if err := reader.Load(); err != nil {
				t.Fatal(err)
			}
			disk, _, err := reader.SelectNode(child, reader.Records[child.ID], selected)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("display=%d history=%d context=%d wantRows=%d", len(disk.Messages), len(disk.History), len(disk.Context), tc.want)
			if len(disk.Messages) != 2 {
				t.Fatal("unexpected display boundary")
			}
			for name, rows := range map[string][]model.Message{"history": disk.History, "context": disk.Context} {
				if len(rows) != tc.want || rows[2].CallID != "read1" || rows[2].Text != "evidence" ||
					tc.want == 4 && (rows[3].ReplyID != selected || rows[3].Text != "done") {
					t.Errorf("%s lost the selected reply or included a later message", name)
				}
			}
		})
	}
}
