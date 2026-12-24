package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"

	"gcode/internal/diagnostics"
)

const maxCaptureSize = 16 << 20

type wireCapture struct {
	recorder WireRecorder
	files    diagnostics.Capture
	record   diagnostics.ModelRequest
	buffer   bytes.Buffer
	redactor diagnostics.Redactor
	body     io.ReadCloser
	complete bool
	readErr  error
	writeErr error
}

func (g *Gateway) startWireCapture(id string, attempt int, request []byte, input Request) (*wireCapture, error) {
	if len(request) > maxCaptureSize {
		return nil, errors.New("model request exceeds debug capture size limit")
	}
	return &wireCapture{
		recorder: g.Recorder,
		redactor: diagnostics.NewRedactor(append([]string{g.provider.APIKey}, g.DiagnosticSecrets...)...),
		files:    diagnostics.Capture{RequestID: id, Attempt: attempt, Request: request},
		record: diagnostics.ModelRequest{
			CreatedAt: time.Now().UTC(), Provider: g.provider.ID, Model: g.target.model.ID,
			Protocol: string(g.provider.Protocol), Attempt: attempt, Parts: input.inputBreakdown(),
		},
	}, nil
}

func (c *wireCapture) wrap(body io.ReadCloser) io.ReadCloser {
	c.body = body
	return c
}

func (c *wireCapture) Read(p []byte) (int, error) {
	n, err := c.body.Read(p)
	if n > 0 && c.writeErr == nil {
		if n > maxCaptureSize-c.buffer.Len() {
			c.writeErr = errors.New("model response exceeds debug capture size limit")
			c.buffer = bytes.Buffer{}
		} else {
			c.buffer.Write(p[:n])
		}
	}
	if errors.Is(err, io.EOF) {
		c.complete = true
	} else if err != nil {
		c.readErr = err
	}
	return n, err
}

func (c *wireCapture) Close() error { return c.body.Close() }

func (c *wireCapture) drain() {
	if c.complete || c.readErr != nil || c.writeErr != nil {
		return
	}
	// Parsing may stop before EOF, including on the malformed event that
	// prompted the capture. Do not let an open stream stall the caller.
	timer := time.AfterFunc(3*time.Second, func() { _ = c.body.Close() })
	defer timer.Stop()
	_, _ = io.Copy(io.Discard, c)
}

func (c *wireCapture) finish(status int, requestID string, usage Usage, succeeded bool) error {
	if !c.recorder.AllowModelCapture() {
		return nil
	}
	files := c.files
	files.Request = c.redactor.JSON(files.Request)
	if c.body != nil && c.writeErr == nil {
		files.Response = c.redactor.Stream(c.buffer.Bytes())
	}
	record := c.record
	record.HTTPStatus = status
	record.Succeeded = succeeded
	record.ProviderRequestID = requestID
	record.ResponseComplete = c.complete && c.writeErr == nil
	if usage.InputKnown {
		record.Input = &usage.Input
	}
	if usage.OutputKnown {
		record.Output = &usage.Output
	}
	if usage.CacheKnown {
		record.Cached = &usage.Cached
	}
	meta, err := json.Marshal(record)
	if err != nil {
		return err
	}
	files.Metadata = c.redactor.JSON(meta)
	return errors.Join(c.writeErr, c.recorder.SaveModelCapture(files))
}
