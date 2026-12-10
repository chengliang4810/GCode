// Package remote adapts the Go core at actual device boundaries.
package remote

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
)

// Server is one listener over the core. There is no shared token: every caller
// states its protocol version and authenticates as a paired device, whose scope
// decides which routes it may call.
type Server struct {
	Core contracts.Service
	// Devices is the host's paired-client table. It is the only source of
	// authority; a request without a live device fails.
	Devices *Devices
	// Meta 是这次监听公开的身份与构建信息；ID 来自配置目录的 host.json。
	Meta   HostMeta
	BootID string
	// Now is the clock the command ledger uses to expire its rows. nil means
	// time.Now; a test injects a controllable clock to exercise the ten-minute
	// window without sleeping.
	Now func() time.Time
	// OnDevicesChanged publishes authorization changes at the network boundary.
	OnDevicesChanged func()
	// LoopbackPreviewPorts is the host operator's comma-separated allowlist.
	LoopbackPreviewPorts string
	// TerminalDevices is the immutable allowlist set by the local host operator.
	TerminalDevices map[string]bool
}

func (s Server) Handler() (http.Handler, error) {
	if s.Core == nil {
		return nil, errors.New("remote server requires a core service")
	}
	if s.Devices == nil {
		return nil, errors.New("remote server requires a device table")
	}
	previewAllowlist, err := previewPorts(s.LoopbackPreviewPorts)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc(loopbackPreviewRoute, loopbackPreviewHandler(previewAllowlist))
	streamID := rand.Text()
	// The ledger and the receipt hub live as long as this listener: the dedup
	// window is per host process (§4.3), and a receipt belongs to the streams
	// open right now, not to a durable per-device inbox.
	ledger := newIdempotencyLedger(s.Now)
	receipts := newReceiptHub()
	mux.HandleFunc("GET /v1/handshake", s.handshake)
	mux.HandleFunc("GET /v1/health", s.health)
	s.pairingHandlers(mux)
	s.deviceHandlers(mux)
	s.resourceHandlers(mux)
	s.linkedFileHandlers(mux)
	s.workspaceFileHandlers(mux)
	s.gitHistoryHandlers(mux)
	s.terminalHandlers(mux)
	s.providerKeyHandlers(mux)
	s.providerConfigurationHandlers(mux)
	s.providerLogoHandlers(mux)
	s.modelMetadataHandlers(mux)
	mux.HandleFunc("POST "+assistancePath, s.promptAssistance)
	s.trajectoryHandlers(mux)
	s.applicationUsageHandlers(mux)
	s.workflowJournalHandlers(mux)
	s.instructionHandlers(mux)
	mux.HandleFunc("GET /v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		shell, valid := shellRequested(r)
		if !valid {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "shell 只接受 1；省略它表示取完整快照",
			})
			return
		}
		sessionIDs, err := sessionScopeFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		snapshot, err := s.Core.Snapshot(r.Context(), sessionIDs...)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		remoteSnapshot(&snapshot)
		s.terminalProjection(r, &snapshot)
		if shell {
			// ?shell=1 是同一路由的另一种表示（首屏外壳，协议 §10.3），不是第二
			// 个端点：路由表仍只有一条 GET /v1/snapshot。
			s.shellSnapshot(w, r, snapshot, sessionIDs)
			return
		}
		writeJSON(w, snapshot)
	})
	mux.HandleFunc("POST /v1/commands", s.commandHandler(ledger, receipts))
	// The per-domain read is the lazy half of the snapshot: a client that only
	// needs one section asks for it here instead of refetching everything.
	s.stateHandlers(mux)
	mux.HandleFunc("POST /v1/directories", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ProjectDirectoryService)
		if !ok {
			http.Error(w, "directory browsing unavailable", http.StatusNotImplemented)
			return
		}
		var request contracts.DirectoryRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
			http.Error(w, "invalid directory request", 400)
			return
		}
		result, err := service.ListDirectories(r.Context(), request)
		if err != nil {
			writeDirectoryError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /v1/directory-locations", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ProjectDirectoryService)
		if !ok {
			http.Error(w, "directory browsing unavailable", http.StatusNotImplemented)
			return
		}
		var request contracts.DirectoryRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
			http.Error(w, "invalid location request", 400)
			return
		}
		result, err := service.ListDirectoryLocations(r.Context(), request)
		if err != nil {
			writeDirectoryError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("POST /v1/directory-create", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ProjectDirectoryCreator)
		if !ok {
			http.Error(w, "directory creation unavailable", http.StatusNotImplemented)
			return
		}
		var request contracts.DirectoryCreateRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
			http.Error(w, "invalid directory request", 400)
			return
		}
		result, err := service.CreateDirectory(r.Context(), request)
		if err != nil {
			writeDirectoryError(w, err)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		device, _ := r.Context().Value(terminalDeviceKey{}).(Device)
		revoked, active := s.Devices.revocationSignal(device.ID)
		if !active {
			Unauthorized(w)
			return
		}
		sessionIDs, err := sessionScopeFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var after uint64
		resuming := false
		if epoch, cursor, found := strings.Cut(r.Header.Get("Last-Event-ID"), ":"); found && epoch == streamID {
			resuming = true
			after, err = strconv.ParseUint(cursor, 10, 64)
			if err != nil {
				http.Error(w, "invalid event cursor", http.StatusBadRequest)
				return
			}
		}
		var stream <-chan contracts.Event
		if resume, ok := s.Core.(contracts.EventResumeService); ok && resuming {
			stream, err = resume.SubscribeFrom(r.Context(), after, sessionIDs...)
		} else {
			stream, err = s.Core.Subscribe(r.Context(), sessionIDs...)
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		// Receipts are joined to this stream, not to the core's event channel:
		// they describe what happened to a submission on this connection, and
		// they carry no state, so they must not advance the resume cursor.
		receiptFrames, stopReceipts := receipts.subscribe(sessionIDs)
		defer stopReceipts()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		controller := http.NewResponseController(w)
		// One gzip stream spans the whole response, so the encoding is declared
		// before the first frame and only for a caller that asked for it. A
		// request without Accept-Encoding keeps the identity bytes it always
		// got; Go's transport adds the header by itself, so the bundled client
		// lands on the compressed path without setting anything.
		var frames io.Writer = w
		var compressed *gzip.Writer
		if acceptsGzip(r.Header.Get("Accept-Encoding")) {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			compressed = gzip.NewWriter(w)
			defer compressed.Close()
			frames = compressed
		}
		// flushFrame pushes one frame through every buffer in front of the
		// socket: the gzip writer compresses into its own block-sized buffer and
		// the connection has its own, so both must be flushed or a frame waits
		// for the next one to fill the buffer.
		flushFrame := func() bool {
			if compressed != nil {
				if err := compressed.Flush(); err != nil {
					return false
				}
			}
			return controller.Flush() == nil
		}
		writeFrame := func(write func() error) bool {
			_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if write() != nil || !flushFrame() {
				return false
			}
			// Keep the deadline scoped to this write. Once a connection's
			// deadline expires, setting a later one may not revive it.
			_ = controller.SetWriteDeadline(time.Time{})
			return true
		}
		isRevoked := func() bool {
			select {
			case <-revoked:
				return true
			default:
				return false
			}
		}
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-revoked:
				return
			case <-heartbeat.C:
				if !writeFrame(func() error {
					_, err := io.WriteString(frames, ": heartbeat\n\n")
					return err
				}) {
					return
				}
			case event, ok := <-stream:
				if !ok || isRevoked() {
					return
				}
				if event.Snapshot != nil {
					snapshot := *event.Snapshot
					remoteSnapshot(&snapshot)
					s.terminalProjection(r, &snapshot)
					event.Snapshot = &snapshot
				}
				s.terminalEvent(r, &event)
				data, err := json.Marshal(event)
				if err != nil {
					return
				}
				if !writeFrame(func() error {
					_, err := fmt.Fprintf(frames, "id: %s:%d\ndata: %s\n\n", streamID, event.Sequence, data)
					return err
				}) {
					return
				}
			case receipt, ok := <-receiptFrames:
				if !ok || isRevoked() {
					return
				}
				data, err := json.Marshal(receipt)
				if err != nil {
					return
				}
				// A receipt frame states no sequence and gets no id line: the
				// cursor belongs to state frames, and a replay cursor advanced by
				// a receipt would skip real events after a reconnect.
				if !writeFrame(func() error {
					_, err := fmt.Fprintf(frames, "data: %s\n\n", data)
					return err
				}) {
					return
				}
			}
		}
	})
	return s.authorize(mux), nil
}

