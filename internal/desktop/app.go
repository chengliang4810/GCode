// Package desktop implements the native application shell.
package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"gcode/internal/applog"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/linkui"
	"gcode/internal/pairinvite"
	"gcode/internal/streamtext"
	"gcode/internal/workbench"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type App struct {
	transcriptStreamUpdates                            *ui.Signal[uint64]
	usageRevision                                      *ui.Signal[uint64]
	captionState                                       *ui.Signal[captionWindowState]
	themeLibraryEntries                                *ui.Signal[[]contracts.ThemeLibraryEntry]
	themeImportPreview                                 *ui.Signal[*contracts.ThemeImportPreview]
	guide                                              appGuide
	predictions                                        map[string]*promptPrediction
	rewrite                                            *promptRewrite
	rewriteRevision                                    *ui.Signal[uint64]
	optimizerPrefs                                     optimizerPreferences
	automationUI                                       automationPageState
	sessionInfoProjection                              sessionInfoProjection
	sessionInfoChanged                                 *ui.Signal[uint64]
	conversationMetricsRead                            conversationMetricsRead
	conversationMetricsRevision                        *ui.Signal[uint64]
	math                                               mathViewState
	notifications                                      *desktopNotifications
	connectionRevision                                 *ui.Signal[uint64]
	localSharing                                       contracts.LocalSharingService
	sharingForm                                        sharingEditor
	issuePairingInvitation                             func() (pairinvite.Invitation, error)
	checkForUpdates                                    func()
	capturePerformance                                 func(context.Context) (string, error)
	performanceLogDirectory                            string
	performanceCapture                                 *ui.Signal[performanceCaptureState]
	performanceDone                                    chan struct{}
	onCloseStart                                       func()
	keepServiceOpen                                    bool
	detachWindow                                       []func()
	switchDevice                                       func(string, func(error))
	connections                                        contracts.ConnectionSettingsService
	runtimeUI                                          runtimeSettingsState
	modelsUI                                           modelSettingsState
	capabilityUI                                       capabilitySettingsState
	settingsRemoval                                    settingsRemovalState
	settingsImport                                     settingsImportState
	settingsImportOpen                                 *ui.Signal[bool]
	pendingSettingsInputCommit                         *settingsInputEdit
	privacyWordsDraft, privacyAllowDraft               privacyListDraft
	providerImport                                     providerImportState
	providerExport                                     providerExportState
	chooseProviderImportPath, chooseProviderExportPath func() (string, error)
	cloudPage                                          cloudSettingsPageState
	cloudPageRevision                                  *ui.Signal[uint64]
	agentsDraft                                        string
	agentsSaved                                        string
	agentsLoading                                      *ui.Signal[bool]
	agentsSaving                                       bool
	agentsSavePending                                  bool
	agentsSaveDone                                     chan struct{}
	branchCreation                                     *branchCreation
	now                                                func() time.Time
	pendingSends                                       map[string]primaryPendingSend
	localSends                                         []*localSend
	messageProjections                                 map[string]pendingMessageProjection
	composerControls
	footerUsage         composerUsageState
	appUsage            appUsageState
	menuBar             menuBarState
	workflowUI          workflowUIState
	teamUI              teamUIState
	teamTemplatesUI     teamTemplateSettingsState
	fileSubagentsUI     fileSubagentSettingsState
	footerGit           composerFooterGitState
	sideComposers       map[string]*sideComposerState
	questionForms       map[string]*questionFormState
	todoPanels          map[string]*todoPanelState
	goalEditors         map[string]*goalEditorState
	messageEditor       messageEditorState
	goalActions         map[string]bool
	background          backgroundSettingsState
	pickAttachmentFiles func() ([]string, error)
	attachmentImports   map[string]int
	draftEpoch          uint64
	mediaLoading        map[string]bool
	mediaSeen           map[string]bool
	mediaAttempts       map[string]time.Time
	mediaQueue          []string
	mediaActive         int
	sidebarUI           sidebarState
	commands            commandPaletteState
	newProject          newProjectState
	annotations         []contracts.Annotation
	stagedRevision      *ui.Signal[uint64]
	hoveredAnnotation   uint32
	focusComposer       bool
	visibleSidebarWidth float32
	sidebarContentWidth float32
	imageZoom           float32
	conversationQuery   string
	findIndex           int
	findOpen            *ui.Signal[bool]
	findSelect          *ui.Signal[uint64]
	fit                 panelAllocation
	panelOpened         [3]uint64
	rightExpanded       bool
	workspaceExpanded   *ui.Signal[bool]
	chatWidth           float32
	// Panel columns ease between widths on open and close (panel_tween.go).
	// painted is the width drawn this frame, content the width each moving
	// pane lays itself out at, motion the toggles waiting for this frame's
	// targets, and frameColumns the allocation the frame draws.
	panelTween                               [3]panelWidthTween
	panelPainted                             [3]float32
	panelContent                             [3]float32
	panelMotion                              [3]bool
	panelReady                               bool
	panelLayoutRevision                      *ui.Signal[uint64]
	sidebarToggleFocus                       bool
	frameColumns                             panelWidths
	sessionStates                            map[string]sessionViewState
	acknowledgedFailures                     map[string]time.Time
	canvasTarget                             *canvasTarget
	chatWorkspacePending                     bool
	desiredSettings                          *contracts.Settings
	authoritativeSettings                    contracts.Settings
	settingsPending                          int
	settingsWriteMu                          sync.Mutex
	settingsWriteBase, settingsWriteRevision uint64
	bottom                                   *workbench.State
	pendingNew                               bool
	pendingNewRequestID                      string
	pendingNewEpoch                          uint64
	pendingNewRuns                           map[string]bool
	service                                  contracts.Service
	ctx                                      context.Context
	cancel                                   context.CancelFunc
	win                                      *mygo.Window
	sessionSubscriptionCancel                context.CancelFunc
	sessionSubscriptionGeneration            uint64
	sessionSubscriptionScope                 []string
	sessionDetailsLoading                    map[string]bool
	// sessionDetailsLoadingSince is when each pending detail load was first
	// marked, so a cached or fast switch never flashes the loading state.
	sessionDetailsLoadingSince map[string]time.Time
	sessionLoadingUpdates      *ui.Signal[uint64]
	// captionButtons reports that the window hides its native caption
	// controls, so the title bar draws the shared SVG ones instead.
	captionButtons                                          bool
	systemDark                                              bool
	state                                                   contracts.Snapshot
	jobs                                                    chan appJob
	closed                                                  bool
	closeOnce                                               sync.Once
	closeDone                                               chan struct{}
	streamText                                              map[string]*transcriptStreamText
	workspace                                               *workbench.State
	route, section, sessionID, projectID, deviceID          string
	shortcutRecorder                                        *ui.Signal[string]
	settingsSection                                         *ui.Signal[string]
	routeView                                               *ui.Signal[string]
	selectedSession                                         *ui.Signal[string]
	composerSendPreference                                  *ui.Signal[string]
	history                                                 []string
	historyIndex                                            int
	sidebar, files, right, terminal                         bool
	sidebarWidth, filesWidth, rightWidth, terminalHeight    float32
	sidebarResize, terminalResize, rightResize, filesResize splitResize
	// dragOrigin keeps the pane sizes a live drag started from, so Escape can
	// put them back; dragMovedFrame says a divider moved this frame, which is
	// what keeps that origin alive.
	dragOrigin                                    paneDragOrigin
	dragMovedFrame                                bool
	paneSaveAt                                    time.Time
	cancelPaneSave                                func()
	restorePaneSplit                              func()
	paneDirty                                     paneDirty
	draft, search, paletteQuery, errorText, toast string
	attachments                                   []contracts.Attachment
	drafts                                        map[string]string
	messageDrafts                                 *MessageDrafts
	expanded                                      map[string]bool
	integrationUI                                 integrationUIState
	messages                                      *transcriptScroll
	md                                            markdown.Options
	userMD                                        markdown.Options
	transcriptImageLoads                          int
	imageGIF                                      *imageGIFPlayback
	imageGIFLoading                               bool
	imageMediaRevision                            *ui.Signal[uint64]
	linkFiles                                     map[string]*transcriptFileIndex
	linkSource                                    string
	linkSelection                                 *linkui.Selection
	// transcriptSelections are the selection scopes of the open transcripts
	// by pane, and transcriptHover the row the pointer is in on each.
	transcriptSelections map[string]*linkui.Selection
	transcriptHover      map[string]*ui.Signal[string]
	sideTranscripts      map[string]*transcriptCache
	activityDetails      activityDetailsCache
	transcriptCache      transcriptCache
	activityMotion       *activityFoldMotion
	activityReveals      map[string]time.Time
	activityRevealOwners map[string]string
	promptShapes         map[promptShapeKey]promptShape
	composer             composerInputState
	composerSurface      ui.Rect
	conversationViewport ui.Rect
	// composerDock owns the blank-canvas ↔ thread handoff. launchingNewSession
	// starts it at the send key, before the host mints the session; the
	// handoff remembers the route being left so the pill morphs its height and
	// chrome instead of switching both in one frame.
	composerDock              composerDockState
	composerFrame             composerDockFrame
	composerHandoff           composerHandoff
	composerPillBox           ui.Rect
	composerPillHeight        float32
	composerExpanded          bool
	launchingNewSession       bool
	chooseTableExportPath     func() (string, error)
	scheduleTableExport       func(func())
	nestedMarkdownTable       bool
	transcriptTableLayout     transcriptRowLayout
	projectMenu               *ui.Signal[bool]
	deviceMenu                *ui.Signal[bool]
	branchMenu, viewMenu      bool
	paletteOpen               *ui.Signal[bool]
	paletteRevision           *ui.Signal[uint64]
	projectSelect             projectSelectState
	attachmentOpen, imageOpen bool
	imageVisible              *ui.Signal[bool]
	imageScale                *ui.Signal[float32]
	errorMessage              *ui.Signal[string]
	projectOpen               *ui.Signal[bool]
	projectPickerRevision     *ui.Signal[uint64]
	imageRef                  string
	branch, checkout          string
	toastKind                 toastKind
	toastUpdates              *ui.Signal[uint64]
	toastUntil                time.Time
	palette                   design.Tokens
	openURL                   func(string)
}

