package model

import (
	"fmt"
	"html"
	"slices"
	"strings"
)

const (
	InstructionList = "instruction_updates"
	SkillList       = "available_skills"
	AgentList       = "available_agents"
	ServerList      = "mcp_servers"
	DeferredList    = "deferred_tools"
	DateList        = "current_date"
)

// Start is the zero-based position in the version before this update.
type InstructionEdit struct {
	Start   int      `json:"start"`
	Removed []string `json:"removed,omitempty"`
	Added   []string `json:"added,omitempty"`
}

func diffRange(start, count int) string {
	if count > 0 {
		start++
	}
	if count == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}

func (item Listing) instructionDiff(b *strings.Builder) {
	scope := html.EscapeString(item.Name)
	b.WriteString("<" + scope + ">")
	offset := 0
	for _, edit := range item.Edits {
		fmt.Fprintf(b, "\n@@ -%s +%s @@", diffRange(edit.Start, len(edit.Removed)), diffRange(edit.Start+offset, len(edit.Added)))
		for _, line := range edit.Removed {
			b.WriteString("\n-" + html.EscapeString(line))
		}
		for _, line := range edit.Added {
			b.WriteString("\n+" + html.EscapeString(line))
		}
		offset += len(edit.Added) - len(edit.Removed)
	}
	b.WriteString("\n</" + scope + ">")
}

// Ordinary listings use escaped lines. Instruction updates store only changed lines.
type Listing struct {
	Edits []InstructionEdit `json:"edits,omitempty"`
	Kind  string            `json:"kind"`
	Name  string            `json:"name"`
	Line  string            `json:"line,omitempty"`
}
type Listings []Listing

func (items Listings) clone() Listings {
	out := slices.Clone(items)
	for i := range out {
		edits := slices.Clone(out[i].Edits)
		for j := range edits {
			edits[j].Added = slices.Clone(edits[j].Added)
			edits[j].Removed = slices.Clone(edits[j].Removed)
		}
		out[i].Edits = edits
	}
	return out
}

func (items Listings) Text() string {
	var b strings.Builder
	var tag string
	closeTag := func() {
		if tag != "" {
			b.WriteString("</" + tag + ">")
		}
	}
	for _, item := range items {
		if item.Kind != tag {
			closeTag()
			if tag != "" {
				b.WriteByte('\n')
			}
			tag = item.Kind
			b.WriteString("<" + tag + ">\n")
		}
		if item.Kind == InstructionList {
			item.instructionDiff(&b)
		} else if item.Line == "" {
			b.WriteString("Removed: " + html.EscapeString(item.Name))
		} else {
			b.WriteString(item.Line)
		}
		b.WriteByte('\n')
	}
	closeTag()
	return b.String()
}
