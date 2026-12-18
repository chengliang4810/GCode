package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"gcode/internal/plugins"
	"gcode/internal/storage"
	"gcode/internal/streamtext"
	"gcode/internal/terminalhost"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type Options struct {
	LocalDesktop bool
	ToolGuard    ToolGuard
	Storage      *storage.Store
	Client       *model.Client
	Catalog      *modelcatalog.Cache

	// CredentialPaths lists deployment-specific files excluded from file reads.
	CredentialPaths []string
}

type activeRun struct {
	modelIntents     []subagentModelIntent
	usedModelIntents map[subagentModelIntent]bool
	modelDecision    contracts.SubagentModelDecision

	messageID    string
	messageIndex int
	// carryMessageID is the user message whose reply file changes this run
	// carries forward after a steering handoff. The summary moves to the new
	// reply, so the input row must not keep a second copy.
	carryMessageID string
	textBlocks     [2]streamtext.Buffer
	goalRevision   uint64 // revision delivered to the latest admitted model request; guarded by Engine.mu
	toolAllowed    func(string) bool
	plugins        []plugins.Bundle
	hook           func(context.Context, agent.HookInput) (agent.HookResult, error)
	cancel         context.CancelFunc
	id             string
	answers        map[string]chan []contracts.QuestionAnswer
	edits          map[string]editBefore
	replyChanges   map[string]replyFileChange
	compacting     bool
	done           chan struct{}
	err            error
	output         string
	outputFile     string
	subagent       *subagentExecution
	selection      contracts.ModelSelection
	profiles       []contracts.SubagentProfile
	providers      []model.Provider
	model          model.Model
	goal           goalScope
	pending        map[string]contracts.QueuedMessage
	wake           chan struct{}
	// nextInput opens a new task after this run settles. Steering waits for
	// a step boundary; only the explicit Send now action cancels this run.
	nextInput      *contracts.QueuedMessage
	inputInterrupt bool
	// Side chats inherit through the latest accepted human input, before the
	// active reply and its tools. These snapshots also survive live compaction.
	sideChatHistory []model.Message
	sideChatContext []model.Message
	// lastPersist bounds how often a running turn rewrites the conversation.
	// It is guarded by Engine.mu.
	lastPersist time.Time

	rejectedGoalInput  bool   // a rejected supplement cannot cancel the accepted objective
	goalCanceled       bool   // pause or clear revoked this run, guarded by Engine.mu
	goalTodoID         string // model's current admitted goal item, guarded by Engine.mu
	goalQuietTools     int    // consecutive tool results without new evidence, guarded by Engine.mu
	goalTaskVersion    uint64 // background outcomes shown to the last worker request
	goalOverflowTokens int    // estimated size of a request rejected for context
	goalRebuilding     int    // prior rejected size until this recovered context succeeds
	verifierAutoChoice bool   // worker-owned; this run's bound model rejected forced tool choice
}

