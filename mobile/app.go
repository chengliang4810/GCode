package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/mobilegate"
	"gcode/internal/mobileqrscan"
)

// appPath and userDataPath let a test point the credential file at a temporary
// directory; the app itself always uses MyGo's per-user data directory.
var appPath = func(name mygo.PathName) (string, error) { return mygo.App.Path(name) }

const userDataPath = mygo.PathUserData

// Screens of the phone client. The first three are the destinations of the
// bottom navigation; the frame gate is a sub-screen of Settings, which is where
// its entry lives.
const (
	screenSessions = iota
	screenTranscript
	screenFiles
	screenSettings
	screenGate
)

// The bottom navigation's destinations, in the order they are drawn.
const (
	tabConversations = iota
	tabFiles
	tabSettings
)

// app is the whole phone client: one window and one selected host projection.
// It implements no business behaviour — every conversation, run and tool call
// belongs to the host, and the phone only shows what the host sends.
type mobileRoute struct {
	screen, fontPercent    int
	host, project, session string
	drafting, finding      bool
}

type app struct {
	planReview          *mobilePlanReview
	goalReview          *mobileGoalReview
	hostRevision        *ui.Signal[uint64]
	route               *ui.Signal[mobileRoute]
	scanPairingCode     func(context.Context, mobileqrscan.Labels) (string, error)
	scanningPairingCode bool
	win                 *mygo.Window
	link                *link
	phone               phoneUI
	bindings            bindings
	presence            devicePresence
	home                homeState
	notifications       mobileNotifications
	keepalive           keepalive

	screen        int
	drafting      bool
	openSession   string
	deviceAddress string
	navigation    map[string]*deviceNavigation

	projectID    string
	projectQuery *ui.Signal[string]
	newProject   *ui.Signal[*projectPicker]
	compactMode  bool

	fileViewState      *ui.Signal[fileScreenState]
	fileProjectID      string
	fileDir            string
	files              filesState
	filePreview        filePreviewState
	fileTerminal       *fileTerminal
	fileRequestID      uint64
	cancelFile         context.CancelFunc
	workspace          sessionWorkspace
	chatPanel          conversationPanelState
	chatPanelOpen      *ui.Signal[bool]
	chatPanelRevision  *ui.Signal[uint64]
	find               conversationFindState
	search             conversationSearchState
	actionState        chatActionState
	replySource        replySourcePanel
	replySourceOpen    *ui.Signal[bool]
	loopback           *ui.Signal[*loopbackPreviewPanel]
	hostFile           *ui.Signal[*hostFilePanel]
	attachmentPreviews map[string]attachmentPreview

	host                      string
	code                      string
	relayPassword             string
	inviteAddress, inviteName string
	busy                      bool
	// outbox holds messages written while the link was not live. They are sent
	// in order once it is; a person should not have to press send again.
	outbox     []outgoing
	outboxBusy bool
	// notice is the last error the user has to see. It stays until the next
	// action, so a failed connection does not vanish on the next frame.
	notice       string
	noticeSignal *ui.Signal[string]
	// language is the catalog i18n.In reads: the language the app shows, chosen
	// once at startup so a test can build a screen without a running app.
	language string

	// frames records what each screen costs the Go side to build, which is the
	// half of the frame gate a desktop can measure (framestats.go).
	frames *mobilegate.Stats
	gate   *gateRun
	// pendingGate is set when a cold start opens gcode://framegate before the
	// window exists.
	pendingGate bool
	// pendingConnect is a gcode://connect link that arrived before the window
	// existed, kept until the connect screen can be filled in.
	pendingConnect *contracts.ConnectLink
}

