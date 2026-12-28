package model

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"
)

const RetryWaitingForNetwork = "waiting_for_network"

type Failure struct {
	Reason     string
	Retryable  bool
	HTTPStatus int
	RetryAfter *time.Duration
}

// Rules are ordered from specific terminal failures to transient transport
// failures. New cases belong here; budgets, UI and callers do not classify errors.
var failureRules = []func(error) (Failure, bool){
	cancelledFailure,
	streamLimitFailure,
	contentFilterFailure,
	certificateFailure,
	providerFailure,
	toolCallFailure,
	unreachableNetworkFailure,
	streamFailure,
	networkFailure,
}

func unreachableNetworkFailure(err error) (Failure, bool) {
	var dns *net.DNSError
	var op *net.OpError
	unreachable := errors.Is(err, syscall.ENETDOWN) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH)
	dialing := errors.As(err, &op) && op.Op == "dial"
	// A lookup miss alone cannot tell us whether the name is permanently
	// wrong or unavailable on the current network.
	dnsUnavailable := errors.As(err, &dns) && (dns.IsNotFound || dns.IsTimeout || dns.IsTemporary)
	wait := unreachable || dnsUnavailable || (dialing && op.Timeout()) || winsockUnavailable(err, dialing)
	return Failure{Reason: RetryWaitingForNetwork, Retryable: true}, wait
}

func streamLimitFailure(err error) (Failure, bool) {
	return Failure{Reason: "response_too_large"}, errors.Is(err, ErrStreamLimit)
}

func toolCallFailure(err error) (Failure, bool) {
	var invalid *ToolCallError
	return Failure{Reason: "invalid_tool_call", Retryable: true}, errors.As(err, &invalid)
}

func ClassifyFailure(err error) Failure {
	for _, rule := range failureRules {
		if failure, matched := rule(err); matched {
			var provider *ProviderError
			if errors.As(err, &provider) {
				failure.HTTPStatus = provider.HTTPStatus
				failure.RetryAfter = provider.retryAfter
			}
			return failure
		}
	}
	return Failure{Reason: "unknown"}
}

func cancelledFailure(err error) (Failure, bool) {
	return Failure{Reason: "cancelled"}, errors.Is(err, context.Canceled)
}

func certificateFailure(err error) (Failure, bool) {
	var invalid x509.CertificateInvalidError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var record tls.RecordHeaderError
	return Failure{Reason: "tls"}, errors.As(err, &invalid) || errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &record)
}

func providerFailure(err error) (Failure, bool) {
	var provider *ProviderError
	if !errors.As(err, &provider) || provider.HTTPStatus == 0 {
		return Failure{}, false
	}
	status := provider.HTTPStatus
	if status == 401 || status == 403 {
		return Failure{Reason: "authentication"}, true
	}
	p := provider.problem()
	values := [...]string{p.code(), strings.ToLower(p.Type)}
	for _, value := range values {
		switch value {
		case "invalid_api_key", "authentication_error", "permission_error", "invalid_authentication":
			return Failure{Reason: "authentication"}, true
		case "insufficient_quota", "credit_balance_exhausted", "usage_limit_reached", "billing_hard_limit_reached", "insufficient_balance":
			return Failure{Reason: "quota"}, true
		}
	}
	if status == 402 || exhaustedQuota(p.Message) {
		return Failure{Reason: "quota"}, true
	}
	if status >= 300 && status < 500 && status != 408 && status != 409 && status != 429 {
		return Failure{Reason: "invalid_request"}, true
	}
	for _, value := range values {
		switch value {
		case "context_length_exceeded", "invalid_request_error":
			return Failure{Reason: "invalid_request"}, true
		case "rate_limit_error", "rate_limit_exceeded":
			return Failure{Reason: "rate_limited", Retryable: true}, true
		case "upstream_http2_stream_error":
			return Failure{Reason: "stream_interrupted", Retryable: true}, true
		case "overloaded_error", "server_error", "api_error":
			return Failure{Reason: "server", Retryable: true}, true
		}
	}
	switch {
	case status == 408:
		return Failure{Reason: "timeout", Retryable: true}, true
	case status == 409:
		return Failure{Reason: "conflict", Retryable: true}, true
	case status == 429:
		return Failure{Reason: "rate_limited", Retryable: true}, true
	case status >= 500:
		return Failure{Reason: "server", Retryable: true}, true
	default:
		return Failure{Reason: "invalid_request"}, true
	}
}

// A rate window can reopen. Exhausted credit or a spending cap requires action.
func exhaustedQuota(message string) bool {
	message = strings.ToLower(message)
	for _, phrase := range []string{
		"exceeded your current quota", "insufficient quota", "insufficient_quota",
		"insufficient balance", "insufficient credit", "credit balance is too low",
		"out of credits", "billing hard limit", "monthly spending limit",
		"weekly limit", "daily usage limit", "usage limit reached", "usage_limit_reached",
		"hit your usage limit", "hit your session limit", "hit your daily limit",
		"余额不足", "额度不足", "额度已用完", "额度已耗尽", "用量已达上限", "账户欠费",
	} {
		if strings.Contains(message, phrase) {
			return true
		}
	}
	return (strings.Contains(message, "quota exceeded") || strings.Contains(message, "quota has been exceeded")) &&
		!strings.Contains(message, "per minute") && !strings.Contains(message, "per second") &&
		!strings.Contains(message, "rate limit") && !strings.Contains(message, "retry in")
}

func streamFailure(err error) (Failure, bool) {
	if errors.Is(err, errStreamIdle) {
		return Failure{Reason: "timeout", Retryable: true}, true
	}
	return Failure{Reason: "stream_interrupted", Retryable: true},
		errors.Is(err, ErrStreamInterrupted) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

func networkFailure(err error) (Failure, bool) {
	var request *url.Error
	var network net.Error
	var read *streamReadError
	if errors.As(err, &network) && network.Timeout() {
		return Failure{Reason: "timeout", Retryable: true}, true
	}
	if errors.As(err, &request) || errors.As(err, &read) {
		// Only outbound transport errors are wrapped this way by the gateway.
		return Failure{Reason: "network", Retryable: true}, true
	}
	var provider *ProviderError
	if errors.As(err, &provider) && provider.cause != nil {
		// HTTP/2 stream resets while reading a response do not necessarily
		// implement net.Error. Keep the rule at the transport boundary.
		return Failure{Reason: "network", Retryable: true}, true
	}
	return Failure{}, false
}

func contentFilterFailure(err error) (Failure, bool) {
	return Failure{Reason: "content_filter"}, errors.Is(err, errContentFiltered)
}
