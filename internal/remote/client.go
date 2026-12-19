package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	crand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gcode/internal/appinfo"
	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

// Client speaks the remote protocol as one paired device. Its token is the
// device credential the pairing exchange issued; there is no shared token.
type Client struct {
	url, token string
	http       *http.Client
	done       chan struct{}
	once       sync.Once
	tokenMu    sync.RWMutex
	// local is the client's own mirror of the host state: the last complete
	// snapshot plus every patch applied since. The host still owns the truth;
	// the mirror exists so a subscriber reads typed state instead of replaying
	// frames itself.
	localMu sync.Mutex
	local   contracts.Snapshot
	epoch   string
	// wake ends a reconnect wait early. It is armed by a caller that has just
	// seen the network come back or the app return to the screen; the wait it
	// interrupts was sized for a host that stays down.
	wake chan struct{}
}

// protocolTransport states the protocol version on every request the client
// sends, including the ones other files build by hand (terminal input). The
// pairing exchange is the single exception the protocol document allows, so its
// path is skipped and the request leaves without a version and without a
// credential.
//
// A retry also drops the connections the transport is holding idle. Through a
// relay each pooled connection is a stream the relay is still counting against
// the device, and a socket that died silently is handed to the next request as
// if it were healthy, which spends a whole request timeout before failing.
type protocolTransport struct {
	next http.RoundTripper
}

// CloseIdleConnections releases the relay slots held by pooled connections.
func (t protocolTransport) CloseIdleConnections() {
	if transport, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		transport.CloseIdleConnections()
	}
}

func (t protocolTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if path := strings.TrimSuffix(request.URL.Path, "/"); path == "/v1/pair" {
		return t.next.RoundTrip(request)
	}
	// Clone instead of editing the caller's request: a RoundTripper must treat
	// the request it is handed as read-only.
	stamped := request.Clone(request.Context())
	stamped.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	return t.next.RoundTrip(stamped)
}

// DialFunc opens one connection to a host. The remote client normally lets
// net/http dial the address; a host reached through a relay supplies a function
// that opens a relay stream and runs the host's TLS inside it. Network and
// address are what net/http would have passed to a Dialer, so a DialFunc can
// also ignore them when the tunnel has only one destination.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// Subscription control.
//
// WakeNow asks a subscription that is waiting between attempts to attempt
// again immediately, cutting the backoff short. A phone calls it when its
// network came back, when it learned from the system that the network changed,
// or when the app returned to the screen: the wait being interrupted was sized
// for a host that stays down, and the person should not pay for it once the
// cause is gone. It is safe to call from any goroutine, including before a
// subscription started; the signal is kept until a wait consumes it.
func (c *Client) WakeNow() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// newTransport is the transport both constructors start from. The protocol
// transport wraps it, so every request states its version.
func newTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	return transport
}

