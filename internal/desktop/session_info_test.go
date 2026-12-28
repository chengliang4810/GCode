package desktop

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"gcode/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSessionInfoWithoutBranchScopesChangesToSession(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode-light", dark)
			a.state.Sessions = []contracts.Session{{ID: "no-project"}, {ID: "other"}}
			a.sessionID, a.route = "no-project", "chat"
			a.state.Changes = []contracts.Change{
				{SessionID: "no-project", Additions: 3, Deletions: 1},
				{SessionID: "other", Additions: 61, Deletions: 9},
				{Additions: 100},
			}
			a.expanded["session-info-user"], a.expanded["session-info"] = true, true
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.frameColumns.Chat = 900
				a.sessionInfo()
			}, 900, 700)
			tt.Frame()
			if !tt.HasText("Changes") || !tt.HasText("+3") || !tt.HasText("−1") {
				t.Fatal("missing descriptive change label or session-specific counts")
			}
			if a.sessionInfoProjection.additions != 3 || a.sessionInfoProjection.deletions != 1 {
				t.Fatal("unrelated projectless changes leaked into this session")
			}
			if err := tt.Click("Changes"); err != nil {
				t.Fatal(err)
			}
			if a.workspace.ActiveKind() != "changes" {
				t.Fatal("change summary no longer opens changes")
			}
		})
	}
}

