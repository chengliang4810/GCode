package contracts

import (
	"maps"
	"slices"
)

type StateUpdate interface {
	ApplyTo(*Snapshot) (bool, error)
	Replaces(Domain) bool
}

type Sections struct {
	State   Snapshot
	Domains []Domain
}

func SelectSections(state Snapshot, domains []Domain, sessionIDs []string) *Sections {
	selected := Sections{Domains: slices.Clone(domains)}
	selected.State.Revision = state.Revision
	copySections(&selected.State, &state, domains)
	selected.State = CloneSnapshot(SessionProjection(selected.State, sessionIDs))
	return &selected
}

func (s *Sections) Replaces(d Domain) bool { return slices.Contains(s.Domains, d) }

func (s *Sections) ApplyTo(dst *Snapshot) (bool, error) {
	if s.State.Revision <= dst.Revision {
		return false, nil
	}
	before, held := dst.Sessions, dst.Messages
	copySections(dst, &s.State, s.Domains)
	if s.Replaces(DomainMessages) && len(held) > 0 {
		dst.Messages = MergeMessages(held, maps.Clone(dst.Messages))
	}
	if s.Replaces(DomainSessions) {
		dst.Messages = PruneMessages(dst.Messages, before, dst.Sessions)
	}
	dst.Revision = s.State.Revision
	return true, nil
}

func copySections(to, from *Snapshot, domains []Domain) {
	for _, domain := range domains {
		switch domain {
		case DomainSessions:
			to.Sessions = from.Sessions
		case DomainSessionGroups:
			to.SessionGroups = from.SessionGroups
		case DomainMessages:
			to.Messages = from.Messages
		case DomainRuns:
			to.Runs = from.Runs
		case DomainQueue:
			to.Queue = from.Queue
		case DomainAutomations:
			to.Automations = from.Automations
		case DomainBoards:
			to.Boards = from.Boards
		case DomainLegion:
			to.Legion = from.Legion
		case DomainMemory:
			to.Memory = from.Memory
		case DomainContextUsage:
			to.ContextUsage = from.ContextUsage
		case DomainBackgroundTasks:
			to.BackgroundTasks = from.BackgroundTasks
		case DomainTerminals:
			to.Terminals = from.Terminals
		case DomainProjects:
			to.Projects = from.Projects
		case DomainFiles:
			to.Files = from.Files
		case DomainChanges:
			to.Changes = from.Changes
		case DomainCommits:
			to.Commits = from.Commits
		case DomainRepoRefs:
			to.RepoRefs = from.RepoRefs
		case DomainModels:
			to.Models = from.Models
		case DomainProviders:
			to.Providers = from.Providers
		case DomainSettings:
			to.Settings = from.Settings
		case DomainMetrics:
			to.Metrics = from.Metrics
		case DomainAttachments:
			to.Attachments = from.Attachments
		case DomainModelCatalog:
			to.ModelCatalog = from.ModelCatalog
		case DomainDevices:
			to.Devices = from.Devices
		case DomainCustomProviders:
			to.CustomProviders = from.CustomProviders
		case DomainUserResources:
			to.UserResources = from.UserResources
		case DomainRuntime:
			to.Runtime = from.Runtime
		}
	}
}

func MergeMessages(held, carried map[string][]Message) map[string][]Message {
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
