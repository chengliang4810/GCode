package wire

import (
	"errors"
	"maps"

	"gcode/internal/contracts"
)

type Frame struct {
	contracts.Event
	Patch *contracts.PatchSet `json:"patch,omitempty"`
}

type Encoder struct {
	files    []contracts.File
	projects []contracts.Project
	refs     map[string]contracts.RepoRefs
	settings contracts.Settings
	ready    bool
}

func (e *Encoder) Encode(event contracts.Event) (Frame, error) {
	frame := Frame{Event: event}
	if snapshot := event.Snapshot; snapshot != nil {
		if !event.FilesUnchanged {
			e.files = snapshot.Files
		}
		e.projects, e.refs, e.settings = snapshot.Projects, snapshot.RepoRefs, snapshot.Settings
		e.ready = true
		return frame, nil
	}
	if event.Update == nil {
		frame.Patch = event.Patch
		return frame, nil
	}
	sections, ok := event.Update.(*contracts.Sections)
	if !ok {
		return Frame{}, errors.New("invalid state update")
	}
	next := &sections.State
	var delta EntryDelta
	if e.ready {
		switch event.Kind {
		case "settings.changed":
			delta = settingsDelta(e.settings, next.Settings)
		case "project.files.changed":
			delta = fileTreeEntryDelta(e.files, next.Files)
			if delta != nil {
				maps.Copy(delta, projectMetadataEntryDelta(event.ResourceID, e.projects, e.refs, next.Projects, next.RepoRefs))
			}
		}
	}
	patch, ok := EncodePatch(event.Kind, event.SessionID, sections.Domains, *next, event.Sequence, delta)
	if !ok {
		return Frame{}, errors.New("cannot encode state update")
	}
	for _, domain := range sections.Domains {
		switch domain {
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
