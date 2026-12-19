package contracts

import (
	"errors"
	"slices"
	"strings"
)

// commandPayloads is the bit set of typed payload fields a Command accepts.
type commandPayloads uint32

const (
	payloadAutomation commandPayloads = 1 << iota
	payloadQuestionAnswers
	payloadPlugin
	payloadResource
	payloadGoal
	payloadGoalEdit
	payloadProvider
	payloadReorder
	payloadGit
	payloadProjectCreate
	payloadIntegration
	payloadAdjustment
	payloadTerminalSize
	payloadSend
	payloadSettings
	payloadSession
	payloadCheckout
)

// CommandSpec is one row of the single command metadata table: accepted typed
// payloads, payload validation, the transaction-tail event kind, and the
// snapshot domains that event patches.
type CommandSpec struct {
	Kind         string
	Event        string
	EventSession bool
	Domains      []PatchDomain

	payload   commandPayloads
	requestID bool
	validate  func(Command) error
}

var (
	domainsSessions       = []PatchDomain{DomainSessions}
	domainsSessionsMsg    = []PatchDomain{DomainSessions, DomainMessages}
	domainsSessionsQueue  = []PatchDomain{DomainSessions, DomainQueue}
	domainsSessionsDelete = []PatchDomain{DomainSessions, DomainMessages, DomainRuns, DomainChanges, DomainQueue}
	domainsGroups         = []PatchDomain{DomainSessionGroups, DomainSessions}
	domainsQueue          = []PatchDomain{DomainQueue, DomainSessions, DomainMessages, DomainRuns}
	domainsSettings       = []PatchDomain{DomainSettings}
	domainsDevices        = []PatchDomain{DomainDevices}
)

