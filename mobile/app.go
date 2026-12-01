package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/mobilegate"
)

// appPath and userDataPath let a test point the credential file at a temporary
// directory; the app itself always uses MyGo's per-user data directory.
var appPath = func(name mygo.PathName) (string, error) { return mygo.App.Path(name) }

// sessionFilesFor is how the Files tab reads a conversation's working
// directory. It is a package variable for the same reason appPath is: a screen
// test answers it without a host.
var sessionFilesFor = func(l *link, ctx context.Context, sessionID string) (contracts.SessionFilesResult, error) {
	return l.sessionFiles(ctx, sessionID)
}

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

// app is the whole phone client: one window, one connection, one projection.
// It implements no business behaviour — every conversation, run and tool call
// belongs to the host, and the phone only shows what the host sends.
type app struct {
	win  *mygo.Window
	link *link

	screen      int
	openSession string

	// fileDir is the directory of the open conversation's tree the Files tab
	// shows; "" is the working directory itself.
	fileDir string
	// files is the file tree the Files tab shows, loaded when the tab opens or
	// when the conversation changes and refreshed by hand.
	files filesState

	host  string
	code  string
	draft string
	busy  bool
	// notice is the last error the user has to see. It stays until the next
	// action, so a failed connection does not vanish on the next frame.
	notice string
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
	pendingConnect *connectLink
}

func newApp() *app {
	return &app{
		link:   newLink(),
		frames: mobilegate.NewStats("screen"),
		gate:   newGateRun(),
	}
}

// view is the single build function of the window.
func (a *app) view(c *ui.Context) {
	started := time.Now()
	if a.screen == screenGate {
		// The frame gate is the one screen of its own: it measures what the Go
		// side costs per frame, so it is entered from Settings and leaves with
		// its own "Back", without the destinations under it.
		a.gateView(c)
	} else {
		a.tabView(c)
	}
	a.frames.Observe(time.Since(started))
}

// wide says whether the window has room for the list and the open
// conversation at once. The width comes from the phone's own ruler: WideAt is
// the narrowest window plus the list's column, so the conversation pane is
// never narrower than a portrait phone (tokens.go, layout_test.go).
func (a *app) wide(c *ui.Context) bool {
	width, _ := c.Size()
	return width >= phoneTokens(c.Theme()).WideAt
}

// repaint schedules one build. It is safe to call from any goroutine, which is
// what the link's frame callback does.
func (a *app) repaint() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {})
}

// connect starts a pairing exchange (when a code is typed) or a handshake with
// the token the phone already holds. The network work runs off the UI thread.
func (a *app) connect() {
	if a.busy {
		return
	}
	address := strings.TrimSpace(a.host)
	if address == "" {
		a.notice = a.t("Enter the relay address, for example wss://relay.example:27656#host-id")
		a.repaint()
		return
	}
	code := strings.TrimSpace(a.code)
	a.busy = true
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := a.link.connect(ctx, address, code, deviceName())
		a.win.Update(func() {
			a.busy = false
			if err != nil {
				a.notice = a.describe(err)
				return
			}
			a.code = ""
			// A new link is a new host: the conversation that was open and the
			// tree that was read belong to the one before it.
			a.openSession = ""
			a.files = filesState{}
			a.fileDir = ""
			a.screen = screenSessions
		})
	}()
}

// handleConnectLink fills the connect screen from a link and connects, so a
// phone can be pointed at a host without typing its address on a soft keyboard.
// A link that arrives before the window exists is kept for applyPendingConnect.
func (a *app) handleConnectLink(link connectLink) {
	if a.win == nil {
		a.pendingConnect = &link
		return
	}
	a.win.Update(func() {
		a.host = link.Host
		a.code = link.Code
		a.screen = screenSettings
		a.connect()
	})
}

// applyPendingConnect applies the connect link a cold start delivered before
// the window existed. It runs once the window is ready, when a repaint and the
// connect action have somewhere to go.
func (a *app) applyPendingConnect() {
	if a.pendingConnect == nil {
		return
	}
	link := *a.pendingConnect
	a.pendingConnect = nil
	a.host = link.Host
	a.code = link.Code
	a.screen = screenSettings
	a.connect()
}