type Engine struct {
	toolOutputRefs        map[string][]string
	pendingSessionCleanup map[string]sessionCleanupRecord
	sessionCleanup        []sessionCleanup
	cleanupDone           chan struct{}

	localDesktop       bool
	performance        enginePerformance
	toolGuard          ToolGuard
	instructionsMu     sync.Mutex
	mu                 stateMutex
	storage            *storage.Store
	credentialPaths    []string
	sessionDirty       map[string]struct{}
	indexHash          [32]byte
	indexHashKnown     bool
	sessionRecords     map[string]string
	goalSchedules      map[string]goalScheduleEntry
	goalAdmissionRetry map[string]time.Time
	goalCheckpoints    map[string]goalCheckpoint
	sessionImages      map[string]sessionImageRefs
	imageGarbage       []rootImage
	persistErrors      []error
	persistLiveRead    bool
	loadedSessions     map[string]bool
	client             *model.Client
	state              contracts.Snapshot
	providers          []model.Provider
	history            map[string][]model.Message
	context            map[string][]model.Message
	prompts            map[string]model.Prompt
	runs               map[string]*activeRun
	taskModels         map[string]taskModel
	naming             map[string]*namingRun
	gitOperations      map[string]context.CancelFunc
	checkoutProjects   map[string]int
	checkoutRequests   map[string]bool
	subs               map[uint64]chan contracts.Event
	subSessions        map[uint64][]string
	sessionRefs        map[string]int
	sessionReads       map[string]*sessionRead
	subNext            uint64
	sequence           uint64
	recentEvents       []contracts.Event
	recentEventHead    int
	eventFloor         uint64
	closeOnce          sync.Once
	closeErr           error
	closed             bool
	done               chan struct{}
	wg                 sync.WaitGroup
	terminals          map[string]*terminalhost.Session
	terminalOps        map[string]*sync.Mutex
	resources          userResourceCatalog
	fileAgentsCWD      string
	modelChecks        map[string]*modelCheckRun
	modelCheckResults  map[string]contracts.ModelCheck
	modelFetchRuns     map[string]*modelFetchRun
	modelFetchResults  map[string]contracts.ModelFetch
	catalog            *modelcatalog.Cache
	catalogCancel      context.CancelFunc
	catalogDone        chan struct{}
	catalogWatchDone   chan struct{}
	catalogRefresh     sync.WaitGroup
	automationDone     chan struct{}
	goalSchedulerDone  chan struct{}
	maintenanceDone    chan struct{}
	flushDone          chan struct{}
	plugins            *plugins.Manager
	pluginProjectionMu sync.Mutex
	pluginOperations   map[string]context.CancelFunc
	pluginConfig       map[string]map[string]string
	sessionHookOnce    map[string]*agent.HookOnceState
	// hookApprovals is this engine's memory of "always allow in this session"
	// grants: host memory, never session data, and never shared with another
	// engine in the same process.
	hookApprovals  hookPermissionApprovals
	sessionStarted map[string]bool
	sessionTools   map[string]*sessionToolSet
	projectScans   map[string]*projectScan
	projectScanner func(context.Context, contracts.Project) ([]contracts.File, error)
	// background is canceled when the host closes; asynchronous hooks use it
	// because they outlive the turn that started them.
	background     context.Context
	hookBackground sync.WaitGroup

	// catalogPending marks a refresh this engine started; the remote catalog
	// reports loading until it settles.
	catalogPending bool

	// statisticsDirty marks usage projections that differ from the durable
	// engine-statistics.json. Progress saves and commits during an active
	// turn leave it pending; the next full commit outside a turn writes it.
	statisticsDirty bool
	// statisticsWrite is writer-local: this commit may rewrite the large
	// statistics projection.
	statisticsWrite bool
}

var _ contracts.Service = (*Engine)(nil)

