package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

type DomainPatch struct {
	Domain contracts.Domain `json:"domain"`
	Value  json.RawMessage  `json:"value"`
}

const (
	PatchOpUpsert        = "upsert"
	PatchOpRemove        = "remove"
	PatchOpUpsertMessage = "upsertMessage"
	PatchOpRemoveMessage = "removeMessage"
	PatchOpPatchSettings = "patchSettings"
	PatchOpSessionOrder  = "sessionOrder"
)

const (
	PatchPositionHead        = "head"
	PatchPositionTail        = "tail"
	PatchPositionIndexPrefix = "index:"
)

type PatchOp struct {
	Domain    contracts.Domain `json:"domain"`
	Op        string           `json:"op"`
	SessionID string           `json:"sessionId,omitempty"`
	ID        string           `json:"id,omitempty"`
	Ranks     []SessionRank    `json:"ranks,omitempty"`
	Position  string           `json:"position,omitempty"`
	Value     json.RawMessage  `json:"value,omitempty"`
}

type PatchSet struct {
	Revision uint64        `json:"revision"`
	Sequence uint64        `json:"sequence"`
	Base     uint64        `json:"baseRevision"`
	Domains  []DomainPatch `json:"domains"`
	Ops      []PatchOp     `json:"ops,omitempty"`
}

var ErrStalePatch = errors.New("patch is stale")

var ErrUnknownDomain = errors.New("patch names an unknown domain")

var ErrUnknownPatchOp = errors.New("patch names an unknown op")

var ErrPatchOpDomain = errors.New("patch op does not apply to this domain")

var ErrPatchOpPosition = errors.New("patch op names an unknown position")

var ErrPatchSettingsField = errors.New(`patchSettings names an unsupported field (wire code settings-field)`)

var ErrSessionOrder = errors.New("invalid session order")

type PatchReport struct {
	Upserts      int
	Removes      int
	NoopRemovals int
}

type entryPatch func(*contracts.Snapshot, []PatchOp, *PatchReport) error

var itemDomains = map[contracts.Domain]entryPatch{
	contracts.DomainSessions:    listPatch("id", func(s *contracts.Session) string { return s.ID }),
	contracts.DomainRuns:        listPatch("id", func(r *contracts.Run) string { return r.ID }),
	contracts.DomainQueue:       listPatch("id", func(m *contracts.QueuedMessage) string { return m.ID }),
	contracts.DomainAutomations: listPatch("id", func(a *contracts.Automation) string { return a.ID }),
	contracts.DomainTerminals:   listPatch("id", func(t *contracts.Terminal) string { return t.ID }),
	contracts.DomainProjects:    listPatch("id", func(p *contracts.Project) string { return p.ID }),
	contracts.DomainDevices:     listPatch("id", func(d *contracts.Device) string { return d.ID }),
	contracts.DomainFiles:       listPatch("id", func(f *contracts.File) string { return f.ID }),
	contracts.DomainChanges:     listPatch("id", func(c *contracts.Change) string { return c.ID }),
	contracts.DomainCommits:     listPatch("sha", func(c *contracts.Commit) string { return c.SHA }),
}

var mapOpDomains = map[contracts.Domain]entryPatch{
	contracts.DomainMetrics:  applyMapOps[contracts.ConversationMetrics],
	contracts.DomainRepoRefs: applyMapOps[contracts.RepoRefs],
}

var idlessPatchOps = map[string]bool{
	PatchOpPatchSettings: true,
	PatchOpSessionOrder:  true,
}

func (p PatchSet) Bytes() (int, error) {
	encoded, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	return len(encoded), nil
}

func ApplyPatch(snapshot *contracts.Snapshot, patch PatchSet) (bool, error) {
	applied, _, err := ApplyPatchReport(snapshot, patch)
	return applied, err
}

