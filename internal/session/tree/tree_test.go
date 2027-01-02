package tree

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func encodeRows(t *testing.T, rows ...Node) []json.RawMessage {
	t.Helper()
	if rows == nil {
		return nil
	}
	out := make([]json.RawMessage, len(rows))
	for i, row := range rows {
		data, err := json.Marshal(contracts.Message{
			ID: row.ID, Role: row.Role, CreatedAt: row.CreatedAt,
			Blocks: []contracts.Block{{Kind: "text", Text: row.Text}},
		})
		if err != nil {
			t.Fatal(err)
		}
		out[i] = data
	}
	return out
}

func encodeHistory(t *testing.T, nodes ...Node) []json.RawMessage {
	t.Helper()
	rows := make([]json.RawMessage, len(nodes))
	for i, node := range nodes {
		message := model.Message{Role: node.Role}
		if node.Role == "user" {
			message.UserInput, message.InputIDs = true, []string{node.ID}
		} else {
			message.ReplyID = node.ID
		}
		data, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = data
	}
	return rows
}

func TestJournalSelectionAndMutableLeaves(t *testing.T) {
	header := Header{ID: "session", RootID: "root", CWD: "workspace", ParentSession: "source", ParentEntry: "base"}
	var file bytes.Buffer
	appendRows := func(previous Revision, selection string, nodes ...Node) Revision {
		t.Helper()
		batch := Begin(header, previous, selection)
		batch.Set(History, encodeHistory(t, nodes...))
		batch.Set(Message, encodeRows(t, nodes...))
		rev := batch.Finish()
		if batch.Changed() {
			if err := batch.Write(&file); err != nil {
				t.Fatal(err)
			}
		}
		return rev
	}
	a := Node{ID: "a", Role: "user", Text: "first"}
	b := Node{ID: "b", Role: "assistant", Text: "part"}
	c := Node{ID: "c", Role: "user", Text: "new request"}
	d := Node{ID: "d", Role: "assistant", Text: "alternate response"}
	first := appendRows(Revision{}, "", a, b, c)
	doc, err := Parse(file.Bytes(), header.ID, header.RootID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Header.ParentSession != "source" || doc.Header.ParentEntry != "base" || doc.Header.CWD != "workspace" {
		t.Fatal("missing fork identity")
	}
	view, anchors, err := doc.View(t.Context())
	if err != nil || view.LeafID != "c" || anchors["a"].Count != 1 || anchors["b"].Head != first.Head {
		t.Fatal("batch entries lost their positions", view, anchors, err)
	}
	left := appendRows(first, "a", a)
	left = appendRows(left, "", a, d)
	d.Text = "alternate response with tools"
	left = appendRows(left, "", a, d)
	before := file.Len()
	if unchanged := appendRows(left, "", a, d); unchanged.Head != left.Head || file.Len() != before {
		t.Fatal("unchanged data appended duplicate entries")
	}
	final := appendRows(first, "c", a, b, c)
	doc, err = Parse(file.Bytes(), header.ID, header.RootID)
	if err != nil {
		t.Fatal(err)
	}
	view, anchors, err = doc.View(t.Context())
	if err != nil || view.LeafID != "c" || len(view.Nodes) != 4 || view.Nodes[3].Text != d.Text || view.Nodes[3].ParentID != "a" || anchors["d"].Head != left.Head {
		t.Fatalf("branch view = %+v, anchors = %+v, error %v", view, anchors, err)
	}
	for head, want := range map[string][]Node{first.Head: {a, b, c}, left.Head: {a, d}, final.Head: {a, b, c}} {
		rows, rev, err := doc.Project(head)
		if err != nil || rev.Head != head || !slices.EqualFunc(rows[Message], encodeRows(t, want...), func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
			t.Fatal("historical projection lost data", head, err)
		}
	}
	if _, _, err := doc.Project("not-a-head"); err == nil {
		t.Fatal("unknown head was accepted")
	}
}

func TestJournalLargeRowsAndEmptyCollections(t *testing.T) {
	var file bytes.Buffer
	var rev Revision
	repeated := strings.Repeat("多行\n", 40000)
	for _, values := range [][]json.RawMessage{{}, encodeRows(t, Node{ID: "1", Text: repeated}), {}, nil, {}, nil} {
		batch := Begin(Header{ID: "session", RootID: "root"}, rev, "")
		batch.Set(Message, values)
		batch.Set("meta", []json.RawMessage{json.RawMessage("true")})
		rev = batch.Finish()
		if err := batch.Write(&file); err != nil {
			t.Fatal(err)
		}
		doc, err := Parse(file.Bytes(), "session", "root")
		if err != nil {
			t.Fatal(err)
		}
		rows, _, err := doc.Project(doc.Head())
		if err != nil || len(rows[Message]) != len(values) || (rows[Message] == nil) != (values == nil) {
			t.Fatal("collection identity changed", err)
		}
		if len(values) > 0 && !bytes.Equal(rows[Message][0], values[0]) {
			t.Fatal("row truncated")
		}
	}
}

func TestJournalRejectsIncompleteOrMismatchedEntries(t *testing.T) {
	var file bytes.Buffer
	batch := Begin(Header{ID: "session", RootID: "root"}, Revision{}, "")
	batch.Set(Message, encodeRows(t, Node{ID: "message"}))
	batch.Finish()
	if err := batch.Write(&file); err != nil {
		t.Fatal(err)
	}
	raw := file.Bytes()
	lines := bytes.Split(raw, []byte{'\n'})
	cases := map[string][]byte{
		"missing newline": raw[:len(raw)-1],
		"missing commit":  bytes.Join(lines[:2], []byte{'\n'}),
		"invalid version": bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":3`), 1),
		"invalid value":   bytes.Replace(raw, []byte(`"value":`), []byte(`"value":!`), 1),
		"trailing value":  bytes.Replace(raw, lines[1], append(bytes.Clone(lines[1]), ' ', '0'), 1),
		"invalid parent":  bytes.Replace(raw, []byte(`"parentId":""`), []byte(`"parentId":"other"`), 1),
		"duplicate id":    bytes.Join([][]byte{lines[0], lines[1], lines[1], lines[2], nil}, []byte{'\n'}),
	}
	for name, data := range cases {
		if _, err := Parse(data, "session", "root"); err == nil {
			t.Fatal(name, "was accepted")
		}
	}
	for _, identity := range [][2]string{{"session", "other"}, {"wrong", "root"}} {
		if _, err := Parse(raw, identity[0], identity[1]); err == nil {
			t.Fatal("journal from another owner was accepted")
		}
	}
}

func TestJournalStreamedMessageDeltas(t *testing.T) {
	var file bytes.Buffer
	var rev Revision
	common := strings.Repeat("消息\n\\", 4096)
	for i, text := range []string{"甲" + common + "一", "乙" + common + "一", "乙" + common + "二", "乙" + common + "二\n\"<追加>", "乙" + common + "二"} {
		before := file.Len()
		row := Node{ID: "current", Role: "assistant", Text: text}
		batch := Begin(Header{ID: "session", RootID: "root"}, rev, "")
		batch.Set(History, encodeHistory(t, row))
		batch.Set(Message, encodeRows(t, row))
		rev = batch.Finish()
		if err := batch.Write(&file); err != nil {
			t.Fatal(err)
		}
		if i > 0 && file.Len()-before > 1024 {
			t.Fatalf("stream update repeated a large message: %d bytes", file.Len()-before)
		}
		decoder := NewDecoder("session", "root")
		for rest := file.Bytes(); len(rest) > 0; {
			chunk := min(71, len(rest))
			if _, err := decoder.Write(rest[:chunk]); err != nil {
				t.Fatal(err)
			}
			rest = rest[chunk:]
		}
		doc, err := decoder.Finish()
		if err != nil {
			t.Fatal(err)
		}
		rows, next, err := doc.Project(rev.Head)
		if err != nil || len(rows[Message]) != 1 || !bytes.Equal(rows[Message][0], encodeRows(t, row)[0]) {
			t.Fatal("message delta did not reproduce its bytes", err)
		}
		view, _, err := doc.View(t.Context())
		if err != nil || len(view.Nodes) != 1 || view.Nodes[0].Text != strings.Join(strings.Fields(string([]rune(text)[:120])+"…"), " ") {
			t.Fatal("streamed view differs", err)
		}
		rev = next
	}
}

func TestJournalProjectKeepsBranchAndEarlierRowsImmutable(t *testing.T) {
	var file bytes.Buffer
	header := Header{ID: "session", RootID: "root"}
	save := func(previous Revision, selection string, rows ...Node) Revision {
		t.Helper()
		batch := Begin(header, previous, selection)
		batch.Set(Message, encodeRows(t, rows...))
		rev := batch.Finish()
		if err := batch.Write(&file); err != nil {
			t.Fatal(err)
		}
		return rev
	}
	base := Node{ID: "a", Role: "assistant", Text: strings.Repeat("文", 2048)}
	first := save(Revision{}, "", base)
	long := base
	long.Text += strings.Repeat("x", 512)
	second := save(first, "", long)
	edit := long
	edit.Text = base.Text + "中文\n\"" + long.Text[len(base.Text)+19:]
	third := save(second, "", edit)
	added := Node{ID: "b", Role: "user", Text: long.Text}
	fourth := save(third, "", edit, added)
	shorter := added
	shorter.Text = base.Text + "!"
	fifth := save(fourth, "", edit, shorter)
	sixth := save(fifth, "", edit)
	seventh := save(sixth, "", base)
	branch := save(second, "a", base)
	doc, err := Parse(file.Bytes(), header.ID, header.RootID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rev  Revision
		want []Node
	}{
		{seventh, []Node{base}}, {fifth, []Node{edit, shorter}},
		{fourth, []Node{edit, added}}, {branch, []Node{base}},
		{third, []Node{edit}}, {second, []Node{long}}, {first, []Node{base}},
	} {
		state, _, err := doc.Project(tc.rev.Head)
		if err != nil || !slices.EqualFunc(state[Message], encodeRows(t, tc.want...), func(a, b json.RawMessage) bool {
			return bytes.Equal(a, b)
		}) {
			t.Fatalf("incorrect projection for %q: %v", tc.rev.Head, err)
		}
	}
}

func TestJournalProjectRejectsInvalidIntermediateDelta(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delta entry
	}{
		{"overlap", entry{Prefix: 3, Suffix: 2, Value: json.RawMessage(`"x"`)}},
		{"wrong type", entry{Prefix: 2, Suffix: 1, Value: json.RawMessage("42")}},
		{"missing tail", entry{Index: 1, Prefix: 2, Suffix: 1, Value: json.RawMessage(`"x"`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			delta := tc.delta
			delta.Type, delta.ID, delta.ParentID = Message, "bad", "delta"
			doc := Journal{
				index: map[string]int{"base": 0, "delta": 1, "bad": 2, "full": 3, "end": 4},
				entries: []entry{
					{Type: Message, ID: "base", Value: json.RawMessage(`"a"`)},
					{Type: Message, ID: "delta", ParentID: "base", Prefix: 2, Suffix: 1, Value: json.RawMessage(`"b"`)},
					delta,
					{Type: Message, ID: "full", ParentID: "bad", Value: json.RawMessage(`"ok"`)},
					{Type: commit, ID: "end", ParentID: "full"},
				},
			}
			if _, _, err := doc.Project(doc.Head()); err == nil {
				t.Fatal("a later replacement hid a corrupt delta")
			}
		})
	}
}
