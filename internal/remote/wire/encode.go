package wire

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"gcode/internal/contracts"
)

var EntryKinds = map[contracts.EventKind]EntryScope{
	contracts.EventSessionCreated: {Sessions: true, Position: PatchPositionHead},
	contracts.EventSessionEdited:  {Sessions: true},
	contracts.EventSessionUpdated: {Sessions: true},
	contracts.EventRunStarted: {
		Sessions: true,
		Position: PatchPositionHead,
	},
	contracts.EventRunFinished: {
		Sessions: true,
		Messages: true,
	},
	contracts.EventRunFailed:          {Sessions: true},
	contracts.EventRunStopping:        {Sessions: true},
	contracts.EventGoalChanged:        {Sessions: true, Position: PatchPositionHead},
	contracts.EventModelRetryUpdated:  {Sessions: true},
	contracts.EventStorageUnavailable: {Sessions: true},
	contracts.EventAutomationDue: {
		Sessions: true,
		Position: PatchPositionHead,
		Messages: true,
	},
	contracts.EventQueueChanged: {Sessions: true},
}

type EntryScope struct {
	Sessions bool
	Position string
	Messages bool
}

const patchEntryOpBudget = 512

const MessageLimit = 16

func EncodePatch(kind contracts.EventKind, sessionID string, domains []contracts.Domain, projection contracts.Snapshot, sequence uint64, delta EntryDelta) (PatchSet, bool) {
	patch := PatchSet{
		Revision: projection.Revision,
		Sequence: sequence,
		Base:     projection.Revision - 1,
		Domains:  make([]DomainPatch, 0, len(domains)),
	}
	for _, domain := range domains {
		encoded, ok := encodedDomain(&projection, domain)
		if !ok {
			return PatchSet{}, false
		}
		if provided, ok := delta[domain]; ok {
			if ops, verified := patchVerifiedEntryOps(domain, provided, encoded); verified {
				patch.Ops = append(patch.Ops, ops...)
				continue
			}
		}
		if len(encoded) > patchEntryOpBudget {
			if ops, ok := patchDomainOps(kind, sessionID, projection, domain); ok {
				patch.Ops = append(patch.Ops, ops...)
				continue
			}
		}
		patch.Domains = append(patch.Domains, DomainPatch{Domain: domain, Value: encoded})
	}
	return patch, true
}

type patchDomainDelta struct {
	Before json.RawMessage
	Ops    []PatchOp
}

type EntryDelta map[contracts.Domain]patchDomainDelta

func patchVerifiedEntryOps(domain contracts.Domain, provided patchDomainDelta, encoded []byte) ([]PatchOp, bool) {
	replayed, err := VerifyEntryOps(domain, provided.Before, provided.Ops)
	if err != nil || !bytes.Equal(replayed, encoded) {
		return nil, false
	}
	if len(provided.Ops) == 0 {
		return nil, true
	}
	opsBytes, err := json.Marshal(provided.Ops)
	if err != nil || len(opsBytes) >= len(encoded) {
		return nil, false
	}
	return provided.Ops, true
}

func patchDomainOps(kind contracts.EventKind, sessionID string, projection contracts.Snapshot, domain contracts.Domain) ([]PatchOp, bool) {
	entry, registered := EntryKinds[kind]
	if !registered {
		return nil, false
	}
	if sessionID == "" {
		return nil, false
	}
	switch domain {
	case contracts.DomainSessions:
		if !entry.Sessions {
			return nil, false
		}
		return patchSessionEntryOp(sessionID, projection, entry.Position)
	case contracts.DomainMessages:
		if !entry.Messages {
			return nil, false
		}
		return patchMessageEntryOps(sessionID, projection)
	}
	return nil, false
}

func patchSessionEntryOp(sessionID string, projection contracts.Snapshot, position string) ([]PatchOp, bool) {
	index := slices.IndexFunc(projection.Sessions, func(session contracts.Session) bool { return session.ID == sessionID })
	if index < 0 {
		return nil, false
	}
	session := projection.Sessions[index]
	if session.ParentSessionID != "" || session.SubagentType != "" {
		return nil, false
	}
	encoded, err := json.Marshal(session)
	if err != nil {
		return nil, false
	}
	return []PatchOp{{
		Domain:   contracts.DomainSessions,
		Op:       PatchOpUpsert,
		ID:       session.ID,
		Position: position,
		Value:    encoded,
	}}, true
}

func patchMessageEntryOps(sessionID string, projection contracts.Snapshot) ([]PatchOp, bool) {
	messages, ok := projection.Messages[sessionID]
	if !ok || len(messages) == 0 {
		return nil, false
	}
	if len(projection.Messages) <= 1 {
		return nil, false
	}
	if len(messages) > MessageLimit {
		return nil, false
	}
	ops := make([]PatchOp, 0, len(messages))
	for _, message := range messages {
		encoded, err := json.Marshal(message)
		if err != nil {
			return nil, false
		}
		ops = append(ops, PatchOp{
			Domain:    contracts.DomainMessages,
			Op:        PatchOpUpsertMessage,
			SessionID: sessionID,
			ID:        message.ID,
			Value:     encoded,
		})
	}
	return ops, true
}

