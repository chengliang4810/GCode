package tree

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestViewStreamedBranches(t *testing.T) {
	header := Header{ID: "session", RootID: "root"}
	var file bytes.Buffer
	save := func(prev Revision, selection string, nodes ...Node) Revision {
		t.Helper()
		b := Begin(header, prev, selection)
		b.Set(Message, encodeRows(t, nodes...))
		b.Set(History, encodeHistory(t, nodes...))
		next := b.Finish()
		if err := b.Write(&file); err != nil {
			t.Fatal(err)
		}
		return next
	}
	user := Node{ID: "u", Role: "user", Text: "question"}
	reply := Node{ID: "a", Role: "assistant", Text: "  " + strings.Repeat("文", 2000)}
	root := save(Revision{}, "", user, reply)
	first := root
	for _, part := range []string{" x", "\n\"\\", "尾"} {
		reply.Text += part
		first = save(first, "", user, reply)
	}
	fork := save(root, "u", user)
	reply.ID = "b"
	fork = save(fork, "", user, reply)
	reply.Text += " more"
	fork = save(fork, "", user, reply)
	reply.Text = "edited" + reply.Text
	fork = save(fork, "", user, reply)

	doc, err := Parse(file.Bytes(), header.ID, header.RootID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := doc.View(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled view: %v", err)
	}
	for range 2 {
		v, targets, err := doc.View(t.Context())
		if err != nil || v.LeafID != "b" || len(v.Nodes) != 3 ||
			v.Nodes[1].Text != strings.Repeat("文", 120)+"…" || v.Nodes[1].ParentID != "u" ||
			!strings.HasPrefix(v.Nodes[2].Text, "edited 文") || v.Nodes[2].ParentID != "u" ||
			targets["a"] != (Target{Head: first.Head, Count: 2}) || targets["b"] != (Target{Head: fork.Head, Count: 2}) {
			t.Fatalf("view = %+v, targets = %+v, err = %v", v, targets, err)
		}
	}
	for i, e := range doc.entries {
		if e.Type == navigate {
			doc.entries[i].ParentID = first.Head
			if _, _, err := doc.View(t.Context()); err == nil {
				t.Fatal("navigation to the wrong revision was accepted")
			}
			return
		}
	}
	t.Fatal("missing navigation entry")
}

func TestViewValidatesEveryDelta(t *testing.T) {
	msg := Node{ID: "a", Role: "assistant", Text: strings.Repeat("x", 5000)}
	base := encodeRows(t, msg)[0]
	msg.Text += "y"
	next := encodeRows(t, msg)[0]
	delta := entry{Type: Message, Value: next}
	delta.shorten(base)
	quoted := func(part string) json.RawMessage {
		t.Helper()
		value, err := json.Marshal(part)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	insert := entry{Type: Message, Prefix: delta.Prefix + 1, Suffix: delta.Suffix, Value: quoted("z")}
	for _, tc := range []struct {
		name string
		bad  entry
	}{
		{"unterminated escape", entry{Type: Message, Prefix: insert.Prefix, Suffix: insert.Suffix, Value: quoted("\\")}},
		{"wrong nested type", entry{Type: Message, Prefix: insert.Prefix, Suffix: insert.Suffix, Value: quoted(`","tool":42,"text":"`)}},
		{"not a string", entry{Type: Message, Prefix: insert.Prefix, Suffix: insert.Suffix, Value: json.RawMessage("42")}},
		{"overlap", entry{Type: Message, Prefix: insert.Prefix, Suffix: insert.Suffix + 1, Value: insert.Value}},
		{"position", entry{Type: Message, Index: 1, Prefix: insert.Prefix, Suffix: insert.Suffix, Value: insert.Value}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := Journal{entries: []entry{{Type: Message, Value: base}, delta, tc.bad, {Type: Message, Value: next}, {Type: commit, ID: "end"}}}
			if _, _, err := doc.View(t.Context()); err == nil {
				t.Fatal("a valid final message hid an invalid revision")
			}
		})
	}
	// A valid structural insertion can change identity even at the text boundary.
	insert.Value = quoted(`"}],"id":"b","blocks":[{"kind":"text","text":"new`)
	insert.Timestamp = time.Unix(42, 0)
	doc := Journal{entries: []entry{{Type: History, Value: encodeHistory(t, msg)[0]}, {Type: Message, Value: base}, delta, insert,
		{Type: History, Value: encodeHistory(t, Node{ID: "b", Role: "assistant"})[0]}, {Type: commit, ID: "end"}}}
	v, targets, err := doc.View(t.Context())
	if err != nil || v.LeafID != "b" || len(v.Nodes) != 2 || v.Nodes[1].Text != "new" || v.Nodes[1].CreatedAt != insert.Timestamp || targets["b"].Head != "end" {
		t.Fatal(v, targets, err)
	}
}

func TestPreviewMatchesFullDecoding(t *testing.T) {
	m := contracts.Message{ID: "a", Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("x", 5000)}}}
	var tail previewTail
	var previous json.RawMessage
	var id string
	for i, part := range []string{"", "a", "b", "\n\"\\", "中文", "c"} {
		m.Blocks[0].Text += part
		full, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		e := entry{Type: Message, Value: full}
		e.shorten(previous)
		got, raw, err := tail.preview(e, id, previous)
		want, _, fullErr := new(previewTail).preview(entry{Value: full}, "", nil)
		if err != nil || fullErr != nil || got != want || !bytes.Equal(raw, full) {
			t.Fatalf("step %d: got %+v, want %+v, errors %v %v", i, got, want, err, fullErr)
		}
		id, previous = got.ID, raw
	}
}