// commandSpecs lists every accepted command exactly once. Event is the kind
// published by executeCommand's shared tail (empty when the handler publishes
// its own events); Domains is non-nil only when that event is patched.
var commandSpecs = []CommandSpec{
	// Automation
	{Kind: "automation.save", payload: payloadAutomation, validate: commandValidateAutomationSave},
	{Kind: "automation.run", validate: commandValidateAutomationID},
	{Kind: "automation.toggle", validate: commandValidateAutomationID},
	{Kind: "automation.delete", validate: commandValidateAutomationID},

	// Questions
	{Kind: "request.answer", payload: payloadQuestionAnswers, validate: commandRequireID, Event: "state.changed"},

	// Plugins
	{Kind: "plugins.source.refresh-all", validate: commandValidatePluginRefreshAll},
	{Kind: "plugins.source.save", payload: payloadPlugin, validate: commandValidatePluginSourceSave},
	{Kind: "plugins.install", payload: payloadPlugin, validate: commandValidatePluginInstall},
	{Kind: "plugins.configure", payload: payloadPlugin, validate: commandValidatePluginConfigure},
	{Kind: "plugins.component.toggle", validate: commandValidatePluginComponentToggle},
	{Kind: "plugins.source.remove", validate: commandValidatePluginIDOnly},
	{Kind: "plugins.source.refresh", validate: commandValidatePluginIDOnly},
	{Kind: "plugins.enable", validate: commandValidatePluginIDOnly},
	{Kind: "plugins.disable", validate: commandValidatePluginIDOnly},
	{Kind: "plugins.update", validate: commandValidatePluginIDOnly},
	{Kind: "plugins.uninstall", validate: commandValidatePluginIDOnly},

	// Reorder commands (payload ReorderInput)
	{Kind: "provider.reorder", payload: payloadReorder, validate: commandValidateReorder, Event: "state.changed"},
	{Kind: "provider.models.reorder", payload: payloadReorder, validate: commandValidateReorder, Event: "state.changed"},
	{Kind: "group.reorder", payload: payloadReorder, validate: commandValidateReorder, Event: "session.groups.changed", Domains: domainsGroups},
	{Kind: "session.reorder", payload: payloadReorder, validate: commandValidateReorder, Event: "session.edited", Domains: domainsSessionsQueue},
	{Kind: "session.project.reorder", payload: payloadReorder, validate: commandValidateReorder, Event: "state.changed"},
	{Kind: "queue.move", payload: payloadReorder, validate: commandValidateReorder, Event: "queue.changed", Domains: domainsQueue},

	// Skills, commands and MCP user resources
	{Kind: "resource.skill.preview", payload: payloadResource, validate: commandValidateResourcePreview},
	{Kind: "resource.skill.save", payload: payloadResource, validate: commandValidateResourceSkillSave},
	{Kind: "resource.skill.import", payload: payloadResource, validate: commandValidateResourceSkillImport},
	{Kind: "resource.command.save", payload: payloadResource, validate: commandValidateResourceCommandSave},
	{Kind: "resource.mcp.save", payload: payloadResource, validate: commandValidateResourceMCPSave},
	{Kind: "resource.skill.delete", validate: commandValidateResourceIDOnly},
	{Kind: "resource.skill.toggle", validate: commandValidateResourceIDOnly},
	{Kind: "resource.command.delete", validate: commandValidateResourceIDOnly},
	{Kind: "resource.command.toggle", validate: commandValidateResourceIDOnly},
	{Kind: "resource.global-skill.toggle", validate: commandValidateResourceIDOnly},
	{Kind: "resource.global-agent.toggle", validate: commandValidateResourceIDOnly},
	{Kind: "resource.mcp.delete", validate: commandValidateResourceIDOnly},
	{Kind: "resource.mcp.toggle", validate: commandValidateResourceIDOnly},
	{Kind: "resource.mcp.test", validate: commandValidateResourceIDOnly},
	{Kind: "resource.global-skills.toggle", validate: commandValidateResourceGlobalToggle},
	{Kind: "resource.global-agents.toggle", validate: commandValidateResourceGlobalToggle},
	{Kind: "resource.refresh", validate: commandValidateResourceRefresh},
	{Kind: "resource.fileAgents.list", validate: commandValidateResourceRefresh},

	// Goal mode
	{Kind: "goal.edit", payload: payloadGoalEdit, validate: commandValidateGoalEdit},
	{Kind: "goal.set", payload: payloadGoal, validate: commandValidateGoalSet},
	{Kind: "goal.replace", payload: payloadGoal, validate: commandValidateGoalSet},
	{Kind: "goal.pause", validate: commandValidateGoalLifecycle},
	{Kind: "goal.resume", validate: commandValidateGoalLifecycle},
	{Kind: "goal.clear", validate: commandValidateGoalLifecycle},

	// Providers and storage
	{Kind: "provider.save", payload: payloadProvider, validate: commandValidateProviderSave, Event: "state.changed"},
	{Kind: "provider.delete", validate: commandValidateProviderID, Event: "state.changed"},
	{Kind: "provider.test", validate: commandValidateProviderID},
	{Kind: "provider.models.fetch", validate: commandValidateProviderID},
	{Kind: "storage.change", validate: commandValidateStorageChange},
	{Kind: "catalog.retry", Event: "state.changed"},

	// Session groups
	{Kind: "group.create", validate: commandValidateGroupCreate, Event: "session.groups.changed", Domains: domainsGroups},
	{Kind: "group.rename", validate: commandValidateGroupRename, Event: "session.groups.changed", Domains: domainsGroups},
	{Kind: "group.delete", validate: commandValidateGroupID, Event: "session.groups.changed", Domains: domainsGroups},

	// Sessions
	{Kind: "session.create", requestID: true, Event: "session.created", EventSession: true, Domains: domainsSessions},
	{Kind: "session.branch", payload: payloadCheckout, requestID: true, validate: commandValidateSessionBranch, Event: "state.changed"},
	{Kind: "session.sidechat", requestID: true, validate: commandValidateSessionParent, Event: "session.forked", Domains: domainsSessionsMsg},
	{Kind: "session.update", payload: payloadSession, validate: commandValidateSessionUpdate, Event: "session.edited", EventSession: true, Domains: domainsSessionsQueue},
	{Kind: "session.acknowledge", validate: commandRequireSessionID, Event: "session.edited", EventSession: true, Domains: domainsSessionsQueue},
	{Kind: "session.archive", validate: commandRequireID, Event: "session.edited", EventSession: true, Domains: domainsSessionsQueue},
	{Kind: "session.pin", validate: commandRequireID},
	{Kind: "session.rename", validate: commandRequireID},
	{Kind: "session.delete", validate: commandRequireID, Event: "session.deleted", Domains: domainsSessionsDelete},
	{Kind: "session.storage.retry", validate: commandRequireSessionID, Event: "state.changed"},

	// Projects and settings
	{Kind: "project.create", payload: payloadProjectCreate, Event: "state.changed"},
	{Kind: "project.rename", validate: commandValidateProjectRename, Event: "state.changed"},
	{Kind: "project.delete", validate: commandValidateProjectID, Event: "state.changed"},
	{Kind: "project.files.refresh", validate: commandValidateProjectID, Event: "state.changed"},
	{Kind: "settings.update", payload: payloadSettings, validate: commandValidateSettingsUpdate, Event: "settings.changed", Domains: domainsSettings},

	// Background appearance
	{Kind: "background.install", validate: commandValidateBackgroundInstall},
	{Kind: "background.remove"},
	{Kind: "background.adjust", payload: payloadAdjustment, validate: commandValidateBackgroundAdjust},

	// Messages, queues, terminals, files, tasks and devices
	{Kind: "message.send", payload: payloadSend},
	{Kind: "message.stop", validate: commandRequireSessionID},
	{Kind: "message.retry", validate: commandRequireSessionID},
	{Kind: "queue.remove", validate: commandRequireID, Event: "queue.changed", Domains: domainsQueue},
	{Kind: "queue.steer", validate: commandRequireID, Event: "queue.changed", Domains: domainsQueue},
	{Kind: "queue.send", validate: commandRequireID},
	{Kind: "terminal.create"},
	{Kind: "terminal.close", validate: commandRequireID},
	{Kind: "terminal.input", validate: commandRequireID},
	{Kind: "terminal.resize", payload: payloadTerminalSize, validate: commandRequireID},
	{Kind: "terminal.clear", validate: commandRequireID},
	{Kind: "file.open", validate: commandRequireID, Event: "state.changed"},
	{Kind: "file.save", validate: commandRequireID, Event: "state.changed"},
	{Kind: "file.create", Event: "state.changed"},
	{Kind: "file.rename", validate: commandRequireID, Event: "state.changed"},
	{Kind: "file.delete", validate: commandRequireID, Event: "state.changed"},
	{Kind: "task.stop", validate: commandValidateTaskStop},
	{Kind: "attachment.release", validate: commandRequireID},
	{Kind: "device.toggle", validate: commandRequireID},
	{Kind: "provider.toggle", validate: commandRequireID},
	{Kind: "provider.connect", validate: commandRequireID},

	// Git
	{Kind: "git.refs.load", payload: payloadGit, validate: commandValidateGit},
	{Kind: "git.ref.switch", payload: payloadGit, validate: commandValidateGit},

	// Integrations (provider/cloud/billing login and lifecycle)
	{Kind: "provider.enable", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.install", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.install.cancel", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.update", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.update.cancel", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.preference", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.accounts.refresh", payload: payloadIntegration, validate: commandValidateIntegrationAccountsRefresh},
	{Kind: "provider.account.switch", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.account.remove", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.login.start", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.login.submit", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.login.cancel", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.login.retry", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.login.poll", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "provider.apiKey.save", payload: payloadIntegration, validate: commandValidateIntegrationProvider},
	{Kind: "providers.refresh", payload: payloadIntegration, Event: "state.changed"},
	{Kind: "device.rename", payload: payloadIntegration, validate: commandValidateIntegrationDeviceRename, Event: "device.changed", Domains: domainsDevices},
	{Kind: "cloud.refresh", payload: payloadIntegration},
	{Kind: "cloud.enable", payload: payloadIntegration},
	{Kind: "cloud.delete", payload: payloadIntegration},
	{Kind: "cloud.retry", payload: payloadIntegration},
	{Kind: "cloud.github.start", payload: payloadIntegration},
	{Kind: "cloud.github.poll", payload: payloadIntegration},
	{Kind: "cloud.github.cancel", payload: payloadIntegration},
	{Kind: "cloud.github.disconnect", payload: payloadIntegration},
	{Kind: "cloud.authorize", payload: payloadIntegration},
	{Kind: "cloud.repositories.refresh", payload: payloadIntegration},
	{Kind: "cloud.repositories.choose", payload: payloadIntegration},
	{Kind: "cloud.usage", payload: payloadIntegration},
	{Kind: "billing.refresh", payload: payloadIntegration},
	{Kind: "billing.subscribe", payload: payloadIntegration},
	{Kind: "billing.buy", payload: payloadIntegration, validate: commandValidateIntegrationBillingBuy},
	{Kind: "billing.manage", payload: payloadIntegration},
	{Kind: "billing.checkout.poll", payload: payloadIntegration},
	{Kind: "billing.checkout.dismiss", payload: payloadIntegration},

	// Themes and host updates
	{Kind: "theme.analyze"},
	{Kind: "theme.import"},
	{Kind: "theme.select", validate: commandValidateThemeID},
	{Kind: "theme.remove", validate: commandValidateThemeID},
	{Kind: "theme.reload", validate: commandValidateThemeID},
	{Kind: "theme.duplicate", validate: commandValidateThemeID},
	{Kind: "cloud.toggle"},
	{Kind: "update.check"},
}

