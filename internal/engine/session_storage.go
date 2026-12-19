package engine

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/accounting"
	"gcode/internal/applog"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const engineDiskFormat = 4

type diskState struct {
	Format   int               `json:"format"`
	Snapshot persistedSnapshot `json:"snapshot"`

	Records        map[string]string               `json:"records"`
	Images         map[string]sessionImageRefs     `json:"images,omitempty"`
	ImageGarbage   []rootImage                     `json:"imageGarbage,omitempty"`
	ToolOutputRefs map[string][]string             `json:"toolOutputRefs,omitempty"`
	SessionGarbage map[string]sessionCleanupRecord `json:"sessionGarbage,omitempty"`
}

type sessionDisk struct {
	journal journalRevision

	SessionID string              `json:"sessionId"`
	RootID    string              `json:"rootId"`
	Session   contracts.Session   `json:"session"`
	Messages  []contracts.Message `json:"messages"`
	History   []model.Message     `json:"history"`
	Context   []model.Message     `json:"context"`

	ChangeTexts   []storedChangeText        `json:"changeTexts,omitempty"`
	Prompt        model.Prompt              `json:"prompt"`
	Runs          []contracts.Run           `json:"runs"`
	ModelRequests []contracts.ModelRequest  `json:"modelRequests"`
	Queue         []contracts.QueuedMessage `json:"queue"`
	ContextUsage  contracts.ContextUsage    `json:"contextUsage"`
	Changes       []contracts.Change        `json:"changes"`
	Terminals     []contracts.Terminal      `json:"terminals"`
}

func (e *Engine) loadPersistence() error {
	e.loadedSessions = make(map[string]bool)
	e.sessionRecords = make(map[string]string)
	data, err := os.ReadFile(filepath.Join(e.storage.ConfigDirectory(), "engine.json"))
	if errors.Is(err, os.ErrNotExist) {
		// The first startup commit creates the statistics file alongside the index.
		e.statisticsDirty = true
		return nil
	}
	if err != nil {
		return err
	}
	var disk diskState
	if err := json.Unmarshal(data, &disk); err != nil {
		return fmt.Errorf("read engine index: %w", err)
	}
	if disk.Format != engineDiskFormat || disk.Snapshot.SchemaVersion != contracts.SchemaVersion {
		return errors.New("unsupported engine storage format; existing data was not changed")
	}
	e.indexHash, e.indexHashKnown = sha256.Sum256(data), true
	e.state = disk.Snapshot.restore(e.state)
	stats, err := readStatistics(e.storage.ConfigDirectory())
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	e.state.Metrics, e.state.ApplicationUsage = stats.Metrics, stats.ApplicationUsage
	if freezeRecoveredMetrics(&e.state) || missing {
		e.statisticsDirty = true
	}
	e.sessionRecords = disk.Records
	e.sessionImages = disk.Images
	e.toolOutputRefs = disk.ToolOutputRefs
	e.pendingSessionCleanup = disk.SessionGarbage
	if e.sessionRecords == nil {
		return errors.New("engine index is missing conversation records")
	}
	e.state.Messages = make(map[string][]contracts.Message)
	e.state.ContextUsage = make(map[string]contracts.ContextUsage)
	e.state.Queue = nil
	e.state.ModelRequests = nil
	seen := make(map[string]bool, len(e.state.Sessions))
	for i := range e.state.Sessions {
		session := &e.state.Sessions[i]
		if session.StorageRootID == "" || !validSessionDirectoryID(session.ID) || !storage.ValidJournalCursor(e.sessionRecords[session.ID]) || seen[session.ID] {
			return errors.New("session index has invalid storage identity")
		}
		seen[session.ID] = true
		if refs, ok := disk.Images[session.ID]; ok && (refs.RootID != session.StorageRootID || !refs.valid()) {
			return errors.New("session index has invalid image references")
		}
		session.ModelRetry = nil
		session.RunningSubagents = 0
		pauseRecoveredGoal(session.Goal)
		if session.Status == contracts.Working || session.Status == contracts.AwaitingInput {
			session.Status, session.LastOutcome = contracts.Idle, "interrupted"
		}
		if _, err := e.storage.Resolve(session.StorageRootID); err != nil {
			session.StorageError = err.Error()
		}
	}
	for id := range disk.Images {
		if !seen[id] {
			return errors.New("image references have no owning conversation")
		}
	}
	for id, job := range disk.SessionGarbage {
		if _, ok := e.storage.Root(job.RootID); !ok || seen[id] || !validSessionDirectoryID(id) || !storage.ValidJournalCursor(job.Record) {
			return errors.New("invalid pending conversation cleanup")
		}
		for _, hash := range job.Images {
			if !validRecordHash(hash) {
				return errors.New("invalid pending conversation cleanup image")
			}
		}
		for item, root := range job.Attachments {
			if _, ok := e.storage.Root(root); !ok || !strings.HasPrefix(item, "attachment-") || !managedResourceComponent(item) {
				return errors.New("invalid pending conversation cleanup attachment")
			}
		}
	}
	candidates := make(map[rootImage]struct{}, len(disk.ImageGarbage))
	for _, image := range disk.ImageGarbage {
		if _, ok := e.storage.Root(image.RootID); !ok || !validRecordHash(image.Hash) {
			return errors.New("invalid pending conversation image cleanup")
		}
		candidates[image] = struct{}{}
	}
	e.imageGarbage = e.collectSessionImages(unreferencedImages(e.sessionImages, candidates))
	return nil
}