func Open(options Options) (*Engine, error) {
	var err error
	if options.Storage == nil {
		return nil, errors.New("data storage is required")
	}
	client := options.Client
	if client == nil {
		client = model.NewClient()
	}
	e := &Engine{toolGuard: options.ToolGuard, storage: options.Storage, client: client, runs: map[string]*activeRun{}, subs: map[uint64]chan contracts.Event{}, done: make(chan struct{}), history: map[string][]model.Message{}, context: map[string][]model.Message{}, terminals: map[string]*terminalhost.Session{}}
	for _, path := range options.CredentialPaths {
		if path == "" {
			continue
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, errors.New("cannot resolve configured credential path")
		}
		e.credentialPaths = append(e.credentialPaths, absolute)
	}
	e.localDesktop = options.LocalDesktop
	e.prompts = map[string]model.Prompt{}
	e.modelChecks, e.modelCheckResults = map[string]*modelCheckRun{}, map[string]contracts.ModelCheck{}
	e.modelFetchRuns, e.modelFetchResults = map[string]*modelFetchRun{}, map[string]contracts.ModelFetch{}
	e.projectScans = map[string]*projectScan{}
	e.projectScanner = collectProjectFiles
	e.naming = map[string]*namingRun{}
	e.goalAdmissionRetry = make(map[string]time.Time)
	if err := os.MkdirAll(filepath.Join(options.Storage.ConfigDirectory(), "skills"), 0700); err != nil {
		return nil, err
	}
	if err := storage.PrepareRuntime(options.Storage); err != nil {
		return nil, err
	}
	runtimeRoot, err := os.OpenRoot(options.Storage.Directory())
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"workspaces", "uploads", "logs", "sessions"} {
		if err := storage.MkdirRoot(runtimeRoot, name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			_ = runtimeRoot.Close()
			return nil, err
		}
	}
	if err := runtimeRoot.Close(); err != nil {
		return nil, err
	}
	e.state = contracts.Snapshot{SchemaVersion: contracts.SchemaVersion, Revision: 1, Settings: contracts.DefaultSettings(), Messages: map[string][]contracts.Message{}, ContextUsage: map[string]contracts.ContextUsage{}, Capabilities: contracts.Capabilities{Browser: true}, User: contracts.User{ID: "local", Name: "Local", Initials: "G"}, ModelCatalog: contracts.ModelCatalogState{State: contracts.CatalogEmpty}, Integrations: contracts.IntegrationState{ProvidersState: contracts.LoadReady}}
	hostname, _ := os.Hostname()
	e.state.Devices = []contracts.Device{{ID: "local", Name: hostname, Platform: runtime.GOOS, Architecture: runtime.GOARCH, Current: true, Status: "connected", LastSeen: time.Now()}}
	if err := e.loadPersistence(); err != nil {
		return nil, err
	}
	for i := range e.state.Sessions {
		e.state.Sessions[i].ModelRetry = nil
	}
	if err := e.recoverAutomationsLocked(time.Now()); err != nil {
		return nil, err
	}
	e.loadStandaloneTerminals()
	e.refreshProvidersLocked()
	for i := range e.state.Terminals {
		if e.state.Terminals[i].Status == "running" {
			e.state.Terminals[i].Status = "interrupted"
		}
	}
	for key, refs := range e.state.RepoRefs {
		if refs.State == contracts.LoadLoading || refs.Switching != "" {
			refs.State, refs.Error, refs.Switching = contracts.LoadError, "Repository operation was interrupted when the host stopped; refresh to retry.", ""
			e.state.RepoRefs[key] = refs
		}
	}
	e.refreshStorageLocked()
	e.resources, err = readResourceCatalog(e.storage.ConfigDirectory())
	if err != nil {
		return nil, err
	}
	globalSkills, err := discoverGlobalSkills()
	if err != nil {
		log.Printf("discover global skills: %v", err)
	}
	e.state.UserResources.GlobalSkills.Items = globalSkills
	globalAgents, err := discoverGlobalAgents(e.storage.ConfigDirectory())
	if err != nil {
		log.Printf("discover global agents: %v", err)
	}
	e.state.UserResources.GlobalAgents.Items = globalAgents
	e.refreshUserResourcesLocked()
	e.plugins, err = plugins.NewManager(filepath.Join(e.storage.ConfigDirectory(), "plugins"))
	if err != nil {
		return nil, err
	}
	// Storage owns the exclusive configuration lock and no workers exist yet.
	// Old immutable versions cannot be in use by a previous host at this point.
	if err := e.plugins.PruneUnused(context.Background(), true); err != nil {
		log.Printf("plugin tree cleanup: %v", err)
	}
	e.pluginOperations = map[string]context.CancelFunc{}
	e.sessionHookOnce = map[string]*agent.HookOnceState{}
	e.sessionStarted = map[string]bool{}
	e.sessionTools = map[string]*sessionToolSet{}
	e.pluginConfig, err = readPluginConfiguration(e.storage.ConfigDirectory())
	if err != nil {
		return nil, err
	}
	e.state.Plugins = e.pluginProjection()
	e.applyPluginConfiguredLocked()
	e.mu.Lock()
	err = e.persistLocked()
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	e.catalog = options.Catalog
	if e.catalog == nil {
		e.catalog, err = modelcatalog.Open(modelcatalog.Options{Directory: filepath.Join(options.Storage.Directory(), "cache", "gcode")})
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.catalogCancel = cancel
	e.background = ctx
	e.catalogDone = make(chan struct{})
	// The watcher lives as long as the engine, so it keeps its own done
	// channel: e.wg tracks work a caller may wait on mid-life, and a permanent
	// goroutine there would make every such wait block forever.
	e.catalogWatchDone = make(chan struct{})
	go func() {
		defer close(e.catalogWatchDone)
		e.watchModelCatalog(ctx)
	}()
	go func() {
		defer close(e.catalogDone)
		e.catalog.Run(ctx)
	}()
	e.mu.Lock()
	// A refresh that is already due starts immediately, so the first snapshot
	// reports loading instead of a settled catalog.
	e.settleModelCatalogLocked()
	e.mu.Unlock()
	maintenance := storage.StartRuntimeMaintenance(ctx, options.Storage)
	e.maintenanceDone = make(chan struct{})
	go func() {
		defer close(e.maintenanceDone)
		ticker := time.NewTicker(storage.RuntimeMaintenanceInterval)
		defer ticker.Stop()
		for {
			select {
			case err, ok := <-maintenance:
				if !ok {
					return
				}
				log.Printf("runtime storage maintenance: %v", err)
			case <-ticker.C:
				e.mu.Lock()
				e.retryPendingSessionCleanupLocked()
				e.mu.Unlock()
			}
		}
	}()
	e.mu.Lock()
	for _, project := range e.state.Projects {
		if project.FilesState == contracts.LoadLoading {
			e.startProjectFilesLocked(project)
		}
	}
	e.mu.Unlock()
	e.flushDone = make(chan struct{})
	go e.flushRunningConversations(ctx)
	e.automationDone = make(chan struct{})
	go e.runAutomationScheduler()
	e.goalSchedulerDone = make(chan struct{})
	go e.runGoalScheduler()
	e.mu.Lock()
	e.retryPendingSessionCleanupLocked()
	e.mu.Unlock()
	if e.localDesktop {
		e.wg.Add(1)
		go e.runAutoArchive()
	}
	return e, nil
}

