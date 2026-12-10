package applog

import (
	"fmt"
	"log"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gcode/internal/storage"
)

type Category string

const (
	Performance Category = "performance"
	Connection  Category = "connection"
	Storage     Category = "storage"
	Desktop     Category = "desktop"
	Automation  Category = "automation"
	Workflow    Category = "workflow"
	Model       Category = "model"
	Audit       Category = "audit"
)

var categoryStore *storage.Store
var categoryOutput *runtimeOutput
var categoryMu sync.Mutex

// WarnModel records model catalog diagnostics with their original attributes.
func WarnModel(message string, attrs ...any) {
	categoryMu.Lock()
	active := categoryStore != nil
	categoryMu.Unlock()
	if !active {
		slog.Warn(message, attrs...)
		return
	}
	Printf(Model, "", "WARN %s %v", message, attrs)
}

// Printf routes an entry to the category and optional stable entity ID.
func Printf(category Category, id, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	categoryMu.Lock()
	defer categoryMu.Unlock()
	store := categoryStore
	if store == nil {
		log.Print(message)
		return
	}
	if id == "" {
		id = "gcode"
	}
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + strings.ReplaceAll(strings.ReplaceAll(message, "\r", `\r`), "\n", `\n`) + "\n"
	err := storage.AppendDiagnosticLog(store, string(category), id, []byte(line))
	categoryOutput.mu.Lock()
	_, _ = categoryOutput.console.Write([]byte(line))
	categoryOutput.mu.Unlock()
	if err != nil {
		log.Printf("write %s diagnostic %q: %v", category, id, err)
	}
}
