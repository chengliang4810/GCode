package host

import (
	"context"
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/resources"
)

func (e *Host) prepareRuntimeResources(ctx context.Context, root string, session contracts.Session, profiles []contracts.SubagentProfile) (resources.Runtime, error) {
	if err := gitworkspace.SessionBinding(session).Verify(ctx, session.CWD); err != nil {
		return resources.Runtime{}, err
	}
	runtimeRoot, err := e.storage.Resolve(session.StorageRootID)
	if err != nil {
		return resources.Runtime{}, fmt.Errorf("session resources: %w", err)
	}
	loaded, err := resources.Prepare(root, runtimeRoot, session.CWD, session.ID, profiles)
	if err != nil {
		return resources.Runtime{}, err
	}
	loaded.Environment, err = e.storage.ProcessEnvironment(session.StorageRootID, session.ID)
	return loaded, err
}
