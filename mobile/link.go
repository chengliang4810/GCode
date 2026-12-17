package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/transcript"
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
	// phaseLost: the host is unreachable. A live subscription may still retry.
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
	// pendingWatch cancels a subscription that has not yet replaced stream.
	pendingWatch context.CancelFunc
	// watchAttempt orders overlapping changes; streamVersion identifies the
	// subscription whose frames may still update the projection.
	watchAttempt  uint64
	streamVersion uint64
	// scope is the conversation the current subscription is scoped to; empty
	// means the list, which carries no conversation bodies.
	scope           []string
	historyReceived string
	history         transcriptHistory
	phase           linkPhase
	// problem is the last failure the screen should show, kept as the error
	// itself so the screen can phrase it (failure.go) instead of printing
	// whatever the transport happened to write.
	problem error
	host    string
	mirror  *mirror
	frames  int
	// createWait correlates a draft's first send with the host run it starts.
	createWait *createWait
	// changed is called after every frame that changed the projection, from the
	// reading goroutine. It only schedules a repaint; it never touches UI state.
	changed    func()
	runNotices func([]runNotice)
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

// connected reports whether this phone currently has a live subscription.
func (l *link) connected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phase == phaseLive
}

// attached reports whether the link still owns a client. A subscription that
// noticed its stream died keeps the client and retries on its own, so a phone
// in a short gap is still attached to its host: the screens keep their last
// state and the composer keeps working instead of painting the app offline for
// a blip the retry is about to close.
func (l *link) attached() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client != nil
}

// displayPhase is the phase the interface draws. A lost link that still has a
// client reads as connecting: it is retrying, and the moment between "the bytes
// stopped" and "the bytes are back" is not something the person needs to see.
func (l *link) displayPhase() linkPhase {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.phase == phaseLost && l.client != nil {
		return phaseConnecting
	}
	return l.phase
}

// hasClient reports whether the link still owns a client, whether its
// subscription is running or waiting to retry.
func (l *link) hasClient() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client != nil
}

// hasSubscription includes a stream whose client is already retrying.
func (l *link) hasSubscription() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.client != nil && l.conn != nil && l.stream != nil
}

// hostLabel is the stable name of the host this phone is connected to: the id a
// relay address names, or the host name of a direct address. A phone talks to
// exactly one host per connection, so the screens have to say which one it is
// somewhere the person can see without opening the address field.
func (l *link) hostLabel() string {
	l.mu.Lock()
	address := l.host
	l.mu.Unlock()
	return addressLabel(address)
}

