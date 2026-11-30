package engine

import (
	"os"
	"reflect"
	"slices"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// Derived caches belong to the host and never participate in persistence or
// rollback. Entries must validate their source before use.
type enginePerformance struct {
	encoding              *sessionEncodingStore
	applicationUsage      *applicationUsageCache
	hookMu                sync.Mutex
	hookTranscripts       map[string]*hookTranscriptCache
	terminalOutputs       map[string]terminalOutputCache
	automationSource      *contracts.AutomationRun
	automationCount       int
	automationActive      []int
	publishedFiles        []contracts.File
	filesGeneration       uint64
	subscriberFiles       map[uint64]uint64
	publishedWorkflows    []contracts.WorkflowRun
	workflowsGeneration   uint64
	subscriberWorkflows   map[uint64]uint64
	publishedAutomations  []contracts.AutomationRun
	automationsGeneration uint64
	subscriberAutomations map[uint64]uint64
}

func (e *Engine) refreshPublishedFilesLocked() {
	if !slices.Equal(e.performance.publishedFiles, e.state.Files) {
		e.performance.publishedFiles = slices.Clone(e.state.Files)
		e.performance.filesGeneration++
	}
	if !reflect.DeepEqual(e.performance.publishedWorkflows, e.state.WorkflowRuns) {
		e.performance.publishedWorkflows = slices.Clone(e.state.WorkflowRuns)
		for i, run := range e.performance.publishedWorkflows {
			e.performance.publishedWorkflows[i] = contracts.CloneWorkflowRun(run)
		}
		e.performance.workflowsGeneration++
	}
	if !slices.Equal(e.performance.publishedAutomations, e.state.AutomationRuns) {
		e.performance.publishedAutomations = slices.Clone(e.state.AutomationRuns)
		e.performance.automationsGeneration++
	}
}

func (e *Engine) rememberSubscriberFilesLocked(id uint64) {
	e.refreshPublishedFilesLocked()
	if e.performance.subscriberFiles == nil {
		e.performance.subscriberFiles = make(map[uint64]uint64)
		e.performance.subscriberWorkflows = make(map[uint64]uint64)
		e.performance.subscriberAutomations = make(map[uint64]uint64)
	}
	e.performance.subscriberFiles[id] = e.performance.filesGeneration
	e.performance.subscriberWorkflows[id] = e.performance.workflowsGeneration
	e.performance.subscriberAutomations[id] = e.performance.automationsGeneration
}

type collectionRetention struct{ files, workflows, automations bool }

func (e *Engine) subscriberCollectionRetention(id uint64) collectionRetention {
	files, fok := e.performance.subscriberFiles[id]
	workflows, wok := e.performance.subscriberWorkflows[id]
	automations, aok := e.performance.subscriberAutomations[id]
	return collectionRetention{fok && files == e.performance.filesGeneration, wok && workflows == e.performance.workflowsGeneration, aok && automations == e.performance.automationsGeneration}
}

func (e *Engine) rememberCollectionGeneration(id uint64) {
	if e.performance.subscriberFiles == nil {
		e.performance.subscriberFiles = make(map[uint64]uint64)
	}
	if e.performance.subscriberWorkflows == nil {
		e.performance.subscriberWorkflows = make(map[uint64]uint64)
	}
	if e.performance.subscriberAutomations == nil {
		e.performance.subscriberAutomations = make(map[uint64]uint64)
	}
	e.performance.subscriberFiles[id] = e.performance.filesGeneration
	e.performance.subscriberWorkflows[id] = e.performance.workflowsGeneration
	e.performance.subscriberAutomations[id] = e.performance.automationsGeneration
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

type terminalOutputCache struct {
	output, ref, root string
	file              os.FileInfo
}
