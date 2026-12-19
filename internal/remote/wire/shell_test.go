package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func newShellSnapshotFixture(n, count, textBytes int) contracts.Snapshot {
	snapshot := contracts.Snapshot{SchemaVersion: contracts.SchemaVersion, Revision: 77, Messages: map[string][]contracts.Message{}}
	for index := 0; index < n; index++ {
		id := fmt.Sprintf("s_%02d", index)
		snapshot.Sessions = append(snapshot.Sessions, contracts.Session{ID: id, Title: fmt.Sprintf("Conversation %02d", index)})
		messages := make([]contracts.Message, count)
		for position := range messages {
			messages[position] = contracts.Message{
				ID:        fmt.Sprintf("m_%02d_%03d", index, position+1),
				SessionID: id,
				Blocks: []contracts.Block{{
					ID:   fmt.Sprintf("b_%02d_%03d", index, position+1),
					Kind: "text",
					Text: strings.Repeat(fmt.Sprintf("w%d ", position), max(textBytes/4, 1)),
				}},
			}
		}
		snapshot.Messages[id] = messages
	}
	return snapshot
}

func TestShellBudgetIncludesSequence(t *testing.T) {
	source := newShellSnapshotFixture(1, 0, 0)
	source.Messages = nil
	shell, err := ShellOf(source, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	size, err := shell.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	source.Sessions[0].Title += strings.Repeat("x", ShellSnapshotBytes-size)
	if _, err := ShellOf(source, 0, 123456); !errors.Is(err, ErrShellOverBudget) {
		t.Fatalf("sequence pushed shell over budget, got %v", err)
	}
}

func TestShellBudgetIncludesResponseNewline(t *testing.T) {
	source := newShellSnapshotFixture(1, 1, 16)
	shell, err := ShellOf(source, 1, 42)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(shell)
	if err != nil {
		t.Fatal(err)
	}
	source.Messages["s_00"][0].Blocks[0].Text += strings.Repeat("x", ShellSnapshotBytes-len(body))
	shell, err = ShellOf(source, 1, 42)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if err := json.NewEncoder(recorder).Encode(shell); err != nil {
		t.Fatal(err)
	}
	if recorder.Body.Len() > ShellSnapshotBytes || !shell.TailTruncated {
		t.Fatalf("shell = %d bytes, tail = %d, budget = %d", recorder.Body.Len(), shell.Tail, ShellSnapshotBytes)
	}
}

func TestShellSkipsLargeToolBodyWithoutDroppingNewerText(t *testing.T) {
	source := newShellSnapshotFixture(1, 3, 16)
	list := source.Messages["s_00"]
	list[1].Blocks = []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{Output: strings.Repeat("x", ShellSnapshotBytes)}}}
	shell, err := ShellOf(source, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	kept := shell.Messages["s_00"]
	if !shell.TailTruncated || shell.Tail != 1 || len(kept) != 1 || kept[0].ID != list[2].ID {
		t.Fatalf("tail=%d kept=%d truncated=%t", shell.Tail, len(kept), shell.TailTruncated)
	}
}