func addressLabel(address string) string {
	if _, hostID := splitFragment(address); hostID != "" {
		hostID, _, _ = strings.Cut(hostID, "@sha256=")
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

// transcript projects the visible window of one conversation's history.
func (l *link) transcript(sessionID string) []transcriptRow {
	rows, _, _ := l.transcriptViewState(sessionID, false, i18n.English)
	return rows
}

func (l *link) transcriptViewState(sessionID string, compact bool, language string) ([]transcriptRow, conversationStatus, historyView) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.mirror.state
	messages := l.historyMessagesLocked(sessionID)
	history := l.historyViewLocked(sessionID, messages)
	rows := transcriptWindowRows(messages[history.start:], compact)
	status := conversationStatusOf(state, sessionID)
	status.setWorkingPhase(state, sessionID, language)
	for _, session := range state.Sessions {
		if session.ID == sessionID && !session.ManagedExecution() {
			status.Goal = session.Goal
			status.Todo = composerTodo(messages)
			break
		}
	}
	turns := state.Metrics[sessionID].OwnTurns
	for i := range rows {
		rows[i].Totals = turns[rows[i].TurnID].Totals
	}
	return rows, status, history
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

// conversationStatus describes active work and what is waiting behind it.
// Completed turn metrics are attached to their transcript rows separately.
type conversationStatus struct {
	Running    bool
	Stopping   bool
	Since      time.Time
	activeRun  contracts.Run
	Phase      string
	Retrying   bool
	Queue      []contracts.QueuedMessage
	Background []contracts.BackgroundTask
	Todo       transcript.Row
	Goal       *contracts.SessionGoal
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
			status.activeRun = run
		}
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

func (status *conversationStatus) setWorkingPhase(state contracts.Snapshot, sessionID, language string) {
	var session contracts.Session
	for _, candidate := range state.Sessions {
		if candidate.ID == sessionID {
			session = candidate
			break
		}
	}
	if !status.Running && session.Status != contracts.Working {
		return
	}
	if !status.Stopping && !status.activeRun.Compacting && session.ModelRetry != nil {
		retry := session.ModelRetry
		if retry.Reason == model.RetryWaitingForNetwork {
			status.Phase = i18n.In(language, "Waiting for network")
			status.Retrying = true
			return
		}
		if retry.Attempt >= 3 {
			status.Phase = i18n.In(language, "Reconnecting... %d/%d", retry.Attempt, retry.MaxRetries)
			status.Retrying = true
			return
		}
	}
	root := session.CWD
	if root == "" {
		for _, project := range state.Projects {
			if project.ID == session.ProjectID {
				root = project.Path
				break
			}
		}
	}
	status.Phase = transcript.PhaseCaption(status.activeRun, state.Messages[sessionID], root, func(key string) string {
		return i18n.In(language, key)
	})
	if !status.activeRun.Compacting && !strings.HasSuffix(status.Phase, "…") {
		status.Phase += "…"
	}
}

// hydrate reads the lazy domains the open conversation's screen needs. It talks
// to the host, so callers run it off the UI thread; a domain that cannot be read
// leaves its line out rather than failing the screen.
func (l *link) hydrate(sessionID string) error {
	l.mu.Lock()
	client, conn, version := l.client, l.conn, l.streamVersion
	active := slices.Contains(l.scope, sessionID)
	l.mu.Unlock()
	if !active || client == nil || conn == nil {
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
		if l.client == client && l.streamVersion == version {
			if err := l.mirror.adoptDomain(contracts.PatchDomain(reply.Domain), reply.Value); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		l.mu.Unlock()
	}
	l.notify()
	return firstErr
}

// refreshMetrics reads only the open conversation. The run.finished frame
// omits the metrics domain to keep long turn histories off the event stream.
func (l *link) refreshMetrics(ctx context.Context, sessionID string, version, requiredRevision uint64) {
	l.mu.Lock()
	client := l.client
	active := l.streamVersion == version && len(l.scope) == 1 && l.scope[0] == sessionID
	l.mu.Unlock()
	if !active || client == nil {
		return
	}
	metrics, err := client.ReadConversationMetrics(ctx, sessionID)
	if err != nil {
		return
	}
	l.mu.Lock()
	active = l.client == client && l.streamVersion == version && len(l.scope) == 1 && l.scope[0] == sessionID
	changed := active && metrics.Revision >= requiredRevision
	if changed {
		l.mirror.adoptMetrics(sessionID, metrics)
	}
	l.mu.Unlock()
	if changed {
		l.notify()
	}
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
	return l.prepareWatch(sessionID, 0)()
}

// prepareWatch records the user's selection immediately. The returned task
// dials off-thread, so different goroutine start orders cannot change scope.
func (l *link) prepareWatch(sessionID string, current uint64) func() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if current != 0 && l.watchAttempt != current {
		return func() error { return nil }
	}
	if l.pendingWatch != nil {
		l.pendingWatch()
		l.pendingWatch = nil
	}
	l.watchAttempt++
	version := l.watchAttempt
	l.history.watchFailed = false
	return func() error {
		err := l.subscribe(sessionID, version, nil)
		if err != nil && sessionID != "" {
			l.noteHistoryWatchError(version)
		}
		return err
	}
}

// connect passes its deadline for the first snapshot. Scope changes keep the
// current connection and take their snapshots on the background reader.
func (l *link) subscribe(sessionID string, version uint64, initial context.Context) error {
	l.mu.Lock()
	if l.watchAttempt != version {
		l.mu.Unlock()
		return nil
	}
	client, conn := l.client, l.conn
	if client == nil || conn == nil {
		l.mu.Unlock()
		return fail("Not connected to a host.")
	}
	ctx, cancel := context.WithCancel(conn)
	l.pendingWatch = cancel
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.watchAttempt == version {
			l.pendingWatch = nil
		}
		l.mu.Unlock()
	}()
	var scope []string
	if sessionID != "" {
		scope = []string{sessionID}
	}
	events, err := client.Subscribe(ctx, scope...)
	if err != nil {
		cancel()
		return err
	}
	var snapshot contracts.Event
	if initial != nil {
		snapshot, err = waitForInitialSnapshot(initial, ctx, events)
		if err != nil {
			cancel()
			return err
		}
	}
	l.mu.Lock()
	if l.client != client || l.watchAttempt != version {
		l.mu.Unlock()
		cancel()
		return fail("The connection ended while the conversation was opening.")
	}
	if initial != nil {
		changed, err := l.mirror.applyScoped(snapshot, scope)
		if err != nil {
			l.mu.Unlock()
			cancel()
			return err
		}
		if changed {
			l.frames++
		}
		l.phase = phaseLive
	}
	previous := l.stream
	l.pendingWatch = nil
	l.stream = cancel
	l.streamVersion = version
	l.scope = scope
	l.historyReceived = ""
	l.mu.Unlock()
	if previous != nil {
		previous()
	}
	l.notify()
	go l.read(ctx, events, version)
	if sessionID != "" {
		go l.refreshMetrics(ctx, sessionID, version, 0)
	}
	return nil
}

func waitForInitialSnapshot(initial, stream context.Context, events <-chan contracts.Event) (contracts.Event, error) {
	for {
		select {
		case <-initial.Done():
			return contracts.Event{}, initial.Err()
		case <-stream.Done():
			return contracts.Event{}, stream.Err()
		case event, ok := <-events:
			if !ok {
				return contracts.Event{}, fail("The host closed the event stream.")
			}
			if event.Snapshot != nil {
				return event, nil
			}
		}
	}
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
func (l *link) reopen(version uint64) {
	l.mu.Lock()
	if l.streamVersion != version {
		l.mu.Unlock()
		return
	}
	scope := slices.Clone(l.scope)
	stream := l.stream
	l.mu.Unlock()
	if len(scope) == 0 || stream == nil {
		return
	}
	watch := l.prepareWatch(scope[0], version)
	go func() {
		if err := watch(); err != nil {
			l.mu.Lock()
			if l.streamVersion == version {
				l.problem = err
			}
			l.mu.Unlock()
			l.notify()
		}
	}()
}

// connect pairs when a code is given and otherwise uses the token the phone
// already holds. It returns once the first screen is available; the
// subscription then runs in the background until stop.
func (l *link) connect(ctx context.Context, address, code, deviceName, password string) error {
	var persist func() error
	if password != "" && code == "" {
		persist = func() error {
			target, _ := parseTarget(address) // open already validated the address.
			return saveRelayPassword(target.relayURL, password)
		}
	}
	return l.connectVia(ctx, context.Background(), address, func() (*remote.Client, error) {
		return l.open(ctx, address, code, deviceName, password)
	}, persist)
}

func (l *link) connectVia(ctx, lifetime context.Context, address string, open func() (*remote.Client, error), persist func() error) error {
	l.mu.Lock()
	if l.phase == phaseConnecting {
		l.mu.Unlock()
		return fail("A connection attempt is already running.")
	}
	l.phase = phaseConnecting
	l.problem = nil
	l.mu.Unlock()
	l.notify()

	client, err := open()
	if err != nil {
		l.fail(err)
		return err
	}
	shell, err := l.firstScreen(ctx, client)
	if err != nil {
		err = wrap(err, "Could not load the conversation list.")
		l.fail(err)
		_ = client.Close()
		return err
	}
	if persist != nil {
		if err := persist(); err != nil {
			_ = client.Close()
			l.fail(err)
			return err
		}
	}
	conn, cancel := context.WithCancel(lifetime)
	stopInitial := context.AfterFunc(ctx, cancel)
	defer stopInitial()
	l.mu.Lock()
	l.client = client
	l.conn = conn
	l.cancel = cancel
	l.host = address
	l.phase = phaseConnecting
	l.mirror.adoptShell(shell)
	l.watchAttempt++
	version := l.watchAttempt
	l.mu.Unlock()
	l.notify()

	// The first subscription carries the conversation list. An HTTP response
	// alone is not enough to finish connecting.
	if err := l.subscribe("", version, ctx); err != nil {
		l.mu.Lock()
		l.client, l.conn, l.cancel = nil, nil, nil
		l.mu.Unlock()
		cancel()
		l.fail(err)
		_ = client.Close()
		return err
	}
	return nil
}

// firstScreen loads the conversation list before subscribing. If the list alone
// exceeds the shell budget, read only the list and its groups. A full snapshot
// can include much larger unrelated domains, such as automation history.
func (l *link) firstScreen(ctx context.Context, client *remote.Client) (contracts.ShellSnapshot, error) {
	shell, err := client.Shell(ctx)
	if err == nil {
		return shell, nil
	}
	if !errors.Is(err, contracts.ErrShellOverBudget) {
		return contracts.ShellSnapshot{}, err
	}
	sessions, err := client.State(ctx, string(contracts.DomainSessions))
	if err != nil {
		return contracts.ShellSnapshot{}, fmt.Errorf("read sessions: %w", err)
	}
	groups, err := client.State(ctx, string(contracts.DomainSessionGroups))
	if err != nil {
		return contracts.ShellSnapshot{}, fmt.Errorf("read session groups: %w", err)
	}
	shell = contracts.ShellSnapshot{
		SchemaVersion: contracts.SchemaVersion,
		Revision:      min(sessions.Revision, groups.Revision),
		Sequence:      min(sessions.Sequence, groups.Sequence),
	}
	if err := json.Unmarshal(sessions.Value, &shell.Sessions); err != nil {
		return contracts.ShellSnapshot{}, fmt.Errorf("decode sessions: %w", err)
	}
	if err := json.Unmarshal(groups.Value, &shell.SessionGroups); err != nil {
		return contracts.ShellSnapshot{}, fmt.Errorf("decode session groups: %w", err)
	}
	return shell, nil
}

// open builds the client using the token that belongs to the named endpoint.
// Pairing is the only exchange that may replace that endpoint's token.
func (l *link) open(ctx context.Context, address, code, deviceName, password string) (*remote.Client, error) {
	target, err := parseTarget(address)
	if err != nil {
		return nil, err
	}
	saved, err := readBindings()
	if err != nil {
		return nil, err
	}
	if target.relay {
		target.relayPassword = password
		if password == "" {
			target.relayPassword = saved.RelayPasswords[target.relayURL]
		}
	}
	if code == "" {
		host, ok := saved.get(target.raw)
		if !ok || host.Token == "" {
			return nil, fail("This phone is not paired with this host: enter the pairing code the host shows you.")
		}
		return remote.NewClientVia(target.address, host.Token, dialerFor(target, host.Token))
	}
	// A relay address pairs through the relay's dedicated pairing stream: no
	// device token is checked there (there is none yet), and the host serves
	// only POST /v1/pair on it. A direct address pairs the same way it always
	// has, over a plain connection to the host's port.
	client, err := remote.NewPairingClientVia(target.address, pairingDialer(target))
	if err != nil {
		return nil, err
	}
	defer client.Close()
	pairCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := client.Pair(pairCtx, code, deviceName); err != nil {
		return nil, err
	}
	token := client.DeviceToken()
	// The client that paired still dials the pairing route, which serves one
	// request and refuses everything else. Every later request needs the normal
	// client stream, so the connection is rebuilt around the token instead of
	// reusing the pairing dialer.
	paired, err := remote.NewClientVia(target.address, token, dialerFor(target, token))
	if err != nil {
		return nil, err
	}
	identity, err := paired.Identity(pairCtx)
	if err != nil || identity.ID == "" || target.relay && identity.ID != target.hostID {
		_ = paired.Close()
		if err != nil {
			return nil, err
		}
		return nil, fail("Could not verify the device identity.")
	}
	if err := saveBinding(credentials{Host: target.raw, Token: token, Name: identity.Name, ID: identity.ID}, target.relayURL, target.relayPassword); err != nil {
		_ = paired.Close()
		return nil, wrap(err, "Could not save the paired device.")
	}
	return paired, nil
}

// dialerFor returns how the client should open connections. A relay target gets
// a tunnel dialer; a direct target leaves net/http alone, which keeps the debug
// path honest about being a plain TCP connection to the host's port.
func dialerFor(target hostTarget, token string) remote.DialFunc {
	if !target.relay {
		return relaydial.Direct(contracts.Target{HostSPKI: target.hostSPKI, ServerName: target.serverName})
	}
	return tunnelDialer(target, token)
}

// pairingDialer returns the dialer the first pairing exchange uses. A relay
// target rides the relay's pairing stream, which is the only route that accepts
// a device with no token; a direct target needs no dialer at all.
func pairingDialer(target hostTarget) remote.DialFunc {
	if !target.relay {
		return dialerFor(target, "")
	}
	return pairTunnelDialer(target)
}

// read folds every frame until the subscription ends.
func (l *link) read(ctx context.Context, events <-chan contracts.Event, version uint64) {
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
				l.lost(version, fail("The host closed the event stream."))
				return
			}
			l.mu.Lock()
			if ctx.Err() != nil || l.streamVersion != version {
				l.mu.Unlock()
				return
			}
			switch event.Kind {
			case "error":
				l.problem = wrap(errors.New(event.Error), "The host reported a problem.")
			case "connection.disconnected":
				l.phase = phaseLost
			case "connection.connected":
				l.phase, l.problem = phaseLive, nil
			default:
				before := l.mirror.state
				changed, err := l.mirror.applyScoped(event, l.scope)
				if err != nil {
					l.problem = wrap(err, "The host sent a frame this phone cannot use.")
				}
				restored := err == nil && event.Snapshot != nil && l.phase == phaseLost
				if restored {
					l.phase, l.problem = phaseLive, nil
				}
				if err == nil && len(l.scope) == 1 {
					sessionID := l.scope[0]
					if event.Snapshot != nil && !event.MessagesUnchanged {
						changed = changed || l.historyReceived != sessionID
						l.historyReceived = sessionID
					}
					if changed && l.historyReceived == sessionID {
						l.rememberHistoryLocked(sessionID)
					}
				}
				refreshMetrics := err == nil && event.Kind == "run.finished" && len(l.scope) == 1 && event.SessionID == l.scope[0]
				if changed {
					l.frames++
				}
				l.settleCreateLocked()
				deliver := l.runNotices
				var notices []runNotice
				if changed && err == nil && l.phase == phaseLive && deliver != nil {
					notices = changedRunNotices(before, l.mirror.state, event)
				}
				l.mu.Unlock()
				if len(notices) > 0 {
					deliver(notices)
				}
				if changed || restored || err != nil {
					l.notify()
				}
				if refreshMetrics {
					go l.refreshMetrics(ctx, event.SessionID, version, event.Revision)
				}
				continue
			}
			l.mu.Unlock()
			l.notify()
			// Reopening a conversation reloads bodies previously released by
			// the host when the old subscription went away.
			if event.Kind == "connection.connected" {
				l.reopen(version)
			}
		}
	}
}

