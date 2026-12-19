package store

import (
	"context"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"maps"
	"path/filepath"
	"slices"
	"strings"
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

func AttachmentIDsInRecord(record Record, candidates []string) []string {
	if len(candidates) == 0 {
		return nil
	}
	var found map[string]bool
	add := func(id string) {
		if found == nil {
			found = make(map[string]bool)
		}
		found[id] = true
	}
	scan := func(values ...string) {
		for _, text := range values {
			if !strings.Contains(text, "attachment-") {
				continue
			}
			for _, id := range candidates {
				if !found[id] && strings.Contains(text, id) {
					add(id)
				}
			}
		}
	}
	for _, row := range record.Queue {
		for _, file := range row.Attachments {
			add(file.ID)
		}
		scan(row.Prompt, row.Text)
	}
	for _, message := range record.Messages {
		for _, block := range message.Blocks {
			if file := block.Attachment; file != nil {
				add(file.ID)
			}
			if file := block.Artifact; file != nil {
				scan(file.AssetRef, file.Source)
			}
			if tool := block.Tool; tool != nil {
				scan(tool.Path, tool.Args, tool.Command, tool.Output)
			}
			if hook := block.Hook; hook != nil {
				scan(hook.Details)
			}
			scan(block.Text)
		}
	}
	for _, history := range [][]model.Message{record.History, record.Context} {
		for i := range history {
			m := &history[i]
			scan(m.SourceText, m.Text, m.Reasoning)
			scan(m.ReadFiles...)
			scan(m.ModifiedFiles...)
			for _, call := range m.Calls {
				scan(call.Arguments)
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	ids := make([]string, 0, len(found))
	for _, id := range candidates {
		if found[id] {
			ids = append(ids, id)
		}
	}
	return ids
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