func (e *Engine) loadSessionLocked(session contracts.Session) error {
	record := e.sessionRecords[session.ID]
	disk, err := e.readSessionDisk(session, record)
	if err != nil {
		return err
	}
	e.installSessionDiskLocked(disk)
	return nil
}

func (e *Engine) readSessionJournal(session contracts.Session, record string) (*tree.Journal, storage.JournalPosition, error) {
	folder, err := e.openStoredSessionDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, storage.JournalPosition{}, err
	}
	defer folder.Close()
	decoder := tree.NewDecoder(session.ID, session.StorageRootID)
	position, err := storage.ReadSessionJournal(folder, record, decoder)
	if err != nil {
		return nil, storage.JournalPosition{}, fmt.Errorf("read conversation %s: %w", session.ID, err)
	}
	doc, err := decoder.Finish()
	return doc, position, err
}

func (e *Engine) readSessionDisk(session contracts.Session, record string) (sessionDisk, error) {
	doc, position, err := e.readSessionJournal(session, record)
	if err != nil {
		return sessionDisk{}, err
	}
	disk, rev, err := restoreJournal(doc, doc.Head())
	disk.journal = journalRevision{position, rev}
	return disk, err
}

func (e *Engine) installSessionDiskLocked(disk sessionDisk) {
	session := disk.Session
	e.recordEncoding(session.ID).journal = disk.journal
	e.state.Messages[session.ID] = disk.Messages
	e.history[session.ID], e.context[session.ID] = disk.History, disk.Context
	e.prompts[session.ID] = model.ClonePrompt(disk.Prompt)
	e.state.Runs = slices.DeleteFunc(e.state.Runs, func(run contracts.Run) bool { return run.SessionID == session.ID })
	e.state.Runs = append(e.state.Runs, disk.Runs...)
	e.state.ModelRequests = append(e.state.ModelRequests, disk.ModelRequests...)
	e.state.Queue = append(e.state.Queue, disk.Queue...)
	e.state.ContextUsage[session.ID] = disk.ContextUsage
	e.state.Changes = append(e.state.Changes, disk.Changes...)
	e.state.Terminals = append(e.state.Terminals, disk.Terminals...)
	e.state.Sessions[e.sessionIndex(session.ID)] = disk.Session
	e.loadedSessions[session.ID] = true
	e.reconcileSessionLocked(session.ID)
}

