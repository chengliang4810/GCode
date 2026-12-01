package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

// linkPhase is what the phone is doing with its host.
type linkPhase int

const (
	// phaseIdle: the phone holds no connection, either because it never
	// connected or because the user left.
	phaseIdle linkPhase = iota
	// phaseConnecting: a pairing exchange or a handshake is in flight.
	phaseConnecting
	// phaseLive: the subscription is running and frames are arriving.
	phaseLive
	// phaseLost: a connection that worked went away; retrying is the user's call.
	phaseLost
)

func (p linkPhase) String() string {
	switch p {
	case phaseConnecting:
		return "Connecting"
	case phaseLive:
		return "Connected"
	case phaseLost:
		return "Disconnected"
	default:
		return "Not connected"
	}
}

// credentials are what the phone keeps between runs: where the host is and the
// device token pairing issued. Business state is never written here — sessions,
// runs, messages and settings stay on the host, which owns them.
type credentials struct {
	Host  string `json:"host"`
	Token string `json:"token"`
	Name  string `json:"name,omitempty"`
	// HostID is the identity the address named when the phone paired. A relay
	// address carries it in the fragment; storing it lets a phone recognise its
	// host after the address changes from a direct one to a relay one.
	HostID string `json:"hostID,omitempty"`
}

// link owns the one connection the phone has to its host. Frames are folded on
// the reading goroutine and read by the UI under the same mutex; the UI never
// blocks on the network.
type link struct {
	mu     sync.Mutex
	client *remote.Client
	// conn cancels every request and stream of the connection; stop uses it.
	conn context.Context
	// cancel ends the connection.
	cancel context.CancelFunc
	// stream cancels the current subscription when the scope changes.
	stream context.CancelFunc
	// scope is the conversation the current subscription is scoped to; empty
	// means the list, which carries no conversation bodies.
	scope []string
	phase linkPhase
	// problem is the last failure the screen should show, kept as the error
	// itself so the screen can phrase it (failure.go) instead of printing
	// whatever the transport happened to write.
	problem error
	device  string
	host    string
	token   string
	mirror  *mirror
	frames  int
	// createWait is the conversation a create in flight is waiting for. The host
	// writes the request id onto the new row (Session.CreationRequestID), which
	// is how the frame announcing it is recognised without carrying the request
	// id itself.
	createWait *createWait
	// changed is called after every frame that changed the projection, from the
	// reading goroutine. It only schedules a repaint; it never touches UI state.
	changed func()
}

// createWait is one conversation.create request the reading goroutine answers
// when the host's row appears with its request id.
type createWait struct {
	requestID string
	result    chan createResult
}

// createResult is what the reading goroutine hands back to a create in flight.
type createResult struct {
	sessionID string
	err       error
}

func newLink() *link {
	return &link{mirror: newMirror()}
}

func (l *link) onChanged(fn func()) {
	l.mu.Lock()
	l.changed = fn
	l.mu.Unlock()
}

// phaseOf reports the connection state and the last problem, for the screen.
func (l *link) state() (linkPhase, error, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phase, l.problem, l.frames
}

// connected reports whether this phone holds a live link to a host, which is
// what the Settings tab's "Disconnect" can act on.
func (l *link) connected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phase == phaseLive
}

// hostLabel is the stable name of the host this phone is connected to: the id a
// relay address names, or the host name of a direct address. A phone talks to
// exactly one host per connection, so the screens have to say which one it is
// somewhere the person can see without opening the address field.
func (l *link) hostLabel() string {
	l.mu.Lock()
	address := l.host
	l.mu.Unlock()
	if _, hostID := splitFragment(address); hostID != "" {
		return hostID
	}
	if name, err := hostName(address); err == nil && name != "" {
		return name
	}
	return address
}

// sessions projects the conversation list from the held state.
func (l *link) sessions() []sessionRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return sessionRows(l.mirror.state)
}

// transcript projects one conversation's newest messages.
func (l *link) transcript(sessionID string) []transcriptRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	return transcriptRows(l.mirror.state.Messages[sessionID])
}

