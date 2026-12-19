package workbench

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/filepreview"
	"gcode/internal/linktarget"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type fileNavigation struct {
	id                          string
	target                      linktarget.Target
	sourceSession, absolutePath string
	byteColumn                  bool
}

func (s *State) LinkSourceAvailable(sessionID string) bool {
	_, err := s.linkSession(sessionID)
	return err == nil
}

func isMarkdown(name string) bool {
	extension := strings.ToLower(path.Ext(name))
	return extension == ".md" || extension == ".markdown"
}

// LinkRoot returns the source conversation's working directory, using host path
// syntax. It never reads a path on the UI machine.
func (s *State) LinkRoot(sessionID string) (string, error) {
	session, err := s.linkSession(sessionID)
	if err != nil {
		return "", err
	}
	if session.CWD != "" {
		return session.CWD, nil
	}
	return s.projectRoot(session)
}

func (s *State) projectRoot(session contracts.Session) (string, error) {
	for _, project := range s.snapshot.Projects {
		if project.ID == session.ProjectID {
			for _, worktree := range project.Worktrees {
				if worktree.ID == session.WorktreeID {
					return worktree.Path, nil
				}
			}
			return project.Path, nil
		}
	}
	return "", fmt.Errorf("conversation has no working directory")
}

// linkSession accepts only the visible workspace's root or descendants.
func (s *State) linkSession(id string) (contracts.Session, error) {
	var source contracts.Session
	for _, session := range s.snapshot.Sessions {
		if session.ID == id {
			source = session
			break
		}
	}
	if s.closed.Load() || source.ID == "" || source.Archived {
		return source, fmt.Errorf("link source conversation is unavailable")
	}
	// Links usually belong to the root or a direct child. Walk only their
	// ancestry instead of allocating a map of every conversation per link.
	// A valid ancestry cannot visit more nodes than there are conversations.
	for current, remaining := source, len(s.snapshot.Sessions); current.ID != "" && remaining > 0; remaining-- {
		if current.ID == s.scopeID {
			return source, nil
		}
		parent := slices.IndexFunc(s.snapshot.Sessions, func(session contracts.Session) bool {
			return session.ID == current.ParentSessionID
		})
		if parent < 0 {
			break
		}
		current = s.snapshot.Sessions[parent]
	}
	return source, fmt.Errorf("link source does not belong to the current workspace")
}

// OpenLink opens a transcript destination in this workspace without changing the
// central conversation. File reads retain the exact source conversation.
func (s *State) OpenLink(sessionID, raw string) error {
	target, err := linktarget.Parse(raw)
	if err != nil {
		return err
	}
	return s.openLinkTarget(sessionID, target)
}

func (s *State) reportLinkError(err error) {
	if err != nil && s.OnLinkError != nil {
		s.OnLinkError(err)
	}
}

func (s *State) openLinkTarget(sessionID string, target linktarget.Target) error {
	if _, err := s.linkSession(sessionID); err != nil {
		return err
	}
	if target.Kind == linktarget.Web {
		s.openBrowser("", target.URL)
		return nil
	}
	if target.Kind != linktarget.File {
		return fmt.Errorf("this link needs a document preview")
	}
	s.cancelLink()
	root, err := s.LinkRoot(sessionID)
	if err != nil {
		return err
	}
	absolute, _, _, err := linktarget.ResolveFile(target.Path, root)
	if err != nil {
		return err
	}
	// Line and column targets address source text, so only a whole-file target
	// previews a document the embedded browser can render.
	if target.Line == 0 && filepreview.Builtin(target.Path) && s.OnLinkConfig != nil {
		config := s.OnLinkConfig(sessionID, "")
		if config.Resolve != nil {
			if destination, ok := config.Resolve(absolute); ok && destination.Local {
				return s.openPreviewFile(sessionID, contracts.LinkedFileResult{
					File:         contracts.File{Name: path.Base(absolute), Path: target.Path, Kind: contracts.FilePreview},
					AbsolutePath: absolute,
				})
			}
		}
	}
	if filepreview.External(target.Path, nil) && s.OnLinkConfig != nil {
		config := s.OnLinkConfig(sessionID, "")
		if config.Resolve != nil {
			if destination, ok := config.Resolve(absolute); ok && destination.Local {
				return s.openExternalFile(sessionID, contracts.LinkedFileResult{
					File:         contracts.File{Name: path.Base(target.Path), Kind: contracts.FileExternal},
					AbsolutePath: absolute,
				})
			}
		}
	}
	if service, ok := s.backend.(contracts.LinkedFileService); ok {
		ctx, cancel := context.WithCancel(s.ctx)
		s.linkCancel = cancel
		generation, scope := s.linkGeneration, s.scopeID
		finish := func(result contracts.LinkedFileResult, readErr error) error {
			if s.closed.Load() || ctx.Err() != nil || generation != s.linkGeneration || scope != s.scopeID {
				return nil
			}
			defer cancel()
			s.linkCancel = nil
			if _, err := s.linkSession(sessionID); err != nil {
				return nil
			}
			if readErr != nil {
				return readErr
			}
			s.Error = ""
			if result.File.Kind == contracts.FileExternal || result.File.Kind == contracts.FilePreview {
				open := s.openExternalFile
				if result.File.Kind == contracts.FilePreview {
					open = s.openPreviewFile
				}
				return open(sessionID, result)
			}
			s.openDocument(result.File, sessionID, result.AbsolutePath, true)
			s.navigateDocument(s.documents[result.File.ID], target)
			s.choose("file", result.File.ID, result.File.Name)
			return nil
		}
		request := contracts.LinkedFileRequest{SessionID: sessionID, Path: target.Path}
		if s.win == nil {
			result, readErr := service.ReadLinkedFile(ctx, request)
			return finish(result, readErr)
		}
		win := s.win
		go func() {
			result, readErr := service.ReadLinkedFile(ctx, request)
			if ctx.Err() == nil {
				win.Update(func() { s.reportLinkError(finish(result, readErr)) })
			}
		}()
		return nil
	}
	// Deterministic backends can only expose their existing snapshot files.
	source, _ := s.linkSession(sessionID)
	projectRoot, err := s.projectRoot(source)
	if err != nil {
		return err
	}
	for _, file := range s.snapshot.Files {
		if file.ProjectID != source.ProjectID {
			continue
		}
		fileAbsolute, _, _, resolveErr := linktarget.ResolveFile(file.Path, projectRoot)
		if resolveErr != nil || !sameHostPath(fileAbsolute, absolute) || file.Kind == "directory" {
			continue
		}
		s.pendingNavigation = &fileNavigation{id: file.ID, target: target, sourceSession: sessionID, absolutePath: absolute}
		s.OpenFile(file.ID)
		s.applyPendingNavigation(file.ID)
		return nil
	}
	return fmt.Errorf("linked file is unavailable: %s", target.Path)
}

