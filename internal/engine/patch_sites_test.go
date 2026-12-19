package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

func patchSitesFixture(t *testing.T) *Engine {
	t.Helper()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range 12 {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	job := contracts.Automation{
		Name: "Scheduled review", Prompt: "Reply with Done", ModelID: "goal/model",
		ProjectID: state.Projects[0].ID, Mode: "manual", Enabled: true,
	}
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &job}); err != nil {
		t.Fatal(err)
	}
	return core
}

func patchSiteFrame(t *testing.T, core *Engine, wantKind contracts.EventKind, trigger func()) (wire.Frame, int, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	whole := 0
	if initial := events.next(t); initial.Snapshot != nil {
		encoded, err := json.Marshal(*initial.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		whole = len(encoded)
	}
	trigger()
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			if event.Kind != wantKind {
				continue
			}
			if event.Snapshot != nil {
				encoded, err := json.Marshal(*event.Snapshot)
				if err != nil {
					t.Fatal(err)
				}
				t.Fatalf("%s still published a whole snapshot (%d B): register its domains in patch.go", wantKind, len(encoded))
			}
			if event.Patch == nil {
				t.Fatalf("%s published neither a delta nor a snapshot", wantKind)
			}
			encoded, err := event.Patch.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			return event, encoded, whole
		case <-ctx.Done():
			t.Fatalf("%s never reached the subscriber: %v", wantKind, ctx.Err())
		}
	}
}

func expectDomains(t *testing.T, event wire.Frame, want []contracts.Domain) {
	t.Helper()
	got := patchFrameDomains(event.Patch)
	expected := make([]string, 0, len(want))
	for _, domain := range want {
		expected = append(expected, string(domain))
	}
	slices.Sort(got)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Fatalf("%s named domains %v, registered %v", event.Kind, got, expected)
	}
}

func patchFrameDomains(patch *wire.PatchSet) []string {
	seen := map[contracts.Domain]bool{}
	var domains []string
	add := func(domain contracts.Domain) {
		if seen[domain] {
			return
		}
		seen[domain] = true
		domains = append(domains, string(domain))
	}
	for _, domain := range patch.Domains {
		add(domain.Domain)
	}
	for _, op := range patch.Ops {
		add(op.Domain)
	}
	return domains
}

func TestPatchSiteSequenceRebuildsTheSectionsItNames(t *testing.T) {
	core := patchSitesFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, err := subscribeFrames(t, core, ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial := events.next(t)
	if initial.Snapshot == nil {
		t.Fatal("a subscription must open with a full snapshot")
	}
	view := *initial.Snapshot
	base, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pinned := true
	steps := []contracts.Operation{
		contracts.CreateSession{ProjectID: base.Projects[0].ID},
		contracts.UpdateSession{Session: &contracts.SessionUpdate{ID: base.Sessions[0].ID, Pinned: &pinned}},
		contracts.CreateGroup{Text: "Review"},
		contracts.UpdateSettings{Settings: &base.Settings},
		contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &contracts.Automation{
			Name: "Second review", Prompt: "Reply with Done", ModelID: "goal/model",
			ProjectID: base.Projects[0].ID, Mode: "manual", Enabled: true,
		}},
	}
	for _, command := range steps {
		if err := command.Apply(ctx, core); err != nil {
			t.Fatalf("%T: %v", command, err)
		}
		assertPatchSiteSections(t, core, ctx, events, &view, fmt.Sprintf("%T", command))
	}
	grouped, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []contracts.Operation{
		contracts.DeleteGroup{ID: grouped.SessionGroups[0].ID},
		contracts.DeleteSession{ID: base.Sessions[0].ID},
		contracts.EditAutomation{Action: contracts.DeleteAutomation, ID: base.Automations[0].ID},
	} {
		if err := command.Apply(ctx, core); err != nil {
			t.Fatalf("%T: %v", command, err)
		}
		assertPatchSiteSections(t, core, ctx, events, &view, fmt.Sprintf("%T", command))
	}
}

func assertPatchSiteSections(t *testing.T, core *Engine, ctx context.Context, events *frameStream, view *contracts.Snapshot, step string) {
	t.Helper()
	applied := 0
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Snapshot != nil:
				*view = *event.Snapshot
			case event.Patch != nil:
				if _, err := wire.ApplyPatch(view, *event.Patch); err != nil {
					t.Fatalf("%s: apply %s patch: %v", step, event.Kind, err)
				}
				applied++
			}
			continue
		default:
		}
		break
	}
	if applied == 0 {
		t.Fatalf("%s published no typed delta, so the subscriber's view could only drift", step)
	}
	authoritative, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := json.Marshal(patchSiteNamedSections(*view))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(patchSiteNamedSections(authoritative))
	if err != nil {
		t.Fatal(err)
	}
	if string(rebuilt) != string(expected) {
		t.Fatalf("%s: replayed deltas diverge from the host\nrebuilt=%s\nhost=%s", step, firstDifference(string(rebuilt), string(expected)), firstDifference(string(expected), string(rebuilt)))
	}
}