func ApplyPatchReport(snapshot *contracts.Snapshot, patch PatchSet) (bool, PatchReport, error) {
	report := PatchReport{}
	if snapshot == nil {
		return false, report, errors.New("apply patch: no snapshot")
	}
	if patch.Revision <= snapshot.Revision {
		return false, report, ErrStalePatch
	}
	for _, domain := range patch.Domains {
		if _, known := domainField[domain.Domain]; !known {
			return false, report, fmt.Errorf("%w: %s", ErrUnknownDomain, domain.Domain)
		}
		if len(domain.Value) == 0 {
			return false, report, fmt.Errorf("patch domain %s has no value", domain.Domain)
		}
	}
	for _, op := range patch.Ops {
		if err := validatePatchOp(op); err != nil {
			return false, report, err
		}
	}
	staged := *snapshot
	sessionsDomainReplaced := false
	for _, domain := range patch.Domains {
		field, _ := domainField[domain.Domain]
		if domain.Domain == contracts.DomainMessages {
			var carried map[string][]contracts.Message
			if err := json.Unmarshal(domain.Value, &carried); err != nil {
				return false, report, fmt.Errorf("patch domain %s: %w", domain.Domain, err)
			}
			staged.Messages = projection.MergeMessages(staged.Messages, carried)
			continue
		}
		if domain.Domain == contracts.DomainSessions {
			sessionsDomainReplaced = true
		}
		target := field(&staged)
		reflect.ValueOf(target).Elem().SetZero()
		if err := json.Unmarshal(domain.Value, target); err != nil {
			return false, report, fmt.Errorf("patch domain %s: %w", domain.Domain, err)
		}
	}
	ops, err := applyPatchOps(&staged, patch.Ops)
	if err != nil {
		return false, report, err
	}
	if sessionsDomainReplaced || slices.ContainsFunc(patch.Ops, func(op PatchOp) bool {
		return op.Domain == contracts.DomainSessions && op.Op == PatchOpRemove
	}) {
		staged.Messages = projection.PruneMessages(staged.Messages, snapshot.Sessions, staged.Sessions)
	}
	staged.Revision = patch.Revision
	*snapshot = staged
	return true, ops, nil
}

func validatePatchOp(op PatchOp) error {
	if _, known := domainField[op.Domain]; !known {
		return fmt.Errorf("%w: %s", ErrUnknownDomain, op.Domain)
	}
	if op.ID == "" && !idlessPatchOps[op.Op] {
		return fmt.Errorf("patch op %q on %s has no id", op.Op, op.Domain)
	}
	if op.Op == PatchOpUpsert || op.Op == PatchOpUpsertMessage {
		if mapOpDomains[op.Domain] == nil {
			if _, err := parsePatchOpPosition(op.Position); err != nil {
				return err
			}
		}
	}
	switch op.Op {
	case PatchOpUpsert, PatchOpRemove:
		if mapOpDomains[op.Domain] != nil {
			if op.Op == PatchOpUpsert {
				if err := validateMapEntryValue(op); err != nil {
					return err
				}
			}
			return nil
		}
		if _, known := itemDomains[op.Domain]; !known {
			return fmt.Errorf("%w: %s is not a list of id-addressed entries", ErrPatchOpDomain, op.Domain)
		}
		if op.Op == PatchOpUpsert && len(op.Value) == 0 {
			return fmt.Errorf("patch op upsert on %s has no value", op.Domain)
		}
	case PatchOpUpsertMessage, PatchOpRemoveMessage:
		if op.Domain != contracts.DomainMessages {
			return fmt.Errorf("%w: %s does not hold messages", ErrPatchOpDomain, op.Domain)
		}
		if op.SessionID == "" {
			return fmt.Errorf("patch op %s needs a sessionId", op.Op)
		}
		if op.Op == PatchOpUpsertMessage && len(op.Value) == 0 {
			return errors.New("patch op upsertMessage has no value")
		}
	case PatchOpPatchSettings:
		if op.Domain != contracts.DomainSettings {
			return fmt.Errorf("%w: %s is not the settings object", ErrPatchOpDomain, op.Domain)
		}
		if len(op.Value) == 0 {
			return errors.New("patch op patchSettings has no value")
		}
		if err := validateSettingsFields(op.Value); err != nil {
			return err
		}
	case PatchOpSessionOrder:
		if op.Domain != contracts.DomainSessions {
			return fmt.Errorf("%w: %s has no session order", ErrPatchOpDomain, op.Domain)
		}
		if len(op.Ranks) == 0 {
			return ErrSessionOrder
		}
	default:
		return fmt.Errorf("%w: %q", ErrUnknownPatchOp, op.Op)
	}
	return nil
}

