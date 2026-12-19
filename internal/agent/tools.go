package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"gcode/internal/model"
)

func CoreTools() []Tool {
	return coreTools(shellTool{shell: DefaultShell()})
}

func coreTools(shell shellTool) []Tool {
	reader := readTool{}
	if shell.owner != nil {
		reader.openOutput = shell.owner.openOutput
	}
	return []Tool{reader, writeTool{}, editTool{}, shell, webFetchTool{}}
}

func toolDefinition(name, description string, properties map[string]any, required ...string) model.Tool {
	return model.Tool{Name: name, Description: description, Parameters: objectSchema(properties, required...)}
}

func objectSchema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func decodeToolInput(raw json.RawMessage, target any) error {
	data := bytes.TrimSpace(raw)
	if len(data) == 0 || data[0] != '{' {
		return errors.New("tool arguments must be an object")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after tool arguments")
	}
	return nil
}
