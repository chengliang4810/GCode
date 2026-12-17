package contracts

import (
	"maps"
	"slices"
	"sync/atomic"
)

// CloneSnapshot deliberately shares only immutable strings and time values.
// This avoids serializing thousands of historical messages on each UI update.
func CloneSnapshot(v Snapshot) Snapshot {
	cloneSnapshotCalls.Add(1)
	v.BackgroundTasks = slices.Clone(v.BackgroundTasks)
	v.Automations = slices.Clone(v.Automations)
	v.AutomationRuns = slices.Clone(v.AutomationRuns)
	if v.Metrics != nil {
		source := v.Metrics
		v.Metrics = make(map[string]ConversationMetrics, len(source))
		for id, metrics := range source {
			v.Metrics[id] = metrics.Clone()
		}
	}
	if v.ApplicationUsage != nil {
		copied := v.ApplicationUsage.Clone()
		v.ApplicationUsage = &copied
	}

	v.Plugins = v.Plugins.Clone()
	v.UserResources = v.UserResources.Clone()
	v.SkillImportPreview = copyPointer(v.SkillImportPreview)
	v.Runtime = copyPointer(v.Runtime)
	v.CustomProviders = CloneProviderConfigurations(v.CustomProviders)
	v.Integrations = cloneIntegrations(v.Integrations)
	v.ThemeLibrary = slices.Clone(v.ThemeLibrary)
	for i := range v.ThemeLibrary {
		v.ThemeLibrary[i].VariantIDs = slices.Clone(v.ThemeLibrary[i].VariantIDs)
	}
	if v.ThemeImport != nil {
		p := *v.ThemeImport
		p.Variants = slices.Clone(p.Variants)
		p.Warnings = slices.Clone(p.Warnings)
		v.ThemeImport = &p
	}
	v.Projects = slices.Clone(v.Projects)
	for i := range v.Projects {
		v.Projects[i].Branches = slices.Clone(v.Projects[i].Branches)
		v.Projects[i].Worktrees = slices.Clone(v.Projects[i].Worktrees)
	}
	v.Devices = slices.Clone(v.Devices)
	v.Sessions = slices.Clone(v.Sessions)
	v.SessionGroups = slices.Clone(v.SessionGroups)
	for i := range v.Sessions {
		session := &v.Sessions[i]
		session.Goal = session.Goal.Clone()
		session.ModelRetry = copyPointer(session.ModelRetry)
		session.SourceContext = copyPointer(session.SourceContext)
	}
	cloneComposerFooterGitSnapshots(&v)
	messages := make(map[string][]Message, len(v.Messages))
	for key, ms := range v.Messages {
		out := slices.Clone(ms)
		for i := range out {
			out[i] = out[i].Clone()
		}
		messages[key] = out
	}
	v.Messages = messages
	if v.ContextUsage != nil {
		usage := make(map[string]ContextUsage, len(v.ContextUsage))
		for id, context := range v.ContextUsage {
			usage[id] = context.Clone()
		}
		v.ContextUsage = usage
	}
	v.Models = slices.Clone(v.Models)
	for i := range v.Models {
		v.Models[i].ReasoningLevels = slices.Clone(v.Models[i].ReasoningLevels)
		v.Models[i].Options = slices.Clone(v.Models[i].Options)
		for j := range v.Models[i].Options {
			v.Models[i].Options[j].Choices = slices.Clone(v.Models[i].Options[j].Choices)
			v.Models[i].Options[j].ChoiceLabels = maps.Clone(v.Models[i].Options[j].ChoiceLabels)
		}
	}
	v.Providers = slices.Clone(v.Providers)
	for i := range v.Providers {
		v.Providers[i].Models = slices.Clone(v.Providers[i].Models)
	}
	v.Settings.Shortcuts = slices.Clone(v.Settings.Shortcuts)
	v.Settings.Subagents = CloneSubagentProfiles(v.Settings.Subagents)
	v.Settings.Hooks = CloneHookRules(v.Settings.Hooks)
	v.Settings.ModelPicker.Options = maps.Clone(v.Settings.ModelPicker.Options)
	v.Settings.ModelPicker.Selections = maps.Clone(v.Settings.ModelPicker.Selections)
	if v.Settings.WorkspaceLayouts != nil {
		layouts := make(map[string]WorkspaceLayout, len(v.Settings.WorkspaceLayouts))
		for project, layout := range v.Settings.WorkspaceLayouts {
			layouts[project] = layout.Clone()
		}
		v.Settings.WorkspaceLayouts = layouts
	}
	v.Files = slices.Clone(v.Files)
	v.Changes = slices.Clone(v.Changes)
	for i := range v.Changes {
		cloneHunks(&v.Changes[i])
	}
	v.Commits = slices.Clone(v.Commits)
	for i := range v.Commits {
		v.Commits[i].Parents = slices.Clone(v.Commits[i].Parents)
		v.Commits[i].Refs = slices.Clone(v.Commits[i].Refs)
	}
	v.Terminals = slices.Clone(v.Terminals)
	v.Queue = slices.Clone(v.Queue)
	for i := range v.Queue {
		v.Queue[i].Annotations = slices.Clone(v.Queue[i].Annotations)
		for j := range v.Queue[i].Annotations {
			v.Queue[i].Annotations[j] = v.Queue[i].Annotations[j].Bounded()
		}
		v.Queue[i].Attachments = slices.Clone(v.Queue[i].Attachments)
	}
	v.Runs = slices.Clone(v.Runs)
	v.ModelRequests = slices.Clone(v.ModelRequests)
	for i := range v.Runs {
		v.Runs[i].FinishedAt = copyPointer(v.Runs[i].FinishedAt)
	}
	v.Account.Usage = slices.Clone(v.Account.Usage)
	v.Account.Invoices = slices.Clone(v.Account.Invoices)
	v.Attachments = slices.Clone(v.Attachments)
	return v
}