func newApp() *app {
	return &app{
		link:              newLink(),
		newProject:        ui.NewSignal[*projectPicker](nil),
		hostRevision:      ui.NewSignal(uint64(0)),
		route:             ui.NewSignal(mobileRoute{}),
		loopback:          ui.NewSignal[*loopbackPreviewPanel](nil),
		hostFile:          ui.NewSignal[*hostFilePanel](nil),
		workspace:         sessionWorkspace{open: ui.NewSignal(false), revision: ui.NewSignal(uint64(0))},
		phone:             phoneUI{panel: ui.NewSignal(panelPick), panelOpen: ui.NewSignal(false)},
		projectQuery:      ui.NewSignal(""),
		replySourceOpen:   ui.NewSignal(false),
		chatPanelOpen:     ui.NewSignal(false),
		chatPanelRevision: ui.NewSignal(uint64(0)),
		frames:            mobilegate.NewStats("screen"),
		gate:              newGateRun(),
		keepalive:         newKeepalive(),
	}
}

// view is the single build function of the window.
func (a *app) view() {
	a.syncRoute()
	c := ui.Current()
	type layout struct {
		route     mobileRoute
		theme     *ui.Theme
		wide      bool
		short     bool
		textScale float32
	}
	ui.DynamicOn(func() layout {
		theme := c.Theme()
		size := c.Size().Get()
		return layout{a.route.Get(), theme, size.Width >= phoneTokens(theme).WideAt, size.Height <= 400, c.Preferences().TextScale}
	}, func(_ layout) { a.routeView() })
}

func (a *app) feedbackUpdates() *ui.Signal[string] {
	if a.noticeSignal == nil {
		a.noticeSignal = ui.NewSignal(a.notice)
	}
	return a.noticeSignal
}

func (a *app) syncRoute() {
	if a.noticeSignal != nil {
		a.noticeSignal.Set(a.notice)
	}
	if form := &a.notifications.question; form.sessionID != "" &&
		(a.screen != screenTranscript || a.openSession != form.sessionID) {
		form.reset("")
	}
	if work := &a.workspace; work.owner != nil &&
		(work.owner != a.link || work.sessionID != a.openSession || a.screen != screenTranscript) {
		work.open.Set(false)
		work.cancelPending()
		*work = sessionWorkspace{open: work.open, revision: work.revision, requestID: work.requestID}
	}
	if source := &a.replySource; source.owner != nil &&
		(source.owner != a.link || source.sessionID != a.openSession || a.screen != screenTranscript) {
		a.replySourceOpen.Set(false)
		*source = replySourcePanel{}
	}
	if a.search.open != nil && (a.search.owner != a.link || a.tab() != tabConversations || !a.link.canSearchConversations()) {
		a.search.open.Set(false)
	}
	if panel := &a.chatPanel; a.chatPanelOpen.Peek() {
		active := a.screen == screenTranscript && panel.sessionID == a.openSession
		if panel.owner != a.link || !(active || a.isDraftComposer()) {
			a.chatPanelOpen.Set(false)
		}
	}
	if preview := a.loopback.Peek(); preview != nil && !a.ownsLoopbackPreview(preview) {
		preview.cancel()
		a.loopback.Set(nil)
	}
	if file := a.hostFile.Peek(); file != nil && !a.ownsHostFile(file) {
		file.stop()
		a.hostFile.Set(nil)
	}
	if a.actionState.sheet != nil {
		state := a.chatActions()
		if panel := state.sheet.Peek(); panel != nil && panel.open.Peek() {
			if a.screen != screenTranscript || state.sessionID == "" ||
				panel.kind == chatQueue && len(a.link.conversationQueueRows(state.sessionID)) == 0 {
				panel.open.Set(false)
			}
		}
	}
	a.route.Set(mobileRoute{
		screen: a.screen, host: a.deviceAddress, project: a.projectID, session: a.openSession,
		drafting: a.drafting, finding: a.conversationFindOpen(), fontPercent: a.fontPercent(),
	})
}

