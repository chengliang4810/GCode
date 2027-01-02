package desktop

import (
	"slices"
	"strings"
	"testing"
)

func TestWrapThoughtAcrossStyles(t *testing.T) {
	bold := thoughtStyle{bold: true}
	code := thoughtStyle{code: true}
	pad := thoughtRun{text: "  "}
	prefix := strings.Repeat("甲", 93)
	runs := thoughtLine{
		{text: "  " + prefix, style: bold},
		{text: "🙂乙", style: code},
		{text: "\t\u3000next\r\n\n \xff end "},
	}
	var lines []thoughtLine
	wrapThought(runs, 2, &lines)
	want := []thoughtLine{
		{pad, {text: prefix, style: bold}, {text: "🙂", style: code}},
		{pad, {text: "乙 ", style: code}, {text: "next"}},
		{pad, {text: "� end"}},
	}
	if !slices.EqualFunc(lines, want, slices.Equal[thoughtLine]) {
		t.Fatalf("wrapped lines = %#v, want %#v", lines, want)
	}
}

func TestWrapThoughtKeepsStyledWordTogether(t *testing.T) {
	prefix := strings.Repeat("界", 90)
	runs := thoughtLine{
		{text: prefix + " pre"},
		{text: "fix", style: thoughtStyle{italic: true}},
	}
	var lines []thoughtLine
	wrapThought(runs, 0, &lines)
	if len(lines) != 2 || thoughtPlain(lines[0]) != prefix || thoughtPlain(lines[1]) != "prefix" ||
		len(lines[1]) != 3 || lines[1][2] != runs[1] {
		t.Fatalf("split a styled word at the style boundary: %#v", lines)
	}
}

func TestWrapThoughtAllocationsScaleWithLines(t *testing.T) {
	runs := thoughtLine{{text: strings.Repeat("中文连续文本换行", 512)}}
	var lines []thoughtLine
	allocs := testing.AllocsPerRun(5, func() {
		lines = nil
		wrapThought(runs, 0, &lines)
	})
	var restored strings.Builder
	for _, line := range lines {
		restored.WriteString(thoughtPlain(line))
	}
	if restored.String() != runs[0].text || len(lines) != 43 {
		t.Fatal("lost text or incorrect line breaks")
	}
	if allocs > float64(4*len(lines)) {
		t.Fatalf("wrapping %d lines needed %.0f allocations", len(lines), allocs)
	}
}
