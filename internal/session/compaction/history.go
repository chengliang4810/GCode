package compaction

import (
	"encoding/json"
	"html"
	"maps"
	"slices"
	"strings"

	"gcode/internal/model"
	"gcode/internal/session/progress"
)

type segment struct {
	previous bool
	prefix   []model.Message
	partial  bool
	result   []model.Message
}

func boundary(h []model.Message, at int) bool {
	return at == len(h) || (h[at].Role != "tool" && !h[at].Summary && !progress.IsSnapshot(h[at]) && (at == 0 || len(h[at-1].Calls) == 0))
}

func user(m model.Message) bool {
	return m.UserInput || (m.Role == "user" && !m.Summary && !progress.IsSnapshot(m) && !strings.HasPrefix(m.Text, "<system-reminder>"))
}

func prepare(h []model.Message, keep int) (segment, bool) {
	var s segment
	start := 0
	if len(h) > 0 && h[0].Summary {
		s.previous = true
		start++
	}
	for start < len(h) && progress.IsSnapshot(h[start]) {
		start++
	}
	if len(h)-start < 2 {
		return s, false
	}

	cut, tokens := len(h), 0
	for i := len(h) - 1; i >= start; i-- {
		tokens += h[i].EstimatedTokens()
		if boundary(h, i) {
			cut = i
		}
		if tokens >= keep {
			break
		}
	}
	if cut <= start {
		// Short conversations may be compacted explicitly or rejected by the provider before reaching the estimate.
		cut = len(h)
		for i := len(h) - 1; i > start; i-- {
			if user(h[i]) && boundary(h, i) {
				cut = i
				break
			}
		}
		if cut == len(h) {
			for i := start + (len(h)-start)/2; i < len(h); i++ {
				if boundary(h, i) {
					cut = i
					break
				}
			}
		}
	}
	last := slices.IndexFunc(h[cut:], func(m model.Message) bool { return m.UserInput })
	pinned := -1
	if last < 0 {
		for i := cut - 1; i >= start; i-- {
			if h[i].UserInput {
				pinned = i
				break
			}
		}
	}
	if cut-start == 1 && pinned == start {
		if cut == len(h) {
			return s, false
		}
		for cut++; cut < len(h) && !boundary(h, cut); cut++ {
		}
	}
	if cut <= start || (cut-start == 1 && pinned == start) {
		return s, false
	}
	s.prefix = h[:cut:cut]
	s.partial = cut < len(h) && !user(h[cut])

	summary := model.Message{Role: "user", Summary: true}
	rebase := map[string]bool{}
	for i, m := range h[:cut] {
		if i != pinned {
			summary.InputIDs = append(summary.InputIDs, m.InputIDs...)
			for _, item := range m.Listings {
				if item.Kind == model.InstructionList {
					rebase[item.Name] = true
				}
			}
		}
	}
	collectFiles(&summary, h[:cut])
	s.result = []model.Message{summary}
	if pinned >= 0 {
		s.result = append(s.result, h[pinned])
	}
	if _, current := progress.Snapshot(h[cut:]); !current {
		if previous, ok := progress.Snapshot(h[:cut]); ok {
			s.result = append(s.result, previous)
		}
	}
	s.result = append(s.result, h[cut:]...)
	s.result = retainReferencedImages(h, model.CloneMessages(s.result))
	for i := range s.result {
		s.result[i].ContextUsage = nil
		// A retained patch cannot stand alone if an earlier edit was archived.
		// The next request will diff this scope against its frozen text.
		s.result[i].Listings = slices.DeleteFunc(s.result[i].Listings, func(item model.Listing) bool {
			return item.Kind == model.InstructionList && rebase[item.Name]
		})
	}
	return s, true
}

func collectFiles(summary *model.Message, history []model.Message) {
	read, modified := map[string]bool{}, map[string]bool{}
	calls := map[string]model.Call{}
	for _, m := range history {
		for _, file := range m.ReadFiles {
			read[file] = true
		}
		for _, file := range m.ModifiedFiles {
			modified[file] = true
		}
		for _, c := range m.Calls {
			if c.Name == "read" || c.Name == "edit" || c.Name == "write" {
				calls[c.ID] = c
			}
		}
		if m.Role != "tool" {
			continue
		}
		c, ok := calls[m.CallID]
		delete(calls, m.CallID)
		if !ok || m.IsError {
			continue
		}
		var args struct{ Path string }
		if json.Unmarshal([]byte(c.Arguments), &args) != nil || args.Path == "" {
			continue
		}
		if c.Name == "read" {
			read[args.Path] = true
		} else {
			modified[args.Path] = true
		}
	}
	for file := range modified {
		delete(read, file)
	}
	summary.ReadFiles = slices.Sorted(maps.Keys(read))
	summary.ModifiedFiles = slices.Sorted(maps.Keys(modified))
	summary.Text = fileList("read-files", summary.ReadFiles) + fileList("modified-files", summary.ModifiedFiles)
}

func fileList(tag string, files []string) string {
	if len(files) == 0 {
		return ""
	}
	return "\n\n<" + tag + ">\n" + html.EscapeString(strings.Join(files, "\n")) + "\n</" + tag + ">"
}
