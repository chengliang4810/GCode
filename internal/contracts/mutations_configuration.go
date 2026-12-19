package contracts

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/model"
)

type ConfigurationMutations interface {
	UpdateSettings(context.Context, UpdateSettings) error
	SaveProvider(context.Context, SaveProvider) error
	DeleteProvider(context.Context, DeleteProvider) error
	TestProvider(context.Context, TestProvider) error
	FetchProviderModels(context.Context, FetchProviderModels) error
	ReorderProvider(context.Context, ReorderProvider) error
	ChangeStorage(context.Context, ChangeStorage) error
	RefreshModelCatalog(context.Context, RefreshModelCatalog) error
	RenameDevice(context.Context, RenameDevice) error
	ChangeBackground(context.Context, ChangeBackground) error
	RunAutomation(context.Context, RunAutomation) error
	EditAutomation(context.Context, EditAutomation) error
	RefreshResources(context.Context, RefreshResources) error
	EditResource(context.Context, EditResource) error
}

type UpdateSettings struct {
	Settings *Settings `json:"settings,omitempty"`
	ID       string    `json:"id,omitempty"`
}

func (c UpdateSettings) Apply(ctx context.Context, to Mutations) error {
	return to.UpdateSettings(ctx, c)
}

func (c UpdateSettings) Clone() UpdateSettings {
	if c.Settings != nil {
		v := *c.Settings
		v.Shortcuts = slices.Clone(v.Shortcuts)
		v.Subagents = CloneSubagentProfiles(v.Subagents)
		v.Hooks = CloneHookRules(v.Hooks)
		v.ModelPicker.Selections = maps.Clone(v.ModelPicker.Selections)
		v.WorkspaceLayouts = CloneWorkspaceLayouts(v.WorkspaceLayouts)
		c.Settings = &v
	}
	return c
}

func (c UpdateSettings) Freeze() Operation { return c.Clone() }

func (c UpdateSettings) Validate() error {
	if c.Settings == nil {
		return errors.New("settings payload is required")
	}
	return c.Settings.Validate()
}

type SaveProvider struct {
	Provider *ProviderInput `json:"provider,omitempty"`
	ID       string         `json:"id,omitempty"`
	Version  uint64         `json:"version,omitempty"`
}

func (c SaveProvider) Apply(ctx context.Context, to Mutations) error { return to.SaveProvider(ctx, c) }

func (c SaveProvider) Clone() SaveProvider {
	c.Provider = copyPointer(c.Provider)
	if c.Provider != nil {
		c.Provider.Provider = model.CloneProvider(c.Provider.Provider)
	}
	return c
}

func (c SaveProvider) Freeze() Operation { return c.Clone() }

func (c SaveProvider) Validate() error {
	if c.Provider == nil {
		return errors.New("provider configuration is required")
	}
	return c.Provider.Provider.Validate()
}

type DeleteProvider struct {
	ID      string `json:"id,omitempty"`
	Version uint64 `json:"version,omitempty"`
}

func (c DeleteProvider) Apply(ctx context.Context, to Mutations) error {
	return to.DeleteProvider(ctx, c)
}

func (c DeleteProvider) Freeze() Operation { return c }

func (c DeleteProvider) Validate() error {
	if c.ID == "" {
		return errors.New("provider ID is required")
	}
	return nil
}

type TestProvider struct {
	ID string `json:"id,omitempty"`
}

func (c TestProvider) Apply(ctx context.Context, to Mutations) error { return to.TestProvider(ctx, c) }

func (c TestProvider) Freeze() Operation { return c }

func (c TestProvider) Validate() error {
	if c.ID == "" {
		return errors.New("provider ID is required")
	}
	return nil
}

type FetchProviderModels struct {
	ID string `json:"id,omitempty"`
}

func (c FetchProviderModels) Apply(ctx context.Context, to Mutations) error {
	return to.FetchProviderModels(ctx, c)
}

func (c FetchProviderModels) Freeze() Operation { return c }

func (c FetchProviderModels) Validate() error {
	if c.ID == "" {
		return errors.New("provider ID is required")
	}
	return nil
}

type ReorderProviderAction uint8

const (
	MoveProvider ReorderProviderAction = iota + 1
	MoveModel
)

type ReorderProvider struct {
	Action  ReorderProviderAction `json:"-"`
	ID      string                `json:"id,omitempty"`
	Reorder *ReorderInput         `json:"reorder,omitempty"`
}

func (c ReorderProvider) Apply(ctx context.Context, to Mutations) error {
	return to.ReorderProvider(ctx, c)
}

func (c ReorderProvider) Clone() ReorderProvider {
	c.Reorder = copyPointer(c.Reorder)
	return c
}

func (c ReorderProvider) Freeze() Operation { return c.Clone() }

func (c ReorderProvider) Validate() error {
	switch c.Action {
	case MoveProvider:
		if c.Reorder == nil {
			return errors.New("reorder payload is required")
		}
		return c.Reorder.Validate(ProviderOrder)
	case MoveModel:
		if c.Reorder == nil {
			return errors.New("reorder payload is required")
		}
		return c.Reorder.Validate(ProviderModelOrder)
	}
	return errors.New("unknown reorder provider action")
}

type ChangeStorage struct {
	Path string `json:"path,omitempty"`
}

func (c ChangeStorage) Apply(ctx context.Context, to Mutations) error {
	return to.ChangeStorage(ctx, c)
}

func (c ChangeStorage) Freeze() Operation { return c }

func (c ChangeStorage) Validate() error {
	if c.Path == "" {
		return errors.New("data directory is required")
	}
	return nil
}

type RefreshModelCatalog struct {
}

func (c RefreshModelCatalog) Apply(ctx context.Context, to Mutations) error {
	return to.RefreshModelCatalog(ctx, c)
}