var commandSpecByKind = func() map[string]CommandSpec {
	lookup := make(map[string]CommandSpec, len(commandSpecs))
	for _, spec := range commandSpecs {
		if _, exists := lookup[spec.Kind]; exists {
			panic("duplicate command spec: " + spec.Kind)
		}
		lookup[spec.Kind] = spec
	}
	return lookup
}()

// CommandSpecFor returns the metadata row for one command kind.
func CommandSpecFor(kind string) (CommandSpec, bool) {
	spec, ok := commandSpecByKind[kind]
	return spec, ok
}

// CommandSpecs returns all rows in table order.
func CommandSpecs() []CommandSpec {
	return slices.Clone(commandSpecs)
}

// CommandEvent returns the event kind published by the shared command tail.
// Empty event specs fall back to the catch-all state.changed (matching the
// previous default branch).
func CommandEvent(kind string) string {
	if spec, ok := commandSpecByKind[kind]; ok && spec.Event != "" {
		return spec.Event
	}
	return "state.changed"
}

// CommandEventSession reports whether the tail event carries the command's
// session ID.
func CommandEventSession(kind string) bool {
	spec, ok := commandSpecByKind[kind]
	return ok && spec.EventSession
}

func (c Command) validatePayloads(spec CommandSpec) error {
	if c.Automation != nil && spec.payload&payloadAutomation == 0 {
		return errors.New("automation payload does not match command")
	}
	if c.QuestionAnswers != nil && (spec.payload&payloadQuestionAnswers == 0 || c.Text != "") {
		return errors.New("question answers require a request.answer command without a text payload")
	}
	if c.Plugin != nil && spec.payload&payloadPlugin == 0 {
		return errors.New("plugin payload does not match command")
	}
	if c.Resource != nil && spec.payload&payloadResource == 0 {
		return errors.New("resource payload does not match command")
	}
	if c.Goal != nil && spec.payload&payloadGoal == 0 {
		return errors.New("goal payload does not match command")
	}
	if c.GoalEdit != nil && spec.payload&payloadGoalEdit == 0 {
		return errors.New("goal edit payload does not match command")
	}
	if c.Provider != nil && spec.payload&payloadProvider == 0 {
		return errors.New("provider configuration does not match command")
	}
	if c.Reorder != nil && spec.payload&payloadReorder == 0 {
		return errors.New("reorder payload does not match command")
	}
	if c.Git != nil && spec.payload&payloadGit == 0 {
		return errors.New("git payload does not match command")
	}
	if c.ProjectCreate != nil && spec.payload&payloadProjectCreate == 0 {
		return errors.New("project create payload does not match command")
	}
	if c.Integration != nil && spec.payload&payloadIntegration == 0 {
		return errors.New("integration payload does not match command")
	}
	if c.Adjustment != nil && spec.payload&payloadAdjustment == 0 {
		return errors.New("background adjustment does not match command")
	}
	if c.TerminalSize != nil && spec.payload&payloadTerminalSize == 0 {
		return errors.New("terminal size payload does not match command")
	}
	if c.Send != nil && spec.payload&payloadSend == 0 {
		return errors.New("send payload does not match command")
	}
	if c.Settings != nil && spec.payload&payloadSettings == 0 {
		return errors.New("settings payload does not match command")
	}
	if c.Session != nil && spec.payload&payloadSession == 0 {
		return errors.New("session payload does not match command")
	}
	if c.Checkout != nil && spec.payload&payloadCheckout == 0 {
		return errors.New("checkout payload does not match command")
	}
	return nil
}

