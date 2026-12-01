package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/streamtext"
	"gcode/internal/transcript"
)

// lazyDomains are the four snapshot sections a phone reads on its own when it
// opens a conversation. The shell snapshot carries sessions, groups and message
// bodies only; runs, queue, background tasks and metrics are lazy, and a phone
// that never reads them has no status line, no queue and no speed to show.
var lazyDomains = []contracts.PatchDomain{
	contracts.DomainMetrics, contracts.DomainRuns, contracts.DomainQueue, contracts.DomainBackgroundTasks,
}

// adoptDomain folds one lazy domain read into the projection.
//
// It does not write the reply's revision: a domain read and the frame stream
// describe the same host state, and a snapshot frame that follows carries its
// own. A value that cannot be decoded is refused whole rather than half-applied,
// so a bad reply leaves the screens with what they already had.
func (m *mirror) adoptDomain(domain contracts.PatchDomain, value json.RawMessage) error {
	switch domain {
	case contracts.DomainMetrics:
		var metrics map[string]contracts.ConversationMetrics
		if err := json.Unmarshal(value, &metrics); err != nil {
			return fmt.Errorf("read metrics: %w", err)
		}
		m.state.Metrics = metrics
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
	default:
		return fmt.Errorf("no lazy read for domain %q", domain)
	}
	return nil
}

// transcriptLimit is how many of a conversation's newest messages the phone
// builds into rows. The host still owns the whole transcript: this is a screen
// budget, not a state budget, and it keeps one frame's row building bounded on
// a 60 Hz display (docs/mobile-client.md §4).
const transcriptLimit = 200

// mirror is the client-side projection: the last complete host state plus every
// frame applied since. It never writes to the host and never re-sends a frame;
// the host remains the owner of sessions, runs and messages.
//
// Every authoritative frame is folded by contracts.FoldEvent, the same entry the
// desktop shell and the remote mirror use, so a partial snapshot can never mean
// "clear" on the phone and "keep" on the desktop (docs/contracts.md §帧折叠).
type mirror struct {
	state contracts.Snapshot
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
	m.state = next
	// Patched or replaced message bodies are authoritative: dropping the pending
	// stream offsets stops a later delta from appending text twice.
	if event.Snapshot != nil || patchesDomain(*event.Patch, contracts.DomainMessages) {
		clear(m.text)
	}
	return true, nil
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
	ID       string
	Title    string
	Subtitle string
	Unread   bool
	Updated  time.Time
}

// sessionRows projects the host's conversations into the list the phone shows:
// pinned first, then most recently used, without archived, side-chat or
// subagent sessions, which the host runs for another conversation rather than
// for the person holding the phone.
func sessionRows(state contracts.Snapshot) []sessionRow {
	rows := make([]sessionRow, 0, len(state.Sessions))
	for _, session := range state.Sessions {
		if session.Archived || session.SideChat || session.ParentSessionID != "" || session.SubagentType != "" {
			continue
		}
		rows = append(rows, sessionRow{
			ID:       session.ID,
			Title:    sessionTitle(session),
			Subtitle: sessionSubtitle(len(state.Messages[session.ID]), session.ModelID),
			Unread:   session.Unread,
			Updated:  session.UpdatedAt,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		pinnedI, pinnedJ := pinnedOrder(state.Sessions, rows[i].ID), pinnedOrder(state.Sessions, rows[j].ID)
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

func pinnedOrder(sessions []contracts.Session, id string) int {
	for _, session := range sessions {
		if session.ID == id {
			if !session.Pinned {
				return -1
			}
			return session.PinOrder
		}
	}
	return -1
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

// sessionSubtitle says what the conversation is without a separator symbol:
// the interface-copy rule forbids middle dots inside interface text.
func sessionSubtitle(messages int, model string) string {
	switch {
	case messages == 0 && model == "":
		return ""
	case messages == 0:
		return model
	case model == "":
		return fmt.Sprintf("%d messages", messages)
	default:
		return fmt.Sprintf("%d messages, %s", messages, model)
	}
}

// transcriptRow is one message as the phone draws it: the reply in a bubble and
// every step of work as a row of its own, kept in the order the host sent them.
// The projection comes from internal/transcript, the same one the desktop draws,
// so a step is named the same on both (survey.md §7).
type transcriptRow struct {
	ID     string
	Author string
	// Text is every reply paragraph joined, which is what the copy entry takes.
	Text  string
	Parts []transcript.Part
}

// transcriptRows projects the newest messages of one conversation. History
// older than transcriptLimit stays on the host: a phone screen that built
// thousands of rows per frame could not hold 60 Hz (docs/mobile-client.md §4).
//
// One message becomes at most one bubble's worth of reply text plus a row per
// step, interleaved as they happened. A message with neither projects nothing.
func transcriptRows(messages []contracts.Message) []transcriptRow {
	if len(messages) > transcriptLimit {
		messages = messages[len(messages)-transcriptLimit:]
	}
	rows := make([]transcriptRow, 0, len(messages))
	for _, message := range messages {
		row := transcriptRow{
			ID:     message.ID,
			Author: authorLabel(message.Role),
			Parts:  transcript.Parts(message.Blocks, message.Streaming),
		}
		var text strings.Builder
		for _, part := range row.Parts {
			if part.Row == nil {
				text.WriteString(part.Text)
			}
		}
		row.Text = text.String()
		if row.Text == "" && len(row.Parts) == 0 {
			continue
		}
		rows = append(rows, row)
	}
	return rows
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