type Options struct {
	GuideMarkerPath         string
	MessageDrafts           *MessageDrafts
	KeepServiceOpen         bool
	BootstrapContext        context.Context
	SwitchDevice            func(string, func(error))
	LocalSharing            contracts.LocalSharingService
	IssuePairingInvitation  func() (pairinvite.Invitation, error)
	Now                     func() time.Time
	Connections             contracts.ConnectionSettingsService
	CheckForUpdates         func()
	CapturePerformance      func(context.Context) (string, error)
	PerformanceLogDirectory string
	// OnCloseStart runs once before any UI or backend cleanup can block.
	OnCloseStart func()
}

func New(service contracts.Service) (*App, error) { return NewWithOptions(service, Options{}) }

func NewWithOptions(service contracts.Service, options Options) (*App, error) {
	ctx, cancel := context.WithCancel(context.Background())
	ctx = externalFilesContext(ctx)
	bootstrap := options.BootstrapContext
	if bootstrap == nil {
		bootstrap = ctx
	}
	snapshot, err := service.Bootstrap(bootstrap)
	if err != nil {
		cancel()
		return nil, err
	}
	snapshot.Settings.General.Language = i18n.Normalize(snapshot.Settings.General.Language)
	// The reference defaults an unset busy send to a steer.
	if snapshot.Settings.General.ActiveTurnSendBehavior == "" {
		snapshot.Settings.General.ActiveTurnSendBehavior = "steer"
	}
	a := &App{service: service, ctx: ctx, cancel: cancel, state: snapshot, jobs: make(chan appJob, 128), panelOpened: [3]uint64{1, 2, 3}, closeDone: make(chan struct{}),
		sessionInfoChanged: ui.NewSignal(uint64(0)),
		sidebar:            true, route: "chat", section: "General", checkout: "Current checkout",
		drafts: make(map[string]string), expanded: make(map[string]bool), history: []string{"chat"}}
	if snapshot.Runtime == nil {
		a.reasoning = "High"
	}
	a.connections = options.Connections
	if err := a.guide.load(options.GuideMarkerPath); err != nil {
		applog.Printf(applog.Desktop, "", "read App guide preference: %v", err)
	}
	a.notifications = newDesktopNotifications(snapshot)
	a.checkForUpdates = options.CheckForUpdates
	a.capturePerformance = options.CapturePerformance
	a.performanceLogDirectory = options.PerformanceLogDirectory
	a.issuePairingInvitation = options.IssuePairingInvitation
	a.localSharing = options.LocalSharing
	a.onCloseStart = options.OnCloseStart
	a.keepServiceOpen = options.KeepServiceOpen
	a.switchDevice = options.SwitchDevice
	if a.connections != nil {
		info, infoErr := a.connections.ConnectionInfo(ctx)
		if infoErr != nil {
			cancel()
			return nil, infoErr
		}
		a.runtimeUI.connection = info
		a.runtimeUI.remoteURL = info.URL
	}
	a.now = options.Now
	if a.now == nil {
		a.now = time.Now
	}
	a.authoritativeSettings = copySettings(snapshot.Settings)
	a.sidebarWidth = float32(snapshot.Settings.SidebarWidth)
	a.filesWidth = float32(snapshot.Settings.FilesWidth)
	a.rightWidth = float32(snapshot.Settings.RightPaneWidth)
	a.terminalHeight = float32(snapshot.Settings.TerminalHeight)
	if len(snapshot.Projects) > 0 {
		a.projectID = snapshot.Projects[0].ID
		a.branch = snapshot.Projects[0].Branch
	}
	if len(snapshot.Devices) > 0 {
		a.deviceID = snapshot.Devices[0].ID
	}
	a.messageDrafts = options.MessageDrafts
	if a.localMessageDraft("") {
		a.draft = a.messageDrafts.get("")
	}
	a.restoreModelSelection()
	a.workspace = workbench.New(nil, service)
	a.bottom = workbench.New(nil, service)
	a.bottom.Update(snapshot)
	a.bottom.Dispatch = a.dispatchWithResult
	a.bottom.OnCloseSurface = func() { a.setTerminal(false) }
	a.workspace.Dispatch = a.dispatchWithResult
	a.workspace.Update(snapshot)
	a.workspace.ProjectID = a.projectID
	a.workspace.OnOpenSurface = func() { a.setPanel(1, true) }
	a.workspace.OnCloseSurface = func() { a.setPanel(1, false) }
	a.workspace.OnOpenSession = a.selectSession
	a.workspace.OnSessionVisible = func(string) { a.refreshSessionSubscription() }
	a.workspace.OnSessionHidden = func(string) { a.refreshSessionSubscription() }
	a.workspace.RenderSession = a.sideTranscript
	a.workspace.RenderGoal = a.goalEditorView
	a.workspace.RenderWorkflow = a.workflowRunView
	a.workspace.RenderWorkflowArtifact = a.workflowArtifactView
	a.workspace.RenderWorkflowRuns = a.workflowRunDirectoryView
	a.workspace.RenderBackgroundTasks = a.backgroundTaskDirectoryView
	a.workspace.RenderSessionAgents = a.sessionAgentDirectoryView
	a.workspace.RenderTeam = a.teamWorkspaceView
	a.workspace.RenderBackgroundTask = a.backgroundTaskDetailView
	a.workspace.OnCloseSession = a.dismissSideComposer
	a.workspace.OnNewSideChat = a.newSideChat
	a.workspace.CanNewSideChat = a.canNewSideChat
	a.workspace.OnToggleExpand = a.toggleWorkspaceExpanded
	a.workspace.OnAnnotation = a.attachAnnotation
	a.configureWorkspaceLinks()
	a.refreshBackground()
	return a, nil
}

func (a *App) Attach(win *mygo.Window) error {
	if err := setApplicationIcon(win); err != nil {
		return fmt.Errorf("set application icon: %w", err)
	}
	a.AttachDeviceView(win)
	return nil
}