// runState reports whether the host is running a turn in one conversation and
// whether it is already cancelling it, which is what the transcript's stop
// entry shows and why a second request is not sent.
func (l *link) runState(sessionID string) (running, stopping bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch activeRunStatus(l.mirror.state, sessionID) {
	case contracts.RunStatusRunning:
		return true, false
	case contracts.RunStatusStopping:
		return true, true
	}
	return false, false
}

// conversationStatus is what the open conversation says about itself: whether
// the host is still working and since when, what the last turn took, and what
// waits behind it. Three of the four domains behind it are lazy — the shell
// snapshot carries none of them — so a phone reads them when a conversation is
// opened (hydrate) and a missing value leaves its line out instead of showing a
// zero that reads as a real measurement.
type conversationStatus struct {
	Running     bool
	Stopping    bool
	Since       time.Time
	Duration    time.Duration
	Tokens      int
	TokensKnown bool
	Speed       float64
	SpeedKnown  bool
	Queue       []contracts.QueuedMessage
	Background  []contracts.BackgroundTask
}

// status projects the open conversation's own lines from the held state.
func (l *link) status(sessionID string) conversationStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return conversationStatusOf(l.mirror.state, sessionID)
}

func conversationStatusOf(state contracts.Snapshot, sessionID string) conversationStatus {
	var status conversationStatus
	for _, run := range state.Runs {
		if run.SessionID != sessionID {
			continue
		}
		if run.Status != contracts.RunStatusRunning && run.Status != contracts.RunStatusStopping {
			continue
		}
		if !status.Running || run.StartedAt.After(status.Since) {
			status.Running = true
			status.Stopping = run.Status == contracts.RunStatusStopping
			status.Since = run.StartedAt
		}
	}
	// The metrics of the last turn are the only ones a phone reports: an earlier
	// turn's speed belongs to an answer that is already off the screen.
	messages := state.Messages[sessionID]
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if message.Role != "assistant" {
			continue
		}
		status.Duration = time.Duration(message.DurationMS) * time.Millisecond
		if tokens := message.Usage.InputTokens + message.Usage.OutputTokens; tokens > 0 {
			status.Tokens, status.TokensKnown = tokens, true
		}
		if metrics, ok := state.Metrics[sessionID]; ok {
			if turn, ok := metrics.OwnTurns[message.TurnID]; ok {
				status.TokensKnown = status.TokensKnown || turn.Totals.Requests > 0
				if status.Tokens == 0 {
					status.Tokens = int(turn.Totals.Input + turn.Totals.Output)
				}
				if speed, known := turn.Totals.TokensPerSecond(); known {
					status.Speed, status.SpeedKnown = speed, true
				}
			}
		}
		break
	}
	for _, queued := range state.Queue {
		if queued.SessionID == sessionID {
			status.Queue = append(status.Queue, queued)
		}
	}
	for _, task := range state.BackgroundTasks {
		if task.SessionID != sessionID || task.Status != "running" {
			continue
		}
		status.Background = append(status.Background, task)
	}
	return status
}

