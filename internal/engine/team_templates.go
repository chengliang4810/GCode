package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

const (
	teamTemplateDirectory    = "teams"
	teamTemplateMaxBytes     = 1 << 20
	teamTemplateDefaultID    = "default"
	teamTemplateGlobalScope  = "global"
	teamTemplateProjectScope = "project"
)

type teamTemplateFrontmatter struct {
	ID           string                           `yaml:"id"`
	Name         string                           `yaml:"name"`
	Description  string                           `yaml:"description"`
	Instructions string                           `yaml:"instructions"`
	Scope        string                           `yaml:"scope"`
	ProjectID    string                           `yaml:"projectId"`
	Members      []contracts.TeamMemberDefinition `yaml:"members"`
}

// discoverTeamTemplatesLocked reads the requested global/project scopes. Files
// are the source of truth; the returned values are detached before they enter
// the snapshot so a caller cannot mutate the discovered catalog.
func (e *Engine) discoverTeamTemplatesLocked(projectID, scope, sessionID string) ([]contracts.TeamTemplate, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope != "" && scope != teamTemplateGlobalScope && scope != teamTemplateProjectScope {
		return nil, fmt.Errorf("unknown team template scope %q", scope)
	}
	byID := make(map[string]contracts.TeamTemplate)
	if scope == "" || scope == teamTemplateGlobalScope {
		if err := e.readTeamTemplateDirectoryLocked(filepath.Join(e.storage.ConfigDirectory(), teamTemplateDirectory), "", byID); err != nil {
			return nil, err
		}
	}
	if (scope == "" || scope == teamTemplateProjectScope) && projectID != "" {
		directory, err := e.teamProjectTemplateDirectoryLocked(projectID, sessionID)
		if err != nil {
			return nil, err
		}
		if err := e.readTeamTemplateDirectoryLocked(directory, projectID, byID); err != nil {
			return nil, err
		}
	}
	result := make([]contracts.TeamTemplate, 0, len(byID))
	for _, template := range byID {
		result = append(result, contracts.CloneTeamTemplate(template))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (e *Engine) teamProjectTemplateDirectoryLocked(projectID, sessionID string) (string, error) {
	project, ok := e.projectLocked(projectID)
	if !ok {
		return "", errors.New("project not found")
	}
	directory := project.Path
	if index := e.sessionIndex(sessionID); index >= 0 {
		session := e.state.Sessions[index]
		if session.ProjectID == projectID && session.CWD != "" {
			directory = session.CWD
		}
	}
	return filepath.Join(directory, ".agents", teamTemplateDirectory), nil
}

func (e *Engine) projectLocked(projectID string) (contracts.Project, bool) {
	for _, project := range e.state.Projects {
		if project.ID == projectID {
			return project, true
		}
	}
	return contracts.Project{}, false
}

func (e *Engine) readTeamTemplateDirectoryLocked(directory, projectID string, result map[string]contracts.TeamTemplate) error {
	if err := rejectTeamTemplateSymlinks(directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read team templates: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		data, err := readTeamTemplateFile(path)
		if err != nil {
			return fmt.Errorf("read team template %q: %w", path, err)
		}
		template, err := parseTeamTemplate(entry.Name(), data, projectID)
		if err != nil {
			return fmt.Errorf("parse team template %q: %w", path, err)
		}
		if _, exists := result[template.ID]; !exists || projectID != "" {
			result[template.ID] = template
		}
	}
	return nil
}

func readTeamTemplateFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("symbolic links are not allowed")
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("template is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, teamTemplateMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > teamTemplateMaxBytes {
		return nil, fmt.Errorf("template exceeds %d bytes", teamTemplateMaxBytes)
	}
	return data, nil
}

func parseTeamTemplate(filename string, data []byte, projectID string) (contracts.TeamTemplate, error) {
	slug := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	if !validTeamTemplateSlug(slug) {
		return contracts.TeamTemplate{}, errors.New("file name is not a valid template slug")
	}
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	frontmatter, body, hasFrontmatter := splitTeamTemplateFrontmatter(content)
	if strings.HasPrefix(content, "---\n") && !hasFrontmatter {
		return contracts.TeamTemplate{}, errors.New("frontmatter is missing its closing delimiter")
	}
	meta := teamTemplateFrontmatter{}
	if hasFrontmatter && strings.TrimSpace(frontmatter) != "" {
		if err := yaml.Unmarshal([]byte(frontmatter), &meta); err != nil {
			return contracts.TeamTemplate{}, err
		}
	}
	if meta.ID == "" {
		meta.ID = slug
	}
	if meta.ID != slug {
		return contracts.TeamTemplate{}, errors.New("template id must match its file name")
	}
	if !validTeamTemplateSlug(meta.ID) {
		return contracts.TeamTemplate{}, errors.New("template id is not a valid slug")
	}
	if meta.Name == "" {
		meta.Name = strings.ReplaceAll(slug, "-", " ")
	}
	if projectID != "" {
		meta.Scope, meta.ProjectID = teamTemplateProjectScope, projectID
	} else {
		meta.Scope, meta.ProjectID = teamTemplateGlobalScope, ""
	}
	if meta.Instructions == "" {
		meta.Instructions = strings.TrimSpace(body)
	}
	for i := range meta.Members {
		meta.Members[i].Name = strings.TrimSpace(meta.Members[i].Name)
		meta.Members[i].Role = strings.TrimSpace(meta.Members[i].Role)
		meta.Members[i].ProfileID = strings.TrimSpace(meta.Members[i].ProfileID)
		if meta.Members[i].Name == "" || meta.Members[i].ProfileID == "" {
			return contracts.TeamTemplate{}, fmt.Errorf("member %d needs name and profile", i+1)
		}
	}
	return contracts.TeamTemplate{
		ID: meta.ID, Name: strings.TrimSpace(meta.Name), Description: strings.TrimSpace(meta.Description),
		Instructions: strings.TrimSpace(meta.Instructions), Scope: strings.TrimSpace(meta.Scope), ProjectID: meta.ProjectID,
		Members: slices.Clone(meta.Members),
	}, nil
}

func splitTeamTemplateFrontmatter(content string) (header, body string, ok bool) {
	if !strings.HasPrefix(content, "---\n") {
		return "", content, false
	}
	rest := content[len("---\n"):]
	index := strings.Index(rest, "\n---\n")
	if index < 0 {
		return "", content, false
	}
	return rest[:index], rest[index+len("\n---\n"):], true
}

func validTeamTemplateSlug(value string) bool {
	if len(value) == 0 || len(value) > 64 || value[0] == '-' || value[0] == '_' || value[len(value)-1] == '-' || value[len(value)-1] == '_' {
		return false
	}
	for _, r := range value {
		if r != '-' && r != '_' && !unicode.IsLower(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func normalizeTeamTemplateSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	separator := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if r > unicode.MaxASCII {
				continue
			}
			builder.WriteRune(r)
			separator = false
			continue
		}
		if !separator && builder.Len() > 0 {
			builder.WriteByte('-')
			separator = true
		}
	}
	return strings.Trim(builder.String(), "-_")
}

func teamTemplatePath(e *Engine, template contracts.TeamTemplate, sessionID string) (string, error) {
	slug := template.ID
	if !validTeamTemplateSlug(slug) {
		slug = normalizeTeamTemplateSlug(slug)
	}
	if !validTeamTemplateSlug(slug) {
		return "", errors.New("template ID must be a valid slug")
	}
	scope := strings.ToLower(strings.TrimSpace(template.Scope))
	if scope == "" && template.ProjectID != "" {
		scope = teamTemplateProjectScope
	}
	if scope != "" && scope != teamTemplateGlobalScope && scope != teamTemplateProjectScope {
		return "", fmt.Errorf("unknown team template scope %q", template.Scope)
	}
	if scope == teamTemplateProjectScope {
		if template.ProjectID == "" {
			return "", errors.New("project ID is required for a project template")
		}
		directory, err := e.teamProjectTemplateDirectoryLocked(template.ProjectID, sessionID)
		if err != nil {
			return "", err
		}
		return filepath.Join(directory, slug+".md"), nil
	}
	return filepath.Join(e.storage.ConfigDirectory(), teamTemplateDirectory, slug+".md"), nil
}

func marshalTeamTemplate(template contracts.TeamTemplate) []byte {
	meta := teamTemplateFrontmatter{
		ID: template.ID, Name: template.Name, Description: template.Description, Scope: template.Scope,
		ProjectID: template.ProjectID, Members: template.Members,
	}
	header, _ := yaml.Marshal(meta)
	instructions := strings.TrimSpace(template.Instructions)
	if instructions == "" {
		return append([]byte("---\n"), append(header, []byte("---\n")...)...)
	}
	data := append([]byte("---\n"), header...)
	data = append(data, "---\n\n"...)
	data = append(data, instructions...)
	data = append(data, '\n')
	return data
}

func (e *Engine) saveTeamTemplateLocked(template contracts.TeamTemplate, sessionID string) error {
	if strings.TrimSpace(template.Name) == "" {
		return errors.New("team template name is required")
	}
	if template.ID == "" {
		template.ID = normalizeTeamTemplateSlug(template.Name)
	}
	if !validTeamTemplateSlug(template.ID) {
		return errors.New("team template ID must be a lowercase slug")
	}
	if template.Scope == "" {
		if template.ProjectID != "" {
			template.Scope = teamTemplateProjectScope
		} else {
			template.Scope = teamTemplateGlobalScope
		}
	}
	if strings.EqualFold(template.Scope, teamTemplateGlobalScope) {
		template.ProjectID = ""
	}
	path, err := teamTemplatePath(e, template, sessionID)
	if err != nil {
		return err
	}
	if err := rejectTeamTemplateSymlinks(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create team template directory: %w", err)
	}
	if err := rejectTeamTemplateSymlinks(filepath.Dir(path)); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("team template path cannot be a symbolic link")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := storage.WriteBytesRoot(root, filepath.Base(path), marshalTeamTemplate(template)); err != nil {
		return fmt.Errorf("save team template: %w", err)
	}
	return nil
}

func openTeamTemplateWriteRoot(configRoot string) (*os.Root, error) {
	directory := filepath.Join(configRoot, teamTemplateDirectory)
	if err := rejectTeamTemplateSymlinks(directory); err != nil {
		return nil, err
	}
	config, err := os.OpenRoot(configRoot)
	if err != nil {
		return nil, err
	}
	defer config.Close()
	if err := config.MkdirAll(teamTemplateDirectory, 0700); err != nil {
		return nil, err
	}
	if err := rejectTeamTemplateSymlinks(directory); err != nil {
		return nil, err
	}
	return config.OpenRoot(teamTemplateDirectory)
}

func (e *Engine) deleteTeamTemplateLocked(template contracts.TeamTemplate, sessionID string) error {
	path, err := teamTemplatePath(e, template, sessionID)
	if err != nil {
		return err
	}
	if err := rejectTeamTemplateSymlinks(path); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove(filepath.Base(path)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("delete team template: %w", err)
	}
	return nil
}

// rejectTeamTemplateSymlinks checks every existing path component before any
// template directory or file is read or written. It deliberately permits
// missing components so callers can create the directory, but never follows an
// existing link supplied through a project or template path.
func rejectTeamTemplateSymlinks(path string) error {
	path = filepath.Clean(path)
	root := filepath.VolumeName(path) + string(filepath.Separator)
	if root == string(filepath.Separator) && filepath.VolumeName(path) == "" && !filepath.IsAbs(path) {
		root = "."
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return fmt.Errorf("resolve team template path: %w", err)
	}
	current := root
	if relative == "." {
		return nil
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if component == "" || component == "." {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect team template path: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("team template path cannot contain a symbolic link: %s", current)
		}
	}
	return nil
}