// AttachDeviceView attaches a new device projection to an existing window.
func (a *App) AttachDeviceView(win *mygo.Window) {
	a.win = win
	a.captionButtons = HideNativeWindowButtons
	a.systemDark = mygo.Theme.IsDark()
	a.refreshBackground()
	offTheme := mygo.Theme.OnUpdated(func() {
		win.Update(func() {
			if !a.closed {
				a.systemDark = mygo.Theme.IsDark()
				a.refreshBackground()
			}
		})
	})
	a.detachWindow = append(a.detachWindow, offTheme)
	if a.captionState == nil {
		a.captionState = ui.NewSignal(captionWindowState{})
	}
	updateCaptionState := func() {
		a.captionState.Set(captionWindowState{maximized: win.IsMaximized(), fullscreen: win.IsFullScreen()})
	}
	updateCaptionState()
	a.detachWindow = append(a.detachWindow,
		win.OnMaximize(updateCaptionState), win.OnUnmaximize(updateCaptionState),
		win.OnEnterFullScreen(updateCaptionState), win.OnLeaveFullScreen(updateCaptionState))

	_ = a.workspace.Close()
	a.workspace = workbench.New(win, a.service)
	_ = a.bottom.Close()
	a.bottom = workbench.New(win, a.service)
	a.bottom.Update(a.state)
	a.bottom.Dispatch = a.dispatchWithResult
	a.bottom.OnCloseSurface = func() { a.setTerminal(false) }
	a.workspace.Dispatch = a.dispatchWithResult
	a.workspace.Update(a.state)
	a.workspace.ProjectID = a.projectID
	a.workspace.OnOpenSurface = func() { a.setPanel(1, true) }
	a.workspace.OnCloseSurface = func() { a.setPanel(1, false) }
	a.workspace.OnOpenSession = a.selectSession
	a.workspace.OnSessionVisible = func(string) { a.refreshSessionSubscription() }
	a.workspace.OnSessionHidden = func(string) { a.refreshSessionSubscription() }
	a.workspace.RenderSession = a.sideTranscript
	a.workspace.RenderGoal = a.goalEditorView
	a.workspace.RenderWorkflow = a.workflowRunView
	a.workspace.RenderWorkflowArtifact = a.workflowArtifactView
	a.workspace.RenderWorkflowRuns = a.workflowRunDirectoryView
	a.workspace.RenderBackgroundTasks = a.backgroundTaskDirectoryView
	a.workspace.RenderSessionAgents = a.sessionAgentDirectoryView
	a.workspace.RenderTeam = a.teamWorkspaceView
	a.workspace.RenderBackgroundTask = a.backgroundTaskDetailView
	a.workspace.OnCloseSession = a.dismissSideComposer
	a.workspace.OnNewSideChat = a.newSideChat
	a.workspace.CanNewSideChat = a.canNewSideChat
	a.syncNativeAppearance()
	a.syncNativeLanguage()
	a.workspace.OnToggleExpand = a.toggleWorkspaceExpanded
	a.workspace.OnAnnotation = a.attachAnnotation
	a.configureWorkspaceLinks()
	a.refreshSessionSubscription()
	a.notifications.Start(a.ctx, nativeNotificationSink{activate: func(sessionID string) {
		win.Update(func() { a.activateDesktopNotification(sessionID) })
	}})
	a.syncMenuBar()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
				mygo.RunOnMain(func() {
					if !a.closed {
						a.refreshMenuBarDay()
					}
				})
			}
		}
	}()
	go func() {
		for {
			select {
			case <-a.ctx.Done():
				return
			case job := <-a.jobs:
				err := a.executeCommand(job.Command)
				snapshot, snapshotErr := a.service.Snapshot(a.ctx, job.scope...)
				win.Update(func() {
					if a.closed {
						return
					}
					a.finishDispatchedCommand(job, err)
					if !a.sessionGenerationCurrent(job.generation, job.scope) {
						return
					}
					if snapshotErr == nil {
						a.apply(snapshot)
						a.creationCommandApplied(job.Command, err)
					}
					a.branchSnapshotFailed(job.Command, snapshotErr)
				})
			}
		}
	}()
	a.detachWindow = append(a.detachWindow, win.OnClosed(a.startClose))
	a.prefetchMedia(snapshotMediaRefs(a.state))
}

func (a *App) Close() {
	a.startClose()
	// main joins after MyGo's event loop stops, before leaving the process.
	<-a.closeDone
}

// RetireDeviceView releases a projection without announcing application exit.
func (a *App) RetireDeviceView() <-chan struct{} {
	a.onCloseStart = nil
	a.startClose()
	return a.closeDone
}

func (a *App) ReloadDeviceConnections() {
	if a.connections == nil {
		return
	}
	if info, err := a.connections.ConnectionInfo(a.ctx); err == nil {
		a.runtimeUI.connection, a.runtimeUI.remoteURL = info, info.URL
	}
}

func (a *App) startClose() {
	a.closeOnce.Do(func() {
		if a.onCloseStart != nil {
			a.onCloseStart()
		}
		savePane := !a.paneSaveAt.IsZero()
		if a.cancelPaneSave != nil {
			a.cancelPaneSave()
			a.cancelPaneSave = nil
		}
		if savePane {
			// A drag changed a width and the debounce has not run yet: the
			// window is closing, so write it now, before the worker stops.
			// A remote host that does not answer must not hold the window
			// open, so the write has its own short deadline.
			a.paneSaveAt = time.Time{}
			a.applyPaneWidths()
		}
		settings := a.state.Settings
		instructions := a.agentsDraft
		saveInstructions := a.agentsSaving || a.agentsDraft != a.agentsSaved
		instructionsDone := a.agentsSaveDone
		autosaves := append(a.workspace.PendingAutosaves(), a.bottom.PendingAutosaves()...)
		performanceDone := a.performanceDone
		a.saveMessageDraft(a.sessionID, a.draft)
		drafts := a.messageDrafts
		a.closed = true
		a.stopImageGIF()
		for _, off := range a.detachWindow {
			off()
		}
		a.detachWindow = nil
		a.closeMenuBar()
		if a.sessionSubscriptionCancel != nil {
			a.sessionSubscriptionCancel()
			a.sessionSubscriptionCancel = nil
		}
		a.cancel()
		a.notifications.Close()
		a.releaseUnrequestedSessionProjections(nil)
		_ = a.workspace.Close()
		_ = a.bottom.Close()
		go func() {
			defer close(a.closeDone)
			if drafts != nil {
				if err := drafts.flush(); err != nil {
					applog.Printf(applog.Desktop, "", "save desktop drafts before shutdown: %v", err)
				}
			}
			if performanceDone != nil {
				<-performanceDone
			}
			if len(autosaves) > 0 {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 2*time.Second)
				for _, command := range autosaves {
					if err := a.service.Execute(ctx, command); err != nil {
						applog.Printf(applog.Desktop, "", "save file before shutdown: %v", err)
					}
				}
				cancel()
			}
			if saveInstructions {
				if service, ok := a.service.(contracts.GlobalInstructionsService); ok {
					ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), time.Second)
					ready := true
					if instructionsDone != nil {
						select {
						case <-instructionsDone:
						case <-ctx.Done():
							ready = false
						}
					}
					if ready {
						if err := service.WriteGlobalInstructions(ctx, instructions); err != nil {
							applog.Printf(applog.Desktop, "", "save global instructions before shutdown: %v", err)
						}
					} else {
						applog.Printf(applog.Desktop, "", "save global instructions before shutdown: %v", ctx.Err())
					}
					cancel()
				}
			}
			if savePane {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), time.Second)
				_ = a.service.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &settings})
				cancel()
			}
			if !a.keepServiceOpen {
				_ = a.service.Close()
			}
		}()
	})
}

type transcriptStreamText struct {
	messageID string
	blocks    [2]streamtext.Buffer
}

func (a *App) apply(s contracts.Snapshot) {
	a.applyProjection(s, true)
}

