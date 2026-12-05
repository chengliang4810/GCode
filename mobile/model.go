package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/streamtext"
	"gcode/internal/transcript"
)

// lazyDomains are the snapshot sections a phone reads on its own when it
// opens a conversation. The shell snapshot carries sessions, groups and message
// bodies only. The conversation reads these sections when opened and reads
// turn metrics again when a run finishes.
var lazyDomains = []contracts.PatchDomain{
	contracts.DomainRuns, contracts.DomainQueue, contracts.DomainBackgroundTasks,
	contracts.DomainContextUsage,
}

// adoptDomain folds one lazy domain read into the projection.
//
// It does not write the reply's revision: a domain read and the frame stream
// describe the same host state, and a snapshot frame that follows carries its
// own. A value that cannot be decoded is refused whole rather than half-applied,
// so a bad reply leaves the screens with what they already had.
func (m *mirror) adoptDomain(domain contracts.PatchDomain, value json.RawMessage) error {
	switch domain {
	case contracts.DomainRuns:
		var runs []contracts.Run
		if err := json.Unmarshal(value, &runs); err != nil {
			return fmt.Errorf("read runs: %w", err)
		}
		m.state.Runs = runs
	case contracts.DomainQueue:
		var queue []contracts.QueuedMessage
		if err := json.Unmarshal(value, &queue); err != nil {
			return fmt.Errorf("read queue: %w", err)
		}
		m.state.Queue = queue
	case contracts.DomainBackgroundTasks:
		var tasks []contracts.BackgroundTask
		if err := json.Unmarshal(value, &tasks); err != nil {
			return fmt.Errorf("read background tasks: %w", err)
		}
		m.state.BackgroundTasks = tasks
	case contracts.DomainContextUsage:
		var usage map[string]contracts.ContextUsage
		if err := json.Unmarshal(value, &usage); err != nil {
			return fmt.Errorf("read context usage: %w", err)
		}
		m.state.ContextUsage = usage
	default:
		return fmt.Errorf("no lazy read for domain %q", domain)
	}
	return nil
}

func (m *mirror) adoptMetrics(sessionID string, snapshot contracts.ConversationMetricsSnapshot) {
	if snapshot.Revision < m.metricsRevision {
		return
	}
	m.metricsRevision = snapshot.Revision
	value, ok := snapshot.Metrics[sessionID]
	if !ok {
		delete(m.state.Metrics, sessionID)
		return
	}
	if m.state.Metrics == nil {
		m.state.Metrics = make(map[string]contracts.ConversationMetrics)
	}
	m.state.Metrics[sessionID] = value
}

// mirror is the client-side projection: the last complete host state plus every
// frame applied since. It never writes to the host and never re-sends a frame;
// the host remains the owner of sessions, runs and messages.
//
// Every authoritative frame is folded by contracts.FoldEvent, the same entry the
// desktop shell and the remote mirror use, so a partial snapshot can never mean
// "clear" on the phone and "keep" on the desktop (docs/contracts.md §帧折叠).
type mirror struct {
	state contracts.Snapshot
	// metricsRevision is the newest host revision whose metrics domain is held.
	// It is separate from state.Revision because lazy domain reads do not advance
	// the snapshot revision of the stream projection.
	metricsRevision uint64
	// text holds the append-only text of the blocks a host streams as
	// message.delta frames. A delta carries no message body, so the buffer keeps
	// the offsets straight and a retried reply cannot duplicate text.
	text map[string]*streamtext.Buffer
}

func newMirror() *mirror {
	return &mirror{text: make(map[string]*streamtext.Buffer)}
}

// adoptShell takes the first screen the host sends before the subscription's
// own snapshot arrives. A shell is a screen, not a state: it fills in the parts
// it carries and leaves the rest of the projection alone.
func (m *mirror) adoptShell(shell contracts.ShellSnapshot) {
	m.state.Sessions = shell.Sessions
	m.state.SessionGroups = shell.SessionGroups
	if len(shell.Messages) > 0 {
		if m.state.Messages == nil {
			m.state.Messages = make(map[string][]contracts.Message, len(shell.Messages))
		}
		for id, tail := range shell.Messages {
			m.state.Messages[id] = tail
		}
	}
	if shell.Revision > m.state.Revision {
		m.state.Revision = shell.Revision
	}
}

