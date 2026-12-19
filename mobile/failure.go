package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"gcode/internal/contracts"
)

// failure is a problem the screens can phrase in the reader's language.
//
// message is the English source sentence i18n.In translates, so every sentence
// the phone shows about its own connection lives in the catalog with the rest
// of the interface instead of being English on a Chinese screen. cause is what
// the transport or the host said, kept verbatim: it is the half a person pastes
// into a bug report, and translating it would lose the one thing it carries.
type failure struct {
	message string
	args    []any
	cause   error
}

// Error is the untranslated form, for logs and for the app's own diagnostics.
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

// fail states a problem in a sentence the screens can translate.
func fail(message string, args ...any) error {
	return &failure{message: message, args: args}
}

// wrap keeps a lower-level cause under a translatable sentence.
func wrap(cause error, message string, args ...any) error {
	return &failure{message: message, args: args, cause: cause}
}

// describe is the one place a failure becomes the text on the screen: the
// sentence in the interface's language, then the host's or the transport's own
// words under it when there are any. Nothing is hidden and nothing is invented.
func (a *app) describe(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, contracts.ErrQuestionClosed) {
		return a.t("This question is closed.")
	}
	var f *failure
	if errors.As(err, &f) {
		text := a.t(f.message, f.args...)
		if f.cause == nil {
			return text
		}
		return text + "\n" + f.cause.Error()
	}
	// A rejected credential and an unreachable host are the two failures a
	// person can act on, so they get their own sentence; everything else keeps
	// its own words under a sentence that says who is unhappy.
	var urlErr *url.Error
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		return a.t("The host took too long to answer.") + "\n" + err.Error()
	case errors.As(err, &urlErr):
		return a.t("Could not reach the host.") + "\n" + err.Error()
	case strings.Contains(err.Error(), "HTTP 401"), strings.Contains(err.Error(), "HTTP 403"):
		return a.t("The host did not accept this phone's credential.") + "\n" + err.Error()
	}
	return a.t("Unexpected problem: %s", err.Error())
}