func firstDifference(left, right string) string {
	const window = 240
	index := 0
	for index < len(left) && index < len(right) && left[index] == right[index] {
		index++
	}
	start := index - window/3
	if start < 0 {
		start = 0
	}
	end := min(len(left), index+window)
	return fmt.Sprintf("byte %d: …%s…", index, left[start:end])
}

type patchSiteNamedSections contracts.Snapshot

func (sections patchSiteNamedSections) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Sessions       []contracts.Session
		SessionGroups  []contracts.SessionGroup
		Messages       map[string][]contracts.Message
		Runs           []contracts.Run
		Queue          []contracts.QueuedMessage
		Automations    []contracts.Automation
		AutomationRuns []contracts.AutomationRun
		Settings       contracts.Settings
		ModelCatalog   contracts.ModelCatalogState
	}{sections.Sessions, sections.SessionGroups, sections.Messages, sections.Runs,
		sections.Queue, sections.Automations, sections.AutomationRuns, sections.Settings, sections.ModelCatalog})
}

var patchSiteBudget = map[string]int{
	"automation.due":                 4 << 10,
	"automation.definitions.changed": 2 << 10,
	"catalog.changed":                2 << 10,
	"project.files.changed":          2048,
	"session.created":                2048,
	"session.edited":                 2048,
	"settings.changed":               2048,
	"terminal.resized":               2 << 10,
}

func checkPatchSiteBudget(t *testing.T, kind string, bytes, whole int) {
	t.Helper()
	limit, ok := patchSiteBudget[kind]
	if !ok {
		t.Fatalf("%s has no byte budget: measure it and register one", kind)
	}
	t.Logf("%s: %d B patch (limit %d B), whole snapshot %d B", kind, bytes, limit, whole)
	if bytes > limit {
		t.Fatalf("%s patch is %d B, over its %d B budget", kind, bytes, limit)
	}
	if bytes >= whole {
		t.Fatalf("%s patch (%d B) is not smaller than the whole snapshot (%d B)", kind, bytes, whole)
	}
}