// authorize is the single gate every request passes. Order matters and is part
// of the protocol: state the version, prove you are a device, then hold the
// scope the route needs. A route that is missing from RouteScopes is refused
// rather than guessed, and every failure is the same unauthorized body so a
// caller cannot probe for valid tokens, revoked devices or existing routes.
func (s Server) authorize(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		_, pattern := mux.Handler(r)
		need, known := routeScope(r.Method, pattern)
		if !known {
			Unauthorized(w)
			return
		}
		if need == ScopePair {
			// The handshake and the pairing exchange are the two routes a
			// client reaches before it can state a version. They still limit
			// themselves: the handshake answers from memory and the pairing
			// exchange enforces the code rules.
			mux.ServeHTTP(w, r)
			return
		}
		version, present := ParseProtocolHeader(r)
		if !present || version != contracts.RemoteProtocolVersion {
			ProtocolMismatch(w, version)
			return
		}
		device, err := s.Devices.Authorize(bearerToken(r))
		if err != nil {
			Unauthorized(w)
			return
		}
		if !Allows(device.Scope, need) {
			ScopeDenied(w)
			return
		}
		r = s.terminalContext(r, device)
		if pattern == "POST /v1/commands" || pattern == "GET /v1/provider-configurations" {
			r = r.WithContext(context.WithValue(r.Context(), deviceScopeKey{}, device.Scope))
		}
		mux.ServeHTTP(w, r)
	})
}

