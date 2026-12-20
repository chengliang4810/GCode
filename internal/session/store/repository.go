package store

import (
	"errors"
	"maps"
	"slices"

	"gcode/internal/accounting"
	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"gcode/internal/session"
	"gcode/internal/storage"
)

type Repository struct {
	Attempts        accounting.Attempts
	Usage           appusage.Ledger
	storage         *storage.Store
	state           *contracts.Snapshot
	Transcripts     session.Transcripts
	Dirty           map[string]struct{}
	Records         map[string]string
	Images          map[string]ImageRefs
	OutputRefs      map[string][]string
	PendingCleanup  map[string]Cleanup
	StatisticsDirty bool
	Errors          []error

	indexHash       [32]byte
	indexHashKnown  bool
	imageGarbage    []RootImage
	statisticsWrite bool
	encoding        *sessionEncodingStore
	terminalOutputs map[string]terminalOutputCache
}

func New(roots *storage.Store, state *contracts.Snapshot) Repository {
	return Repository{Attempts: make(accounting.Attempts), storage: roots, state: state, Transcripts: make(session.Transcripts), Records: make(map[string]string)}
}

func (e *Repository) Prepare(live, writeStatistics bool) *Repository {
	state := *e.state
	if live {
		state.Messages = maps.Clone(e.state.Messages)
		for id := range e.Dirty {
			messages := state.Messages[id]
			cloned := false
			for i := range messages {
				if !messages[i].Streaming {
					continue
				}
				if !cloned {
					messages = slices.Clone(messages)
					state.Messages[id] = messages
					cloned = true
				}
				messages[i].Blocks = slices.Clone(messages[i].Blocks)
			}
		}
	}
	state.Sessions = slices.Clone(state.Sessions)
	state.Terminals = slices.Clone(state.Terminals)
	writer := *e
	writer.state = &state
	writer.Attempts = maps.Clone(e.Attempts)
	writer.statisticsWrite = writeStatistics
	e.Dirty = nil
	return &writer
}

func (e *Repository) Install(writer *Repository, err error) {
	e.terminalOutputs = writer.terminalOutputs
	e.encoding = writer.encoding
	if e.encoding != nil {
		clear(e.encoding.forks)
	}
	for id := range e.terminalOutputs {
		found := false
		for _, item := range e.state.Terminals {
			if item.ID == id {
				found = true
				break
			}
		}
		if !found {
			delete(e.terminalOutputs, id)
		}
	}
	if e.Dirty == nil {
		e.Dirty = writer.Dirty
	} else {
		maps.Copy(e.Dirty, writer.Dirty)
	}
	e.Errors = writer.Errors
	for i := range e.state.Sessions {
		e.state.Sessions[i].StorageError = writer.state.Sessions[i].StorageError
	}
	// Terminal recovery/error state is useful even if the final index failed;
	// output references only change after the writer commits the index.
	e.state.Terminals = writer.state.Terminals
	if err == nil {
		e.Records = writer.Records
		e.OutputRefs = writer.OutputRefs
		e.Images = writer.Images
		e.imageGarbage = writer.imageGarbage
		e.indexHash, e.indexHashKnown = writer.indexHash, writer.indexHashKnown
		e.StatisticsDirty = writer.StatisticsDirty
	} else if errors.Is(err, storage.ErrReplacementNotSynced) {
		e.indexHashKnown = false
	}
}