func (a *App) applyProjection(s contracts.Snapshot, metricsAuthoritative bool) {
	defer a.refreshSidebarRows()
	selectedID := a.sessionID
	selectedExists := selectedID != "" && a.hasSession(selectedID)
	refScope := a.footerGit.Scope
	previousRefs := a.state.RepoRefs[refScope.Key()]
	applySnapshot := s.Revision > a.state.Revision || s.Revision == a.state.Revision && a.snapshotAddsDetails(s)
	if applySnapshot {
		a.authoritativeSettings = copySettings(s.Settings)
		if a.settingsPending > 0 && a.desiredSettings != nil {
			s.Settings = *a.desiredSettings
		}
		languageChanged := a.state.Settings.General.Language != s.Settings.General.Language
		appearanceChanged := a.state.Settings.Appearance != s.Settings.Appearance
		a.projectFooterAccountSwitches(&s)
		a.notifications.Observe(s, a.notificationWindowFocused())
		filesChanged := !slices.Equal(a.state.Files, s.Files)
		automationsChanged := a.automationUI.pageRevision != nil &&
			(!slices.Equal(a.state.Automations, s.Automations) || !slices.Equal(a.state.AutomationRuns, s.AutomationRuns))
		if metricsAuthoritative {
			a.adoptSnapshotConversationMetrics(&s)
		}
		skillList := a.capabilityUI.skillListUpdates
		skillsChanged := skillList != nil && (!reflect.DeepEqual(a.state.UserResources.Skills, s.UserResources.Skills) ||
			!reflect.DeepEqual(a.state.UserResources.GlobalSkills, s.UserResources.GlobalSkills) ||
			!reflect.DeepEqual(a.state.Plugins, s.Plugins))
		catalogChanged := a.state.ModelCatalog.State != s.ModelCatalog.State
		pluginsChanged := a.capabilityUI.plugins.catalogRevision != nil && !reflect.DeepEqual(a.state.Plugins, s.Plugins)
		providersChanged := a.modelsUI.providerRevision != nil && !reflect.DeepEqual(a.state.CustomProviders, s.CustomProviders)
		teamUpdates := a.teamUI.revision
		teamsChanged := teamUpdates != nil && !reflect.DeepEqual(a.state.TeamRuns, s.TeamRuns)
		loginUpdates := a.integrationUI.loginRevision
		loginChanged := loginUpdates != nil && !reflect.DeepEqual(a.state.Integrations.Login, s.Integrations.Login)
		integrationChanged := a.integrationUI.pageRevision != nil &&
			(!reflect.DeepEqual(a.state.Integrations, s.Integrations) || !reflect.DeepEqual(a.state.Devices, s.Devices) ||
				!reflect.DeepEqual(a.state.Providers, s.Providers) || a.state.User.SignedIn != s.User.SignedIn)
		cloudChanged := a.cloudPageRevision != nil && (a.state.User.SignedIn != s.User.SignedIn ||
			!reflect.DeepEqual(a.state.Integrations.Cloud, s.Integrations.Cloud))
		a.state = s
		if pluginsChanged {
			plugins := &a.capabilityUI.plugins
			if plugins.detailsID != "" && !slices.ContainsFunc(s.Plugins.Catalog, func(item contracts.PluginCatalogItem) bool {
				return item.ID == plugins.detailsID
			}) {
				plugins.showDetails("")
			}
			plugins.refreshCatalog()
		}
		if integrationChanged {
			a.integrationUI.refreshPage()
		}
		if providersChanged {
			a.reconcileProviderSelection()
			a.modelsUI.refreshProviders()
		}
		if cloudChanged {
			a.refreshCloudPage()
		}
		a.syncComposerSendPreference()
		if automationsChanged {
			a.automationUI.refreshPage()
		}
		if loginChanged {
			loginUpdates.Set(loginUpdates.Peek() + 1)
		}
		if teamsChanged {
			teamUpdates.Set(teamUpdates.Peek() + 1)
		}
		if catalogChanged && a.modelsUI.metadataRevision != nil {
			a.modelsUI.refreshMetadata()
		}
		if skillsChanged {
			skillList.Set(skillList.Peek() + 1)
		}
		a.refreshUsageView()
		if a.themeLibraryEntries != nil {
			a.themeLibraryEntries.Set(s.ThemeLibrary)
		}
		if a.themeImportPreview != nil {
			a.themeImportPreview.Set(s.ThemeImport)
		}
		a.applySkillImportPreview(s.SkillImportPreview)
		a.syncMenuBar()
		a.sessionInfoProjection = sessionInfoProjection{}
		if filesChanged {
			a.linkFiles = nil
		}
		a.clearSessionDetailsLoading(s)
		a.refreshVisibleAppUsage()
		a.restoreModelSelection()
		a.syncModelFetchDialog()
		a.syncPluginSourceOperation()
		mediaRefs := append(snapshotMediaRefs(s), attachmentMediaRefs(a.attachments)...)
		a.reconcileMediaRefs(mediaRefs)
		a.prefetchMedia(mediaRefs)
		a.workspace.Update(s)
		a.bottom.Update(s)
		if a.sessionID == "" && a.projectID != "" {
			if _, found := a.footerGitProject(); !found {
				a.clearComposerProject()
			}
		}
		if languageChanged {
			a.syncNativeLanguage()
		}
		if appearanceChanged {
			a.syncNativeAppearance()
			a.refreshBackground()
		}
	}
	if a.pendingNew && a.pendingNewEpoch == a.draftEpoch {
		for _, run := range a.state.Runs {
			if run.RequestID != "" && run.RequestID == a.pendingNewRequestID && !a.pendingNewRuns[run.ID] {
				a.settleCreatedSession(run.SessionID)
				break
			}
		}
	}
	// Reconcile against accepted state, including an unchanged frame that finds
	// an already dangling selection. Ignored snapshots cannot remove a row.
	if a.sessionID != "" && !a.hasSession(a.sessionID) {
		removed := a.sessionID
		a.setSelectedSession("", false)
		delete(a.sessionStates, removed)
		delete(a.drafts, removed)
		delete(a.pendingSends, removed)
	}
	a.reconcileBranchCreation()
	a.selectCreatedProject()
	a.reconcileLocalSends()
	if applySnapshot {
		a.publishTranscriptUpdates()
		a.publishConversationMetrics()
		a.refreshSessionInfo()
		if selectedID != "" && selectedID == a.sessionID && selectedExists != a.hasSession(selectedID) {
			a.refreshPanelLayout()
		}
	}
	a.refreshSessionSubscription()
	if applySnapshot {
		if a.footerGit.refRevision != nil {
			_, refs, _ := a.syncComposerFooterGit()
			if a.footerGit.Scope != refScope || refs.Generation != previousRefs.Generation || refs.State != previousRefs.State {
				a.footerGit.refreshRefView()
			}
		}
		a.pruneSessionUIState()
		// A failure the user can already see has nothing left to announce.
		a.acknowledgeVisibleFailures()
		if a.cloudPage.active {
			a.syncCloudSettingsPage()
		}
	}
}

// applyEventState folds one subscription frame into the projected desktop state
// and reports whether it did. This is the single applier for both shapes a host
// can send: a whole snapshot, for the kinds that have no typed form yet and for
// a deliberate resynchronization, and a typed patch, which is merged into an
// in-memory copy of the held snapshot. Both end in the same apply, so the render
// pipeline has one entry.
//
// Nothing here serializes the snapshot: desktop and core are the same process,
// so a patch arrives as Go values. The only decode is the per-domain Value
// bytes landing in their typed field, which is what the patch contract allows.
// The streaming tail in applyEvent stays outside on purpose: it appends the text
// of one block of one message and must not re-apply a whole domain.
func (a *App) applyEventState(event contracts.Event) bool {
	// The fold itself lives in contracts: the remote client folds the same frame
	// the same way, and a partial snapshot must never mean "clear" in one client
	// and "keep" in the other.
	current := a.state
	if a.settingsPending > 0 && a.desiredSettings != nil {
		current.Settings = a.authoritativeSettings
	}
	next, changed, err := contracts.FoldEvent(current, event)
	if err != nil {
		// The frame names a domain this build cannot merge, so the two sides
		// disagree about the schema. Reporting beats projecting a wrong state.
		a.setError(err.Error())
		return false
	}
	if !changed {
		return false
	}
	if event.Snapshot != nil {
		a.streamText = nil
		a.apply(next)
		return true
	}
	if slices.ContainsFunc(event.Patch.Domains, func(domain contracts.DomainPatch) bool {
		return domain.Domain == contracts.DomainMessages
	}) {
		// Patched message bodies are authoritative. Dropping the pending
		// stream offsets stops a later delta from appending text twice.
		a.streamText = nil
	}
	a.applyProjection(next, false)
	return true
}

func (a *App) applyEvent(event contracts.Event) {
	restored := event.Kind == "connection.connected" && a.remoteConnectionStatusVisible()
	a.notifications.ObserveEvent(event, a.state.Settings, a.notificationWindowFocused())
	if event.Kind == "connection.disconnected" || event.Kind == "connection.connected" {
		a.refreshConnectionView()
	}
	if restored {
		a.notification(toastSuccess, "Remote connection restored")
	}
	if event.Kind == "message.delta" && !a.sessionScopeContains(event.SessionID) {
		return
	}
	if event.Message != nil && !a.sessionScopeContains(event.SessionID) {
		event.Message = nil
	}
	if event.Kind == "session.naming.failed" {
		a.notification(toastError, event.Text)
	}
	if event.Kind == "privacy.warning" {
		a.notification(toastWarning, event.Text)
	}
	if event.Kind == "model.request.recorded" || event.Kind == "run.finished" {
		if a.menuBar.Tray != nil {
			a.refreshMenuBarUsage()
		}
	}
	// applyEventState owns every authoritative frame. Only a frame it did not
	// consume reaches the streaming tail below, which appends the text of one
	// block of one message instead of re-applying a domain.
	if !a.applyEventState(event) && event.Revision > a.state.Revision && (event.Message != nil || event.Kind == "message.delta") {
		a.sessionDetailsLoaded(event.SessionID)
		// Streaming updates copy only the affected message, never serialize or
		// clone the entire conversation history between the Go core and UI.
		s := a.state
		s.Messages = maps.Clone(s.Messages)
		before := s.Messages[event.SessionID]
		messages := slices.Clone(before)
		if event.Message != nil {
			delete(a.streamText, event.SessionID)
			message := *event.Message
			message = message.Clone()
			index := slices.IndexFunc(messages, func(m contracts.Message) bool { return m.ID == message.ID })
			if index < 0 {
				messages = append(messages, message)
			} else {
				messages[index] = message
			}
		} else {
			for i := range messages {
				if messages[i].ID != event.MessageID {
					continue
				}
				// Text is the only changed field; nested payloads stay immutable.
				messages[i].Blocks = slices.Clone(messages[i].Blocks)
				index := slices.IndexFunc(messages[i].Blocks, func(b contracts.Block) bool { return b.Kind == event.BlockKind })
				if index < 0 {
					messages[i].Blocks = append(messages[i].Blocks, contracts.Block{ID: event.MessageID + "-" + event.BlockKind, Kind: event.BlockKind})
					index = len(messages[i].Blocks) - 1
				}
				if a.streamText == nil {
					a.streamText = make(map[string]*transcriptStreamText)
				}
				stream := a.streamText[event.SessionID]
				if stream == nil || stream.messageID != event.MessageID {
					stream = &transcriptStreamText{messageID: event.MessageID}
					a.streamText[event.SessionID] = stream
				}
				part := 0
				if event.BlockKind == "reasoning" {
					part = 1
				}
				messages[i].Blocks[index].Text = stream.blocks[part].Append(messages[i].Blocks[index].Text, event.Text)
				if i == len(messages)-1 {
					if a.transcriptCache.session == event.SessionID {
						a.transcriptCache.updateTail(event.Revision, before, messages)
					}
					if cache := a.sideTranscripts[event.SessionID]; cache != nil {
						cache.updateTail(event.Revision, before, messages)
					}
				}
			}
		}
		s.Messages[event.SessionID] = messages
		s.Revision = event.Revision
		a.state = s
		a.publishTranscriptUpdates()
		a.sessionInfoProjection = sessionInfoProjection{}
		if event.Kind != "message.delta" {
			a.refreshVisibleAppUsage()
			a.refreshSessionInfo()
		}
		if event.Kind == "message.delta" {
			a.workspace.UpdateTranscript(s)
			a.bottom.UpdateTranscript(s)
		} else {
			a.workspace.Update(s)
			a.bottom.Update(s)
		}
	}
	if event.Kind == "run.finished" {
		a.refreshSettledConversationMetrics(event)
	}
	a.observePromptPrediction(event)
	a.reconcileLocalSends()
	if event.Kind == "workflow.changed" {
		if run, ok := a.workflowRun(event.RunID); ok && run.PreviousRunID != "" && run.StartedAt.Equal(run.UpdatedAt) {
			a.workspace.FollowWorkflow(run.PreviousRunID, run.ID, run.Name)
		}
	}
	if !a.pendingNew || event.RequestID == "" || event.RequestID != a.pendingNewRequestID || a.pendingNewEpoch != a.draftEpoch || a.pendingNewRuns[event.RunID] || event.Kind != "run.started" && event.Kind != "request.created" && event.Kind != "queue.changed" {
		return
	}
	if event.Snapshot != nil || a.hasSession(event.SessionID) {
		a.settleCreatedSession(event.SessionID)
	}
}