func (a *app) disconnect() {
	a.link.stop()
	// A disconnected phone has no host to list, so the file tree it was showing
	// belongs to a link that no longer exists.
	a.files = filesState{}
	a.fileDir = ""
	a.screen = screenSettings
	a.openSession = ""
	a.repaint()
}

// open shows one conversation and points the subscription at it: the host sends
// a conversation's bodies only to a subscriber whose scope names it, so opening
// is also what makes the reply stream onto the screen (link.watch).
func (a *app) open(sessionID string) {
	if sessionID == a.openSession && a.screen == screenTranscript {
		// In the wide layout the open conversation's own row stays tappable;
		// tapping it again asks for the conversation already on screen, and a
		// second subscribe would only churn the link.
		return
	}
	a.openSession = sessionID
	a.screen = screenTranscript
	// The tree belongs to the conversation that was open; another one has its
	// own working directory.
	a.files = filesState{}
	a.fileDir = ""
	a.notice = ""
	a.repaint()
	go func() {
		if err := a.link.watch(sessionID); err != nil {
			if a.win != nil {
				a.win.Update(func() { a.notice = a.describe(err) })
			}
			return
		}
		// 外壳快照只带会话、分组与正文。运行状态、排队、后台任务与计量是懒域，
		// 打开会话时补拉一次，否则状态行与统计行永远没有数据。
		if err := a.link.hydrate(sessionID); err != nil && a.win != nil {
			a.win.Update(func() { a.notice = a.describe(err) })
		}
	}()
}

// back returns to the list and widens the subscription again: the list is about
// every conversation, and its frames carry no bodies.
func (a *app) back() {
	a.screen = screenSessions
	a.repaint()
	go func() {
		if err := a.link.watch(""); err != nil && a.win != nil {
			a.win.Update(func() { a.notice = a.describe(err) })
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

// goTab moves to one of the three destinations. Choosing the destination a
// screen is already under goes back to that destination's first screen — the
// conversation list, never a conversation left open — and widens the
// subscription with it (back).
func (a *app) goTab(tab int) {
	switch tab {
	case tabFiles:
		a.openFiles()
	case tabSettings:
		a.screen = screenSettings
		a.notice = ""
		a.repaint()
	default:
		a.back()
	}
}

// filesState is one conversation's working directory as the Files tab shows it.
type filesState struct {
	// session is the conversation the tree belongs to: an answer that arrives
	// after another one is opened is dropped instead of shown under the wrong
	// name.
	session string
	root    string
	files   []contracts.File
	loaded  bool
	loading bool
	problem string
}

// openFiles shows the Files tab and asks the host for the tree when it holds
// nothing for the open conversation yet.
func (a *app) openFiles() {
	a.screen = screenFiles
	a.fileDir = ""
	a.notice = ""
	a.repaint()
	a.loadFiles(false)
}

// refreshFiles asks the host again: a working directory changes while the
// conversation runs, and the tree on screen is a photograph of one moment.
func (a *app) refreshFiles() { a.loadFiles(true) }

// upFiles goes to the directory above the one on screen.
func (a *app) upFiles() {
	a.fileDir = parentDir(a.fileDir)
	a.repaint()
}

// loadFiles reads the open conversation's working directory. A tree already
// held for that conversation is reused unless force is set: opening the tab
// again should not cost a request.
func (a *app) loadFiles(force bool) {
	sessionID := a.openSession
	if sessionID == "" {
		return
	}
	if !force && a.files.session == sessionID && (a.files.loading || a.files.loaded) {
		return
	}
	a.files = filesState{session: sessionID, loading: true}
	a.repaint()
	read := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		result, err := sessionFilesFor(a.link, ctx, sessionID)
		a.update(func() {
			if a.files.session != sessionID {
				return
			}
			a.files.loading = false
			if err != nil {
				a.files.loaded = false
				a.files.problem = a.describe(err)
				return
			}
			a.files.root, a.files.files = result.Root, result.Files
			a.files.loaded, a.files.problem = true, ""
		})
	}
	if a.win == nil {
		// A headless test builds its screens without a window, so there is no
		// other goroutine to hand the answer to: read it here.
		read()
		return
	}
	go read()
}

// update runs fn where the screens are built: on the window's own goroutine
// when there is a window, and in place in a headless test.
func (a *app) update(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

// create starts a new conversation on the host and opens it. The host creates
// the row: the phone names the request and waits for the conversation the host
// announces (link.createConversation), then enters it like any other.
func (a *app) create() {
	if a.busy {
		return
	}
	a.busy = true
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		id, err := a.link.createConversation(ctx)
		a.win.Update(func() {
			a.busy = false
			if err != nil {
				a.notice = a.describe(err)
				return
			}
			a.open(id)
		})
	}()
}

// stopRun ends the turn the host is running in the open conversation. Only the
// turn ends: the conversation, its transcript and the host's process all stay.
func (a *app) stopRun() {
	sessionID := a.openSession
	if sessionID == "" {
		return
	}
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := a.link.stopRun(ctx, sessionID); err != nil && a.win != nil {
			a.win.Update(func() { a.notice = a.describe(err) })
		}
	}()
}

// send submits the composer's text to the host. The phone stays usable while the
// host runs the turn; the reply arrives as frames.
func (a *app) send() {
	text := strings.TrimSpace(a.draft)
	if text == "" {
		return
	}
	session, ok := a.link.session(a.openSession)
	if !ok {
		a.notice = a.t("This conversation is no longer on the host")
		a.repaint()
		return
	}
	a.draft = ""
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := a.link.send(ctx, session.ID, text, session); err != nil {
			a.win.Update(func() {
				a.notice = a.describe(err)
				a.draft = text
			})
		}
	}()
}

