package contracts

import "time"

// File kinds beyond an editable "file": "image" keeps a bitmap view, FilePreview
// is rendered by the embedded browser, and FileExternal needs a system application.
const (
	FileExternal = "external"
	FilePreview  = "preview"
)

type File struct {
	Loaded    bool   `json:"loaded"`
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Language  string `json:"language"`
	Content   string `json:"content"`
	Version   uint64 `json:"version"`
	ReadOnly  bool   `json:"readOnly"`
	Modified  bool   `json:"modified"`
	ParentID  string `json:"parentId"`
	AssetRef  string `json:"assetRef,omitempty"`
	// DocumentID follows an open file across renames. ID names its current path.
	DocumentID     string `json:"documentId,omitempty"`
	DocumentBranch string `json:"documentBranch,omitempty"`
}
type Change struct {
	ID         string     `json:"id"`
	SessionID  string     `json:"sessionId,omitempty"`
	ProjectID  string     `json:"projectId"`
	Path       string     `json:"path"`
	OldPath    string     `json:"oldPath,omitempty"`
	Status     string     `json:"status"`
	Additions  int        `json:"additions"`
	Deletions  int        `json:"deletions"`
	OldContent string     `json:"oldContent"`
	NewContent string     `json:"newContent"`
	Hunks      []DiffHunk `json:"hunks"`
	// An unavailable diff and a captured empty file both have empty body strings.
	ContentUnavailable bool `json:"contentUnavailable,omitempty"`
}

// FileDelta tracks the first and last versions of one path across changes.
// File existence is independent of whether its contents were captured.
type FileDelta struct {
	ID, OldContent, NewContent string
	ContentUnavailable         bool
	recorded, existed, exists  bool
}

func (d *FileDelta) Record(change Change) {
	if !d.recorded {
		d.recorded = true
		d.ID = change.ID
		d.existed = change.Status != "added"
		d.OldContent = change.OldContent
	}
	d.exists = change.Status != "deleted"
	d.ContentUnavailable = d.ContentUnavailable || change.ContentUnavailable
	d.NewContent = change.NewContent
	if d.ContentUnavailable {
		d.OldContent, d.NewContent = "", ""
	}
}

func (d FileDelta) Recorded() bool { return d.recorded }

func (d FileDelta) Status() string {
	switch {
	case !d.existed && !d.exists:
		return ""
	case !d.existed:
		return "added"
	case !d.exists:
		return "deleted"
	case !d.ContentUnavailable && d.OldContent == d.NewContent:
		return ""
	default:
		return "modified"
	}
}

// ReplyFileChange describes the net file change captured during one reply.
type ReplyFileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	HasDiff   bool   `json:"hasDiff"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
}
type DiffHunk struct {
	Header   string     `json:"header"`
	OldStart int        `json:"oldStart"`
	NewStart int        `json:"newStart"`
	Lines    []DiffLine `json:"lines"`
}
type DiffLine struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	OldLine int    `json:"oldLine"`
	NewLine int    `json:"newLine"`
}
type Commit struct {
	SHA        string    `json:"sha"`
	Parents    []string  `json:"parents"`
	Subject    string    `json:"subject"`
	Author     string    `json:"author"`
	AuthoredAt time.Time `json:"authoredAt"`
	Refs       []string  `json:"refs"`
}
type Terminal struct {
	StorageRootID    string `json:"storageRootId"`
	OutputRef        string `json:"outputRef,omitempty"`
	OutputIncomplete bool   `json:"outputIncomplete,omitempty"`
	StorageError     string `json:"storageError,omitempty"`
	SessionID        string `json:"sessionId"`
	ExitCode         int    `json:"exitCode"`
	ID               string `json:"id"`
	ProjectID        string `json:"projectId"`
	Title            string `json:"title"`
	CWD              string `json:"cwd"`
	Columns          int    `json:"columns"`
	Rows             int    `json:"rows"`
	Status           string `json:"status"`
	Output           string `json:"output"`
}
