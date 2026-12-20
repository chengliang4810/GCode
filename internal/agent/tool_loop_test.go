package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestToolErrorsDropImagesAndKeepDisplayText(t *testing.T) {
	dir := t.TempDir()
	img := attachmentImage(t, 3, 2)
	writePNG(t, filepath.Join(dir, "source.png"), decodeReadImage(t, img))
	var recorded model.Message
	var ended ToolEnded
	err := Run(t.Context(), Options{CWD: dir, Tools: testTools(t),
		Model: chatService(t, chatStep{calls: []model.Call{{ID: "image", Name: "read", Arguments: `{"path":"source.png"}`}}},
			chatStep{reply: "done", contains: []string{"image withheld"}, inspect: func(raw string) {
				if strings.Contains(raw, "data:image/") {
					t.Error("withheld image sent to model")
				}
			}}),
		Emit: func(event Event) error {
			if event, ok := event.(ToolEnded); ok {
				ended = event
			}
			return nil
		},
		Hook: func(_ context.Context, input HookInput) (HookResult, error) {
			if input.Event == contracts.HookPostToolUse {
				return HookResult{Deny: true, Reason: "image withheld"}, nil
			}
			return HookResult{}, nil
		},
		Record: func(m model.Message) error {
			if m.Role == "tool" {
				recorded = m
			}
			return nil
		},
	})
	if err != nil || !recorded.IsError || len(recorded.Images) != 0 || !strings.Contains(recorded.Text, "image withheld") || ended.Err == nil || strings.Contains(ended.Output, img.Data) {
		t.Fatalf("invalid error: %+v %+v %v", recorded, ended, err)
	}
}

func TestReadToolsOverlapAndMutationIsBarrier(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("before-"+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var started, completed atomic.Int32
	both := make(chan struct{})
	var ids []string
	err := Run(ctx, Options{CWD: dir, Tools: testTools(t),
		Model: chatService(t, chatStep{calls: []model.Call{
			{ID: "a", Name: "read", Arguments: `{"path":"a"}`},
			{ID: "b", Name: "read", Arguments: `{"path":"b"}`},
			{ID: "c", Name: "write", Arguments: `{"path":"a","content":"after"}`},
		}}, chatStep{reply: "done", contains: []string{"before-a", "before-b"}}),
		Emit: func(Event) error { return nil },
		Hook: func(ctx context.Context, input HookInput) (HookResult, error) {
			switch {
			case input.Event == contracts.HookPreToolUse && input.ToolName == "read":
				if started.Add(1) == 2 {
					close(both)
				}
				select {
				case <-both:
				case <-ctx.Done():
					return HookResult{}, ctx.Err()
				}
			case input.Event == contracts.HookPostToolUse && input.ToolName == "read":
				completed.Add(1)
			case input.Event == contracts.HookPreToolUse && input.ToolName == "write":
				if completed.Load() != 2 {
					t.Error("write started before reads completed")
				}
			}
			return HookResult{}, nil
		},
		Record: func(m model.Message) error {
			if m.Role == "tool" {
				ids = append(ids, m.CallID)
			}
			return nil
		},
	})
	data, readErr := os.ReadFile(filepath.Join(dir, "a"))
	if err != nil || strings.Join(ids, "") != "abc" || readErr != nil || string(data) != "after" {
		t.Fatalf("%v %v %q %v", ids, err, data, readErr)
	}
}
