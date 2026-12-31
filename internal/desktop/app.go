// Package desktop implements the native application shell.
package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/applog"
	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/linkui"
	"gcode/internal/pairinvite"
	"gcode/internal/projection"
	"gcode/internal/streamtext"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type App struct {
	deviceLinks                                        DeviceLinks
	localLinkExternal                                  *ui.Signal[bool]
	localLinkSaving                                    bool
	queueEditor                                        queuedMessageEditor
	transcriptStreamUpdates                            *ui.Signal[uint64]
	usageRevision                                      *ui.Signal[uint64]
	captionState                                       *ui.Signal[captionWindowState]
	automationUI                                       automationPageState
	boardUI                                            boardPageState
	legionUI                                           legionPageState
	memoryUI                                           memoryPageState
	agentBrowser                                       agentBrowserUI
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
	updateStatus                                       *ui.Signal[UpdateStatus]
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
	providerImport                                     providerImportState
	providerExport                                     providerExportState
	chooseProviderImportPath, chooseProviderExportPath func() (string, error)
	agentsDraft                                        string
	agentsSaved                                        string
	agentsLoading                                      *ui.Signal[bool]
	agentsSaving                                       bool
	agentsSavePending                                  bool
	agentsSaveDone                                     chan string
	agentsLoaded                                       bool
	branchCreation                                     *branchCreation
	pendingSends                                       map[string]primaryPendingSend
	localSends                                         []*localSend
	messageProjections                                 map[string]pendingMessageProjection
	composerControls
	footerUsage         composerUsageState
	appUsage            appUsageState
	menuBar             menuBarState
	fileSubagentsUI     fileSubagentSettingsState
	footerGit           composerFooterGitState
	sideComposers       map[string]*sideComposerState
	questionForms       map[string]*questionFormState
	todoPanels          map[string]*todoPanelState
	sessionTree         sessionTreeDialogState
	goalEditors         map[string]*goalEditorState
	messageEditors      map[string]*messageEditorState
	goalActions         map[string]bool
	background          backgroundSettingsState
	pickAttachmentFiles func() ([]string, error)
	attachmentImports   map[string]int
	attachmentReleases  attachmentReleases
	draftEpoch          uint64
	mediaLoading        map[string]bool
	mediaSeen           map[string]bool
	mediaAttempts       map[string]time.Time
	mediaQueue          []string
	mediaActive         int
	mediaRev            *ui.Signal[uint64]
	sidebarUI           sidebarState
	commands            commandPaletteState
	newProject          newProjectState
	annotations         []contracts.Annotation
	stagedRevision      *ui.Signal[uint64]
	hoveredAnnotation   uint32
	focusComposer       bool
	imageZoom           float32
	conversationQuery   string
	findIndex           int
	findOpen            *ui.Signal[bool]
	findSelect          *ui.Signal[uint64]
	fit                 panelAllocation
	panelOpened         [3]uint64
	rightExpanded       bool
	workspaceExpanded   *ui.Signal[bool]
	// Panel columns ease between widths on open and close (panel_tween.go).
	// painted is the width drawn this frame, content the width each moving
	// pane lays itself out at, motion the toggles waiting for this frame's
	// targets, and frameColumns the allocation the frame draws.
	panelTween                    [3]panelWidthTween
	panelPainted                  [3]float32
	panelContent                  [3]float32
	panelMotion                   [3]bool
	panelReady                    bool
	panelLayoutRevision           *ui.Signal[uint64]
	sidebarToggleFocus            bool
	frameColumns                  panelWidths
	sessionStates                 map[string]sessionViewState
	acknowledgedFailures          map[string]time.Time
	canvasTarget                  *canvasTarget
	chatWorkspacePending          bool
	authoritativeSettings         contracts.Settings
	pendingSettings               *settingsWrite
	pendingNew                    bool
	pendingNewRequestID           string
	pendingNewEpoch               uint64
	pendingNewRuns                map[string]bool
	service                       contracts.Service
	ctx                           context.Context
	cancel                        context.CancelFunc
	win                           *mygo.Window
	sessionSubscriptionCancel     context.CancelFunc
	sessionSubscriptionGeneration uint64
	sessionSubscriptionScope      []string
	loadingSince                  map[string]time.Time
	sessionLoadingUpdates         *ui.Signal[uint64]
	// captionButtons reports that the window hides its native caption
	// controls, so the title bar draws the shared SVG ones instead.
	captionButtons                                 bool
	systemDark                                     bool
	state                                          contracts.Snapshot
	jobs                                           chan appJob
	jobsDone                                       chan struct{}
	closed                                         bool
	closeOnce                                      sync.Once
	closeDone                                      chan struct{}
	streamText                                     map[string]*transcriptStreamText
	workspace                                      *workbench.State
	route, section, sessionID, projectID, deviceID string
	shortcutRecorder                               *ui.Signal[string]
	settingsSection                                *ui.Signal[string]
	routeView                                      *ui.Signal[string]
	selectedSession                                *ui.Signal[string]
	composerSendPreference                         *ui.Signal[string]
	history                                        []string
	historyIndex                                   int
	sidebar, files, right                          bool
	sidebarWidth, filesWidth, rightWidth           float32
	sidebarResize, rightResize, filesResize        splitResize
	dragOrigin                                     paneDragOrigin
	pendingWidths                                  paneWidthChanges
	cancelPaneSave                                 func()
	restorePaneSplit                               func()
	// The workspace shell's seams: the one drag in flight, the width it
	// started from, and the seam the pointer rests on.
	seamDrag    shellSeamDrag
	seamOrigin  float32
	hoveredSeam *ui.Signal[string]
	// The shell's frame: the leaves it shows, the window box it lays them out
	// in, and the revision a live drag bumps so the reactive geometry follows
	// the pointer without rebuilding the view.
	shellPanes    []shellPane
	shellWidth    float32
	shellHeight   float32
	shellReduced  bool
	shellPage     bool
	shellRevision *ui.Signal[uint64]
	shellOverride *shellOverride
	// The workspace region: its own leaves (conversations, terminals and
	// workspace surfaces), the drag payload in flight, the
	// band the title bar takes above it, and the chip a repeated reference
	// flashes.
	panes              *workspaceRegion
	widthPreview       *ui.Signal[float32]
	paneRevisionSignal *ui.Signal[uint64]
	// leafWorkspaces holds one workbench state per terminal or workspace leaf
	// (docs/workspace-split.md section 9): a leaf owns its tabs, active surface
	// and scroll, so two leaves never share one workbench. The right-column
	// workspace keeps a.workspace of its own.
	leafWorkspaces map[worklayout.PaneID]*workbench.State
	fileDrafts     map[string]map[worklayout.PaneID]workbench.FileDrafts
	fileDraftRoot  string
	// terminalCellWidth is the measured width of one terminal cell, cached per
	// terminal font: the terminal leaf's 60 column floor reads it (section 3).
	terminalCellWidth float64
	terminalCellKey   string
	// paneSessionRevision wakes the leaves' headers when a conversation's
	// metadata changes (renamed, archived, deleted, activity): transcript
	// deltas never bump it, so a busy conversation does not rebuild the
	// headers of the others (sections 5 and 9).
	paneSessionRevision *ui.Signal[uint64]
	paneDropState       *ui.Signal[paneDrop]
	cardGesture         *ui.Signal[*cardGesture]
	fileDragState       *ui.Signal[bool]
	tabDragState        *ui.Signal[bool]
	dropTiming          paneDropTiming
	// applying marks a snapshot being applied to the window. Writing the
	// settings store dispatches settings.update, whose reply re-enters apply
	// with the host's snapshot, so a layout change inside an apply is held in
	// paneSavePending instead and flushed once the outer apply returns.
	applying bool
	// paneSavePending holds the layout entries savePaneLayout could not write
	// while a snapshot was being applied: each entry keeps the project it
	// belongs to, because the project on screen may have changed by the time
	// the apply ends.
	paneSavePending map[string]contracts.WorkspaceLayout
	// paneSaveQuiet suppresses layout writes while one rearrangement (a tab
	// pulled into a new leaf) moves a surface between workspaces: the
	// rearrangement saves its final tree once.
	paneSaveQuiet int
	// touchInput reports a pointing device that cannot hover, captured when
	// the shell is made so a leaf's grip binding never reads ui.Current().
	touchInput bool
	// paneUndo is the layout's own undo stack (section 11): it holds the
	// arrangements a layout change replaced, never a content edit.
	paneUndo        []paneLayoutSnapshot
	paneSeam        paneSeamGesture
	hoveredPaneSeam *ui.Signal[string]
	// paneScrolls keeps one scroll per leaf (section 10): its position and
	// whether it follows the tail belong to the leaf, not to the window.
	paneScrolls                            map[worklayout.PaneID]*transcriptScroll
	shellBand                              float32
	promptFlash                            promptReferenceFlash
	promptFlashRevision                    *ui.Signal[uint64]
	promptFlashCancel                      func()
	draft, search, paletteQuery, errorText string
	attachments                            []contracts.Attachment
	drafts                                 map[string]string
	messageDrafts                          *MessageDrafts
	browserHistory                         *workbench.BrowserHistory
	browserSessions                        *workbench.BrowserSessions
	browserSaves                           workbench.BrowserSaves
	browserEnvironments                    *workbench.BrowserEnvironments
	expanded                               map[string]bool
	integrationUI                          integrationUIState
	md                                     markdown.Options
	userMD                                 markdown.Options
	transcriptImageLoads                   int
	imageGIF                               *imageGIFPlayback
	imageGIFLoading                        bool
	imageMediaRevision                     *ui.Signal[uint64]
	linkFiles                              map[string]*transcriptFileIndex
	linkSource                             string
	linkSelection                          *linkui.Selection
	// transcriptSelections are the selection scopes of the open transcripts
	// by pane, and transcriptHover the row the pointer is in on each.
	transcriptSelections map[string]*linkui.Selection
	transcriptHover      map[string]*ui.Signal[string]
	sideTranscripts      map[string]*transcriptCache
	activityDetails      activityDetailsCache
	// paneTranscripts is one projection cache per conversation leaf: rows
	// belong to the leaf that shows them, so two leaves never evict each
	// other's (docs/workspace-split.md section 9).
	paneTranscripts      map[worklayout.PaneID]*transcriptCache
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
	toasts                    *ui.Signal[[]*toastNotice]
	palette                   design.Tokens
	theme                     *ui.Theme
	// appearanceRevision wakes the shell when appearance settings that
	// color, type or shape it change. The view runs once, so these cannot
	// follow the settings on their own.
	appearanceRevision *ui.Signal[uint64]
	// builtAppearance and builtSystemDark describe what the mounted shell
	// was made for, so a save that changes neither leaves it mounted.
	builtAppearance appearanceKey
	builtSystemDark bool
	textScale       float32
	// appearanceFocus keeps the keyboard where it was on the appearance
	// page when a theme switch remakes the shell under it.
	appearanceFocus *ui.Signal[string]
	themeOrigin     *ui.Point
	openURL         func(string)
}

