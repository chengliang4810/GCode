package engine

import (
	"fmt"
	"path/filepath"

	"gcode/internal/model"
)

// bindModelLocked applies host-owned policy to every model consumer, including
// naming, compaction, hook models, subagents and provider checks.
func (e *Engine) bindModelLocked(provider model.Provider, selected model.Model) (*model.Gateway, error) {
	gateway, err := e.client.Bind(provider, selected)
	if err != nil {
		return nil, err
	}
	if e.state.Settings.General.RecordModelWire {
		directory, err := e.storage.Resolve(e.storage.ActiveRootID())
		if err != nil {
			return nil, fmt.Errorf("resolve model wire capture data directory: %w", err)
		}
		gateway.WireCaptureDirectory = filepath.Join(directory, "model-wire")
	}
	return gateway, nil
}
