package host

import (
	"cmp"
	"html"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
	sessions "gcode/internal/session"
)

func prepareListings(req *model.Request, prompt *sessions.Prompt, skills *turnSkills, search *mcp.SearchTool, goal, today string) model.Listings {
	if slices.ContainsFunc(req.Tools, func(d model.Tool) bool { return d.Name == "skill" }) {
		skills.update(req)
		prompt.Skills = skills.pinned
	}
	prompt.Apply(req, goal)
	if prompt.Frozen.System == "" {
		prompt.Frozen = sessions.StoredPrompt(*req)
	}
	entries := currentListings(req, skills.lines, prompt.Delegates, search)
	baseline := pinnedListings(prompt.PinnedSkills())
	if date := prompt.SessionDate(); date != "" {
		baseline = append(baseline, model.Listing{Kind: model.DateList, Name: "date", Line: date})
		entries = append(entries, model.Listing{Kind: model.DateList, Name: "date", Line: today})
	}
	return listingDelta(req.History, baseline, entries, prompt)
}

func instructionLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func instructionChanges(history []model.Message, prompt *sessions.Prompt, scope string) []model.InstructionEdit {
	initial, _ := prompt.InstructionText(scope, true)
	current, _ := prompt.InstructionText(scope, false)
	previous := instructionLines(initial)
	for _, msg := range history {
		for _, entry := range msg.Listings {
			if entry.Kind != model.InstructionList || entry.Name != scope {
				continue
			}
			var next []string
			pos := 0
			for _, edit := range entry.Edits {
				end := edit.Start + len(edit.Removed)
				if edit.Start < pos || end > len(previous) || !slices.Equal(previous[edit.Start:end], edit.Removed) {
					return instructionDiff(instructionLines(initial), instructionLines(current))
				}
				next = append(next, previous[pos:edit.Start]...)
				next = append(next, edit.Added...)
				pos = end
			}
			previous = append(next, previous[pos:]...)
		}
	}
	return instructionDiff(previous, instructionLines(current))
}

func instructionDiff(old, current []string) []model.InstructionEdit {
	start := 0
	for start < len(old) && start < len(current) && old[start] == current[start] {
		start++
	}
	old, current = old[start:], current[start:]
	for len(old) > 0 && len(current) > 0 && old[len(old)-1] == current[len(current)-1] {
		old, current = old[:len(old)-1], current[:len(current)-1]
	}
	if len(old) == 0 && len(current) == 0 {
		return nil
	}
	var edits []model.InstructionEdit
	// Bound the cost of matching highly repetitive files near the resource size limit.
	matcher := difflib.NewMatcherWithJunk(old, current, len(current) > 4096, nil)
	for _, op := range matcher.GetOpCodes() {
		if op.Tag == 'e' {
			continue
		}
		edits = append(edits, model.InstructionEdit{Start: start + op.I1, Removed: slices.Clone(old[op.I1:op.I2]), Added: slices.Clone(current[op.J1:op.J2])})
	}
	return edits
}

func pinnedListings(pinned string) model.Listings {
	var entries model.Listings
	for line := range strings.SplitSeq(pinned, "\n") {
		if line != "" {
			entries = append(entries, skillEntry(line))
		}
	}
	return entries
}

func skillEntry(line string) model.Listing {
	name, _, _ := strings.Cut(strings.TrimPrefix(line, "<name>"), "</name>")
	return model.Listing{Kind: model.SkillList, Name: html.UnescapeString(name), Line: line}
}

func currentListings(req *model.Request, skills []string, profiles []contracts.SubagentProfile, search *mcp.SearchTool) model.Listings {
	var current model.Listings
	for _, tool := range req.Tools {
		switch tool.Name {
		case "skill":
			for _, line := range skills {
				current = append(current, skillEntry(line))
			}
		case "subagent":
			for _, profile := range profiles {
				text := profile.ID + ": " + strings.Join(strings.Fields(profile.Description), " ")
				current = append(current, model.Listing{Kind: model.AgentList, Name: profile.ID, Line: html.EscapeString(text)})
			}
		case "tool_search":
			if search != nil {
				current = append(current, search.Listings()...)
			}
		}
	}
	return current
}

// Rebuild only from what the model can still see, including a retained tail
// after compaction. Never rewrite listings on earlier messages.
func listingDelta(history []model.Message, baseline, entries model.Listings, prompt *sessions.Prompt) model.Listings {
	type key struct{ kind, name string }
	prior := make(map[key]string)
	for _, item := range baseline {
		prior[key{item.Kind, item.Name}] = item.Line
	}
	for _, msg := range history {
		for _, item := range msg.Listings {
			if item.Kind == model.InstructionList {
				continue
			}
			k := key{item.Kind, item.Name}
			if item.Line == "" {
				delete(prior, k)
			} else {
				prior[k] = item.Line
			}
		}
	}
	var delta model.Listings
	if prompt != nil && (prompt.Child == nil || !prompt.Child.SkipProjectInstructions) {
		for _, scope := range []string{"global", "project"} {
			if edits := instructionChanges(history, prompt, scope); len(edits) > 0 {
				delta = append(delta, model.Listing{Kind: model.InstructionList, Name: scope, Edits: edits})
			}
		}
	}
	for _, item := range entries {
		k := key{item.Kind, item.Name}
		if prior[k] != item.Line {
			delta = append(delta, item)
		}
		delete(prior, k)
	}
	for k := range prior {
		delta = append(delta, model.Listing{Kind: k.kind, Name: k.name})
	}
	slices.SortFunc(delta, func(a, b model.Listing) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	return delta
}

func withListings(history []model.Message, delta model.Listings) []model.Message {
	if len(history) == 0 || len(delta) == 0 {
		return history
	}
	out := slices.Clone(history)
	last := &out[len(out)-1]
	last.Listings = slices.Concat(last.Listings, delta)
	return out
}

func (t *turn) attachListings(req *model.Request, delta model.Listings) {
	if len(delta) == 0 || len(req.History) == 0 {
		return
	}
	e, id := t.live.core, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	transcript := e.journal.Transcripts[id]
	if transcript == nil || e.runs[id] != t.live.run {
		return
	}
	transcript.Context = withListings(transcript.Context, delta)
	if !req.History[len(req.History)-1].Summary {
		transcript.History = withListings(transcript.History, delta)
	}
	if n := len(transcript.Context); n > 0 && transcript.Context[n-1].UserInput {
		t.live.run.SideChat.ReplaceInput(transcript.Context[n-1])
	}
	e.journal.MarkDirty(id)
	req.History = withListings(req.History, delta)
}

func listingMessages(history []model.Message) []model.Message {
	var out []model.Message
	start := 0
	for i, msg := range history {
		if len(msg.Listings) == 0 {
			continue
		}
		out = append(out, history[start:i]...)
		notice := agent.ReminderMessage(msg.Listings.Text())
		msg.Listings = nil
		if msg.Role == "user" && !msg.Summary {
			out = append(out, notice, msg)
		} else {
			out = append(out, msg, notice)
		}
		start = i + 1
	}
	if start == 0 {
		return history
	}
	return append(out, history[start:]...)
}
