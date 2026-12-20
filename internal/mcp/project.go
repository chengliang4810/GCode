package mcp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gcode/internal/storage"
)

var ErrGlobalProject = errors.New("the global configuration directory cannot be used for project MCP settings")

type projectLayer struct {
	cwd       string
	base      []Config
	overrides map[string]serverEntry
}

func (s Settings) ProjectPath() string {
	if s.project == nil {
		return ""
	}
	return s.project.cwd
}

func (s Settings) Inherits(id string) bool {
	if s.project == nil {
		return false
	}
	_, inherited := s.project.overrides[id]
	return inherited
}

func (s Settings) credentialScope() string {
	if s.project == nil {
		return "global/"
	}
	cwd := s.project.cwd
	if runtime.GOOS == "windows" {
		cwd = strings.ToLower(cwd)
	}
	digest := sha256.Sum256([]byte(cwd))
	return fmt.Sprintf("project/%x/", digest[:16])
}

func (s Settings) Project(root, cwd string) (Settings, error) {
	if !filepath.IsAbs(cwd) || !s.Trusts(cwd) {
		return Settings{}, errors.New("project MCP configuration disabled for untrusted directory")
	}
	path, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return Settings{}, err
	}
	dir := storage.ProjectConfigDirectory(root, path)
	if dir == "" {
		return Settings{}, ErrGlobalProject
	}
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return Settings{}, fmt.Errorf("%s must be a directory", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Settings{}, err
	}
	p := Settings{project: &projectLayer{cwd: path, base: s.Servers, overrides: map[string]serverEntry{}}}
	if err := p.read(dir, root); err != nil {
		return Settings{}, err
	}
	return p, nil
}

func (s *Settings) inherit(name string) (Config, bool) {
	if s.project == nil {
		return Config{}, false
	}
	for _, c := range s.project.base {
		if c.Name == name {
			return c.Clone(), true
		}
	}
	return Config{}, false
}

func (s *Settings) Override(id string, enabled bool) error {
	if s.project == nil {
		return errors.New("an MCP override requires a trusted project")
	}
	for _, c := range s.project.base {
		if c.ID != id {
			continue
		}
		if slices.ContainsFunc(s.Servers, func(v Config) bool { return c.Name == v.Name || c.ID == v.ID }) {
			return errors.New("an MCP server is already defined in this project")
		}
		config := c.Clone()
		config.Disabled = !enabled
		s.Servers = append(s.Servers, config)
		s.project.overrides[c.ID] = serverEntry{Enabled: &enabled}
		return nil
	}
	return errors.New("MCP server not found")
}

func (s Settings) projectCollision(c Config) bool {
	return s.project != nil && slices.ContainsFunc(s.project.base, func(other Config) bool {
		return c.Name != other.Name && (c.ID == other.ID || NormalizeName(c.Name) == NormalizeName(other.Name))
	})
}

func (s Settings) overrideEntry(c Config) (serverEntry, error) {
	base, ok := s.inherit(c.Name)
	if !ok || c.ID != base.ID || c.Command != base.Command || c.URL != base.URL || !slices.Equal(c.Args, base.Args) {
		return serverEntry{}, errors.New("an inherited server cannot change its endpoint")
	}
	prev := s.project.overrides[c.ID]
	entry := serverEntry{ToolExposure: prev.ToolExposure}
	if prev.Enabled != nil || base.Disabled != c.Disabled {
		enabled := !c.Disabled
		entry.Enabled = &enabled
	}
	if prev.Exposure != "" || c.Exposure != base.Exposure {
		entry.Exposure = c.Exposure
	}
	return entry, nil
}

func openProjectConfig(root string) (*os.Root, error) {
	const name = ".gcode"
	parent, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	if err := parent.MkdirAll(name, 0700); err != nil {
		return nil, err
	}
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("MCP settings must use a directory")
	}
	return parent.OpenRoot(name)
}
