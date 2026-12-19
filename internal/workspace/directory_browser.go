package workspace

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
)

const (
	directoryBrowseTimeout = 5 * time.Second
	directoryBrowseWorkers = 4
	directoryReadBatch     = 128
)

type directoryBrowser struct {
	permits chan struct{}
	timeout time.Duration
}

// A blocked OS call retains its permit across all host instances.
var hostDirectoryBrowser = directoryBrowser{permits: make(chan struct{}, directoryBrowseWorkers), timeout: directoryBrowseTimeout}

func runDirectoryQuery[T any](ctx context.Context, b *directoryBrowser, deviceID string, query func(context.Context) (T, error), discard ...func(T)) (T, error) {
	var zero T
	ctx, cancel := context.WithTimeout(ctx, b.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if deviceID != "" && deviceID != "local" {
		return zero, errors.New("device not found")
	}
	select {
	case b.permits <- struct{}{}:
	default:
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		return zero, contracts.ErrDirectoryBrowseBusy
	}
	type response struct {
		value T
		err   error
	}
	// A result with an owned resource is discarded if cancellation wins.
	done := make(chan response)
	go func() {
		defer func() { <-b.permits }()
		if ctx.Err() != nil {
			return
		}
		value, err := query(ctx)
		select {
		case done <- response{value: value, err: err}:
		case <-ctx.Done():
			if len(discard) != 0 {
				discard[0](value)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case result := <-done:
		return result.value, result.err
	}
}
