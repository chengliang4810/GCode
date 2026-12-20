package mobilegate

import (
	"fmt"
	"time"

	"gcode/internal/contracts"
)

func Conversation(count int) contracts.Snapshot {
	state := contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "gate", Title: "Frame gate", ModelID: "gate-model", UpdatedAt: time.Now(),
	}}}
	messages := make([]contracts.Message, 0, count)
	for i := range count {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		messages = append(messages, contracts.Message{
			ID:        fmt.Sprintf("gate-%d", i),
			SessionID: "gate",
			Role:      role,
			CreatedAt: time.Now(),
			Blocks: []contracts.Block{{
				ID:   fmt.Sprintf("gate-%d-text", i),
				Kind: "text",
				Text: "A reply of the length a phone shows while a turn streams.",
			}},
		})
	}
	state.Messages = map[string][]contracts.Message{"gate": messages}
	return state
}
