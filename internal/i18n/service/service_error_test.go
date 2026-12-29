package service

import (
	"context"
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

func TestServiceErrorsAreLocalizedByCause(t *testing.T) {
	causes := []error{
		remote.ErrPairingCode, remote.ErrUnauthorized, remote.ErrScope, remote.ErrRateLimited, remote.ErrProtocol, remote.ErrCommandOutcomeUnknown,
		contracts.ErrDirectoryBrowseBusy, contracts.ErrRunChanged, contracts.ErrQueueChanged, contracts.ErrQuestionClosed, contracts.ErrProviderConfigurationChanged, contracts.ErrSettingsChanged,
	}
	for _, code := range []string{relay.CodeRelayPassword, relay.CodeUnauthorized, relay.CodeHostOffline, relay.CodeUnknownHost, relay.CodeTooManyStreams, relay.CodeTooManyPairs, relay.CodeScopeDenied} {
		causes = append(causes, &relay.HandshakeError{Code: code})
	}
	for _, address := range []string{"", "host", "ssh://host", "http://external", "wss://r", "wss://#id", "wss://r/p#id", "wss://r#id@sha256=bad", "https://r#sha256=bad", "https://user@r", "https://%"} {
		if _, err := contracts.ParseTarget(address); err != nil {
			causes = append(causes, err)
		} else {
			t.Errorf("accepted %s", address)
		}
	}
	for _, cause := range causes {
		err := fmt.Errorf("request failed: %w", cause)
		en, zh := ErrorMessage(i18n.English, err), ErrorMessage(i18n.Chinese, err)
		if en == "" || zh == "" || en == zh || zh == err.Error() {
			t.Errorf("service error %v: English=%q Chinese=%q", cause, en, zh)
		}
	}
	if ErrorMessage(i18n.English, context.Canceled) != "" {
		t.Fatal("unrecognized service error was classified")
	}
}