// clientOn builds a client whose connections come from dial. A nil dial keeps
// net/http's own dialer, so the ordinary constructors share this path.
func clientOn(host, token string, dial DialFunc) *Client {
	transport := newTransport()
	if dial != nil {
		// The dialer returns a connection that has already run the host's TLS
		// inside the tunnel, so it belongs on DialTLSContext: a DialContext
		// connection would be wrapped in a second TLS handshake by the
		// transport, which the host would then read as garbage on its plaintext
		// side.
		transport.DialTLSContext = dial
		// A tunnelled client has exactly one way out. A system proxy would take
		// the request instead of the tunnel - the dialer would never run - so
		// the proxy is cleared rather than left to the environment.
		transport.Proxy = nil
		// A relay stream is a whole connection. Desktop uses metadata and
		// conversation subscriptions together; leave a third slot for ordinary
		// requests and scope changes, and room in the shared relay quota
		// for a canceled connection whose close is still reaching the relay.
		transport.MaxConnsPerHost = 3
		// A dead socket the transport still holds as idle is handed to the next
		// request as if it were healthy, so that request spends its whole
		// timeout before anyone learns the link is gone. The subscription has
		// its own connection; the others are disposable, so an idle one older
		// than a few seconds is replaced rather than trusted.
		transport.IdleConnTimeout = 5 * time.Second
	}
	return &Client{
		url:   host,
		token: token,
		http: &http.Client{
			Transport:     protocolTransport{next: transport},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		done: make(chan struct{}),
		wake: make(chan struct{}, 1),
	}
}

// NewPairingClient builds a client that holds no device token yet. Only the
// pairing exchange and the handshake accept such a client; once Pair succeeds
// the client keeps the token it received.
func NewPairingClient(address string) (*Client, error) {
	return NewPairingClientVia(address, nil)
}

// NewPairingClientVia builds an unpaired client whose connections come from
// dial. Pairing is the first exchange a phone makes with a host, so reaching the
// host through a relay has to work before the phone holds any credential.
func NewPairingClientVia(address string, dial DialFunc) (*Client, error) {
	host, err := contracts.ValidateRemoteURL(address)
	if err != nil {
		return nil, err
	}
	return clientOn(host, "", dial), nil
}

// DeviceToken returns the credential the client presents. It is the one value a
// desktop has to persist after pairing, so it is explicit rather than implicit.
func (c *Client) DeviceToken() string {
	c.tokenMu.RLock()
	defer c.tokenMu.RUnlock()
	return c.token
}

// Identity reads the stable, public name of the host this client reaches.
func (c *Client) Identity(ctx context.Context) (HostIdentity, error) {
	handshake, err := requestJSON[handshakeBody](ctx, c, http.MethodGet, "/v1/handshake", nil, HandshakeBudget)
	if err != nil {
		return HostIdentity{}, err
	}
	return HostIdentity{ID: handshake.HostID, Name: handshake.HostName}, nil
}

// CheckHealth verifies that an authenticated host can serve requests without
// loading a snapshot or starting a subscription.
func (c *Client) CheckHealth(ctx context.Context) error {
	health, err := requestJSON[healthBody](ctx, c, http.MethodGet, "/v1/health", nil, 2<<10)
	if err != nil {
		return err
	}
	if !health.OK {
		return errors.New("remote host did not report healthy status")
	}
	return nil
}

func NewClient(address, token string) (*Client, error) {
	return NewClientVia(address, token, nil)
}

// NewClientVia builds a paired client whose connections come from dial. It is
// how a client reaches a host through a relay: every request opens one relay
// stream, runs the host's TLS inside it, and speaks the protocol unchanged.
func NewClientVia(address, token string, dial DialFunc) (*Client, error) {
	host, err := contracts.ValidateRemoteURL(address)
	if err != nil {
		return nil, err
	}
	if len(token) < minDeviceTokenLength {
		return nil, errors.New("remote device token must contain at least 24 characters")
	}
	return clientOn(host, token, dial), nil
}

// requestJSON owns a single response. A zero limit is for routes that allow
// a single unbounded item (notably a message larger than the page budget).
func requestJSON[T any](ctx context.Context, c *Client, method, path string, body any, limit int64) (T, error) {
	response, err := c.request(ctx, method, path, body)
	if err != nil {
		var value T
		return value, err
	}
	return decodeResponse[T](response, limit)
}

func decodeResponse[T any](response *http.Response, limit int64) (T, error) {
	defer response.Body.Close()
	var reader io.Reader = response.Body
	if limit > 0 {
		reader = io.LimitReader(reader, limit)
	}
	var value T
	err := json.NewDecoder(reader).Decode(&value)
	return value, err
}

func (c *Client) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	return c.requestWithCursor(ctx, method, path, body, "")
}

func (c *Client) requestWithCursor(ctx context.Context, method, path string, body any, cursor string) (*http.Response, error) {
	request, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if cursor != "" {
		request.Header.Set("Last-Event-ID", cursor)
	}
	return c.send(request)
}

func (c *Client) newRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, c.url+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return request, nil
}

func (c *Client) send(request *http.Request) (*http.Response, error) {
	return c.sendAcceptingStatus(request, 0)
}

