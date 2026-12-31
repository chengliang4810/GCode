package remote

import (
	"bufio"
	"bytes"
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gcode/internal/appinfo"
	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

// Client speaks the remote protocol as one paired device. Its token is the
// device credential the pairing exchange issued; there is no shared token.
type Client struct {
	url, token string
	http       *http.Client
	done       chan struct{}
	once       sync.Once
	// local is the client's own mirror of the host state: the last complete
	// snapshot plus every patch applied since. The host still owns the truth;
	// the mirror exists so a subscriber reads typed state instead of replaying
	// frames itself.
	localMu     sync.Mutex
	local       contracts.Snapshot
	localTag    string
	deviceScope hostauth.Scope
	epoch       string
	// wake ends a reconnect wait early. It is armed by a caller that has just
	// seen the network come back or the app return to the screen; the wait it
	// interrupts was sized for a host that stays down.
	wake       chan struct{}
	routeMu    sync.Mutex
	route      context.Context
	invalidate context.CancelFunc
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

// clientOn builds a client whose connections come from dial. A nil dial keeps
// net/http's own dialer, so the ordinary constructors share this path.
func clientOn(host, token string, dial DialFunc) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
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
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		done: make(chan struct{}),
		wake: make(chan struct{}, 1),
	}
}

// Identity reads the stable, public name of the host this client reaches.
func (c *Client) Identity(ctx context.Context) (hostauth.Identity, error) {
	handshake, err := requestJSON[handshakeBody](ctx, c, http.MethodGet, "/v1/handshake", nil, HandshakeBudget)
	if err != nil {
		return hostauth.Identity{}, err
	}
	return hostauth.Identity{ID: handshake.HostID, Name: handshake.HostName}, nil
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
	return c.sendAcceptingStatus(request)
}

func (c *Client) sendAcceptingStatus(request *http.Request, extraStatus ...int) (*http.Response, error) {
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
		request.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	}
	request.Header.Set("User-Agent", appinfo.UserAgent)
	c.routeMu.Lock()
	client := c.http
	c.routeMu.Unlock()
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(extraStatus, response.StatusCode) && (response.StatusCode < 200 || response.StatusCode >= 300) {
		return nil, remoteFailure(request.URL.Path, response)
	}
	return response, nil
}

type pairingRequest struct {
	Code       string `json:"code"`
	DeviceName string `json:"deviceName"`
}

type Pairing struct {
	Device   Device `json:"device"`
	Token    string `json:"token"`
	HostID   string `json:"hostId"`
	HostName string `json:"hostName"`
}