func (e *Engine) ensureSessionDataLocked(sessionID string) error {
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return errors.New("session not found")
	}
	session := &e.state.Sessions[index]
	if _, err := e.storage.Resolve(session.StorageRootID); err != nil {
		session.StorageError = err.Error()
		return err
	}
	if !e.loadedSessions[sessionID] {
		if err := e.loadSessionLocked(*session); err != nil {
			session.StorageError = err.Error()
			return err
		}
	}
	session.StorageError = ""
	return nil
}

// markSessionDirtyLocked records conversation-owned state that must be included
// in the next persistence attempt. The caller holds Engine.mu.
func (e *Engine) markSessionDirtyLocked(sessionIDs ...string) {
	if len(sessionIDs) == 0 {
		return
	}
	if e.sessionDirty == nil {
		e.sessionDirty = make(map[string]struct{}, len(sessionIDs))
	}
	for _, sessionID := range sessionIDs {
		if sessionID != "" {
			e.sessionDirty[sessionID] = struct{}{}
		}
	}
}

// commitPersistence operates on a detached persistence view. It must not read or
// mutate the live Engine; the owning transaction keeps its source bodies stable.
func (e *Engine) commitPersistence(required ...string) (resultErr error) {
	e.persistErrors = nil
	root := e.storage.ConfigDirectory()
	indexPath := filepath.Join(root, "engine.json")
	// An uncertain replacement can already reference bytes beyond our old cursor.
	if !e.indexHashKnown && e.indexHash != ([sha256.Size]byte{}) {
		data, err := os.ReadFile(indexPath)
		if err != nil {
			return err
		}
		if sha256.Sum256(data) != e.indexHash {
			return errors.New("reopen the storage directory after an incomplete index sync")
		}
	}
	records := maps.Clone(e.sessionRecords)
	outputRefs := maps.Clone(e.toolOutputRefs)
	if outputRefs == nil {
		outputRefs = make(map[string][]string)
	}
	images := maps.Clone(e.sessionImages)
	if images == nil {
		images = make(map[string]sessionImageRefs)
	}
	imageCandidates := make(map[rootImage]struct{})
	dirty := maps.Clone(e.sessionDirty)
	if records == nil {
		records = map[string]string{}
	}
	type pendingRecord struct {
		rootID, sessionID, name string
	}
	var written []pendingRecord
	var unavailable []string
	saved := make([]int, 0, len(dirty))
	defer func() {
		if resultErr == nil {
			return
		}
		for _, record := range written {
			_ = e.removeSessionRecord(record.rootID, record.sessionID, record.name)
		}
		e.collectSessionImages(unreferencedImages(e.sessionImages, imageCandidates))
	}()
	for i, session := range e.state.Sessions {
		if !e.loadedSessions[session.ID] {
			continue
		}
		if _, ok := dirty[session.ID]; !ok {
			continue
		}
		disk := sessionDisk{
			SessionID: session.ID, RootID: session.StorageRootID,
			Session:  session,
			Messages: e.state.Messages[session.ID], History: e.history[session.ID], Context: e.context[session.ID],
			Prompt:       model.ClonePrompt(e.prompts[session.ID]),
			ContextUsage: e.state.ContextUsage[session.ID],
		}
		disk.Session.StorageError = ""
		disk.Session.ModelRetry = nil
		for _, request := range e.state.ModelRequests {
			if request.SessionID == session.ID {
				disk.ModelRequests = append(disk.ModelRequests, request)
			}
		}
		for _, change := range e.state.Changes {
			if change.SessionID == session.ID {
				disk.Changes = append(disk.Changes, change)
			}
		}
		for _, terminal := range e.state.Terminals {
			if terminal.SessionID == session.ID {
				disk.Terminals = append(disk.Terminals, terminal)
			}
		}
		for _, run := range e.state.Runs {
			if run.SessionID == session.ID {
				disk.Runs = append(disk.Runs, run)
			}
		}
		for _, queued := range e.state.Queue {
			if queued.SessionID == session.ID {
				disk.Queue = append(disk.Queue, queued)
			}
		}
		previous := records[session.ID]
		var record string
		refs := images[session.ID]
		refs.RootID = session.StorageRootID
		imageHashes, err := e.storeSessionImages(&disk, imageCandidates)
		if err == nil {
			record, err = e.writeSessionJournal(disk, previous, &refs)
		}
		if err != nil {
			e.state.Sessions[i].StorageError = err.Error()
			saveErr := fmt.Errorf("save conversation %s: %w", session.ID, err)
			e.persistErrors = append(e.persistErrors, saveErr)
			if previous == "" || slices.Contains(required, session.ID) {
				return saveErr
			}
			// Keep unrelated saves independent of a failing historical record.
			unavailable = append(unavailable, session.ID)
			continue
		}
		if previous == "" {
			written = append(written, pendingRecord{session.StorageRootID, session.ID, record})
		}
		if len(disk.Messages) > 0 || e.performance.encoding.navigation[session.ID].nodeID != "" {
			imageHashes = mergeJournalReferences(images[session.ID].Hashes, imageHashes)
		}
		refs.Hashes = imageHashes
		updateSessionImageRefs(images, session.ID, refs, imageCandidates)
		outputRefs[session.ID] = mergeJournalReferences(outputRefs[session.ID], toolOutputFiles(disk))
		records[session.ID] = record
		saved = append(saved, i)
	}
	snapshot := contracts.Snapshot{
		Terminals: slices.DeleteFunc(slices.Clone(e.state.Terminals), func(terminal contracts.Terminal) bool { return terminal.SessionID != "" }),
	}
	for sessionID := range records {
		if e.sessionIndex(sessionID) < 0 {
			delete(records, sessionID)
			delete(outputRefs, sessionID)
			if _, queued := e.pendingSessionCleanup[sessionID]; queued {
				delete(images, sessionID)
			} else {
				updateSessionImageRefs(images, sessionID, sessionImageRefs{}, imageCandidates)
			}
		}
	}
	if err := e.persistStandaloneTerminals(&snapshot); err != nil {
		return err
	}
	durable := persistenceIndex(e.state)
	durable.Terminals = snapshot.Terminals
	stats := persistedStatistics{Format: engineDiskFormat, Metrics: e.state.Metrics, ApplicationUsage: e.state.ApplicationUsage}
	if len(unavailable) > 0 {
		// A record and its index summary commit together. An unrelated online
		// save must not publish metadata for a historical record we could not
		// update. This exceptional path reads only the small committed index.
		data, err := os.ReadFile(indexPath)
		if err != nil {
			return err
		}
		var committed diskState
		if err := json.Unmarshal(data, &committed); err != nil {
			return err
		}
		committedStats, err := readStatistics(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		stats.ApplicationUsage = RestoreUnavailableUsage(stats.ApplicationUsage, committedStats.ApplicationUsage, unavailable)
		stats.Metrics = maps.Clone(stats.Metrics)
		if stats.Metrics == nil {
			stats.Metrics = make(map[string]contracts.ConversationMetrics)
		}
		for _, id := range unavailable {
			if summary, exists := committedStats.Metrics[id]; exists {
				stats.Metrics[id] = summary
			} else {
				delete(stats.Metrics, id)
			}
		}
		// Ancestors must include the committed child's summary, not statistics
		// from a record whose source write failed.
		projection := contracts.Snapshot{Sessions: durable.Sessions, Metrics: stats.Metrics}
		accounting.Refresh(&projection, unavailable)
		stats.Metrics = projection.Metrics
		for i, session := range durable.Sessions {
			if !slices.Contains(unavailable, session.ID) {
				continue
			}
			index := slices.IndexFunc(committed.Snapshot.Sessions, func(old contracts.Session) bool { return old.ID == session.ID })
			if index < 0 {
				return fmt.Errorf("committed index is missing conversation %s", session.ID)
			}
			durable.Sessions[i] = committed.Snapshot.Sessions[index]
		}
		durable.Runs = slices.DeleteFunc(durable.Runs, func(run contracts.Run) bool { return slices.Contains(unavailable, run.SessionID) })
		for _, run := range committed.Snapshot.Runs {
			if slices.Contains(unavailable, run.SessionID) {
				durable.Runs = append(durable.Runs, run)
			}
		}
	}
	for _, candidate := range e.imageGarbage {
		imageCandidates[candidate] = struct{}{}
	}
	imageGarbage := unreferencedImages(images, imageCandidates)
	// Statistics are a derived projection: nonterminal progress and commits
	// inside an active turn leave them to the next full commit outside a turn,
	// so the large file is not rewritten every few seconds.
	if e.statisticsWrite && e.statisticsDirty {
		if err := writeStatistics(root, stats); err != nil {
			return err
		}
		e.statisticsDirty = false
	}
	index, err := json.Marshal(diskState{Format: engineDiskFormat, Snapshot: durable, Records: records, Images: images, ImageGarbage: imageGarbage, ToolOutputRefs: outputRefs, SessionGarbage: e.pendingSessionCleanup})
	if err != nil {
		return err
	}
	indexHash := sha256.Sum256(index)
	unchanged := e.indexHashKnown && indexHash == e.indexHash
	if unchanged {
		info, statErr := os.Stat(indexPath)
		unchanged = statErr == nil && info.Mode().IsRegular()
	}
	if !unchanged {
		if err := storage.WriteJSONBytes(indexPath, index); err != nil {
			if errors.Is(err, storage.ErrReplacementNotSynced) {
				// The new index is visible, but either index could survive a crash.
				// Keep all record and image bytes until a later durable commit.
				written = nil
				clear(imageCandidates)
			}
			return err
		}
		e.indexHash, e.indexHashKnown = indexHash, true
	}
	e.sessionRecords = records
	e.toolOutputRefs = outputRefs
	e.sessionImages = images
	e.imageGarbage = e.collectSessionImages(imageGarbage)
	e.commitStandaloneTerminals(&snapshot)
	for _, i := range saved {
		e.state.Sessions[i].StorageError = ""
		delete(e.sessionDirty, e.state.Sessions[i].ID)
	}
	for sessionID := range e.sessionDirty {
		if e.sessionIndex(sessionID) < 0 {
			delete(e.sessionDirty, sessionID)
		}
	}
	return nil
}

func validRecordHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func mergeJournalReferences(previous, current []string) []string {
	if len(current) == 0 {
		return previous
	}
	if len(previous) == 0 || slices.Equal(previous, current) {
		return current
	}
	refs := slices.Concat(previous, current)
	slices.Sort(refs)
	return slices.Compact(refs)
}

func (e *Engine) writeSessionJournal(disk sessionDisk, previous string, refs *sessionImageRefs) (string, error) {
	cache := e.recordEncoding(disk.SessionID)
	prior := cache.journal
	if previous == "" {
		prior = journalRevision{}
	} else if prior.position.Cursor != previous {
		doc, position, err := e.readSessionJournal(disk.Session, previous)
		if err != nil {
			return "", err
		}
		_, revision, err := doc.Project(doc.Head())
		if err != nil {
			return "", err
		}
		prior = journalRevision{position, revision}
	}
	selection := e.performance.encoding.navigation[disk.SessionID]
	if selection.nodeID != "" {
		prior.revision = selection.revision
	}
	fork := e.performance.encoding.forks[disk.SessionID]
	batch, rev, err := e.encodeSessionJournal(disk, prior.revision, fork, selection.nodeID)
	if err != nil {
		return "", err
	}
	folder, err := e.openStoredSessionDirectory(disk.RootID, disk.SessionID)
	if err != nil {
		return "", err
	}
	defer folder.Close()
	var write func(io.Writer) error
	if batch.Changed() {
		write = batch.Write
	}
	pos, err := storage.AppendSessionJournal(folder, prior.position, write)
	if err != nil {
		return "", err
	}
	var additions []string
	for _, item := range e.state.Attachments {
		if _, ok := slices.BinarySearch(refs.Attachments, item.ID); !ok && batch.References(item.ID, tree.Message, "history", "context") {
			additions = append(additions, item.ID)
		}
	}
	slices.Sort(additions)
	refs.Attachments = mergeJournalReferences(refs.Attachments, additions)
	refs.Queued = nil
	if len(disk.Queue) > 0 {
		refs.Queued = attachmentIDsInRecord(disk.Queue, attachmentIDs(e.state.Attachments))
		slices.Sort(refs.Queued)
	}
	cache.journal = journalRevision{pos, rev}
	return pos.Cursor, nil
}

func (e *Engine) removeSessionRecord(rootID, sessionID, record string) error {
	folder, err := e.openStoredSessionDirectory(rootID, sessionID)
	if err != nil {
		return err
	}
	defer folder.Close()
	return storage.RemoveSessionJournal(folder, record)
}

// Only empty reservations created by a failed command may be removed. Never
// recursively remove a working directory, including a shared derived workspace.
func (e *Engine) releaseEmptySessionDirectories(session contracts.Session) {
	directory, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return
	}
	defer root.Close()
	if parent, err := openRealDirectory(root, "sessions"); err == nil {
		_ = storage.RemoveRoot(parent, session.ID)
		_ = parent.Close()
	}
	if session.CWD == filepath.Join(directory, "workspaces", session.ID) {
		if parent, err := openRealDirectory(root, "workspaces"); err == nil {
			_ = storage.RemoveRoot(parent, session.ID)
			_ = parent.Close()
		}
	}
}