// hydrate reads the lazy domains the open conversation's screen needs. It talks
// to the host, so callers run it off the UI thread; a domain that cannot be read
// leaves its line out rather than failing the screen.
func (l *link) hydrate(sessionID string) error {
	l.mu.Lock()
	client, conn := l.client, l.conn
	l.mu.Unlock()
	if client == nil || conn == nil {
		return nil
	}
	var firstErr error
	for _, domain := range lazyDomains {
		reply, err := client.State(conn, string(domain), sessionID)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		l.mu.Lock()
		if l.client == client {
			if err := l.mirror.adoptDomain(contracts.PatchDomain(reply.Domain), reply.Value); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		l.mu.Unlock()
	}
	l.notify()
	return firstErr
}

// watch points the subscription at one conversation, or at the list when
// sessionID is empty. The host sends conversation bodies only to a subscriber
// whose scope names them, and drops them from every other frame, so this is what
// makes a reply arrive on the screen while the host runs instead of only after
// the conversation is read again. The new subscription's first snapshot is
// authoritative for the sessions it names, and frames from the stream this call
// replaced can no longer change anything the person is looking at.
//
// It talks to the host, so callers run it off the UI thread.
func (l *link) watch(sessionID string) error {
	l.mu.Lock()
	client, conn, previous := l.client, l.conn, l.stream
	l.stream = nil
	l.mu.Unlock()
	if previous != nil {
		previous()
	}
	if client == nil || conn == nil {
		return fail("Not connected to a host.")
	}
	var scope []string
	if sessionID != "" {
		scope = []string{sessionID}
	}
	ctx, cancel := context.WithCancel(conn)
	events, err := client.Subscribe(ctx, scope...)
	if err != nil {
		cancel()
		return err
	}
	l.mu.Lock()
	if l.client != client {
		l.mu.Unlock()
		cancel()
		return fail("The connection ended while the conversation was opening.")
	}
	l.stream = cancel
	l.scope = scope
	l.mu.Unlock()
	go l.read(ctx, events)
	return nil
}

// reopen re-enters the conversation the screen is showing after the client's own
// reconnect loop re-established the stream. That loop keeps the scope in the
// request, but a rebuilt connection starts a new subscription, and the host only
// carries a conversation's bodies while that subscriber is the reason it holds
// them: the previous subscription's release can unload them
// (internal/engine/session_views.go, evictSessionLocked). Opening the
// conversation again is what makes the host load them and send them.
//
// It runs off the reading goroutine: watch replaces the stream it was called
// from, and the old reader exits through its own cancellation.
func (l *link) reopen() {
	l.mu.Lock()
	scope := slices.Clone(l.scope)
	stream := l.stream
	l.mu.Unlock()
	if len(scope) == 0 || stream == nil {
		return
	}
	go func() {
		if err := l.watch(scope[0]); err != nil {
			l.mu.Lock()
			l.problem = err
			l.mu.Unlock()
			l.notify()
		}
	}()
}

// connect pairs when a code is given and otherwise uses the token the phone
// already holds. It returns once the first screen is available; the
// subscription then runs in the background until stop.
func (l *link) connect(ctx context.Context, address, code, deviceName string) error {
	l.mu.Lock()
	if l.phase == phaseConnecting {
		l.mu.Unlock()
		return fail("A connection attempt is already running.")
	}
	l.phase = phaseConnecting
	l.problem = nil
	l.mu.Unlock()
	l.notify()

	client, token, err := l.open(ctx, address, code, deviceName)
	if err != nil {
		l.fail(err)
		return err
	}
	shell, err := l.firstScreen(ctx, client)
	if err != nil {
		l.fail(err)
		_ = client.Close()
		return err
	}
	conn, cancel := context.WithCancel(context.Background())
	l.mu.Lock()
	l.client = client
	l.conn = conn
	l.cancel = cancel
	l.host = address
	l.token = token
	l.phase = phaseConnecting
	l.mirror.adoptShell(shell)
	l.mu.Unlock()
	l.notify()

	// The list comes first: the phone shows conversations before it opens one,
	// and a conversation subscription starts when one is opened.
	if err := l.watch(""); err != nil {
		l.mu.Lock()
		l.client, l.conn, l.cancel = nil, nil, nil
		l.mu.Unlock()
		cancel()
		l.fail(err)
		_ = client.Close()
		return err
	}
	l.mu.Lock()
	l.phase = phaseLive
	l.mu.Unlock()
	l.notify()
	return nil
}

// firstScreen is the state the phone shows before the subscription starts. A
// host holding many conversations cannot fit even the conversation list in a
// shell snapshot: it answers ErrShellOverBudget and names the full snapshot as
// the fallback, which is what the phone takes. Neither shape carries every
// conversation's body, and it does not have to: the bodies arrive with the
// conversation subscription that opening one starts (watch).
func (l *link) firstScreen(ctx context.Context, client *remote.Client) (contracts.ShellSnapshot, error) {
	shell, err := client.Shell(ctx)
	if err == nil {
		return shell, nil
	}
	if !errors.Is(err, contracts.ErrShellOverBudget) {
		return contracts.ShellSnapshot{}, err
	}
	snapshot, err := client.Snapshot(ctx)
	if err != nil {
		return contracts.ShellSnapshot{}, err
	}
	return contracts.ShellSnapshot{
		SchemaVersion: snapshot.SchemaVersion,
		Revision:      snapshot.Revision,
		Sessions:      snapshot.Sessions,
		SessionGroups: snapshot.SessionGroups,
	}, nil
}

// open returns a paired client and the token it presents. Pairing is the only
// exchange that creates a credential; the token is written once, right here, so
// a phone that pairs never has to pair again.
//
// The address decides how the host is reached, not what is stored: a phone that
// paired over a direct connection keeps the same token when it is later pointed
// at the relay, because the credential belongs to the host's device table and
// not to a URL.
func (l *link) open(ctx context.Context, address, code, deviceName string) (*remote.Client, string, error) {
	target, err := parseTarget(address)
	if err != nil {
		return nil, "", err
	}
	if code == "" {
		saved, err := loadCredentials()
		if err != nil {
			return nil, "", err
		}
		if saved.Token == "" {
			return nil, "", fail("This phone is not paired with a host yet: enter the pairing code the host shows you.")
		}
		if !sameHost(saved, target) {
			return nil, "", fail("This phone is paired with a different host: pair again with a code from this one.")
		}
		client, err := remote.NewClientVia(target.address, saved.Token, dialerFor(target, saved.Token))
		if err != nil {
			return nil, "", err
		}
		l.mu.Lock()
		l.device = saved.Name
		l.mu.Unlock()
		return client, saved.Token, nil
	}
	// A relay address pairs through the relay's dedicated pairing stream: no
	// device token is checked there (there is none yet), and the host serves
	// only POST /v1/pair on it. A direct address pairs the same way it always
	// has, over a plain connection to the host's port.
	client, err := remote.NewPairingClientVia(target.address, pairingDialer(target))
	if err != nil {
		return nil, "", err
	}
	pairCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	device, err := client.Pair(pairCtx, code, deviceName)
	if err != nil {
		return nil, "", err
	}
	token := client.DeviceToken()
	// The client that paired still dials the pairing route, which serves one
	// request and refuses everything else. Every later request needs the normal
	// client stream, so the connection is rebuilt around the token instead of
	// reusing the pairing dialer.
	_ = client.Close()
	paired, err := remote.NewClientVia(target.address, token, dialerFor(target, token))
	if err != nil {
		return nil, "", err
	}
	saved := credentials{Host: target.raw, Token: token, Name: device.ID, HostID: target.hostID}
	if err := saveCredentials(saved); err != nil {
		// The pairing succeeded, so the connection is usable now; failing to
		// persist it only means the next run pairs again.
		l.mu.Lock()
		l.problem = err
		l.mu.Unlock()
	}
	l.mu.Lock()
	l.device = device.ID
	l.mu.Unlock()
	return paired, token, nil
}

// dialerFor returns how the client should open connections. A relay target gets
// a tunnel dialer; a direct target leaves net/http alone, which keeps the debug
// path honest about being a plain TCP connection to the host's port.
func dialerFor(target hostTarget, token string) remote.DialFunc {
	if !target.relay {
		return nil
	}
	return tunnelDialer(target, token)
}

// pairingDialer returns the dialer the first pairing exchange uses. A relay
// target rides the relay's pairing stream, which is the only route that accepts
// a device with no token; a direct target needs no dialer at all.
func pairingDialer(target hostTarget) remote.DialFunc {
	if !target.relay {
		return nil
	}
	return pairTunnelDialer(target)
}

// sameHost reports whether a saved credential belongs to the host this address
// names. The relay's host id is the identity; a direct address carries none, so
// there the address itself is compared.
//
// A credential written while pairing over a direct address has no host id to
// compare: that address had none to store. Refusing it would strand a phone
// that paired directly the moment its host stops listening publicly, which is
// exactly the move to a relay. The token is the authority there instead: the
// host accepts only tokens in its own device table, so a phone pointed at the
// wrong host is rejected by the host rather than let in.
func sameHost(saved credentials, target hostTarget) bool {
	if target.relay {
		return saved.HostID == "" || saved.HostID == target.hostID || saved.Host == target.raw
	}
	return saved.Host == target.raw
}

// read folds every frame until the subscription ends. It is the only writer of
// the projection while a connection is live.
func (l *link) read(ctx context.Context, events <-chan contracts.Event) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				// A stream the phone replaced or cancelled on purpose ends here
				// too; only a stream that closed while the connection was live is
				// a lost host.
				if ctx.Err() != nil {
					return
				}
				l.lost(fail("The host closed the event stream."))
				return
			}
			if event.Kind == "error" {
				l.mu.Lock()
				l.problem = wrap(errors.New(event.Error), "The host reported a problem.")
				l.mu.Unlock()
				l.notify()
				continue
			}
			// 这一帧只由客户端的重连循环发出：连接被重建过，而界面没有重新
			// 进入会话。此刻重新打开当前会话，宿主才会重新加载并带上它的正文
			// （link.reopen；这是 §2.2 那个回归的兜底那一半）。
			if event.Kind == "connection.connected" {
				l.reopen()
			}
			l.mu.Lock()
			changed, err := l.mirror.apply(event)
			if err != nil {
				l.problem = wrap(err, "The host sent a frame this phone cannot use.")
			}
			if changed {
				l.frames++
			}
			l.settleCreateLocked()
			l.mu.Unlock()
			if changed || err != nil {
				l.notify()
			}
		}
	}
}

