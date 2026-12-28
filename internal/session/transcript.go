package session

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type Transcript struct {
	History []model.Message
	Context []model.Message
	Prompt  model.Prompt
}

type Transcripts map[string]*Transcript

func (t Transcripts) Checkpoint() Transcripts {
	before := make(Transcripts, len(t))
	for id, value := range t {
		saved := *value
		before[id] = &saved
	}
	return before
}

func (t Transcripts) Loaded(id string) bool { return t[id] != nil }

func (t *Transcript) Append(message model.Message) {
	message = browserHistoryMessage(t.History, message)
	t.History = append(t.History, message)
	t.Context = append(t.Context, message)
}

// The agent keeps its live tool results for the current run. Only the action
// and outcome belong in the journal, including the tail kept by compaction.
func browserHistoryMessage(history []model.Message, message model.Message) model.Message {
	if message.Role == "tool" {
		for i := len(history) - 1; i >= 0; i-- {
			for _, call := range history[i].Calls {
				if call.ID == message.CallID && contracts.ToolKindFor(call.Name) == contracts.ToolBrowser {
					text := "Browser action completed. Temporary page data omitted."
					if message.IsError {
						text = "Browser action failed. Temporary page data omitted."
					}
					return model.Message{Role: "tool", CallID: message.CallID, IsError: message.IsError, Text: text}
				}
			}
			if history[i].Role == "assistant" || history[i].Role == "user" {
				break
			}
		}
	}
	detached := false
	for i, call := range message.Calls {
		if contracts.ToolKindFor(call.Name) != contracts.ToolBrowser {
			continue
		}
		if !detached {
			message.Calls = slices.Clone(message.Calls)
			message.Continuation = nil
			detached = true
		}
		message.Calls[i].Arguments = "{}"
	}
	return message
}

func (t *Transcript) SetCompactedContext(messages []model.Message) {
	t.Context = model.CloneMessages(messages)
	for i, message := range t.Context {
		t.Context[i] = browserHistoryMessage(t.Context[:i], message)
	}
}

func (t *Transcript) ReplaceInput(input model.Message) {
	replace := func(messages []model.Message) []model.Message {
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].UserInput {
				messages = slices.Clone(messages)
				messages[i] = input
				break
			}
		}
		return messages
	}
	t.History = replace(t.History)
	t.Context = replace(t.Context)
}

func (t *Transcript) Reject(inputID string) {
	filter := func(messages []model.Message) []model.Message {
		i := slices.IndexFunc(messages, func(m model.Message) bool { return slices.Contains(m.InputIDs, inputID) })
		if i < 0 {
			return messages
		}
		return slices.Delete(slices.Clone(messages), i, i+1)
	}
	t.History = filter(t.History)
	t.Context = filter(t.Context)
}

func (t *Transcript) Prepend(message model.Message) {
	t.History = append([]model.Message{message}, t.History...)
	t.Context = append([]model.Message{message}, t.Context...)
}

func throughLatestHumanInput(messages []model.Message) []model.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].UserInput {
			return model.CloneMessages(messages[:i+1])
		}
	}
	return model.CloneMessages(messages)
}

func parentContext(messages []model.Message) []model.Message {
	messages = model.CloneMessages(messages)
	for i := range messages {
		messages[i].UserInput = false
		messages[i].InputIDs = nil
		messages[i].ReplyID = ""
	}
	return messages
}

func FinalReply(history []model.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		// A follow-up must never inherit the answer to the previous assignment.
		if history[i].Role == "user" {
			break
		}
		if history[i].Role == "assistant" && len(history[i].Calls) == 0 && history[i].Text != "" {
			return history[i].Text
		}
	}
	return ""
}

func (t Transcript) SideChatBoundary() Transcript {
	return Transcript{History: throughLatestHumanInput(t.History), Context: throughLatestHumanInput(t.Context)}
}

func (t Transcript) SideChat() ([]model.Message, []model.Message) {
	return parentContext(t.History), parentContext(t.Context)
}
