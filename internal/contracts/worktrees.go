package contracts

import "context"

type WorktreeService interface {
	ListWorktrees(context.Context, WorktreeListRequest) ([]WorktreeStatus, error)
	CreateWorktree(context.Context, WorktreeCreateRequest) (Worktree, error)
	RemoveWorktree(context.Context, WorktreeRemoveRequest) error
}

type WorktreeListRequest struct {
	ProjectID string `json:"projectId"`
}

type WorktreeCreateRequest struct {
	ProjectID string `json:"projectId"`
	Base      string `json:"base"`
}

type WorktreeRemoveRequest struct {
	ProjectID  string `json:"projectId"`
	WorktreeID string `json:"worktreeId"`
	Head       string `json:"head"`
}

type WorktreeStatus struct {
	Worktree     Worktree           `json:"worktree"`
	Head         string             `json:"head"`
	Sessions     []WorktreeSession  `json:"sessions,omitempty"`
	Dirty        bool               `json:"dirty"`
	Changes      []WorktreeChange   `json:"changes,omitempty"`
	TotalChanges int                `json:"totalChanges,omitempty"`
	Protection   WorktreeProtection `json:"protection,omitempty"`
}

type WorktreeChange struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

type WorktreeSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type WorktreeProtection string

const (
	WorktreePrimary     WorktreeProtection = "primary"
	WorktreeExternal    WorktreeProtection = "external"
	WorktreeUnavailable WorktreeProtection = "unavailable"
	WorktreeInUse       WorktreeProtection = "inUse"
	WorktreeDirty       WorktreeProtection = "dirty"
	WorktreeUnmerged    WorktreeProtection = "unmerged"
	WorktreeLocked      WorktreeProtection = "locked"
)
