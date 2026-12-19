package engine

import (
	"context"
	"encoding/json"

	"gcode/internal/model"
)

type sessionTool struct {
	definition model.Tool
	execute    func(context.Context, json.RawMessage) (model.ToolOutput, error)
}

func (t sessionTool) Definition() model.Tool { return t.definition }
func (t sessionTool) Concurrent() bool       { return false }
func (t sessionTool) Execute(
	ctx context.Context,
	_ string,
	args json.RawMessage,
) (model.ToolOutput, error) {
	return t.execute(ctx, args)
}
