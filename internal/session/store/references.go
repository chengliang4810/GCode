package store

import (
	"bytes"
	"encoding/json"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"maps"
	"path/filepath"
	"slices"
)

type Cleanup struct {
	RootID      string            `json:"rootId"`
	Workspace   string            `json:"workspace,omitempty"`
	Record      string            `json:"record"`
	Attachments map[string]string `json:"attachments,omitempty"`
	Outputs     []string          `json:"outputs,omitempty"`
	Images      []string          `json:"images,omitempty"`
}

func ToolOutputFiles(disk Record) []string {
	var paths map[string]struct{}
	add := func(path string) {
		if path != "" {
			if paths == nil {
				paths = make(map[string]struct{})
			}
			paths[filepath.Clean(path)] = struct{}{}
		}
	}
	addMessages := func(messages []model.Message) {
		for _, message := range messages {
			add(message.OutputFile)
		}
	}
	addMessages(disk.History)
	addMessages(disk.Context)
	for _, run := range disk.Runs {
		add(run.OutputFile)
	}
	return slices.Sorted(maps.Keys(paths))
}

func AttachmentIDs(items []contracts.Attachment) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func AttachmentIDsInRecord(record any, candidates []string) []string {
	if len(candidates) == 0 {
		return nil
	}
	data, err := json.Marshal(record)
	if err != nil {
		// Preserve all candidates if a resource reference cannot be checked.
		return slices.Clone(candidates)
	}
	var referenced []string
	for _, id := range candidates {
		if bytes.Contains(data, []byte(id)) {
			referenced = append(referenced, id)
		}
	}
	return referenced
}

func ManagedResourceComponent(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}
