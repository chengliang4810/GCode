package model

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// ErrStreamInterrupted means the response ended before its protocol completion event.
var ErrStreamInterrupted = errors.New("model stream ended before completion")

var errEmptyStream = fmt.Errorf("%w: no answer or tool call received", ErrStreamInterrupted)

var errStreamIdle = errors.New("model stream produced no output")

var ErrStreamLimit = errors.New("model stream event exceeds the 8 MiB size limit")

const maxStreamEventBytes = 8 << 20

var errContentFiltered = errors.New("model response was blocked by the provider content filter")

var errOutputLimit = errors.New("model output limit reached; incomplete tool calls were not executed")

// ToolCallError retains a rejected call for diagnostics only. The entire
// response batch remains unavailable for execution.
type ToolCallError struct {
	Index   int    `json:"index"`
	Call    Call   `json:"call"`
	Field   string `json:"field"`
	Problem string `json:"problem"`
}

func (e *ToolCallError) Error() string {
	return fmt.Sprintf("model returned an incomplete tool call (index %d: %s %s)", e.Index, e.Field, e.Problem)
}

type streamReadError struct{ cause error }

func (e *streamReadError) Error() string { return e.cause.Error() }
func (e *streamReadError) Unwrap() error { return e.cause }

type streamDecoder interface {
	consume(string) (Delta, error)
	completed() bool
	snapshot() Result
	finish() (Result, error)
}

type streamState struct {
	result          Result
	calls           map[int]*streamCall
	text            strings.Builder
	reasoning       strings.Builder
	complete        bool
	stop            StopReason
	stopErr         error
	refused         bool
	hiddenReasoning bool
	cacheReported   bool
}

func newStreamState() streamState {
	return streamState{
		result: Result{Message: Message{Role: "assistant"}},
		calls:  make(map[int]*streamCall),
	}
}

func (s *streamState) completed() bool  { return s.complete }
func (s *streamState) snapshot() Result { return s.result }

// Grow geometrically for streams with thousands of small fragments. Builders
// only append, so previously published strings remain immutable.
func appendFragment(b *strings.Builder, piece string) string {
	b.Grow(len(piece))
	b.WriteString(piece)
	return b.String()
}

func (s *streamState) add(delta Delta) {
	if delta.Text != "" {
		s.result.Message.Text = appendFragment(&s.text, delta.Text)
	}
	if delta.Reasoning != "" {
		s.result.Message.Reasoning = appendFragment(&s.reasoning, delta.Reasoning)
	}
}

type streamCall struct {
	Call
	name      strings.Builder
	arguments strings.Builder
}

func newStreamCall(call Call) *streamCall {
	return &streamCall{Call: call}
}

func (c *streamCall) append(name, arguments string) {
	if name != "" {
		if c.name.Len() == 0 {
			c.name.WriteString(c.Name)
		}
		c.Name = appendFragment(&c.name, name)
	}
	if arguments != "" {
		if c.arguments.Len() == 0 {
			c.arguments.WriteString(c.Arguments)
		}
		c.Arguments = appendFragment(&c.arguments, arguments)
	}
}

func (s *streamState) recordUsage(input, output, cached *int) {
	u := &s.result.Usage
	if input != nil && *input >= 0 {
		u.InputKnown = true
		u.Input = max(u.Input, *input)
	}
	if output != nil && *output >= 0 {
		u.OutputKnown = true
		u.Output = max(u.Output, *output)
	}
	if cached != nil && *cached >= 0 {
		s.cacheReported = true
		u.Cached = max(u.Cached, *cached)
	}
	u.Known = u.InputKnown && u.OutputKnown
	u.CacheKnown = u.InputKnown && s.cacheReported && u.Cached <= u.Input
}

