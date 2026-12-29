package workspace

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"

	"gcode/internal/contracts"
)

type Files struct {
	resolve         func(ctx context.Context, projectID, sessionID string) (string, string, error)
	config          string
	credentialPaths []string
	projects        atomic.Pointer[[]string]
	searchRange     atomic.Pointer[projectSearchRange]
	publish         [256]sync.Mutex
}

func New(config string, credentials []string, resolve func(context.Context, string, string) (string, string, error)) (*Files, error) {
	f := &Files{config: config, resolve: resolve}
	for _, path := range credentials {
		if path == "" {
			continue
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, errors.New("cannot resolve configured credential path")
		}
		f.credentialPaths = append(f.credentialPaths, absolute)
	}
	return f, nil
}

func (f *Files) SetProjects(projects []contracts.Project) {
	paths := make([]string, 0, 2*len(projects))
	for _, project := range projects {
		if project.Path == "" {
			continue
		}
		dir := filepath.Join(project.Path, ".gcode")
		paths = append(paths, filepath.Join(dir, "credentials.json"), filepath.Join(dir, "mcp-credentials.json"))
	}
	f.projects.Store(&paths)
}