func (a *App) settleCreatedSession(id string) {
	// Durable run/request identity survives the backend's snapshot coalescing.
	// An older ACK may settle its request, but cannot resurrect a removed row.
	for _, session := range a.state.Sessions {
		if session.ID == id {
			if session.SideChat || session.ParentSessionID != "" {
				return
			}
			a.pendingNew = false
			a.pendingNewRequestID = ""
			a.launchingNewSession = false
			if a.sessionID == "" && a.route == "chat" {
				a.focusComposer = a.focusComposer || a.composer.focused
				a.selectSession(session.ID)
			}
			return
		}
	}
	a.pendingNew = false
	a.pendingNewRequestID = ""
	a.launchingNewSession = false
}

func (a *App) creationCommandApplied(command contracts.Command, err error) {
	a.branchCommandApplied(command, err)
	a.localSendSnapshotApplied(command, err)
	if err == nil && a.pendingNew && command.Kind == "message.send" && command.Send != nil && command.Send.SessionID == "" && command.Send.RequestID == a.pendingNewRequestID {
		// A concurrent deletion can remove both the created row and its run
		// before this complete snapshot. A finished command must still settle.
		a.pendingNew = false
		a.pendingNewRequestID = ""
		a.launchingNewSession = false
	}
}

func copySettings(settings contracts.Settings) contracts.Settings {
	return *contracts.Command{Settings: &settings}.Clone().Settings
}
func (a *App) dispatch(cmd contracts.Command) {
	a.dispatchWithResult(cmd, nil)
}

func (a *App) dispatchWithResult(cmd contracts.Command, finished func(error) bool) {
	cmd = cmd.Clone()
	if a.closed {
		return
	}
	scope, generation := a.captureSessionScope()
	job := appJob{Command: cmd, sessionScopeCapture: sessionScopeCapture{scope: scope, generation: generation}, finished: finished}
	if a.win == nil {
		err := a.executeCommand(cmd)
		a.finishDispatchedCommand(job, err)
		if s, snapshotErr := a.service.Snapshot(a.ctx, scope...); snapshotErr == nil && a.sessionGenerationCurrent(generation, scope) {
			a.apply(s)
			a.creationCommandApplied(cmd, err)
		} else if snapshotErr != nil && a.sessionGenerationCurrent(generation, scope) {
			a.branchSnapshotFailed(cmd, snapshotErr)
		}
		return
	}
	select {
	case a.jobs <- job:
	default:
		a.finishDispatchedCommand(job, fmt.Errorf("an operation is still pending; please try again"))
	}
}

func (a *App) finishDispatchedCommand(job appJob, err error) {
	if job.finished == nil || !job.finished(err) {
		a.commandFinished(job.Command, err)
	}
}
func (a *App) saveSettings() {
	a.saveSettingsWithID("")
}

// paneWidthSaveDelay is how long a divider drag rests before the width it
// left reaches the settings store. A drag changes the width on every frame
// of the pointer's travel, and each save writes the whole settings state.
const paneWidthSaveDelay = 400 * time.Millisecond

// schedulePaneSave remembers that a pane width changed. The width reaches
// the store once the drag rests, not on every frame of it.
func (a *App) schedulePaneSave(pane paneDirty) {
	c := ui.Current()
	a.paneDirty |= pane
	a.paneSaveAt = c.Now().Add(paneWidthSaveDelay)
	if a.cancelPaneSave != nil {
		a.cancelPaneSave()
	}
	a.cancelPaneSave = c.After(paneWidthSaveDelay, func() {
		a.cancelPaneSave = nil
		a.paneSaveAt = time.Time{}
		a.applyPaneWidths()
		a.saveSettings()
	})
}

// shownSidebarWidth is the sidebar's width as this frame lays it out: the
// width the app keeps, plus the bounce a divider at its limit is playing.
// The columns beside the sidebar size from the same number, so the seam and
// the panes around it move together.
func (a *App) shownSidebarWidth() float32 {
	if a.fit.Sidebar {
		return a.visibleSidebarWidth
	}
	return 0
}

// paneDirty records the dividers the user dragged since the last save.
type paneDirty uint8

const (
	paneSidebar paneDirty = 1 << iota
	paneFiles
	paneRight
	paneTerminal
)

// applyPaneWidths puts the dragged widths into the settings it saves: a
// snapshot that arrives between the drag and its save carries the width the
// store still holds. Only panes the user dragged are written, so a width
// another surface changed is not overwritten with the value this window read
// when it opened.
func (a *App) applyPaneWidths() {
	if a.paneDirty&paneSidebar != 0 {
		a.state.Settings.SidebarWidth = float64(a.sidebarWidth)
	}
	if a.paneDirty&paneFiles != 0 {
		a.state.Settings.FilesWidth = float64(a.filesWidth)
	}
	if a.paneDirty&paneRight != 0 {
		a.state.Settings.RightPaneWidth = float64(a.rightWidth)
	}
	if a.paneDirty&paneTerminal != 0 {
		a.state.Settings.TerminalHeight = float64(a.terminalHeight)
	}
	a.paneDirty = 0
}

func (a *App) saveSettingsWithID(requestID string) {
	a.syncComposerSendPreference()
	s := a.state.Settings
	s.Shortcuts = append([]contracts.Shortcut(nil), s.Shortcuts...)
	a.desiredSettings = &s
	a.settingsPending++
	a.syncNativeAppearance()
	a.syncNativeLanguage()
	a.dispatch(contracts.Command{Kind: "settings.update", ID: requestID, Settings: &s})
	a.refreshBackground()
}
func (a *App) routeSignal() *ui.Signal[string] {
	if a.routeView == nil {
		a.routeView = ui.NewSignal(a.route)
	}
	return a.routeView
}

func (a *App) publishRoute() {
	if a.routeView != nil {
		a.routeView.Set(a.route)
	}
}

func (a *App) OpenRoute(route string) {
	defer a.publishRoute()
	if a.route == "settings" && route != "settings" && !strings.HasPrefix(route, "settings/") {
		a.fileSubagentsUI.loaded = false
	}
	if route != "settings" && !strings.HasPrefix(route, "settings/") {
		if a.route == "settings" && a.section == "Model settings" && (a.modelsUI.inlineDirty || a.modelsUI.inlineSaving) {
			a.modelsUI.nextRoute = route
			a.modelsUI.inlineSaveRequested = true
			if !a.modelsUI.inlineSaving {
				a.saveInlineProvider()
			}
			return
		}
		a.capabilityUI.plugins.closeConfig()
	}
	// A session pick or annotation may leave settings before the next View.
	// Retire that visit before replacing the old route with Cloud again.
	if a.cloudPage.active && !a.cloudSettingsVisible() {
		a.syncCloudSettingsPage()
	}
	defer a.syncCloudSettingsPage()
	a.refreshBackground()
	if route != "settings" && !strings.HasPrefix(route, "settings/") {
		if a.route == "settings" {
			a.flushSettingsEdits()
		}
		a.clearShortcutRecording()
		if a.chatWorkspacePending {
			a.syncChatWorkspace()
		}
	}
	if route == "settings" || strings.HasPrefix(route, "settings/") {
		a.workspace.HideBrowserControls()
	}
	switch route {
	case "automations", "teams":
		a.workspace.HideBrowserControls()
		a.route = route
		return
	case "browser", "changes", "history", "files":
		a.route = "chat"
		a.setPanel(1, true)
		a.workspace.OpenSurface(route)
		return
	case "terminal":
		a.route = "chat"
		if !a.terminal {
			a.toggleTerminal()
		}
		return
	}
	if strings.HasPrefix(route, "settings/") {
		a.route = "settings"
		a.selectSettingsSection(strings.TrimPrefix(route, "settings/"))
		return
	}
	if route == "settings" {
		a.route = "settings"
		return
	}
	if strings.HasPrefix(route, "chat/") {
		a.selectSession(strings.TrimPrefix(route, "chat/"))
		return
	}
	a.route = "chat"
	a.selectSession("")
}
func (a *App) navigate(route string) {
	a.history = a.history[:a.historyIndex+1]
	a.history = append(a.history, route)
	a.historyIndex = len(a.history) - 1
	a.OpenRoute(route)
}
func (a *App) back(delta int) {
	i := a.historyIndex + delta
	if i >= 0 && i < len(a.history) {
		a.historyIndex = i
		a.OpenRoute(a.history[i])
	}
}
func (a *App) selectSession(id string) {
	defer a.publishRoute()
	defer a.refreshSidebarRows()
	for _, session := range a.state.Sessions {
		if session.ID == id {
			a.revealSidebarSession(session)
			break
		}
	}
	a.setSelectedSession(id, false)
	a.route = "chat"
	a.markSessionRead(id)
}