func (e *Engine) Bootstrap(ctx context.Context) (contracts.Snapshot, error) { return e.Snapshot(ctx) }
func (e *Engine) Snapshot(ctx context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	sessionIDs = uniqueSessionIDs(sessionIDs)
	// Only nonterminal progress saves permit live reads. Commands and final
	// settlement must finish before snapshots can expose their result.
	e.mu.view.Lock()
	ready := e.persistLiveRead
	for _, sessionID := range sessionIDs {
		if e.sessionIndex(sessionID) >= 0 && !e.loadedSessions[sessionID] {
			ready = false
			break
		}
	}
	if ready {
		err := e.checkLocked(ctx)
		var snapshot contracts.Snapshot
		if err == nil {
			snapshot = e.snapshotLocked(sessionIDs...)
		}
		e.mu.view.Unlock()
		return snapshot, err
	}
	e.mu.view.Unlock()
	if err := e.prepareSessionView(ctx, sessionIDs); err != nil {
		return contracts.Snapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.releaseSessionDataLocked(sessionIDs)
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Snapshot{}, err
	}
	return e.snapshotLocked(sessionIDs...), nil
}
func (e *Engine) Subscribe(ctx context.Context, sessionIDs ...string) (<-chan contracts.Event, error) {
	return e.subscribeFrom(ctx, 0, false, sessionIDs...)
}

func (e *Engine) SubscribeFrom(ctx context.Context, after uint64, sessionIDs ...string) (<-chan contracts.Event, error) {
	return e.subscribeFrom(ctx, after, true, sessionIDs...)
}

func (e *Engine) subscribeFrom(ctx context.Context, after uint64, resume bool, sessionIDs ...string) (<-chan contracts.Event, error) {
	sessionIDs = uniqueSessionIDs(sessionIDs)
	if err := e.prepareSessionView(ctx, sessionIDs); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		e.releaseSessionDataLocked(sessionIDs)
		return nil, err
	}
	e.subNext++
	id := e.subNext
	ch := make(chan contracts.Event, 256)
	e.subs[id] = ch
	if e.subSessions == nil {
		e.subSessions = make(map[uint64][]string)
	}
	e.subSessions[id] = sessionIDs
	if resume && after >= e.eventFloor && after <= e.sequence {
		for offset := range e.recentEvents {
			event := e.recentEvents[(e.recentEventHead+offset)%len(e.recentEvents)]
			if event.Sequence <= after {
				continue
			}
			owned := event
			if owned.SessionID != "" && !slices.Contains(sessionIDs, owned.SessionID) {
				owned.Text = ""
			}
			if event.ExitCode != nil {
				code := *event.ExitCode
				owned.ExitCode = &code
			}
			ch <- owned
		}
	}
	snapshot := e.snapshotLocked(sessionIDs...)
	e.rememberSubscriberFilesLocked(id)
	// A subscription without a session scope receives no conversation bodies:
	// the projection only fills in the sessions it was scoped to. The frame says
	// so rather than letting an empty map mean "every conversation lost its
	// history" (contracts.Event.MessagesUnchanged, contracts.FoldEvent).
	initial := contracts.Event{Kind: "snapshot", Revision: snapshot.Revision, Sequence: e.sequence}
	if len(sessionIDs) == 0 {
		initial.MessagesUnchanged = true
	}
	initial.Snapshot = &snapshot
	ch <- initial
	go func() {
		select {
		case <-ctx.Done():
		case <-e.done:
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if current, ok := e.subs[id]; ok {
			delete(e.subs, id)
			delete(e.subSessions, id)
			delete(e.performance.subscriberFiles, id)
			delete(e.performance.subscriberAutomations, id)
			close(current)
			e.releaseSessionDataLocked(sessionIDs)
		}
	}()
	return ch, nil
}
func (e *Engine) Close() error {
	e.closeOnce.Do(func() { e.closeErr = e.shutdown() })
	return e.closeErr
}