// routeScope resolves the canonical scope of the matched pattern. ServeMux
// returns either a method-qualified pattern or a bare path, so both shapes map
// to the "METHOD /path" keys of RouteScopes.
func routeScope(method, pattern string) (Scope, bool) {
	if pattern == "" {
		return "", false
	}
	key := pattern
	if !strings.Contains(key, " ") {
		key = method + " " + key
	}
	scope, known := RouteScopes[key]
	return scope, known
}

// acceptsGzip reports whether the caller named gzip in Accept-Encoding. Only an
// explicit mention counts: an absent header keeps the uncompressed stream, so a
// client that cannot inflate never receives bytes it has to guess about. A
// quality of zero is a refusal, not a preference.
func acceptsGzip(header string) bool {
	accepted := false
	for _, token := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(token), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality := 1.0
		for _, param := range strings.Split(params, ";") {
			value, found := strings.CutPrefix(strings.TrimSpace(param), "q=")
			if !found {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				quality = parsed
			}
		}
		if quality > 0 {
			accepted = true
		}
	}
	return accepted
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return ""
	}
	return header[len("Bearer "):]
}

// requestOrigin is the address a pairing attempt is counted against: the origin
// the listener saw, never a client-supplied header.
func requestOrigin(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// pairingHandlers serves the exchange a device uses to become a client, plus
// the code an admin device hands to the next one.
func (s Server) pairingHandlers(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		// A browser page can reach this endpoint without reading credentials;
		// a native client never sends Origin. The content type check is the
		// second half of the same defence (§7.2).
		if r.Header.Get("Origin") != "" {
			writeProtocolError(w, http.StatusForbidden, ProtocolError{
				Error:   "pairing-origin",
				Message: "配对请求不得来自浏览器页面，请在客户端内完成配对",
			})
			return
		}
		if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
			writeProtocolError(w, http.StatusUnsupportedMediaType, ProtocolError{
				Error:   "pairing-content-type",
				Message: "配对请求必须使用 application/json",
			})
			return
		}
		var request struct {
			Code       string `json:"code"`
			DeviceName string `json:"deviceName"`
		}
		// Fields the protocol does not require today (platform, arch, app) are
		// tolerated: adding an optional field must never break a client.
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		if err := decoder.Decode(&request); err != nil {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "配对请求无法解析",
			})
			return
		}
		device, token, err := s.Devices.pairFrom(requestOrigin(r), request.Code, request.DeviceName)
		if err != nil {
			writePairingFailure(w, err)
			return
		}
		// The relay learns the new credential before the answer leaves, so a
		// device that connects back immediately is not refused by a table that
		// has not caught up yet. The callback gets the token because the relay
		// only needs to store its hash; nothing here logs it.
		if s.OnDevicesChanged != nil {
			s.OnDevicesChanged()
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, struct {
			Device Device `json:"device"`
			Token  string `json:"token"`
		}{device, token})
	})
	mux.HandleFunc("POST /v1/pair/code", func(w http.ResponseWriter, r *http.Request) {
		code, expires, err := s.Devices.IssueCode()
		if err != nil {
			writeProtocolError(w, http.StatusInternalServerError, ProtocolError{
				Error:   "pairing-code-unavailable",
				Message: "宿主无法生成配对码",
			})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, struct {
			Code      string    `json:"code"`
			ExpiresAt time.Time `json:"expiresAt"`
		}{code, expires.UTC()})
	})
}