// stop closes the subscription and forgets the client. The host keeps running
// whatever it was doing: a phone that leaves cancels nothing on the host.
func (l *link) stop() {
	l.mu.Lock()
	cancel := l.cancel
	stream := l.stream
	client := l.client
	l.cancel = nil
	l.stream = nil
	l.conn = nil
	l.scope = nil
	l.client = nil
	l.phase = phaseIdle
	l.host = ""
	l.abortCreateLocked()
	l.mu.Unlock()
	if stream != nil {
		stream()
	}
	if cancel != nil {
		cancel()
	}
	if client != nil {
		_ = client.Close()
	}
	l.notify()
}

func (l *link) fail(err error) {
	l.mu.Lock()
	l.phase = phaseLost
	l.problem = err
	l.mu.Unlock()
	l.notify()
}

func (l *link) lost(reason error) {
	l.mu.Lock()
	l.phase = phaseLost
	l.problem = reason
	l.cancel = nil
	l.stream = nil
	l.conn = nil
	l.scope = nil
	l.client = nil
	l.abortCreateLocked()
	l.mu.Unlock()
	l.notify()
}

func (l *link) notify() {
	l.mu.Lock()
	changed := l.changed
	l.mu.Unlock()
	if changed != nil {
		changed()
	}
}

// send hands one message to the host. The host runs it: the phone submits a
// command and returns, so closing the app does not cancel the turn.
func (l *link) send(ctx context.Context, sessionID, text string, session contracts.Session) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	command := contracts.Command{
		Kind:      "message.send",
		ProjectID: session.ProjectID,
		Send: &contracts.SendRequest{
			SessionID:      sessionID,
			Text:           text,
			ModelID:        session.ModelID,
			ReasoningLevel: session.ReasoningLevel,
			DeviceID:       session.DeviceID,
			Branch:         session.Branch,
		},
	}
	return client.Execute(ctx, command)
}