func (a *app) routeView() {
	started := time.Now()
	if a.find.owner != nil && !a.conversationFindOpen() {
		a.find = conversationFindState{}
	}
	ui.Show(func() bool {
		return a.systemBackAvailable() && !a.conversationActionSheetOpen()
	}, func() {
		ui.Shortcut(0, ui.KeyBack, a.handleSystemBack)
		if a.conversationFindOpen() {
			ui.Shortcut(0, ui.KeyEscape, a.closeConversationFind)
		}
	})
	if a.screen == screenGate {
		// The frame gate is the one screen of its own: it measures what the Go
		// side costs per frame, so it is entered from Settings and leaves with
		// its own "Back", without the destinations under it.
		a.gateView()
	} else {
		a.tabView()
	}
	a.frames.Observe(time.Since(started))
}

// systemBackAvailable reports whether the phone has an in-app level to leave.
// DialogBase handles open sheets first through Escape, which Android sends
// before the Back key; the window shortcut below is therefore only registered
// for the page levels that do not have an overlay on top.
func (a *app) systemBackAvailable() bool {
	if a.phone.panelOpen.Get() || a.chatPanelOpen.Get() || a.workspace.open.Get() || a.replySourceOpen.Get() || a.loopback.Get() != nil || a.newProject.Get() != nil || a.draftTargetSheetOpen() || sheetOpen(a.notifications.question.open) {
		return false
	}
	switch a.screen {
	case screenTranscript, screenGate:
		return true
	case screenSessions:
		return a.projectID != ""
	case screenFiles:
		return a.fileProjectID != ""
	default:
		return false
	}
}

// handleSystemBack mirrors the visible Back controls for pages without a
// native sheet. The root destinations intentionally do nothing: MyGo then
// reports Android's default behavior, which leaves the activity.
func (a *app) handleSystemBack() {
	if a.conversationFindOpen() {
		a.closeConversationFind()
		return
	}
	switch a.screen {
	case screenTranscript:
		a.backFromConversation()
	case screenGate:
		a.screen = screenSettings
		a.repaint()
	case screenSessions:
		a.closeProject()
	case screenFiles:
		if a.fileTerminal != nil && a.fileTerminal.visible {
			a.hideFileTerminal()
			return
		}
		a.upFiles()
	}
}

// wide says whether the window has room for the list and the open
// conversation at once. The width comes from the phone's own ruler: WideAt is
// the narrowest window plus the list's column, so the conversation pane is
// never narrower than a portrait phone (tokens.go, layout_test.go).
func (a *app) wide() bool {
	c := ui.Current()
	return ui.Untrack(c.Size().Get).Width >= phoneTokens(ui.Untrack(c.Theme)).WideAt
}

// repaint schedules one build. It is safe to call from any goroutine, which is
// what the link's frame callback does.
func (a *app) repaint() {
	a.update(func() {})
}

// handleConnectLink fills the connect screen from a link, so a
// phone can be pointed at a host without typing its address on a soft keyboard.
// A link that arrives before the window exists is kept for applyPendingConnect.
func (a *app) handleConnectLink(link contracts.ConnectLink) {
	if a.win == nil {
		a.pendingConnect = &link
		return
	}
	a.win.Update(func() {
		a.pendingConnect = &link
		a.applyPendingConnect()
	})
}

// applyPendingConnect applies the connect link a cold start delivered before
// the window existed. It runs once the window is ready, when a repaint and the
// connect action have somewhere to go.
func (a *app) applyPendingConnect() {
	if a.pendingConnect == nil || a.busy {
		return
	}
	link := *a.pendingConnect
	a.pendingConnect = nil
	a.host, a.code, a.relayPassword = link.Host, link.Code, ""
	a.screen = screenSessions
	a.inviteAddress, a.inviteName = link.Host, link.Name
	a.showPanel(panelPair)
	a.refreshPairing()
}

