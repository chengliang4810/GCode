package model

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/appinfo"
	"gcode/internal/diagnostics"
	"gcode/internal/providerurl"
)

// Client owns the shared outbound HTTP transport, not Agent execution state.
type Client struct {
	HTTP          *http.Client
	RetryPolicy   RetryPolicy
	cacheRefusals sync.Map // target scope -> struct{}, learned only after a successful request without hints
}

// RequestTimeout is the time budget shared by HTTP response headers and context summaries.
const RequestTimeout = 5 * time.Minute

func NewClient() *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = RequestTimeout
	return &Client{RetryPolicy: DefaultRetryPolicy(), HTTP: &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type adapterTarget struct {
	model     Model
	scope     string
	skipCache bool
}

// adapter is the complete wire boundary. Adding a protocol does not change the
// Agent, shared transport, or SSE framing.
type adapter interface {
	path() string
	headers(http.Header, string)
	encode(Request, adapterTarget) (map[string]any, error)
	decoder() streamDecoder
}

type WireRecorder interface {
	AllowModelCapture() bool
	SaveModelCapture(diagnostics.Capture) error
}

// Gateway binds a frozen provider/model configuration to one protocol adapter.
// Its Stream input and output contain no endpoint or credentials.
type Gateway struct {
	Recorder          WireRecorder
	DiagnosticSecrets []string
	RetryBudget       *RetryBudget
	StreamIdleTimeout time.Duration
	cacheRefusals     *sync.Map
	http              *http.Client
	provider          Provider
	target            adapterTarget
	adapter           adapter
	retry             RetryPolicy
}

func (c *Client) Bind(provider Provider, selected Model) (*Gateway, error) {
	provider = CloneProvider(provider)
	if err := provider.ValidateForRequest(); err != nil {
		return nil, err
	}
	found := false
	for _, configured := range provider.Models {
		if equalModel(configured, selected) {
			selected = configured
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("selected model is not configured in this provider")
	}
	if selected.Disabled {
		return nil, errors.New("model is disabled")
	}
	wire, err := adapterFor(provider.Protocol)
	if err != nil {
		return nil, err
	}
	retry := c.RetryPolicy
	if retry.MaxRetries < 0 || retry.BaseDelay < 0 || retry.MaxDelay < 0 {
		return nil, errors.New("retry limits and delays must be nonnegative")
	}
	idle := time.Minute
	if slices.ContainsFunc(selected.ReasoningLevels, func(level string) bool { return level != "none" }) {
		idle = 4 * time.Minute
	}
	return &Gateway{
		http: c.HTTP, provider: provider, adapter: wire,
		StreamIdleTimeout: idle,
		cacheRefusals:     &c.cacheRefusals,
		target:            adapterTarget{model: selected, scope: continuationScope(provider, selected)},
		retry:             retry,
	}, nil
}

func equalModel(left, right Model) bool {
	sameIdentity := left.ID == right.ID && left.Disabled == right.Disabled
	sameLimits := left.ContextWindow == right.ContextWindow && left.MaxOutput == right.MaxOutput
	samePrices := left.InputPrice == right.InputPrice && left.OutputPrice == right.OutputPrice
	return sameIdentity && sameLimits && samePrices && slices.Equal(left.ReasoningLevels, right.ReasoningLevels) && slices.Equal(left.InputTypes, right.InputTypes)
}

// adapterFor resolves one protocol to its complete wire boundary.
func adapterFor(protocol Protocol) (adapter, error) {
	switch protocol {
	case Chat:
		return chatAdapter{}, nil
	case Responses:
		return responsesAdapter{}, nil
	case Messages:
		return messagesAdapter{}, nil
	default:
		return nil, errors.New("unsupported model protocol")
	}
}

// The configured URL is a service root, optionally with a gateway prefix.
// An explicit trailing /v1 already supplies the protocol's version segment.
func providerEndpoint(baseURL, resource string) (string, error) {
	base, err := providerurl.Parse(baseURL)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(strings.TrimRight(base.Path, "/"), "/v1") {
		resource = "/v1" + resource
	}
	return base.JoinPath(resource).String(), nil
}

// maxModelListBytes bounds a provider models response independently of streams.
const maxModelListBytes = 8 << 20

// ListModels requests the configured provider's own models endpoint and
// returns the deduplicated, sorted model IDs it reports. All three protocols
// answer {"data":[{"id":...}]}.
func (c *Client) ListModels(ctx context.Context, provider Provider) ([]string, error) {
	provider = CloneProvider(provider)
	if err := provider.ValidateForRequest(); err != nil {
		return nil, err
	}
	wire, err := adapterFor(provider.Protocol)
	if err != nil {
		return nil, err
	}
	endpoint, err := providerEndpoint(provider.BaseURL, "/models")
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", appinfo.UserAgent)
	wire.headers(request.Header, provider.APIKey)
	response, err := c.HTTP.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, providerConnectionError("provider connection failed", err, provider.APIKey)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, providerHTTPError(response, "model list request failed", provider.APIKey)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxModelListBytes)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("parse model list: %w", err)
	}
	ids := make([]string, 0, len(payload.Data))
	seen := make(map[string]bool, len(payload.Data))
	for _, entry := range payload.Data {
		id := strings.TrimSpace(entry.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

func (g *Gateway) Stream(ctx context.Context, input Request, emit func(Delta) error) (result Result, callErr error) {
	return g.StreamWithAttempts(ctx, input, emit, nil)
}

func (g *Gateway) encode(input Request, target adapterTarget) ([]byte, error) {
	payload, err := g.adapter.encode(input, target)
	if err != nil {
		return nil, err
	}
	if input.Temperature != nil && len(target.model.ReasoningLevels) == 0 {
		payload["temperature"] = *input.Temperature
	}
	// MarshalWrite appends directly to a bytes.Buffer and keeps 25% spare
	// capacity. Reserve it here to avoid copying large histories on final flush.
	size := len(input.System) + 128*len(input.History)
	for i := range input.History {
		m := &input.History[i]
		size += max(len(m.Text), len(replayData(*m, target.scope)))
		for j := range m.Images {
			size += len(m.Images[j].Data)
		}
	}
	var body bytes.Buffer
	body.Grow(size + size/4)
	if err := jsonv2.MarshalWrite(&body, payload, json.DefaultOptionsV1()); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

// StreamWithAttempts observes each physical request for accounting. The retry
// loop and request identity are the same as Stream; observers cannot add retries.
func (g *Gateway) StreamWithAttempts(ctx context.Context, input Request, emit func(Delta) error, record func(Result) error) (result Result, callErr error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if input.RequiredTool != "" && !slices.ContainsFunc(input.Tools, func(tool Tool) bool { return tool.Name == input.RequiredTool }) {
		return Result{}, fmt.Errorf("required tool %q is not in the request", input.RequiredTool)
	}
	for _, message := range input.History {
		for _, image := range message.Images {
			if image.BlobSHA256 != "" || image.BlobSize != 0 {
				return Result{}, fmt.Errorf("unresolved conversation image %s", image.BlobSHA256)
			}
		}
	}
	target := g.target
	target.model.MaxOutput = target.model.RequestOutputLimit(g.provider.Protocol)
	if input.BoundedSummary {
		input.Effort = target.model.boundedSummaryEffort(input.Effort)
		target.model.MaxOutput = BoundedSummaryOutputLimit(target.model.ContextWindow, target.model.MaxOutput)
	}
	if n := input.MaxOutputTokens; n > 0 && (target.model.MaxOutput == 0 || target.model.MaxOutput > n) {
		target.model.MaxOutput = n
	}
	_, target.skipCache = g.cacheRefusals.Load(target.scope)
	var prefix string
	if g.provider.Protocol == Messages && slices.ContainsFunc(input.History, func(m Message) bool {
		return m.Continuation != nil && m.Continuation.prefix != nil && m.Continuation.scope == target.scope
	}) {
		var err error
		input, prefix, err = bindMessagesPrefix(input, target.scope)
		if err != nil {
			return Result{}, err
		}
	}
	body, err := g.encode(input, target)
	if err != nil {
		return Result{}, err
	}
	endpoint, err := providerEndpoint(g.provider.BaseURL, g.adapter.path())
	if err != nil {
		return Result{}, err
	}
	requestID := rand.Text()
	retries := requestRetries{policy: g.retry, budget: g.RetryBudget}
	removedHints := false
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		var consumerErr error
		delivered := false
		deliver := func(delta Delta) error {
			delivered = true
			if emit != nil {
				consumerErr = emit(delta)
			}
			return consumerErr
		}
		started := time.Now()
		var status int
		result, status, err = g.streamAttempt(ctx, input, deliver, endpoint, body, requestID, attempt)
		result.HTTPStatus = status
		result.AttemptDuration = time.Since(started)
		result.Failed = err != nil
		if c := result.Message.Continuation; err == nil && c != nil {
			c.scope = target.scope
			if c.prefix != nil {
				if prefix == "" {
					_, prefix, err = bindMessagesPrefix(input, target.scope)
				}
				*c.prefix = prefix
			}
		}
		if record != nil {
			if recordErr := record(result); recordErr != nil {
				return result, errors.Join(err, recordErr)
			}
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if consumerErr != nil {
			return result, consumerErr
		}
		if err == nil {
			if removedHints {
				g.cacheRefusals.Store(target.scope, struct{}{})
			}
			return result, nil
		}
		failure := ClassifyFailure(err)
		if !target.skipCache && !delivered && result.Usage == (Usage{}) &&
			failure.Reason == "invalid_request" && cacheParameterRejected(err, g.provider.Protocol) {
			target.skipCache = true
			plain, encodeErr := g.encode(input, target)
			if encodeErr != nil {
				return result, encodeErr
			}
			if !bytes.Equal(plain, body) {
				body, removedHints = plain, true
				failure.Reason, failure.Retryable = retryWithoutCache, true
			}
		}
		state, delay, stopErr := retries.next(failure, err)
		if stopErr != nil {
			return result, stopErr
		}
		if emit != nil {
			if emitErr := emit(Delta{Retry: &state}); emitErr != nil {
				return result, emitErr
			}
		}
		if waitErr := waitRetry(ctx, delay); waitErr != nil {
			return result, waitErr
		}
	}
}

func (g *Gateway) streamAttempt(ctx context.Context, input Request, emit func(Delta) error, endpoint string, body []byte,
	requestID string, attempt int) (result Result, status int, callErr error) {
	var providerRequestID string
	attemptCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", appinfo.UserAgent)
	g.adapter.headers(req.Header, g.provider.APIKey)
	if g.provider.Protocol == Messages && input.CacheRoot != "" && !input.BoundedSummary {
		req.Header.Set("X-Session-Id", messagesSessionID(g.target.scope, input.CacheRoot))
	}
	var capture *wireCapture
	if g.Recorder != nil && g.Recorder.AllowModelCapture() {
		capture, err = g.startWireCapture(requestID, attempt, body, input)
		if err != nil {
			slog.Warn("could not start model wire capture", "error", err)
		} else {
			defer func() {
				if err := capture.finish(status, providerRequestID, result.Usage, callErr == nil); err != nil {
					slog.Warn("could not save model wire capture", "error", err)
				}
			}()
		}
	}
	response, err := g.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return result, 0, ctx.Err()
		}
		return result, 0, providerConnectionError("model connection failed", err, g.provider.APIKey)
	}
	defer response.Body.Close()
	providerRequestID = response.Header.Get("x-request-id")
	if providerRequestID == "" {
		providerRequestID = response.Header.Get("request-id")
	}
	status = response.StatusCode
	if capture != nil {
		response.Body = capture.wrap(response.Body)
		defer capture.drain()
	}
	idle := g.StreamIdleTimeout
	timer := time.AfterFunc(idle, func() { cancel(errStreamIdle) })
	defer timer.Stop()
	if status < 200 || status >= 300 {
		return result, status, providerHTTPError(response, "model request failed", g.provider.APIKey)
	}
	// SSE heartbeats are not model progress. Pause the clock while the host
	// consumes output, so storage or UI backpressure never retries a request.
	result, callErr = decodeStream(response.Body, g.adapter.decoder(), func(delta Delta) error {
		if !timer.Stop() {
			return errStreamIdle
		}
		if err := emit(delta); err != nil {
			return err
		}
		timer.Reset(idle)
		return nil
	})
	if ctx.Err() != nil {
		return result, status, ctx.Err()
	}
	if callErr != nil && (errors.Is(callErr, errStreamIdle) || errors.Is(context.Cause(attemptCtx), errStreamIdle)) {
		return result, status, fmt.Errorf("%w for %s", errStreamIdle, idle)
	}
	var providerErr *streamProviderError
	if errors.As(callErr, &providerErr) {
		detail, truncated := providerErrorDetail(providerErr.payload, g.provider.APIKey)
		callErr = &ProviderError{HTTPStatus: status, operation: "model reported a streaming error", detail: detail, truncated: truncated,
			retryAfter: providerRetryAfter(response.Header, time.Now())}
	} else if callErr != nil && !errors.Is(callErr, ErrStreamInterrupted) {
		// Preserve transport error identity without treating protocol validation
		// or consumer callback failures as connection failures.
		var read *streamReadError
		if errors.As(callErr, &read) {
			callErr = providerConnectionError("model stream connection failed", callErr, g.provider.APIKey)
		}
	}
	return result, status, callErr
}
