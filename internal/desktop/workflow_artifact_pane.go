package desktop

import (
	"path"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// workflowArtifactMediaType 是产物记录上的类型，去掉 MIME 参数。空值按
// octet-stream：一条没有类型的事实不能被猜成 Markdown。
func workflowArtifactMediaType(artifact contracts.WorkflowArtifact) string {
	mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(artifact.ContentType, ";", 2)[0]))
	if mediaType == "" {
		return workflow.ContentTypeBinary
	}
	return mediaType
}

// workflowArtifactTypeLabel describes the file without changing its preview type.
func workflowArtifactTypeLabel(artifact contracts.WorkflowArtifact) string {
	if workflowArtifactMediaType(artifact) == workflow.ContentTypeMarkdown {
		return "Markdown"
	}
	if ext := path.Ext(artifact.Path); ext != "" {
		return strings.ToUpper(strings.TrimPrefix(ext, ".")) + " " + tr("File")
	}
	return tr("File")
}

// workflowArtifactFileRef 是二进制产物在磁盘上的引用：发布时复制进数据目录。
func workflowArtifactFileRef(artifact contracts.WorkflowArtifact) string {
	if artifact.AssetRef == "" {
		return ""
	}
	if strings.HasPrefix(artifact.AssetRef, "file://") {
		return artifact.AssetRef
	}
	return "file://" + artifact.AssetRef
}

func (a *App) workflowArtifactView(key string) {
	c := ui.Current()
	runID, name, _ := strings.Cut(key, "/")
	run, _ := a.workflowRun(runID)
	var versions []contracts.WorkflowArtifact
	for _, artifact := range run.Artifacts {
		if artifact.Name == name {
			versions = append(versions, artifact)
		}
	}
	slices.SortStableFunc(versions, func(left, right contracts.WorkflowArtifact) int {
		return right.Version - left.Version
	})
	ui.Column().Key("workflow-artifact-pane:"+key).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
		if len(versions) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No artifacts")).Style(s.TextColor(a.palette.Muted))
			return
		}
		index := 0
		for i, artifact := range versions {
			if artifact.Version == a.workflowUI.artifactVersions[key] {
				index = i
				break
			}
		}
		artifact := versions[index]
		selectVersion := func(index int) {
			if a.workflowUI.artifactVersions == nil {
				a.workflowUI.artifactVersions = make(map[string]int)
			}
			a.workflowUI.artifactVersions[key] = versions[index].Version
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			label := ui.Text(artifact.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600))
			// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
			ui.TooltipWhenTruncated(label, label, artifact.Name)
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("alt-arrow-left", tr("Open run details")).OnClick(func() { a.openWorkflowRun(runID) })
			if artifact.Content != "" {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				services := c.Services()
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("copy", tr("Copy")).OnClick(func() { services.WriteClipboard(artifact.Content) })
			}
		})
		if len(versions) > 1 {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("alt-arrow-left", tr("Previous version")).Disabled(index+1 == len(versions)).
					OnClick(func() { selectVersion(index + 1) })
				ui.Textf("v%d", artifact.Version).Style(s.FontFeatures("tnum"))
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("alt-arrow-right", tr("Next version")).Disabled(index == 0).
					OnClick(func() { selectVersion(index - 1) })
			})
		}
		if artifact.Path != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(artifact.Path).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted)).Selectable()
		}
		ui.Divider()
		ui.ScrollView().Key("preview:"+artifact.ID).Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			a.workflowArtifactBody(artifact)
		})
	})
}

// workflowArtifactBody 按发布时记下的类型分派预览。它不再看名字后缀：
// 命名的习惯因人而异，记录上的类型是发布那一刻唯一的事实。看不懂或
// 预览不了的产物给一张文件卡，而不是假装把它当文本读。
func (a *App) workflowArtifactBody(artifact contracts.WorkflowArtifact) {
	mediaType := workflowArtifactMediaType(artifact)
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case mediaType == workflow.ContentTypeMarkdown:
		if strings.TrimSpace(artifact.Content) == "" {
			a.workflowArtifactFileCard(artifact)
			return
		}
		options := markdown.Options{Theme: a.md.Theme, Extensions: a.md.Extensions, CodeBlock: design.MarkdownCodeBlock}
		markdown.View(artifact.Content, &options).FillWidth().Selectable()
	case workflow.IsTextContentType(mediaType):
		ui.Text(artifact.Content).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall))).Selectable()

	case strings.HasPrefix(mediaType, "image/"):
		a.workflowArtifactImage(artifact)
	default:
		// 没有类型的记录不猜成 Markdown，但它已有的正文仍然可读：原样
		// 显示，而不是把内容藏进一张文件卡。
		if artifact.Content != "" {
			ui.Text(artifact.Content).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall))).Selectable()

			return
		}
		a.workflowArtifactFileCard(artifact)
	}
}

// workflowArtifactImage renders an image artifact from the bytes kept at
// publish time. It reads the same media cache as the rest of the app.
func (a *App) workflowArtifactImage(artifact contracts.WorkflowArtifact) {
	ref := workflowArtifactFileRef(artifact)
	if ref == "" {
		a.workflowArtifactFileCard(artifact)
		return
	}
	image := loadMedia(ref)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if image.svg != nil {
		ui.Image(image.svg).Fit(ui.Contain).Style(s.Width(s.Fill), s.MaxHeight(540))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if image.bitmap != nil {
		ui.Image(image.bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.MaxHeight(540))
		return
	}
	a.workflowArtifactFileCard(artifact)
}

// workflowArtifactFileCard names what the pane cannot render and offers the
// only honest next step: open the file with the app's own viewer.
func (a *App) workflowArtifactFileCard(artifact contracts.WorkflowArtifact) {
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("workflow-artifact-file:"+artifact.ID).Style(s.Width(s.Fill), s.Gap(8), s.Padding(16), s.Radius(10), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Raised)).Children(func() {
		ui.Text(artifact.Name).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600))
		mediaType := workflowArtifactMediaType(artifact)
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(mediaType).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		if artifact.Path != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(artifact.Path).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted)).Selectable()
		}
		if artifact.AssetRef == "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("This artifact has no bytes to preview.")).
				Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
			return
		}
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("document", tr("Open this file")).
			OnClick(func() { _ = a.workspace.OpenFilePreview(artifact.AssetRef, artifact.Name) })
	})
}