func validateMapEntryValue(op PatchOp) error {
	if len(op.Value) == 0 {
		return fmt.Errorf("patch op upsert on %s has no value", op.Domain)
	}
	if isJSONNull(op.Value) {
		return fmt.Errorf("patch op upsert on %s: the value is null", op.Domain)
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(op.Value, &entry); err != nil {
		return fmt.Errorf("patch op upsert on %s: the value is not an object: %w", op.Domain, err)
	}
	return nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

type settingsField struct {
	path  string
	read  func(contracts.Settings) any
	write func(*contracts.Settings, json.RawMessage) error
}

var settingsFields = []settingsField{
	{
		path: "revision",
		read: func(settings contracts.Settings) any { return settings.Revision },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			var revision uint64
			if err := json.Unmarshal(raw, &revision); err != nil || revision == 0 {
				return fmt.Errorf("%w: expected a positive settings revision", ErrPatchSettingsField)
			}
			settings.Revision = revision
			return nil
		},
	},
	{
		path: "appearance.mode",
		read: func(settings contracts.Settings) any { return settings.Appearance.Mode },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsString(raw, &settings.Appearance.Mode)
		},
	},
	{
		path: "appearance.themeId",
		read: func(settings contracts.Settings) any { return settings.Appearance.ThemeID },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsString(raw, &settings.Appearance.ThemeID)
		},
	},
	{
		path: "appearance.fontSize",
		read: func(settings contracts.Settings) any { return settings.Appearance.FontSize },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsNumber(raw, &settings.Appearance.FontSize)
		},
	},
	{
		path: "appearance.codeFontSize",
		read: func(settings contracts.Settings) any { return settings.Appearance.CodeFontSize },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsNumber(raw, &settings.Appearance.CodeFontSize)
		},
	},
	{
		path: "appearance.reduceMotion",
		read: func(settings contracts.Settings) any { return settings.Appearance.ReduceMotion },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsBool(raw, &settings.Appearance.ReduceMotion)
		},
	},
	{
		path: "appearance.pauseInBackground",
		read: func(settings contracts.Settings) any { return settings.Appearance.PauseInBackground },
		write: func(settings *contracts.Settings, raw json.RawMessage) error {
			return writeSettingsBool(raw, &settings.Appearance.PauseInBackground)
		},
	},
}

func settingsFieldPath(path string) *settingsField {
	for i := range settingsFields {
		if settingsFields[i].path == path {
			return &settingsFields[i]
		}
	}
	return nil
}

func SettingsFieldPaths() []string {
	paths := make([]string, len(settingsFields))
	for i, field := range settingsFields {
		paths[i] = field.path
	}
	return paths
}

func SettingsFieldValues(settings contracts.Settings) map[string]any {
	values := make(map[string]any, len(settingsFields))
	for _, field := range settingsFields {
		values[field.path] = field.read(settings)
	}
	return values
}

func validateSettingsFields(value json.RawMessage) error {
	fields, err := decodeSettingsFields(value)
	if err != nil {
		return err
	}
	for path, raw := range fields {
		field := settingsFieldPath(path)
		if field == nil {
			return fmt.Errorf("%w: %q", ErrPatchSettingsField, path)
		}
		var scratch contracts.Settings
		if err := field.write(&scratch, raw); err != nil {
			return err
		}
	}
	return nil
}

