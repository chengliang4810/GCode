package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/session/progress"
)

// Todo lists are a typed display projection of successful builtin calls.
// Keep the tool record as the source of truth, including after reopening a
// conversation; neither clients nor storage need another copy of task state.
func projectMessageTodos(message contracts.Message) contracts.Message {
	if blocks := projectedTodoBlocks(message.Blocks); blocks != nil {
		message.Blocks = blocks
	}
	return message
}

// A nil result leaves the original message untouched.
func projectedTodoBlocks(source []contracts.Block) []contracts.Block {
	var blocks []contracts.Block
	for i := range source {
		if blocks != nil {
			blocks = append(blocks, source[i])
		}
		tool := source[i].Tool
		if tool == nil || tool.Name != "update_plan" || tool.Status != "completed" || tool.IsError {
			continue
		}
		update, err := progress.Parse(json.RawMessage(tool.Args))
		if err != nil {
			continue
		}
		if blocks == nil {
			blocks = make([]contracts.Block, i+1, len(source)+1)
			copy(blocks, source[:i+1])
		}
		block := &blocks[len(blocks)-1]
		copyTool := *tool
		copyTool.Kind = contracts.ToolTodo
		copyTool.Summary = todoProgress(update)
		list := contracts.Block{ID: block.ID + ":todos", Kind: "todos", Todos: make([]contracts.Todo, len(update.Plan))}
		for j, item := range update.Plan {
			list.Todos[j] = contracts.Todo{
				ID: fmt.Sprintf("%s:%d", list.ID, j), Text: strings.TrimSpace(item.Text), Status: string(item.Status),
			}

		}
		block.Tool, block.Todos = &copyTool, list.Todos
		blocks = append(blocks, list)
	}
	return blocks
}

func todoProgress(update progress.Update) string {
	done := 0
	for _, item := range update.Plan {
		if item.Status == "completed" {
			done++
		}
	}
	return fmt.Sprintf("%d/%d", done, len(update.Plan))
}

// All snapshot paths (initial, reconnect and slow-subscriber recovery) share
// the same projection used by incremental message events.