func (s *streamState) finish() (Result, error) {
	if s.stopErr == nil && !s.refused && s.stop != StopTools && len(s.calls) == 0 &&
		(s.reasoning.Len() != 0 || s.hiddenReasoning) && strings.TrimSpace(s.result.Message.Text) == "" {
		return s.result, errEmptyStream
	}
	if !s.complete {
		return s.result, ErrStreamInterrupted
	}
	if s.stopErr != nil {
		return s.result, s.stopErr
	}
	if s.refused {
		if len(s.calls) != 0 {
			return s.result, errors.New("refused model response contained tool calls")
		}
		s.stop = StopComplete
	}
	if s.stop != StopComplete && s.stop != StopTools {
		return s.result, errors.New("model stream omitted its finish reason")
	}
	// Validate the entire batch before publishing any executable calls.
	s.result.Stop = s.stop
	calls := make([]Call, 0, len(s.calls))
	seen := make(map[string]bool, len(s.calls))
	for _, index := range sortedKeys(s.calls) {
		call := s.calls[index].Call
		if call.Arguments == "" {
			call.Arguments = "{}"
		}
		invalid := func(field, problem string) (Result, error) {
			return s.result, &ToolCallError{Index: index, Call: s.calls[index].Call, Field: field, Problem: problem}
		}
		if index < 0 {
			return invalid("index", "must be non-negative")
		}
		if strings.TrimSpace(call.ID) == "" {
			return invalid("id", "is missing")
		}
		if strings.TrimSpace(call.Name) == "" {
			return invalid("name", "is missing")
		}
		args := strings.Trim(call.Arguments, " \t\r\n")
		if args == "null" {
			return invalid("arguments", "must be a JSON object")
		}
		if !strings.HasPrefix(args, "{") || !json.Valid([]byte(args)) {
			return invalid("arguments", "must be a valid JSON object")
		}
		if seen[call.ID] {
			return s.result, errors.New("model returned duplicate tool call IDs")
		}
		seen[call.ID] = true
		calls = append(calls, call)
	}
	switch {
	case len(calls) > 0:
		s.result.Stop = StopTools
	case s.stop == StopTools:
		return s.result, errors.New("model omitted calls for a tool stop")
	}
	s.result.Message.Calls = calls
	return s.result, nil
}

// decodeStream owns SSE framing only. Adapters own all provider event decoding.
func decodeStream(reader io.Reader, decoder streamDecoder, emit func(Delta) error) (Result, error) {
	publish := func(delta Delta) error {
		if !delta.Output && delta.Text == "" && delta.Reasoning == "" {
			return nil
		}
		if emit != nil {
			return emit(delta)
		}
		return nil
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxStreamEventBytes)
	var data strings.Builder
	received := false
	process := func(atEOF bool) error {
		if data.Len() == 0 {
			return nil
		}
		payload := strings.TrimSuffix(data.String(), "\n")
		data.Reset()
		if payload == "" {
			return nil
		}
		if !received && payload == "[DONE]" {
			return errEmptyStream
		}
		received = true
		delta, err := decoder.consume(payload)
		if err != nil {
			if atEOF && !decoder.completed() {
				// A cut-off JSON value in an unframed tail is a stream
				// interruption even when the HTTP body ended cleanly.
				var raw json.RawMessage
				if decodeErr := json.NewDecoder(strings.NewReader(payload)).Decode(&raw); errors.Is(decodeErr, io.ErrUnexpectedEOF) {
					return ErrStreamInterrupted
				}
			}
			return err
		}
		return publish(delta)
	}
	finish := func() (Result, error) {
		before := decoder.snapshot().Message.Text
		result, err := decoder.finish()
		if err == nil && len(result.Message.Text) > len(before) {
			err = publish(Delta{Text: strings.TrimPrefix(result.Message.Text, before)})
		}
		if err != nil {
			result.Message.Calls = nil
			result.Message.Continuation = nil
		}
		return result, err
	}
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			if err := process(false); err != nil {
				return decoder.snapshot(), err
			}
			if decoder.completed() {
				return finish()
			}
		} else if part, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			part = bytes.TrimPrefix(part, []byte(" "))
			if data.Len()+len(part)+1 > maxStreamEventBytes {
				return decoder.snapshot(), ErrStreamLimit
			}
			data.Grow(len(part) + 1)
			data.Write(part)
			data.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return decoder.snapshot(), ErrStreamLimit
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return decoder.snapshot(), fmt.Errorf("%w: %v", ErrStreamInterrupted, err)
		}
		return decoder.snapshot(), &streamReadError{cause: err}
	}
	if err := process(true); err != nil {
		return decoder.snapshot(), err
	}
	if !received {
		return decoder.snapshot(), errEmptyStream
	}
	return finish()
}

func sortedKeys[V any](values map[int]V) []int {
	keys := make([]int, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	return keys
}
