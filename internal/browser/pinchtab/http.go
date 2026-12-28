package pinchtab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gcode/internal/browser"
)

func (b *bridge) request(ctx context.Context, path string, body any, limit int64) ([]byte, error) {
	method := http.MethodGet
	var in io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		in = bytes.NewReader(buf)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, b.base+path, in)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	select {
	case <-b.exited:
		return nil, browser.ErrUnavailable
	default:
	}
	resp, err := b.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("contact PinchTab: %w", browser.ErrUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Error bodies can echo form contents and URLs.
		endpoint, _, _ := strings.Cut(path, "?")
		var cause error
		switch resp.StatusCode {
		case http.StatusNotFound:
			cause = browser.ErrTab
		case http.StatusConflict:
			cause = browser.ErrPageChanged
		case http.StatusUnauthorized, http.StatusServiceUnavailable:
			cause = browser.ErrUnavailable
		default:
			cause = errors.New("operation failed or was denied")
		}
		return nil, fmt.Errorf("PinchTab %s returned HTTP %d: %w", endpoint, resp.StatusCode, cause)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("PinchTab response too large")
	}
	return data, nil
}

func (b *bridge) json(ctx context.Context, path string, body, out any) error {
	data, err := b.request(ctx, path, body, 4<<20)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("invalid PinchTab response: %w", err)
	}
	return nil
}
