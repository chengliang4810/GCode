package host

import (
	"context"

	"gcode/internal/contracts"
	"gcode/internal/profile"
)

// This preference belongs to the computer opening the URL. These methods
// are local-only and never dispatch through the selected device's service.
func (e *Host) OpenLinksExternally() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.Settings.General.OpenLinksExternally
}

func (e *Host) SetOpenLinksExternally(ctx context.Context, external bool) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		settings := &e.state.Settings
		if settings.General.OpenLinksExternally == external {
			return nil
		}
		if err := profile.AdvanceSettingsRevision(settings); err != nil {
			return err
		}
		settings.General.OpenLinksExternally = external
		return tx.commit(contracts.Event{Kind: contracts.EventSettingsChanged})
	})
}
