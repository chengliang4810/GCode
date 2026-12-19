package engine

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/resources"
)

func (e *Engine) prepareRuntimeResources(root string, session contracts.Session, profiles []contracts.SubagentProfile) (resources.Runtime, error) {
	runtimeRoot, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return resources.Runtime{}, fmt.Errorf("session resources: %w", err)
	}
	return resources.Prepare(root, runtimeRoot, session.CWD, session.ID, profiles)
}