func decodeSettingsFields(value json.RawMessage) (map[string]json.RawMessage, error) {
	if isJSONNull(value) {
		return nil, errors.New("patchSettings value is null, want an object of dotted paths")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(value, &fields); err != nil {
		return nil, fmt.Errorf("patchSettings value is not an object of dotted paths: %w", err)
	}
	return fields, nil
}

func applySettingsFields(settings *contracts.Settings, value json.RawMessage) (int, error) {
	fields, err := decodeSettingsFields(value)
	if err != nil {
		return 0, err
	}
	written := 0
	for _, field := range settingsFields {
		raw, named := fields[field.path]
		if !named {
			continue
		}
		if err := field.write(settings, raw); err != nil {
			return 0, err
		}
		written++
	}
	return written, nil
}

func writeSettingsString(raw json.RawMessage, target *string) error {
	if isJSONNull(raw) {
		return fmt.Errorf("%w: expected a string, got null", ErrPatchSettingsField)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: expected a string, got %s", ErrPatchSettingsField, raw)
	}
	return nil
}

func writeSettingsNumber(raw json.RawMessage, target *float64) error {
	if isJSONNull(raw) {
		return fmt.Errorf("%w: expected a number, got null", ErrPatchSettingsField)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: expected a number, got %s", ErrPatchSettingsField, raw)
	}
	return nil
}

func writeSettingsBool(raw json.RawMessage, target *bool) error {
	if isJSONNull(raw) {
		return fmt.Errorf("%w: expected a boolean, got null", ErrPatchSettingsField)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: expected a boolean, got %s", ErrPatchSettingsField, raw)
	}
	return nil
}

type patchOpPosition struct {
	head  bool
	index int
}

func parsePatchOpPosition(position string) (patchOpPosition, error) {
	switch {
	case position == "" || position == PatchPositionTail:
		return patchOpPosition{index: -1}, nil
	case position == PatchPositionHead:
		return patchOpPosition{head: true, index: -1}, nil
	case strings.HasPrefix(position, PatchPositionIndexPrefix):
		digits := strings.TrimPrefix(position, PatchPositionIndexPrefix)
		if digits == "" {
			return patchOpPosition{}, fmt.Errorf("%w: %q", ErrPatchOpPosition, position)
		}
		for _, r := range digits {
			if r < '0' || r > '9' {
				return patchOpPosition{}, fmt.Errorf("%w: %q", ErrPatchOpPosition, position)
			}
		}
		value, err := strconv.Atoi(digits)
		if err != nil {
			return patchOpPosition{}, fmt.Errorf("%w: %q", ErrPatchOpPosition, position)
		}
		return patchOpPosition{index: value}, nil
	}
	return patchOpPosition{}, fmt.Errorf("%w: %q", ErrPatchOpPosition, position)
}

func (p patchOpPosition) insertIndex(length int) int {
	switch {
	case p.head:
		return 0
	case p.index < 0 || p.index > length:
		return length
	}
	return p.index
}

func applyPatchOps(staged *contracts.Snapshot, ops []PatchOp) (PatchReport, error) {
	var report PatchReport
	if len(ops) == 0 {
		return report, nil
	}
	if !slices.ContainsFunc(ops, func(op PatchOp) bool { return op.Domain != ops[0].Domain }) {
		err := applyDomainOps(staged, ops, &report)
		return report, err
	}

	var order []contracts.Domain
	grouped := make(map[contracts.Domain][]PatchOp)
	for _, op := range ops {
		if _, seen := grouped[op.Domain]; !seen {
			order = append(order, op.Domain)
		}
		grouped[op.Domain] = append(grouped[op.Domain], op)
	}
	for _, domain := range order {
		if err := applyDomainOps(staged, grouped[domain], &report); err != nil {
			return PatchReport{}, err
		}
	}
	return report, nil
}

func applyDomainOps(staged *contracts.Snapshot, ops []PatchOp, report *PatchReport) error {
	domain := ops[0].Domain
	switch {
	case domain == contracts.DomainSessions && slices.ContainsFunc(ops, func(op PatchOp) bool { return op.Op == PatchOpSessionOrder }):
		if len(ops) != 1 {
			return ErrSessionOrder
		}
		sessions, err := applySessionRanks(staged.Sessions, ops[0].Ranks)
		if err != nil {
			return err
		}
		staged.Sessions = sessions
	case domain == contracts.DomainMessages:
		return applyMessageOps(staged, ops, report)
	case domain == contracts.DomainSettings:
		for _, op := range ops {
			written, err := applySettingsFields(&staged.Settings, op.Value)
			if err != nil {
				return fmt.Errorf("patch domain %s: %w", domain, err)
			}
			if written > 0 {
				report.Upserts++
			}
		}
	case mapOpDomains[domain] != nil:
		return mapOpDomains[domain](staged, ops, report)
	default:
		return itemDomains[domain](staged, ops, report)
	}
	return nil
}

// 仅隔离有条目变更的域。嵌套的切片、映射和指针也不能指向旧快照。
func ownDomain[T any](staged *contracts.Snapshot, domain contracts.Domain) (*T, error) {
	field := domainField[domain]
	target, ok := field(staged).(*T)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPatchOpDomain, domain)
	}
	if domain == contracts.DomainQueue {
		// CloneSnapshot 会限制网页标注的大小。补丁必须原样保留已接收的标注。
		staged.Queue = slices.Clone(staged.Queue)
		for i := range staged.Queue {
			m := &staged.Queue[i]
			m.Attachments = slices.Clone(m.Attachments)
			m.Annotations = slices.Clone(m.Annotations)
			for j := range m.Annotations {
				note := &m.Annotations[j]
				note.Path = slices.Clone(note.Path)
				note.Styles = slices.Clone(note.Styles)
			}
		}
		return target, nil
	}
	var selected contracts.Snapshot
	*field(&selected).(*T) = *target
	owned := contracts.CloneSnapshot(selected)
	*target = *field(&owned).(*T)
	return target, nil
}