func settingsDelta(before, after contracts.Settings) EntryDelta {
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return nil
	}
	beforeFields, afterFields := SettingsFieldValues(before), SettingsFieldValues(after)
	changed := make(map[string]any, len(afterFields))
	for _, path := range SettingsFieldPaths() {
		if beforeFields[path] != afterFields[path] {
			changed[path] = afterFields[path]
		}
	}
	var ops []PatchOp
	if len(changed) > 0 {
		value, err := json.Marshal(changed)
		if err != nil {
			return nil
		}
		ops = []PatchOp{{
			Domain: contracts.DomainSettings,
			Op:     PatchOpPatchSettings,
			Value:  value,
		}}
	}
	return EntryDelta{contracts.DomainSettings: {Before: encodedBefore, Ops: ops}}
}

func fileTreeEntryDelta(before, after []contracts.File) EntryDelta {
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return nil
	}
	return EntryDelta{contracts.DomainFiles: {Before: encodedBefore, Ops: fileTreeEntryOps(before, after)}}
}

func projectMetadataEntryDelta(projectID string, beforeProjects []contracts.Project, beforeRefs map[string]contracts.RepoRefs, afterProjects []contracts.Project, afterRefs map[string]contracts.RepoRefs) EntryDelta {
	encodedProjects, projectErr := json.Marshal(beforeProjects)
	encodedRefs, refsErr := json.Marshal(beforeRefs)
	if projectErr != nil || refsErr != nil {
		return nil
	}
	return EntryDelta{
		contracts.DomainProjects: {
			Before: encodedProjects,
			Ops:    projectEntryOps(projectID, beforeProjects, afterProjects),
		},
		contracts.DomainRepoRefs: {
			Before: encodedRefs,
			Ops:    repoRefsEntryOps(projectID, beforeRefs, afterRefs),
		},
	}
}

func projectEntryOps(projectID string, before, after []contracts.Project) []PatchOp {
	beforeIndex := slices.IndexFunc(before, func(project contracts.Project) bool { return project.ID == projectID })
	afterIndex := slices.IndexFunc(after, func(project contracts.Project) bool { return project.ID == projectID })
	if beforeIndex < 0 || afterIndex < 0 {
		return nil
	}
	beforeValue, beforeErr := json.Marshal(before[beforeIndex])
	afterValue, afterErr := json.Marshal(after[afterIndex])
	if beforeErr != nil || afterErr != nil || bytes.Equal(beforeValue, afterValue) {
		return nil
	}
	return []PatchOp{{
		Domain: contracts.DomainProjects,
		Op:     PatchOpUpsert,
		ID:     projectID,
		Value:  afterValue,
	}}
}

func repoRefsEntryOps(projectID string, before, after map[string]contracts.RepoRefs) []PatchOp {
	keys := make(map[string]struct{}, len(before)+len(after))
	for key, refs := range before {
		if refs.Scope.ProjectID == projectID {
			keys[key] = struct{}{}
		}
	}
	for key, refs := range after {
		if refs.Scope.ProjectID == projectID {
			keys[key] = struct{}{}
		}
	}
	ops := make([]PatchOp, 0, len(keys))
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		afterValue, afterExists := after[key]
		if !afterExists {
			ops = append(ops, PatchOp{Domain: contracts.DomainRepoRefs, Op: PatchOpRemove, ID: key})
			continue
		}
		value, err := json.Marshal(afterValue)
		if err != nil {
			return nil
		}
		if beforeValue, ok := before[key]; ok {
			previous, err := json.Marshal(beforeValue)
			if err != nil {
				return nil
			}
			if bytes.Equal(previous, value) {
				continue
			}
		}
		ops = append(ops, PatchOp{Domain: contracts.DomainRepoRefs, Op: PatchOpUpsert, ID: key, Value: value})
	}
	return ops
}

func fileTreeEntryOps(before, after []contracts.File) []PatchOp {
	previous := make(map[string]string, len(before))
	for _, file := range before {
		encoded, err := json.Marshal(file)
		if err != nil {
			return nil
		}
		previous[file.ID] = string(encoded)
	}
	index := make(map[string]int, len(after))
	budget := 0
	encodedAfter := make([]json.RawMessage, len(after))
	for i, file := range after {
		index[file.ID] = i
		encoded, err := json.Marshal(file)
		if err != nil {
			return nil
		}
		encodedAfter[i] = encoded
		budget += len(encoded)
	}
	const perOp = 96
	used := 0
	ops := make([]PatchOp, 0, len(after))
	for _, file := range before {
		if _, keep := index[file.ID]; keep {
			continue
		}
		used += perOp + len(file.ID)
		if used > budget {
			return nil
		}
		ops = append(ops, PatchOp{Domain: contracts.DomainFiles, Op: PatchOpRemove, ID: file.ID})
	}
	for i, file := range after {
		was, existed := previous[file.ID]
		if existed && was == string(encodedAfter[i]) {
			continue
		}
		used += perOp + len(file.ID) + len(encodedAfter[i])
		if used > budget {
			return nil
		}
		op := PatchOp{
			Domain: contracts.DomainFiles, Op: PatchOpUpsert, ID: file.ID, Value: encodedAfter[i],
		}
		if !existed {
			op.Position = PatchPositionIndexPrefix + strconv.Itoa(i)
		}
		ops = append(ops, op)
	}
	return ops
}