// Background reconciliation changes the chat selection without navigating.
// A visible PR surface stays in its workspace until explicit chat navigation.
func (a *App) setSelectedSession(id string, preserveWorkspace bool) {
	if id != "" && !a.hasSession(id) {
		id = ""
	}
	if id == a.sessionID {
		if !preserveWorkspace && a.chatWorkspacePending {
			a.syncChatWorkspace()
		}
		return
	}
	if a.rewrite != nil && a.rewrite.side == nil {
		a.cancelRewrite()
	}
	if a.sessionID == "" || a.hasSession(a.sessionID) {
		a.storeSessionView()
	}
	if a.sessionID == "" && id != "" {
		a.rememberCanvasTarget()
	} else if id == "" {
		a.restoreCanvasTarget()
	}
	a.workspace.ResetAnnotations()
	a.sessionID = id
	a.findVisibility().Set(false)
	a.conversationQuery, a.findIndex = "", -1
	a.setModelMenu(false)
	a.setEffortMenu(false)
	a.modelProvider, a.modelQuery = "", ""
	a.projectMenuSignal().Set(false)
	a.deviceMenuSignal().Set(false)
	a.branchMenu = false
	for _, s := range a.state.Sessions {
		if s.ID == id {
			a.revealSidebarSession(s)
			a.invalidateCanvasCloudTarget(s)
			a.projectID = s.ProjectID
			a.deviceID = s.DeviceID
			a.modelID = s.ModelID
			a.reasoning = "High"
			if a.state.Runtime != nil {
				a.reasoning = ""
			}
			a.branch = s.Branch
			if s.ReasoningLevel != "" {
				a.reasoning = s.ReasoningLevel
			}
			if s.WorktreeID != "" {
				a.checkout = "New worktree"
			} else {
				a.checkout = "Current checkout"
			}
			// Opening the conversation shows the failure itself, so the row and
			// its project stop marking it as unseen.
			a.acknowledgeSessionFailure(s)
			if s.Unread {
				unread := false
				a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: id, Unread: &unread}})
			}
			break
		}
	}
	if id == "" {
		a.reconcileComposerCloudDevice()
	}
	a.restoreModelSelection()
	a.normalizeReasoning()
	if a.bottom != nil {
		a.bottom.ProjectID = a.projectID
	}
	a.bottom.SwitchSession(id)
	if preserveWorkspace {
		a.chatWorkspacePending = true
	} else {
		a.syncChatWorkspace()
	}
	a.restoreSessionView(id)
	a.refreshPanelLayout()
	a.refreshSessionInfo()
	a.refreshSessionSubscription()
	if a.selectedSession != nil {
		a.selectedSession.Set(id)
	}
}

func (a *App) syncChatWorkspace() {
	a.workspace.ProjectID = a.projectID
	a.workspace.SwitchSession(a.sessionID)
	a.chatWorkspacePending = false
	a.refreshSessionSubscription()
}

func (a *App) hasSession(id string) bool {
	for _, session := range a.state.Sessions {
		if session.ID == id {
			return true
		}
	}
	return false
}
func (a *App) currentSession() contracts.Session {
	for _, s := range a.state.Sessions {
		if s.ID == a.sessionID {
			return s
		}
	}
	return contracts.Session{}
}
func (a *App) projectLabel() string {
	for _, p := range a.state.Projects {
		if p.ID == a.projectID {
			return p.Name
		}
	}
	return a.t("Don't work in a project")
}
func (a *App) deviceLabel() string {
	for _, d := range a.state.Devices {
		if d.ID == a.deviceID {
			if d.Current && d.Name == "This device" {
				return a.t("This device")
			}
			return d.Name
		}
	}
	return a.t("This device")
}
func (a *App) modelLabel() string {
	if a.centralControls().invalidModelSelection() {
		return a.t("Please select a model")
	}
	if a.state.Runtime != nil {
		return a.centralControls().modelLabel()
	}
	if a.sessionID == "" && a.modelNoAgents() {
		return a.t("Configure models")
	}
	for _, m := range a.state.Models {
		if m.ID == a.modelID {
			return m.Label
		}
	}
	if a.state.ModelCatalog.State == contracts.CatalogLoading {
		return a.t("Loading models…")
	}
	if a.modelID != "" {
		return a.modelID
	}
	return "Select model"
}

func (a *App) View() {
	c := ui.Current()
	c.Root().ObserveInput(func(event ui.InputEvent) {
		a.workspace.ObserveTabPointerRelease(event)
		if event.Kind == ui.InputPointerDown || event.Kind == ui.InputKeyDown {
			a.sidebarToggleFocus = false
		}
	})
	defer func() { a.saveMessageDraft(a.sessionID, a.draft) }()
	a.syncCloudSettingsPage()
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	a.openURL = c.OpenURL
	a.configureMotion()
	if a.focusComposer {
		a.composer.requestFocus()
		a.focusComposer = false
	}
	settings := a.state.Settings.Appearance
	systemDark := ui.Untrack(c.Theme).Dark
	if a.win != nil {
		systemDark = a.systemDark
	}
	dark := strings.EqualFold(settings.Mode, "dark") || (strings.EqualFold(settings.Mode, "system") && systemDark)
	themeID := settings.ThemeID
	if themeID == "" {
		if dark {
			themeID = settings.DarkThemeID
		} else {
			themeID = settings.LightThemeID
		}
	}
	a.palette = design.Palette(themeID, dark)
	a.palette = design.ApplyAccent(a.palette, settings.Accent)
	theme := a.palette.UI()
	theme.Font = design.Font(settings.Font)
	reduced := a.reduceMotion()
	if reduced {
		c.DisableAnimations()
	}
	if settings.FontSize > 0 {
		theme.FontSize = float32(settings.FontSize)
	}
	// The application owns its palette and therefore replaces MyGo's default
	// theme.  Custom themes do not inherit the desktop text scale automatically;
	// apply it after the user's in-app base size so every design.TextSize call
	// and native widget sees the effective size for this window.
	if scale := ui.Untrack(c.Preferences).TextScale; scale > 0 && scale != 1 {
		theme.FontSize *= scale
	}
	c.SetTheme(theme)
	// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Font(theme.Font) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(theme.FontSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	c.Root().Style(style.Background(a.palette.Background), style.Font(theme.Font), style.FontSize(theme.FontSize), style.TextColor(theme.Text))
	design.ApplyReferenceTypography()
	session := a.currentSession()
	provider := ""
	if session.ID != "" {
		provider = a.selectedModel().ProviderID
	}
	a.trackFooterUsage(&a.footerUsage, session, provider, false)
	// TODO(mygo 1.0): .Background(design.Glass(a.palette, settings.Surface, c.Vibrancy())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	vibrancy := c.Vibrancy()
	c.Root().Style(style.Background(func() style.Color { return design.Glass(a.palette, settings.Surface, vibrancy.Get()) }))
	a.registerSettingsShortcuts()
	if a.panelLayoutRevision == nil {
		a.panelLayoutRevision = ui.NewSignal(uint64(0))
	}
	size, titleBar, route := c.Size(), c.TitleBar(), a.routeSignal()
	type shellLayoutKey struct {
		size          ui.Size
		titleBar      ui.TitleBar
		route         string
		revision      uint64
		systemReduced bool
	}
	ui.DynamicOn(func() shellLayoutKey {
		return shellLayoutKey{size.Get(), titleBar.Get(), route.Get(), a.panelLayoutRevision.Get(), c.Preferences().ReduceMotion}
	}, func(key shellLayoutKey) { a.panelLayoutView(key.size.Width, a.reduceMotion()) })
	a.overlays()
	a.sessionDeleteDialog()
	a.projectRemoveDialog()
	a.projectRenameDialog()
	a.sidebarMobileDialog()
	a.localSharingDialog()
	a.imageDialog()
	a.workflowSaveDialog()
	a.teamResolveDialog()
	a.toastView()
	a.rewriteDialog()
	a.optimizerSettingsDialog()
	a.appGuideDialog()
}

