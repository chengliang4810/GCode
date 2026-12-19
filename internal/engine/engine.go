package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/host/subscription"
	"gcode/internal/mcp"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"gcode/internal/profile"
	"gcode/internal/session"
	"gcode/internal/storage"
	"gcode/internal/streamtext"
	"gcode/internal/terminalhost"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Options struct {
	Storage *storage.Store
	Client  *model.Client
	Catalog *modelcatalog.Cache

	// CredentialPaths lists deployment-specific files excluded from file reads.
	CredentialPaths []string
}

type activeRun struct {
	general contracts.GeneralSettings

	messageID       string
	messageIndex    int
	textBlocks      [2]streamtext.Buffer
	goalBudgetSeen  bool
	goalRevision    uint64 // revision delivered to the latest admitted model request; guarded by Engine.mu
	hook            func(context.Context, agent.HookInput) (agent.HookResult, error)
	cancel          context.CancelFunc
	id              string
	question        *session.Question
	edits           map[string]editBefore
	replyChanges    map[string]replyFileChange
	compacting      bool
	done            chan struct{}
	err             error
	output          string
	outputFile      string
	subagent        *subagentExecution
	selection       contracts.ModelSelection
	providers       []model.Provider
	model           model.Model
	goal            goalScope
	sideChatHistory []model.Message
	sideChatContext []model.Message
	// lastPersist bounds how often a running turn rewrites the conversation.
	// It is guarded by Engine.mu.
	lastPersist time.Time
}

type Engine struct {
	mcpSessions           mcp.Manager
	toolOutputRefs        map[string][]string
	pendingSessionCleanup map[string]sessionCleanupRecord
	sessionCleanup        []sessionCleanup
	cleanupDone           chan struct{}

	performance       enginePerformance
	instructionsMu    sync.Mutex
	mu                stateMutex
	storage           *storage.Store
	credentialPaths   []string
	sessionDirty      map[string]struct{}
	indexHash         [32]byte
	indexHashKnown    bool
	sessionRecords    map[string]string
	sessionImages     map[string]sessionImageRefs
	imageGarbage      []rootImage
	persistErrors     []error
	persistLiveRead   bool
	loadedSessions    map[string]bool
	client            *model.Client
	state             contracts.Snapshot
	providers         []model.Provider
	history           map[string][]model.Message
	context           map[string][]model.Message
	prompts           map[string]model.Prompt
	runs              map[string]*activeRun
	taskModels        map[string]taskModel
	naming            map[string]*namingRun
	gitOperations     map[string]context.CancelFunc
	checkoutProjects  map[string]int
	checkoutRequests  map[string]bool
	events            subscription.Feed
	sessionRefs       map[string]int
	sessionReads      map[string]*sessionRead
	closeOnce         sync.Once
	closeErr          error
	closed            bool
	done              chan struct{}
	wg                sync.WaitGroup
	terminals         map[string]*terminalhost.Session
	terminalOps       map[string]*sync.Mutex
	resources         userResourceCatalog
	fileAgentsCWD     string
	modelChecks       map[string]*modelCheckRun
	modelCheckResults map[string]contracts.ModelCheck
	modelFetchRuns    map[string]*modelFetchRun
	modelFetchResults map[string]contracts.ModelFetch
	catalog           *modelcatalog.Cache
	catalogCancel     context.CancelFunc
	catalogDone       chan struct{}
	catalogWatchDone  chan struct{}
	catalogRefresh    sync.WaitGroup
	automationDone    chan struct{}
	maintenanceDone   chan struct{}
	flushDone         chan struct{}
	sessionHookOnce   map[string]*agent.HookOnceState
	// hookApprovals is this engine's memory of "always allow in this session"
	// grants: host memory, never session data, and never shared with another
	// engine in the same process.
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
	e := &Engine{storage: options.Storage, client: client, runs: map[string]*activeRun{}, done: make(chan struct{}), history: map[string][]model.Message{}, context: map[string][]model.Message{}, terminals: map[string]*terminalhost.Session{}}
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
	e.prompts = map[string]model.Prompt{}
	e.modelChecks, e.modelCheckResults = map[string]*modelCheckRun{}, map[string]contracts.ModelCheck{}
	e.modelFetchRuns, e.modelFetchResults = map[string]*modelFetchRun{}, map[string]contracts.ModelFetch{}
	e.projectScans = map[string]*projectScan{}
	e.projectScanner = collectProjectFiles
	e.naming = map[string]*namingRun{}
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
	e.state = contracts.Snapshot{SchemaVersion: contracts.SchemaVersion, Revision: 1, Settings: contracts.DefaultSettings(), Messages: map[string][]contracts.Message{}, ContextUsage: map[string]contracts.ContextUsage{}, Capabilities: contracts.Capabilities{Browser: true}, ModelCatalog: contracts.ModelCatalogState{State: contracts.CatalogEmpty}}
	hostname, _ := os.Hostname()
	e.state.Devices = []contracts.Device{{ID: "local", Name: hostname, Platform: runtime.GOOS, Architecture: runtime.GOARCH, Current: true, Status: "connected", LastSeen: time.Now()}}
	config, err := profile.Load(e.storage)
	if err != nil {
		return nil, err
	}
	e.state.Settings, e.providers = config.Settings, config.Providers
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
	globalAgents, err := discoverGlobalAgents(e.storage.ConfigDirectory())
	if err != nil {
		log.Printf("discover global agents: %v", err)
	}
	e.state.UserResources.GlobalAgents.Items = globalAgents
	e.refreshUserResourcesLocked()
	e.sessionHookOnce = map[string]*agent.HookOnceState{}
	e.sessionStarted = map[string]bool{}
	e.sessionTools = map[string]*sessionToolSet{}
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
	e.mu.Lock()
	e.retryPendingSessionCleanupLocked()
	e.mu.Unlock()
	e.wg.Add(1)
	go e.runAutoArchive()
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
	return e.subscribeFrom(ctx, nil, sessionIDs...)
}

func (e *Engine) SubscribeFrom(ctx context.Context, after uint64, sessionIDs ...string) (<-chan contracts.Event, error) {
	return e.subscribeFrom(ctx, &after, sessionIDs...)
}

func (e *Engine) subscribeFrom(ctx context.Context, after *uint64, sessionIDs ...string) (<-chan contracts.Event, error) {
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

	ch := e.events.Subscribe(e.snapshotLocked(sessionIDs...), sessionIDs, after)
	e.wg.Go(func() {
		select {
		case <-ctx.Done():
		case <-e.done:
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.events.Remove(ch)
		e.releaseSessionDataLocked(sessionIDs)
	})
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
	e.mcpSessions.Close()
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
	}
	e.settleModelCatalogLocked()
}

func (e *Engine) publishLocked(event contracts.Event) {
	e.state.Revision++

	event.EventID = id("event")
	if event.Message != nil {
		message := projectMessageTodos(*event.Message)
		event.Message = &message
	}
	e.events.Publish(event, &e.state, changedDomains(event.Kind), e.snapshotProjectionLocked, e.projectSectionsLocked)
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
	return contracts.HostStatus{Revision: e.state.Revision, Sequence: e.events.Sequence()}, nil
}

// chinese reports whether host-authored conversation diagnostics use Chinese.
func (e *Engine) chinese() bool { return e.state.Settings.General.Language == "zh-CN" }
