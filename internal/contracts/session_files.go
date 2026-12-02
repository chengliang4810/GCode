package contracts

import "context"

// SessionFilesService lists the owning host's current session working directory.
type SessionFilesService interface {
	ListSessionFiles(context.Context, SessionFilesRequest) (SessionFilesResult, error)
}

type SessionFilesRequest struct {
	SessionID string `json:"sessionId"`
}

type SessionFilesResult struct {
	Root  string `json:"root"`
	Files []File `json:"files"`
}

// SessionDirectoryService browses one directory or previews a UTF-8 file in
// the exact working directory of a host-owned session, including a worktree.
type SessionDirectoryService interface {
	ListSessionDirectory(context.Context, SessionPathRequest) (ProjectFilesResult, error)
	PreviewSessionFile(context.Context, SessionPathRequest) (ProjectFilePreview, error)
}

// SessionPathRequest names a path relative to the host's stored session CWD.
// An empty path means the root when listing a directory.
type SessionPathRequest struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
}
