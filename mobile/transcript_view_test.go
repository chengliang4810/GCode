package main

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"
)

func TestTranscriptActivityIndicatorAnimatesWithoutRelayout(t *testing.T) {
	for _, tc := range []struct {
		name   string
		width  int
		dark   bool
		reduce bool
	}{
		{name: "narrow light", width: 320},
		{name: "wide dark", width: 680, dark: true},
		{name: "reduced motion", width: 320, reduce: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const command = "go test ./..."
			const caption = command + "…"
			start := time.Unix(100, 0)
			a := newApp()
			a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
			tool := &contracts.ToolCall{ID: "call", Kind: contracts.ToolExec, Command: command, Status: "running"}
			blocks := []contracts.Block{{ID: "tool", Kind: "tool", Tool: tool}}
			a.link.mirror.state = contracts.Snapshot{
				Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
				Runs: []contracts.Run{{
					ID: "turn", SessionID: "s1", Status: contracts.RunStatusRunning, StartedAt: start,
				}},
				Messages: map[string][]contracts.Message{"s1": {{
					ID: "reply", TurnID: "turn", Role: "assistant", Streaming: true, Blocks: blocks,
				}}},
			}
			builds := 0
			tt := ui.NewTesterWith(func() {
				builds++
				a.view()
			}, float32(tc.width), 800, ui.TesterOptions{
				Now: start, Dark: tc.dark, Preferences: ui.Preferences{ReduceMotion: tc.reduce},
			})
			label := a.t("Activity status") + ": " + caption
			header, ok := tt.AccessByRole(ui.RoleDisclosure, label)
			if !ok {
				t.Fatalf("missing live activity header: %v", tt.Texts())
			}
			if _, visible := tt.Find(caption); !visible {
				t.Fatalf("missing visible activity caption: %v", tt.Texts())
			}
			elapsedBounds, ok := tt.Find("0s")
			if !ok {
				t.Fatalf("missing initial duration: %v", tt.Texts())
			}
			before := activityIndicatorPixels(tt, header.Bounds)
			if !hasActivityIndicatorInk(before) {
				t.Fatal("the running disclosure has no visible indicator")
			}
			initialBuilds := builds
			tt.Advance(250 * time.Millisecond)
			after := activityIndicatorPixels(tt, header.Bounds)
			if (before != after) == tc.reduce {
				t.Fatalf("indicator pixels changed = %v with reduced motion = %v", before != after, tc.reduce)
			}
			if builds != initialBuilds {
				t.Fatalf("animation rebuilt the transcript %d times", builds-initialBuilds)
			}
			tt.Advance(750 * time.Millisecond)
			if got, found := tt.Find("1s"); !found || got != elapsedBounds {
				t.Fatalf("duration after one second = %+v, found %v, want %+v", got, found, elapsedBounds)
			}
			if got, found := tt.AccessByRole(ui.RoleDisclosure, label); !found || got.Bounds != header.Bounds {
				t.Fatalf("animation moved the disclosure: got %+v, want %+v", got.Bounds, header.Bounds)
			}

			tool.Status = "completed"
			a.link.mirror.state.Runs[0].Status = contracts.RunStatusCompleted
			a.link.mirror.state.Messages["s1"][0].Streaming = false
			a.hostProjectionChanged()
			tt.Frame()
			summary := transcript.SummaryLabel(a.language, contracts.SummarizeActivity(blocks))
			settled, ok := tt.AccessByRole(ui.RoleDisclosure, a.t("Activity: ")+summary)
			summaryBounds, found := tt.Find(summary)
			if !ok || !found || summaryBounds.X >= elapsedBounds.X {
				t.Fatalf("settled activity retained the indicator slot or lost its summary: %v", tt.Texts())
			}
			settledPixels := activityIndicatorPixels(tt, settled.Bounds)
			settledCaption := tt.Image()
			tt.Advance(250 * time.Millisecond)
			if got := activityIndicatorPixels(tt, settled.Bounds); got != settledPixels {
				t.Fatal("settled activity indicator still animates")
			}
			if activityCaptionChanged(settledCaption, tt.Image(), summaryBounds) {
				t.Fatal("settled activity caption still animates")
			}
		})
	}
}

