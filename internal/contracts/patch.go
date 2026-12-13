// Package contracts' patch vocabulary: one typed delta the host sends instead of
// a whole snapshot, plus the single applier both desktop and remote clients use.
package contracts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// PatchDomain names the snapshot section a patch replaces. Domains are whole
// sections on purpose: a metadata event then carries the section that changed
// instead of megabytes of everything. Sections that other clients must still be
// able to merge wholesale also travel as whole sections, so a frame is never a
// partial picture of the state.
type PatchDomain string

const (
	DomainSessions            PatchDomain = "sessions"
	DomainSessionGroups       PatchDomain = "sessionGroups"
	DomainMessages            PatchDomain = "messages"
	DomainRuns                PatchDomain = "runs"
	DomainQueue               PatchDomain = "queue"
	DomainAutomations         PatchDomain = "automations"
	DomainAutomationRuns      PatchDomain = "automationRuns"
	DomainWorkflowRuns        PatchDomain = "workflowRuns"
	DomainWorkflowDefinitions PatchDomain = "workflowDefinitions"
	DomainContextUsage        PatchDomain = "contextUsage"
	DomainBackgroundTasks     PatchDomain = "backgroundTasks"
	DomainTerminals           PatchDomain = "terminals"
	DomainProjects            PatchDomain = "projects"
	DomainFiles               PatchDomain = "files"
	DomainChanges             PatchDomain = "changes"
	DomainCommits             PatchDomain = "commits"
	DomainRepoRefs            PatchDomain = "repoRefs"
	DomainModels              PatchDomain = "models"
	DomainProviders           PatchDomain = "providers"
	DomainSettings            PatchDomain = "settings"
	DomainMetrics             PatchDomain = "metrics"
	DomainAttachments         PatchDomain = "attachments"
	DomainPlugins             PatchDomain = "plugins"
	DomainIntegrations        PatchDomain = "integrations"
	DomainModelCatalog        PatchDomain = "modelCatalog"
	DomainCapabilities        PatchDomain = "capabilities"
	DomainDevices             PatchDomain = "devices"
)

// AllPatchDomains lists every domain Applier accepts. A domain outside this set
// is a protocol bug, never a silent skip: clients must not guess.
var AllPatchDomains = []PatchDomain{
	DomainSessions, DomainSessionGroups, DomainMessages, DomainRuns, DomainQueue,
	DomainAutomations, DomainAutomationRuns, DomainWorkflowRuns, DomainWorkflowDefinitions,
	DomainContextUsage, DomainBackgroundTasks, DomainTerminals, DomainProjects, DomainFiles, DomainChanges,
	DomainCommits, DomainRepoRefs, DomainModels, DomainProviders, DomainSettings, DomainMetrics,
	DomainAttachments, DomainPlugins, DomainIntegrations, DomainModelCatalog,
	DomainCapabilities, DomainDevices,
}

// DomainPatch replaces one snapshot section. Value is the section encoded exactly
// as the snapshot would encode it, so an applier never re-states a schema.
type DomainPatch struct {
	Domain PatchDomain     `json:"domain"`
	Value  json.RawMessage `json:"value"`
}

// The six entry-level operations, spelled exactly as the client spells them
// (the Go applier below is the single source of truth; the former Dart client
// was removed on 2026-12-01):
//
//   - "upsert"/"remove" address one entry by its id — a slot of a list domain, or
//     a key of a map domain (`metrics`);
//   - "upsertMessage"/"removeMessage" address one message inside the message map,
//     keyed by session first and by message id second;
//   - "patchSettings" writes the field paths a `settings` value names, one dotted
//     path per key, leaving every other field alone;
//   - "reorder" carries the complete new order of a `sessions` list.
//
// The last two write one whole section in place, so they are "idless" ops: they
// name their target by the value (settings) or by the id list (reorder), never
// by a single entry id.
const (
	PatchOpUpsert        = "upsert"
	PatchOpRemove        = "remove"
	PatchOpUpsertMessage = "upsertMessage"
	PatchOpRemoveMessage = "removeMessage"
	PatchOpPatchSettings = "patchSettings"
	PatchOpReorder       = "reorder"
)