func (e *Engine) openStoredSessionDirectory(rootID, sessionID string) (*os.Root, error) {
	directory, err := e.storage.Resolve(rootID)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return openSessionDirectory(root, sessionID)
}

func openSessionDirectory(root *os.Root, sessionID string) (*os.Root, error) {
	if !validSessionDirectoryID(sessionID) {
		return nil, errors.New("invalid conversation directory identity")
	}
	parent, err := openRealDirectory(root, "sessions")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return openRealDirectory(parent, sessionID)
}

// Root confines traversal, but permits links to other locations inside itself.
// An owned directory must also be a real, stable directory so that two
// conversations cannot alias each other's records or garbage collection.
func openRealDirectory(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("owned data directory must not be a link: %s", name)
	}
	folder, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	file, err := folder.Open(".")
	if err == nil {
		var opened os.FileInfo
		opened, err = file.Stat()
		_ = file.Close()
		if err == nil && !os.SameFile(before, opened) {
			err = errors.New("owned data directory changed while opening")
		}
	}
	if err == nil {
		var after os.FileInfo
		after, err = parent.Lstat(name)
		if err == nil && (!after.IsDir() || after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, after)) {
			err = errors.New("owned data directory changed while opening")
		}
	}
	if err != nil {
		_ = folder.Close()
		return nil, err
	}
	return folder, nil
}

