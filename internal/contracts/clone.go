package contracts

import (
	"maps"
	"slices"
)

func (s Session) Clone() Session {
	s.Goal = s.Goal.Clone()
	s.ModelRetry = copyPointer(s.ModelRetry)
	s.SourceContext = copyPointer(s.SourceContext)
	return s
}

// CloneSnapshot deliberately shares only immutable strings and time values.
// This avoids serializing thousands of historical messages on each UI update.
func CloneSnapshot(v Snapshot) Snapshot {
	v.BackgroundTasks = slices.Clone(v.BackgroundTasks)
	v.Automations = slices.Clone(v.Automations)
	v.Boards = slices.Clone(v.Boards)
	for i := range v.Boards {
		v.Boards[i] = v.Boards[i].Clone()
	}
	v.Legion = v.Legion.Clone()
	v.Memory = v.Memory.Clone()
	if v.Metrics != nil {
		source := v.Metrics
		v.Metrics = make(map[string]ConversationMetrics, len(source))
		for id, metrics := range source {
			v.Metrics[id] = metrics.Clone()
		}
	}

	v.UserResources = v.UserResources.Clone()
	v.Runtime = copyPointer(v.Runtime)
	v.CustomProviders = CloneProviderConfigurations(v.CustomProviders)
	v.Projects = slices.Clone(v.Projects)
	for i := range v.Projects {
		if options := v.Projects[i].ModelChoices; options != nil {
			selected := options.Clone()
			v.Projects[i].ModelChoices = &selected
		}
		v.Projects[i].Branches = slices.Clone(v.Projects[i].Branches)
		v.Projects[i].Worktrees = slices.Clone(v.Projects[i].Worktrees)
	}
	v.Devices = slices.Clone(v.Devices)
	v.Sessions = slices.Clone(v.Sessions)
	v.SessionGroups = slices.Clone(v.SessionGroups)
	for i := range v.Sessions {
		v.Sessions[i] = v.Sessions[i].Clone()
	}
	cloneComposerFooterGitSnapshots(&v)
	if v.Messages != nil {
		messages := make(map[string][]Message, len(v.Messages))
		for key, ms := range v.Messages {
			out := slices.Clone(ms)
			for i := range out {
				out[i] = out[i].Clone()
			}
			messages[key] = out
		}
		v.Messages = messages
	}
	if v.ContextUsage != nil {
		usage := make(map[string]ContextUsage, len(v.ContextUsage))
		for id, context := range v.ContextUsage {
			usage[id] = context.Clone()
		}
		v.ContextUsage = usage
	}
	choices := v.ChoicesFor("").Clone()
	v.Models, v.Providers = choices.Models, choices.Providers
	v.Settings.Shortcuts = slices.Clone(v.Settings.Shortcuts)
	v.Settings.Subagents = CloneSubagentProfiles(v.Settings.Subagents)
	v.Settings.Hooks = CloneHookRules(v.Settings.Hooks)
	v.Settings.ModelPicker.Selections = maps.Clone(v.Settings.ModelPicker.Selections)
	v.Settings.WorkspaceLayouts = CloneWorkspaceLayouts(v.Settings.WorkspaceLayouts)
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
	for i := range v.Runs {
		v.Runs[i].FinishedAt = copyPointer(v.Runs[i].FinishedAt)
	}
	v.Attachments = slices.Clone(v.Attachments)
	return v
}

// RemoveBranchTodos drops checklist blocks and replies emptied by their removal.
func RemoveBranchTodos(messages []Message) []Message {
	kept := messages[:0]
	for _, message := range messages {
		before := len(message.Blocks)
		message.Blocks = slices.DeleteFunc(message.Blocks, func(block Block) bool {
			return block.Tool != nil && block.Tool.Category() == ToolTodo
		})
		if message.Role == "assistant" && before > 0 && len(message.Blocks) == 0 && len(message.FileChanges) == 0 {
			continue
		}
		kept = append(kept, message)
	}
	clear(messages[len(kept):])
	return kept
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
			v.TaskActivity = copyPointer(v.TaskActivity)
			if v.Progress != nil {
				v.Progress = copyPointer(v.Progress)
				v.Progress.Plan = slices.Clone(v.Progress.Plan)
			}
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
		if b.Subagent != nil {
			v := *b.Subagent
			b.Subagent = &v
		}
		b.Attachment = copyPointer(b.Attachment)
	}
	return out
}

func cloneComposerFooterGitSnapshots(v *Snapshot) {
	v.RepoRefs = maps.Clone(v.RepoRefs)
	for key, resource := range v.RepoRefs {
		resource.Rows = slices.Clone(resource.Rows)
		v.RepoRefs[key] = resource
	}
}