func TestSessionInfoOnlyAggregatesAgents(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, width := range []float32{900, 1600} {
			t.Run(fmt.Sprintf("%s/%g", theme, width), func(t *testing.T) {
				a := testApp(t)
				firstID := a.state.Sessions[0].ID
				secondID := a.state.Sessions[1].ID
				a.palette = design.Palette("gcode-"+theme, theme == "dark")
				a.selectSession(firstID)
				a.draft = "Keep parent draft"
				a.expanded["session-info-user"], a.expanded["session-info"] = true, true
				a.state.Sessions = append(a.state.Sessions,
					contracts.Session{ID: "nested-agent", Title: "Nested finished agent", ParentSessionID: "finished-agent", SubagentType: "Explore", SideChat: true, Archived: true, LastOutcome: "completed"},
					contracts.Session{ID: "active-agent", Title: "Active agent", ParentSessionID: firstID, SubagentType: "Explore", SideChat: true, Status: contracts.Working},
					contracts.Session{ID: "finished-agent", Title: "Finished agent", ParentSessionID: firstID, SubagentType: "Explore", SideChat: true, LastOutcome: "completed"},
					contracts.Session{ID: "ended-agent", Title: "Ended agent", ParentSessionID: firstID, SubagentType: "Explore", SideChat: true, Archived: true, LastOutcome: "cancelled"},
					contracts.Session{ID: "ordinary-side", Title: "Ordinary side chat", ParentSessionID: firstID, SideChat: true},
					contracts.Session{ID: "copied-chat", Title: "Copied conversation", ParentSessionID: firstID},
					contracts.Session{ID: "unrelated-agent", Title: "Unrelated agent", ParentSessionID: secondID, SubagentType: "Explore"},
					contracts.Session{ID: "side-agent", Title: "Side chat agent", ParentSessionID: "ordinary-side", SubagentType: "Explore"},
				)
				now := time.Now()
				start := now.Add(-12500 * time.Millisecond)
				finish := start.Add(8900 * time.Millisecond)
				a.state.Runs = append(a.state.Runs,
					contracts.Run{ID: "active-run", SessionID: "active-agent", Status: "running", StartedAt: start},
					contracts.Run{ID: "finished-run", SessionID: "finished-agent", Status: "completed", StartedAt: start, FinishedAt: &finish},
				)
				a.workspace.Update(a.state)
				tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(a.palette.UI()); a.frameColumns.Chat = width; a.sessionInfo() }, float32(int(width)), 900)
				tt.Frame()
				if !tt.HasText("Agents") {
					t.Fatal("missing agent heading")
				}
				if _, ok := tt.Find("Active agent"); !ok {
					t.Fatal("running agent is hidden")
				}
				for _, label := range []string{"Finished agent", "Ended agent", "Nested finished agent"} {
					if _, ok := tt.Find(label); ok {
						t.Fatalf("non-running agent is flat: %q", label)
					}
				}
				if !tt.HasText("3") {
					t.Fatal("ended group count is missing")
				}
				writeModelSurfaceEvidence(t, fmt.Sprintf("session-agents-collapsed-%s-%g", theme, width), tt, map[string]any{"scope": "non-running agents collapsed"})
				if err := tt.Click("Ended"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "session-agents" || tt.HasText("Finished agent") {
					t.Fatal("expected a separate agent directory tab without an inline list")
				}
				directory := ui.NewTesterWith(a.workspace.View, float32(int(width)), 900, ui.TesterOptions{Now: now})
				directory.Frame()
				for _, label := range []string{"Active agent", "Finished agent", "Ended agent", "Nested finished agent"} {
					if _, ok := directory.Find(label); !ok {
						t.Fatalf("missing %q", label)
					}
				}
				for _, label := range []string{"Ordinary side chat", "Copied conversation", "Unrelated agent", "Side chat agent", "Fork chat", "SIDE CHATS"} {
					if _, ok := directory.Find(label); ok {
						t.Fatalf("unexpected %q", label)
					}
				}
				for _, text := range []string{"12s", "8s", "—"} {
					if !directory.HasText(text) {
						t.Fatalf("missing agent metadata %q", text)
					}
				}
				directory.Advance(3 * time.Second)
				if !directory.HasText("15s") || !directory.HasText("8s") {
					t.Fatal("running time did not update or completed time changed")
				}
				writeModelSurfaceEvidence(t, fmt.Sprintf("session-agents-%s-%g", theme, width), directory, map[string]any{"scope": "agent state and elapsed time"})
				snapshot := a.state
				snapshot.Sessions = append([]contracts.Session(nil), snapshot.Sessions...)
				for i := range snapshot.Sessions {
					if snapshot.Sessions[i].ID == "active-agent" {
						snapshot.Sessions[i].Status = contracts.Idle
						snapshot.Sessions[i].LastOutcome = "completed"
					}
				}
				snapshot.Runs = append([]contracts.Run(nil), snapshot.Runs...)
				completed := start.Add(16800 * time.Millisecond)
				for i := range snapshot.Runs {
					if snapshot.Runs[i].SessionID == "active-agent" {
						snapshot.Runs[i].Status = contracts.RunStatusCompleted
						snapshot.Runs[i].FinishedAt = &completed
					}
				}
				snapshot.Revision++
				a.apply(snapshot)
				tt.Frame()
				if _, ok := tt.Find("Active agent"); ok {
					t.Fatal("finished agent remained outside collapsed group")
				}
				if !tt.HasText("4") {
					t.Fatal("group count did not update after completion")
				}
				if err := tt.Click("Ended"); err != nil {
					t.Fatal(err)
				}
				directory.Frame()
				directory.Advance(4 * time.Second)
				if !directory.HasText("16s") || directory.HasText("19s") {
					t.Fatalf("finished duration not fixed at 16s: %v", directory.Texts())
				}
				if err := directory.Click("Ended agent"); err != nil {
					t.Fatal(err)
				}
				directory.Advance(300 * time.Millisecond)
				if a.workspace.ActiveKind() != "session" || a.sessionID != firstID || a.draft != "Keep parent draft" {
					t.Fatal("archived agent did not open independently")
				}
			})
		}
	}
}

func TestSessionAgentElapsedDigitsStayStable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode-dark", dark)
			duration := ui.NewSignal("1m 11s")
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.controlSessionActivity("Agent", "Running", duration.Get)
			}, 320, 80)
			initial, ok := tt.Find(duration.Peek())
			if !ok {
				t.Fatal("agent elapsed time is missing")
			}
			for _, seconds := range []int{12, 18, 19, 20, 28, 48, 59} {
				label := fmt.Sprintf("1m %02ds", seconds)
				duration.Set(label)
				tt.Frame()
				if bounds, ok := tt.Find(label); !ok || bounds != initial {
					t.Fatalf("agent duration moved at %s: %+v, want %+v", label, bounds, initial)
				}
			}
		})
	}
}