type UpdateStatus struct {
	Checking bool
	Version  string
}

type Options struct {
	DeviceLinks             DeviceLinks
	BrowserDirectory        string
	MessageDrafts           *MessageDrafts
	KeepServiceOpen         bool
	BootstrapContext        context.Context
	SwitchDevice            func(string, func(error))
	LocalSharing            contracts.LocalSharingService
	IssuePairingInvitation  func() (pairinvite.Invitation, error)
	Connections             contracts.ConnectionSettingsService
	CheckForUpdates         func()
	UpdateStatus            *ui.Signal[UpdateStatus]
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
		snapshot.Settings.General.ActiveTurnSendBehavior = contracts.DeliverySteer
	}
	a := &App{service: service, ctx: ctx, cancel: cancel, state: snapshot, panelOpened: [3]uint64{1, 2, 3}, closeDone: make(chan struct{}),
		sessionInfoChanged: ui.NewSignal(uint64(0)),
		sidebar:            true, route: "chat", section: "General", checkout: "Current checkout",
		drafts: make(map[string]string), expanded: make(map[string]bool), history: []string{"chat"}}
	a.deviceLinks = options.DeviceLinks
	if a.deviceLinks != nil {
		a.localLinkExternal = ui.NewSignal(a.deviceLinks.OpenLinksExternally())
	}
	a.connections = options.Connections
	a.notifications = newDesktopNotifications(snapshot)
	a.checkForUpdates = options.CheckForUpdates
	a.updateStatus = options.UpdateStatus
	if a.updateStatus == nil {
		a.updateStatus = ui.NewSignal(UpdateStatus{})
	}
	a.capturePerformance = options.CapturePerformance
	a.performanceLogDirectory = options.PerformanceLogDirectory
	a.issuePairingInvitation = options.IssuePairingInvitation
	a.localSharing = options.LocalSharing
	if a.localSharing != nil {
		a.sharingForm.bind()
		a.refreshPairedDevices()
	}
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
	a.authoritativeSettings = copySettings(snapshot.Settings)
	a.sidebarWidth = float32(snapshot.Settings.SidebarWidth)
	a.filesWidth = float32(snapshot.Settings.FilesWidth)
	a.rightWidth = float32(snapshot.Settings.RightPaneWidth)
	if len(snapshot.Projects) > 0 {
		a.projectID = snapshot.Projects[0].ID
		a.branch = snapshot.Projects[0].Branch
	}
	if len(snapshot.Devices) > 0 {
		a.deviceID = snapshot.Devices[0].ID
	}
	a.messageDrafts = options.MessageDrafts
	if dir := options.BrowserDirectory; dir != "" {
		a.fileDraftRoot = dir
		a.browserHistory = workbench.OpenBrowserHistory(filepath.Join(dir, "browser-history.json"))
		a.browserEnvironments = workbench.OpenBrowserEnvironments(filepath.Join(dir, "browser-environments.json"))
		if _, local := a.service.(desktopBrowserHost); local {
			a.browserSessions = workbench.OpenBrowserSessions(filepath.Join(dir, "browser-tabs.json"))
		}
	}
	if a.localMessageDraft("") {
		a.draft = a.messageDrafts.get("")
	}
	a.restoreModelSelection()
	a.workspace = a.mainWorkspace()
	if _, ok := a.savedPaneLayout(a.projectID); ok {
		a.loadPaneLayout(a.projectID, true)
	}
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
	a.watchPairedDevices()
	jobs := make(chan appJob, 128)
	a.jobs = jobs
	a.jobsDone = make(chan struct{})
	a.captionButtons = HideNativeWindowButtons
	a.systemDark = mygo.Theme.IsDark()
	a.refreshBackground()
	offTheme := mygo.Theme.OnUpdated(func() {
		win.Update(func() {
			if !a.closed {
				dark := mygo.Theme.IsDark()
				changed := dark != a.systemDark
				a.systemDark = dark
				a.refreshBackground()
				// A shell following the system keeps its palette across
				// the desktop's light and dark switch only by being made
				// again for the appearance it now follows.
				if changed && strings.EqualFold(a.state.Settings.Appearance.Mode, "system") {
					a.refreshAppearance()
				}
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
		win.OnEnterFullScreen(updateCaptionState), win.OnLeaveFullScreen(updateCaptionState),
		// A file drag held while the window loses the focus never sees its
		// release; the signal goes with the focus so the shell's seam
		// handles come back instead of staying hidden for good.
		a.registerFileDragBlurHook(win))

	_ = a.workspace.Close()
	a.workspace = a.mainWorkspace()
	if local, ok := a.service.(desktopBrowserHost); ok {
		// Window content may have been mounted before AttachDeviceView,
		// while it still owned the bootstrap workspace without a window.
		win.Update(a.refreshPanelLayout)
		unbind := local.BindBrowser(a.workspace.BrowserController(local.HasBrowserSession))
		a.detachWindow = append(a.detachWindow, unbind)
	}
	a.syncNativeAppearance()
	a.syncNativeLanguage()
	a.rebuildLeafWorkspaces()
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
		defer close(a.jobsDone)
		for {
			select {
			case <-a.ctx.Done():
				return
			case job := <-jobs:
				snapshot, err, snapshotErr := a.runJob(job)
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
						a.creationCommandApplied(job.Operation, err)
					}
					a.branchSnapshotFailed(job.Operation, snapshotErr)
				})
			}
		}
	}()
	a.detachWindow = append(a.detachWindow, win.OnClosed(a.startClose))
	a.prefetchMedia(a.visibleMediaRefs(a.state))
}

