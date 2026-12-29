package host

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/projection"
	"gcode/internal/resources"
	"gcode/internal/session/delegation"
)

func TestFileSubagentProjectionMatchesPreparedDelegationBySource(t *testing.T) {
	home, project, runtime := t.TempDir(), t.TempDir(), t.TempDir()
	core := openStorageTestCore(t, home)
	defer func() { _ = core.Close() }()
	root := core.storage.ConfigDirectory()
	writeAgentFile(t, root, "agents/reviewer.md", "---\nname: reviewer\ndescription: Global\nmodel: p/global\n---\nGLOBAL")
	writeAgentFile(t, project, ".gcode/agents/reviewer.md", "---\nname: reviewer\ndescription: Project\nmodel: p/project\n---\nPROJECT")
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
		t.Fatal(err)
	}
	provider := model.Provider{ID: "p", Name: "Reviews", Protocol: model.Chat, BaseURL: "https://example.test/v1",
		Models: []model.Model{{ID: "global"}, {ID: "project"}, {ID: "manual"}, {ID: "parent"}}}
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	projectID := state.Projects[0].ID
	save := func(overrides ...contracts.SubagentProfile) {
		t.Helper()
		settings := currentSettings(t, core)
		settings.Subagents = overrides
		if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id, cwd string, source contracts.SubagentProfileSource, modelSource contracts.SubagentModelSource, want string) {
		t.Helper()
		if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListFileAgents, ProjectID: id}); err != nil {
			t.Fatal(err)
		}
		s, err := core.Snapshot(t.Context())
		if err != nil || len(s.UserResources.FileAgents) != 1 {
			t.Fatalf("discovery: %v, %+v", err, s.UserResources.FileAgents)
		}
		projected := s.UserResources.FileAgents[0]
		prepared, err := resources.Prepare(root, runtime, cwd, "review", s.Settings.Subagents)
		if err != nil {
			t.Fatal(err)
		}
		batch, err := delegation.Parse([]byte(`{"agent":"reviewer","task":"Review"}`), prepared.Profiles)
		if err != nil {
			t.Fatal(err)
		}
		parent := contracts.ModelSelection{ModelID: "p/parent", Reasoning: "high"}
		task := batch.Tasks[0]
		got := task.Selection(parent)
		display := (delegation.Task{Profile: projected}).Selection(parent)
		if projected.Source != source || projected.ModelSource != modelSource || task.Profile.Source != source ||
			task.Profile.ModelSource != modelSource || got != display || got.ModelID != want ||
			(want == parent.ModelID && (got != parent || projected.ModelStatus != contracts.SubagentModelStatusInherit)) ||
			(want != parent.ModelID && projected.ModelStatus != contracts.SubagentModelStatusResolved) {
			t.Fatalf("want %s %s %s, projection %+v, prepared %+v, delegation %+v", source, modelSource, want, projected, task.Profile, got)
		}
	}
	const global, local = contracts.SubagentProfileSourceGlobal, contracts.SubagentProfileSourceProject
	const manual, file = contracts.SubagentModelSourceSettings, contracts.SubagentModelSourceFile
	override := contracts.SubagentProfile{ID: "reviewer", Name: "Reviewer", Description: "Review", Source: global,
		ModelSource: manual, ModelSet: true, Model: &contracts.ModelSelection{ModelID: "p/manual"}}
	save(override)
	check("", "", global, manual, "p/manual")
	check(projectID, project, local, file, "p/project")
	override.Model = nil
	save(override)
	check(projectID, project, local, file, "p/project")
	check("", "", global, manual, "p/parent")
	projectOverride := override
	projectOverride.Source, projectOverride.Model = local, &contracts.ModelSelection{ModelID: "p/manual"}
	save(override, projectOverride)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	check(projectID, project, local, manual, "p/manual")
	check("", "", global, manual, "p/parent")
	override.Source = ""
	save(override)
	check(projectID, project, local, manual, "p/parent")
	check("", "", global, manual, "p/parent")
}

func TestFileSubagentProjectionSeparatesFileBodyAndSettingsModel(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()

	writeAgentFile(t, core.storage.ConfigDirectory(), "agents/global-review.md", "---\nname: global-review\ndescription: Global reviewer\nmodel: provider/fable\neffort: high\n---\nFILE BODY")
	writeAgentFile(t, project, ".gcode/agents/project-review.md", "---\nname: project-review\ndescription: Project reviewer\n---\nPROJECT BODY")

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.state.Models = append(core.state.Models, contracts.Model{ID: "provider/fable"})
	core.state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "global-review", Name: "Global override", Description: "Settings only",
		Model: &contracts.ModelSelection{ModelID: "provider/fable", Reasoning: "low"}, ModelSet: true,
		ModelSource: contracts.SubagentModelSourceSettings,
	}}
	core.mu.Unlock()
	if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources, ProjectID: "project"}); err != nil {
		t.Fatal(err)
	}

	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	find := func(id string) contracts.SubagentProfile {
		t.Helper()
		for _, profile := range snapshot.UserResources.FileAgents {
			if profile.ID == id {
				return profile
			}
		}
		t.Fatalf("file agent %q missing from projection: %+v", id, snapshot.UserResources.FileAgents)
		return contracts.SubagentProfile{}
	}
	global := find("global-review")
	if global.Prompt != "" || global.Description != "Global reviewer" || global.ModelSource != contracts.SubagentModelSourceSettings ||
		global.Model == nil || global.Model.ModelID != "provider/fable" || global.Model.Reasoning != "low" ||
		global.FileModel == nil || global.FileModel.ModelID != "provider/fable" || global.ModelStatus != contracts.SubagentModelStatusResolved {
		t.Fatalf("settings overlay changed file projection: %+v", global)
	}
	projectProfile := find("project-review")
	if projectProfile.Prompt != "" || projectProfile.Source != contracts.SubagentProfileSourceProject ||
		projectProfile.ModelStatus != contracts.SubagentModelStatusInherit {
		t.Fatalf("current project profile projection = %+v", projectProfile)
	}
	if !slices.ContainsFunc(snapshot.UserResources.FileAgents, func(profile contracts.SubagentProfile) bool {
		return profile.Source == contracts.SubagentProfileSourceGlobal
	}) {
		t.Fatal("global file profile was not retained alongside current project profiles")
	}
}