// commandAllowsRequestID keeps the request-ID gate limited to the commands that
// reached it in the former switch-chain validator: automation, plugin, resource,
// goal, reorder, git and integration families returned before that check.
func commandAllowsRequestID(spec CommandSpec) bool {
	if spec.requestID {
		return true
	}
	switch {
	case strings.HasPrefix(spec.Kind, "automation."),
		strings.HasPrefix(spec.Kind, "plugins."),
		strings.HasPrefix(spec.Kind, "resource."),
		strings.HasPrefix(spec.Kind, "goal."),
		spec.payload&(payloadReorder|payloadGit|payloadIntegration) != 0:
		return true
	}
	switch spec.Kind {
	case "provider.save", "provider.delete", "provider.test", "provider.models.fetch", "storage.change":
		return true
	}
	return false
}

func commandRequireID(c Command) error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

func commandRequireSessionID(c Command) error {
	if c.SessionID == "" {
		return errors.New("session ID is required")
	}
	return nil
}

func commandValidateAutomationSave(c Command) error {
	if c.Automation == nil {
		return errors.New("automation payload is required")
	}
	return nil
}

func commandValidateAutomationID(c Command) error {
	if c.ID == "" {
		return errors.New("automation ID is required")
	}
	return nil
}

func commandValidateReorder(c Command) error {
	if c.Reorder == nil {
		return errors.New("reorder payload is required")
	}
	return c.Reorder.Validate(c.Kind)
}