func (e *Engine) shutdown() error {
	e.mu.Lock()
	e.closed = true
	for _, scan := range e.projectScans {
		scan.cancel()
	}
	e.catalogCancel()
	close(e.done)
	for _, check := range e.modelChecks {
		check.cancel()
	}
	for _, run := range e.runs {
		run.cancel()
	}
	for _, run := range e.naming {
		run.cancel()
	}
	for _, cancel := range e.gitOperations {
		cancel()
	}
	for _, cancel := range e.pluginOperations {
		cancel()
	}
	hosts := make([]*terminalhost.Session, 0, len(e.terminals))
	for _, host := range e.terminals {
		hosts = append(hosts, host)
	}
	toolOwners := make([]*sessionToolSet, 0, len(e.sessionTools))
	for _, owner := range e.sessionTools {
		toolOwners = append(toolOwners, owner)
	}
	e.mu.Unlock()
	for _, owner := range toolOwners {
		owner.cleanup()
	}
	for _, host := range hosts {
		_ = host.Close()
	}
	e.wg.Wait()
	// The background context is already canceled, so background hooks stop and
	// their final report still reaches the state before storage closes.
	e.hookBackground.Wait()
	<-e.catalogWatchDone
	e.catalogRefresh.Wait()
	<-e.catalogDone
	<-e.maintenanceDone
	<-e.flushDone
	<-e.automationDone
	<-e.goalSchedulerDone
	e.mu.Lock()
	// Flush available roots even when an unrelated historical disk vanished.
	// Report any unsaved records after committing the roots that remain online.
	err := e.persistLocked()
	err = errors.Join(err, errors.Join(e.persistErrors...))
	e.mu.Unlock()
	if err != nil {
		log.Printf("save runtime state before shutdown: %v", err)
	}
	return errors.Join(err, e.storage.Close())
}
func (e *Engine) checkLocked(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.closed {
		return errors.New("engine is closed")
	}
	return nil
}
func id(prefix string) string { return prefix + "-" + strings.ToLower(rand.Text()) }
func (e *Engine) refreshStorageLocked() {
	e.state.Runtime = &contracts.RuntimeInfo{ConfigDirectory: e.storage.ConfigDirectory(), DataDirectory: e.storage.Directory(), PendingDirectory: e.storage.Pending(), StorageError: e.storage.ChangeError()}
}
func (e *Engine) refreshProvidersLocked() {
	e.state.CustomProviders = nil
	e.state.Providers = nil
	e.state.Models = nil
	e.state.Integrations.Providers = nil
	for _, config := range e.providers {
		public := model.CloneProvider(config)
		public.APIKey = ""
		e.state.CustomProviders = append(e.state.CustomProviders, contracts.ProviderConfiguration{Provider: public, HasAPIKey: config.APIKey != "", ModelChecks: e.providerModelChecksLocked(config.ID), ModelFetch: e.providerModelFetchLocked(config.ID)})
		provider := contracts.Provider{ID: config.ID, Name: config.Name, Logo: config.Logo, Enabled: !config.Disabled, Status: "ready"}
		ready := config.Ready()
		if config.Disabled {
			provider.Status = "disabled"
		} else if !ready {
			provider.Status = "incomplete"
		}
		for _, m := range config.Models {
			if !ready || m.Disabled {
				continue
			}
			key := config.ID + "/" + m.ID
			levels := make([]string, 0, len(m.ReasoningLevels))
			for _, level := range m.ReasoningLevels {
				levels = append(levels, model.ReasoningLabel(level))
			}
			e.state.Models = append(e.state.Models, contracts.Model{ID: key, ProviderID: config.ID, Label: m.ID, ContextLimit: m.ContextWindow, ReasoningLevels: levels})
			provider.Models = append(provider.Models, key)
		}
		e.state.Providers = append(e.state.Providers, provider)
		e.state.Integrations.Providers = append(e.state.Integrations.Providers, contracts.ProviderDetails{ProviderID: config.ID, TargetID: "local", Installed: true, Enabled: !config.Disabled, InstallState: "idle", AccountsState: contracts.LoadReady})
	}
	e.settleModelCatalogLocked()
}