// stopRun asks the host to stop the run it is working on in one conversation.
// The host owns the turn: the request only asks, the run record moves to
// "stopping" and settles on the host's schedule, and the frames that follow
// show that. Nothing is deleted — the conversation and its transcript stay.
func (l *link) stopRun(ctx context.Context, sessionID string) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	return client.Execute(ctx, contracts.Command{Kind: "message.stop", SessionID: sessionID})
}

// createConversation asks the host for a new conversation and returns the id it
// created. Conversations belong to the host, so the phone names the request
// instead of inventing a row: the host writes the request id onto the new
// session (Session.CreationRequestID, internal/engine/commands.go), which is
// what makes a retried command unable to create two, and what ties the row the
// host announces to the wait below.
//
// It talks to the host, so callers run it off the UI thread.
func (l *link) createConversation(ctx context.Context) (string, error) {
	l.mu.Lock()
	client := l.client
	if client == nil {
		l.mu.Unlock()
		return "", fail("Not connected to a host.")
	}
	if l.createWait != nil {
		l.mu.Unlock()
		return "", fail("A new conversation is already being created.")
	}
	wait := &createWait{requestID: "create-" + rand.Text(), result: make(chan createResult, 1)}
	l.createWait = wait
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.createWait == wait {
			l.createWait = nil
		}
		l.mu.Unlock()
	}()
	if err := client.Execute(ctx, contracts.Command{Kind: "session.create", RequestID: wait.requestID}); err != nil {
		return "", err
	}
	select {
	case result := <-wait.result:
		return result.sessionID, result.err
	case <-ctx.Done():
		return "", wrap(ctx.Err(), "The host did not answer with the new conversation.")
	}
}