// 条目级 upsert 的位置语义：**新 id** 插到哪里。
//
//   - "head"：插到列表首位（宿主新建会话就是这么插的，见 newSessionLocked）；
//   - "tail"（默认，字段可省略）：追加到尾部；
//   - "index:<n>"：插到第 n 位，越界按 tail。
//
// 位置只在插入新条目时有意义：id 已在列表里时 upsert 一律原地覆盖，顺序不变
// （否则一条“改标题”的帧会把行挪到别处）。remove 忽略 position——删除不产生位置。
const (
	PatchPositionHead        = "head"
	PatchPositionTail        = "tail"
	PatchPositionIndexPrefix = "index:"
)

// PatchOp is one entry-level change inside a section. A whole-section value for
// `sessions` is already kilobytes with a handful of conversations, so the host
// sends the one row an event touched instead. Ops always apply after the
// Domains of the same frame, in order. A list domain is addressed entry by entry
// (`id`); a map domain (`metrics`) is addressed by its key (`id`); `settings` is
// addressed field by field (`patchSettings`); `sessions` also accepts the
// complete new order (`reorder`).
//
// SessionID is set only by the message ops, where it names the conversation the
// message belongs to. Value is the entry encoded exactly as the snapshot would
// encode it (id included), so an applier never re-states a schema; for
// `patchSettings` it is the dotted-path → new-value object instead.
//
// IDs is set only by `reorder` and holds the complete new order of the section:
// a permutation of the ids the client already has, each exactly once.
//
// Position places a **newly inserted** entry of a list domain (see
// PatchPositionHead). It is part of the vocabulary, not a hint: an applier that
// ignored it would order an ordered list differently from the host, so an
// unknown value is rejected with ErrPatchOpPosition instead of guessed.
type PatchOp struct {
	Domain    PatchDomain     `json:"domain"`
	Op        string          `json:"op"`
	SessionID string          `json:"sessionId,omitempty"`
	ID        string          `json:"id,omitempty"`
	IDs       []string        `json:"ids,omitempty"`
	Position  string          `json:"position,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
}

// PatchSet is one delta from BaseRevision to Revision. Sequence mirrors the
// event sequence so a client can drop stale frames without touching state.
//
// Domains are whole-section replacements; Ops are entry-level changes applied
// after them. A host that cannot prove an entry-level change is equivalent
// sends the whole section instead, which is why both shapes share one frame.
type PatchSet struct {
	Revision uint64        `json:"revision"`
	Sequence uint64        `json:"sequence"`
	Base     uint64        `json:"baseRevision"`
	Domains  []DomainPatch `json:"domains"`
	Ops      []PatchOp     `json:"ops,omitempty"`
}

// ErrStalePatch means the client already applied this revision or a newer one.
var ErrStalePatch = errors.New("patch is stale")

// ErrUnknownDomain means the frame names a section this build does not know.
var ErrUnknownDomain = errors.New("patch names an unknown domain")

// ErrUnknownPatchOp means the frame names an entry-level operation this build
// does not implement.
var ErrUnknownPatchOp = errors.New("patch names an unknown op")

// ErrPatchOpDomain means an entry-level operation was addressed to a section
// that does not hold id-addressed entries.
var ErrPatchOpDomain = errors.New("patch op does not apply to this domain")

// ErrPatchOpPosition means an entry-level upsert named a position this build
// does not implement. Positions order an ordered list, so guessing one would put
// the entry in the wrong slot: the frame is rejected instead.
var ErrPatchOpPosition = errors.New("patch op names an unknown position")

// ErrPatchSettingsField means a `patchSettings` op named a field path this build
// does not project, or gave a listed path a value of the wrong JSON kind. The
// client reports the same two conditions under one wire code, "settings-field",
// so both sides reject the same frame for the same reason: a silently written
// field would be state no screen can read back and no command can send again.
var ErrPatchSettingsField = errors.New(`patchSettings names an unsupported field (wire code settings-field)`)

// ErrPatchReorderIDs means a `reorder` op's ids are not a permutation of the
// entries the receiver holds: another count, a repeat, an empty id, or an id the
// receiver does not have. Repairing any of those by guessing would grow,
// duplicate or drop a row, so the frame is rejected as a whole (wire code
// "reorder-ids").
var ErrPatchReorderIDs = errors.New(`patch reorder ids are not a permutation of the current entries (wire code reorder-ids)`)

// PatchReport counts what an entry-level patch did. NoopRemovals counts removes
// whose id was already absent: a removal of something the client does not have
// is not an error, because the frame is a delta over an authoritative state.
type PatchReport struct {
	Upserts      int
	Removes      int
	NoopRemovals int
}

// itemDomainIDField is the one table that says which domains are lists of
// id-addressed entries, and which JSON field carries that id. A domain missing
// from this table accepts whole-section values only.
var itemDomainIDField = map[PatchDomain]string{
	DomainSessions:       "id",
	DomainRuns:           "id",
	DomainQueue:          "id",
	DomainAutomations:    "id",
	DomainAutomationRuns: "id",
	DomainWorkflowRuns:   "id",
	DomainTerminals:      "id",
	DomainProjects:       "id",
	DomainDevices:        "id",
	DomainFiles:          "id",
	DomainChanges:        "id",
	DomainCommits:        "sha",
}

// mapOpDomains is the second table, mirroring the client's: domains whose
// section is a **map keyed by id** rather than a list of rows, and that
// therefore take `upsert`/`remove` against that key instead of a slot. The entry
// carries no id of its own — the key is the id — so these domains skip the list
// domains' "the value must declare the op's id" agreement check.
//
// `metrics` is sessionId → ConversationMetrics on the host (Snapshot.Metrics).
// `messages` is the same shape of section but deliberately absent: it has a
// second key (sessionId) beside the entry id, so it keeps its own
// `upsertMessage`/`removeMessage` spelling.
var mapOpDomains = map[PatchDomain]bool{
	DomainMetrics:  true,
	DomainRepoRefs: true,
}

// idlessPatchOps are the ops that name no single entry: `patchSettings` rewrites
// fields of one object and `reorder` carries the whole new order. Every other op
// addresses one entry and must therefore carry an id.
var idlessPatchOps = map[string]bool{
	PatchOpPatchSettings: true,
	PatchOpReorder:       true,
}

// Bytes reports the encoded size of the patch, which is what the byte gates
// measure before any compression happens.
func (p PatchSet) Bytes() (int, error) {
	encoded, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	return len(encoded), nil
}

// ApplyPatch merges a patch into a snapshot. It is idempotent: a patch whose
// Revision is not newer than the snapshot's own is reported as stale and changes
// nothing. Whole sections are replaced first, then entry-level ops apply in
// order. The whole frame is validated before anything is written, so a rejected
// patch never leaves a half-applied state.
//
// Empty section values are rejected, and every op must reach a known section:
// an applier that guessed would drift from the host's schema.
func ApplyPatch(snapshot *Snapshot, patch PatchSet) (bool, error) {
	applied, _, err := ApplyPatchReport(snapshot, patch)
	return applied, err
}

// ApplyPatchReport is ApplyPatch plus the entry-level counts. Callers that only
// care whether the frame applied use ApplyPatch; the report exists so tests and
// diagnostics can see how many removes were already satisfied.
func ApplyPatchReport(snapshot *Snapshot, patch PatchSet) (bool, PatchReport, error) {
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
	// 在一个副本上应用整帧，成功才写回：reorder 的 ids 是否成排列、map upsert 的值
	// 是否是对象这类判定要看**当前区段**，只能在应用时做；副本因此不是洁癖，而是
	// “被拒的帧一个字节都不改”的唯一保证。
	staged := *snapshot
	sessionsDomainReplaced := false
	for _, domain := range patch.Domains {
		field, _ := domainField[domain.Domain]
		// messages 是唯一按订阅 scope 过滤的区段：宿主只为 scope 里、且正文已加载
		// 的会话填这一段（contracts.SessionProjection）。所以一段没点名某会话的
		// messages 域说的是“这一帧没带它的正文”，不是“它现在没有正文”。整段
		// 替换会把这个区别抹掉——连接被重建后宿主的内存投影里可能暂时没有这条
		// 会话，于是一帧元数据就把客户端正在读的历史清空。这里按会话合并：点名的
		// 照实覆盖（含空列表，那才是“现在没有正文”），没点名的保留已持内容。
		if domain.Domain == DomainMessages {
			var carried map[string][]Message
			if err := json.Unmarshal(domain.Value, &carried); err != nil {
				return false, report, fmt.Errorf("patch domain %s: %w", domain.Domain, err)
			}
			staged.Messages = mergeCarriedBodies(staged.Messages, carried)
			continue
		}
		if domain.Domain == DomainSessions {
			sessionsDomainReplaced = true
		}
		// 先清零再解一整个区段：json.Unmarshal 会复用非空切片/map 的底层数组，
		// 而副本与原件共享底层数据——不清零就等于在“副本”上改了原件。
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
		return op.Domain == DomainSessions && op.Op == PatchOpRemove
	}) {
		staged.Messages = pruneMessagesForRemovedSessions(staged.Messages, snapshot.Sessions, staged.Sessions)
	}
	staged.Revision = patch.Revision
	*snapshot = staged
	return true, ops, nil
}

func validatePatchOp(op PatchOp) error {
	if _, known := domainField[op.Domain]; !known {
		return fmt.Errorf("%w: %s", ErrUnknownDomain, op.Domain)
	}
	// 与客户端应用器同一顺序：先认域，再认“这条 op 要不要 id”，最后才看
	// 位置。`patchSettings` 与 `reorder` 由 value / ids 指认目标，其余 op 都必须带 id。
	if op.ID == "" && !idlessPatchOps[op.Op] {
		return fmt.Errorf("patch op %q on %s has no id", op.Op, op.Domain)
	}
	// 位置只属于插入：remove 不产生位置，带什么 position 都忽略（与客户端一致）。
	// map 域与 settings/reorder 从不读位置，所以也不校验它——客户端同样只在
	// 列表 upsert 上解析 position。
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
			// 映射域：id 就是这个键，条目本身不带 id。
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
		if op.Domain != DomainMessages {
			return fmt.Errorf("%w: %s does not hold messages", ErrPatchOpDomain, op.Domain)
		}
		if op.SessionID == "" {
			return fmt.Errorf("patch op %s needs a sessionId", op.Op)
		}
		if op.Op == PatchOpUpsertMessage && len(op.Value) == 0 {
			return errors.New("patch op upsertMessage has no value")
		}
	case PatchOpPatchSettings:
		if op.Domain != DomainSettings {
			return fmt.Errorf("%w: %s is not the settings object", ErrPatchOpDomain, op.Domain)
		}
		if len(op.Value) == 0 {
			return errors.New("patch op patchSettings has no value")
		}
		if err := validateSettingsFields(op.Value); err != nil {
			return err
		}
	case PatchOpReorder:
		if op.Domain != DomainSessions {
			// 只有 sessions 列表的“顺序”是它自己的语义：别的区段的顺序由宿主
			// 的行字段决定（组序、项目序），一次排列表达不了。
			return fmt.Errorf("%w: %s has no reorderable order", ErrPatchOpDomain, op.Domain)
		}
	default:
		return fmt.Errorf("%w: %q", ErrUnknownPatchOp, op.Op)
	}
	return nil
}

// validateMapEntryValue checks that a map-domain upsert carries one JSON object:
// the entry itself. An absent, null or scalar value would replace a real entry
// with a blank one, which is a host bug rather than an empty state.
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

// isJSONNull 判断一段原始 JSON 是不是字面量 null。json.Unmarshal 会把 null 当成
// “什么都不写”而成功，于是一个 null 值会静默通过类型校验——这正是要挡住的东西：
// 客户端把 null 当成“缺少 value”（op-shape）而不是空值。
func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// settingsField 是 `patchSettings` 词汇表的一行：线路径、读当前值、按路径写一个新值。
//
// 这张表**就是** op 的字段词表（原 Dart 客户端的 `settingsFields` 已随客户端移除，
// 本表现在是唯一来源；路径一字不差，类型一字不差）：
//
//	revision                        正整数
//	appearance.mode                 字符串
//	appearance.themeId              字符串
//	appearance.fontSize             数字
//	appearance.codeFontSize         数字
//	appearance.reduceMotion         布尔
//	appearance.pauseInBackground    布尔
//
// 没登记在表里的路径是 ErrPatchSettingsField，而不是静默写入：本端不投影的字段
// 在客户端就是没有任何界面能读回的状态。多一条或少一条都会与客户端漂移，所以
// 路径表由 TestPatchSettingsFieldPathsMatchTheClient 逐条钉住。
type settingsField struct {
	// path 是线上一字不差的点路径。
	path string
	// read 读出该路径当前的值（engine 用它算出“哪些字段变了”）。
	read func(Settings) any
	// write 把一个 JSON 值写到该路径上；类型不符返回 ErrPatchSettingsField。
	write func(*Settings, json.RawMessage) error
}

var settingsFields = []settingsField{
	{
		path: "revision",
		read: func(settings Settings) any { return settings.Revision },
		write: func(settings *Settings, raw json.RawMessage) error {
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
		read: func(settings Settings) any { return settings.Appearance.Mode },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsString(raw, &settings.Appearance.Mode)
		},
	},
	{
		path: "appearance.themeId",
		read: func(settings Settings) any { return settings.Appearance.ThemeID },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsString(raw, &settings.Appearance.ThemeID)
		},
	},
	{
		path: "appearance.fontSize",
		read: func(settings Settings) any { return settings.Appearance.FontSize },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsNumber(raw, &settings.Appearance.FontSize)
		},
	},
	{
		path: "appearance.codeFontSize",
		read: func(settings Settings) any { return settings.Appearance.CodeFontSize },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsNumber(raw, &settings.Appearance.CodeFontSize)
		},
	},
	{
		path: "appearance.reduceMotion",
		read: func(settings Settings) any { return settings.Appearance.ReduceMotion },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsBool(raw, &settings.Appearance.ReduceMotion)
		},
	},
	{
		path: "appearance.pauseInBackground",
		read: func(settings Settings) any { return settings.Appearance.PauseInBackground },
		write: func(settings *Settings, raw json.RawMessage) error {
			return writeSettingsBool(raw, &settings.Appearance.PauseInBackground)
		},
	},
}

// settingsFieldPath 按路径查词表。查不到返回 nil：调用方必须把它当成
// ErrPatchSettingsField，而不是跳过。
func settingsFieldPath(path string) *settingsField {
	for i := range settingsFields {
		if settingsFields[i].path == path {
			return &settingsFields[i]
		}
	}
	return nil
}

// SettingsFieldPaths lists the dotted paths a `patchSettings` op may carry, in
// the table's order. Engine publishing uses it to build a field-level delta from
// the pre- and post-command settings, so the emit side and the apply side read
// one table.
func SettingsFieldPaths() []string {
	paths := make([]string, len(settingsFields))
	for i, field := range settingsFields {
		paths[i] = field.path
	}
	return paths
}

// SettingsFieldValues returns the value of every writable path on settings. Two
// values that differ mean that field changed; a path absent here can never be
// expressed as a patchSettings field, which is why the engine falls back to the
// whole section when any other field moved.
func SettingsFieldValues(settings Settings) map[string]any {
	values := make(map[string]any, len(settingsFields))
	for _, field := range settingsFields {
		values[field.path] = field.read(settings)
	}
	return values
}

// validateSettingsFields 校验一个 patchSettings 的 value：必须是对象，且每个键都
// 在词表里、每个值都符合该路径的类型。整帧在任何写入之前被拒。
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
		var scratch Settings
		if err := field.write(&scratch, raw); err != nil {
			return err
		}
	}
	return nil
}

// decodeSettingsFields 把一个 patchSettings 的 value 解成“点路径 → 原始值”。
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

// applySettingsFields 就地按路径覆盖 settings，只写出现过的键；空对象什么都不改
// （“没有字段”是更小的帧，不是畸形帧——与客户端一致）。
func applySettingsFields(settings *Settings, value json.RawMessage) (int, error) {
	fields, err := decodeSettingsFields(value)
	if err != nil {
		return 0, err
	}
	// 路径按词表顺序应用：同一帧里多个字段的写入互不依赖，顺序只影响可读性。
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

// writeSettingsString 是“这个路径只收字符串”的唯一判定。
func writeSettingsString(raw json.RawMessage, target *string) error {
	if isJSONNull(raw) {
		return fmt.Errorf("%w: expected a string, got null", ErrPatchSettingsField)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: expected a string, got %s", ErrPatchSettingsField, raw)
	}
	return nil
}

// writeSettingsNumber 收 JSON 数字：`15` 与 `15.0` 是同一个字号，所以整数也是
// 合法取值（与客户端约定一致）。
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

// reorderEntries 把 raw 条目按 ids 重排，并断言 ids 是当前条目的一个排列。
//
// 与客户端应用器同一套四道判定（数量、空 id、重复、不存在的 id）：
// 任何一条不成立都返回 ErrPatchReorderIDs，绝不“猜一个能用的顺序”——少一条会丢掉
// 一行、多一条会让 ids 指不到东西、重复会让同一个条目出现两次。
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
			// 区段里本来就有两条同 id 的条目：排列表达不了它们，取哪一条都是猜。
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

// patchOpPosition 是解析后的位置：只用来看“新条目插到哪个下标”。
type patchOpPosition struct {
	// head 表示插到首位。
	head bool
	// index >= 0 表示插到第 index 位；越界按 tail（见 insertIndex）。
	index int
}

// parsePatchOpPosition 只接受词汇表里的三种写法。空串与 "tail" 等价，因为
// “追加到尾部”是契约历史上的唯一行为，帧里省掉这个字段时必须还是它。
func parsePatchOpPosition(position string) (patchOpPosition, error) {
	switch {
	case position == "" || position == PatchPositionTail:
		return patchOpPosition{index: -1}, nil
	case position == PatchPositionHead:
		return patchOpPosition{head: true, index: -1}, nil
	case strings.HasPrefix(position, PatchPositionIndexPrefix):
		// 只认纯十进制数字：+1 / -0 / 空 后缀都拒帧，与移动端同一套拼写规则。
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

// insertIndex 把位置折成本次插入的下标。越界的 index 按 tail：契约取值域之外
// 的位置只能是“列表比我记得的短”，追加是唯一不会把条目塞错位置的解释。
func (p patchOpPosition) insertIndex(length int) int {
	switch {
	case p.head:
		return 0
	case p.index < 0 || p.index > length:
		return length
	}
	return p.index
}

// applyPatchOps applies entry-level changes in order. Ops of different sections
// cannot affect each other, so each section is read and written once; within a
// section the order of the frame is preserved.
//
// 每个区段都在副本上算完，全部算完才统一写回快照：一条被拒的 op（upsert 的 id
// 与值不符、reorder 的 ids 不是排列、patchSettings 的路径不在词表里……）不能让
// 前面的区段留在半截状态——这是 ApplyPatch 对调用方的承诺。
func applyPatchOps(snapshot *Snapshot, ops []PatchOp) (PatchReport, error) {
	report := PatchReport{}
	if len(ops) == 0 {
		return report, nil
	}
	var order []PatchDomain
	grouped := make(map[PatchDomain][]PatchOp, len(ops))
	for _, op := range ops {
		if _, seen := grouped[op.Domain]; !seen {
			order = append(order, op.Domain)
		}
		grouped[op.Domain] = append(grouped[op.Domain], op)
	}
	commits := make([]func() error, 0, len(order))
	for _, domain := range order {
		switch {
		case domain == DomainMessages:
			upserts, removes, noops, messages, err := applyMessageOps(snapshot, grouped[domain])
			if err != nil {
				return PatchReport{}, err
			}
			report.Upserts += upserts
			report.Removes += removes
			report.NoopRemovals += noops
			commits = append(commits, func() error { return storeMessageMap(snapshot, messages) })
		case mapOpDomains[domain]:
			upserts, removes, noops, entries, err := applyMapDomainOps(snapshot, domain, grouped[domain])
			if err != nil {
				return PatchReport{}, fmt.Errorf("patch domain %s: %w", domain, err)
			}
			report.Upserts += upserts
			report.Removes += removes
			report.NoopRemovals += noops
			commits = append(commits, func() error { return storeMapDomain(snapshot, domain, entries) })
		case domain == DomainSettings:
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

// applyListDomainOps applies the ops of one list domain to its entries and
// returns the resulting list. A `reorder` op permutes the entries it is given
// and nothing else.
func applyListDomainOps(items []json.RawMessage, domain PatchDomain, ops []PatchOp) (upserts, removes, noops int, reordered []json.RawMessage, err error) {
	idField := itemDomainIDField[domain]
	for _, op := range ops {
		if op.Op == PatchOpReorder {
			// 重排既不插入也不删除，三个计数器都不动：它就是同一批条目换了个
			// 顺序，条数与身份都没变（与客户端 appliedOps/noop 的口径一致）。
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
				// 已经在这个列表里的条目一律原地覆盖：位置只描述“插到哪里”，
				// 不能让一条只改字段的 op 顺手把行挪走。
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

// applyMapDomainOps applies the ops of one map domain to its entries and returns
// the resulting map.
//
// 一个 upsert 整条替换该键下的条目；remove 一个不存在的键计 noopRemovals 而不是
// 错误——想要的结果（“该会话没有条目”）已经成立。
func applyMapDomainOps(snapshot *Snapshot, domain PatchDomain, ops []PatchOp) (upserts, removes, noops int, entries map[string]json.RawMessage, err error) {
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

// applySettingsOps overlays the fields a `patchSettings` op names onto settings,
// leaving every other field alone. That is what lets a settings.changed frame
// shrink from the whole 4 KB object to the handful of fields it touched.
//
// 计数按 op 算，不按字段算：写的永远是同一个对象（与列表域“一条 op 写一个条目”
// 同形）。空对象什么都不写，也不计数——它是“没有字段”的更小帧，不是一条 upsert。
func applySettingsOps(settings *Settings, ops []PatchOp) (upserts int, err error) {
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

// applyMessageOps changes one conversation's message list and returns the whole
// message map to store. The map and the touched lists are copied, so a rejected
// frame leaves the snapshot untouched.
//
// The whole list is never rebuilt from the patch: an upsert replaces one message
// in place (new ids append), and a remove of an absent id is a no-op, not a
// failure.
func applyMessageOps(snapshot *Snapshot, ops []PatchOp) (upserts, removes, noops int, messages map[string][]Message, err error) {
	field, _ := domainField[DomainMessages]
	current, ok := field(snapshot).(*map[string][]Message)
	if !ok {
		return 0, 0, 0, nil, errors.New("patch op: the message domain is not a message map")
	}
	messages = make(map[string][]Message, len(*current))
	for sessionID, list := range *current {
		messages[sessionID] = list
	}
	for _, op := range ops {
		list := slices.Clone(messages[op.SessionID])
		index := slices.IndexFunc(list, func(message Message) bool { return message.ID == op.ID })
		switch op.Op {
		case PatchOpUpsertMessage:
			position, positionErr := parsePatchOpPosition(op.Position)
			if positionErr != nil {
				return 0, 0, 0, nil, positionErr
			}
			var message Message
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
	return upserts, removes, noops, messages, nil
}

// mergeCarriedBodies folds one messages section into the bodies the client
// already holds. The section is filtered by the host to the conversations this
// subscriber is scoped to and has loaded, so a conversation it does not name was
// simply not carried by this frame; a conversation it does name is authoritative,
// empty list included.
//
// An empty section stays an empty map rather than becoming nil: a section the
// host sent is present, and the applier's result has to encode to the same bytes
// as the state the host holds (engine's per-frame rebuild tests compare them).
//
// The map and the lists it replaces are copied: the caller's snapshot shares its
// map with the state a rejected frame must leave untouched.
func mergeCarriedBodies(held, carried map[string][]Message) map[string][]Message {
	if carried == nil {
		// 段值是 null：宿主没有这一段，已持正文照旧。
		return held
	}
	next := make(map[string][]Message, len(held)+len(carried))
	for sessionID, messages := range held {
		next[sessionID] = messages
	}
	for sessionID, messages := range carried {
		next[sessionID] = messages
	}
	return next
}

// storeMessageMap 写回消息映射。空映射写回 nil：快照里“没有正文”是零值，
// 而 decode 之后空对象也会变成零值，两者编码一致。
func storeMessageMap(snapshot *Snapshot, messages map[string][]Message) error {
	field, known := domainField[DomainMessages]
	if !known {
		return fmt.Errorf("%w: %s", ErrUnknownDomain, DomainMessages)
	}
	target, ok := field(snapshot).(*map[string][]Message)
	if !ok {
		return errors.New("patch op: the message domain is not a message map")
	}
	*target = messages
	return nil
}

// itemDomainEntries reads one list domain as raw entries, so an op can replace
// one entry without the contract restating every entry's schema.
func itemDomainEntries(snapshot *Snapshot, domain PatchDomain) ([]json.RawMessage, error) {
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

// mapDomainEntries reads one map domain as raw entries, keyed by the id an op
// addresses. The key never travels inside the value: `{"metrics":{"s_1":{…}}}`.
func mapDomainEntries(snapshot *Snapshot, domain PatchDomain) (map[string]json.RawMessage, error) {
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

func storeItemDomain(snapshot *Snapshot, domain PatchDomain, items []json.RawMessage) error {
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

// clearDomainField 把目的区段置空，再让调用方写回整个区段。
//
// 这一步不是洁癖：json.Unmarshal 往非空切片里写数组时会把长度重置为零，却复用
// 底层数组，于是 JSON 里省掉的字段（cwd、goal、storageError 这些 omitempty）会从
// “原来占这个下标的行”继承下来；map 更直接——往非空 map 里写对象是**合并**，被删的
// 键会留着。整域替换写的是**一整个区段**，从旧区段继承任何字段都会凭空造出宿主没有
// 的条目。解码副本与原件共享底层数据时，这一步同时也是“副本不碰原件”的保证。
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

// clearItemDomain 是列表区段的零值化（见 clearDomainField）。
func clearItemDomain(field any) error {
	return clearDomainField(field)
}

// storeMapDomain 把整个映射域置空后写回：json.Unmarshal 往非空 map 里写对象是
// **合并**，不置空的话一条 remove 之后被删的键会因为“没出现在新值里”而留着。
func storeMapDomain(snapshot *Snapshot, domain PatchDomain, entries map[string]json.RawMessage) error {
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

// encodedEntryID reads the id a list entry is addressed by. A section whose
// entries carry no such field cannot be patched entry by entry.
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

// ItemDomain reports whether the domain accepts entry-level ops. Engine publishing
// uses it to decide whether a section can be expressed as one entry instead of a
// whole replacement.
func ItemDomain(domain PatchDomain) bool {
	_, known := itemDomainIDField[domain]
	return known
}

// VerifyEntryOps 是“证不出来就退回整域”的机械形式：它把一组条目级 ops 应用到
// before（该域在事件前的编码值），返回应用后的区段编码。
//
// 调用方把这个返回值与事件后的区段逐字节比对：相等才允许发 ops，不相等说明这组
// ops 没有把事件前的状态精确变成事件后的状态，帧必须退回整域。宿主的站点自己算
// 出的增量（文件树 diff）只能这样上线——注释不是证明，重放才是。
//
// 语义只有一份：这里跑的是 ApplyPatch 本身，不是另写一套“宿主的 ops 解释”。
func VerifyEntryOps(domain PatchDomain, before json.RawMessage, ops []PatchOp) ([]byte, error) {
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
	scratch := Snapshot{}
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
