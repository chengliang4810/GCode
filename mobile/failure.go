package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"

	localize "gcode/internal/i18n/view"
)

type failure struct {
	message string
	args    []any
	cause   error
}

func (f *failure) Error() string {
	text := f.message
	if len(f.args) > 0 {
		text = fmt.Sprintf(f.message, f.args...)
	}
	if f.cause != nil {
		return text + ": " + f.cause.Error()
	}
	return text
}

func (f *failure) Unwrap() error { return f.cause }

func fail(message string, args ...any) error {
	return &failure{message: message, args: args}
}

func wrap(cause error, message string, args ...any) error {
	return &failure{message: message, args: args, cause: cause}
}

func (a *app) describe(err error) string {
	if err == nil {
		return ""
	}
	if message := localize.ServiceError(a.language, err); message != "" {
		return message
	}
	var f *failure
	if errors.As(err, &f) {
		text := a.t(f.message, f.args...)
		if f.cause == nil {
			return text
		}
		return text + "\n" + f.cause.Error()
	}
	var urlErr *url.Error
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		return a.t("The host took too long to answer.") + "\n" + err.Error()
	case errors.As(err, &urlErr):
		return a.t("Could not reach the host.") + "\n" + err.Error()

	}
	return a.t("Unexpected problem: %s", err.Error())
}