// apply folds one subscription frame into the projection and reports whether it
// changed anything. Frames that describe no state (receipts, notifications,
// errors) leave it alone, exactly like the desktop applier.
func (m *mirror) apply(event contracts.Event) (bool, error) {
	if event.Message != nil {
		m.upsertMessage(event)
		return true, nil
	}
	if event.Kind == "message.delta" {
		return m.appendText(event), nil
	}
	next, changed, err := contracts.FoldEvent(m.state, event)
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	if event.Snapshot != nil {
		// A snapshot can omit the metrics the scoped HTTP read just supplied.
		if len(next.Metrics) == 0 || next.Revision < m.metricsRevision {
			next.Metrics = m.state.Metrics
		} else {
			m.metricsRevision = next.Revision
		}
	}
	m.state = next
	// Patched or replaced message bodies are authoritative: dropping the pending
	// stream offsets stops a later delta from appending text twice.
	if event.Snapshot != nil || patchesDomain(*event.Patch, contracts.DomainMessages) {
		clear(m.text)
	}
	return true, nil
}

// Scoped snapshots are authoritative for message bodies in the requested
// conversation. An omitted conversation outside the scope keeps its cached
// preview, provided the host still lists that conversation.
func (m *mirror) applyScoped(event contracts.Event, scope []string) (bool, error) {
	if event.Snapshot == nil || event.MessagesUnchanged || len(scope) == 0 || len(m.state.Messages) == 0 {
		return m.apply(event)
	}
	snapshot := *event.Snapshot
	snapshot.Messages = maps.Clone(snapshot.Messages)
	for _, session := range snapshot.Sessions {
		if slices.Contains(scope, session.ID) {
			continue
		}
		messages, cached := m.state.Messages[session.ID]
		if !cached {
			continue
		}
		if snapshot.Messages == nil {
			snapshot.Messages = make(map[string][]contracts.Message)
		}
		snapshot.Messages[session.ID] = messages
	}
	event.Snapshot = &snapshot
	return m.apply(event)
}

// upsertMessage replaces or appends one whole message. A host sends a message
// frame when a reply starts, finishes or is edited; the body is authoritative
// and arrives with the frame.
func (m *mirror) upsertMessage(event contracts.Event) {
	session := event.SessionID
	if session == "" {
		session = event.Message.SessionID
	}
	if session == "" {
		return
	}
	if m.state.Messages == nil {
		m.state.Messages = make(map[string][]contracts.Message)
	}
	messages := m.state.Messages[session]
	index := -1
	for i := range messages {
		if messages[i].ID == event.Message.ID {
			index = i
			break
		}
	}
	if index < 0 {
		grown := make([]contracts.Message, len(messages), len(messages)+1)
		copy(grown, messages)
		m.state.Messages[session] = append(grown, cloneMessage(*event.Message))
		return
	}
	next := make([]contracts.Message, len(messages))
	copy(next, messages)
	next[index] = cloneMessage(*event.Message)
	m.state.Messages[session] = next
	if event.Revision > m.state.Revision {
		m.state.Revision = event.Revision
	}
}

// appendText adds one delta to the block it names and reports whether the
// projection changed. A delta for a message the projection does not hold is
// ignored: the frame belongs to a conversation this screen never loaded.
func (m *mirror) appendText(event contracts.Event) bool {
	messages := m.state.Messages[event.SessionID]
	index := -1
	for i := range messages {
		if messages[i].ID == event.MessageID {
			index = i
			break
		}
	}
	if index < 0 {
		return false
	}
	next := make([]contracts.Message, len(messages))
	copy(next, messages)
	message := messages[index]
	blocks := make([]contracts.Block, len(message.Blocks))
	copy(blocks, message.Blocks)
	blockIndex := -1
	for i := range blocks {
		if blocks[i].Kind == event.BlockKind {
			blockIndex = i
			break
		}
	}
	if blockIndex < 0 {
		blocks = append(blocks, contracts.Block{ID: event.MessageID + "-" + event.BlockKind, Kind: event.BlockKind})
		blockIndex = len(blocks) - 1
	}
	key := event.SessionID + "\x00" + event.MessageID + "\x00" + event.BlockKind
	buffer := m.text[key]
	if buffer == nil {
		buffer = &streamtext.Buffer{}
		m.text[key] = buffer
	}
	blocks[blockIndex].Text = buffer.Append(blocks[blockIndex].Text, event.Text)
	message.Blocks = blocks
	next[index] = message
	m.state.Messages[event.SessionID] = next
	if event.Revision > m.state.Revision {
		m.state.Revision = event.Revision
	}
	return true
}