func TestSessionAgentStatus(t *testing.T) {
	for _, tc := range []struct {
		name    string
		session contracts.Session
		want    string
	}{
		{"running overrides previous outcome", contracts.Session{Status: contracts.Working, LastOutcome: "completed"}, "Running"},
		{"awaiting input", contracts.Session{Status: contracts.AwaitingInput}, "Awaiting input"},
		{"error", contracts.Session{Status: contracts.Errored}, "Failed"},
		{"completed archived", contracts.Session{LastOutcome: "completed", Archived: true}, "Completed"},
		{"failed", contracts.Session{LastOutcome: "failed"}, "Failed"},
		{"interrupted", contracts.Session{LastOutcome: "interrupted"}, "Stopped"},
		{"cancelled", contracts.Session{LastOutcome: "cancelled", Archived: true}, "Stopped"},
		{"ended", contracts.Session{Archived: true}, "Ended"},
		{"pending", contracts.Session{Status: contracts.Idle}, "Pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionAgentStatus(tc.session); got != tc.want {
				t.Fatalf("status=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionAgentDurationUsesOwnRuns(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	start := now.Add(-time.Minute)
	firstEnd := start.Add(10 * time.Second)
	a.state.Runs = []contracts.Run{
		{ID: "first", SessionID: "agent", StartedAt: start, FinishedAt: &firstEnd, Status: "completed"},
		{ID: "second", SessionID: "agent", StartedAt: start.Add(50 * time.Second), Status: "running"},
		{ID: "nested", SessionID: "nested-agent", StartedAt: start, Status: "running"},
	}
	a.state.Sessions = []contracts.Session{{ID: "agent"}, {ID: "nested-agent", ParentSessionID: "agent", SubagentType: "worker"}, {ID: "instant-agent"}}
	a.state.Messages = map[string][]contracts.Message{"agent": nil, "nested-agent": nil, "instant-agent": nil}
	accounting.Refresh(&a.state, nil, []string{"agent", "nested-agent"})
	if elapsed, known := a.metricsFor("agent", "").Elapsed(now); !known || elapsed != 20*time.Second {
		t.Fatalf("duration includes idle gaps or another agent: %v, %v", elapsed, known)
	}

	if elapsed, known := a.metricsFor("missing", "").Elapsed(now); known || elapsed != 0 {
		t.Fatalf("missing records reported a duration: %v, %v", elapsed, known)
	}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "instant", SessionID: "instant-agent", StartedAt: start, FinishedAt: &start, Status: "completed"})
	accounting.Refresh(&a.state, nil, []string{"instant-agent"})
	if elapsed, known := a.metricsFor("instant-agent", "").Elapsed(now); !known || elapsed != 0 {
		t.Fatalf("zero-duration execution treated as unknown: %v, %v", elapsed, known)
	}
}

func TestSessionInfoHidesEmptyAgentCard(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.expanded["session-info-user"], a.expanded["session-info"] = true, true
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		a.frameColumns.Chat = 900
		a.sessionInfo()
	}, 900, 700)
	tt.Frame()
	if tt.HasText("Agents") {
		t.Fatal("empty agent card is visible")
	}
	if _, ok := tt.Find("Changes"); !ok {
		t.Fatal("session details disappeared with empty agent card")
	}
}