func (s *State) openExternalFile(sessionID string, result contracts.LinkedFileResult) error {
	if s.OnOpenExternalFile == nil {
		return fmt.Errorf("system file opener is unavailable")
	}
	s.Error = ""
	s.OnOpenExternalFile(sessionID, result)
	return nil
}

// openPreviewFile lets the host resolve a previewable file: a local path stays in
// place and a remote host's resource is downloaded before the preview opens.
func (s *State) openPreviewFile(sessionID string, result contracts.LinkedFileResult) error {
	if s.OnOpenFilePreview == nil {
		return fmt.Errorf("file preview is unavailable")
	}
	s.Error = ""
	s.OnOpenFilePreview(sessionID, result)
	return nil
}

func sameHostPath(a, b string) bool {
	if len(a) >= 2 && a[1] == ':' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (s *State) cancelLink() {
	if s.linkCancel != nil {
		s.linkCancel()
		s.linkCancel = nil
	}
	s.linkGeneration++
}

func (s *State) applyPendingNavigation(id string) {
	navigation := s.pendingNavigation
	if navigation == nil || navigation.id != id || s.documents[id] == nil {
		return
	}
	s.pendingNavigation = nil
	d := s.documents[id]
	if navigation.sourceSession != "" {
		d.sourceSession, d.absolutePath = navigation.sourceSession, navigation.absolutePath
	}
	if navigation.byteColumn {
		d.focus = true
		d.editor.GoTo(editor.Pos{Line: navigation.target.Line - 1, Col: max(0, navigation.target.Column)})
		d.setPreview(false)
	} else {
		s.navigateDocument(d, navigation.target)
	}
}

func (s *State) navigateDocument(d *document, target linktarget.Target) {
	if d == nil {
		return
	}
	d.focus = true
	if target.Line > 0 {
		d.editor.GoTo(editor.Pos{Line: target.Line - 1, Col: linktarget.CharacterColumn(d.editor.Buffer.String(), target.Line, target.Column)})
		d.setPreview(false)
	} else if isMarkdown(d.file.Path) {
		d.setPreview(true)
		d.scrollMarkdownTo(target.Anchor)
	}
}

func (s *State) openDocument(file contracts.File, sessionID, absolute string, linked bool) {
	if d := s.documents[file.ID]; d != nil {
		if absolute != "" {
			d.absolutePath, d.sourceSession = absolute, sessionID
		}
		if linked {
			if d.editor.Buffer.Modified() {
				if file.Content != d.file.Content {
					d.conflict = &file
				}
			} else {
				if file.Content != d.editor.Buffer.String() {
					d.editor.Buffer.Reset(file.Content)
				}
				imageChanged := file.Kind == "image" && (imageResourceChanged(d.file, file) || d.image == nil)
				d.file, d.deleted, d.conflict = file, false, nil
				if imageChanged {
					d.image, d.imageError = nil, ""
					s.loadDocumentImage(d)
				}
			}
		}
		return
	}
	buffer := editor.NewBuffer(file.Content)
	buffer.SetLanguage(editor.LanguageFor(file.Path))
	d := &document{file: file, reloadOpen: ui.NewSignal(false), editor: &editor.State{Buffer: buffer, ReadOnly: file.ReadOnly, Label: file.Name, NoScrollPastEnd: true},
		preview: isMarkdown(file.Path), sourceSession: sessionID, absolutePath: absolute, linked: linked}
	for _, known := range s.snapshot.Files {
		if known.ID == file.ID {
			d.linked = false
			break
		}
	}
	s.documents[file.ID] = d
	if d.absolutePath == "" {
		source, _ := s.linkSession(sessionID)
		if root, err := s.projectRoot(source); err == nil {
			d.absolutePath, _, _, _ = linktarget.ResolveFile(file.Path, root)
		}
	}
	if file.Kind == "image" {
		s.loadDocumentImage(d)
	}
}

func imageResourceChanged(previous, next contracts.File) bool {
	return previous.Kind != next.Kind || previous.Version != next.Version || previous.AssetRef != next.AssetRef
}

func (s *State) loadDocumentImage(d *document) {
	read, finish := s.documentImageRequest(d)
	if s.win == nil {
		data, err := read(s.ctx)
		finish(data, err)
		return
	}
	ctx, win := s.ctx, s.win
	go func() {
		data, err := read(ctx)
		if ctx.Err() == nil {
			win.Update(func() { finish(data, err) })
		}
	}()
}

// documentImageRequest snapshots resource ownership on the UI thread. Its reader
// handles bytes only; completion must run on the UI thread.
func (s *State) documentImageRequest(d *document) (func(context.Context) ([]byte, error), func([]byte, error)) {
	d.imageGeneration++
	generation := d.imageGeneration
	ref, scope, id, version := d.file.AssetRef, s.scopeID, d.file.ID, d.file.Version
	service, hasResources := s.backend.(contracts.ResourceService)
	read := func(ctx context.Context) ([]byte, error) {
		if strings.HasPrefix(ref, "resource://") {
			if hasResources {
				return service.ReadResource(ctx, ref)
			}
			return nil, fmt.Errorf("image resource is unavailable")
		}
		// Only bundled fixtures use application assets.
		return assets.Read(ref)
	}
	finish := func(data []byte, err error) {
		current := s.documents[id]
		if scope != s.scopeID {
			current = s.scopes[scope].documents[id]
		}
		if s.closed.Load() || current != d || d.imageGeneration != generation || d.file.AssetRef != ref || d.file.Version != version {
			return
		}
		if err == nil {
			if strings.HasSuffix(strings.ToLower(ref), ".svg") {
				d.image, err = ui.ParseSVG(data)
			} else {
				d.image, err = ui.DecodeBitmap(data)
			}
		}
		if err != nil {
			d.imageError = err.Error()
		}
		if revision := d.imageRevision; revision != nil {
			revision.Update(func(n uint64) uint64 { return n + 1 })
		}
	}
	return read, finish
}

func (s *State) openPreviewLink(d *document, raw string, openExternal func(string)) error {
	if _, err := s.linkSession(d.sourceSession); err != nil {
		return err
	}
	target, err := linktarget.ParsePreview(raw, d.absolutePath)
	if err != nil {
		return err
	}
	switch target.Kind {
	case linktarget.Mail:
		openExternal(target.URL)
		return nil
	case linktarget.Anchor:
		d.scrollMarkdownTo(target.Anchor)
		return nil
	default:
		return s.openLinkTarget(d.sourceSession, target)
	}
}

// OpenPreviewLink routes links relative to a document on the source host.
// External actions are supplied by the desktop's shared link configuration.
func (s *State) OpenPreviewLink(sessionID, documentPath, raw string) error {
	if _, err := s.linkSession(sessionID); err != nil {
		return err
	}
	target, err := linktarget.ParsePreview(raw, documentPath)
	if err != nil {
		return err
	}
	if target.Kind == linktarget.Anchor {
		for _, d := range s.documents {
			if d.sourceSession == sessionID && sameHostPath(d.absolutePath, documentPath) {
				d.scrollMarkdownTo(target.Anchor)
				return nil
			}
		}
		return fmt.Errorf("preview document is unavailable")
	}
	if target.Kind == linktarget.Mail {
		if s.OnLinkConfig != nil {
			config := s.OnLinkConfig(sessionID, documentPath)
			if config.OpenExternal != nil {
				config.OpenExternal(raw)
				return nil
			}
		}
		return fmt.Errorf("mail links are unavailable")
	}
	return s.openLinkTarget(sessionID, target)
}

type markdownAnchorRequest struct {
	anchor   string
	sequence uint64
}

func (d *document) anchorRequest() *ui.Signal[markdownAnchorRequest] {
	if d.markdownAnchor == nil {
		d.markdownAnchor = ui.NewSignal(markdownAnchorRequest{})
	}
	return d.markdownAnchor
}

func (d *document) scrollMarkdownTo(anchor string) {
	d.anchorRequest().Update(func(previous markdownAnchorRequest) markdownAnchorRequest {
		return markdownAnchorRequest{anchor: anchor, sequence: previous.sequence + 1}
	})
}