func (a *App) panelLayoutView(viewport float32, reduced bool) {
	showChatPanels := a.route == "chat" && a.currentSession().ID != ""
	open := [3]bool{a.sidebar, a.right && showChatPanels, a.files && showChatPanels}
	a.fit = fitPanels(viewport, a.sidebarWidth, open, a.panelOpened, a.rightExpanded)
	a.layoutPanels(viewport, open, reduced)
	if a.panelAnimating(0) || a.panelAnimating(1) || a.panelAnimating(2) {
		ui.OnCleanup(ui.Current().After(panelTweenFrame, a.refreshPanelLayout))
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		sidebar := a.panelPainted[0]
		if sidebar > 0.5 && !a.panelAnimating(0) {
			// A drag tracks the pointer directly; the edge bounce is a
			// picture, so the width the app keeps stays where the pointer
			// asked and the columns beside it move with the painted seam.
			sidebar = a.sidebarResize.paint(sidebar, reduced)
			a.panelPainted[0] = sidebar
			a.visibleSidebarWidth = sidebar
			a.frameColumns = paintPanels(viewport, a.panelPainted, a.fit)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.fit.Sidebar && sidebar > 0.5 {
			// The source width includes its right border. The divider owns
			// that one-pixel line, so only the interior belongs to the pane.
			a.sidebarContentWidth = max(0, sidebar-1)
			pane := func() { a.panelContentBox(0, func() { a.sidebarView() }) }
			if a.panelAnimating(0) {
				// While the column eases, a plain row can paint it all the
				// way to zero: the split keeps ten DIPs for its grip, which
				// would leave a sliver behind at the end of a close.
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
					// TODO(mygo 1.0): .Width(sidebar) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(sidebar), style.NoShrink(true), style.Overflow(style.Clip)).Children(pane)
					ui.Column().Style(style.Grow(1)).Children(func() { a.mainView() })
				})
			} else {
				position := ui.NewSignal(a.sidebarContentWidth)
				split := ui.Split(position, pane, a.mainView)
				split.Key("desktop-sidebar-split").Style(style.Width(style.Fill), style.Height(style.Fill))
				ui.Watch(position.Get, func(contentWidth, _ float32) {
					a.sidebarContentWidth = contentWidth
					a.visibleSidebarWidth = contentWidth + 1
					a.panelPainted[0] = a.visibleSidebarWidth
					// The mounted split has already applied the new width.
					// Its painted width can exceed the settled width during a bounce.
					fit := a.fit
					fit.SidebarLimit = a.visibleSidebarWidth
					a.frameColumns = paintPanels(viewport, a.panelPainted, fit)
					if !fit.Right && !fit.Files {
						a.chatWidth = a.frameColumns.Chat
					}
				})
				a.bindPaneDivider(split.Element, position, &a.sidebarResize, reduced, func() {
					// The split applied this frame's pointer move before it
					// built the panes. The size carries the bounce painted
					// this frame: take it back out so the width the app
					// keeps, and saves, is the one the pointer asked for.
					requested := position.Peek() + 1 - a.sidebarResize.painted
					a.sidebarWidth = a.sidebarResize.observe(requested, design.SidebarMin, design.SidebarMax, reduced)
					a.state.Settings.SidebarWidth = float64(a.sidebarWidth)
					position.Set(a.sidebarWidth - 1)
					a.schedulePaneSave(paneSidebar)
					if requested < design.SidebarMin {
						a.sidebarResize.reset()
						a.setPanel(0, false)
					}
				})
			}
		} else {
			a.sidebarResize.reset()
			a.mainView()
		}
	})
	// Persistent conversation cards belong below modal backdrops.
	a.sessionInfo()
}

func (a *App) mainView() {
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		a.mainRouteView(a.route)
	})
}

func (a *App) mainRouteView(route string) {
	c := ui.Current()
	if route == "teams" {
		a.titlebar()
		a.teamSettings()
		return
	}
	if route == "automations" {
		a.titlebar()
		a.automationsView()
		return
	}
	if route == "settings" {
		a.titlebar()
		a.settingsView()
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	viewport := ui.Untrack(c.Size().Get)
	width, height := viewport.Width, viewport.Height
	reduced := a.reduceMotion()
	columns := a.frameColumns
	if a.fit.Sidebar && !a.panelAnimating(0) {
		// The split has already applied this frame's pointer move: size
		// the columns beside it from that width, not from the one the
		// frame began with, so a drag never leaves them a frame behind.
		columns = paintPanels(width, [3]float32{a.sidebarContentWidth + 1, a.panelPainted[1], a.panelPainted[2]}, a.fit)
		a.frameColumns = columns
	}
	a.chatWidth = columns.Chat
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	band := titlebarLayoutHeight(ui.Untrack(c.TitleBar().Get))
	workspaceView := func() {
		ui.Column().Label(tr("Tools workspace")).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0)).Children(func() {
			if a.fit.Right {
				a.workspace.BodyBelow(band)
			} else {
				a.workspace.View()
			}
		})
	}
	conversation := func() {
		// TODO(mygo 1.0): .Padding(band) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Label(tr("Conversation pane")).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(band, 0, 0, 0)).Children(func() {
			if !a.terminal {
				a.terminalResize.reset()
				a.selectedChatView()
				return
			}
			terminalHeight := max(design.TerminalMin, min(a.terminalHeight, height*design.TerminalMaxFraction))
			// The chat pane above the terminal takes the rest of the
			// column, so the terminal's own limits bound it.
			topHeight := a.terminalResize.paint(height-38-terminalHeight, reduced)
			minTop := max(0, height-38-height*design.TerminalMaxFraction)
			maxTop := height - 38 - design.TerminalMin
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			position := ui.NewSignal(topHeight)
			// TODO(mygo 1.0): ui.SplitVertical takes a signal in 1.0, not a pointer: keep topHeight in a *ui.Signal and pass it
			split := ui.SplitVertical(position, a.selectedChatView, func() {
				ui.Column().Label(tr("Bottom terminal")).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { a.bottom.View() })
			}).Key("conversation-terminal-split").Style(style.Grow(1), style.Width(style.Fill))
			a.bindPaneDivider(split, position, &a.terminalResize, reduced, func() {
				topHeight := position.Peek()
				requested := topHeight - a.terminalResize.painted
				topHeight = a.terminalResize.observe(requested, minTop, maxTop, reduced)
				a.terminalHeight = max(design.TerminalMin, min(height*design.TerminalMaxFraction, height-38-topHeight))
				a.state.Settings.TerminalHeight = float64(a.terminalHeight)
				a.schedulePaneSave(paneTerminal)
			})
		})
	}
	content := func() {
		takeover := a.workspaceTakeover()
		if takeover || a.fit.Right && a.panelAnimating(1) && columns.Right > 0.5 {
			workspaceWidth := columns.Right
			if !a.rightExpanded {
				workspaceWidth = a.panelContent[1]
			}
			// During expansion both ends of the toolbar follow the visible
			// column. Keep the same control scope when it reaches full width.
			ui.Row().Key("conversation-workspace-split").Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
				chat := ui.Column().Style(style.Grow(1), style.MinWidth(0))
				// As the workspace takes over, the conversation becomes too
				// narrow to lay out its text or composer controls.
				if !takeover && columns.Chat >= design.ChatMin {
					chat.Children(conversation)
				}
				// TODO(mygo 1.0): .Width(columns.Right) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(columns.Right), style.NoShrink(true), style.Overflow(style.Clip)).Children(func() {
					// TODO(mygo 1.0): .Width(workspaceWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(workspaceWidth), style.Height(style.Fill), style.NoShrink(true), style.Overflow(style.Clip)).Children(workspaceView)
				})
			})
			return
		}
		if a.fit.Right && columns.Right > 0.5 {
			chatWidth := columns.Chat
			// The conversation pane keeps at least its own minimum, and
			// the pane beside it keeps at least the right pane's.
			maxChat := columns.Chat + columns.Right - design.RightMin
			chatWidth = a.rightResize.paint(chatWidth, reduced)
			position := ui.NewSignal(chatWidth)
			// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep chatWidth in a *ui.Signal and pass it
			split := ui.Split(position, func() {
				a.chatWidth = chatWidth
				conversation()
			}, workspaceView).Key("conversation-workspace-split").Style(style.Grow(1), style.Width(style.Fill))
			a.bindPaneDivider(split, position, &a.rightResize, reduced, func() {
				chatWidth := position.Peek()
				requested := chatWidth - a.rightResize.painted
				chatWidth = a.rightResize.observe(requested, design.ChatMin, maxChat, reduced)
				a.rightWidth = max(design.RightMin, min(columns.Chat+columns.Right-design.ChatMin, columns.Chat+columns.Right-chatWidth))
				a.state.Settings.RightPaneWidth = float64(a.rightWidth)
				position.Set(chatWidth)
				a.schedulePaneSave(paneRight)
				if requested > maxChat {
					a.rightResize.reset()
					a.setPanel(1, false)
				}
			})
		} else {
			a.rightResize.reset()
			conversation()
		}
	}
	mainContent := func() {
		files := func() { a.panelContentBox(2, func() { a.workspace.FilesDockBelow(band) }) }
		if a.fit.Files && columns.Files > 0.5 {
			available := width - columns.Sidebar
			firstWidth := available - columns.Files
			if a.panelAnimating(2) {
				ui.Row().Key("files-dock-split").Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
					ui.Column().Style(style.Grow(1)).Children(content)
					// TODO(mygo 1.0): .Width(columns.Files) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(columns.Files), style.NoShrink(true), style.Overflow(style.Clip)).Children(files)
				})
				return
			}
			// The content pane keeps what the files dock's own limits leave.
			minFirst, maxFirst := max(0, available-design.FilesMax), available-design.FilesMin
			firstWidth = a.filesResize.paint(firstWidth, reduced)
			position := ui.NewSignal(firstWidth)
			// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep firstWidth in a *ui.Signal and pass it
			split := ui.Split(position, content, func() { a.workspace.FilesDockBelow(band) }).Key("files-dock-split").Style(style.Grow(1), style.Width(style.Fill))
			a.bindPaneDivider(split, position, &a.filesResize, reduced, func() {
				firstWidth := position.Peek()
				requested := firstWidth - a.filesResize.painted
				firstWidth = a.filesResize.observe(requested, minFirst, maxFirst, reduced)
				a.filesWidth = max(design.FilesMin, min(design.FilesMax, available-firstWidth))
				a.state.Settings.FilesWidth = float64(a.filesWidth)
				position.Set(firstWidth)
				a.schedulePaneSave(paneFiles)
				if requested > maxFirst {
					a.filesResize.reset()
					a.setPanel(2, false)
				}
			})
		} else {
			a.filesResize.reset()
			content()
		}
	}
	// The content row spans the full window height and the title bar
	// overlays it: the pane surfaces reach the top edge like the source
	// right pane, while the panes keep their content clear of the band.
	ui.Column().Style(style.Grow(1), style.Width(style.Fill)).Children(mainContent)
	a.titlebarOverlay()
}

