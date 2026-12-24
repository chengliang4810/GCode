package diagnostics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrLogSpace = errors.New("diagnostic recording paused due to unavailable disk space")

type DiskState string

const (
	DiskNormal  DiskState = "normal"
	DiskLimited DiskState = "limited"
	DiskPaused  DiskState = "paused"
	DiskUnknown DiskState = "unknown"
)

const RequestsPerPage = 20

// Until is the newest capture time in Unix nanoseconds. Later pages use the
// same upper bound so new arrivals cannot shift records across pages.
type RequestQuery struct {
	Page  int   `json:"page"`
	Until int64 `json:"until"`
}

type RequestList struct {
	RequestQuery
	Pages   int            `json:"pages"`
	Records []ModelRequest `json:"records"`
	Disk    DiskState      `json:"disk"`
}

// Capture holds a single redacted HTTP attempt, ready to be stored together.
type Capture struct {
	RequestID                   string
	Attempt                     int
	Request, Response, Metadata []byte
}

type InputPart struct {
	Kind    string `json:"kind"`
	Source  string `json:"source,omitempty"`
	Dynamic bool   `json:"dynamic,omitempty"`
	Tokens  int    `json:"tokens"`
}

type ModelRequest struct {
	ID                string      `json:"id,omitempty"`
	CreatedAt         time.Time   `json:"createdAt"`
	Provider          string      `json:"provider"`
	Model             string      `json:"model"`
	Protocol          string      `json:"protocol"`
	Attempt           int         `json:"attempt"`
	HTTPStatus        int         `json:"httpStatus"`
	ProviderRequestID string      `json:"providerRequestId,omitempty"`
	ResponseComplete  bool        `json:"responseComplete"`
	Succeeded         bool        `json:"succeeded"`
	Parts             []InputPart `json:"parts"`
	Input             *int        `json:"input,omitempty"`
	Output            *int        `json:"output,omitempty"`
	Cached            *int        `json:"cached,omitempty"`
}

type RequestView string

const (
	System  RequestView = "system"
	Tools   RequestView = "tools"
	History RequestView = "history"
	Raw     RequestView = "raw"
)

func ListRequests(ctx context.Context, directory string, redactor Redactor, query RequestQuery) (RequestList, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return RequestList{}, err
	}
	defer root.Close()
	now := time.Now()
	if query.Until <= 0 || query.Until > now.UnixNano() {
		query.Until = now.UnixNano()
	}
	captures, err := recentCaptures(ctx, root, now, time.Unix(0, query.Until))
	if err != nil {
		return RequestList{}, err
	}
	if len(captures) > 0 {
		query.Until = captures[0].modified.UnixNano()
	}
	pages := (len(captures) + RequestsPerPage - 1) / RequestsPerPage
	query.Page = max(0, min(query.Page, pages-1))
	start := query.Page * RequestsPerPage
	captures = captures[start:min(start+RequestsPerPage, len(captures))]
	records := make([]ModelRequest, 0, len(captures))
	for _, entry := range captures {
		if err := ctx.Err(); err != nil {
			return RequestList{}, err
		}
		data, err := readCapture(root, filepath.Join("model-wire", entry.name), "metadata.json", 32<<10)
		if err != nil {
			continue
		}
		var record ModelRequest
		if json.Unmarshal(redactor.JSON(data), &record) != nil || record.CreatedAt.IsZero() {
			continue
		}
		record.ID = entry.name
		records = append(records, record)
	}
	return RequestList{RequestQuery: query, Pages: pages, Records: records}, nil
}

func ReadRequest(ctx context.Context, directory, id string, view RequestView, redactor Redactor) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !strings.HasPrefix(id, "call-") || !filepath.IsLocal(id) || filepath.Base(id) != id || strings.ContainsAny(id, `/:\`) {
		return "", errors.New("invalid model request ID")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	folder := filepath.Join("model-wire", id)
	for _, name := range []string{"model-wire", folder} {
		info, err := root.Lstat(name)
		if err != nil || !info.IsDir() || name == folder && !info.ModTime().After(time.Now().Add(-CaptureRetention)) {
			return "", errors.New("model request no longer available")
		}
	}
	data, err := readCapture(root, folder, "request.json", maxFileSize)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return requestContent(redactor.JSON(data), view)
}

func requestContent(data []byte, view RequestView) (string, error) {
	if view == Raw {
		if !json.Valid(data) {
			return "", errors.New("invalid model request")
		}
		return string(data), nil
	}
	var request struct {
		System   json.RawMessage   `json:"system"`
		Tools    json.RawMessage   `json:"tools"`
		Messages []json.RawMessage `json:"messages"`
		Input    []json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(data, &request); err != nil {
		return "", err
	}
	history := request.Messages
	if request.Input != nil {
		history = request.Input
	}
	var system string
	if len(request.System) > 0 {
		var blocks []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(request.System, &blocks) == nil {
			parts := make([]string, len(blocks))
			for i, b := range blocks {
				parts[i] = b.Text
			}
			system = strings.Join(parts, "\n\n")
		} else if err := json.Unmarshal(request.System, &system); err != nil {
			return "", err
		}
	} else if len(history) > 0 {
		var first struct {
			Role    string
			Content string
		}
		if json.Unmarshal(history[0], &first) == nil && (first.Role == "system" || first.Role == "developer") {
			system = first.Content
			history = history[1:]
		}
	}
	switch view {
	case System:
		return system, nil
	case Tools:
		return displayJSON(request.Tools), nil
	case History:
		if len(history) == 0 {
			return "[]", nil
		}
		body, err := json.Marshal(history)
		if err != nil {
			return "", err
		}
		return displayJSON(body), nil
	default:
		return "", errors.New("invalid model request view")
	}
}

func displayJSON(data []byte) string {
	if len(data) == 0 {
		return "[]"
	}
	if len(data) > 1<<20 {
		return string(data)
	}
	var buf bytes.Buffer
	if json.Indent(&buf, data, "", "  ") != nil {
		return string(data)
	}
	return buf.String()
}