func TestShellOfKeepsTailsAndReportsTrimming(t *testing.T) {
	t.Run("short transcripts are kept whole", func(t *testing.T) {
		shell, err := ShellOf(newShellSnapshotFixture(12, 2, 16), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if shell.Tail != ShellTailMessages || shell.TailTruncated {
			t.Fatalf("shell tail = %d, truncated %v, want %d/false", shell.Tail, shell.TailTruncated, ShellTailMessages)
		}
		for id, messages := range shell.Messages {
			if len(messages) != 2 {
				t.Fatalf("%s kept %d messages, want both", id, len(messages))
			}
		}
	})

	t.Run("a long transcript keeps the newest tail only", func(t *testing.T) {
		shell, err := ShellOf(newShellSnapshotFixture(2, 40, 32), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if shell.Tail != ShellTailMessages || shell.TailTruncated {
			t.Fatalf("tail = %d, truncated %v; the fixture fits %d at %d B",
				shell.Tail, shell.TailTruncated, ShellTailMessages, ShellSnapshotBytes)
		}
		messages := shell.Messages["s_00"]
		if len(messages) != ShellTailMessages {
			t.Fatalf("kept %d messages, want %d", len(messages), ShellTailMessages)
		}
		if want := "m_00_040"; messages[len(messages)-1].ID != want {
			t.Fatalf("the tail ends at %s, want the newest %s", messages[len(messages)-1].ID, want)
		}
		if want := "m_00_021"; messages[0].ID != want {
			t.Fatalf("the tail starts at %s, want %s", messages[0].ID, want)
		}
	})

	t.Run("the budget trims the tail and says so", func(t *testing.T) {
		source := newShellSnapshotFixture(12, 40, 400)
		shell, err := ShellOf(source, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		size, err := shell.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if size > ShellSnapshotBytes {
			t.Fatalf("shell = %d B, budget %d", size, ShellSnapshotBytes)
		}
		if !shell.TailTruncated || shell.Tail < 1 {
			t.Fatalf("tail = %d, truncated %v", shell.Tail, shell.TailTruncated)
		}
		for id, messages := range shell.Messages {
			if len(messages) != shell.Tail {
				t.Fatalf("%s kept %d, shell reports tail=%d", id, len(messages), shell.Tail)
			}
			if last := source.Messages[id][len(source.Messages[id])-1].ID; messages[len(messages)-1].ID != last {
				t.Fatalf("%s tail ends at %s, want %s", id, messages[len(messages)-1].ID, last)
			}
		}
		t.Logf("12×40×400 B shell: %d B raw, tail=%d", size, shell.Tail)
	})

	t.Run("lazy lists every domain the shell omits, in order", func(t *testing.T) {
		shell, err := ShellOf(newShellSnapshotFixture(1, 1, 8), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		for _, domain := range contracts.AllDomains {
			if domain != contracts.DomainSessions && domain != contracts.DomainSessionGroups && domain != contracts.DomainMessages {
				want++
			}
		}
		if len(shell.Lazy) != want {
			t.Fatalf("lazy lists %d domains, want %d", len(shell.Lazy), want)
		}
		for i, name := range shell.Lazy {
			if name == string(contracts.DomainSessions) || name == string(contracts.DomainSessionGroups) || name == string(contracts.DomainMessages) {
				t.Fatalf("lazy[%d] = %q, which the shell already carries", i, name)
			}
			if !KnownDomain(contracts.Domain(name)) {
				t.Fatalf("lazy[%d] = %q is not a domain", i, name)
			}
		}
		position := 0
		for _, domain := range contracts.AllDomains {
			if position < len(shell.Lazy) && shell.Lazy[position] == string(domain) {
				position++
			}
		}
		if position != len(shell.Lazy) {
			t.Fatalf("lazy is not a subsequence of AllDomains: %v", shell.Lazy)
		}
	})

	t.Run("a shell that cannot fit even without tails is refused", func(t *testing.T) {
		source := newShellSnapshotFixture(12, 0, 0)
		for index := range source.Sessions {
			source.Sessions[index].Goal = &contracts.SessionGoal{ID: fmt.Sprintf("g_%02d", index), Objective: strings.Repeat("目标正文 ", 400)}
		}
		if _, err := ShellOf(source, 0, 0); !errors.Is(err, ErrShellOverBudget) {
			t.Fatalf("over-budget shell error = %v", err)
		}
	})
}

func TestMessagePageOfWalksTheTranscript(t *testing.T) {
	messages := make([]contracts.Message, 50)
	for index := range messages {
		messages[index] = contracts.Message{ID: fmt.Sprintf("m_%03d", index+1)}
	}
	first, err := MessagePageOf(messages, "", 20, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Messages) != 20 || !first.HasMore || first.Total != 50 {
		t.Fatalf("first page = %d messages, hasMore %v, total %d", len(first.Messages), first.HasMore, first.Total)
	}
	if first.Messages[0].ID != "m_001" || first.NextAfter != "m_020" {
		t.Fatalf("first page starts at %s, next %s", first.Messages[0].ID, first.NextAfter)
	}
	second, err := MessagePageOf(messages, first.NextAfter, 20, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second.Messages[0].ID != "m_021" {
		t.Fatalf("the anchor is inclusive: second page starts at %s", second.Messages[0].ID)
	}
	last, err := MessagePageOf(messages, "m_040", 20, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if last.HasMore || len(last.Messages) != 10 || last.NextAfter != "m_050" {
		t.Fatalf("last page = %d messages, hasMore %v, next %s", len(last.Messages), last.HasMore, last.NextAfter)
	}

	if _, err := MessagePageOf(messages, "m_999", 20, "", 0, 0); !errors.Is(err, ErrMessageAnchor) {
		t.Fatalf("an unknown anchor error = %v", err)
	}
	tiny, err := MessagePageOf(messages, "", 0, "", 0, 0)
	if err != nil || len(tiny.Messages) != 1 {
		t.Fatalf("limit 0 page = %d messages, %v", len(tiny.Messages), err)
	}
	huge, err := MessagePageOf(messages, "", MessagePageLimit+50, "", 0, 0)
	if err != nil || len(huge.Messages) != 50 || huge.HasMore {
		t.Fatalf("over-limit page = %d messages, hasMore %v, %v", len(huge.Messages), huge.HasMore, err)
	}
	if _, err := MessagePageOf(nil, "", 10, "", 0, 0); err != nil {
		t.Fatalf("an empty transcript errored: %v", err)
	}
}

func TestMessagePageOfCutsAtTheByteBudget(t *testing.T) {
	small := make([]contracts.Message, 400)
	for index := range small {
		small[index] = contracts.Message{ID: fmt.Sprintf("m_%03d", index+1), Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: strings.Repeat("x", 900)}}}
	}
	page, err := MessagePageOf(small, "", MessagePageLimit, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > MessagePageBytes {
		t.Fatalf("page = %d B, budget %d", len(encoded), MessagePageBytes)
	}
	if !page.HasMore || len(page.Messages) >= MessagePageLimit {
		t.Fatalf("byte budget did not cut the page: %d messages, hasMore %v", len(page.Messages), page.HasMore)
	}
	t.Logf("byte-cut page: %d messages, %d B raw", len(page.Messages), len(encoded))

	monster := []contracts.Message{
		{ID: "m_001", Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: strings.Repeat("y", MessagePageBytes)}}},
		{ID: "m_002"},
	}
	blocked, err := MessagePageOf(monster, "", 1, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocked.Messages) != 1 || blocked.Messages[0].ID != "m_001" {
		t.Fatalf("an oversized message was dropped instead of served: %+v", blocked.Messages)
	}
	if !blocked.HasMore || blocked.NextAfter != "m_001" {
		t.Fatalf("paging past an oversized message = hasMore %v, next %q", blocked.HasMore, blocked.NextAfter)
	}
}

func TestMessagePageOfRespectsFinalJSONBudget(t *testing.T) {
	const textBytes = 64<<10 - 385
	sessionID := "session-" + strings.Repeat("x", 26)
	messages := make([]contracts.Message, 3)
	for i := range messages {
		messages[i] = contracts.Message{
			ID:        fmt.Sprintf("message-%02d", i),
			SessionID: sessionID,
			Role:      "assistant",
			Blocks:    []contracts.Block{{ID: "block", Kind: "text", Text: strings.Repeat("x", textBytes)}},
		}
	}

	page, err := MessagePageOf(messages, "", 3, sessionID, 1234567890, 1234567890)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if err := json.NewEncoder(recorder).Encode(page); err != nil {
		t.Fatal(err)
	}
	if recorder.Body.Len() > MessagePageBytes {
		t.Fatalf("encoded page = %d bytes, over %d", recorder.Body.Len(), MessagePageBytes)
	}
	t.Logf("encoded page: %d B, messages=%d", recorder.Body.Len(), len(page.Messages))
	if len(page.Messages) == 0 || len(page.Messages) >= len(messages) || !page.HasMore {
		t.Fatalf("page did not trim at the final boundary: %d messages, hasMore %v", len(page.Messages), page.HasMore)
	}
}

func TestMessagePageCountsEscapedAnchorAndFinalNewline(t *testing.T) {
	list := newShellSnapshotFixture(1, 3, 16).Messages["s_00"]
	list[1].ID = strings.Repeat("界\n<&\"", 24)
	list[2].ID = list[1].ID + "z"
	want := MessagePage{
		SessionID: "s_00", Revision: 9, Sequence: 4, Total: len(list),
		Messages: list[:2], NextAfter: list[1].ID, HasMore: true,
	}
	body, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	list[1].Blocks[0].Text += strings.Repeat("x", MessagePageBytes-len(body)-1)
	for _, n := range []int{2, 1} {
		page, err := MessagePageOf(list, "", 3, "s_00", 9, 4)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Messages) != n || page.NextAfter != list[n-1].ID || !page.HasMore {
			t.Fatalf("got %d messages and anchor %q, want %d messages", len(page.Messages), page.NextAfter, n)
		}
		list[1].Blocks[0].Text += "x"
	}
}