func (a *App) send(text string) bool {
	if a.pendingNew || a.composerFooterGitBusy() || a.attachmentImports[a.attachmentScope()] > 0 || a.modelID == "" || a.sessionID == "" && a.modelNoAgents() {
		return false
	}
	text = strings.TrimSpace(text)
	if text == "" && len(a.attachments) == 0 && len(a.annotations) == 0 {
		return false
	}
	a.clearPrediction(a.sessionID)
	if a.rewrite != nil && a.rewrite.side == nil {
		a.cancelRewrite()
	}
	cmd := contracts.Command{Kind: "message.send", ProjectID: a.projectID, Send: &contracts.SendRequest{SessionID: a.sessionID, Text: text, ModelID: a.modelID, ReasoningLevel: a.reasoning, DeviceID: a.deviceID, Branch: a.branch, Attachments: append([]contracts.Attachment(nil), a.attachments...)}}
	cmd.Send.Annotations = append([]contracts.Annotation(nil), a.annotations...)
	cmd.Send.RequestID = "primary:" + rand.Text()
	busy := a.currentSession().Status == contracts.Working || a.currentSession().Status == contracts.AwaitingInput
	// A steer starts its task at the next step boundary; otherwise the send
	// waits until the current answer ends (General.ActiveTurnSendBehavior).
	if busy && a.activeTurnSend() == "steer" {
		cmd.Send.Delivery = "steer"
	}
	if a.pendingSends == nil {
		a.pendingSends = make(map[string]primaryPendingSend)
	}
	a.pendingSends[a.sessionID] = primaryPendingSend{RequestID: cmd.Send.RequestID, DraftEpoch: a.draftEpoch, StartedAt: a.now().UTC(), Queued: busy}
	cmd.Send.Checkout = a.composerFooterCheckoutPlan()
	if a.sessionID == "" {
		a.pendingNew = true
		a.pendingNewRequestID = cmd.Send.RequestID
		a.pendingNewEpoch = a.draftEpoch
		a.pendingNewRuns = make(map[string]bool, len(a.state.Runs))
		for _, run := range a.state.Runs {
			a.pendingNewRuns[run.ID] = true
		}
		// The dock clock answers the send key, not the host round trip: the
		// composer starts travelling while the session is still being minted.
		a.launchingNewSession = true
	}
	a.draft = ""
	a.attachments = nil
	a.annotations = nil
	a.refreshStagedComposer()
	a.workspace.ResetAnnotations()
	a.drafts[a.sessionID] = ""
	a.saveMessageDraft(a.sessionID, "")
	a.stageLocalSend(cmd)
	a.dispatch(cmd)
	return a.draft == "" && len(a.attachments) == 0 && len(a.annotations) == 0
}

// activeTurnSend is what a send does while the agent runs: the reference's
// ActiveTurnSendBehavior, whose default starts the next task at a step boundary.
func (a *App) activeTurnSendPreference() *ui.Signal[string] {
	if a.composerSendPreference == nil {
		a.composerSendPreference = ui.NewSignal(a.activeTurnSend())
	}
	return a.composerSendPreference
}

func (a *App) syncComposerSendPreference() {
	if a.composerSendPreference != nil {
		a.composerSendPreference.Set(a.activeTurnSend())
	}
}

func (a *App) activeTurnSend() string {
	if a.state.Settings.General.ActiveTurnSendBehavior == "queue" {
		return "queue"
	}
	return "steer"
}

// activeTurnSendDescription names the selected behavior for its settings row.
func activeTurnSendDescription(behavior string) string {
	if behavior == "queue" {
		return "Keep the message in the queue until the running response ends."
	}
	return "Start the next task at the next step boundary."
}

func (a *App) syncNativeAppearance() {
	if a.win == nil {
		return
	}
	source := mygo.ThemeSystem
	switch strings.ToLower(a.state.Settings.Appearance.Mode) {
	case "dark":
		source = mygo.ThemeDark
	case "light":
		source = mygo.ThemeLight
	}
	mygo.Theme.SetSource(source)
	a.win.SetVibrancy(a.NativeVibrancy())
}
func (a *App) toggleTerminal() {
	a.setTerminal(!a.terminal)
	if a.terminal {
		a.bottom.OpenSurface("terminal")
	}
}

func (a *App) setTerminal(open bool) {
	if a.terminal != open {
		a.terminal = open
		a.refreshPanelLayout()
	}
}

func (a *App) refreshPanelLayout() {
	if revision := a.panelLayoutRevision; revision != nil {
		revision.Set(revision.Peek() + 1)
	}
}
func (a *App) workspaceExpansion() *ui.Signal[bool] {
	if a.workspaceExpanded == nil {
		a.workspaceExpanded = ui.NewSignal(a.rightExpanded)
	}
	return a.workspaceExpanded
}

func (a *App) setWorkspaceExpanded(expanded bool) {
	a.rightExpanded = expanded
	if a.workspaceExpanded != nil {
		a.workspaceExpanded.Set(expanded)
	}
}

func (a *App) setPanel(which int, open bool) {
	wasOpen := [3]bool{a.sidebar, a.right, a.files}[which]
	shown := [3]bool{a.fit.Sidebar, a.fit.Right, a.fit.Files}[which]
	switch which {
	case 0:
		a.sidebar = open
	case 1:
		a.right = open
		if !open {
			a.setWorkspaceExpanded(false)
			a.workspace.HideBrowserControls()
		}
	case 2:
		a.files = open
		if open && !wasOpen {
			a.workspace.RefreshFiles()
		}
	}
	if open && (!wasOpen || !shown) {
		a.panelOpened[which] = max(a.panelOpened[0], a.panelOpened[1], a.panelOpened[2]) + 1
	}
	// A toggle eases the column between its painted and settled widths; a
	// settled panel that is only being promoted has nothing to move yet.
	if open != wasOpen || (open && !shown) {
		a.panelMotion[which] = true
	}
	a.refreshPanelLayout()
}

// toggleWorkspaceExpanded hands the workspace the whole column or returns it
// to its own width. Both ends ride the right column's width tween.
func (a *App) toggleWorkspaceExpanded() {
	a.setWorkspaceExpanded(!a.rightExpanded)
	a.panelMotion[1] = true
	a.setPanel(1, true)
}

func (a *App) togglePanel(which int) {
	open := [3]bool{a.sidebar, a.right, a.files}[which]
	shown := [3]bool{a.fit.Sidebar, a.fit.Right, a.fit.Files}[which]
	a.setPanel(which, !open || !shown)
}
func (a *App) RuntimePlatform() string      { return runtime.GOOS }
func (a *App) Snapshot() contracts.Snapshot { return a.state }
func (a *App) String() string               { return fmt.Sprintf("GCode %s revision %d", a.route, a.state.Revision) }
