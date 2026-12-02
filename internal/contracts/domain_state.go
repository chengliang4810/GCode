package contracts

import "encoding/json"

// DomainValueReply is one domain read on its own, without the rest of the
// snapshot. A lazy-hydrating client asks for the domains it needs and folds each
// value into its mirror; Revision and Sequence state the point the value was
// read at, so a patch that is already in flight can be compared against it.
type DomainValueReply struct {
	Domain   string          `json:"domain"`
	Revision uint64          `json:"revision"`
	Sequence uint64          `json:"sequence"`
	Value    json.RawMessage `json:"value"`
}

// domainField is the one table that maps a domain to the snapshot section it
// owns. ApplyPatch writes through it and DomainValue reads through it, so a
// section can never be appliable but unfetchable (or the reverse): adding a
// domain means one row, not two code paths.
var domainField = map[PatchDomain]func(*Snapshot) any{
	DomainSessions:            func(snapshot *Snapshot) any { return &snapshot.Sessions },
	DomainSessionGroups:       func(snapshot *Snapshot) any { return &snapshot.SessionGroups },
	DomainMessages:            func(snapshot *Snapshot) any { return &snapshot.Messages },
	DomainRuns:                func(snapshot *Snapshot) any { return &snapshot.Runs },
	DomainQueue:               func(snapshot *Snapshot) any { return &snapshot.Queue },
	DomainAutomations:         func(snapshot *Snapshot) any { return &snapshot.Automations },
	DomainAutomationRuns:      func(snapshot *Snapshot) any { return &snapshot.AutomationRuns },
	DomainWorkflowRuns:        func(snapshot *Snapshot) any { return &snapshot.WorkflowRuns },
	DomainWorkflowDefinitions: func(snapshot *Snapshot) any { return &snapshot.WorkflowDefinitions },
	DomainContextUsage:        func(snapshot *Snapshot) any { return &snapshot.ContextUsage },
	DomainBackgroundTasks:     func(snapshot *Snapshot) any { return &snapshot.BackgroundTasks },
	DomainTerminals:           func(snapshot *Snapshot) any { return &snapshot.Terminals },
	DomainProjects:            func(snapshot *Snapshot) any { return &snapshot.Projects },
	DomainFiles:               func(snapshot *Snapshot) any { return &snapshot.Files },
	DomainChanges:             func(snapshot *Snapshot) any { return &snapshot.Changes },
	DomainCommits:             func(snapshot *Snapshot) any { return &snapshot.Commits },
	DomainRepoRefs:            func(snapshot *Snapshot) any { return &snapshot.RepoRefs },
	DomainModels:              func(snapshot *Snapshot) any { return &snapshot.Models },
	DomainProviders:           func(snapshot *Snapshot) any { return &snapshot.Providers },
	DomainSettings:            func(snapshot *Snapshot) any { return &snapshot.Settings },
	DomainMetrics:             func(snapshot *Snapshot) any { return &snapshot.Metrics },
	DomainAttachments:         func(snapshot *Snapshot) any { return &snapshot.Attachments },
	DomainAppshots:            func(snapshot *Snapshot) any { return &snapshot.Appshots },
	DomainPlugins:             func(snapshot *Snapshot) any { return &snapshot.Plugins },
	DomainIntegrations:        func(snapshot *Snapshot) any { return &snapshot.Integrations },
	DomainModelCatalog:        func(snapshot *Snapshot) any { return &snapshot.ModelCatalog },
	DomainCapabilities:        func(snapshot *Snapshot) any { return &snapshot.Capabilities },
	DomainDevices:             func(snapshot *Snapshot) any { return &snapshot.Devices },
}

// DomainValue encodes one domain exactly as a patch frame would carry it: the
// section's own JSON, with no envelope. The bool reports whether the domain is
// known; only a value that cannot be encoded at all also reports false, because
// every snapshot section is JSON-encodable by construction.
func DomainValue(snapshot Snapshot, domain PatchDomain) (json.RawMessage, bool) {
	field, known := domainField[domain]
	if !known {
		return nil, false
	}
	encoded, err := json.Marshal(field(&snapshot))
	if err != nil {
		return nil, false
	}
	return encoded, true
}

// KnownDomain reports whether a domain names a snapshot section this build can
// read and write. It answers from the same table DomainValue and ApplyPatch use.
func KnownDomain(domain PatchDomain) bool {
	_, known := domainField[domain]
	return known
}

// DomainNames lists every known domain as its wire name, in the stable order of
// AllPatchDomains. It is the accept list a caller is told to choose from.
func DomainNames() []string {
	names := make([]string, len(AllPatchDomains))
	for i, domain := range AllPatchDomains {
		names[i] = string(domain)
	}
	return names
}
