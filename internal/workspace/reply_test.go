package workspace

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestReplySummaryMatchesFileDiff(t *testing.T) {
	long := strings.Repeat("同一行\n", 10000)
	for _, tc := range []struct {
		name, status, before, after string
		added, deleted              int
	}{
		{"empty file", "added", "", "", 0, 0},
		{"empty lines", "added", "", "\n\n", 2, 0},
		{"no final LF", "deleted", "x\ny", "", 0, 2},
		{"only final LF", "modified", "x", "x\n", 0, 0},
		{"CR is content", "modified", "x\r\ny\n", "x\ny\n", 1, 1},
		{"extra blank line", "modified", "a\n", "a\n\n", 1, 0},
		{"blank last line", "modified", "\n", "a\n\n", 1, 0},
		{"partial first line", "modified", "ab\ncd", "abc\ncd", 1, 1},
		{"partial last line", "modified", "a\nbc", "a\nabc", 1, 1},
		{"overlapping repeats", "modified", "a\na\nb\na\na", "a\na\na", 0, 2},
		{"shared middle", "modified", "a\nm\nb", "b\nm\na", 3, 3},
		{"insert before unterminated line", "modified", "last", "first\nlast\n", 1, 0},
		{"long common ends", "modified", long + "old\n" + long, long + "new\nmore\n" + long, 2, 1},
		{"long line", "modified", long + "a" + strings.Repeat("x", 4096), long + "b" + strings.Repeat("x", 4096), 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reply ReplyChanges
			reply.Record([]contracts.Change{{Path: "a", Status: tc.status, OldContent: tc.before, NewContent: tc.after}})
			added, deleted, _ := fileDiff(reply["a"])
			if added != tc.added || deleted != tc.deleted {
				t.Fatalf("full diff = +%d -%d, want +%d -%d", added, deleted, tc.added, tc.deleted)
			}
			want := contracts.ReplyFileChange{Path: "a", Status: tc.status, HasDiff: true, Before: tc.before, After: tc.after, Additions: added, Deletions: deleted}
			if got := reply.Summary(); len(got) != 1 || got[0] != want {
				t.Fatalf("summary disagrees with full diff (+%d -%d)", added, deleted)
			}
		})
	}
}

func TestReplyLineCountsMatchFullDiff(t *testing.T) {
	// Cover every placement of line breaks and repeated lines up to six bytes.
	texts := []string{""}
	for i := 0; len(texts[i]) < 6; i++ {
		texts = append(texts, texts[i]+"a", texts[i]+"\n")
	}
	for _, before := range texts {
		for _, after := range texts {
			added, deleted := replyLineCounts(before, after)
			wantAdded, wantDeleted, _ := lineDiff(before, after)
			if added != wantAdded || deleted != wantDeleted {
				t.Fatalf("%q -> %q: summary +%d -%d, full diff +%d -%d", before, after, added, deleted, wantAdded, wantDeleted)
			}
		}
	}
}
