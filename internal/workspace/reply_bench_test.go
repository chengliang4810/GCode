package workspace

import (
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkReplyStats(b *testing.B) {
	for _, n := range []int{10, 10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var reply ReplyChanges
			reply.Record([]contracts.Change{{ID: "a", Path: "a", Status: "added", NewContent: strings.Repeat("row1234\n", n)}})
			b.ReportAllocs()
			for b.Loop() {
				if s := reply.Summary(); len(s) != 1 || s[0].Additions != n {
					b.Fatal("bad summary")
				}
			}
		})
		b.Run(fmt.Sprintf("modify/%d", n), func(b *testing.B) {
			const row = "row1234\n"
			before := strings.Repeat(row, n)
			mid := n / 2 * len(row)
			after := before[:mid] + "row4321\n" + before[mid+len(row):]
			var reply ReplyChanges
			reply.Record([]contracts.Change{{ID: "a", Path: "a", Status: "modified", OldContent: before, NewContent: after}})
			b.ReportAllocs()
			for b.Loop() {
				if s := reply.Summary(); len(s) != 1 || s[0].Additions != 1 || s[0].Deletions != 1 {
					b.Fatal("bad summary")
				}
			}
		})
	}
}
