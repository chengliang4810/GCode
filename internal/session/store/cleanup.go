package store

import (
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Unreferenced struct {
	Attachments map[string]string
	outputs     []string
	records     map[string]string
}

func (r *Repository) CleanupOutputs(session contracts.Session, job Cleanup) ([]string, error) {
	if _, err := r.storage.Resolve(session.StorageRootID); err != nil {
		return nil, err
	}
	owned, err := r.ownedOutputs(session)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	outputs := append(slices.Clone(job.Outputs), owned...)
	folder, err := r.OpenDirectory(session.StorageRootID, session.ID)
	if err == nil {
		_, err = storage.ReadSessionJournal(folder, job.Record, io.Discard)
		_ = folder.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	slices.Sort(outputs)
	return slices.Compact(outputs), nil
}

func (r *Repository) Unreferenced(outputs []string, attachments map[string]string) Unreferenced {
	unused := Unreferenced{Attachments: maps.Clone(attachments)}
	if len(outputs) > 0 {
		unused.records = maps.Clone(r.Records)
	}
	ids := slices.Collect(maps.Keys(attachments))
	kept := make(map[string]bool)
	keep := func(paths, uploads []string) {
		if len(outputs) > 0 {
			for _, path := range paths {
				kept[filepath.Clean(path)] = true
			}
		}
		for _, id := range uploads {
			delete(unused.Attachments, id)
		}
	}
	for _, session := range r.state.Sessions {
		id := session.ID
		refs := r.Images[id]
		keep(r.OutputRefs[id], refs.Attachments)
		keep(nil, refs.Queued)
		if _, dirty := r.Dirty[id]; dirty && r.Transcripts.Loaded(id) {
			live := r.liveRecord(id)
			keep(toolOutputFiles(live), attachmentIDsInRecord(live, ids))
		}
	}
	for _, path := range outputs {
		if !kept[path] {
			unused.outputs = append(unused.outputs, path)
		}
	}
	return unused
}

func (r *Repository) RemoveOutputs(unused Unreferenced) error {
	for _, path := range unused.outputs {
		if err := r.removeOutput(path, unused.records); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (r *Repository) RemoveHistory(session contracts.Session, record string) error {
	if err := r.removePlans(session); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := r.Remove(session.StorageRootID, session.ID, record); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r.ReleaseEmpty(session)
	return nil
}