// open shows one conversation and points the subscription at it: the host sends
// a conversation's bodies only to a subscriber whose scope names it, so opening
// is also what makes the reply stream onto the screen (link.watch).
func (a *app) open(sessionID string) {
	if session, ok := a.link.session(sessionID); ok && session.SideChat {
		return
	}
	if sessionID == a.openSession && a.screen == screenTranscript && !a.drafting {
		// In the wide layout the open conversation's own row stays tappable;
		// tapping it again asks for the conversation already on screen, and a
		// second subscribe would only churn the link.
		return
	}
	a.drafting = false
	a.openSession = sessionID
	a.deviceNavigation().resumeDraft = false
	a.deviceNavigation().resumeSession = sessionID
	a.screen = screenTranscript
	a.notice = ""
	a.repaint()
	l := a.link
	watch := l.prepareWatch(sessionID, 0)
	go func() {
		err := watch()
		if err == nil {
			err = l.hydrate(sessionID)
		}
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err = l.markSessionRead(ctx, sessionID)
		}
		if err != nil && a.win != nil {
			a.win.Update(func() {
				if a.link == l && a.openSession == sessionID && a.screen == screenTranscript {
					a.notice = a.describe(err)
				}
			})
		}
	}()
}

// back returns to the list and widens the subscription again: the list is about
// every conversation, and its frames carry no bodies.
func (a *app) back() {
	if a.drafting {
		a.openSession = ""
	}
	a.drafting = false
	a.deviceNavigation().resumeDraft = false
	a.deviceNavigation().resumeSession = ""
	a.screen = screenSessions
	a.repaint()
	l := a.link
	watch := l.prepareWatch("", 0)
	go func() {
		if err := watch(); err != nil && a.win != nil {
			a.win.Update(func() {
				if a.link == l && a.screen == screenSessions {
					a.notice = a.describe(err)
				}
			})
		}
	}()
}

// tab is the destination of the bottom navigation the current screen belongs
// to. A conversation is the first destination's, and the frame gate is a
// sub-screen of Settings.
func (a *app) tab() int {
	switch a.screen {
	case screenFiles:
		return tabFiles
	case screenSettings, screenGate:
		return tabSettings
	}
	return tabConversations
}

// Returning from a different tab resumes the conversation. The Back control
// takes the reader to the conversation list.
func (a *app) goTab(tab int) {
	switch tab {
	case tabFiles:
		a.openFiles()
	case tabSettings:
		a.screen = screenSettings
		a.refreshDevicePresence()
		a.refreshKeepalive()
		a.notice = ""
		a.repaint()
	default:
		if a.tab() != tabConversations && a.resumeConversation() {
			return
		}
		if a.screen == screenSessions && a.projectID != "" {
			a.closeProject()
			return
		}
		a.back()
	}
}

func (a *app) resumeConversation() bool {
	navigation := a.deviceNavigation()
	if navigation.resumeDraft {
		a.drafting, a.openSession, a.screen = true, "", screenTranscript
		a.repaint()
		return true
	}
	id := navigation.resumeSession
	if id == "" {
		return false
	}
	if session, exists := a.link.session(id); !exists || session.SideChat {
		return false
	}
	a.open(id)
	return true
}

// update runs fn where the screens are built: on the window's own goroutine
// when there is a window, and in place in a headless test.
func (a *app) update(fn func()) {
	apply := func() {
		fn()
		a.syncFilesView()
		a.syncRoute()
	}
	if a.win == nil {
		apply()
		return
	}
	a.win.Update(apply)
}

func (a *app) create() {
	a.createForProject(a.projectID)
}

func (a *app) createForProject(projectID string) {
	if a.busy {
		return
	}
	if projectID == unassignedProjectID {
		projectID = ""
	}
	navigation := a.deviceNavigation()
	if !navigation.newChat.submitting {
		navigation.newChat.setProject(projectID)
	}
	navigation.newChat.swipeReturnSession = ""
	navigation.resumeDraft, navigation.resumeSession = true, ""
	a.drafting, a.openSession, a.screen = true, "", screenTranscript
	a.notice = ""
	a.repaint()
	l := a.link
	watch := l.prepareWatch("", 0)
	go func() { _ = watch() }()
}

