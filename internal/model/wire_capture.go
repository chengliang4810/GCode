package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/diagnostics"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const maxCaptureSize = 16 << 20

type wireCapture struct {
	dir      string
	buffer   bytes.Buffer
	redactor diagnostics.Redactor
	body     io.ReadCloser
	complete bool
	readErr  error
	writeErr error
}

func startWireCapture(parent, id string, attempt int, request []byte, redactor diagnostics.Redactor) (*wireCapture, error) {
	if len(request) > maxCaptureSize {
		return nil, errors.New("model request exceeds debug capture size limit")
	}
	if !filepath.IsAbs(parent) {
		return nil, errors.New("capture directory must be an absolute path")
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(parent)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, errors.New("capture directory must be a private directory (0700)")
	}
	dir, err := os.MkdirTemp(parent, fmt.Sprintf("call-%s-%03d-", id, attempt))
	if err != nil {
		return nil, err
	}
	if err := protectWireCaptureDirectory(dir); err != nil {
		_ = os.Remove(dir)
		return nil, fmt.Errorf("protect capture directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "request.json"), redactor.JSON(request), 0600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &wireCapture{dir: dir, redactor: redactor}, nil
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

func (c *wireCapture) finish(status int, requestID string) error {
	if c.body != nil && c.writeErr == nil {
		c.writeErr = os.WriteFile(filepath.Join(c.dir, "response.body"), c.redactor.Stream(c.buffer.Bytes()), 0600)
	}
	requestID = c.redactor.Text(requestID)
	meta, err := json.Marshal(struct {
		HTTPStatus       int    `json:"httpStatus"`
		RequestID        string `json:"providerRequestId,omitempty"`
		ResponseComplete bool   `json:"responseComplete"`
	}{status, requestID, c.complete && c.writeErr == nil})
	if err == nil {
		err = os.WriteFile(filepath.Join(c.dir, "metadata.json"), meta, 0600)
	}
	return errors.Join(c.writeErr, err)
}