func listPatch[T any](idField string, id func(*T) string) entryPatch {
	return func(staged *contracts.Snapshot, ops []PatchOp, report *PatchReport) error {
		domain := ops[0].Domain
		target, err := ownDomain[[]T](staged, domain)
		if err != nil {
			return err
		}
		items := *target
		for _, op := range ops {
			index := 0
			for index < len(items) && id(&items[index]) != op.ID {
				index++
			}
			if op.Op == PatchOpRemove {
				if index == len(items) {
					report.NoopRemovals++
					continue
				}
				items = slices.Delete(items, index, index+1)
				report.Removes++
				continue
			}

			entryID, err := encodedEntryID(op.Value, idField)
			if err != nil {
				return fmt.Errorf("patch op upsert on %s: %w", domain, err)
			}
			if entryID != op.ID {
				return fmt.Errorf("patch op upsert on %s: id %q does not match the value's %s %q", domain, op.ID, idField, entryID)
			}
			var entry T
			if err := json.Unmarshal(op.Value, &entry); err != nil {
				return fmt.Errorf("patch domain %s: %w", domain, err)
			}
			if actual := id(&entry); actual != op.ID {
				return fmt.Errorf("patch op upsert on %s: id %q does not match the value's %s %q", domain, op.ID, idField, actual)
			}
			if index < len(items) {
				items[index] = entry
			} else {
				position, err := parsePatchOpPosition(op.Position)
				if err != nil {
					return err
				}
				items = slices.Insert(items, position.insertIndex(len(items)), entry)
			}
			report.Upserts++
		}
		*target = items
		return nil
	}
}

func applyMapOps[T any](staged *contracts.Snapshot, ops []PatchOp, report *PatchReport) error {
	domain := ops[0].Domain
	target, err := ownDomain[map[string]T](staged, domain)
	if err != nil {
		return err
	}
	if *target == nil {
		*target = make(map[string]T)
	}
	entries := *target
	for _, op := range ops {
		if op.Op == PatchOpRemove {
			if _, exists := entries[op.ID]; !exists {
				report.NoopRemovals++
				continue
			}
			delete(entries, op.ID)
			report.Removes++
			continue
		}
		var entry T
		if err := json.Unmarshal(op.Value, &entry); err != nil {
			return fmt.Errorf("patch domain %s: %w", domain, err)
		}
		entries[op.ID] = entry
		report.Upserts++
	}
	return nil
}

