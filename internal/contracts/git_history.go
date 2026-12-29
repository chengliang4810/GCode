package contracts

import "context"

type GitHistoryService interface {
	ListGitHistory(context.Context, GitHistoryRequest) (GitHistoryResult, error)
}

type GitPatchRequest struct {
	Scope GitHistoryRequest `json:"scope"`
	SHA   string            `json:"sha"`
}

type GitPatchService interface {
	GitPatch(context.Context, GitPatchRequest) (string, error)
}

type GitHistoryRequest struct {
	SessionID string `json:"sessionId"`
	ProjectID string `json:"projectId"`
}

type GitHistoryResult struct {
	Root       string   `json:"root"`
	Repository bool     `json:"repository"`
	Commits    []Commit `json:"commits"`
	Truncated  bool     `json:"truncated"`
}

type GitCommitService interface {
	GitStatus(context.Context, GitHistoryRequest) (GitStatus, error)
	CommitGit(context.Context, GitCommitRequest) (GitCommitResult, error)
}

type GitStatus struct {
	Branch string `json:"branch"`
	// Revision binds the staged and all-files selections to this checkout.
	// Clients return it unchanged with the chosen IncludeAll value.
	Revision        string   `json:"revision"`
	Staged          []string `json:"staged"`
	Unstaged        []string `json:"unstaged"`
	IncludeAllError string   `json:"includeAllError,omitempty"`
}

type GitCommitRequest struct {
	Scope      GitHistoryRequest `json:"scope"`
	Revision   string            `json:"revision"`
	Message    string            `json:"message"`
	IncludeAll bool              `json:"includeAll"`
}

type GitCommitResult struct {
	SHA string `json:"sha"`
}