func activityCaptionChanged(before, after *image.RGBA, bounds ui.Rect) bool {
	for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
		for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				return true
			}
		}
	}
	return false
}

// Read the leading 10 DIP slot of the disclosure independently of its label.
func activityIndicatorPixels(tt *ui.Tester, header ui.Rect) [100]color.RGBA {
	img := tt.Image()
	left, top := int(header.X), int(header.Y+(header.H-10)/2)
	var pixels [100]color.RGBA
	for y := range 10 {
		for x := range 10 {
			pixels[y*10+x] = img.RGBAAt(left+x, top+y)
		}
	}
	return pixels
}

func hasActivityIndicatorInk(pixels [100]color.RGBA) bool {
	for _, pixel := range pixels {
		if int(pixel.R) >= int(pixels[0].R)+12 || int(pixel.R)+12 <= int(pixels[0].R) {
			return true
		}
	}
	return false
}

func TestTranscriptActivityStaysBeforeLaterUserMessage(t *testing.T) {
	const steering = "Please check the tests too."
	const narration = "The first check passed."
	for _, tc := range []struct{ status, caption string }{
		{"completed", "Waiting for the model…"},
		{"running", "go test ./...…"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			caption := tc.caption
			a := newApp()
			a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
			a.link.mirror.state = contracts.Snapshot{
				Sessions: []contracts.Session{{ID: "s1", Title: "Build", Goal: &contracts.SessionGoal{
					ID: "goal", Status: contracts.GoalActive, Objective: "Ship the build",
				}}},
				Runs: []contracts.Run{{ID: "turn", SessionID: "s1", Status: contracts.RunStatusRunning}},
				Messages: map[string][]contracts.Message{"s1": {
					{ID: "old-reply", Role: "assistant", TurnID: "old-turn", Blocks: []contracts.Block{
						{ID: "old-todos", Kind: "tool", Tool: &contracts.ToolCall{ID: "old-todos", Kind: contracts.ToolTodo, Name: "update_plan", Status: "completed", Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: "Old task"}, {Text: "Another old task"}}}}},
					}},
					{ID: "reply", Role: "assistant", TurnID: "turn", Streaming: true, Blocks: []contracts.Block{
						{ID: "tool", Kind: "tool", Tool: &contracts.ToolCall{
							ID: "call", Kind: contracts.ToolExec, Command: "go test ./...", Status: tc.status,
						}},
						textBlock("progress", narration),
						{ID: "todos", Kind: "tool", Tool: &contracts.ToolCall{ID: "todos", Kind: contracts.ToolTodo, Name: "update_plan", Status: "completed", Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: "Check tests"}}}}},
					}},
					{ID: "steering", Role: "user", TurnID: "turn", Blocks: []contracts.Block{textBlock("body", steering)}},
				}},
			}
			tt := build(t, a)
			header, headerOK := tt.AccessByRole(ui.RoleDisclosure, a.t("Activity status")+": "+caption)
			before, beforeOK := tt.Find(narration)
			after, afterOK := tt.Find(steering)
			if _, ok := tt.AccessByRole(ui.RoleDisclosure, a.t("Todo")+": 0/2"); ok {
				t.Fatal("historical todo list is visible")
			}
			todoLabel := a.t("Todo") + ": 0/1 — Check tests"
			todo, todoOK := tt.AccessByRole(ui.RoleDisclosure, todoLabel)
			goal, goalOK := tt.AccessByRole(ui.RoleDisclosure, a.t("Active goal")+": Ship the build")
			input, inputOK := tt.AccessByRole(ui.RoleTextField, a.t("Message the host"))
			if !headerOK || !beforeOK || !afterOK || !todoOK || !goalOK || !inputOK {
				t.Fatalf("missing conversation rows: %v", tt.Texts())
			}
			if !(before.Y < header.Bounds.Y && header.Bounds.Y < after.Y && after.Y < todo.Bounds.Y && todo.Bounds.Y < goal.Bounds.Y && goal.Bounds.Y < input.Bounds.Y) {
				t.Fatal("want narration, activity, steering, todo, goal, then composer")
			}
			clickTranscriptDisclosure(t, tt, todoLabel)
			if node, ok := tt.AccessByRole(ui.RoleDisclosure, todoLabel); !ok || !node.Expanded {
				t.Fatal("todo list did not expand")
			}
		})
	}
}
