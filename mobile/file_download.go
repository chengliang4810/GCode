package main

import (
	"context"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"gcode/internal/contracts"
)

func (l *link) copyWorkspaceFile(ctx context.Context, projectID, sessionID, file string, dst io.Writer) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	if sessionID != "" {
		return client.CopySessionFile(ctx, contracts.SessionPathRequest{SessionID: sessionID, Path: file}, dst)
	}
	return client.CopyProjectFile(ctx, contracts.ProjectPathRequest{ProjectID: projectID, Path: file}, dst)
}

func saveMobileFile(ctx context.Context, name string, copyFile func(io.Writer) error) error {
	file, err := os.CreateTemp("", "gcode-host-file-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = copyFile(file)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = mygo.Dialog.SaveCopy(file.Name(), path.Base(strings.ReplaceAll(name, "\\", "/")))
	return err
}

func fileRequestContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(context.Background(), timeout)
	}
	return context.WithCancel(context.Background())
}

func (a *app) downloadWorkspaceFile(preview *filePreviewState, projectID, sessionID string, run func(time.Duration, func(context.Context, *link) func())) {
	if preview.path == "" || preview.loading || preview.downloading {
		return
	}
	preview.downloading = true
	preview.downloadProblem = ""
	file := preview.path
	a.repaint()
	run(0, func(ctx context.Context, l *link) func() {
		err := saveMobileFile(ctx, file, func(dst io.Writer) error {
			return l.copyWorkspaceFile(ctx, projectID, sessionID, file, dst)
		})
		return func() {
			preview.downloading = false
			if err != nil {
				preview.downloadProblem = a.describe(wrap(err, "The file could not be downloaded."))
			}
		}
	})
}