// settleCreateLocked answers a create in flight once the host's row carrying
// its request id is in the projection. The frame that announces a new
// conversation names the row, not the request: the id on the row is what ties
// the two together, and nothing is reported before the projection holds it.
func (l *link) settleCreateLocked() {
	wait := l.createWait
	if wait == nil {
		return
	}
	for _, session := range l.mirror.state.Sessions {
		if session.CreationRequestID != wait.requestID {
			continue
		}
		l.createWait = nil
		wait.result <- createResult{sessionID: session.ID}
		return
	}
}

// abortCreateLocked ends a create in flight when the connection goes away: the
// row may never arrive, and the screen should say so instead of waiting out its
// own deadline.
func (l *link) abortCreateLocked() {
	wait := l.createWait
	if wait == nil {
		return
	}
	l.createWait = nil
	wait.result <- createResult{err: fail("Not connected to a host.")}
}

// session returns the host's record of one conversation, which a send needs for
// the model and reasoning the host expects to be echoed back.
func (l *link) session(sessionID string) (contracts.Session, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, session := range l.mirror.state.Sessions {
		if session.ID == sessionID {
			return session, true
		}
	}
	return contracts.Session{}, false
}

// sessionFiles reads one conversation's working directory from the host. The
// host walks the directory; the phone lists what it is sent and never reads a
// disk of its own (contracts.SessionFilesService).
//
// It talks to the host, so callers run it off the UI thread.
func (l *link) sessionFiles(ctx context.Context, sessionID string) (contracts.SessionFilesResult, error) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return contracts.SessionFilesResult{}, fail("Not connected to a host.")
	}
	result, err := client.ListSessionFiles(ctx, contracts.SessionFilesRequest{SessionID: sessionID})
	if err != nil {
		return contracts.SessionFilesResult{}, wrap(err, "The host could not list the working directory.")
	}
	return result, nil
}

// credentialsPath is where the device token lives: the app's own data
// directory, mode 0600. On phones the directory is already private to the app;
// the mode keeps the file unreadable if it is ever copied to a desktop.
func credentialsPath() (string, error) {
	dir, err := appPath(userDataPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "connect.json"), nil
}

func loadCredentials() (credentials, error) {
	path, err := credentialsPath()
	if err != nil {
		return credentials{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return credentials{}, nil
	}
	if err != nil {
		return credentials{}, err
	}
	var saved credentials
	if err := json.Unmarshal(data, &saved); err != nil {
		return credentials{}, err
	}
	return saved, nil
}

func saveCredentials(saved credentials) error {
	path, err := credentialsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
