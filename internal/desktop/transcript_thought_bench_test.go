package desktop

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func BenchmarkWrapThought(b *testing.B) {
	var mixed thoughtLine
	for range 128 {
		mixed = append(mixed,
			thoughtRun{text: "检查 "},
			thoughtRun{text: "go test ", style: thoughtStyle{code: true}},
			thoughtRun{text: "输出 ", style: thoughtStyle{bold: true}},
			thoughtRun{text: "before continuing. "},
		)
	}
	for _, test := range []struct {
		name      string
		runs      thoughtLine
		separator string
	}{
		{"Chinese4096", thoughtLine{{text: strings.Repeat("中文连续文本换行", 512)}}, ""},
		{"MixedStyles", mixed, " "},
	} {
		b.Run(test.name, func(b *testing.B) {
			want := strings.TrimSpace(thoughtPlain(test.runs))
			var lines []thoughtLine
			b.ReportAllocs()
			for b.Loop() {
				lines = nil
				wrapThought(test.runs, 0, &lines)
			}
			var got strings.Builder
			for i, line := range lines {
				text := thoughtPlain(line)
				if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 96 {
					b.Fatalf("invalid line %d: %q", i, text)
				}
				if i > 0 {
					got.WriteString(test.separator)
				}
				got.WriteString(text)
			}
			if got.String() != want {
				b.Fatal("wrapping changed the paragraph")
			}
		})
	}
}
