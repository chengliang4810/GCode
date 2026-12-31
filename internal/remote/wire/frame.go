package wire

import (
	"errors"
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

type Frame struct {
	contracts.Event
	SnapshotTag string    `json:"snapshotTag,omitempty"`
	Patch       *PatchSet `json:"patch,omitempty"`
}

type Encoder struct {
	sessions []contracts.Session
	files    []contracts.File
	projects []contracts.Project
	refs     map[string]contracts.RepoRefs
	metrics  map[string]contracts.ConversationMetrics
	settings contracts.Settings
	ready    bool
}

func (e *Encoder) Encode(event contracts.Event) (Frame, error) {
	frame := Frame{Event: event}
	if snapshot := event.Snapshot; snapshot != nil {
		e.sessions = snapshot.Sessions
		e.files = snapshot.Files
		e.projects, e.refs, e.settings = snapshot.Projects, snapshot.RepoRefs, snapshot.Settings
		e.metrics = snapshot.Metrics
		e.ready = true
		return frame, nil
	}
	if event.Update == nil {
		return frame, nil
	}
	if patch, ok := event.Update.(*PatchSet); ok {
		e.sessions = nil
		frame.Patch = patch
		frame.Update = nil
		return frame, nil
	}
	sections, ok := event.Update.(*projection.Sections)
	if !ok {
		return Frame{}, errors.New("invalid state update")
	}
	next := &sections.State
	patch, ok := e.encodeSections(event, sections)
	if !ok {
		return Frame{}, errors.New("cannot encode state update")
	}
	for _, domain := range sections.Domains {
		switch domain {
		case contracts.DomainSessions:
			e.sessions = next.Sessions
		case contracts.DomainMetrics:
			e.metrics = next.Metrics
		case contracts.DomainFiles:
			e.files = next.Files
		case contracts.DomainProjects:
			e.projects = next.Projects
		case contracts.DomainRepoRefs:
			e.refs = next.RepoRefs
		case contracts.DomainSettings:
			e.settings = next.Settings
		}
	}
	frame.Update = nil
	frame.Patch = &patch
	return frame, nil
}

func (e *Encoder) encodeSections(event contracts.Event, sections *projection.Sections) (PatchSet, bool) {
	next := &sections.State
	var delta EntryDelta
	if e.ready {
		switch event.Kind {
		case contracts.EventSessionsReordered:
			if len(sections.Domains) == 1 && sections.Domains[0] == contracts.DomainSessions {
				if ops, ok := sessionOrderOps(e.sessions, next.Sessions); ok {
					patch := newPatch(next.Revision, event.Sequence, 0)
					patch.Ops = ops
					return patch, true
				}
			}
		case contracts.EventSessionDeleted:
			if sections.Replaces(contracts.DomainMetrics) {
				delta = EntryDelta{contracts.DomainMetrics: mapChanges(contracts.DomainMetrics, e.metrics, next.Metrics)}
			}
		case contracts.EventSettingsChanged:
			delta = settingsDelta(e.settings, next.Settings)
		case contracts.EventFileRead:
			delta = fileTreeEntryDelta(e.files, next.Files)
		case contracts.EventProjectFilesChanged:
			delta = fileTreeEntryDelta(e.files, next.Files)
			if delta != nil {
				maps.Copy(delta, projectMetadataEntryDelta(event.ResourceID, e.projects, e.refs, next.Projects, next.RepoRefs))
			}
		}
	}
	return EncodePatch(event.Kind, event.SessionID, sections.Domains, *next, event.Sequence, delta)
}

func (f Frame) Native() contracts.Event {
	event := f.Event
	if f.Patch != nil {
		event.Update = f.Patch
	}
	return event
}

func (p *PatchSet) ApplyTo(dst *contracts.Snapshot) (bool, error) {
	applied, err := ApplyPatch(dst, *p)
	if errors.Is(err, ErrStalePatch) {
		return false, nil
	}
	return applied, err
}

func (p *PatchSet) Replaces(domain contracts.Domain) bool {
	for _, section := range p.Domains {
		if section.Domain == domain {
			return true
		}
	}
	return false
}

// AffectedDomains 包括按条目更新的域，不能只返回整体替换的部分。
func (p *PatchSet) AffectedDomains() []contracts.Domain {
	domains := make([]contracts.Domain, 0, len(p.Domains))
	for _, section := range p.Domains {
		domains = append(domains, section.Domain)
	}
	for _, op := range p.Ops {
		if !slices.Contains(domains, op.Domain) {
			domains = append(domains, op.Domain)
		}
	}
	return domains
}
