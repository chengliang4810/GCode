package desktop

import (
	"encoding/json"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
	"github.com/egoist/mygo/ui"
)

// patchFrame builds one patch frame the way a host does: the named domain is
// encoded exactly as the snapshot would encode it, and nothing else travels.
func patchFrame(t *testing.T, revision, sequence uint64, domain contracts.Domain, value any) wire.PatchSet {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return wire.PatchSet{Revision: revision, Sequence: sequence, Base: revision - 1,
		Domains: []wire.DomainPatch{{Domain: domain, Value: encoded}}}
}

func sessionIndex(t *testing.T, sessions []contracts.Session, id string) int {
	t.Helper()
	index := slices.IndexFunc(sessions, func(session contracts.Session) bool { return session.ID == id })
	if index < 0 {
		t.Fatalf("fixture session %q missing", id)
	}
	return index
}

// 补丁帧更新会话标题：只带被点名的域，不触发整份快照重放。
func TestPatchEventUpdatesSessionTitleWithoutFullSnapshot(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	sendDesktopMessage(t, a, firstID, "Confirm the title")
	title := a.state.Sessions[0].Title
	a.selectSession(firstID)
	tt := ui.NewTester(a.View, 1320, 880)
	if !tt.HasText(title) {
		t.Fatal("fixture title missing before the patch")
	}
	loaded := len(a.state.Messages[firstID])
	if loaded == 0 {
		t.Fatal("fixture conversation was not loaded")
	}
	revision := a.state.Revision
	sessions := slices.Clone(a.state.Sessions)
	sessions[sessionIndex(t, sessions, firstID)].Title = "Renamed by a patch frame"
	patch := patchFrame(t, revision+1, 1, contracts.DomainSessions, sessions)

	a.applyEvent(contracts.Event{Kind: "session.renamed", Revision: patch.Revision, Sequence: 1, Update: &patch})
	if a.state.Revision != revision+1 {
		t.Fatalf("revision = %d, want %d", a.state.Revision, revision+1)
	}
	if title := a.state.Sessions[sessionIndex(t, a.state.Sessions, firstID)].Title; title != "Renamed by a patch frame" {
		t.Fatalf("title = %q", title)
	}
	// The frame named one domain, so the conversation the desktop already held
	// must survive: a replayed full snapshot would have had to arrive for it to
	// be anything else.
	if got := len(a.state.Messages[firstID]); got != loaded {
		t.Fatalf("conversation changed from %d to %d messages through a session patch", loaded, got)
	}
	tt.Frame()
	if !tt.HasText("Renamed by a patch frame") {
		t.Fatal("the patched title was not rendered")
	}
	if tt.HasText(title) {
		t.Fatal("the previous title is still on screen")
	}
	// A replay of the same frame is normal after a reconnect and changes nothing.
	a.applyEvent(contracts.Event{Kind: "session.renamed", Revision: patch.Revision, Sequence: 1, Update: &patch})
	if a.state.Revision != revision+1 || a.errorText != "" {
		t.Fatalf("a replayed patch changed state: revision %d, error %q", a.state.Revision, a.errorText)
	}
}

// 不能合并的帧要留下可见的错误，而不是悄悄把错误状态画出来。
func TestPatchEventRejectsAnUnknownDomain(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	revision := a.state.Revision
	titles := slices.Clone(a.state.Sessions)
	patch := wire.PatchSet{Revision: revision + 1, Sequence: 1, Base: revision,
		Domains: []wire.DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}}}

	a.applyEvent(contracts.Event{Kind: "settings.changed", Revision: patch.Revision, Update: &patch})
	if a.state.Revision != revision {
		t.Fatalf("a rejected patch advanced the revision to %d", a.state.Revision)
	}
	if a.errorText == "" {
		t.Fatal("an unappliable patch was swallowed")
	}
	if !slices.EqualFunc(titles, a.state.Sessions, func(x, y contracts.Session) bool { return x.Title == y.Title }) {
		t.Fatal("a rejected patch changed the session list")
	}
}

// 补丁带 messages 域时，消息正文已经是权威的，挂起的增量偏移必须丢弃；
// 不带 messages 的补丁必须保留它们，否则下一次增量会把文本追加两遍。
func TestPatchEventKeepsStreamOffsetsUnlessMessagesArePatched(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	revision := a.state.Revision
	a.transcriptStreams = map[string]*transcriptStream{firstID: {messageID: "m-1"}}
	sessions := slices.Clone(a.state.Sessions)
	sessions[sessionIndex(t, sessions, firstID)].Unread = true
	a.applyEvent(contracts.Event{Kind: "session.changed", Revision: revision + 1,
		Update: ptr(patchFrame(t, revision+1, 1, contracts.DomainSessions, sessions))})
	if a.transcriptStreams == nil {
		t.Fatal("a session patch dropped the pending delta offsets")
	}
	a.applyEvent(contracts.Event{Kind: "message.finished", Revision: revision + 2,
		Update: ptr(patchFrame(t, revision+2, 2, contracts.DomainMessages, a.state.Messages))})
	if a.transcriptStreams != nil {
		t.Fatal("a messages patch kept offsets for text it just replaced")
	}
}

func ptr[T any](value T) *T { return &value }