// deviceHandlers lists paired clients and revokes one. Revocation is read from
// the in-memory table on every request, so the next call from that device fails
// without restarting the host.
func (s Server) deviceHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, struct {
			Devices []Device `json:"devices"`
		}{s.Devices.List()})
	})
	mux.HandleFunc("POST /v1/devices/revoke", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID string `json:"id"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		if err := decoder.Decode(&request); err != nil || strings.TrimSpace(request.ID) == "" {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "撤销请求需要一个设备 ID",
			})
			return
		}
		err := s.Devices.Revoke(request.ID)
		if s.OnDevicesChanged != nil && !errors.Is(err, errDeviceNotFound) {
			s.OnDevicesChanged()
		}
		if err != nil {
			failure := ProtocolError{Error: "unknown-device", Message: "设备不存在或已被撤销"}
			if !errors.Is(err, errDeviceNotFound) {
				failure = ProtocolError{Error: "device-revoke-failed", Message: "设备已在本进程内失效，但写入设备表失败"}
			}
			writeProtocolError(w, http.StatusNotFound, failure)
			return
		}
		writeJSON(w, struct {
			OK bool `json:"ok"`
		}{true})
	})
}

// writePairingFailure maps the pairing rules to their status codes. No branch
// echoes the submitted code, and the caller cannot tell a wrong code from an
// expired one beyond the shared "invalid or expired" text.
func writePairingFailure(w http.ResponseWriter, err error) {
	var limited *pairingLimitError
	switch {
	case errors.Is(err, errPairingRequest):
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: "配对请求需要配对码与设备名称",
		})
	case errors.Is(err, ErrPairingCode):
		writeProtocolError(w, http.StatusUnauthorized, ProtocolError{
			Error:   "pairing-code-invalid",
			Message: "配对码无效或已过期，请在宿主上重新生成",
		})
	case errors.As(err, &limited):
		// A time-based refusal tells the client when to retry; a permanent one
		// (the device ceiling) must not invent a wait.
		if limited.retryAfter > 0 {
			seconds := int(limited.retryAfter.Seconds() + 0.999)
			w.Header().Set("Retry-After", strconv.Itoa(max(seconds, 1)))
		}
		writeProtocolError(w, http.StatusTooManyRequests, ProtocolError{
			Error:   ErrRateLimited.Error(),
			Message: "配对尝试过多，请稍后再试",
		})
	default:
		writeProtocolError(w, http.StatusInternalServerError, ProtocolError{
			Error:   "pairing-unavailable",
			Message: "宿主无法完成配对",
		})
	}
}

func sessionScopeFromRequest(r *http.Request) ([]string, error) {
	values, present := r.URL.Query()["sessionId"]
	if !present {
		return nil, nil
	}
	if len(values) > maxSessionScopeIDs {
		return nil, fmt.Errorf("session scope contains too many IDs (maximum %d)", maxSessionScopeIDs)
	}
	for _, id := range values {
		if id == "" {
			return nil, errors.New("session scope contains an empty ID")
		}
	}
	return values, nil
}

func remoteSnapshot(snapshot *contracts.Snapshot) {
	if snapshot.Runtime != nil {
		info := *snapshot.Runtime
		info.Remote = true
		snapshot.Runtime = &info
	}
}
func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// writeJSONStatus is writeJSON for an answer whose status code is part of the
// meaning (202 accepted, 200 replayed, 4xx refused).
func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