// stopRun ends the turn the host is running in the open conversation. Only the
// turn ends: the conversation, its transcript and the host's process all stay.
func (a *app) stopRun() {
	sessionID := a.openSession
	if sessionID == "" {
		return
	}
	a.notice = ""
	l := a.link
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := l.stopRun(ctx, sessionID); err != nil && a.win != nil {
			a.update(func() {
				if a.link == l && a.openSession == sessionID {
					a.notice = a.describe(err)
				}
			})
		}
	}()
}

// send submits the composer's text to the host. The phone stays usable while the
// host runs the turn; the reply arrives as frames.
func (a *app) send() {
	if a.currentComposerMetadata().missingModel {
		return
	}
	if a.drafting {
		a.sendDraft()
		return
	}
	view := a.composerPosition()
	draft := view.draftSignal().Peek()
	text := strings.TrimSpace(draft)
	attachments := view.attachments
	if view.pickingAttachments || view.sendingAttachments || (text == "" && len(attachments) == 0) {
		return
	}
	l := a.link
	session, ok := l.session(a.openSession)
	if !ok {
		a.notice = a.t("This conversation is no longer on the host")
		a.repaint()
		return
	}
	request := contracts.SendRequest{
		SessionID: session.ID, RequestID: "mobile:" + rand.Text(), ProjectID: session.ProjectID,
		Text: text, DeviceID: session.DeviceID, Branch: session.Branch, Attachments: attachments,
	}
	view.draftSignal().Set("")
	view.attachments = nil
	view.sendingAttachments = len(attachments) > 0
	view.composerChanged()
	a.notice = ""
	a.repaint()
	if !l.connected() {
		// A message written during a blip is kept, not refused: the link is
		// already retrying, and the person should not have to send it again.
		view.sendingAttachments = false
		view.composerChanged()
		a.enqueueOutgoing(outgoing{address: a.deviceAddress, send: request})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := l.sendRequest(ctx, request)
		a.update(func() {
			defer view.composerChanged()
			view.sendingAttachments = false
			if err != nil {
				if l.connected() {
					// The host answered and refused: this is not a blip, and the
					// message goes back where it was written instead of being
					// retried silently.
					if view.draftSignal().Peek() == "" {
						view.draftSignal().Set(draft)
					}
					view.attachments = append(attachments, view.attachments...)
					if a.link == l && a.openSession == session.ID {
						a.notice = a.describe(err)
					}
					return
				}
				// The link fell while the request was in flight. Hold the
				// message so it leaves when the stream is back.
				a.enqueueOutgoing(outgoing{address: a.deviceAddress, send: request})
			}
		})
	}()
}

// startGate begins one frame-gate run: a fixed workload folded and projected on
// every frame for gateDuration, graded against mobilegate.WorkBudget. The display's own
// frame times come from scripts/mobile-frame-gate; this run is the Go side.
func (a *app) startGate() {
	a.gate.start()
	a.repaint()
}

func (a *app) gateView() {
	gate := a.gate
	loop := ui.OnFrame(func(ui.Frame) bool {
		gate.step()
		if report := gate.lastReport; report != "" {
			a.notice = report
		}
		return gate.running.Peek()
	})
	if !gate.running.Peek() {
		loop.Stop()
	}
	ui.Watch(gate.running.Get, func(running, _ bool) {
		if running {
			loop.Start()
		} else {
			loop.Stop()
		}
	})
	a.paintGate()
}

// deviceName is what the host shows in its device list.
func deviceName() string { return "GCode on " + productName() }

// gateRun is one measured run of the client's own frame work.
type gateRun struct {
	stats      *mobilegate.Stats
	mirror     *mirror
	frames     int
	started    time.Time
	running    *ui.Signal[bool]
	samples    *ui.Signal[int]
	lastReport string
}

