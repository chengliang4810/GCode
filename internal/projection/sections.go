package projection

import (
	"maps"
	"slices"

	"gcode/internal/contracts"
)

type Sections struct {
	State   contracts.Snapshot
	Domains []contracts.Domain
}

func SelectSections(state contracts.Snapshot, domains []contracts.Domain, sessionIDs []string) *Sections {
	selected := Sections{Domains: slices.Clone(domains)}
	selected.State.Revision = state.Revision
	copySections(&selected.State, &state, domains)
	selected.State = forSessions(selected.State, sessionIDs, state.ContextUsage)
	return &selected
}

func (s *Sections) Replaces(d contracts.Domain) bool { return slices.Contains(s.Domains, d) }

func (s *Sections) ApplyTo(dst *contracts.Snapshot) (bool, error) {
	if s.State.Revision <= dst.Revision {
		return false, nil
	}
	before, held := dst.Sessions, dst.Messages
	copySections(dst, &s.State, s.Domains)
	if s.Replaces(contracts.DomainMessages) && len(held) > 0 {
		dst.Messages = MergeMessages(held, maps.Clone(dst.Messages))
	}
	if s.Replaces(contracts.DomainSessions) {
		dst.Messages = PruneMessages(dst.Messages, before, dst.Sessions)
	}
	dst.Revision = s.State.Revision
	return true, nil
}

func copySections(to, from *contracts.Snapshot, domains []contracts.Domain) {
	for _, domain := range domains {
		switch domain {
		case contracts.DomainSessions:
			to.Sessions = from.Sessions
		case contracts.DomainSessionGroups:
			to.SessionGroups = from.SessionGroups
		case contracts.DomainMessages:
			to.Messages = from.Messages
		case contracts.DomainRuns:
			to.Runs = from.Runs
		case contracts.DomainQueue:
			to.Queue = from.Queue
		case contracts.DomainAutomations:
			to.Automations = from.Automations
		case contracts.DomainBoards:
			to.Boards = from.Boards
		case contracts.DomainLegion:
			to.Legion = from.Legion
		case contracts.DomainMemory:
			to.Memory = from.Memory
		case contracts.DomainContextUsage:
			to.ContextUsage = from.ContextUsage
		case contracts.DomainBackgroundTasks:
			to.BackgroundTasks = from.BackgroundTasks
		case contracts.DomainTerminals:
			to.Terminals = from.Terminals
		case contracts.DomainProjects:
			to.Projects = from.Projects
		case contracts.DomainFiles:
			to.Files = from.Files
		case contracts.DomainChanges:
			to.Changes = from.Changes
		case contracts.DomainCommits:
			to.Commits = from.Commits
		case contracts.DomainRepoRefs:
			to.RepoRefs = from.RepoRefs
		case contracts.DomainModels:
			to.Models = from.Models
		case contracts.DomainProviders:
			to.Providers = from.Providers
		case contracts.DomainSettings:
			to.Settings = from.Settings
		case contracts.DomainMetrics:
			to.Metrics = from.Metrics
		case contracts.DomainAttachments:
			to.Attachments = from.Attachments
		case contracts.DomainModelCatalog:
			to.ModelCatalog = from.ModelCatalog
		case contracts.DomainDevices:
			to.Devices = from.Devices
		case contracts.DomainCustomProviders:
			to.CustomProviders = from.CustomProviders
		case contracts.DomainUserResources:
			to.UserResources = from.UserResources
		case contracts.DomainRuntime:
			to.Runtime = from.Runtime
		}
	}
}

func MergeMessages(held, carried map[string][]contracts.Message) map[string][]contracts.Message {
	if carried == nil {
		return held
	}
	for sessionID, messages := range held {
		if _, replaced := carried[sessionID]; !replaced {
			carried[sessionID] = messages
		}
	}
	return carried
}
