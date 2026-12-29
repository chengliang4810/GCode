package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
)

func patchSitesFixture(t *testing.T) *Host {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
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
		ID: contracts.NewID("automation"), Name: "Scheduled review", Prompt: "Reply with Done",
		ProjectID: state.Projects[0].ID, Timezone: "UTC", Cron: "0 9 29 2 *", Enabled: true,
	}
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &job}); err != nil {
		t.Fatal(err)
	}
	waitForProjectFiles(t, core)
	return core
}

func patchSiteFrame(t *testing.T, core *Host, wantKind contracts.EventKind, trigger func()) (wire.Frame, int, int) {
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
		contracts.RenameProject{ID: base.Projects[0].ID, Name: "Updated"},
		contracts.RefreshResources{Action: contracts.ListResources},
		contracts.SaveProvider{Provider: patchSiteProvider()},
		contracts.CreateSession{ProjectID: base.Projects[0].ID},
		contracts.UpdateSession{ID: base.Sessions[0].ID, Pinned: &pinned},
		contracts.CreateGroup{Text: "Review"},
		contracts.UpdateSettings{Settings: &base.Settings},
		contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &contracts.Automation{
			ID: contracts.NewID("automation"), Name: "Second review", Prompt: "Reply with Done",
			ProjectID: base.Projects[0].ID, Timezone: "UTC", Cron: "0 9 29 2 *", Enabled: true,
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
	var version uint64
	for _, config := range grouped.CustomProviders {
		if config.Provider.ID == "other" {
			version = contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey)
		}
	}
	for _, command := range []contracts.Operation{
		contracts.DeleteProvider{ID: "other", Version: version},
		contracts.ChangeStorage{Path: t.TempDir()},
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

func assertPatchSiteSections(t *testing.T, core *Host, ctx context.Context, events *frameStream, view *contracts.Snapshot, step string) {
	t.Helper()
	applied := 0
	for {
		select {
		case raw := <-events.stream:
			event := events.encode(t, raw)
			switch {
			case event.Snapshot != nil:
				t.Fatalf("%s published a whole snapshot", step)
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
	assertPatchSections(t, step, *view, authoritative)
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

var patchSiteBudget = map[string]int{
	"projects.changed":               2 << 10,
	"storage.changed":                2 << 10,
	"provider.configuration.changed": 8 << 10,
	"user.resources.changed":         4 << 10,

	"automation.due":                         4 << 10,
	"automation.definitions.changed":         2 << 10,
	"catalog.changed":                        2 << 10,
	"project.files.changed":                  2048,
	"session.created":                        2048,
	"session.edited":                         2048,
	string(contracts.EventSessionsReordered): 2048,
	"settings.changed":                       2048,
	"terminal.resized":                       2 << 10,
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
			if err := core.fireAutomation(t.Context(), state.Automations[0], state.Automations[0].NextAt); err != nil {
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
			if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: state.Sessions[0].ID, Pinned: &pinned}); err != nil {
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

func patchSiteProvider() *contracts.ProviderInput {
	return &contracts.ProviderInput{Provider: model.Provider{ID: "other", Name: "Other", Protocol: model.Chat,
		BaseURL: "https://example.org/v1", Models: []model.Model{{ID: "small", ContextWindow: 8192, MaxOutput: 1024}}}}
}

func TestPatchConfigurationChangesExcludeConversationBodies(t *testing.T) {
	for _, tc := range []struct {
		kind contracts.EventKind
		op   contracts.Operation
		want []contracts.Domain
	}{
		{contracts.EventUserResourcesChanged, contracts.RefreshResources{Action: contracts.ListResources}, []contracts.Domain{contracts.DomainUserResources}},
		{contracts.EventProjectsChanged, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Second"}}, []contracts.Domain{contracts.DomainProjects}},
		{contracts.EventStorageChanged, contracts.ChangeStorage{Path: t.TempDir()}, []contracts.Domain{contracts.DomainRuntime}},
		{contracts.EventProviderConfigurationChanged, contracts.SaveProvider{Provider: patchSiteProvider()}, []contracts.Domain{contracts.DomainCustomProviders, contracts.DomainModels, contracts.DomainProviders, contracts.DomainModelCatalog, contracts.DomainSettings, contracts.DomainProjects, contracts.DomainUserResources}},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			core := patchSitesFixture(t)
			event, bytes, whole := patchSiteFrame(t, core, tc.kind, func() {
				if err := tc.op.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
			})
			expectDomains(t, event, tc.want)
			checkPatchSiteBudget(t, string(tc.kind), bytes, whole)
		})
	}
}
