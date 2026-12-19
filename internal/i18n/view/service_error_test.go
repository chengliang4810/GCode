package view

import (
	"context"
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func TestServiceErrorsAreLocalizedByCause(t *testing.T) {
	for _, cause := range []error{
		remote.ErrPairingCode, remote.ErrUnauthorized, remote.ErrScope, remote.ErrRateLimited, remote.ErrProtocol, remote.ErrCommandOutcomeUnknown,
		contracts.ErrDirectoryBrowseBusy, contracts.ErrQuestionClosed, contracts.ErrPlanChanged, contracts.ErrProviderConfigurationChanged, contracts.ErrSettingsChanged,
	} {
		err := fmt.Errorf("request failed: %w", cause)
		en, zh := ServiceError(i18n.English, err), ServiceError(i18n.Chinese, err)
		if en == "" || zh == "" || en == zh || zh == err.Error() {
			t.Errorf("service error %v: English=%q Chinese=%q", cause, en, zh)
		}
	}
	if ServiceError(i18n.English, context.Canceled) != "" {
		t.Fatal("unrecognized service error was classified")
	}
}