func (c *Client) sendAcceptingStatus(request *http.Request, extraStatus int) (*http.Response, error) {
	request.Header.Set("Authorization", "Bearer "+c.DeviceToken())
	request.Header.Set("User-Agent", appinfo.UserAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != extraStatus && (response.StatusCode < 200 || response.StatusCode >= 300) {
		return nil, remoteFailure(request.URL.Path, response)
	}
	return response, nil
}

// remoteFailure turns a non-2xx answer into the error a caller sees, keeping the
// typed protocol cause when the route has one.
func remoteFailure(path string, response *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
	_ = response.Body.Close()
	if path == "/v1/commands" && response.StatusCode == http.StatusServiceUnavailable {
		var reply commandReply
		if json.Unmarshal(body, &reply) == nil && reply.Error == unknownOutcomeCode {
			return ErrCommandOutcomeUnknown
		}
	}
	err := fmt.Errorf("remote host returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	if cause := directoryErrorCause(path, response.StatusCode); cause != nil {
		return fmt.Errorf("%v: %w", err, cause)
	}
	if cause := shellOverBudgetCause(path, response.StatusCode, body); cause != nil {
		return fmt.Errorf("%v: %w", err, cause)
	}
	return err
}

// shellOverBudgetCause recognizes the host refusing a shell snapshot because the
// conversation list alone does not fit its budget. The host names the fallback
// in the same answer (the full snapshot), so a client can take it instead of
// leaving the phone with no conversation list at all.
func shellOverBudgetCause(path string, status int, body []byte) error {
	if path != "/v1/snapshot" || status != http.StatusInternalServerError {
		return nil
	}
	if !bytes.Contains(body, []byte(`"shell-over-budget"`)) {
		return nil
	}
	return wire.ErrShellOverBudget
}

// Pair exchanges a one-time pairing code for a device token and adopts that
// token: the client is authenticated from this call on. It sends neither a
// credential nor a protocol version because the exchange is the endpoint a
// brand-new client reaches before it has either. Requests that need the new
// credential should start after Pair returns.
func (c *Client) Pair(ctx context.Context, code, deviceName string) (Device, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := c.newRequest(ctx, http.MethodPost, "/v1/pair", struct {
		Code       string `json:"code"`
		DeviceName string `json:"deviceName"`
	}{code, deviceName})
	if err != nil {
		return Device{}, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return Device{}, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Device{}, remoteFailure(request.URL.Path, response)
	}
	defer response.Body.Close()
	var body struct {
		Device Device `json:"device"`
		Token  string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<10)).Decode(&body); err != nil {
		return Device{}, err
	}
	if len(body.Token) < minDeviceTokenLength || body.Device.ID == "" {
		return Device{}, errors.New("remote host returned an incomplete pairing response")
	}
	c.tokenMu.Lock()
	c.token = body.Token
	c.tokenMu.Unlock()
	return body.Device, nil
}

// Devices lists the host's paired clients. It needs read scope, so a control
// device may call it and an admin device may act on the result.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := requestJSON[struct {
		Devices []Device `json:"devices"`
	}](ctx, c, http.MethodGet, "/v1/devices", nil, 64<<10)
	return body.Devices, err
}

// RevokeDevice removes a device's authority on the host. The very next request
// from that device fails, without a restart.
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	response, err := c.request(ctx, http.MethodPost, "/v1/devices/revoke", struct {
		ID string `json:"id"`
	}{id})
	if err != nil {
		return err
	}
	return response.Body.Close()
}

const maxSessionScopeIDs = 128

// maxCommandBytes 是一条远程命令的请求体上限，握手把它作为公开事实报给客户端。
const maxCommandBytes = 4 << 20

func scopedPath(path string, sessionIDs ...string) (string, error) {
	query, err := scopeValues(sessionIDs)
	if err != nil {
		return "", err
	}
	if encoded := query.Encode(); encoded != "" {
		return path + "?" + encoded, nil
	}
	return path, nil
}

// scopeValues turns a session selection into the repeated sessionId query. It is
// the one place the scope limit and the empty-ID rule live, so every scoped read
// refuses the same requests.
func scopeValues(sessionIDs []string) (url.Values, error) {
	if len(sessionIDs) > maxSessionScopeIDs {
		return nil, fmt.Errorf("session scope contains too many IDs (maximum %d)", maxSessionScopeIDs)
	}
	query := make(url.Values)
	for _, id := range sessionIDs {
		if id == "" {
			return nil, errors.New("session scope contains an empty ID")
		}
		query.Add("sessionId", id)
	}
	return query, nil
}