func (c RefreshModelCatalog) Freeze() Operation { return c }

type RenameDevice struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

func (c RenameDevice) Apply(ctx context.Context, to Mutations) error { return to.RenameDevice(ctx, c) }

func (c RenameDevice) Freeze() Operation { return c }

func (c RenameDevice) Validate() error {
	if c.ID == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("device and name are required")
	}
	return nil
}

type BackgroundAction uint8

const (
	InstallBackground BackgroundAction = iota + 1
	AdjustBackground
	RemoveBackground
)

type ChangeBackground struct {
	Action     BackgroundAction      `json:"-"`
	Path       string                `json:"path,omitempty"`
	Adjustment *BackgroundAdjustment `json:"adjustment,omitempty"`
}

func (c ChangeBackground) Apply(ctx context.Context, to Mutations) error {
	return to.ChangeBackground(ctx, c)
}

func (c ChangeBackground) Clone() ChangeBackground {
	c.Adjustment = copyPointer(c.Adjustment)
	return c
}

func (c ChangeBackground) Freeze() Operation { return c.Clone() }

func (c ChangeBackground) Validate() error {
	switch c.Action {
	case InstallBackground:
		if c.Path == "" {
			return errors.New("image path is required")
		}
		return nil
	case AdjustBackground:
		if c.Path == "" || c.Adjustment == nil {
			return errors.New("current background and adjustment are required")
		}
		return nil
	case RemoveBackground:
		return nil
	}
	return errors.New("unknown background action")
}

type RunAutomation struct {
	ID string `json:"id,omitempty"`
}

func (c RunAutomation) Apply(ctx context.Context, to Mutations) error {
	return to.RunAutomation(ctx, c)
}

func (c RunAutomation) Freeze() Operation { return c }

func (c RunAutomation) Validate() error {
	if c.ID == "" {
		return errors.New("automation ID is required")
	}
	return nil
}

type EditAutomationAction uint8

const (
	SaveAutomation EditAutomationAction = iota + 1
	ToggleAutomation
	DeleteAutomation
)

type EditAutomation struct {
	Action     EditAutomationAction `json:"-"`
	Automation *Automation          `json:"automation,omitempty"`
	ID         string               `json:"id,omitempty"`
	Enabled    bool                 `json:"enabled"`
}

func (c EditAutomation) Apply(ctx context.Context, to Mutations) error {
	return to.EditAutomation(ctx, c)
}

func (c EditAutomation) Clone() EditAutomation {
	c.Automation = copyPointer(c.Automation)
	return c
}

func (c EditAutomation) Freeze() Operation { return c.Clone() }

func (c EditAutomation) Validate() error {
	switch c.Action {
	case SaveAutomation:
		if c.Automation == nil {
			return errors.New("automation payload is required")
		}
		return nil
	case ToggleAutomation, DeleteAutomation:
		if c.ID == "" || c.Automation != nil {
			return errors.New("automation ID is required")
		}
		return nil
	}
	return errors.New("unknown edit automation action")
}

type RefreshResourcesAction uint8

const (
	ListResources RefreshResourcesAction = iota + 1
	ListFileAgents
)

type RefreshResources struct {
	Action    RefreshResourcesAction `json:"-"`
	ProjectID string                 `json:"projectId,omitempty"`
	SessionID string                 `json:"sessionId,omitempty"`
}

func (c RefreshResources) Apply(ctx context.Context, to Mutations) error {
	return to.RefreshResources(ctx, c)
}

func (c RefreshResources) Freeze() Operation { return c }

func (c RefreshResources) TargetSessionID() string { return c.SessionID }

func (c RefreshResources) Validate() error {
	switch c.Action {
	case ListResources, ListFileAgents:
		return nil
	}
	return errors.New("unknown refresh resources action")
}

type EditResourceAction uint8

const (
	SaveMCP EditResourceAction = iota + 1
	ToggleGlobalAgent
	DeleteMCP
	ToggleMCP
	TestMCP
	ToggleGlobalAgents
	ToggleSkillRoot
	ToggleHookRoot
	ToggleMCPProject
)

type EditResource struct {
	Action    EditResourceAction `json:"-"`
	Resource  *ResourceInput     `json:"resource,omitempty"`
	ID        string             `json:"id,omitempty"`
	Enabled   bool               `json:"enabled"`
	Path      string             `json:"path,omitempty"`
	ProjectID string             `json:"projectId,omitempty"`
	SessionID string             `json:"sessionId,omitempty"`
}

func (c EditResource) Apply(ctx context.Context, to Mutations) error { return to.EditResource(ctx, c) }

func (c EditResource) Clone() EditResource {
	c.Resource = c.Resource.Clone()
	return c
}

func (c EditResource) Freeze() Operation { return c.Clone() }

func (c EditResource) TargetSessionID() string { return c.SessionID }

func (c EditResource) Validate() error {
	switch c.Action {
	case SaveMCP:
		if c.Resource == nil || c.Resource.MCP == nil {
			return errors.New("MCP server payload is required")
		}
		return nil
	case ToggleGlobalAgent, DeleteMCP, ToggleMCP, TestMCP:
		if c.ID == "" || c.Resource != nil {
			return errors.New("resource ID and no resource payload are required")
		}
		return nil
	case ToggleGlobalAgents:
		if c.Resource != nil || c.ID != "" {
			return errors.New("global resource loading does not accept an ID or payload")
		}
		return nil
	case ToggleSkillRoot, ToggleHookRoot, ToggleMCPProject:
		if !filepath.IsAbs(c.Path) || c.Resource != nil || c.ID != "" {
			return errors.New("an absolute resource directory is required")
		}
		return nil
	}
	return errors.New("unknown edit resource action")
}