type desktopBrowserHost interface {
	BindBrowser(browser.Controller) func()
	HasBrowserSession(string) bool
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
		widths := a.pendingWidths
		if a.cancelPaneSave != nil {
			a.cancelPaneSave()
			a.cancelPaneSave = nil
		}
		instructions := a.agentsDraft
		expectedInstructions := a.agentsSaved
		saveInstructions := a.agentsLoaded && (a.agentsSaving || instructions != expectedInstructions)
		instructionsDone := a.agentsSaveDone
		edits := a.fileEditsOnClose()
		remoteFiles := a.state.Runtime != nil && a.state.Runtime.Remote
		jobsDone := a.jobsDone
		performanceDone := a.performanceDone
		a.saveMessageDraft(a.sessionID, a.draft)
		for id, side := range a.sideComposers {
			a.saveMessageDraft(id, side.Draft)
		}
		drafts := a.messageDrafts
		releases := append(slices.Clone(a.attachmentReleases.active), a.takeAttachmentReleases()...)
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
		a.closeLeafWorkspaces()
		go func() {
			defer close(a.closeDone)
			if len(edits) > 0 {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 2*time.Second)
				if jobsDone != nil {
					select {
					case <-jobsDone:
					case <-ctx.Done():
					}
				}
				if err := workbench.SettleFileEdits(ctx, a.service, edits, a.fileDraftRoot, remoteFiles); err != nil {
					applog.Printf(applog.Desktop, "", "save files before shutdown (recovery %s): %v", filepath.Join(a.fileDraftRoot, "file-recovery"), err)
				}
				cancel()
			}
			if err := a.browserSessions.Flush(); err != nil {
				applog.Printf(applog.Desktop, "", "save browser tabs before shutdown: %v", err)
			}
			if err := a.browserHistory.Flush(); err != nil {
				applog.Printf(applog.Desktop, "", "save browser history before shutdown: %v", err)
			}
			if drafts != nil {
				if err := drafts.finishView(); err != nil {
					applog.Printf(applog.Desktop, "", "save desktop drafts before shutdown: %v", err)
				}
			}
			if performanceDone != nil {
				<-performanceDone
			}
			if saveInstructions {
				if service, ok := a.service.(contracts.GlobalInstructionsService); ok {
					ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), time.Second)
					ready := true
					if instructionsDone != nil {
						select {
						case expectedInstructions = <-instructionsDone:
						case <-ctx.Done():
							ready = false
						}
					}
					if ready {
						if expectedInstructions != instructions {
							if err := service.WriteGlobalInstructions(ctx, expectedInstructions, instructions); err != nil {
								applog.Printf(applog.Desktop, "", "save global instructions before shutdown: %v", err)
							}
						}
					} else {
						applog.Printf(applog.Desktop, "", "save global instructions before shutdown: %v", ctx.Err())
					}
					cancel()
				}
			}
			if widths.changed != 0 {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), time.Second)
				if err := a.flushPaneWidths(ctx, widths); err != nil {
					applog.Printf(applog.Desktop, "", "save pane widths before shutdown: %v", err)
				}
				cancel()
			}
			if len(releases) > 0 {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 2*time.Second)
				if err := releases.Apply(ctx, a.service); err != nil {
					applog.Printf(applog.Desktop, "", "release draft attachments before shutdown: %v", err)
				}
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
	// A job from the previous host can finish after the reconnect frame.
	if s.FileEpoch != "" && a.state.FileEpoch != "" && s.FileEpoch != a.state.FileEpoch {
		return
	}
	a.applyProjection(s, true)
}

func (a *App) applyProjection(s contracts.Snapshot, metricsAuthoritative bool) {
	previousApplying := a.applying
	a.applying = true
	defer func() {
		a.applying = previousApplying
		if !a.applying {
			a.flushPaneLayoutSaves()
		}
	}()
	defer a.refreshSidebarRows()
	selectedID := a.sessionID
	selectedExists := selectedID != "" && a.hasSession(selectedID)
	refScope := a.footerGit.Scope
	previousRefs := a.state.RepoRefs[refScope.Key()]
	restarted := s.FileEpoch != "" && s.FileEpoch != a.state.FileEpoch
	applySnapshot := restarted || s.Revision > a.state.Revision || s.Revision == a.state.Revision && a.snapshotAddsDetails(s)
	sessionsChanged := applySnapshot && !reflect.DeepEqual(a.state.Sessions, s.Sessions)
	terminalsChanged := applySnapshot && !reflect.DeepEqual(a.state.Terminals, s.Terminals)
	if applySnapshot {
		if s.Settings.Revision < a.authoritativeSettings.Revision {
			s.Settings = copySettings(a.authoritativeSettings)
		} else {
			a.authoritativeSettings = copySettings(s.Settings)
		}
		if a.pendingSettings != nil {
			s.Settings = copySettings(a.pendingSettings.visible)
		}
		a.pendingWidths.apply(&s.Settings)
		languageChanged := a.state.Settings.General.Language != s.Settings.General.Language
		appearanceChanged := a.state.Settings.Appearance != s.Settings.Appearance
		a.notifications.Observe(s, a.notificationWindowFocused())
		filesChanged := !slices.Equal(a.state.Files, s.Files)
		automationsChanged := a.automationUI.pageRevision != nil &&
			!slices.Equal(a.state.Automations, s.Automations)
		boardsChanged := a.route == "boards" && !reflect.DeepEqual(a.state.Boards, s.Boards)
		legionChanged := a.route == "legion" && !reflect.DeepEqual(a.state.Legion, s.Legion)
		memoryChanged := a.route == "settings" && a.section == "Memory" && !reflect.DeepEqual(a.state.Memory, s.Memory)
		if metricsAuthoritative {
			a.adoptSnapshotConversationMetrics(&s)
		}

		catalogChanged := a.state.ModelCatalog.State != s.ModelCatalog.State
		providersChanged := a.modelsUI.providerRevision != nil && !reflect.DeepEqual(a.state.CustomProviders, s.CustomProviders)
		integrationChanged := !reflect.DeepEqual(a.state.Devices, s.Devices)
		a.state = s
		// A deleted project takes its layout with it (section 9).
		a.prunePaneLayouts(s.Projects)
		if integrationChanged {
			a.integrationUI.refreshPage()
		}
		if providersChanged {
			a.reconcileProviderSelection()
			a.modelsUI.refreshProviders()
		}
		a.syncComposerSendPreference()
		if automationsChanged {
			a.automationUI.refreshPage()
		}
		if boardsChanged {
			a.boardUI.refreshPage()
		}
		if legionChanged {
			a.legionUI.refreshPage()
		}
		if memoryChanged {
			a.memoryUI.refreshPage()
		}
		if catalogChanged && a.modelsUI.metadataRevision != nil {
			a.modelsUI.refreshMetadata()
		}
		a.refreshUsageView()
		a.syncMenuBar()
		a.sessionInfoProjection = sessionInfoProjection{}
		if filesChanged {
			a.linkFiles = nil
		}
		a.clearSessionDetailsLoading(s)
		a.refreshVisibleAppUsage()
		a.restoreModelSelection()
		a.syncModelFetchDialog()
		mediaRefs := append(a.visibleMediaRefs(s), attachmentMediaRefs(a.attachments)...)
		a.reconcileMediaRefs(mediaRefs)
		a.prefetchMedia(mediaRefs)
		a.workspace.Update(s)
		a.updateLeafWorkspaces(s)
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
			a.refreshAppearanceIfChanged()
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
		if sessionsChanged || terminalsChanged {
			a.publishPaneSessionUpdates()
		}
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
	if a.pendingSettings != nil || a.pendingWidths.changed != 0 {
		current.Settings = a.authoritativeSettings
	}
	next, changed, err := projection.FoldEvent(current, event)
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
		a.applyProjection(next, true)
		return true
	}
	if event.Replaces(contracts.DomainMessages) {
		a.streamText = nil
	}
	a.applyProjection(next, false)
	return true
}

