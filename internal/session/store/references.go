package store

import (
	"bytes"
	"context"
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

func (e *Repository) AttachmentReferenced(ctx context.Context, attachmentID string) (bool, error) {
	for _, session := range e.state.Sessions {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		refs := e.Images[session.ID]
		if slices.Contains(refs.Attachments, attachmentID) || slices.Contains(refs.Queued, attachmentID) {
			return true, nil
		}
		if _, dirty := e.Dirty[session.ID]; !dirty || !e.Transcripts.Loaded(session.ID) {
			continue
		}
		if len(AttachmentIDsInRecord(e.LiveRecord(session.ID), []string{attachmentID})) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (e *Repository) LiveRecord(sessionID string) Record {
	disk := Record{Messages: e.state.Messages[sessionID], History: e.Transcripts[sessionID].History, Context: e.Transcripts[sessionID].Context}
	for _, run := range e.state.Runs {
		if run.SessionID == sessionID {
			disk.Runs = append(disk.Runs, run)
		}
	}
	for _, queued := range e.state.Queue {
		if queued.SessionID == sessionID {
			disk.Queue = append(disk.Queue, queued)
		}
	}
	return disk
}
