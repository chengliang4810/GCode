package desktop

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"
	"gcode/internal/linkui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func (a *App) configureWorkspaceLinks() {
	a.workspace.OnLinkError = a.showLinkError
	a.workspace.OnOpenExternalFile = a.openExternalWorkspaceFile
	a.workspace.OnOpenFilePreview = a.openPreviewWorkspaceFile
	a.workspace.OnLinkConfig = func(sessionID, documentPath string) linkui.Config {
		return a.linkConfig(sessionID, documentPath, a.services)
	}
}

func (a *App) showLinkError(err error) {
	if err != nil {
		a.notification(toastError, err.Error())
	}
}

// transcriptScope begins the selection scope shared by every row of a
// transcript. Rows are separate list items, so one message cannot carry a
// scope of its own while its blocks are rows: the list holds one scope, and a
// selection crosses its blocks the way the reference's surface does.
func (a *App) transcriptScope(pane string, build func()) {
	root := ui.Column().Key("transcript-scope:"+pane).Style(s.Width(s.Fill), s.Grow(1)).Selectable()
	selection := linkui.BeginSelection(root)
	if a.transcriptSelections == nil {
		a.transcriptSelections = map[string]*linkui.Selection{}
	}
	a.transcriptSelections[pane] = selection
	previous := a.linkSelection
	a.linkSelection = selection
	defer func() { a.linkSelection = previous }()
	root.Children(build)
	selection.Menu(root)
}

// Keep delayed actions bound to the paragraph's source, rather than the last
// conversation built in another pane. Options own image caches and are not copied.
func (a *App) transcriptOptions(sessionID string, user bool) *markdown.Options {
	c := ui.Current()
	if sessionID == "" {
		sessionID = a.sessionID
	}
	if a.linkOptions == nil {
		a.linkOptions = map[string]*markdown.Options{}
	}
	key := fmt.Sprintf("%s:%t", sessionID, user)
	options := a.linkOptions[key]
	if options == nil {
		options = &markdown.Options{}
		a.linkOptions[key] = options
	}
	base := &a.md
	if user {
		base = &a.userMD
	}
	options.Theme, options.Extensions, options.ShareSelection = base.Theme, base.Extensions, base.ShareSelection
	options.Math, options.Code, options.CodeBlock = base.Math, base.Code, base.CodeBlock
	options.InlineMath, options.LinkIcon = base.InlineMath, base.LinkIcon
	options.Resolve, options.Preview = base.Resolve, base.Preview
	options.HTML, options.LoadImage, options.WrapCode, options.Reveal = base.HTML, base.LoadImage, base.WrapCode, base.Reveal
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	options.LinkMenu = linkui.MarkdownMenu(a.linkConfig(sessionID, "", c.Services()))
	options.OnLink = func(raw string) { a.openTranscriptLink(sessionID, raw) }
	options.Block = func(document *parser.Document, index int) bool {
		previous := a.linkSource
		a.linkSource = sessionID
		defer func() { a.linkSource = previous }()
		if a.transcriptImageBlock(sessionID, document, index) {
			return true
		}
		if user {
			return a.userMarkdownBlock(document, index)
		}
		return a.transcriptMarkdownBlock(document, index)
	}
	return options
}

func (a *App) openTranscriptLink(sessionID, raw string) {
	a.linkConfig(sessionID, "", a.services).OpenLink(raw)
}

func transcriptSessionLinkID(raw string) string {
	if !strings.HasPrefix(raw, "gcode://session/") {
		return ""
	}
	parts := contracts.ParsePrompt("[](" + raw + ")")
	if len(parts) == 1 && parts[0].Reference != nil && parts[0].Reference.Kind == "session" {
		return parts[0].Reference.ID
	}
	return ""
}

// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
func (a *App) linkConfig(sessionID, documentPath string, services ui.Services) linkui.Config {
	parse := func(raw string) (linktarget.Target, error) {
		if documentPath != "" {
			return linktarget.ParsePreview(raw, documentPath)
		}
		return linktarget.Parse(raw)
	}
	sourceRoot := func() (contracts.Session, string, error) {
		if sessionID == "" {
			for _, project := range a.state.Projects {
				if project.ID == a.projectID && project.Path != "" {
					return contracts.Session{ProjectID: project.ID, DeviceID: project.DeviceID, CWD: project.Path}, project.Path, nil
				}
			}
			return contracts.Session{}, "", fmt.Errorf("no project selected")
		}
		for _, source := range a.state.Sessions {
			if source.ID == sessionID && !source.Archived && a.workspace.LinkSourceAvailable(sessionID) {
				root, err := a.workspace.LinkRoot(sessionID)
				return source, root, err
			}
		}
		return contracts.Session{}, "", fmt.Errorf("link source conversation is unavailable")
	}
	resolveDestination := func(raw string) (linkui.Destination, error) {
		if id := transcriptSessionLinkID(raw); id != "" {
			if !a.hasSession(id) {
				return linkui.Destination{}, fmt.Errorf("linked conversation is unavailable")
			}
			return linkui.Destination{Raw: raw}, nil
		}
		target, err := parse(raw)
		if err != nil {
			return linkui.Destination{}, err
		}
		if target.Kind == linktarget.Anchor {
			return linkui.Destination{}, fmt.Errorf("this link needs a document preview")
		}
		source, root, err := sourceRoot()
		if err != nil {
			return linkui.Destination{}, err
		}
		destination := linkui.Destination{Raw: raw, Tooltip: target.URL, Kind: target.Kind}
		if target.Kind != linktarget.File {
			return destination, nil
		}
		absolute, _, _, err := linktarget.ResolveFile(target.Path, root)
		if err != nil {
			return linkui.Destination{}, err
		}
		destination.Tooltip, destination.Label = absolute, path.Base(absolute)
		if target.Line > 0 {
			destination.Tooltip += fmt.Sprintf(":%d", target.Line)
			if target.Column > 0 {
				destination.Tooltip += fmt.Sprintf(":%d", target.Column)
			}
		} else if target.Anchor != "" {
			destination.Tooltip += "#" + target.Anchor
		}
		destination.Local = a.state.Runtime == nil || !a.state.Runtime.Remote
		if source.DeviceID != "" {
			destination.Local = false
			for _, device := range a.state.Devices {
				if device.ID == source.DeviceID && device.Current {
					destination.Local = a.state.Runtime == nil || !a.state.Runtime.Remote
				}
			}
		}
		for _, project := range a.state.Projects {
			if project.ID != source.ProjectID {
				continue
			}
			destination.KnownFile, destination.Label = a.transcriptFiles(project).lookup(absolute)
		}
		return destination, nil
	}
	resolve := func(raw string) (linkui.Destination, bool) {
		destination, err := resolveDestination(raw)
		return destination, err == nil
	}
	config := linkui.Config{
		Resolve: resolve, Internal: func() bool { return !a.state.Settings.General.OpenLinksExternally }, Selection: a.linkSelection,
		Open: func(raw string) {
			if id := transcriptSessionLinkID(raw); id != "" {
				if a.hasSession(id) {
					a.navigate("chat/" + id)
				}
				return
			}
			var err error
			if documentPath == "" {
				err = a.workspace.OpenLink(sessionID, raw)
			} else {
				err = a.workspace.OpenPreviewLink(sessionID, documentPath, raw)
			}
			a.showLinkError(err)
		},
		SetInternal: func(internal bool) {
			a.state.Settings.General.OpenLinksExternally = !internal
			a.saveSettings()
		},
	}
	if documentPath == "" {
		config.OnUnresolved = func(raw string) {
			if _, err := resolveDestination(raw); err != nil {
				a.notification(toastError, fmt.Sprintf(a.t("Unable to open link. %s"), a.t(err.Error())))
			}
		}
	}
	absolutePath := func(raw string) (string, bool) {
		destination, ok := resolve(raw)
		if !ok || !destination.Local || destination.Kind != linktarget.File || a.win == nil {
			return "", false
		}
		target, err := parse(raw)
		if err != nil {
			return "", false
		}
		_, root, err := sourceRoot()
		if err != nil {
			return "", false
		}
		absolute, _, _, err := linktarget.ResolveFile(target.Path, root)
		return absolute, err == nil
	}
	config.OpenExternal = func(raw string) {
		target, err := parse(raw)
		if _, ok := resolve(raw); !ok || err != nil {
			return
		}
		if target.Kind == linktarget.Web || target.Kind == linktarget.Mail {
			services.OpenURL(target.URL)
		} else if absolute, ok := absolutePath(raw); ok {
			a.backgroundTask(func() func() {
				err := mygo.Shell.OpenPath(filepath.FromSlash(absolute))
				return func() {
					if err != nil {
						a.errorText = err.Error()
					}
				}
			})
		}
	}
	config.Reveal = func(raw string) {
		if absolute, ok := absolutePath(raw); ok {
			a.backgroundTask(func() func() {
				mygo.Shell.ShowItemInFolder(filepath.FromSlash(absolute))
				return func() {}
			})
		}
	}
	return config
}

func sameLinkPath(a, b string) bool {
	if len(a) > 1 && a[1] == ':' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func disambiguatedLinkLabel(absolute string, matches []string) string {
	parts := strings.Split(absolute, "/")
	for n := 1; n <= len(parts); n++ {
		label := strings.Join(parts[len(parts)-n:], "/")
		unique := true
		for _, other := range matches {
			otherParts := strings.Split(other, "/")
			if len(otherParts) < n || sameLinkPath(other, absolute) {
				continue
			}
			suffix := strings.Join(otherParts[len(otherParts)-n:], "/")
			same := suffix == label
			if len(absolute) > 1 && absolute[1] == ':' {
				same = strings.EqualFold(suffix, label)
			}
			if same {
				unique = false
				break
			}
		}
		if unique {
			return label
		}
	}
	return absolute
}

func (a *App) linkMarkdownBlock(document *parser.Document, index int, theme *markdown.Theme) bool {
	c := ui.Current()
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	config := a.linkConfig(a.linkSource, "", c.Services())
	return linkui.Block(document, index, config, theme)
}
