package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"gcode/internal/model"
)

type resourceInput struct {
	Server string
	Cursor string
	URI    string
}

func resourceTools(clients []*Client) []Tool {
	var tools []Tool
	for _, item := range []struct{ name, description string }{
		{"list_mcp_resources", "List MCP resources, optionally by server."},
		{"list_mcp_resource_templates", "List MCP resource URI templates, optionally by server."},
		{"read_mcp_resource", "Read an MCP resource by server and URI."},
	} {
		properties := map[string]any{"server": map[string]any{"type": "string"}}
		parameters := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if item.name == "read_mcp_resource" {
			properties["uri"] = map[string]any{"type": "string"}
			parameters["required"] = []string{"server", "uri"}
		} else {
			properties["cursor"] = map[string]any{"type": "string"}
		}
		def := model.Tool{Name: item.name, Description: item.description, Parameters: parameters}
		tools = append(tools, localTool{def, func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			var input resourceInput
			if err := json.Unmarshal(raw, &input); err != nil {
				return model.ToolOutput{}, err
			}
			return resourceCall(ctx, clients, item.name, input)
		}})
	}
	return tools
}

func resourceCall(ctx context.Context, clients []*Client, tool string, input resourceInput) (model.ToolOutput, error) {
	if input.Cursor != "" && input.Server == "" {
		return model.ToolOutput{}, errors.New("a resource cursor requires a server")
	}
	if tool == "read_mcp_resource" && (input.Server == "" || input.URI == "") {
		return model.ToolOutput{}, errors.New("server and uri are required")
	}
	method, key := "resources/list", "resources"
	if tool == "list_mcp_resource_templates" {
		method, key = "resources/templates/list", "resourceTemplates"
	}
	result := map[string]any{}
	entries := []map[string]any{}
	for _, client := range clients {
		if input.Server != "" && input.Server != client.config.Name {
			continue
		}
		if tool == "read_mcp_resource" {
			return client.readResource(ctx, input.URI)
		}
		cursor := input.Cursor
		seen := map[string]bool{}
		for {
			if seen[cursor] || len(seen) >= 100 {
				return model.ToolOutput{}, errors.New("invalid MCP resource pagination")
			}
			seen[cursor] = true
			params := map[string]string{}
			if cursor != "" {
				params["cursor"] = cursor
			}
			var page map[string]json.RawMessage
			if err := client.call(ctx, method, params, &page); err != nil {
				return model.ToolOutput{}, err
			}
			var items []map[string]any
			if err := json.Unmarshal(client.sanitizeJSON(page[key]), &items); err != nil {
				return model.ToolOutput{}, errors.New("invalid MCP resource list")
			}
			for _, item := range items {
				if item == nil {
					return model.ToolOutput{}, errors.New("invalid MCP resource")
				}
				item["server"] = client.config.Name
				entries = append(entries, item)
			}
			cursor = ""
			if next := page["nextCursor"]; len(next) > 0 {
				if err := json.Unmarshal(next, &cursor); err != nil {
					return model.ToolOutput{}, errors.New("invalid MCP resource cursor")
				}
			}
			if input.Server != "" {
				result["server"] = input.Server
				if cursor != "" {
					result["nextCursor"] = client.scrub(cursor)
				}
				break
			}
			if cursor == "" {
				break
			}
		}
	}
	if input.Server != "" && result["server"] == nil {
		return model.ToolOutput{}, errors.New("MCP resource server not found")
	}
	result[key] = entries
	data, err := json.Marshal(result)
	return model.ToolOutput{Text: string(data), Data: result}, err
}

func (c *Client) readResource(ctx context.Context, uri string) (model.ToolOutput, error) {
	contents, err := c.ReadResource(ctx, uri)
	if err != nil {
		return model.ToolOutput{}, err
	}
	output := model.ToolOutput{Data: map[string]any{"server": c.config.Name, "uri": c.scrub(uri)}}
	var text strings.Builder
	for _, part := range contents {
		if part.Text != "" {
			text.WriteString(part.Text)
			text.WriteByte('\n')
		}
		if part.Blob == "" {
			continue
		}
		if strings.HasPrefix(part.MIMEType, "image/") {
			image, err := contentImage(map[string]any{"data": part.Blob, "mimeType": part.MIMEType})
			if err != nil {
				return model.ToolOutput{}, err
			}
			output.Images = append(output.Images, image)
			continue
		}
		data, err := base64.StdEncoding.DecodeString(part.Blob)
		if err != nil {
			return model.ToolOutput{}, errors.New("invalid MCP resource data")
		}
		file, err := os.CreateTemp(c.config.ProcessEnv["TMPDIR"], "mcp-resource-*")
		if err != nil {
			return model.ToolOutput{}, err
		}
		_, writeErr := file.Write(data)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = os.Remove(file.Name())
			return model.ToolOutput{}, err
		}
		fmt.Fprintf(&text, "Saved %s to %s\n", part.MIMEType, file.Name())
	}
	output.Text = text.String()
	return output, nil
}