// publishLocked 发布一个元数据事件：帧里的条目增量由 patch.go 的登记表决定。
func (e *Engine) publishLocked(event contracts.Event) {
	e.publishWithEntryOpsLocked(event, nil)
}

// publishWithEntryOpsLocked 是 publishLocked 加上“站点自证的条目增量”：有些站点在
// 改动的那一刻才知道事件前的值（目前是 project.files.changed 的文件树 diff），编码器
// 只看得到事件后的投影，于是站点把 before + ops 一起交上来，编码器用
// contracts.VerifyEntryOps 现场重放，重放结果与事件后区段不相等就退回整域
// （见 patch.go 的 patchVerifiedEntryOps）。
//
// delta 只有对不受 scope 过滤的区段才成立：同一份 ops 要发给每个订阅者，而客户端
// 此刻的状态就是宿主事件前的状态。
func (e *Engine) publishWithEntryOpsLocked(event contracts.Event, delta patchEntryDelta) {
	e.state.Revision++
	e.sequence++
	event.Revision = e.state.Revision
	event.Sequence = e.sequence
	event.EventID = id("event")
	// Keep only immutable metadata/deltas. Full message bodies are restored by
	// the snapshot after replay, so the journal never pins tool output, images,
	// or nested mutable business objects. Large deltas expire older cursors.
	journal := event
	journal.Message, journal.Snapshot = nil, nil
	if event.ExitCode != nil {
		code := *event.ExitCode
		journal.ExitCode = &code
	}
	payloadBytes := len(journal.ResourceID) + len(journal.PluginID) + len(journal.ComponentID) +
		len(journal.Error) + len(journal.MessageID) + len(journal.BlockKind) +
		len(journal.EventID) + len(journal.Kind) + len(journal.SessionID) +
		len(journal.RunID) + len(journal.RequestID) + len(journal.Text)
	if payloadBytes > 64<<10 {
		e.recentEvents = nil
		e.recentEventHead = 0
		e.eventFloor = e.sequence
	} else {
		if len(e.recentEvents) == 128 {
			e.eventFloor = e.recentEvents[e.recentEventHead].Sequence
			e.recentEvents[e.recentEventHead] = journal
			e.recentEventHead = (e.recentEventHead + 1) % len(e.recentEvents)
		} else {
			e.recentEvents = append(e.recentEvents, journal)
		}
	}
	if len(e.subs) == 0 {
		return
	}
	if event.Message != nil {
		message := projectMessageTodos(*event.Message)
		event.Message = &message
	}
	// Each subscriber receives its own deep copy: one subscriber's projection
	// must never observe another subscriber's mutation.
	if event.Message == nil && event.Kind != "message.delta" {
		e.refreshPublishedFilesLocked()
	}
	type projectionKey struct {
		scope  string
		retain collectionRetention
	}
	projections := make(map[projectionKey]contracts.Snapshot)
	snapshotFor := func(scope []string, retain collectionRetention) contracts.Snapshot {
		key := projectionKey{strings.Join(scope, "\x00"), retain}
		projection, ok := projections[key]
		if !ok {
			projection = e.snapshotProjectionLocked(scope...)
			if retain.files {
				projection.Files = nil
			}
			if retain.automations {
				projection.AutomationRuns = nil
			}
			projections[key] = projection
		}
		return contracts.CloneSnapshot(projection)
	}
	for subID, ch := range e.subs {
		scope := e.subSessions[subID]
		owned := event
		if event.ExitCode != nil {
			value := *event.ExitCode
			owned.ExitCode = &value
		}
		// A metadata event carries the typed delta of the sections it changed.
		// The whole projection stays as the fallback for kinds that cannot be
		// expressed as domains: a frame is always one authoritative shape,
		// never a snapshot plus a patch and never a partial patch.
		if event.Message == nil && event.Kind != "message.delta" {
			if patch, ok := e.patchLocked(event, scope, delta); ok {
				owned.Patch = &patch
			} else {
				retain := e.subscriberCollectionRetention(subID)
				snapshot := snapshotFor(scope, retain)
				owned.FilesUnchanged, owned.AutomationRunsUnchanged = retain.files, retain.automations
				owned.MessagesUnchanged = len(scope) == 0
				owned.Snapshot = &snapshot
			}
		}
		if event.Message != nil {
			if slices.Contains(scope, event.SessionID) {
				message := *event.Message
				message = message.Clone()
				owned.Message = &message
			} else {
				owned.Message = nil
			}
		}
		if event.Kind == "message.delta" && !slices.Contains(scope, event.SessionID) {
			owned.Text = ""
		}
		select {
		case ch <- owned:
			if owned.Snapshot != nil {
				e.rememberCollectionGeneration(subID)
			}
		default:
			// A slow consumer gets a complete resynchronization instead of a gap:
			// drop the backlog and send one full snapshot. The frame is stamped as
			// "snapshot" and carries no partial-collection flags, so the consumer
			// rebuilds every section instead of trusting a delta it may have missed.
			e.refreshPublishedFilesLocked()
		drainBacklog:
			for {
				select {
				case <-ch:
				default:
					break drainBacklog
				}
			}
			snapshot := snapshotFor(scope, collectionRetention{})
			e.rememberCollectionGeneration(subID)
			recovery := contracts.Event{Kind: "snapshot", Revision: snapshot.Revision, Sequence: e.sequence, Snapshot: &snapshot}
			// A recovery frame rebuilds every section it carries, but it still
			// carries no bodies for a subscriber without a session scope.
			recovery.MessagesUnchanged = len(scope) == 0
			ch <- recovery
		}
	}
}
func (e *Engine) sessionIndex(id string) int {
	for i := range e.state.Sessions {
		if e.state.Sessions[i].ID == id {
			return i
		}
	}
	return -1
}
func (e *Engine) sessionGroupIndex(id string) int {
	for i := range e.state.SessionGroups {
		if e.state.SessionGroups[i].ID == id {
			return i
		}
	}
	return -1
}
func (e *Engine) projectPath(projectID string) string {
	for _, project := range e.state.Projects {
		if project.ID == projectID {
			return project.Path
		}
	}
	return filepath.Join(e.storage.Directory(), "workspaces")
}

