package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	DefaultMaxRetries = 10
	maxTurnFailures   = 24
	maxEmptyFailures  = 3
)

// RetryBudget is shared by all model calls in one execution, including tool
// rounds. A new execution starts with an independent zero value.
type RetryBudget struct {
	failures atomic.Int32
}

type requestRetries struct {
	policy        RetryPolicy
	budget        *RetryBudget
	retries       int
	networkWaits  int
	emptyFailures int
}

func (r *requestRetries) next(f Failure, err error) (RetryStatus, time.Duration, error) {
	status := RetryStatus{MaxRetries: r.policy.MaxRetries, Reason: f.Reason, HTTPStatus: f.HTTPStatus}
	if !f.Retryable || (f.RetryAfter != nil && *f.RetryAfter > r.policy.MaxDelay) {
		return status, 0, err
	}
	if f.Reason == RetryWaitingForNetwork {
		r.networkWaits = min(r.networkWaits+1, 32)
		status.Attempt = r.networkWaits
		return status, r.policy.delay(status.Attempt, f.RetryAfter), nil
	}
	r.networkWaits = 0
	if r.budget != nil {
		remaining := maxTurnFailures - int(r.budget.failures.Add(1))
		if remaining <= 0 {
			return status, 0, fmt.Errorf("model retry limit reached across this turn (%d failures): %w", maxTurnFailures, err)
		}
		status.MaxRetries = min(status.MaxRetries, r.retries+remaining)
	}
	if errors.Is(err, errEmptyStream) {
		r.emptyFailures++
		status.MaxRetries = min(status.MaxRetries, r.retries+maxEmptyFailures-r.emptyFailures)
	}
	if r.retries >= status.MaxRetries {
		return status, 0, err
	}
	r.retries++
	status.Attempt = r.retries
	if f.Reason == retryWithoutCache && (f.RetryAfter == nil || *f.RetryAfter == 0) {
		return status, 0, nil
	}
	return status, r.policy.delay(status.Attempt, f.RetryAfter), nil
}

// RetryStatus is request-scoped progress, not a new assistant message.
// Attempt counts ordinary retries or, while offline, consecutive network waits.
type RetryStatus struct {
	Attempt    int    `json:"attempt"`
	MaxRetries int    `json:"maxRetries"`
	Reason     string `json:"reason"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

// RetryPolicy limits ordinary retries. Network waits use independent backoff
// until the connection recovers or the request context ends.
type RetryPolicy struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
	Jitter     bool
}

func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxRetries: DefaultMaxRetries, BaseDelay: 2 * time.Second, MaxDelay: time.Minute, Jitter: true}
}

func (p RetryPolicy) delay(retry int, after *time.Duration) time.Duration {
	uncapped := float64(p.BaseDelay) * math.Pow(2, float64(max(0, retry-1)))
	delay := time.Duration(min(uncapped, float64(p.MaxDelay)))
	if p.Jitter {
		delay = time.Duration(float64(delay) * (.5 + rand.Float64()*.5))
	}
	if after != nil && *after > delay {
		delay = min(*after, p.MaxDelay)
		if p.Jitter {
			delay += time.Duration(rand.Float64() * float64(min(delay/5, 5*time.Second, p.MaxDelay-delay)))
		}
	}
	return delay
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil || delay <= 0 {
		return err
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func providerRetryAfter(header http.Header, now time.Time) *time.Duration {
	if delay := retryInterval(header.Get("retry-after-ms"), time.Millisecond); delay != nil {
		return delay
	}
	return parseRetryAfter(header.Get("Retry-After"), now)
}

func retryInterval(value string, unit time.Duration) *time.Duration {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
		return nil
	}
	delay := time.Duration(math.MaxInt64)
	if nanos := number * float64(unit); nanos < float64(math.MaxInt64) {
		delay = time.Duration(math.Ceil(nanos))
	}
	return &delay
}

func parseRetryAfter(value string, now time.Time) *time.Duration {
	value = strings.TrimSpace(value)
	if delay := retryInterval(value, time.Second); delay != nil {
		return delay
	}
	if date, err := http.ParseTime(value); err == nil {
		delay := max(time.Duration(0), date.Sub(now))
		return &delay
	}
	return nil
}