func (a *App) applyEvent(event contracts.Event) {
	restored := event.Kind == contracts.EventConnectionConnected && a.remoteConnectionStatusVisible()
	a.notifications.ObserveEvent(event, a.state.Settings, a.notificationWindowFocused())
	// The initial stream can establish device permissions at an unchanged snapshot revision.
	if event.Kind == contracts.EventConnectionDisconnected || event.Kind == contracts.EventConnectionConnected || event.Kind == contracts.EventSnapshot {
		a.refreshConnectionView()
	}
	if restored {
		a.notification(toastSuccess, "Remote connection restored")
	}
	if event.ActivityGlyph != "" && event.Revision > a.state.Revision && !a.sessionScopeContains(event.SessionID) {
		if run, ok := a.latestRun(event.SessionID); ok && run.ID == event.RunID && run.Status == contracts.RunStatusRunning {
			if i := a.state.SessionIndex(event.SessionID); i >= 0 {
				a.state.Sessions = slices.Clone(a.state.Sessions)
				a.state.Sessions[i].ActivityGlyph = event.ActivityGlyph
				a.publishTranscriptUpdates()
			}
		}
	}
	if event.Kind == contracts.EventMessageDelta && !a.sessionScopeContains(event.SessionID) {
		return
	}
	if event.Message != nil && !a.sessionScopeContains(event.SessionID) {
		event.Message = nil
	}
	if event.Kind == contracts.EventSessionNamingFailed {
		a.notification(toastError, event.Text)
	}
	if event.Kind == contracts.EventModelRequestRecorded || event.Kind == contracts.EventRunFinished {
		if a.menuBar.Tray != nil {
			a.refreshMenuBarUsage()
		}
	}
	// applyEventState owns every authoritative frame. Only a frame it did not
	// consume reaches the single-message updates below.
	if !a.applyEventState(event) && event.Revision > a.state.Revision && (event.Message != nil || event.Kind == contracts.EventMessageDelta) {
		a.sessionDetailsLoaded(event.SessionID)
		// Streaming updates copy only the affected message, never serialize or
		// clone the entire conversation history between the Go core and UI.
		s := a.state
		s.Messages = maps.Clone(s.Messages)
		before := s.Messages[event.SessionID]
		messages := slices.Clone(before)
		tailChanged := false
		if event.Message != nil {
			delete(a.streamText, event.SessionID)
			message := event.Message.Clone()
			if last := len(messages) - 1; last >= 0 && messages[last].ID == message.ID {
				messages[last] = message
				tailChanged = event.Kind == contracts.EventMessageChanged
			} else if index := slices.IndexFunc(messages, func(m contracts.Message) bool { return m.ID == message.ID }); index >= 0 {
				messages[index] = message
			} else {
				messages = append(messages, message)
			}
		} else {
			for i := range messages {
				if messages[i].ID != event.MessageID {
					continue
				}
				// Text is the only changed field; nested payloads stay immutable.
				messages[i].Blocks = slices.Clone(messages[i].Blocks)
				block := messages[i].StreamBlock(event.BlockKind, event.DeltaAt)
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
				block.Text = stream.blocks[part].Append(block.Text, event.Text)
				tailChanged = i == len(messages)-1
			}
		}
		if tailChanged {
			for _, cache := range a.paneTranscripts {
				if cache.session == event.SessionID {
					cache.updateTail(event.Revision, before, messages)
				}
			}
			if cache := a.sideTranscripts[event.SessionID]; cache != nil {
				cache.updateTail(event.Revision, before, messages)
			}
		}
		s.Messages[event.SessionID] = messages
		s.Revision = event.Revision
		a.state = s
		a.publishTranscriptUpdates()
		a.sessionInfoProjection = sessionInfoProjection{}
		if event.Kind != contracts.EventMessageDelta {
			a.refreshVisibleAppUsage()
			a.refreshSessionInfo()
		}
		if event.Kind == contracts.EventMessageDelta {
			a.workspace.UpdateTranscript(s)
			a.updateLeafTranscripts(s)
		} else {
			a.workspace.Update(s)
			a.updateLeafWorkspaces(s)
		}
	}
	if event.SettlesConversationUsage() {
		a.refreshSettledConversationMetrics(event)
	}
	a.reconcileLocalSends()
	if !a.pendingNew || event.RequestID == "" || event.RequestID != a.pendingNewRequestID || a.pendingNewEpoch != a.draftEpoch || a.pendingNewRuns[event.RunID] || event.Kind != contracts.EventRunStarted && event.Kind != "request.created" && event.Kind != contracts.EventQueueChanged {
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

func (a *App) creationCommandApplied(command contracts.Operation, err error) {
	a.branchCommandApplied(command, err)
	a.localSendSnapshotApplied(command, err)
	if command, ok := command.(contracts.SendMessage); ok && err == nil && a.pendingNew && command.SessionID == "" && command.RequestID == a.pendingNewRequestID {
		// A concurrent deletion can remove both the created row and its run
		// before this complete snapshot. A finished command must still settle.
		a.pendingNew = false
		a.pendingNewRequestID = ""
		a.launchingNewSession = false
	}
}

func copySettings(settings contracts.Settings) contracts.Settings {
	return *contracts.UpdateSettings{Settings: &settings}.Clone().Settings
}
func (a *App) dispatch(cmd contracts.Operation) {
	a.dispatchWithResult(cmd, nil)
}

func (a *App) dispatchWithResult(cmd contracts.Operation, finished func(error) bool) {
	a.dispatchJob(appJob{Operation: cmd.Freeze(), finished: finished})
}

func (a *App) dispatchJob(job appJob) {
	if a.closed {
		return
	}
	job.scope, job.generation = a.captureSessionScope()
	if job.settings != nil {
		a.pendingSettings = job.settings
	}
	if a.jobs == nil {
		s, err, snapshotErr := a.runJob(job)
		a.finishDispatchedCommand(job, err)
		if snapshotErr == nil && a.sessionGenerationCurrent(job.generation, job.scope) {
			if s.Revision > a.state.Revision {
				a.apply(s)
			}
			a.creationCommandApplied(job.Operation, err)
		} else if snapshotErr != nil && a.sessionGenerationCurrent(job.generation, job.scope) {
			a.branchSnapshotFailed(job.Operation, snapshotErr)
		}
		return
	}
	select {
	case a.jobs <- job:
	default:
		a.finishDispatchedCommand(job, fmt.Errorf("an operation is still pending; please try again"))
	}
}

func (a *App) runJob(job appJob) (contracts.Snapshot, error, error) {
	var err error
	if job.settings != nil {
		err = a.executeSettingsWrite(job.settings, job.Operation.(contracts.UpdateSettings))
	} else {
		err = a.executeOperation(job.Operation)
	}
	snapshot, snapshotErr := a.service.Snapshot(a.ctx, job.scope...)
	return snapshot, err, snapshotErr
}
func (a *App) finishDispatchedCommand(job appJob, err error) {
	defer a.dispatchAttachmentReleases()
	if job.settings != nil && !a.finishSettingsWrite(job.settings, err) {
		return
	}
	if job.finished == nil || !job.finished(err) {
		a.commandFinished(job.Operation, err)
	}
}

// paneWidthSaveDelay is how long a divider drag rests before the width it
// left reaches the settings store. A drag changes the width on every frame
// of the pointer's travel, and each save writes the whole settings state.
const paneWidthSaveDelay = 400 * time.Millisecond

// schedulePaneSave remembers that a pane width changed. The width reaches
// the store once the drag rests, not on every frame of it.
func (a *App) schedulePaneSave(pane paneDirty) {
	c := ui.Current()
	pending := &a.pendingWidths
	pending.changed |= pane
	pending.request = ""
	switch pane {
	case paneSidebar:
		pending.sidebar = float64(a.sidebarWidth)
	case paneRight:
		pending.right = float64(a.rightWidth)
	case paneFiles:
		pending.files = float64(a.filesWidth)
	}
	pending.apply(&a.state.Settings)
	if a.cancelPaneSave != nil {
		a.cancelPaneSave()
	}
	a.cancelPaneSave = c.After(paneWidthSaveDelay, func() {
		a.cancelPaneSave = nil
		pending.apply(&a.state.Settings)
		pending.request = "widths-" + rand.Text()
		a.saveSettingsWithID(pending.request)
	})
}

// paneDirty records the dividers the user dragged since the last save.
type paneDirty uint8

const (
	paneSidebar paneDirty = 1 << iota
	paneFiles
	paneRight
)

func (a *App) routeSignal() *ui.Signal[string] {
	if a.routeView == nil {
		a.routeView = ui.NewSignal(a.route)
	}
	return a.routeView
}

func (a *App) publishRoute() {
	if a.routeView != nil {
		if a.routeView.Peek() != a.route {
			// A new page starts at its own layout, even mid-toggle.
			a.panelReady = false
			a.sidebarResize.reset()
		}
		a.routeView.Set(a.route)
	}
}

func (a *App) OpenRoute(route string) {
	defer a.publishRoute()
	if a.route == "settings" && route != "settings" && !strings.HasPrefix(route, "settings/") {
		if a.deferProviderNavigation(func() { a.OpenRoute(route) }) {
			return
		}
		a.fileSubagentsUI.loaded = false
	}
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
	case "automations", "boards", "legion":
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
		a.toggleTerminal()
		return
	}
	if strings.HasPrefix(route, "settings/") {
		a.route = "settings"
		a.selectSettingsSection(strings.TrimPrefix(route, "settings/"))
		return
	}
	if route == "settings" {
		if a.route != "settings" && a.section == "Personalization" {
			a.loadGlobalAgentsDraft()
		}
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

func (a *App) openTaskConversation(sessionID string) {
	if sessionID != "" && a.hasSession(sessionID) {
		a.navigate("chat/" + sessionID)
	}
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
	// Visible conversations share the outer panels. Rebuilding the shell
	// here would reset the scroll offset inside each partially visible row.
	inSplit := a.splitPanesVisible() && a.sessionInPane(id) && a.sessionInPane(a.sessionID)
	if id == a.sessionID {
		if !preserveWorkspace && a.chatWorkspacePending {
			a.syncChatWorkspace()
		}
		// Picking the selected conversation again still brings it back to a
		// leaf: closing its leaf never leaves the sidebar row unable to reopen
		// it (section 9).
		if id != "" {
			a.rememberPaneSelection(id)
			if !inSplit {
				a.refreshPanelLayout()
			}
		}
		return
	}
	if a.sessionID == "" || a.hasSession(a.sessionID) {
		a.storeSessionView()
	} else {
		defer a.releaseAttachments(a.attachments)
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
			if project := s.ProjectID; project != a.projectID {
				// The conversation belongs to another project, which is a
				// project switch as much as the picker is: the layout being
				// left is saved and the one entered is restored (section 9).
				a.switchPaneLayout(project, false)
			}
			a.deviceID = s.DeviceID
			a.modelID = s.ModelID
			a.reasoning = s.ReasoningLevel
			a.branch = s.Branch
			if s.WorktreeID != "" {
				a.checkout = "New worktree"
			} else {
				a.checkout = "Current checkout"
			}
			// Opening the conversation shows the failure itself, so the row and
			// its project stop marking it as unseen.
			a.acknowledgeSessionFailure(s)
			break
		}
	}
	a.restoreModelSelection()
	a.normalizeReasoning()
	if preserveWorkspace {
		a.chatWorkspacePending = true
	} else {
		a.syncChatWorkspace()
	}
	a.restoreSessionView(id, inSplit)
	// The region follows the selection: the leaf that already shows this
	// conversation takes the focus, and no leaf shows it twice.
	a.rememberPaneSelection(id)
	if !inSplit {
		a.refreshPanelLayout()
	}
	a.refreshSessionInfo()
	a.refreshSessionSubscription()
	if a.selectedSession != nil {
		a.selectedSession.Set(id)
	}
}

func (a *App) syncChatWorkspace() {
	a.workspace.ProjectID = a.projectID
	a.workspace.SwitchSession(a.sessionID)
	a.syncLeafWorkspaces()
	a.chatWorkspacePending = false
	a.refreshSessionSubscription()
	a.syncPromptResources()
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

func (a *App) View() {
	c := ui.Current()
	c.Root().ObserveInput(func(event ui.InputEvent) {
		a.workspace.ObserveTabPointerRelease(event)
		for _, state := range a.leafWorkspaces {
			state.ObserveTabPointerRelease(event)
		}
		if event.Kind == ui.InputPointerDown || event.Kind == ui.InputKeyDown {
			a.sidebarToggleFocus = false
		}
		a.settleWorkbenchDrag(event)
	})
	defer func() { a.saveMessageDraft(a.sessionID, a.draft) }()
	a.openURL = c.OpenURL
	if a.focusComposer {
		a.composer.requestFocus()
		a.focusComposer = false
	}
	a.registerSettingsShortcuts()
	if a.panelLayoutRevision == nil {
		a.panelLayoutRevision = ui.NewSignal(uint64(0))
	}
	// The palette is read once by the view's body, so the shell is made
	// again when the appearance changes and its parts read the new one.
	// The root paints behind every surface: its colors and type follow the
	// revision as bindings rather than as values read at mounting.
	if a.win == nil {
		a.systemDark = ui.Untrack(c.Theme).Dark
	}
	a.textScale = ui.Untrack(c.Preferences).TextScale
	a.rebuildAppearanceTheme()
	rev := a.appearanceUpdates()
	vibrancy := c.Vibrancy()
	c.Root().Style(
		style.Background(func() style.Color {
			rev.Get()
			return design.Glass(a.palette, a.state.Settings.Appearance.Surface, vibrancy.Get())
		}),
		style.Font(func() string { rev.Get(); return a.theme.Font }),
		style.FontSize(func() float32 { rev.Get(); return a.theme.FontSize }),
		style.TextColor(func() style.Color { rev.Get(); return a.theme.Text }),
	)
	design.ApplyReferenceTypography()
	designsystem.ThemeHost(c.Root(), func() bool {
		reveal := a.themeOrigin != nil
		a.themeOrigin = nil
		return reveal
	})
	ui.DynamicOn(rev.Get, func(uint64) { a.appearanceView(c) })
}

// appearanceView makes the shell, its overlays and dialogs anew for the
// current appearance. Everything here reads a.palette, which the theme
// rebuild that woke this run has already replaced.
func (a *App) appearanceView(c *ui.Context) {
	a.rebuildAppearanceTheme()
	a.builtAppearance = appearanceKeyOf(a.state.Settings.Appearance)
	a.builtSystemDark = a.systemDark
	c.SetTheme(a.theme)
	if a.reduceMotion() {
		c.DisableAnimations()
	}
	a.configureMotion()
	size, titleBar, route := c.Size(), c.TitleBar(), a.routeSignal()
	type shellLayoutKey struct {
		size          ui.Size
		titleBar      ui.TitleBar
		route         string
		revision      uint64
		systemReduced bool
		pointer       ui.PointerAccuracy
		noHover       bool
	}
	ui.DynamicOn(func() shellLayoutKey {
		preferences := c.Preferences()
		return shellLayoutKey{
			size: size.Get(), titleBar: titleBar.Get(), route: route.Get(),
			revision: a.panelLayoutRevision.Get(), systemReduced: preferences.ReduceMotion,
			pointer: preferences.Pointer, noHover: preferences.NoHover,
		}
	}, func(key shellLayoutKey) {
		a.touchInput = key.pointer == ui.PointerCoarse || key.noHover
		a.panelLayoutView(key.size.Width, a.reduceMotion())
		a.workspace.BrowserOverlays(key.route == "chat")
	})
	a.overlays()
	a.sessionDeleteDialog()
	a.sessionTreeDialog()
	a.agentBrowserDialog()
	a.queueEditorDialog()
	a.projectRemoveDialog()
	a.projectRenameDialog()
	a.sidebarMobileDialog()
	a.localSharingDialog()
	a.removePairedDeviceDialog()
	a.imageDialog()
	a.toastView()
}

// appearanceKey is the appearance settings that remake the whole shell:
// what colors it, types it and shapes its surfaces. The transcript width
// and the motion preferences are left out: the width slider saves on every
// step, and the motion preferences apply through configureMotion, so
// remaking the view under either would drop a gesture for nothing.
type appearanceKey struct {
	thinkingDisplay                           string
	transcriptFont, transcriptDensity         string
	transcriptFontSize                        float64
	mode, themeID, lightThemeID, darkThemeID  string
	accent, surface, font, codeFont           string
	terminalFont, mathFont, activityIndicator string
	fontSize, codeFontSize, terminalFontSize  float64
	mathScale                                 float64
	effortTheme                               contracts.EffortTheme
	renderMath                                bool
}

func appearanceKeyOf(p contracts.AppearanceSettings) appearanceKey {
	return appearanceKey{
		thinkingDisplay: p.ThinkingDisplay,
		transcriptFont:  p.TranscriptFont, transcriptDensity: p.TranscriptDensity, transcriptFontSize: p.TranscriptFontSize,
		mode: p.Mode, themeID: p.ThemeID, lightThemeID: p.LightThemeID, darkThemeID: p.DarkThemeID,
		accent: p.Accent, surface: p.Surface, font: p.Font, codeFont: p.CodeFont,
		terminalFont: p.TerminalFont, mathFont: p.MathFont, activityIndicator: p.ActivityIndicator,
		fontSize: p.FontSize, codeFontSize: p.CodeFontSize,
		terminalFontSize: p.TerminalFontSize, mathScale: p.MathScale, effortTheme: p.EffortTheme,
		renderMath: p.RenderMath,
	}
}

// appearancePalette resolves the palette for the settings. systemDark is
// the desktop's appearance, read when Mode follows it.
func appearancePalette(p contracts.AppearanceSettings, systemDark bool) design.Tokens {
	dark := strings.EqualFold(p.Mode, "dark") || (strings.EqualFold(p.Mode, "system") && systemDark)
	themeID := p.ThemeID
	if themeID == "" {
		if dark {
			themeID = p.DarkThemeID
		} else {
			themeID = p.LightThemeID
		}
	}
	return design.ApplyAccent(design.Palette(themeID, dark), p.Accent)
}

// appearanceTheme builds the native theme the shell, its widgets and the
// design tokens read. A custom theme does not carry the desktop's text
// scale, so it multiplies the user's in-app size here.
func appearanceTheme(palette design.Tokens, p contracts.AppearanceSettings, textScale float32) *ui.Theme {
	theme := palette.UI()
	theme.Font = design.Font(p.Font)
	if p.FontSize > 0 {
		theme.FontSize = float32(p.FontSize)
	}
	if textScale > 0 && textScale != 1 {
		theme.FontSize *= textScale
	}
	return theme
}

func (a *App) appearanceUpdates() *ui.Signal[uint64] {
	if a.appearanceRevision == nil {
		a.appearanceRevision = ui.NewSignal(uint64(0))
	}
	return a.appearanceRevision
}

// appearanceFocusSignal holds the appearance control that should keep the
// keyboard focus when a theme switch remakes the shell.
func (a *App) appearanceFocusSignal() *ui.Signal[string] {
	if a.appearanceFocus == nil {
		a.appearanceFocus = ui.NewSignal("")
	}
	return a.appearanceFocus
}

// rebuildAppearanceTheme resolves the palette and native theme from the
// current settings, before a signal wakes what paints with them.
func (a *App) rebuildAppearanceTheme() {
	p := a.state.Settings.Appearance
	a.palette = appearancePalette(p, a.systemDark)
	a.theme = appearanceTheme(a.palette, p, a.textScale)
}

// refreshAppearance remakes the shell for settings that color or shape it:
// a theme switch, another font or a changed motion policy.
func (a *App) refreshAppearance() {
	a.rebuildAppearanceTheme()
	if a.appearanceRevision != nil {
		a.appearanceRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// refreshAppearanceIfChanged leaves a save that changes only the layout
// alone, as a width dragged on a slider, so the drag keeps its element.
func (a *App) refreshAppearanceIfChanged() {
	if a.appearanceRevision == nil {
		return
	}
	key := appearanceKeyOf(a.state.Settings.Appearance)
	if key == a.builtAppearance {
		if !strings.EqualFold(key.mode, "system") || a.systemDark == a.builtSystemDark {
			return
		}
	}
	a.refreshAppearance()
}

func (a *App) updatePanelWidths(viewport float32, reduced bool) {
	showChatPanels := a.route == "chat" && a.currentSession().ID != ""
	open := [3]bool{a.sidebar, a.right && showChatPanels, a.files && showChatPanels}
	if a.usesWorkspaceCard() {
		viewport = max(0, viewport-design.WorkspaceInset)
	}
	a.fit = fitPanels(viewport, open, a.panelOpened, a.rightExpanded)
	if a.usesWorkspaceCard() && !a.fit.Sidebar {
		viewport = max(0, viewport-design.WorkspaceInset)
		open[0] = false
		a.fit = fitPanels(viewport, open, a.panelOpened, a.rightExpanded)
	}
	if showChatPanels && !a.rightExpanded && a.panes != nil {
		if _, split := a.panes.tree.(*worklayout.Split); split {
			a.fit.reserveSplit()
		}
	}
	a.layoutPanels(viewport, open, reduced)
}

func (a *App) panelLayoutView(viewport float32, reduced bool) {
	a.shellWidth = viewport
	a.shellPage = a.route != "chat"
	a.updatePanelWidths(viewport, reduced)
	if a.panelAnimating(0) || a.panelAnimating(1) || a.panelAnimating(2) {
		ui.OnFrame(a.animatePanels)
	}
	// A seam drag tracks the pointer directly; the edge bounce is a picture,
	// so the width the app keeps stays where the pointer asked and the
	// columns beside it move with the painted seam.
	sidebar := a.panelPainted[0]
	if a.fit.Sidebar && sidebar > 0.5 && !a.panelAnimating(0) {
		sidebar = a.sidebarResize.paint(sidebar, reduced)
		a.panelPainted[0] = sidebar
		a.frameColumns = paintPanels(float32(a.panelArea(sidebar).W), a.panelPainted, a.fit)
		if !a.sidebarResize.started.IsZero() && !reduced {
			ui.OnCleanup(ui.Current().After(resizeBounceFrame, a.advancePanelFrame))
		}
	}
	var shell ui.Element
	if a.route == "settings" && !reduced {
		shell = ui.Themed(a.theme).Style(style.Direction(style.Horizontal), style.TextColor(a.theme.Text))
		designsystem.ThemeSurface(shell, a.themeOrigin)
	} else {
		shell = ui.Row()
	}
	shell.Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(a.mainView)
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
	viewport := ui.Untrack(c.Size().Get)
	reduced := a.reduceMotion()
	columns := a.frameColumns
	band := titlebarLayoutHeight(ui.Untrack(c.TitleBar().Get))
	a.shellHeight = viewport.Height
	a.shellReduced, a.shellBand = reduced, band
	if a.shellPage {
		// A page of its own keeps the sidebar beside it: the sidebar is a
		// leaf of the same shell, so it never leaves the window.
		a.shellPanes = a.pagePanes(columns, func() {
			switch route {
			case "automations":
				a.automationsView()
			case "boards":
				a.boardPage()
			case "legion":
				a.legionPage()
			default:
				a.titlebar()
				a.settingsView()
			}
		})
		a.workspaceShellView()
		return
	}
	a.shellPanes = a.workspacePanes(columns)
	a.workspaceShellView()
}

// pagePanes is the sidebar beside a page the conversation is not part of
// (settings, automations): the page takes the room the conversation
// columns would, and the sidebar keeps its own seam.
func (a *App) pagePanes(columns panelWidths, page func()) []shellPane {
	panes := make([]shellPane, 0, 2)
	if a.fit.Sidebar && columns.Sidebar > 0.5 {
		panes = append(panes, shellPane{ID: columnSidebar, Build: func() {
			a.panelContentBox(0, func() { a.sidebarView() })
		}})
	}
	return append(panes, shellPane{ID: columnChat, Build: page})
}

// workspacePanes is the content of every leaf the fit shows, in window order.
func (a *App) workspacePanes(columns panelWidths) []shellPane {
	panes := make([]shellPane, 0, 4)
	if a.fit.Sidebar && columns.Sidebar > 0.5 {
		panes = append(panes, shellPane{ID: columnSidebar, Build: func() {
			a.panelContentBox(0, func() { a.sidebarView() })
		}})
	}
	if columns.Chat > 0.5 {
		panes = append(panes, shellPane{ID: columnChat, Label: tr("Conversation pane"), Build: func() {
			// As the workspace takes over, the conversation becomes too
			// narrow to lay out its text or composer controls.
			if a.fit.Right && columns.Chat < design.ChatMin {
				return
			}
			// The conversation column holds the region's leaves: one
			// conversation until a drop or a command splits it, then
			// conversations, terminals and workspace leaves side by side.
			a.workspaceRegionView()
		}})
	}
	if a.fit.Right && columns.Right > 0.5 {
		panes = append(panes, shellPane{ID: columnRight, Label: tr("Tools workspace"), Build: func() {
			// Expanding lays the tools out at the width the column shows; a
			// column closing keeps the width it held, so its clipped edge
			// reveals it instead of reflowing it on every frame.
			if a.panelAnimating(1) && !a.rightExpanded {
				a.panelContentBox(1, a.workspace.Body)
				return
			}
			a.workspace.Body()
		}})
	}
	if a.fit.Files && columns.Files > 0.5 {
		panes = append(panes, shellPane{ID: columnFiles, Build: func() {
			a.panelContentBox(2, a.workspace.FilesDockView)
		}})
	}
	return panes
}

// workspaceSeams is the divider between each two adjacent leaves. The four
// regions share one line each, so the sidebar's boundary and the first leaf's
// split are one seam: two handles never compete for the same place.
func (a *App) workspaceSeams(frame panelFrame, area worklayout.Rect) []shellSeam {
	seams := make([]shellSeam, 0, len(frame.Columns))
	for _, divider := range worklayout.Seams(frame.Tree, area) {
		line := divider.Line
		if line.From.Y == line.To.Y {
			// The window's columns only ever split side by side; a horizontal
			// divider arrives with a stacked leaf, which this frame has none of.
			continue
		}
		right, ok := columnStartingAt(frame, line.From.X)
		if !ok {
			continue
		}
		seam := shellSeam{Line: line, Crossings: divider.Crossings, Key: string(right)}
		switch {
		case frame.Columns[0].ID == columnSidebar && frame.Columns[1].ID == right:
			seam.Width = paneSidebar
			seam.Begin = func() { a.seamOrigin = a.liveWidths().Sidebar }
			seam.Drag = func(delta float32) { a.dragSidebarSeam(delta, a.shellReduced) }
			seam.Commit = func() { a.commitSeam(paneSidebar) }
			seam.Reset = func() { a.resetPaneRatio(0) }
		case right == columnRight:
			seam.Width = paneRight
			seam.Begin = func() {
				widths := a.liveWidths()
				a.seamOrigin = widths.Sidebar + widths.Chat
			}
			seam.Drag = func(delta float32) { a.dragRightSeam(delta, a.shellReduced) }
			seam.Commit = func() { a.commitSeam(paneRight) }
			seam.Reset = func() { a.resetPaneRatio(1) }
		case right == columnFiles:
			seam.Width = paneFiles
			seam.Begin = func() {
				widths := a.liveWidths()
				a.seamOrigin = widths.Sidebar + widths.Chat + widths.Right
			}
			seam.Drag = func(delta float32) { a.dragFilesSeam(delta, a.shellReduced) }
			seam.Commit = func() { a.commitSeam(paneFiles) }
			seam.Reset = func() { a.resetPaneRatio(2) }
		default:
			continue
		}
		if seam.Width != paneSidebar && (right == columnRight || frame.Widths.Right == 0) && !a.shellPage {
			center := float64(workspaceToolGap(frame.Widths) / 2)
			seam.Line.From.X -= center
			seam.Line.To.X -= center
		}
		seams = append(seams, seam)
	}
	return seams
}

// columnStartingAt reports the leaf whose left edge is x, the leaf right of a
// vertical seam.
func columnStartingAt(frame panelFrame, x float64) (worklayout.PaneID, bool) {
	for _, col := range frame.Columns {
		if rect, ok := frame.Rects[col.ID]; ok && rect.X == x {
			return col.ID, true
		}
	}
	return "", false
}

// dragSidebarSeam previews the sidebar's width from the distance the pointer
// travelled. Only a release commits the preview to settings.
func (a *App) dragSidebarSeam(delta float32, reduced bool) {
	a.panelTween[0].running = false
	requested := a.seamOrigin + delta - a.sidebarResize.painted
	a.sidebarWidth = a.sidebarResize.observe(requested, panelFloors.Sidebar, design.SidebarMax, reduced)
	a.markShellLayout()
	if requested < panelFloors.Sidebar {
		a.sidebarResize.reset()
		a.closeResizedPanel(0, a.sidebarWidth, paneSidebar)
	}
}

// dragRightSeam previews the tools workspace's width: the conversation keeps
// its own minimum and the workspace keeps the right pane's.
func (a *App) dragRightSeam(delta float32, reduced bool) {
	a.panelTween[1].running = false
	columns := a.liveWidths()
	maxChat := columns.Chat + columns.Right - panelFloors.Right
	requested := a.seamOrigin + delta - columns.Sidebar - a.rightResize.painted
	chatWidth := a.rightResize.observe(requested, a.fit.ChatMin, maxChat, reduced)
	a.rightWidth = max(panelFloors.Right, min(columns.Chat+columns.Right-a.fit.ChatMin, columns.Chat+columns.Right-chatWidth))
	a.markShellLayout()
	if requested > maxChat {
		a.rightResize.reset()
		a.closeResizedPanel(1, a.rightWidth, paneRight)
	}
}

// dragFilesSeam previews the files dock's width: the content beside it keeps
// what the dock's own limits leave.
func (a *App) dragFilesSeam(delta float32, reduced bool) {
	a.panelTween[2].running = false
	columns := a.liveWidths()
	available := columns.Chat + columns.Right + columns.Files
	minFirst, maxFirst := max(0, available-design.FilesMax), available-panelFloors.Files
	if a.fit.ChatMin >= splitChatMin {
		minFirst = max(minFirst, a.fit.ChatMin)
		if a.fit.Right {
			minFirst = max(minFirst, a.fit.ChatMin+panelFloors.Right)
		}
	}
	requested := a.seamOrigin + delta - columns.Sidebar - a.filesResize.painted
	firstWidth := a.filesResize.observe(requested, minFirst, maxFirst, reduced)
	a.filesWidth = max(panelFloors.Files, min(design.FilesMax, available-firstWidth))
	a.markShellLayout()
	if requested > maxFirst {
		a.filesResize.reset()
		a.closeResizedPanel(2, a.filesWidth, paneFiles)
	}
}

func (a *App) closeResizedPanel(index int, width float32, pane paneDirty) {
	a.finishShellDrag()
	a.panelPainted[index] = width
	a.setPanel(index, false)
	a.schedulePaneSave(pane)
}

func (a *App) commitSeam(which paneDirty) {
	a.schedulePaneSave(which)
	// A resize changes geometry only. Remounting the shell here would reset
	// input measurements and scroll positions on the release frame.
	a.resumePanelAnimation()
	a.updatePanelWidths(a.shellWidth, a.shellReduced)
	a.markShellLayout()
}

// resetPaneRatio puts a seam back at a half-and-half split, the documented
// double-click reset: each side takes half of what the two shared.
func (a *App) resetPaneRatio(which int) {
	columns := a.liveWidths()
	switch which {
	case 0:
		half := (columns.Sidebar + columns.Chat + columns.Right + columns.Files) / 2
		a.sidebarWidth = min(max(half, panelFloors.Sidebar), design.SidebarMax)
		a.schedulePaneSave(paneSidebar)
	case 1:
		half := (columns.Chat + columns.Right) / 2
		a.rightWidth = max(panelFloors.Right, half)
		a.schedulePaneSave(paneRight)
	case 2:
		half := (columns.Right + columns.Files) / 2
		a.filesWidth = min(max(half, panelFloors.Files), design.FilesMax)
		a.schedulePaneSave(paneFiles)
	}
	a.refreshPanelLayout()
}

func (a *App) send(text, delivery string) bool {
	if a.sendBlockReason() != "" {
		return false
	}
	draftText := text
	text = strings.TrimSpace(text)
	if text == "" && len(a.attachments) == 0 && len(a.annotations) == 0 {
		return false
	}
	if strings.TrimSpace(contracts.PlainPrompt(text)) == "/goal" && a.sessionID != "" && len(a.attachments) == 0 && len(a.annotations) == 0 {
		s := a.currentSession()
		if s.Goal == nil && !s.ManagedExecution() && !s.Archived && s.Status != contracts.Working && s.Status != contracts.AwaitingInput && s.RunningSubagents == 0 && !a.goalActions[a.sessionID] {
			a.replaceDraft(a.sessionID, nil, composerDraft{})
			a.openGoalEditor(a.sessionID)
			return true
		}
	}
	cmd := contracts.SendMessage{ProjectID: a.projectID, SessionID: a.sessionID, Text: text, ModelID: a.modelID, ReasoningLevel: a.reasoning, Attachments: append([]contracts.Attachment(nil), a.attachments...)}
	cmd.Annotations = append([]contracts.Annotation(nil), a.annotations...)
	cmd.RequestID = "primary:" + rand.Text()
	busy := a.currentSession().Status == contracts.Working || a.currentSession().Status == contracts.AwaitingInput
	if busy {
		cmd.SetActiveDelivery(a.state, delivery)
	}
	if a.pendingSends == nil {
		a.pendingSends = make(map[string]primaryPendingSend)
	}
	a.pendingSends[a.sessionID] = primaryPendingSend{RequestID: cmd.RequestID, DraftEpoch: a.draftEpoch, StartedAt: time.Now().UTC(), Queued: busy}
	cmd.Checkout = a.composerFooterCheckoutPlan()
	if a.sessionID == "" {
		a.pendingNew = true
		a.pendingNewRequestID = cmd.RequestID
		a.pendingNewEpoch = a.draftEpoch
		a.pendingNewRuns = make(map[string]bool, len(a.state.Runs))
		for _, run := range a.state.Runs {
			a.pendingNewRuns[run.ID] = true
		}
		// The dock clock answers the send key, not the host round trip: the
		// composer starts travelling while the session is still being minted.
		a.launchingNewSession = true
	}
	a.stageLocalSend(cmd, draftText)
	a.dispatchLocalSend(cmd, nil, draftText, true)
	return a.draft == "" && len(a.attachments) == 0 && len(a.annotations) == 0
}

func (a *App) activeTurnSendPreference() *ui.Signal[string] {
	if a.composerSendPreference == nil {
		a.composerSendPreference = ui.NewSignal(a.state.Settings.General.ActiveDelivery(""))
	}
	return a.composerSendPreference
}

func (a *App) syncComposerSendPreference() {
	if a.composerSendPreference != nil {
		a.composerSendPreference.Set(a.state.Settings.General.ActiveDelivery(""))
	}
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

// toggleTerminal opens a terminal tab in the tools workspace. The bottom
// drawer that used to hold a second workbench is gone: terminals live as
// workspace surfaces beside files and changes, so opening one means showing
// the right pane and choosing (or adding) its tab.
func (a *App) toggleTerminal() {
	a.setPanel(1, true)
	a.workspace.OpenSurface("terminal")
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