func (c *Client) Bootstrap(ctx context.Context) (contracts.Snapshot, error) { return c.Snapshot(ctx) }
func (c *Client) Snapshot(ctx context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	path, err := scopedPath("/v1/snapshot", sessionIDs...)
	if err != nil {
		return contracts.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start, revision := c.mirrorPosition()
	response, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return contracts.Snapshot{}, err
	}
	snapshot, err := decodeResponse[contracts.Snapshot](response, 64<<20)
	if err != nil {
		return contracts.Snapshot{}, err
	}
	if err := c.storeSnapshot(snapshot, start, revision, response.Header.Get(streamEpochHeader)); err != nil {
		return contracts.Snapshot{}, err
	}
	return snapshot, nil
}

// Shell fetches the first screen instead of the whole snapshot: conversations,
// groups and the newest transcript tails, with the lazy domain list the host
// trimmed away (protocol §10.3, gates R3/R4). It deliberately does not replace
// the client's mirror: a shell is a screen, not a state, and treating it as one
// would drop every message the tail cut off.
func (c *Client) Shell(ctx context.Context, sessionIDs ...string) (wire.ShellSnapshot, error) {
	query, err := scopeValues(sessionIDs)
	if err != nil {
		return wire.ShellSnapshot{}, err
	}
	query.Set("shell", "1")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[wire.ShellSnapshot](ctx, c, http.MethodGet, "/v1/snapshot?"+query.Encode(), nil, wire.ShellSnapshotBytes)
}

