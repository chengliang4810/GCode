package diagnostics

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"gcode/internal/appinfo"
)

const (
	MaxArchiveBytes  = 24 << 20
	CaptureRetention = 24 * time.Hour
	maxFileSize      = 16 << 20
)

type Summary struct {
	Version   string    `json:"version"`
	Platform  string    `json:"platform"`
	GoVersion string    `json:"goVersion"`
	Time      time.Time `json:"createdAt"`
	Detailed  bool      `json:"detailed"`
	Providers int       `json:"providerCount"`
	Sessions  int       `json:"sessionCount"`
	Running   int       `json:"runningCount"`
	Failed    int       `json:"failureCount"`
	Captures  int       `json:"captureCount"`
}

type capture struct {
	name     string
	modified time.Time
}

func Export(ctx context.Context, directory string, summary Summary, redactor Redactor) ([]byte, error) {
	summary.Version = appinfo.Version
	summary.Platform = runtime.GOOS + "/" + runtime.GOARCH
	summary.GoVersion = runtime.Version()
	summary.Time = time.Now().UTC()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	captures, err := recentCaptures(ctx, root, summary.Time, summary.Time)
	if err != nil {
		return nil, err
	}
	remaining := MaxArchiveBytes - (1 << 20)
	for _, entry := range captures {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prefix := filepath.Join("model-wire", entry.name)
		metadata, err := readCapture(root, prefix, "metadata.json", 32<<10)
		if err != nil || !json.Valid(metadata) {
			continue
		}
		folder := fmt.Sprintf("calls/%02d/", summary.Captures+1)
		for _, file := range []string{"request.json", "response.body", "metadata.json"} {
			data, err := readCapture(root, prefix, file, min(remaining, maxFileSize))
			if err != nil {
				continue
			}
			if file == "response.body" {
				data = redactor.Stream(data)
			} else {
				data = redactor.JSON(data)
			}
			if len(data) > remaining {
				continue
			}
			remaining -= len(data) + 256
			dst, err := archive.Create(folder + file)
			if err != nil {
				return nil, err
			}
			if _, err = dst.Write(data); err != nil {
				return nil, err
			}
		}
		summary.Captures++
		if remaining < 32<<10 {
			break
		}
	}
	report, err := archive.Create("summary.json")
	if err != nil {
		return nil, err
	}
	if err = json.NewEncoder(report).Encode(summary); err != nil {
		return nil, err
	}
	if err = archive.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxArchiveBytes {
		return nil, errors.New("diagnostic archive exceeds size limit")
	}
	return buf.Bytes(), ctx.Err()
}

func recentCaptures(ctx context.Context, root *os.Root, now, until time.Time) ([]capture, error) {
	info, err := root.Lstat("model-wire")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("model-wire is not a directory")
	}
	d, err := root.Open("model-wire")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	cutoff := now.Add(-CaptureRetention)
	var list []capture
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "call-") {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.IsDir() && info.ModTime().After(cutoff) && !info.ModTime().After(until) {
			list = append(list, capture{entry.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(list, func(a, b capture) int {
		if d := b.modified.Compare(a.modified); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	return list, nil
}

func readCapture(root *os.Root, folder, name string, limit int) ([]byte, error) {
	path := filepath.Join(folder, name)
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errors.New("invalid diagnostic file")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("diagnostic file changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(data) > limit {
		return nil, errors.New("diagnostic file too large")
	}
	return data, err
}