func Pair(ctx context.Context, address string, dial DialFunc, code, deviceName string) (Pairing, error) {
	host, err := contracts.ValidateRemoteURL(address)
	if err != nil {
		return Pairing{}, err
	}
	// Relay pairing streams accept one request. Authenticated traffic uses a separate client.
	c := clientOn(host, "", dial)
	defer c.Close()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	reply, err := requestJSON[Pairing](ctx, c, http.MethodPost, "/v1/pair", pairingRequest{Code: code, DeviceName: deviceName}, 8<<10)
	if err != nil {
		return Pairing{}, err
	}
	if len(reply.Token) < minDeviceTokenLength || reply.Device.ID == "" || reply.HostID == "" {
		return Pairing{}, errors.New("remote host returned an incomplete pairing response")
	}
	return reply, nil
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
	start, revision := c.mirrorPosition()
	response, cached, err := c.openProjection(ctx, path)
	if err != nil {
		return contracts.Snapshot{}, err
	}
	snapshot, bodies, err := readProjection[contracts.Snapshot](response)
	if err != nil {
		return contracts.Snapshot{}, err
	}
	if err := bodies.restore(&snapshot, cached); err != nil {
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

// DeviceScope is the permission on the last authenticated event stream.
// The host still authorizes every command.
func (c *Client) DeviceScope() hostauth.Scope {
	c.localMu.Lock()
	defer c.localMu.Unlock()
	return c.deviceScope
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
	response, cached, err := c.openProjection(ctx, path)
	if err != nil {
		return wire.DomainValueReply{}, err
	}
	return readState(response, cached)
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
	c.localTag = ""
	return nil
}

// adoptFrame folds one decoded frame into the local mirror through the same
// projection.FoldEvent the desktop shell uses. A whole snapshot replaces the
// mirror and aligns its revision, keeping the collections the host declared
// unchanged for this subscriber; a patch merges into it. A stale patch is
// normal: a reconnect replays frames the mirror already holds, and the patch
// contract is idempotent. Any other failure is returned so the caller can report
// it instead of passing a frame that left the mirror wrong.
func (c *Client) adoptFrame(ctx context.Context, stream *clientEventStream, frame *contracts.Event, viewIDs []string) error {
	event := *frame
	// Subscribers own the delivered event. Copy only incoming collections;
	// FoldEvent can still retain unchanged sections without copying them.
	if event.Snapshot != nil {
		owned := contracts.CloneSnapshot(*event.Snapshot)
		event.Snapshot = &owned
	}
	c.localMu.Lock()
	defer c.localMu.Unlock()
	// 旧订阅等待写锁时，新订阅可能已写入同一宿主、同一版本的另一份快照。
	if err := ctx.Err(); err != nil {
		return err
	}
	base := c.local
	if c.epoch != stream.epoch {
		if c.epoch != stream.start || event.Update != nil {
			return errSupersededHost
		}
		// Never inherit collections or a patch baseline from a prior listener.
		base = contracts.Snapshot{}
	}
	next, applied, err := projection.FoldEvent(base, event)
	if err != nil {
		return err
	}
	if applied && len(viewIDs) != 0 && event.Update != nil && event.Replaces(contracts.DomainMessages) {
		if patch, ok := event.Update.(interface{ AffectedDomains() []contracts.Domain }); ok {
			frame.Update = projection.SelectSections(next, patch.AffectedDomains(), viewIDs)
		}
	}
	stream.start, c.epoch, c.local = stream.epoch, stream.epoch, next
	if event.Snapshot != nil || event.Update != nil {
		c.localTag = stream.tag
	}
	return nil
}
func (c *Client) submit(ctx context.Context, operation contracts.Operation) error {
	if send, ok := operation.(contracts.SendMessage); ok && send.RequestID != "" {
		return c.SubmitWithID(ctx, send.RequestID, operation)
	}
	return c.SubmitWithID(ctx, crand.Text(), operation)
}

// ErrCommandOutcomeUnknown requires reconciliation, not a fresh command ID.
var ErrCommandOutcomeUnknown = errors.New("command outcome unknown; verify the result on the host before retrying")

// SendRejected is a settled refusal, unlike a transport error or an unconfirmed outcome.
type SendRejected struct{ Reason string }

func (e *SendRejected) Error() string {
	if e.Reason == runChangedCode {
		return contracts.ErrRunChanged.Error()
	}
	return e.Reason
}

func (e *SendRejected) Is(target error) bool {
	return target == contracts.ErrRunChanged && e.Reason == runChangedCode
}

// SendReceiptResult interprets a matching HTTP or command.applied receipt.
func SendReceiptResult(ok bool, reason string) error {
	if ok {
		return nil
	}
	if reason == "" || reason == unknownOutcomeCode {
		return ErrCommandOutcomeUnknown
	}
	return &SendRejected{Reason: reason}
}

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
	var extraStatus []int
	switch request := operation.(type) {
	case contracts.SendMessage:
		extraStatus = []int{http.StatusBadRequest, http.StatusConflict}
	case contracts.SaveProvider, contracts.DeleteProvider, contracts.AnswerQuestion,
		contracts.StopMessage, contracts.RetryMessage, contracts.SteerQueuedMessage, contracts.RunQueuedMessage, contracts.ResumeQueue,
		contracts.EditQueuedMessage:
		extraStatus = []int{http.StatusConflict}
	case contracts.UpdateSettings:
		if request.Settings == nil {
			return errors.New("settings payload is required")
		}
		extraStatus = []int{http.StatusConflict}
		settings := *request.Settings
		submission.ExpectedRevision, settings.Revision = settings.Revision, 0
		request.Settings = &settings
		submission.Operation = request
	}
	request, err := c.newRequest(ctx, http.MethodPost, "/v1/commands", submission)
	if err != nil {
		return err
	}
	response, err := c.sendAcceptingStatus(request, extraStatus...)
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
	if _, sending := operation.(contracts.SendMessage); sending {
		return SendReceiptResult(reply.OK && response.StatusCode != http.StatusBadRequest, reply.Error)
	}
	if !reply.OK || response.StatusCode == http.StatusConflict {
		if reply.Error == unknownOutcomeCode {
			return ErrCommandOutcomeUnknown
		}
		if reply.Error == queueChangedCode {
			return contracts.ErrQueueChanged
		}
		if reply.Error == runChangedCode {
			return contracts.ErrRunChanged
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
func (c *Client) streamContext(ctx context.Context) (context.Context, context.CancelFunc) {
	streamCtx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-c.done:
			cancel()
		case <-streamCtx.Done():
		}
	}()
	return streamCtx, cancel
}

func (c *Client) Subscribe(ctx context.Context, sessionIDs ...string) (<-chan contracts.Event, error) {
	return c.subscribe(ctx, false, sessionIDs)
}

// SubscribeViews 将包含会话正文的整域补丁交付为独立的已解码投影，避免再次解析长历史。
func (c *Client) SubscribeViews(ctx context.Context, sessionIDs ...string) (<-chan contracts.Event, error) {
	return c.subscribe(ctx, true, sessionIDs)
}

func (c *Client) subscribe(ctx context.Context, asView bool, sessionIDs []string) (<-chan contracts.Event, error) {
	path, err := scopedPath("/v1/events", sessionIDs...)
	if err != nil {
		return nil, err
	}
	var viewIDs []string
	if asView {
		viewIDs = slices.Clone(sessionIDs)
	}
	streamCtx, cancel := c.streamContext(ctx)
	body, err := c.openEventStream(streamCtx, path, eventCursor{}, eventReadTimeout)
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
		var last eventCursor
		disconnected := false
		for {
			scanner := bufio.NewScanner(body)
			scanner.Buffer(make([]byte, 4096), projectionLimit)
			for {
				event, pendingID, err := body.readEvent(scanner)
				if err != nil {
					break
				}
				var reload bool
				if body.tag != "" && event.Snapshot == nil {
					c.localMu.Lock()
					if c.localTag != body.tag || c.epoch != body.epoch || c.local.Revision != event.Revision {
						c.localMu.Unlock()
						last.tag = ""
						break
					}
					held := c.local
					if event.MessagesUnchanged {
						held.Messages = nil
					}
					snapshot := contracts.CloneSnapshot(held)
					c.localMu.Unlock()
					event.Snapshot = &snapshot
				} else if err := c.adoptFrame(streamCtx, body, &event, viewIDs); errors.Is(err, errSupersededHost) {
					last = eventCursor{}
					break
				} else if err != nil {
					if streamCtx.Err() != nil {
						break
					}
					_, reload = event.Update.(*projectionPatch)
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
					if !reload && pendingID != "" {
						last = eventCursor{id: pendingID, tag: body.tag}
					}
				case <-streamCtx.Done():
					_ = body.Close()
					return
				}
				if reload {
					break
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
				body, err = c.openEventStream(streamCtx, path, last, eventReadTimeout)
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

type eventCursor struct {
	id, tag string
}

type clientEventStream struct {
	offered eventCursor
	tag     string
	io.ReadCloser
	start, epoch string
	cached       []contracts.File
}

func (c *Client) openEventStream(ctx context.Context, path string, cursor eventCursor, idle time.Duration) (*clientEventStream, error) {
	c.localMu.Lock()
	start := c.epoch
	if cursor.tag != c.localTag {
		cursor.tag = ""
	}
	c.localMu.Unlock()
	var response *http.Response
	var cached []contracts.File
	var cancel context.CancelFunc
	for {
		attempt, release, route := c.routeAttempt(ctx)
		var err error
		response, cached, err = c.requestProjection(attempt, path, cursor)
		if err == nil {
			cancel = release
			break
		}
		release()
		if ctx.Err() != nil || route.Err() == nil {
			return nil, err
		}
	}
	c.localMu.Lock()
	c.deviceScope = hostauth.Scope(response.Header.Get(deviceScopeHeader))
	c.localMu.Unlock()
	body := eventReadBody{ReadCloser: response.Body, cancel: cancel, idle: idle}
	return &clientEventStream{ReadCloser: body, offered: cursor, start: start, epoch: response.Header.Get(streamEpochHeader), cached: cached}, nil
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
	c.once.Do(func() {
		close(c.done)
		c.routeMu.Lock()
		client := c.http
		c.routeMu.Unlock()
		client.CloseIdleConnections()
	})
	return nil
}

// NetworkChanged retires the old pool even if the old HTTP/2 connection
// is still active. Let mutations finish there, but move resumable reads now.
func (c *Client) NetworkChanged() {
	c.routeMu.Lock()
	old := c.http
	if transport, ok := old.Transport.(*http.Transport); ok {
		next := *old
		next.Transport = transport.Clone()
		c.http = &next
	}
	if c.invalidate != nil {
		c.invalidate()
	}
	c.route, c.invalidate = context.WithCancel(context.Background())
	c.routeMu.Unlock()
	old.CloseIdleConnections()
	c.WakeNow()
}

func (c *Client) routeAttempt(ctx context.Context) (context.Context, context.CancelFunc, context.Context) {
	c.routeMu.Lock()
	if c.route == nil {
		c.route, c.invalidate = context.WithCancel(context.Background())
	}
	route := c.route
	c.routeMu.Unlock()
	attempt, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(route, cancel)
	return attempt, func() { stop(); cancel() }, route
}
