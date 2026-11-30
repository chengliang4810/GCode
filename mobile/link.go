package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	mu      sync.Mutex
	client  *remote.Client
	cancel  context.CancelFunc
	phase   linkPhase
	problem string
	device  string
	host    string
	token   string
	mirror  *mirror
	frames  int
	// changed is called after every frame that changed the projection, from the
	// reading goroutine. It only schedules a repaint; it never touches UI state.
	changed func()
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
func (l *link) state() (linkPhase, string, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.phase, l.problem, l.frames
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

// hasMessages reports whether the projection already holds a conversation's
// transcript, which is how the screen knows it still has to ask the host.
func (l *link) hasMessages(sessionID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.mirror.state.Messages[sessionID]) > 0
}

// loadTranscript reads one conversation's newest page off the UI thread and
// hands it back through done. It is what a phone does when the shell it adopted
// carried no tails: the host with many conversations answers the summary.
func (l *link) loadTranscript(sessionID string, done func([]contracts.Message, error)) {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		done(nil, errors.New("not connected to a host"))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		page, err := client.Messages(ctx, sessionID, contracts.ShellTailMessages, "")
		if err != nil {
			done(nil, err)
			return
		}
		done(page.Messages, nil)
	}()
}

// adoptMessages puts a transcript page the phone loaded into the projection.
func (l *link) adoptMessages(sessionID string, messages []contracts.Message) {
	l.mu.Lock()
	if l.mirror.state.Messages == nil {
		l.mirror.state.Messages = make(map[string][]contracts.Message)
	}
	l.mirror.state.Messages[sessionID] = messages
	l.mu.Unlock()
	l.notify()
}

// connect pairs when a code is given and otherwise uses the token the phone
// already holds. It returns once the first screen is available; the
// subscription then runs in the background until stop.
func (l *link) connect(ctx context.Context, address, code, deviceName string) error {
	l.mu.Lock()
	if l.phase == phaseConnecting {
		l.mu.Unlock()
		return errors.New("a connection attempt is already running")
	}
	l.phase = phaseConnecting
	l.problem = ""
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
	streamCtx, cancel := context.WithCancel(context.Background())
	l.mu.Lock()
	l.client = client
	l.cancel = cancel
	l.host = address
	l.token = token
	l.phase = phaseConnecting
	l.mirror.adoptShell(shell)
	l.mu.Unlock()
	l.notify()

	events, err := client.Subscribe(streamCtx)
	if err != nil {
		cancel()
		l.fail(err)
		_ = client.Close()
		return err
	}
	l.mu.Lock()
	l.phase = phaseLive
	l.mu.Unlock()
	l.notify()
	go l.read(streamCtx, events)
	return nil
}

// firstScreen is the state the phone shows before the subscription starts. A
// host holding many conversations cannot fit even the conversation list in a
// shell snapshot: it answers ErrShellOverBudget and names the full snapshot as
// the fallback, which is what the phone takes. That snapshot carries no message
// tails, so a transcript is read when one is opened (ensureTranscript).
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
			return nil, "", errors.New("this phone is not paired with a host yet: enter the pairing code from the host")
		}
		if !sameHost(saved, target) {
			return nil, "", errors.New("this phone is paired with a different host: pair again with a code from this one")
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
	// The relay authenticates a client connection with a paired device token,
	// and pairing is what creates that token - so the first pairing of a phone
	// cannot run through the relay. A direct connection, which is the explicitly
	// configured debug path, is the only way in for a new device.
	if target.relay {
		return nil, "", errors.New("pairing a new phone needs a direct connection to the host: enter the host's https:// address and pairing code first, then switch to the relay address")
	}
	client, err := remote.NewPairingClientVia(target.address, nil)
	if err != nil {
		return nil, "", err
	}
	pairCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	device, err := client.Pair(pairCtx, code, deviceName)
	if err != nil {
		return nil, "", err
	}
	saved := credentials{Host: target.raw, Token: client.DeviceToken(), Name: device.ID, HostID: target.hostID}
	if err := saveCredentials(saved); err != nil {
		// The pairing succeeded, so the connection is usable now; failing to
		// persist it only means the next run pairs again.
		l.mu.Lock()
		l.problem = err.Error()
		l.mu.Unlock()
	}
	l.mu.Lock()
	l.device = device.ID
	l.mu.Unlock()
	return client, saved.Token, nil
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
				l.lost("the host closed the event stream")
				return
			}
			if event.Kind == "error" {
				l.mu.Lock()
				l.problem = event.Error
				l.mu.Unlock()
				l.notify()
				continue
			}
			l.mu.Lock()
			changed, err := l.mirror.apply(event)
			if err != nil {
				l.problem = err.Error()
			}
			if changed {
				l.frames++
			}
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
	client := l.client
	l.cancel = nil
	l.client = nil
	l.phase = phaseIdle
	l.host = ""
	l.mu.Unlock()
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
	l.problem = err.Error()
	l.mu.Unlock()
	l.notify()
}

func (l *link) lost(reason string) {
	l.mu.Lock()
	l.phase = phaseLost
	l.problem = reason
	l.cancel = nil
	l.client = nil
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
		return errors.New("not connected")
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