func commandValidateGoalEdit(c Command) error {
	if c.SessionID == "" || c.ID == "" || c.GoalEdit == nil {
		return errors.New("a session, goal ID and edit payload are required")
	}
	return c.GoalEdit.Validate()
}

func commandValidateGoalSet(c Command) error {
	if c.SessionID == "" || c.Goal == nil {
		return errors.New("a session and goal payload are required")
	}
	return c.Goal.Validate()
}

func commandValidateGoalLifecycle(c Command) error {
	if c.SessionID == "" || c.ID == "" {
		return errors.New("a session and goal ID are required")
	}
	return nil
}

func commandValidateProviderSave(c Command) error {
	if c.Provider == nil {
		return errors.New("provider configuration is required")
	}
	return c.Provider.Provider.Validate()
}

func commandValidateProviderID(c Command) error {
	if c.ID == "" {
		return errors.New("provider ID is required")
	}
	return nil
}

func commandValidateStorageChange(c Command) error {
	if c.Path == "" {
		return errors.New("data directory is required")
	}
	return nil
}

func commandValidateSessionUpdate(c Command) error {
	if c.Session == nil || c.Session.ID == "" {
		return errors.New("session payload with ID is required")
	}
	return nil
}

func commandValidateSessionParent(c Command) error {
	if c.SessionID == "" && c.ID == "" {
		return errors.New("parent session ID is required")
	}
	return nil
}

