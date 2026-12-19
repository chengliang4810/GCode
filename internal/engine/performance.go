package engine

import (
	"os"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// Derived caches belong to the host and never participate in persistence or
// rollback. Entries must validate their source before use.
type enginePerformance struct {
	applicationUsage *applicationUsageCache
	hookMu           sync.Mutex
	hookTranscripts  map[string]*hookTranscriptCache
	automationSource *contracts.AutomationRun
	automationCount  int
	automationActive []int
}

type hookTranscriptCache struct {
	mu           sync.Mutex
	history      []hookTranscriptMessage
	redactionKey [32]byte
	file         os.FileInfo
	root         string
}

// Only fields actually exported to hooks are retained. Images, continuation
// bodies and accounting metadata do not invalidate the transcript.
type hookTranscriptMessage struct {
	role, text, callID string
	isError            bool
	calls              []model.Call
}