// Messages reads one page of a conversation's transcript, in conversation order.
// after is the previous page's NextAfter ("" for the first page), which is how a
// client walks the history the shell's tail left out. The page carries the
// revision and sequence it was read at, so a client can tell whether a patch it
// already applied covers it.
func (c *Client) Messages(ctx context.Context, sessionID string, limit int, after string) (wire.MessagePage, error) {
	if sessionID == "" {
		return wire.MessagePage{}, errors.New("message page needs a session ID")
	}
	query, err := scopeValues([]string{sessionID})
	if err != nil {
		return wire.MessagePage{}, err
	}
	query.Set("limit", strconv.Itoa(limit))
	if after != "" {
		query.Set("after", after)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// The host caps ordinary pages at wire.MessagePageBytes, but deliberately
	// serves one oversized message so an anchor can always advance. Do not apply
	// a second byte limit here: it would truncate that legal single-message page
	// before the decoder can read its nextAfter anchor.
	return requestJSON[wire.MessagePage](ctx, c, http.MethodGet, "/v1/state/messages?"+query.Encode(), nil, 0)
}

// LocalSnapshot returns the state the client has built from the frames it has
// seen: the last snapshot it fetched or received, plus every patch applied
// since. It is a copy, so a caller cannot reach into the client's mirror.
func (c *Client) LocalSnapshot() contracts.Snapshot {
	c.localMu.Lock()
	defer c.localMu.Unlock()
	return contracts.CloneSnapshot(c.local)
}

// SnapshotRevision reports the revision of the client's mirror without copying
// it. It is what a caller compares against a fetched domain value to decide
// whether the mirror already covers that read.
func (c *Client) SnapshotRevision() uint64 {
	_, revision := c.mirrorPosition()
	return revision
}

func (c *Client) mirrorPosition() (string, uint64) {
	c.localMu.Lock()
	defer c.localMu.Unlock()
	return c.epoch, c.local.Revision
}

// State fetches one domain of the host's state instead of the whole snapshot. It
// is the client half of lazy hydration: the value comes back as the section's
// own JSON, decoded into the caller's typed target by wire.DomainValueReply.
// The optional session IDs scope the read exactly like a subscription, so a
// scoped client never learns more than its subscription would have sent.
func (c *Client) State(ctx context.Context, domain string, sessionIDs ...string) (wire.DomainValueReply, error) {
	if strings.TrimSpace(domain) == "" {
		return wire.DomainValueReply{}, errors.New("state domain is required")
	}
	path, err := scopedPath("/v1/state/"+url.PathEscape(domain), sessionIDs...)
	if err != nil {
		return wire.DomainValueReply{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[wire.DomainValueReply](ctx, c, http.MethodGet, path, nil, 64<<20)
}

var errSupersededHost = errors.New("the host restarted during this read; refresh the snapshot")

func (c *Client) storeSnapshot(snapshot contracts.Snapshot, start string, revision uint64, epoch string) error {
	owned := contracts.CloneSnapshot(snapshot)
	c.localMu.Lock()
	defer c.localMu.Unlock()
	// Revision numbers can repeat after a restart. A competing read or stream
	// that established another host epoch wins, regardless of revision.
	if c.epoch == epoch {
		current := c.local.Revision
		reset := start == epoch && current < revision
		changed := start != epoch || current != revision
		if reset || (changed && snapshot.Revision <= current) {
			return nil
		}
	} else if c.epoch != start {
		return errSupersededHost
	}
	c.epoch, c.local = epoch, owned
	return nil
}

// adoptFrame folds one decoded frame into the local mirror through the same
// contracts.FoldEvent the desktop shell uses. A whole snapshot replaces the
// mirror and aligns its revision, keeping the collections the host declared
// unchanged for this subscriber; a patch merges into it. A stale patch is
// normal: a reconnect replays frames the mirror already holds, and the patch
// contract is idempotent. Any other failure is returned so the caller can report
// it instead of passing a frame that left the mirror wrong.
func (c *Client) adoptFrame(stream *clientEventStream, event contracts.Event) error {
	// Subscribers own the delivered event. Copy only incoming collections;
	// FoldEvent can still retain unchanged sections without copying them.
	if event.Snapshot != nil {
		owned := contracts.CloneSnapshot(*event.Snapshot)
		event.Snapshot = &owned
	}
	c.localMu.Lock()
	defer c.localMu.Unlock()
	base := c.local
	if c.epoch != stream.epoch {
		if c.epoch != stream.start || event.Update != nil {
			return errSupersededHost
		}
		// Never inherit collections or a patch baseline from a prior listener.
		base = contracts.Snapshot{}
	}
	next, _, err := contracts.FoldEvent(base, event)
	if err != nil {
		return err
	}
	stream.start, c.epoch, c.local = stream.epoch, stream.epoch, next
	return nil
}
func (c *Client) submit(ctx context.Context, operation contracts.Operation) error {
	if send, ok := operation.(contracts.SendMessage); ok && send.Send != nil && send.Send.RequestID != "" {
		return c.SubmitWithID(ctx, send.Send.RequestID, operation)
	}
	return c.SubmitWithID(ctx, crand.Text(), operation)
}

// ErrCommandOutcomeUnknown requires reconciliation, not a fresh command ID.
var ErrCommandOutcomeUnknown = errors.New("command outcome unknown; verify the result on the host before retrying")

// SettingsConflict carries the settings to review before making a new edit.
// This is not a global revision: applying it must not advance the event cursor.
type SettingsConflict struct {
	Current contracts.Settings
}

func (e *SettingsConflict) Error() string { return contracts.ErrSettingsChanged.Error() }
func (e *SettingsConflict) Unwrap() error { return contracts.ErrSettingsChanged }

// A caller-owned ID keeps a retry bound to the original host receipt.
func (c *Client) SubmitWithID(ctx context.Context, commandID string, operation contracts.Operation) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	submission := commandSubmission{CommandID: commandID, Operation: operation}
	var extraStatus int
	switch request := operation.(type) {
	case contracts.SaveProvider, contracts.DeleteProvider, contracts.AnswerQuestion:
		extraStatus = http.StatusConflict
	case contracts.UpdateSettings:
		if request.Settings == nil {
			return errors.New("settings payload is required")
		}
		extraStatus = http.StatusConflict
		settings := *request.Settings
		submission.ExpectedRevision, settings.Revision = settings.Revision, 0
		request.Settings = &settings
		submission.Operation = request
	}
	request, err := c.newRequest(ctx, http.MethodPost, "/v1/commands", submission)
	if err != nil {
		return err
	}
	response, err := c.sendAcceptingStatus(request, extraStatus)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var reply commandReply
	// A commandId is part of the request body budget and can legitimately be
	// much larger than the usual small response limit. Keep the decoder bounded
	// by separate command-size budgets for the receipt and a settings patch.
	if err := json.NewDecoder(io.LimitReader(response.Body, 2*maxCommandBytes)).Decode(&reply); err != nil {
		return err
	}
	if response.StatusCode == http.StatusConflict && reply.Error == errCommandIDConflict.Error() {
		return errCommandIDConflict
	}
	if reply.CommandID != commandID {
		return errors.New("remote command receipt does not match the submitted command")
	}
	if !reply.OK || response.StatusCode == http.StatusConflict {
		if reply.Error == unknownOutcomeCode {
			return ErrCommandOutcomeUnknown
		}
		if reply.Error == questionClosedCode {
			return contracts.ErrQuestionClosed
		}
		if reply.Error == staleProviderCode {
			return contracts.ErrProviderConfigurationChanged
		}
		if submission.ExpectedRevision != 0 && reply.Error == staleRevisionCode {
			var conflict SettingsConflict
			if reply.Patch == nil || reply.Patch.Domain != contracts.DomainSettings ||
				json.Unmarshal(reply.Patch.Value, &conflict.Current) != nil || conflict.Current.Revision == 0 {
				return contracts.ErrSettingsChanged
			}
			return &conflict
		}
		if reply.Error != "" {
			return errors.New(reply.Error)
		}
		return errors.New("remote command failed")
	}
	return nil
}
func (c *Client) ListDirectories(ctx context.Context, request contracts.DirectoryRequest) (contracts.DirectoryListing, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[contracts.DirectoryListing](ctx, c, http.MethodPost, "/v1/directories", request, 0)
}
func (c *Client) ListDirectoryLocations(ctx context.Context, request contracts.DirectoryRequest) (contracts.DirectoryLocations, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[contracts.DirectoryLocations](ctx, c, http.MethodPost, "/v1/directory-locations", request, 0)
}
func (c *Client) CreateDirectory(ctx context.Context, request contracts.DirectoryCreateRequest) (contracts.DirectoryListing, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[contracts.DirectoryListing](ctx, c, http.MethodPost, "/v1/directory-create", request, 0)
}
func (c *Client) Subscribe(ctx context.Context, sessionIDs ...string) (<-chan contracts.Event, error) {
	path, err := scopedPath("/v1/events", sessionIDs...)
	if err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-c.done:
			cancel()
		case <-streamCtx.Done():
		}
	}()
	body, err := c.openEventStream(streamCtx, path, "", eventReadTimeout)
	if err != nil {
		cancel()
		return nil, err
	}
	events := make(chan contracts.Event, 256)
	go func() {
		defer close(events)
		defer cancel()
		publishConnection := func(kind contracts.EventKind) bool {
			select {
			case <-streamCtx.Done():
				return false
			case events <- contracts.Event{Kind: kind}:
				return true
			}
		}
		var reconnect reconnectBackoff
		var lastID string
		disconnected := false
		for {
			var pendingID string
			scanner := bufio.NewScanner(body)
			scanner.Buffer(make([]byte, 4096), 64<<20)
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "id: ") {
					pendingID = strings.TrimPrefix(line, "id: ")
					continue
				}
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				var frame wire.Frame
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &frame); err != nil {
					break
				}
				event := frame.Native()
				if err := c.adoptFrame(body, event); errors.Is(err, errSupersededHost) {
					lastID = ""
					break
				} else if err != nil {
					// 一个不能应用的帧说明两侧的域已经分叉：继续投影会展示错误的状态，
					// 丢掉它又是静默的。协议用 error 帧表达这件事，调用方必须看到。
					event = contracts.Event{
						Kind:     contracts.EventError,
						Error:    err.Error(),
						Text:     err.Error(),
						Revision: event.Revision,
						Sequence: event.Sequence,
					}
				}
				if event.Kind != "" && event.Kind != contracts.EventError {
					// Headers can arrive even when the body is cut off. Only a
					// usable event proves the subscription has recovered.
					if disconnected && !publishConnection(contracts.EventConnectionConnected) {
						_ = body.Close()
						return
					}
					disconnected = false
					reconnect.reset()
				}
				select {
				case events <- event:
					if pendingID != "" {
						lastID = pendingID
					}
					pendingID = ""
				case <-streamCtx.Done():
					_ = body.Close()
					return
				}
			}
			_ = body.Close()
			if streamCtx.Err() != nil {
				return
			}
			if !disconnected {
				if !publishConnection(contracts.EventConnectionDisconnected) {
					return
				}
				disconnected = true
			}
			for {
				if !waitReconnect(streamCtx, c.wake, reconnect.next()) {
					return
				}
				var err error
				body, err = c.openEventStream(streamCtx, path, lastID, eventReadTimeout)
				if err != nil {
					continue
				}
				break
			}
		}
	}()
	return events, nil
}

