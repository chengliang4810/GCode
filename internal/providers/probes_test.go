package providers

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestModelCheckErrorRedaction(t *testing.T) {
	if strings.Contains(modelCheckError(errors.New("credential check-secret echoed by provider")), "check-secret") {
		t.Fatal("raw untrusted model error reached UI")
	}
	if modelCheckError(context.DeadlineExceeded) != "Model test timed out." {
		t.Fatal("timeout category lost")
	}
}

func TestModelFetchErrorRedaction(t *testing.T) {
	if strings.Contains(modelFetchError(errors.New("provider echoed fetch-secret")), "fetch-secret") {
		t.Fatal("raw untrusted provider error reached UI")
	}
	if modelFetchError(context.DeadlineExceeded) != "Model list request timed out." {
		t.Fatal("timeout category lost")
	}
}
