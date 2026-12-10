package engine

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestFileSubagentProjectionSeparatesFileBodyAndSettingsModel(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()

	writePluginFile(t, core.storage.ConfigDirectory(), "agents/global-review.md", "---\nname: global-review\ndescription: Global reviewer\nmodel: fable\neffort: high\n---\nFILE BODY")
	writePluginFile(t, project, ".agents/agents/project-review.md", "---\nname: project-review\ndescription: Project reviewer\n---\nPROJECT BODY")

	core.mu.Lock()
	core.state.VirtualRoutes = contracts.BuiltinVirtualRoutes()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "global-review", Name: "Global override", Description: "Settings only",
		Model: &contracts.ModelSelection{ModelID: "virtual:fable", Reasoning: "low"}, ModelSet: true,
		ModelSource: contracts.SubagentModelSourceSettings,
	}}
	core.mu.Unlock()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "resource.refresh", ProjectID: "project"}); err != nil {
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
		global.Model == nil || global.Model.ModelID != "virtual:fable" || global.Model.Reasoning != "low" ||
		global.FileModel == nil || global.FileModel.ModelID != "fable" || global.ModelStatus != contracts.SubagentModelStatusResolved {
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

func TestFileSubagentProjectionRecoversSameNameRoute(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()
	writePluginFile(t, project, ".agents/agents/review.md", "---\nname: review\ndescription: Review\nmodel: daily\n---\nBODY")

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.state.VirtualRoutes = contracts.BuiltinVirtualRoutes()
	core.mu.Unlock()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "resource.refresh", ProjectID: "project"}); err != nil {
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
		t.Fatalf("missing route projection = %+v", missing)
	}

	core.mu.Lock()
	core.state.VirtualRoutes = append(core.state.VirtualRoutes, contracts.VirtualRoute{ID: "daily", Name: "daily", Members: []contracts.VirtualRouteMember{{ModelID: "provider/model"}}})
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
	if recovered.ID == "" || recovered.FileModel == nil || recovered.FileModel.ModelID != "daily" || recovered.ModelStatus != contracts.SubagentModelStatusResolved {
		t.Fatalf("same-name route did not recover file declaration: %+v", recovered)
	}
	if filepath.Clean(recovered.SourcePath) != filepath.Join(project, ".agents", "agents", "review.md") {
		t.Fatalf("project source path = %q", recovered.SourcePath)
	}
}

func TestFileSubagentModelSettingsNotifyExistingSubscribers(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	core := openStorageTestCore(t, home)
	defer core.Close()
	writePluginFile(t, project, ".agents/agents/review.md", "---\nname: review\ndescription: Review changes\nmodel: mini\n---\nBODY")

	core.mu.Lock()
	core.state.Projects = append(core.state.Projects, contracts.Project{ID: "project", Path: project})
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "current", DeviceID: "local", CWD: project, UpdatedAt: time.Now()})
	core.state.VirtualRoutes = append(contracts.BuiltinVirtualRoutes(), contracts.VirtualRoute{
		ID: "mini", Name: "mini", Members: []contracts.VirtualRouteMember{{ModelID: "provider/model"}},
	})
	core.mu.Unlock()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "resource.refresh", ProjectID: "project"}); err != nil {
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
		if nextEvent(events).Snapshot == nil {
			t.Fatal("subscriber did not receive its initial snapshot")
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
			if event.Kind != "user.resources.changed" || event.Snapshot == nil {
				t.Fatalf("file-agent settings change published the wrong frame: %+v", event)
			}
			profile := find(*event.Snapshot)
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
		Model: &contracts.ModelSelection{ModelID: "virtual:opus"}, ModelSet: true,
		ModelSource: contracts.SubagentModelSourceSettings,
	}}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("virtual:opus", contracts.SubagentModelSourceSettings, true)

	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = nil
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("mini", contracts.SubagentModelSourceFile, false)

	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = []contracts.SubagentProfile{{
		ID: "review", Name: "review", Description: "Review changes",
		ModelSet: true, ModelSource: contracts.SubagentModelSourceSettings,
	}}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	checkModel("", contracts.SubagentModelSourceSettings, true)

	state.Settings.Appearance.Mode = "dark"
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	for _, events := range subscribers {
		event := nextEvent(events)
		if event.Kind != "settings.changed" || event.Patch == nil || event.Snapshot != nil {
			t.Fatalf("changing the theme sent the wrong settings frame: %+v", event)
		}
	}
}