func TestFileSubagentProjectionRecoversConfiguredModel(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()
	writeAgentFile(t, project, ".gcode/agents/review.md", "---\nname: review\ndescription: Review\nmodel: provider/model\n---\nBODY")

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.mu.Unlock()
	if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources, ProjectID: "project"}); err != nil {
		t.Fatal(err)
	}
	first, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var missing contracts.SubagentProfile
	for _, profile := range first.UserResources.FileAgents {
		if profile.ID == "review" {
			missing = profile
			break
		}
	}
	if missing.ID == "" || missing.ModelStatus != contracts.SubagentModelStatusMissing {
		t.Fatalf("missing model projection = %+v", missing)
	}

	core.mu.Lock()
	core.state.Models = append(core.state.Models, contracts.Model{ID: "provider/model"})
	core.mu.Unlock()
	second, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var recovered contracts.SubagentProfile
	for _, profile := range second.UserResources.FileAgents {
		if profile.ID == "review" {
			recovered = profile
			break
		}
	}
	if recovered.ID == "" || recovered.FileModel == nil || recovered.FileModel.ModelID != "provider/model" || recovered.ModelStatus != contracts.SubagentModelStatusResolved {
		t.Fatalf("provider model did not recover file declaration: %+v", recovered)
	}
	if filepath.Clean(recovered.SourcePath) != filepath.Join(project, ".gcode", "agents", "review.md") {
		t.Fatalf("project source path = %q", recovered.SourcePath)
	}
}

func TestFileSubagentModelSettingsNotifyExistingSubscribers(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()
	writeAgentFile(t, project, ".gcode/agents/review.md", "---\nname: review\ndescription: Review changes\nmodel: provider/model\n---\nBODY")

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.state.Models = append(core.state.Models, contracts.Model{ID: "provider/model"})
	core.publishCatalogLocked()
	core.mu.Unlock()
	if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources, ProjectID: "project"}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subscribers := []<-chan contracts.Event{first, second}
	nextEvent := func(events <-chan contracts.Event) contracts.Event {
		t.Helper()
		select {
		case event := <-events:
			return event
		case <-time.After(5 * time.Second):
			t.Fatal("subscriber did not receive the expected event")
			return contracts.Event{}
		}
	}
	for _, events := range subscribers {
		initial := nextEvent(events).Snapshot
		if initial == nil {
			t.Fatal("subscriber did not receive its initial snapshot")
		}
		if initial.ModelCatalog.State != contracts.CatalogReady {
			t.Fatalf("subscriber received an unsettled catalog: %+v", initial.ModelCatalog)
		}
	}

	find := func(snapshot contracts.Snapshot) contracts.SubagentProfile {
		t.Helper()
		for _, profile := range snapshot.UserResources.FileAgents {
			if profile.ID == "review" {
				return profile
			}
		}
		t.Fatalf("file agent review missing from event snapshot: %+v", snapshot.UserResources.FileAgents)
		return contracts.SubagentProfile{}
	}
	checkModel := func(id string, source contracts.SubagentModelSource, modelSet bool) {
		t.Helper()
		for _, events := range subscribers {
			event := nextEvent(events)
			if event.Kind != contracts.EventSubagentSettingsChanged || event.Snapshot != nil || !event.Replaces(contracts.DomainSettings) || !event.Replaces(contracts.DomainUserResources) {
				t.Fatalf("file-agent settings change published the wrong frame: %+v", event)
			}
			snapshot, changed, err := projection.FoldEvent(contracts.Snapshot{}, event)
			if !changed || err != nil {
				t.Fatalf("apply file-agent settings: changed=%t err=%v", changed, err)
			}
			profile := find(snapshot)
			correctModel := profile.Model == nil && id == "" || profile.Model != nil && profile.Model.ModelID == id
			if !correctModel || profile.ModelSource != source || profile.ModelSet != modelSet {
				t.Fatalf("want model %q from %q, set=%t; subscriber received %+v", id, source, modelSet, profile)
			}
		}
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "review", Name: "review", Description: "Review changes",
		Model: &contracts.ModelSelection{ModelID: "provider/opus"}, ModelSet: true,
		ModelSource: contracts.SubagentModelSourceSettings,
	}}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("provider/opus", contracts.SubagentModelSourceSettings, true)

	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = nil
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("provider/model", contracts.SubagentModelSourceFile, false)

	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "review", Name: "review", Description: "Review changes",
		ModelSet: true, ModelSource: contracts.SubagentModelSourceSettings,
	}}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("", contracts.SubagentModelSourceSettings, true)

	state.Settings = currentSettings(t, core)
	state.Settings.Appearance.Mode = "dark"
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	for _, events := range subscribers {
		event := nextEvent(events)
		if event.Kind != "settings.changed" || event.Update == nil || event.Snapshot != nil {
			t.Fatalf("changing the theme sent the wrong settings frame: %+v", event)
		}
	}
}
