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
	PatchOpReorder       = "reorder"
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
	IDs       []string         `json:"ids,omitempty"`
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

var ErrPatchReorderIDs = errors.New(`patch reorder ids are not a permutation of the current entries (wire code reorder-ids)`)

type PatchReport struct {
	Upserts      int
	Removes      int
	NoopRemovals int
}

var itemDomainIDField = map[contracts.Domain]string{
	contracts.DomainSessions:       "id",
	contracts.DomainRuns:           "id",
	contracts.DomainQueue:          "id",
	contracts.DomainAutomations:    "id",
	contracts.DomainAutomationRuns: "id",
	contracts.DomainTerminals:      "id",
	contracts.DomainProjects:       "id",
	contracts.DomainDevices:        "id",
	contracts.DomainFiles:          "id",
	contracts.DomainChanges:        "id",
	contracts.DomainCommits:        "sha",
}

var mapOpDomains = map[contracts.Domain]bool{
	contracts.DomainMetrics:  true,
	contracts.DomainRepoRefs: true,
}

var idlessPatchOps = map[string]bool{
	PatchOpPatchSettings: true,
	PatchOpReorder:       true,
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
			staged.Messages = contracts.MergeMessages(staged.Messages, carried)
			continue
		}
		if domain.Domain == contracts.DomainSessions {
			sessionsDomainReplaced = true
		}
		if err := clearDomainField(field(&staged)); err != nil {
			return false, report, fmt.Errorf("patch domain %s: %w", domain.Domain, err)
		}
		if err := json.Unmarshal(domain.Value, field(&staged)); err != nil {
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
		staged.Messages = contracts.PruneMessages(staged.Messages, snapshot.Sessions, staged.Sessions)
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
		if !mapOpDomains[op.Domain] {
			if _, err := parsePatchOpPosition(op.Position); err != nil {
				return err
			}
		}
	}
	switch op.Op {
	case PatchOpUpsert, PatchOpRemove:
		if mapOpDomains[op.Domain] {
			if op.Op == PatchOpUpsert {
				if err := validateMapEntryValue(op); err != nil {
					return err
				}
			}
			return nil
		}
		if _, known := itemDomainIDField[op.Domain]; !known {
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
	case PatchOpReorder:
		if op.Domain != contracts.DomainSessions {
			return fmt.Errorf("%w: %s has no reorderable order", ErrPatchOpDomain, op.Domain)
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

func reorderEntries(items []json.RawMessage, idField string, ids []string) ([]json.RawMessage, error) {
	if len(ids) != len(items) {
		return nil, fmt.Errorf("%w: %d ids for %d entries", ErrPatchReorderIDs, len(ids), len(items))
	}
	byID := make(map[string]json.RawMessage, len(items))
	for _, item := range items {
		id, err := encodedEntryID(item, idField)
		if err != nil {
			return nil, fmt.Errorf("%w: entry has no usable %s: %v", ErrPatchReorderIDs, idField, err)
		}
		if _, duplicate := byID[id]; duplicate {
			return nil, fmt.Errorf("%w: the section holds id %q twice", ErrPatchReorderIDs, id)
		}
		byID[id] = item
	}
	seen := make(map[string]bool, len(ids))
	reordered := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("%w: empty id", ErrPatchReorderIDs)
		}
		if seen[id] {
			return nil, fmt.Errorf("%w: id %q repeats", ErrPatchReorderIDs, id)
		}
		seen[id] = true
		item, known := byID[id]
		if !known {
			return nil, fmt.Errorf("%w: id %q is not in the section", ErrPatchReorderIDs, id)
		}
		reordered = append(reordered, item)
	}
	return reordered, nil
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

func applyPatchOps(snapshot *contracts.Snapshot, ops []PatchOp) (PatchReport, error) {
	report := PatchReport{}
	if len(ops) == 0 {
		return report, nil
	}
	var order []contracts.Domain
	grouped := make(map[contracts.Domain][]PatchOp, len(ops))
	for _, op := range ops {
		if _, seen := grouped[op.Domain]; !seen {
			order = append(order, op.Domain)
		}
		grouped[op.Domain] = append(grouped[op.Domain], op)
	}
	commits := make([]func() error, 0, len(order))
	for _, domain := range order {
		switch {
		case domain == contracts.DomainMessages:
			upserts, removes, noops, messages, err := applyMessageOps(snapshot, grouped[domain])
			if err != nil {
				return PatchReport{}, err
			}
			report.Upserts += upserts
			report.Removes += removes
			report.NoopRemovals += noops
			commits = append(commits, func() error { snapshot.Messages = messages; return nil })
		case mapOpDomains[domain]:
			upserts, removes, noops, entries, err := applyMapDomainOps(snapshot, domain, grouped[domain])
			if err != nil {
				return PatchReport{}, fmt.Errorf("patch domain %s: %w", domain, err)
			}
			report.Upserts += upserts
			report.Removes += removes
			report.NoopRemovals += noops
			commits = append(commits, func() error { return storeMapDomain(snapshot, domain, entries) })
		case domain == contracts.DomainSettings:
			settings := snapshot.Settings
			upserts, err := applySettingsOps(&settings, grouped[domain])
			if err != nil {
				return PatchReport{}, fmt.Errorf("patch domain %s: %w", domain, err)
			}
			report.Upserts += upserts
			commits = append(commits, func() error { snapshot.Settings = settings; return nil })
		default:
			items, err := itemDomainEntries(snapshot, domain)
			if err != nil {
				return PatchReport{}, fmt.Errorf("patch domain %s: %w", domain, err)
			}
			upserts, removes, noops, reordered, err := applyListDomainOps(items, domain, grouped[domain])
			if err != nil {
				return PatchReport{}, err
			}
			report.Upserts += upserts
			report.Removes += removes
			report.NoopRemovals += noops
			commits = append(commits, func() error {
				if err := storeItemDomain(snapshot, domain, reordered); err != nil {
					return fmt.Errorf("patch domain %s: %w", domain, err)
				}
				return nil
			})
		}
	}
	for _, commit := range commits {
		if err := commit(); err != nil {
			return PatchReport{}, err
		}
	}
	return report, nil
}

func applyListDomainOps(items []json.RawMessage, domain contracts.Domain, ops []PatchOp) (upserts, removes, noops int, reordered []json.RawMessage, err error) {
	idField := itemDomainIDField[domain]
	for _, op := range ops {
		if op.Op == PatchOpReorder {
			items, err = reorderEntries(items, idField, op.IDs)
			if err != nil {
				return 0, 0, 0, nil, fmt.Errorf("patch op reorder on %s: %w", domain, err)
			}
			continue
		}
		index := slices.IndexFunc(items, func(item json.RawMessage) bool {
			entryID, entryErr := encodedEntryID(item, idField)
			return entryErr == nil && entryID == op.ID
		})
		switch op.Op {
		case PatchOpUpsert:
			if entryID, valueErr := encodedEntryID(op.Value, idField); valueErr != nil || entryID != op.ID {
				if valueErr != nil {
					return 0, 0, 0, nil, fmt.Errorf("patch op upsert on %s: %w", domain, valueErr)
				}
				return 0, 0, 0, nil, fmt.Errorf("patch op upsert on %s: id %q does not match the value's %s %q", domain, op.ID, idField, entryID)
			}
			position, positionErr := parsePatchOpPosition(op.Position)
			if positionErr != nil {
				return 0, 0, 0, nil, positionErr
			}
			if index >= 0 {
				items[index] = op.Value
			} else {
				items = slices.Insert(items, position.insertIndex(len(items)), op.Value)
			}
			upserts++
		case PatchOpRemove:
			if index < 0 {
				noops++
				continue
			}
			items = slices.Delete(items, index, index+1)
			removes++
		}
	}
	return upserts, removes, noops, items, nil
}

func applyMapDomainOps(snapshot *contracts.Snapshot, domain contracts.Domain, ops []PatchOp) (upserts, removes, noops int, entries map[string]json.RawMessage, err error) {
	entries, err = mapDomainEntries(snapshot, domain)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	for _, op := range ops {
		switch op.Op {
		case PatchOpUpsert:
			entries[op.ID] = op.Value
			upserts++
		case PatchOpRemove:
			if _, exists := entries[op.ID]; !exists {
				noops++
				continue
			}
			delete(entries, op.ID)
			removes++
		}
	}
	return upserts, removes, noops, entries, nil
}

func applySettingsOps(settings *contracts.Settings, ops []PatchOp) (upserts int, err error) {
	for _, op := range ops {
		written, err := applySettingsFields(settings, op.Value)
		if err != nil {
			return 0, err
		}
		if written > 0 {
			upserts++
		}
	}
	return upserts, nil
}

func applyMessageOps(snapshot *contracts.Snapshot, ops []PatchOp) (upserts, removes, noops int, messages map[string][]contracts.Message, err error) {
	messages = make(map[string][]contracts.Message)
	for _, op := range ops {
		list, owned := messages[op.SessionID]
		if !owned {
			list = slices.Clip(snapshot.Messages[op.SessionID])
		}
		index := messageIndex(list, op.ID)
		if index >= 0 && !owned {
			list = slices.Clone(list)
		}
		switch op.Op {
		case PatchOpUpsertMessage:
			position, positionErr := parsePatchOpPosition(op.Position)
			if positionErr != nil {
				return 0, 0, 0, nil, positionErr
			}
			var message contracts.Message
			if err := json.Unmarshal(op.Value, &message); err != nil {
				return 0, 0, 0, nil, fmt.Errorf("patch op upsertMessage: %w", err)
			}
			if message.ID != op.ID {
				return 0, 0, 0, nil, fmt.Errorf("patch op upsertMessage: id %q does not match the value's id %q", op.ID, message.ID)
			}
			if index >= 0 {
				list[index] = message
			} else {
				list = slices.Insert(list, position.insertIndex(len(list)), message)
			}
			messages[op.SessionID] = list
			upserts++
		case PatchOpRemoveMessage:
			if index < 0 {
				noops++
				continue
			}
			messages[op.SessionID] = slices.Delete(list, index, index+1)
			removes++
		}
	}
	return upserts, removes, noops, contracts.MergeMessages(snapshot.Messages, messages), nil
}

func itemDomainEntries(snapshot *contracts.Snapshot, domain contracts.Domain) ([]json.RawMessage, error) {
	field, known := domainField[domain]
	if !known {
		return nil, fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	encoded, err := json.Marshal(field(snapshot))
	if err != nil {
		return nil, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func mapDomainEntries(snapshot *contracts.Snapshot, domain contracts.Domain) (map[string]json.RawMessage, error) {
	field, known := domainField[domain]
	if !known {
		return nil, fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	if !mapOpDomains[domain] {
		return nil, fmt.Errorf("%w: %s is not a map of id-addressed entries", ErrPatchOpDomain, domain)
	}
	encoded, err := json.Marshal(field(snapshot))
	if err != nil {
		return nil, err
	}
	entries := make(map[string]json.RawMessage)
	if err := json.Unmarshal(encoded, &entries); err != nil {
		return nil, err
	}
	if entries == nil {
		entries = make(map[string]json.RawMessage)
	}
	return entries, nil
}

func storeItemDomain(snapshot *contracts.Snapshot, domain contracts.Domain, items []json.RawMessage) error {
	field, known := domainField[domain]
	if !known {
		return fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	if err := clearItemDomain(field(snapshot)); err != nil {
		return fmt.Errorf("%w: %s", ErrPatchOpDomain, domain)
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, field(snapshot))
}

func clearDomainField(field any) error {
	value := reflect.ValueOf(field)
	if value.Kind() != reflect.Pointer {
		return errors.New("not a section")
	}
	switch value.Elem().Kind() {
	case reflect.Slice, reflect.Map, reflect.Struct:
		value.Elem().SetZero()
		return nil
	}
	return errors.New("not a list, a map or an object")
}

func clearItemDomain(field any) error {
	return clearDomainField(field)
}

func storeMapDomain(snapshot *contracts.Snapshot, domain contracts.Domain, entries map[string]json.RawMessage) error {
	field, known := domainField[domain]
	if !known {
		return fmt.Errorf("%w: %s", ErrUnknownDomain, domain)
	}
	value := reflect.ValueOf(field(snapshot))
	if value.Kind() != reflect.Pointer || value.Elem().Kind() != reflect.Map {
		return fmt.Errorf("%w: %s is not a map", ErrPatchOpDomain, domain)
	}
	value.Elem().SetZero()
	encoded, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, field(snapshot))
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
	_, known := itemDomainIDField[domain]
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
	return slices.IndexFunc(messages, func(m contracts.Message) bool { return m.ID == id })
}
