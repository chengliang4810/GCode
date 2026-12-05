package contracts

import "context"

// ProjectFilesService exposes only registered project roots and paths relative
// to those roots. Listing is one directory at a time and previews are read-only.
type ProjectFilesService interface {
	ListProjectFiles(context.Context, ProjectPathRequest) (ProjectFilesResult, error)
	PreviewProjectFile(context.Context, ProjectPathRequest) (ProjectFilePreview, error)
}

// ProjectFileDownloadService reads a bounded snapshot of a registered project's file.
type ProjectFileDownloadService interface {
	ReadProjectFileDownload(context.Context, ProjectPathRequest) ([]byte, error)
}

const ProjectFileDownloadLimit = 32 << 20

type ProjectPathRequest struct {
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
}

type ProjectFilesResult struct {
	Root      string `json:"root"`
	Files     []File `json:"files"`
	Truncated bool   `json:"truncated,omitempty"`
}

type ProjectFilePreview struct {
	Content string `json:"content"`
}