// resync rebuilds the current subscription without dropping the connection.
// A process the system froze keeps a stream it could not read: the bytes the
// host sent while the phone was in the background are gone. Coming back to the
// screen is the moment to ask again, and the first frame of the new stream
// carries the state the phone missed (docs/mobile-client.md §2).
//
// When the subscription has already noticed the link is dead, its own retry is
// what reconnects. There is nothing to replace, so the caller only nudges the
// pending wait instead of opening a second one beside it.
func (l *link) resync() {
	l.mu.Lock()
	version := l.streamVersion
	scope := slices.Clone(l.scope)
	client := l.client
	live := client != nil && l.conn != nil && l.stream != nil && l.phase == phaseLive
	l.mu.Unlock()
	if !live {
		if client != nil {
			client.WakeNow()
		}
		return
	}
	watch := l.prepareWatch(scopeValue(scope), version)
	go func() {
		if err := watch(); err != nil {
			l.mu.Lock()
			if l.streamVersion == version {
				l.problem = err
			}
			l.mu.Unlock()
			l.notify()
		}
	}()
}

// scopeValue is the single conversation of a scope, or "" for the list, which
// is what subscribe takes.
func scopeValue(scope []string) string {
	if len(scope) == 1 {
		return scope[0]
	}
	return ""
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
	l.watchAttempt++
	l.streamVersion = 0
	l.conn = nil
	l.scope = nil
	l.historyReceived = ""
	l.history = transcriptHistory{}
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

func (l *link) lost(version uint64, reason error) {
	l.mu.Lock()
	if l.streamVersion != version {
		l.mu.Unlock()
		return
	}
	cancel, client := l.cancel, l.client
	l.phase = phaseLost
	l.problem = reason
	l.cancel = nil
	l.stream = nil
	l.conn = nil
	l.scope = nil
	l.client = nil
	l.abortCreateLocked()
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if client != nil {
		_ = client.Close()
	}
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
func (l *link) send(ctx context.Context, sessionID, text string, session contracts.Session, attachments ...contracts.Attachment) error {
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
			SessionID:   sessionID,
			RequestID:   "mobile:" + rand.Text(),
			Text:        text,
			DeviceID:    session.DeviceID,
			Branch:      session.Branch,
			Attachments: attachments,
		},
	}
	return client.Execute(ctx, command)
}