// startGate begins one frame-gate run: a fixed workload folded and projected on
// every frame for gateDuration, graded against mobilegate.WorkBudget. The display's own
// frame times come from scripts/mobile-frame-gate; this run is the Go side.
func (a *app) startGate() {
	a.gate.start()
	a.repaint()
}

func (a *app) gateView(c *ui.Context) {
	if a.gate.running {
		a.gate.step()
		if a.gate.running {
			c.AnimationFrame()
		}
	}
	if report := a.gate.lastReport; report != "" {
		a.notice = report
	}
	a.paintGate(c)
}

// deviceName is what the host shows in its device list.
func deviceName() string { return "GCode on " + productName() }

// gateRun is one measured run of the client's own frame work.
type gateRun struct {
	stats      *mobilegate.Stats
	mirror     *mirror
	frames     int
	started    time.Time
	running    bool
	lastReport string
}

// gateDuration is how long one run lasts: long enough for a few hundred frames
// on a 60 Hz display, short enough to sit through.
const gateDuration = 15 * time.Second

// gateMessages is the conversation the run projects on every frame: a long
// enough history that the projection is the work it is on a real one.
const gateMessages = 200

func newGateRun() *gateRun { return &gateRun{stats: mobilegate.NewStats("gate")} }

func (g *gateRun) start() {
	g.stats.Reset()
	g.frames = 0
	g.mirror = syntheticMirror(gateMessages)
	g.started = time.Now()
	g.running = true
	g.lastReport = ""
}

// step folds and projects one frame of the workload and records what it cost.
func (g *gateRun) step() {
	if !g.running {
		return
	}
	started := time.Now()
	// One streamed delta per frame and one whole-message replacement now and
	// then: the two shapes a host sends while a reply is being written.
	g.apply(contracts.Event{Kind: "message.delta", SessionID: "gate", MessageID: "gate-1", BlockKind: "text", Text: " x"})
	if g.frames%30 == 0 {
		replace := g.mirror.state.Messages["gate"][0]
		g.apply(contracts.Event{Kind: "message.changed", SessionID: "gate", Message: &replace})
	}
	sessionRows(g.mirror.state)
	transcriptRows(g.mirror.state.Messages["gate"])
	g.frames++
	g.stats.Observe(time.Since(started))
	if time.Since(g.started) < gateDuration {
		return
	}
	g.running = false
	ok, worst := g.stats.Verdict()
	verdict := "fail"
	if ok {
		verdict = "pass"
	}
	g.lastReport = fmt.Sprintf("%s, %d frames, p99 %s, budget %s", verdict, g.stats.Count(), roundMicro(worst), roundMicro(mobilegate.WorkBudget))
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