func TestPatchSiteFramesNameOnlyTheirDomains(t *testing.T) {
	t.Run("automation trigger", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		event, bytes, whole := patchSiteFrame(t, core, "automation.due", func() {
			if err := core.RunAutomation(t.Context(), contracts.RunAutomation{ID: state.Automations[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, changedDomains("automation.due"))
		checkPatchSiteBudget(t, "automation.due", bytes, whole)
	})

	t.Run("automation definitions", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		job := state.Automations[0]
		job.Name = "Renamed review"
		event, bytes, whole := patchSiteFrame(t, core, "automation.definitions.changed", func() {
			if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Automation: &job}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, changedDomains("automation.definitions.changed"))
		checkPatchSiteBudget(t, "automation.definitions.changed", bytes, whole)
	})

	t.Run("model catalog", func(t *testing.T) {
		upstream := newModelCatalogServer(t)
		core := modelCatalogFixture(t, upstream)
		for range 12 {
			if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
				t.Fatal(err)
			}
		}
		upstream.arm()
		waitForModelCatalogState(t, core, contracts.CatalogReady)
		if err := core.RefreshModelCatalog(t.Context(), contracts.RefreshModelCatalog{}); err != nil {
			t.Fatal(err)
		}
		event, bytes, whole := patchSiteFrame(t, core, "catalog.changed", func() {
			upstream.arm()
		})
		expectDomains(t, event, changedDomains("catalog.changed"))
		checkPatchSiteBudget(t, "catalog.changed", bytes, whole)
	})

	t.Run("project file tree", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		for _, name := range []string{"first.go", "second.go"} {
			if err := os.WriteFile(filepath.Join(state.Projects[0].Path, name), []byte("package fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		event, bytes, whole := patchSiteFrame(t, core, "project.files.changed", func() {
			if err := core.RefreshProjectFiles(t.Context(), contracts.RefreshProjectFiles{ID: state.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, []contracts.Domain{contracts.DomainProjects, contracts.DomainFiles})
		checkPatchSiteBudget(t, "project.files.changed", bytes, whole)
	})

	t.Run("session created by the command tail", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		event, bytes, whole := patchSiteFrame(t, core, "session.created", func() {
			if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, changedDomains("session.created"))
		checkPatchSiteBudget(t, "session.created", bytes, whole)
	})

	t.Run("session edited by the command tail", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		pinned := true
		event, bytes, whole := patchSiteFrame(t, core, "session.edited", func() {
			if err := core.UpdateSession(t.Context(), contracts.UpdateSession{
				Session: &contracts.SessionUpdate{ID: state.Sessions[0].ID, Pinned: &pinned}}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, changedDomains("session.edited"))
		checkPatchSiteBudget(t, "session.edited", bytes, whole)
	})

	t.Run("settings update", func(t *testing.T) {
		core := patchSitesFixture(t)
		state, _ := core.Snapshot(t.Context())
		settings := state.Settings
		settings.Appearance.FontSize = state.Settings.Appearance.FontSize + 1
		event, bytes, whole := patchSiteFrame(t, core, "settings.changed", func() {
			if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
				t.Fatal(err)
			}
		})
		expectDomains(t, event, changedDomains("settings.changed"))
		checkPatchSiteBudget(t, "settings.changed", bytes, whole)
		if slices.ContainsFunc(event.Patch.Domains, func(domain wire.DomainPatch) bool {
			return domain.Domain == contracts.DomainSettings
		}) {
			t.Fatalf("a field-level change still shipped the whole settings section: %+v", event.Patch.Domains)
		}
	})
}

func TestPatchTerminalResizeSitePublishesTerminalsOnly(t *testing.T) {
	core := patchSitesFixture(t)
	state, _ := core.Snapshot(t.Context())
	if err := core.CreateTerminal(t.Context(), contracts.CreateTerminal{ProjectID: state.Projects[0].ID}); err != nil {
		t.Skipf("no PTY available for the resize site: %v", err)
	}
	state, _ = core.Snapshot(t.Context())
	if len(state.Terminals) == 0 {
		t.Fatal("the terminal was created without a metadata row")
	}
	id := state.Terminals[len(state.Terminals)-1].ID
	t.Cleanup(func() {
		if err := core.CloseTerminal(context.Background(), contracts.CloseTerminal{ID: id}); err != nil {
			t.Logf("close terminal: %v", err)
		}
	})
	event, bytes, whole := patchSiteFrame(t, core, "terminal.resized", func() {
		if err := core.UpdateTerminal(t.Context(), contracts.UpdateTerminal{
			Action: contracts.TerminalResize, ID: id, TerminalSize: &contracts.TerminalSize{Columns: 132, Rows: 43},
		}); err != nil {
			t.Fatal(err)
		}
	})
	expectDomains(t, event, changedDomains("terminal.resized"))
	checkPatchSiteBudget(t, "terminal.resized", bytes, whole)
}

func TestPatchResidualSitesStillShipTheDocumentedSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kind  contracts.EventKind
		drive func(t *testing.T, core *Engine)
	}{
		{
			name: "user resources",
			kind: "user.resources.changed",
			drive: func(t *testing.T, core *Engine) {
				if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "command tail without a domain",
			kind: "state.changed",
			drive: func(t *testing.T, core *Engine) {
				if err := core.CreateProject(t.Context(), contracts.CreateProject{
					ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Second"},
				}); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := patchSitesFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			events, err := subscribeFrames(t, core, ctx)
			if err != nil {
				t.Fatal(err)
			}
			events.next(t)
			tc.drive(t, core)
			for {
				select {
				case raw := <-events.stream:
					event := events.encode(t, raw)
					if event.Kind != tc.kind {
						continue
					}
					if event.Snapshot == nil {
						t.Fatalf("%s published a delta (%+v); a site without a patch domain must ship the whole projection", tc.kind, event.Patch)
					}
					if changedDomains(tc.kind) != nil {
						t.Fatalf("%s now names domains; move it out of patchSnapshotOnly and into the site tests", tc.kind)
					}
					reason, registered := patchSnapshotOnly[tc.kind]
					if !registered || strings.TrimSpace(reason) == "" {
						t.Fatalf("%s ships a whole snapshot without a registered reason", tc.kind)
					}
					encoded, err := json.Marshal(*event.Snapshot)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("%s: whole snapshot %d B (reason: %s)", tc.kind, len(encoded), reason)
					return
				case <-ctx.Done():
					t.Fatalf("%s never reached the subscriber: %v", tc.kind, ctx.Err())
				}
			}
		})
	}
}

func TestPatchResidualSiteByteCeiling(t *testing.T) {
	core := patchSitesFixture(t)
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Sessions) < 12 {
		t.Fatalf("fixture has %d sessions, want 12", len(snapshot.Sessions))
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("12 sessions: one whole projection is %d B; the whole-snapshot kinds are %v",
		len(encoded), patchSnapshotOnly)
}