// The host answers every subscription with a heartbeat every 15 seconds
// (internal/remote/server.go). Two missed heartbeats are a silent connection;
// waiting for four made a dead link look alive for a whole minute.
const eventReadTimeout = 30 * time.Second

type clientEventStream struct {
	io.ReadCloser
	start, epoch string
}

func (c *Client) openEventStream(ctx context.Context, path, cursor string, idle time.Duration) (*clientEventStream, error) {
	start, _ := c.mirrorPosition()
	attempt, cancel := context.WithCancel(ctx)
	response, err := c.requestWithCursor(attempt, http.MethodGet, path, nil, cursor)
	if err != nil {
		cancel()
		return nil, err
	}
	response.Body = eventReadBody{ReadCloser: response.Body, cancel: cancel, idle: idle}
	body, err := streamBody(response)
	if err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	return &clientEventStream{ReadCloser: body, start: start, epoch: response.Header.Get(streamEpochHeader)}, nil
}

type eventReadBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	idle   time.Duration
}

func (b eventReadBody) Read(p []byte) (int, error) {
	// Only time actual network reads. A busy event consumer may pause reading.
	timer := time.AfterFunc(b.idle, b.cancel)
	defer timer.Stop()
	return b.ReadCloser.Read(p)
}

func (b eventReadBody) Close() error {
	b.cancel()
	return b.ReadCloser.Close()
}