// RemoveBranchTodos removes checklist blocks from a transcript owned by a new branch.
func RemoveBranchTodos(messages []Message) {
	for i := range messages {
		messages[i].Blocks = slices.DeleteFunc(messages[i].Blocks, func(block Block) bool {
			return block.Kind == "todo" || block.Kind == "todos" ||
				block.Tool != nil && (block.Tool.Kind == ToolTodo || block.Tool.Name == "TodoWrite")
		})
	}
}

func (m Message) Clone() Message {
	m.Blocks = CloneBlocks(m.Blocks)
	m.FileChanges = slices.Clone(m.FileChanges)
	return m
}

func cloneHunks(change *Change) {
	change.Hunks = slices.Clone(change.Hunks)
	for i := range change.Hunks {
		change.Hunks[i].Lines = slices.Clone(change.Hunks[i].Lines)
	}
}

func CloneBlocks(src []Block) []Block {
	out := slices.Clone(src)
	for i := range out {
		b := &out[i]
		if b.Hook != nil {
			b.Hook = copyPointer(b.Hook)
			b.Hook.ExitCode = copyPointer(b.Hook.ExitCode)
		}
		if b.Annotation != nil {
			v := b.Annotation.Bounded()
			b.Annotation = &v
		}
		if b.Tool != nil {
			v := *b.Tool
			v.GoalSnapshot = v.GoalSnapshot.Clone()
			v.ExitCode = copyPointer(v.ExitCode)
			if v.Diff != nil {
				v.Diff = copyPointer(v.Diff)
				cloneHunks(v.Diff)
			}
			v.FinishedAt = copyPointer(v.FinishedAt)
			b.Tool = &v
		}
		if b.Question != nil {
			v := *b.Question
			v.Pages = slices.Clone(v.Pages)
			for i := range v.Pages {
				v.Pages[i].Options = slices.Clone(v.Pages[i].Options)
			}
			v.Answers = CloneQuestionAnswers(v.Answers)
			b.Question = &v
		}
		b.Todos = slices.Clone(b.Todos)
		if b.Subagent != nil {
			v := *b.Subagent
			v.ModelDecision = copyPointer(v.ModelDecision)
			b.Subagent = &v
		}
		b.Attachment = copyPointer(b.Attachment)
		b.Artifact = copyPointer(b.Artifact)
	}
	return out
}

func cloneIntegrations(v IntegrationState) IntegrationState {
	v.Providers = slices.Clone(v.Providers)
	for i := range v.Providers {
		v.Providers[i].LoginOptions = slices.Clone(v.Providers[i].LoginOptions)
	}
	v.Accounts = slices.Clone(v.Accounts)
	for i := range v.Accounts {
		v.Accounts[i].Usage = slices.Clone(v.Accounts[i].Usage)
	}
	v.Login = copyPointer(v.Login)
	v.Cloud.Repositories = slices.Clone(v.Cloud.Repositories)
	v.Cloud.Connections = slices.Clone(v.Cloud.Connections)
	v.Cloud.Usage = slices.Clone(v.Cloud.Usage)
	v.Billing.Plans = slices.Clone(v.Billing.Plans)
	v.Billing.Subscription = copyPointer(v.Billing.Subscription)
	v.Billing.Checkout = copyPointer(v.Billing.Checkout)
	return v
}

func cloneComposerFooterGitSnapshots(v *Snapshot) {
	v.RepoRefs = maps.Clone(v.RepoRefs)
	for key, resource := range v.RepoRefs {
		resource.Rows = slices.Clone(resource.Rows)
		v.RepoRefs[key] = resource
	}
}

// CloneSnapshotCalls reports how many snapshots this process has cloned. It
// exists so the publish path can be held to "0 clones per metadata event"
// (roadmap §4.5 G1) without inspecting allocations.
var cloneSnapshotCalls atomic.Uint64

// CloneSnapshotCalls returns the process-wide clone count. Counting is what
// makes the perf gate deterministic; the counter is monotonic, so callers
// compare two readings.
func CloneSnapshotCalls() uint64 { return cloneSnapshotCalls.Load() }
