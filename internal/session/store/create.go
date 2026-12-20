package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/session"
	"gcode/internal/storage"
)

func (r *Repository) Create(input contracts.CreateSession, rootID string) (contracts.Session, error) {
	s := contracts.Session{
		StorageRootID: rootID, CreationRequestID: input.RequestID, ProjectID: input.ProjectID, DeviceID: "local",
		Title: input.Name, TitlePlaceholder: strings.TrimSpace(input.Name) == "",
	}
	if s.TitlePlaceholder {
		s.Title = "New conversation"
	}
	if s.ProjectID != "" {
		for _, project := range r.state.Projects {
			if project.ID == s.ProjectID {
				s.CWD = project.Path
				break
			}
		}
		if s.CWD == "" {
			return contracts.Session{}, errors.New("project not found")
		}
	}
	selection := r.state.ChoicesFor(input.ProjectID).Preferred(r.state.Settings.ModelPicker)
	s.ModelID, s.ReasoningLevel = selection.ModelID, selection.Reasoning
	return r.Begin(s)
}

func (r *Repository) Begin(s contracts.Session) (contracts.Session, error) {
	if s.StorageRootID == "" {
		s.StorageRootID = r.storage.ActiveRootID()
	}
	id, root, err := r.reserve(s.StorageRootID)
	if err != nil {
		return contracts.Session{}, err
	}
	s.ID = id
	if s.CWD == "" {
		if err := createWorkspace(root, id); err != nil {
			r.ReleaseEmpty(s)
			return contracts.Session{}, err
		}
		s.CWD = filepath.Join(root, "workspaces", id)
	}
	s.Status, s.CreatedAt = contracts.Idle, time.Now()
	s.UpdatedAt = s.CreatedAt
	r.state.Sessions = append([]contracts.Session{s}, r.state.Sessions...)
	r.Transcripts[s.ID] = &session.Transcript{}
	r.state.Messages[s.ID] = []contracts.Message{}
	r.MarkDirty(s.ID)
	return s, nil
}

func createWorkspace(root, id string) error {
	handle, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer handle.Close()
	if err := storage.MkdirRoot(handle, "workspaces", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	directory, err := storage.OpenRealDirectory(handle, "workspaces")
	if err != nil {
		return err
	}
	defer directory.Close()
	return storage.MkdirRoot(directory, id, 0700)
}