func closeInterruptedCalls(history []model.Message) []model.Message {
	pending := map[string]bool{}
	for _, message := range history {
		for _, call := range message.Calls {
			pending[call.ID] = true
		}
		if message.Role == "tool" {
			delete(pending, message.CallID)
		}
	}
	for callID := range pending {
		history = append(history, model.Message{Role: "tool", CallID: callID, IsError: true, Text: "Execution was interrupted before a result was recorded. Inspect current state before retrying side effects."})
	}
	return history
}

// stateMutex serializes mutations through transaction while view protects the
// live state. I/O releases view while retaining transaction. Read-only staging
// and progress saves admit live reads; pending mutations retain a read barrier
// until the caller settles. No mutation can invalidate a save-failure rollback.
// Always acquire transaction before view for mutations.
type stateMutex struct {
	transaction sync.Mutex
	view        sync.Mutex
}

func (m *stateMutex) Lock() {
	m.transaction.Lock()
	m.view.Lock()
}

func (m *stateMutex) Unlock() {
	m.view.Unlock()
	m.transaction.Unlock()
}

func (m *stateMutex) TryLock() bool {
	if !m.transaction.TryLock() {
		return false
	}
	if !m.view.TryLock() {
		m.transaction.Unlock()
		return false
	}
	return true
}

// HostStatus reports the counters a probe needs without building a snapshot.
// It only takes the state lock: a busy turn must not turn a health check into a
// timeout, and the facts returned here are cheap to read.
func (e *Engine) HostStatus(context.Context) (contracts.HostStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return contracts.HostStatus{}, errors.New("the engine is closed")
	}
	return contracts.HostStatus{Revision: e.state.Revision, Sequence: e.sequence}, nil
}

// chinese reports whether host-authored conversation diagnostics use Chinese.
func (e *Engine) chinese() bool { return e.state.Settings.General.Language == "zh-CN" }