func commandValidateSessionBranch(c Command) error {
	if err := commandValidateSessionParent(c); err != nil {
		return err
	}
	if c.Checkout != nil {
		if err := c.Checkout.Validate(); err != nil {
			return err
		}
		if c.Checkout.Kind != CheckoutNew {
			return errors.New("a new conversation branch requires a new checkout")
		}
	}
	return nil
}

func commandValidateTaskStop(c Command) error {
	if c.SessionID == "" || c.ID == "" {
		return errors.New("session ID and task ID are required")
	}
	return nil
}

func commandValidateProjectRename(c Command) error {
	if c.ID == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("project ID and name are required")
	}
	return nil
}

func commandValidateProjectID(c Command) error {
	if c.ID == "" {
		return errors.New("project ID is required")
	}
	return nil
}

func commandValidateBackgroundInstall(c Command) error {
	if c.Path == "" {
		return errors.New("image path is required")
	}
	return nil
}

func commandValidateBackgroundAdjust(c Command) error {
	if c.Path == "" || c.Adjustment == nil {
		return errors.New("current background and adjustment are required")
	}
	return nil
}

func commandValidateGroupCreate(c Command) error {
	if strings.TrimSpace(c.Text) == "" {
		return errors.New("group title is required")
	}
	return nil
}

func commandValidateGroupRename(c Command) error {
	if c.ID == "" {
		return errors.New("group ID is required")
	}
	if strings.TrimSpace(c.Text) == "" {
		return errors.New("group title is required")
	}
	return nil
}

func commandValidateGroupID(c Command) error {
	if c.ID == "" {
		return errors.New("group ID is required")
	}
	return nil
}

func commandValidateThemeID(c Command) error {
	if c.ID == "" {
		return errors.New("theme ID is required")
	}
	return nil
}

func commandValidateGit(c Command) error {
	if c.Git == nil {
		return errors.New("git command requires only its typed git payload")
	}
	return c.Git.Validate(c.Kind)
}

func commandValidateSettingsUpdate(c Command) error {
	if c.Settings == nil {
		return errors.New("settings payload is required")
	}
	if err := ValidateHookRules(c.Settings.Hooks); err != nil {
		return err
	}
	if c.Settings.General.SubagentConcurrency < 0 {
		return errors.New("subagent concurrency cannot be negative")
	}
	if err := ValidateWorktreeBranchPrefix(c.Settings.General.WorktreeBranchPrefix); err != nil {
		return err
	}
	switch c.Settings.General.AutoArchiveAfter {
	case "", "3d", "7d", "14d", "30d":
	default:
		return errors.New("invalid automatic archive interval")
	}
	return ValidateSubagentProfiles(c.Settings.Subagents)
}

func commandValidatePluginRefreshAll(c Command) error {
	if c.ID != "" || c.Plugin != nil {
		return errors.New("refreshing all marketplaces accepts no source ID or payload")
	}
	return nil
}

func commandValidatePluginSourceSave(c Command) error {
	if c.Plugin == nil || c.Plugin.Marketplace == nil || c.Plugin.Install != nil ||
		c.Plugin.Configuration != nil || strings.TrimSpace(c.Plugin.Marketplace.Source) == "" {
		return errors.New("a marketplace source is required")
	}
	return nil
}

