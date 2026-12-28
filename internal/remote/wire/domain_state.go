package wire

import (
	"encoding/json"

	"gcode/internal/contracts"
)

type DomainValueReply struct {
	Domain   string          `json:"domain"`
	Revision uint64          `json:"revision"`
	Sequence uint64          `json:"sequence"`
	Value    json.RawMessage `json:"value"`
}

var domainField = map[contracts.Domain]func(*contracts.Snapshot) any{
	contracts.DomainSessions:        func(snapshot *contracts.Snapshot) any { return &snapshot.Sessions },
	contracts.DomainSessionGroups:   func(snapshot *contracts.Snapshot) any { return &snapshot.SessionGroups },
	contracts.DomainMessages:        func(snapshot *contracts.Snapshot) any { return &snapshot.Messages },
	contracts.DomainRuns:            func(snapshot *contracts.Snapshot) any { return &snapshot.Runs },
	contracts.DomainQueue:           func(snapshot *contracts.Snapshot) any { return &snapshot.Queue },
	contracts.DomainAutomations:     func(snapshot *contracts.Snapshot) any { return &snapshot.Automations },
	contracts.DomainBoards:          func(snapshot *contracts.Snapshot) any { return &snapshot.Boards },
	contracts.DomainLegion:          func(snapshot *contracts.Snapshot) any { return &snapshot.Legion },
	contracts.DomainMemory:          func(snapshot *contracts.Snapshot) any { return &snapshot.Memory },
	contracts.DomainContextUsage:    func(snapshot *contracts.Snapshot) any { return &snapshot.ContextUsage },
	contracts.DomainBackgroundTasks: func(snapshot *contracts.Snapshot) any { return &snapshot.BackgroundTasks },
	contracts.DomainTerminals:       func(snapshot *contracts.Snapshot) any { return &snapshot.Terminals },
	contracts.DomainProjects:        func(snapshot *contracts.Snapshot) any { return &snapshot.Projects },
	contracts.DomainFiles:           func(snapshot *contracts.Snapshot) any { return &snapshot.Files },
	contracts.DomainChanges:         func(snapshot *contracts.Snapshot) any { return &snapshot.Changes },
	contracts.DomainCommits:         func(snapshot *contracts.Snapshot) any { return &snapshot.Commits },
	contracts.DomainRepoRefs:        func(snapshot *contracts.Snapshot) any { return &snapshot.RepoRefs },
	contracts.DomainModels:          func(snapshot *contracts.Snapshot) any { return &snapshot.Models },
	contracts.DomainProviders:       func(snapshot *contracts.Snapshot) any { return &snapshot.Providers },
	contracts.DomainSettings:        func(snapshot *contracts.Snapshot) any { return &snapshot.Settings },
	contracts.DomainMetrics:         func(snapshot *contracts.Snapshot) any { return &snapshot.Metrics },
	contracts.DomainAttachments:     func(snapshot *contracts.Snapshot) any { return &snapshot.Attachments },
	contracts.DomainModelCatalog:    func(snapshot *contracts.Snapshot) any { return &snapshot.ModelCatalog },
	contracts.DomainDevices:         func(snapshot *contracts.Snapshot) any { return &snapshot.Devices },
	contracts.DomainCustomProviders: func(snapshot *contracts.Snapshot) any { return &snapshot.CustomProviders },
	contracts.DomainUserResources:   func(snapshot *contracts.Snapshot) any { return &snapshot.UserResources },
	contracts.DomainRuntime:         func(snapshot *contracts.Snapshot) any { return &snapshot.Runtime },
}

func DomainValue(snapshot contracts.Snapshot, domain contracts.Domain) (json.RawMessage, bool) {
	return encodedDomain(&snapshot, domain)
}
func encodedDomain(snapshot *contracts.Snapshot, domain contracts.Domain) (json.RawMessage, bool) {
	field, known := domainField[domain]
	if !known {
		return nil, false
	}
	encoded, err := json.Marshal(field(snapshot))
	if err != nil {
		return nil, false
	}
	return encoded, true
}

func KnownDomain(domain contracts.Domain) bool {
	_, known := domainField[domain]
	return known
}

func DomainNames() []string {
	names := make([]string, len(contracts.AllDomains))
	for i, domain := range contracts.AllDomains {
		names[i] = string(domain)
	}
	return names
}