func applyMessageOps(staged *contracts.Snapshot, ops []PatchOp, report *PatchReport) error {
	messages := make(map[string][]contracts.Message)
	indices := replacementIndices(staged.Messages[ops[0].SessionID], ops)
	for _, op := range ops {
		list, owned := messages[op.SessionID]
		if !owned {
			list = slices.Clip(staged.Messages[op.SessionID])
		}
		index, found := indices[op.ID]
		if !found {
			index = messageIndex(list, op.ID)
		}
		if op.Op == PatchOpRemoveMessage {
			if index < 0 {
				report.NoopRemovals++
				continue
			}
			if !owned {
				list = slices.Clone(list)
			}
			messages[op.SessionID] = slices.Delete(list, index, index+1)
			report.Removes++
			continue
		}
		var message contracts.Message
		if err := json.Unmarshal(op.Value, &message); err != nil {
			return fmt.Errorf("patch op upsertMessage: %w", err)
		}
		if message.ID != op.ID {
			return fmt.Errorf("patch op upsertMessage: id %q does not match the value's id %q", op.ID, message.ID)
		}
		if index >= 0 {
			if !owned {
				list = slices.Clone(list)
			}
			list[index] = message
		} else {
			position, err := parsePatchOpPosition(op.Position)
			if err != nil {
				return err
			}
			list = slices.Insert(list, position.insertIndex(len(list)), message)
		}
		messages[op.SessionID] = list
		report.Upserts++
	}
	staged.Messages = projection.MergeMessages(staged.Messages, messages)
	return nil
}

// 同一会话批量替换已有消息时，位置不会改变。只为本批 ID 记录第一次出现的位置。
func replacementIndices(messages []contracts.Message, ops []PatchOp) map[string]int {
	if len(ops) < 8 || len(messages) < len(ops) {
		return nil
	}
	indices := make(map[string]int, len(ops))
	for _, op := range ops {
		if op.SessionID != ops[0].SessionID || op.Op != PatchOpUpsertMessage {
			return nil
		}
		indices[op.ID] = -1
	}
	remaining := len(indices)
	for i := range messages {
		id := messages[i].ID
		if index, ok := indices[id]; ok && index < 0 {
			indices[id] = i
			remaining--
			if remaining == 0 {
				return indices
			}
		}
	}
	return nil
}

func encodedEntryID(raw json.RawMessage, field string) (string, error) {
	var head map[string]json.RawMessage
	if err := json.Unmarshal(raw, &head); err != nil {
		return "", err
	}
	value, ok := head[field]
	if !ok {
		return "", fmt.Errorf("entry has no %q field", field)
	}
	var id string
	if err := json.Unmarshal(value, &id); err != nil {
		return "", err
	}
	return id, nil
}

func ItemDomain(domain contracts.Domain) bool {
	_, known := itemDomains[domain]
	return known
}

func VerifyEntryOps(domain contracts.Domain, before json.RawMessage, ops []PatchOp) ([]byte, error) {
	field, known := domainField[domain]
	if !known {
		return nil, fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	if len(before) == 0 {
		return nil, fmt.Errorf("verify entry ops: %s has no value to start from", domain)
	}
	for _, op := range ops {
		if op.Domain != domain {
			return nil, fmt.Errorf("%w: op for %s cannot verify %s", ErrPatchOpDomain, op.Domain, domain)
		}
	}
	scratch := contracts.Snapshot{}
	if err := json.Unmarshal(before, field(&scratch)); err != nil {
		return nil, fmt.Errorf("verify entry ops: %s: %w", domain, err)
	}
	if _, _, err := ApplyPatchReport(&scratch, PatchSet{Revision: 1, Ops: ops}); err != nil {
		return nil, err
	}
	encoded, encodedOK := DomainValue(scratch, domain)
	if !encodedOK {
		return nil, fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	return encoded, nil
}

func messageIndex(messages []contracts.Message, id string) int {
	for i := range messages {
		if messages[i].ID == id {
			return i
		}
	}
	return -1
}
