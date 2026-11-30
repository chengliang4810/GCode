package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"gcode/internal/model"
)

const summaryHistoryBytes = 256 << 10

// Small summaries reuse the original request prefix. For a very large
// history, build one bounded source across the full interval before the
// transport can retry the request. Opaque provider state stays in history.
func compactionSummaryMaterial(history []model.Message, limit int) ([]model.Message, error) {
	size := 0
	for _, msg := range history {
		encoded, err := json.Marshal(model.Message{
			Role: msg.Role, Text: msg.Text, Reasoning: msg.Reasoning, Calls: msg.Calls,
			CallID: msg.CallID, Images: msg.Images, Continuation: msg.Continuation, IsError: msg.IsError,
		})
		if err != nil {
			return nil, err
		}
		size += len(encoded) + 1
		if size > limit {
			return []model.Message{{Role: "user", Text: compactionSummaryTranscript(history, limit)}}, nil
		}
	}
	return model.CloneMessages(history), nil
}

type summaryEntry struct {
	index int
	label string
	text  string
}

func compactionSummaryTranscript(history []model.Message, limit int) string {
	const header = "Excerpted conversation history. Entries are in chronological order. Gaps mean omitted detail; the host retains the complete transcript.\n"
	var requirements, outcomes, work []summaryEntry
	calls := make(map[string]model.Call)
	for i, msg := range history {
		for _, call := range msg.Calls {
			calls[call.ID] = call
		}
		entry := summaryEntry{index: i, label: msg.Role, text: msg.Text}
		if len(msg.Images) > 0 {
			entry.text += fmt.Sprintf("\n[%d historical image attachments]", len(msg.Images))
		}
		switch {
		case msg.UserInput:
			entry.label = "user request"
			requirements = append(requirements, entry)
		case msg.Summary:
			entry.label = "prior summary"
			requirements = append(requirements, entry)
		case msg.Role == "tool":
			if call, ok := calls[msg.CallID]; ok {
				delete(calls, msg.CallID)
				entry.label += " " + summaryExcerpt(call.Name, 64)
				entry.text = "Arguments: " + summaryExcerpt(call.Arguments, 160) + "\nResult: " + entry.text
			}
			if msg.IsError {
				entry.label += " (failed)"
				outcomes = append(outcomes, entry)
			} else {
				work = append(work, entry)
			}
		case msg.Role == "assistant" && entry.text != "":
			outcomes = append(outcomes, entry)
		case entry.text != "":
			work = append(work, entry)
		}
	}

	// Give user decisions and reported outcomes their own space. A long run
	// of tool output cannot crowd them out, and samples span the transcript.
	lines := make([]string, len(history))
	budget := limit - len(header) - 4
	writeSummaryEntries(lines, requirements, 64, budget/4)
	writeSummaryEntries(lines, outcomes, 96, budget/4)
	writeSummaryEntries(lines, work, 384, budget-budget/2)
	return header + strings.Join(lines, "")
}

func writeSummaryEntries(lines []string, entries []summaryEntry, limit, budget int) {
	count := min(len(entries), limit, max(1, budget/256))
	for i := range count {
		entry := entries[i*(len(entries)-1)/max(1, count-1)]
		prefix := fmt.Sprintf("\n[%d] %s: ", entry.index+1, entry.label)
		allowance := min(4096, budget/count)
		for size := allowance - len(prefix); size > 0; size /= 2 {
			line := prefix + summaryExcerpt(entry.text, size)
			encoded, _ := json.Marshal(line)
			if len(encoded)-2 <= allowance { // exclude the string's outer quotes
				lines[entry.index] = line
				break
			}
		}
	}
}

func summaryExcerpt(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	const gap = "\n[excerpt omitted]\n"
	half := max(0, limit-len(gap)) / 2
	head, tail := half, len(text)-half
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + gap + text[tail:]
}