// sendRequest submits one prepared message, keeping the request id the caller
// chose. The host treats a repeated id as the same submission, so a phone that
// retries after a failed answer cannot produce the message twice.
func (l *link) sendRequest(ctx context.Context, send contracts.SendRequest) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	return client.ExecuteWithID(ctx, send.RequestID, contracts.Command{
		Kind: "message.send", ProjectID: send.ProjectID, Send: &send,
	})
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

// sendFirst submits the draft as a first message. The host creates and names
// the session in the same path desktop uses. The request ID also identifies
// the resulting run if the subscription reconnects before receiving it.
func (l *link) sendFirst(ctx context.Context, send contracts.SendRequest) (string, error) {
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
	wait := &createWait{requestID: send.RequestID, result: make(chan createResult, 1)}
	l.createWait = wait
	l.settleCreateLocked()
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.createWait == wait {
			l.createWait = nil
		}
		l.mu.Unlock()
	}()
	select {
	case result := <-wait.result:
		return result.sessionID, result.err
	default:
	}
	if err := client.Execute(ctx, contracts.Command{
		Kind: "message.send", ProjectID: send.ProjectID, Send: &send,
	}); err != nil {
		return "", err
	}
	select {
	case result := <-wait.result:
		return result.sessionID, result.err
	case <-ctx.Done():
		return "", wrap(ctx.Err(), "The host did not answer with the new conversation.")
	}
}

// settleCreateLocked reports the session only after the projection contains
// both the first run and its conversation.
func (l *link) settleCreateLocked() {
	wait := l.createWait
	if wait == nil {
		return
	}
	for _, run := range l.mirror.state.Runs {
		if run.RequestID != wait.requestID {
			continue
		}
		if slices.ContainsFunc(l.mirror.state.Sessions, func(session contracts.Session) bool { return session.ID == run.SessionID }) {
			l.createWait = nil
			wait.result <- createResult{sessionID: run.SessionID}
			return
		}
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
