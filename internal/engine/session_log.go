package engine

import (
	"fmt"
	"gcode/internal/applog"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func (e *Engine) workflowLogLocked(runID, format string, args ...any) {
	index := e.workflowRunIndex(runID)
	if index < 0 {
		return
	}
	sessionIndex := e.sessionIndex(e.state.WorkflowRuns[index].SessionID)
	if sessionIndex < 0 {
		return
	}
	session := e.state.Sessions[sessionIndex]
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + fmt.Sprintf(format, args...) + "\n"
	if err := storage.AppendWorkflowLog(e.storage, session.StorageRootID, session.ID, runID, []byte(line)); err != nil {
		applog.Printf(applog.Storage, "", "write workflow log %q: %v", runID, err)
	}
}

// sessionLogf is called under the engine lock, before a session can be deleted.
func (e *Engine) sessionLogf(session contracts.Session, format string, args ...any) {
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + fmt.Sprintf(format, args...) + "\n"
	if err := storage.AppendSessionLog(e.storage, session.StorageRootID, session.ID, []byte(line)); err != nil {
		applog.Printf(applog.Storage, "", "write session log %q: %v", session.ID, err)
	}
}