// streamBody unwraps the transport's view of the event stream. Go's transport
// adds Accept-Encoding: gzip to a request that states no encoding and inflates
// the answer itself, which it reports through Uncompressed. When a caller set
// the header explicitly the transport leaves the bytes compressed, so this
// reader inflates them and owns closing the connection body with it.
func streamBody(response *http.Response) (io.ReadCloser, error) {
	if response.Uncompressed || !strings.EqualFold(response.Header.Get("Content-Encoding"), "gzip") {
		return response.Body, nil
	}
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		return nil, fmt.Errorf("event stream inflate: %w", err)
	}
	return inflatedBody{Reader: reader, body: response.Body}, nil
}

// inflatedBody is one compressed event stream. Closing it closes both the
// inflater and the connection the bytes arrived on.
type inflatedBody struct {
	*gzip.Reader
	body io.ReadCloser
}

func (b inflatedBody) Close() error {
	if err := b.Reader.Close(); err != nil {
		_ = b.body.Close()
		return err
	}
	return b.body.Close()
}

type reconnectBackoff struct {
	delay time.Duration
}

func (b *reconnectBackoff) reset() { b.delay = 0 }

func (b *reconnectBackoff) next() time.Duration {
	if b.delay == 0 {
		// A blip is the common case on a phone that changed networks or woke
		// from sleep. Wait long enough not to hammer a host that is down, and
		// short enough that the stream is back before the person notices.
		b.delay = 250 * time.Millisecond
		return b.delay
	}
	b.delay = min(b.delay*2, 30*time.Second)
	// Equal jitter spreads clients across the upper half of each growing
	// interval. The maximum delay stays bounded even during a long outage.
	half := b.delay / 2
	return half + time.Duration(rand.Int64N(int64(b.delay-half)+1))
}

// waitReconnect waits for the retry timer, a cancellation, or a nudge from the
// caller. A nudge means the network was just seen to come back, so the wait it
// interrupts would only make the person stare at a stale screen.
func waitReconnect(ctx context.Context, wake <-chan struct{}, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return true
	case <-timer.C:
		return true
	}
}

func (c *Client) Close() error {
	c.once.Do(func() { close(c.done); c.http.CloseIdleConnections() })
	return nil
}