func commandValidatePluginInstall(c Command) error {
	if c.Plugin == nil || c.Plugin.Install == nil || c.Plugin.Marketplace != nil || c.Plugin.Configuration != nil {
		return errors.New("plugin installation details are required")
	}
	if strings.TrimSpace(c.Plugin.Install.Name) == "" || strings.TrimSpace(c.Plugin.Install.Marketplace) == "" {
		return errors.New("an installation requires plugin and marketplace")
	}
	return nil
}

func commandValidatePluginConfigure(c Command) error {
	if c.ID == "" || c.Plugin == nil || c.Plugin.Configuration == nil ||
		c.Plugin.Install != nil || c.Plugin.Marketplace != nil {
		return errors.New("a plugin ID and configuration values are required")
	}
	return nil
}

func commandValidatePluginComponentToggle(c Command) error {
	if strings.TrimSpace(c.ID) == "" || c.Plugin != nil {
		return errors.New("a plugin component ID without a payload is required")
	}
	return nil
}

func commandValidatePluginIDOnly(c Command) error {
	if c.ID == "" || c.Plugin != nil {
		return errors.New("a plugin or source ID without a payload is required")
	}
	return nil
}

func commandValidateResourcePreview(c Command) error {
	if c.ID == "" || c.Resource == nil || strings.TrimSpace(c.Resource.ImportPath) == "" ||
		c.Resource.Skill != nil || c.Resource.Command != nil || c.Resource.MCP != nil {
		return errors.New("skill preview requires a request ID and import directory")
	}
	return nil
}

func commandValidateResourceSkillSave(c Command) error {
	if c.Resource == nil || c.Resource.Skill == nil || c.Resource.Command != nil || c.Resource.MCP != nil {
		return errors.New("skill payload is required")
	}
	return nil
}

func commandValidateResourceSkillImport(c Command) error {
	if err := commandValidateResourceSkillSave(c); err != nil {
		return err
	}
	if strings.TrimSpace(c.Resource.ImportPath) == "" {
		return errors.New("skill import directory is required")
	}
	return nil
}

func commandValidateResourceCommandSave(c Command) error {
	if c.Resource == nil || c.Resource.Command == nil || c.Resource.Skill != nil || c.Resource.MCP != nil {
		return errors.New("command payload is required")
	}
	return nil
}

func commandValidateResourceMCPSave(c Command) error {
	if c.Resource == nil || c.Resource.MCP == nil || c.Resource.Skill != nil || c.Resource.Command != nil {
		return errors.New("MCP server payload is required")
	}
	return nil
}

func commandValidateResourceIDOnly(c Command) error {
	if c.ID == "" || c.Resource != nil {
		return errors.New("resource ID and no resource payload are required")
	}
	return nil
}

func commandValidateResourceGlobalToggle(c Command) error {
	if c.Resource != nil || c.ID != "" {
		return errors.New("global resource loading does not accept an ID or payload")
	}
	return nil
}

func commandValidateResourceRefresh(c Command) error {
	if c.Resource != nil {
		return errors.New("refresh does not accept a resource payload")
	}
	return nil
}

func commandValidateIntegrationProvider(c Command) error {
	if c.Integration == nil || c.Integration.ProviderID == "" {
		return errors.New("provider is required")
	}
	return nil
}

func commandValidateIntegrationAccountsRefresh(c Command) error {
	if c.Integration == nil {
		return errors.New("provider is required")
	}
	return nil
}

func commandValidateIntegrationDeviceRename(c Command) error {
	if c.ID == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("device and name are required")
	}
	return nil
}

func commandValidateIntegrationBillingBuy(c Command) error {
	if c.Integration == nil || c.Integration.Packs < 1 || c.Integration.Packs > 20 {
		return errors.New("credit packs must be between 1 and 20")
	}
	return nil
}