func patchesDomain(set contracts.PatchSet, domain contracts.PatchDomain) bool {
	for _, patch := range set.Domains {
		if patch.Domain == domain {
			return true
		}
	}
	return false
}

// cloneMessage copies the payloads a later frame may mutate in place. Messages
// are otherwise immutable values, so a shallow copy of the blocks is enough.
func cloneMessage(message contracts.Message) contracts.Message {
	message.Blocks = contracts.CloneBlocks(message.Blocks)
	return message
}

// sessionRow is one line of the conversation list.
type sessionRow struct {
	ID          string
	ProjectID   string
	Title       string
	Preview     string
	StatusLabel string
	Unread      bool
	Updated     time.Time
	pinOrder    int
}

// sessionRows projects the host's conversations into the list the phone shows:
// pinned first, then most recently used, without archived, side-chat or
// subagent sessions, which the host runs for another conversation rather than
// for the person holding the phone.
func sessionRows(state contracts.Snapshot) []sessionRow {
	rows := make([]sessionRow, 0, len(state.Sessions))
	active := map[string]contracts.Run{}
	for _, run := range state.Runs {
		if run.Status != contracts.RunStatusRunning && run.Status != contracts.RunStatusStopping {
			continue
		}
		if previous, ok := active[run.SessionID]; !ok || run.StartedAt.After(previous.StartedAt) {
			active[run.SessionID] = run
		}
	}
	for _, session := range state.Sessions {
		if session.Archived || !session.TopLevel() {
			continue
		}
		order := -1
		if session.Pinned {
			order = session.PinOrder
		}
		rows = append(rows, sessionRow{
			ID:          session.ID,
			ProjectID:   session.ProjectID,
			Title:       sessionTitle(session),
			Preview:     latestMessagePreview(state.Messages[session.ID]),
			StatusLabel: sessionStatusLabel(session, active[session.ID].Status),
			Unread:      session.Unread,
			Updated:     session.UpdatedAt,
			pinOrder:    order,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		pinnedI, pinnedJ := rows[i].pinOrder, rows[j].pinOrder
		if (pinnedI >= 0) != (pinnedJ >= 0) {
			return pinnedI >= 0
		}
		if pinnedI >= 0 && pinnedI != pinnedJ {
			return pinnedI < pinnedJ
		}
		if !rows[i].Updated.Equal(rows[j].Updated) {
			return rows[i].Updated.After(rows[j].Updated)
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}

// activeRunStatus is the status of the run the host is still working on in one
// conversation, or "" when it has none. The transcript offers to stop exactly
// when this is non-empty: a phone cannot cancel a turn the host has already
// settled, and a run in "stopping" is one the host is already cancelling.
func activeRunStatus(state contracts.Snapshot, sessionID string) string {
	status := ""
	var started time.Time
	for _, run := range state.Runs {
		if run.SessionID != sessionID {
			continue
		}
		if run.Status != contracts.RunStatusRunning && run.Status != contracts.RunStatusStopping {
			continue
		}
		if status == "" || run.StartedAt.After(started) {
			status, started = run.Status, run.StartedAt
		}
	}
	return status
}

func sessionTitle(session contracts.Session) string {
	if title := session.Title; title != "" {
		return title
	}
	return session.ID
}

// Session headers remain authoritative even when the phone has no body cache.
// Idle without an outcome is indistinguishable from a conversation whose
// earlier state is unknown, so it carries no status subtitle.
func sessionStatusLabel(session contracts.Session, run string) string {
	switch {
	case run == contracts.RunStatusStopping:
		return "Stopping…"
	case session.Status == contracts.AwaitingInput:
		return "Awaiting input"
	case run == contracts.RunStatusRunning || session.Status == contracts.Working:
		return "Running"
	case session.Status == contracts.Errored || session.LastOutcome == contracts.RunStatusFailed:
		return "Failed"
	case session.LastOutcome == contracts.RunStatusCompleted:
		return "Completed"
	case session.LastOutcome == contracts.RunStatusInterrupted:
		return "Interrupted"
	default:
		return ""
	}
}

// transcriptRow holds a continuation-joined entry and its shared layout.
type transcriptRow struct {
	contracts.Message
	Text       string
	Layout     []transcript.LayoutRow
	Prompts    []transcript.Row
	HideFooter bool
	Totals     contracts.ModelRequestTotals
}

// transcriptRows projects the initial window of a conversation's history.
func transcriptRows(messages []contracts.Message, compact bool) []transcriptRow {
	return transcriptWindowRows(messages[recentHistoryStart(messages):], compact)
}

func transcriptWindowRows(messages []contracts.Message, compact bool) []transcriptRow {
	entries := transcript.Entries(messages)
	rows := make([]transcriptRow, len(entries))
	seenTodo := false
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		row := transcriptRow{Message: entry}
		var text []string
		for _, block := range entry.Blocks {
			if block.Kind == "text" && strings.TrimSpace(block.Text) != "" {
				text = append(text, block.Text)
			}
		}
		row.Text = strings.Join(text, "\n\n")
		row.Layout = transcript.LayoutRows(entry, compact && entry.Role == "assistant")
		// Each todo write replaces the previous list, including an empty write.
		latestTodo := -1
		if !seenTodo && entry.Role == "assistant" {
			for j := len(entry.Blocks) - 1; j >= 0; j-- {
				block := entry.Blocks[j]
				if block.Kind == "todo" || block.Kind == "todos" {
					latestTodo, seenTodo = j, true
					break
				}
			}
		}
		for j, block := range entry.Blocks {
			if j == latestTodo && len(block.Todos) > 0 || block.Tool != nil && block.Tool.IsQuestion() && !block.Tool.Failed() {
				if prompt, ok := transcript.RowOf(block, false); ok {
					row.Prompts = append(row.Prompts, prompt)
				}
			}
		}
		rows[i] = row
	}
	// The host stamps every message of a finished turn with its wall time.
	// The final textual reply is where the reader sees that turn's footer.
	var timedTurns map[string]struct{}
	for i := len(rows) - 1; i >= 0; i-- {
		row := &rows[i]
		if row.TurnID == "" || !row.hasReplyFooter() {
			continue
		}
		if _, seen := timedTurns[row.TurnID]; seen {
			row.HideFooter = true
			continue
		}
		if timedTurns == nil {
			timedTurns = make(map[string]struct{})
		}
		timedTurns[row.TurnID] = struct{}{}
	}
	return rows
}

func (row transcriptRow) hasReplyFooter() bool {
	return row.Role == "assistant" && !row.Streaming && !row.HideFooter && row.DurationMS > 0 && row.Text != ""
}

func (row transcriptRow) tokenUsage() (int64, bool) {
	if count := row.Totals.Input + row.Totals.Output; count > 0 {
		return count, true
	}
	count := int64(row.Usage.InputTokens) + int64(row.Usage.OutputTokens)
	return count, count > 0 || row.Totals.Requests > row.Totals.UnknownUsage
}

func authorLabel(role string) string {
	switch role {
	case "user":
		return "You"
	case "assistant":
		return "GCode"
	default:
		if role == "" {
			return "Host"
		}
		return role
	}
}

// fileEntry is one entry of a conversation's working directory, as the Files tab
// lists it.
type fileEntry struct {
	Path     string
	Name     string
	Dir      bool
	Modified bool
}

// fileEntries lists one directory of a conversation's file tree: what sits
// directly under dir, directories first and then by name, ignoring case so a
// folder does not jump around the list between two refreshes.
//
// The host answers the whole tree in one reply (contracts.SessionFilesResult,
// POST /v1/session-files): its rows are one walk of the working directory with
// paths relative to it, so a directory's children are the rows whose path sits
// right under that directory and no deeper.
func fileEntries(files []contracts.File, dir string) []fileEntry {
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	entries := make([]fileEntry, 0, len(files))
	for _, file := range files {
		if file.Kind != "directory" && file.Kind != "file" {
			continue
		}
		relative := file.Path
		if prefix != "" {
			if !strings.HasPrefix(relative, prefix) {
				continue
			}
			relative = relative[len(prefix):]
		}
		if relative == "" || strings.Contains(relative, "/") {
			// A deeper row belongs to a directory this tab has not opened.
			continue
		}
		name := file.Name
		if name == "" {
			name = relative
		}
		entries = append(entries, fileEntry{
			Path:     file.Path,
			Name:     name,
			Dir:      file.Kind == "directory",
			Modified: file.Modified,
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		a, b := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if a != b {
			return a < b
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

// parentDir is the directory above one in a session tree, "" at the root.
func parentDir(dir string) string {
	if slash := strings.LastIndexByte(dir, '/'); slash >= 0 {
		return dir[:slash]
	}
	return ""
}