// Page-local overlays are constructed before the persistent session card in View.
func TestSessionInfoBelowPageOverlays(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, width := range []int{900, 1700} {
			for _, kind := range []string{"table", "popup", "tooltip"} {
				t.Run(fmt.Sprintf("%s/%d/%s", mode, width, kind), func(t *testing.T) {
					a := testApp(t)
					a.selectSession(a.state.Sessions[0].ID)
					a.palette = design.Palette("gcode-"+mode, mode == "dark")
					a.frameColumns.Chat = float32(width)
					a.expanded["session-info-user"], a.expanded["session-info"] = true, true
					table := parsedTranscriptTable(t, "| A | B |\n|---|---|\n| value | data |")
					state := transcriptTableState{opened: ui.NewSignal(true)}
					show := ui.NewSignal(false)
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						a.prepareTranscriptMarkdown()
						c.Root().Style(s.Background(a.palette.Background))
						ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
						ui.Show(show.Get, func() {
							switch kind {
							case "table":
								a.transcriptTablePreview(table, &state, []float32{120, 120})
							case "tooltip":
								anchor := ui.ButtonBase().Style(s.Position(s.Absolute), s.Left(float32(width)-sessionCardWidth-12), s.Top(10), s.Width(sessionCardWidth), s.Height(30)).Label("tooltip anchor")
								ui.TooltipBase(anchor, "tooltip content", func(tip ui.Element) {
									tip.Style(s.Width(sessionCardWidth), s.Height(140), s.Background(s.RGB(230, 40, 80)))
								})
							default:
								ui.Overlay(func() {
									ui.Box().Style(s.Position(s.Absolute), s.Left(float32(width)-sessionCardWidth-12), s.Top(50), s.Width(sessionCardWidth), s.Height(140), s.Background(s.RGB(230, 40, 80)))
								})
							}

						})
						a.sessionInfo()
					}, float32(width), 600)
					tt.Frame()
					info, ok := tt.Find("Changes")
					if !ok {
						t.Fatal("session info missing")
					}
					x, y := int(info.X+3), int(info.Y+3)
					show.Set(true)
					tt.Frame()
					if kind == "tooltip" {
						tt.MoveTo(ui.Point{X: float32(width) - sessionCardWidth/2 - 12, Y: 25})
					}
					tt.Advance(time.Second)
					if kind == "table" && !tt.HasText("Table preview") {
						t.Fatal("table preview is missing while testing modal blocking")
					}
					withCard := tt.Image().RGBAAt(x, y)
					captureWorkbenchAudit(t, tt, fmt.Sprintf("session-layer-%s-%d-%s", mode, width, kind))
					a.expanded["session-info"] = false
					a.refreshSessionInfo()
					tt.Frame()
					tt.Advance(time.Second)
					withoutCard := tt.Image().RGBAAt(x, y)
					if withCard != withoutCard {
						t.Fatalf("%s covered by session info: with=%v without=%v", kind, withCard, withoutCard)
					}
					a.expanded["session-info"] = true
					a.refreshSessionInfo()
					tt.Frame()
					if kind == "table" {
						tt.ClickAt(ui.Point{X: info.X + info.W/2, Y: info.Y + info.H/2})
						if a.right {
							t.Fatal("table preview allowed session-info click through")
						}
						tt.Key(0, ui.KeyEscape)
						tt.Frame()
						if state.previewOpen().Peek() {
							t.Fatal("preview did not close")
						}
					}
				})
			}
		}
	}
}

func TestSessionInfoCoversConversationInNarrowWindow(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.frameColumns.Chat = 560
			a.palette = design.Palette("gcode-"+mode, mode == "dark")
			a.expanded["session-info-user"], a.expanded["session-info"] = true, true
			sample := func(bg s.Color) (color.RGBA, color.RGBA) {
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					c.Root().Style(s.Background(bg))
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
					a.sessionInfo()
				}, a.frameColumns.Chat, 600)
				tt.Frame()
				anchor, ok := tt.Find("Changes")
				if !ok {
					t.Fatal("missing floating information card")
				}
				img := tt.Image()
				return img.RGBAAt(10, 80), img.RGBAAt(int(anchor.X+4), int(anchor.Y+6))
			}
			dark, first := sample(s.RGB(0, 0, 0))
			light, second := sample(s.RGB(255, 255, 255))
			if dark == light || first != second {
				t.Fatalf("changed backdrop %v -> %v, card surface %v -> %v", dark, light, first, second)
			}
		})
	}
}
