package engine

import (
	"fmt"
	"gcode/internal/applog"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// sessionLogf is called under the engine lock, before a session can be deleted.
func (e *Engine) sessionLogf(session contracts.Session, format string, args ...any) {
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + fmt.Sprintf(format, args...) + "\n"
	if err := storage.AppendSessionLog(e.storage, session.StorageRootID, session.ID, []byte(line)); err != nil {
		applog.Printf(applog.Storage, "", "write session log %q: %v", session.ID, err)
	}
}