const sessionIDPrefix = "session-"

func newShortID() string { return strings.ToLower(rand.Text())[:12] }

func validSessionDirectoryID(value string) bool {
	// Persisted directory identities are used verbatim when opening a conversation.
	value = strings.TrimPrefix(value, sessionIDPrefix)
	if len(value) != 12 {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func (e *Engine) reserveSessionLocked(rootID string) (string, string, error) {
	root, err := e.storage.Resolve(rootID)
	if err != nil {
		return "", "", err
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return "", "", err
	}
	defer handle.Close()
	if err := storage.MkdirRoot(handle, "sessions", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", "", err
	}
	parent, err := openRealDirectory(handle, "sessions")
	if err != nil {
		return "", "", err
	}
	defer parent.Close()
	for {
		sessionID := sessionIDPrefix + newShortID()
		if e.sessionIndex(sessionID) >= 0 {
			continue
		}
		if err := storage.MkdirRoot(parent, sessionID, 0700); errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return "", "", err
		}
		return sessionID, root, nil
	}
}

// sessionLogf is called under the engine lock, before a session can be deleted.
func (e *Engine) sessionLogf(session contracts.Session, format string, args ...any) {
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + fmt.Sprintf(format, args...) + "\n"
	if err := storage.AppendSessionLog(e.storage, session.StorageRootID, session.ID, []byte(line)); err != nil {
		applog.Printf(applog.Storage, "", "write session log %q: %v", session.ID, err)
	}
}
