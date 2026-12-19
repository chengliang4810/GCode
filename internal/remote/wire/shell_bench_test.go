package wire

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkShellOf(b *testing.B) {
	for _, name := range []string{"ordinary", "large-tool"} {
		b.Run(name, func(b *testing.B) {
			source := newShellSnapshotFixture(2, 40, 16)
			if name == "large-tool" {
				source.Messages["s_00"][39].Blocks[0] = contracts.Block{
					Kind: "tool", Tool: &contracts.ToolCall{Output: strings.Repeat("x", 2<<20)},
				}
			}
			for b.Loop() {
				if _, err := ShellOf(source, ShellTailMessages, 1); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkMessagePageOf(b *testing.B) {
	for _, name := range []string{"ordinary", "large-next"} {
		b.Run(name, func(b *testing.B) {
			list := newShellSnapshotFixture(1, 250, 900).Messages["s_00"]
			if name == "large-next" {
				list[1].Blocks[0].Text = strings.Repeat("x", 2<<20)
			}
			for b.Loop() {
				if _, err := MessagePageOf(list, "", MessagePageLimit, "s_00", 1, 1); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
