package session

import (
	"slices"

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
	t.History = append(t.History, message)
	t.Context = append(t.Context, message)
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
	}
	return messages
}

func FinalReply(history []model.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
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
