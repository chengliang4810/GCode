package contracts

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strings"
)

type WorkspaceMutations interface {
	CreateProject(context.Context, CreateProject) error
	RenameProject(context.Context, RenameProject) error
	DeleteProject(context.Context, DeleteProject) error
	RefreshProjectFiles(context.Context, RefreshProjectFiles) error
	ChangeFile(context.Context, ChangeFile) error
	CreateTerminal(context.Context, CreateTerminal) error
	CloseTerminal(context.Context, CloseTerminal) error
	UpdateTerminal(context.Context, UpdateTerminal) error
	ChangeGitRef(context.Context, ChangeGitRef) error
}

type CreateProject struct {
	ID            string         `json:"id,omitempty"`
	ProjectCreate *ProjectCreate `json:"projectCreate,omitempty"`
}

func (c CreateProject) Apply(ctx context.Context, to Mutations) error {
	return to.CreateProject(ctx, c)
}

func (c CreateProject) Clone() CreateProject {
	c.ProjectCreate = copyPointer(c.ProjectCreate)
	return c
}

func (c CreateProject) Freeze() Operation { return c.Clone() }

func (c CreateProject) Validate() error {
	if c.ProjectCreate == nil {
		return errors.New("project is required")
	}
	return nil
}

type RenameProject struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

func (c RenameProject) Apply(ctx context.Context, to Mutations) error {
	return to.RenameProject(ctx, c)
}

func (c RenameProject) Freeze() Operation { return c }

func (c RenameProject) Validate() error {
	if c.ID == "" || strings.TrimSpace(c.Name) == "" {
		return errors.New("project ID and name are required")
	}
	return nil
}

type DeleteProject struct {
	ID string `json:"id,omitempty"`
}

func (c DeleteProject) Apply(ctx context.Context, to Mutations) error {
	return to.DeleteProject(ctx, c)
}

func (c DeleteProject) Freeze() Operation { return c }

func (c DeleteProject) Validate() error {
	if c.ID == "" {
		return errors.New("project ID is required")
	}
	return nil
}

type RefreshProjectFiles struct {
	ID string `json:"id,omitempty"`
}

func (c RefreshProjectFiles) Apply(ctx context.Context, to Mutations) error {
	return to.RefreshProjectFiles(ctx, c)
}

func (c RefreshProjectFiles) Freeze() Operation { return c }

func (c RefreshProjectFiles) Validate() error {
	if c.ID == "" {
		return errors.New("project ID is required")
	}
	return nil
}

type FileAction uint8

const (
	FileOpen FileAction = iota + 1
	FileCreate
	FileSave
	FileRename
	FileDelete
)

// FileVersion identifies the original bytes for an optimistic editor save.
func FileVersion(data []byte) uint64 {
	hash := sha256.Sum256(data)
	return binary.LittleEndian.Uint64(hash[:8])
}

type ChangeFile struct {
	Action    FileAction `json:"-"`
	ID        string     `json:"id,omitempty"`
	ProjectID string     `json:"projectId,omitempty"`
	Path      string     `json:"path,omitempty"`
	Text      string     `json:"text,omitempty"`
	Name      string     `json:"name,omitempty"`
	Version   uint64     `json:"version,omitempty"`
	Enabled   bool       `json:"enabled"`
	// Editor saves address the opened document even if the path has been reused.
	DocumentID string `json:"documentId,omitempty"`
}

func (c ChangeFile) Apply(ctx context.Context, to Mutations) error { return to.ChangeFile(ctx, c) }

func (c ChangeFile) Freeze() Operation { return c }

func (c ChangeFile) Validate() error {
	switch c.Action {
	case FileOpen, FileSave, FileRename, FileDelete:
		if c.ID == "" {
			return errors.New("object ID is required")
		}
		return nil
	case FileCreate:
		return nil
	}
	return errors.New("unknown file action")
}

type CreateTerminal struct {
	ID        string `json:"id,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Path      string `json:"path,omitempty"`
}

func (c CreateTerminal) Apply(ctx context.Context, to Mutations) error {
	return to.CreateTerminal(ctx, c)
}

func (c CreateTerminal) Freeze() Operation { return c }

func (c CreateTerminal) TargetSessionID() string { return c.SessionID }

type CloseTerminal struct {
	ID string `json:"id,omitempty"`
}

func (c CloseTerminal) Apply(ctx context.Context, to Mutations) error {
	return to.CloseTerminal(ctx, c)
}

func (c CloseTerminal) Freeze() Operation { return c }

func (c CloseTerminal) Validate() error {
	if c.ID == "" {
		return errors.New("object ID is required")
	}
	return nil
}

type TerminalAction uint8

const (
	TerminalWrite TerminalAction = iota + 1
	TerminalResize
	TerminalClear
)

type UpdateTerminal struct {
	Action       TerminalAction `json:"-"`
	ID           string         `json:"id,omitempty"`
	TerminalSize *TerminalSize  `json:"terminalSize,omitempty"`
	Text         string         `json:"text,omitempty"`
}

func (c UpdateTerminal) Apply(ctx context.Context, to Mutations) error {
	return to.UpdateTerminal(ctx, c)
}

func (c UpdateTerminal) Clone() UpdateTerminal {
	c.TerminalSize = copyPointer(c.TerminalSize)
	return c
}

func (c UpdateTerminal) Freeze() Operation { return c.Clone() }

func (c UpdateTerminal) Validate() error {
	switch c.Action {
	case TerminalWrite, TerminalClear:
		if c.ID == "" {
			return errors.New("object ID is required")
		}
		return nil
	case TerminalResize:
		if c.TerminalSize == nil {
			return errors.New("terminal size is required")
		}
		if c.ID == "" {
			return errors.New("object ID is required")
		}
		return nil
	}
	return errors.New("unknown terminal action")
}

type GitRefAction uint8

const (
	GitListRefs GitRefAction = iota + 1
	GitSwitchRef
)

type ChangeGitRef struct {
	Action GitRefAction `json:"-"`
	Scope  RepoRefScope `json:"scope"`
	Ref    string       `json:"ref,omitempty"`
}

func (c ChangeGitRef) Apply(ctx context.Context, to Mutations) error { return to.ChangeGitRef(ctx, c) }

func (c ChangeGitRef) Freeze() Operation { return c }

func (r ChangeGitRef) Validate() error {
	if r.Action != GitListRefs && r.Action != GitSwitchRef {
		return errors.New("unknown git ref action")
	}
	if !r.Scope.Valid() {
		return errors.New("repository scope is required")
	}
	if r.Action == GitSwitchRef && strings.TrimSpace(r.Ref) == "" {
		return errors.New("a local repository ref is required")
	}
	if r.Action == GitListRefs && r.Ref != "" {
		return errors.New("unexpected ref for list request")
	}
	return nil
}