// gateDuration is how long one run lasts: long enough for a few hundred frames
// on a 60 Hz display, short enough to sit through.
const gateDuration = 15 * time.Second

// gateMessages is the conversation the run projects on every frame: a long
// enough history that the projection is the work it is on a real one.
const gateMessages = 200

func newGateRun() *gateRun {
	return &gateRun{stats: mobilegate.NewStats("gate"), running: ui.NewSignal(false), samples: ui.NewSignal(0)}
}

func (g *gateRun) start() {
	g.stats.Reset()
	g.frames = 0
	g.mirror = syntheticMirror(gateMessages)
	g.started = time.Now()
	g.lastReport = ""
	g.samples.Set(0)
	g.running.Set(true)
}

// step folds and projects one frame of the workload and records what it cost.
func (g *gateRun) step() {
	if !g.running.Peek() {
		return
	}
	started := time.Now()
	// One streamed delta per frame and one whole-message replacement now and
	// then: the two shapes a host sends while a reply is being written.
	g.apply(contracts.Event{Kind: contracts.EventMessageDelta, SessionID: "gate", MessageID: "gate-1", BlockKind: "text", Text: " x"})
	if g.frames%30 == 0 {
		replace := g.mirror.state.Messages["gate"][0]
		g.apply(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: "gate", Message: &replace})
	}
	sessionRows(g.mirror.state)
	transcriptRows(g.mirror.state.Messages["gate"], false)
	g.frames++
	g.stats.Observe(time.Since(started))
	g.samples.Set(g.stats.Count())
	if time.Since(g.started) < gateDuration {
		return
	}
	ok, worst := g.stats.Verdict()
	verdict := "fail"
	if ok {
		verdict = "pass"
	}
	g.lastReport = fmt.Sprintf("%s, %d frames, p99 %s, budget %s", verdict, g.stats.Count(), roundMicro(worst), roundMicro(mobilegate.WorkBudget))
	g.running.Set(false)
	log.Printf("frame gate: frames=%d p50=%s p99=%s budget=%s verdict=%s",
		g.stats.Count(), roundMicro(g.stats.Percentile(0.5)), roundMicro(worst), roundMicro(mobilegate.WorkBudget), verdict)
}

func (g *gateRun) apply(event contracts.Event) {
	if _, err := g.mirror.apply(event); err != nil {
		log.Printf("frame gate: %v", err)
	}
}

func roundMicro(d time.Duration) time.Duration { return d.Round(time.Microsecond) }

// syntheticMirror builds the conversation the gate measures, shaped like a real
// one: a long history of short replies.
func syntheticMirror(count int) *mirror {
	state := contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "gate", Title: "Frame gate", ModelID: "gate-model", UpdatedAt: time.Now(),
	}}}
	messages := make([]contracts.Message, 0, count)
	for i := range count {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		messages = append(messages, contracts.Message{
			ID:        fmt.Sprintf("gate-%d", i),
			SessionID: "gate",
			Role:      role,
			CreatedAt: time.Now(),
			Blocks: []contracts.Block{{
				ID:   fmt.Sprintf("gate-%d-text", i),
				Kind: "text",
				Text: "A reply of the length a phone shows while a turn streams.",
			}},
		})
	}
	state.Messages = map[string][]contracts.Message{"gate": messages}
	m := newMirror()
	m.state = state
	return m
}

func productName() string {
	if name := mygo.App.Name(); name != "" {
		return name
	}
	return "GCode"
}

// appVersion is the version this package was built with. A bare `go build` of
// the package carries none, and a screen that cannot name its build should say
// so rather than show an empty line or a zero. It is read once: the build does
// not change under a running app.
var appVersion = sync.OnceValue(func() string {
	if version := mygo.App.Version(); version != "" {
		return version
	}
	return "—"
})
