package desktop

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workflow"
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
func workflowArtifactTypeLabel(c *ui.Context, artifact contracts.WorkflowArtifact) string {
	if workflowArtifactMediaType(artifact) == workflow.ContentTypeMarkdown {
		return "Markdown"
	}
	if ext := path.Ext(artifact.Path); ext != "" {
		return strings.ToUpper(strings.TrimPrefix(ext, ".")) + " " + tr(c, "File")
	}
	return tr(c, "File")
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

func (a *App) workflowArtifactView(c *ui.Context, key string) {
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
	ui.Column(c.Key("workflow-artifact-pane:" + key)).Fill().Padding(16).Gap(10).Children(func() {
		if len(versions) == 0 {
			ui.Text(c, tr(c, "No artifacts")).TextColor(a.palette.Muted)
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
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			label := ui.Text(c, artifact.Name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontWeight(600)
			ui.TooltipWhenTruncated(label, label, artifact.Name)
			iconButton(c.Key("run:"+key), "alt-arrow-left", tr(c, "Open run details")).OnClick(func() { a.openWorkflowRun(runID) })
			if artifact.Content != "" {
				services := c.Services()
				iconButton(c.Key("copy:"+key), "copy", tr(c, "Copy")).OnClick(func() { services.WriteClipboard(artifact.Content) })
			}
		})
		if len(versions) > 1 {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				iconButton(c.Key("older:"+key), "alt-arrow-left", tr(c, "Previous version")).Disabled(index+1 == len(versions)).
					OnClick(func() { selectVersion(index + 1) })
				ui.Text(c, fmt.Sprintf("v%d", artifact.Version)).FontFeatures("tnum")
				iconButton(c.Key("newer:"+key), "alt-arrow-right", tr(c, "Next version")).Disabled(index == 0).
					OnClick(func() { selectVersion(index - 1) })
			})
		}
		if artifact.Path != "" {
			ui.Text(c, artifact.Path).FillWidth().Wrap().Selectable().TextColor(a.palette.Muted)
		}
		ui.Divider(c)
		ui.Scroll(c.Key("preview:" + artifact.ID)).FillWidth().Grow(1).Children(func() {
			a.workflowArtifactBody(c, artifact)
		})
	})
}

// workflowArtifactBody 按发布时记下的类型分派预览。它不再看名字后缀：
// 命名的习惯因人而异，记录上的类型是发布那一刻唯一的事实。看不懂或
// 预览不了的产物给一张文件卡，而不是假装把它当文本读。
func (a *App) workflowArtifactBody(c *ui.Context, artifact contracts.WorkflowArtifact) {
	mediaType := workflowArtifactMediaType(artifact)
	switch {
	case mediaType == workflow.ContentTypeMarkdown:
		if strings.TrimSpace(artifact.Content) == "" {
			a.workflowArtifactFileCard(c, artifact)
			return
		}
		options := markdown.Options{Theme: a.md.Theme, Extensions: a.md.Extensions, CodeBlock: design.MarkdownCodeBlock}
		markdown.View(c, artifact.Content, &options).FillWidth().Selectable()
	case workflow.IsTextContentType(mediaType):
		ui.Text(c, artifact.Content).FillWidth().Wrap().Selectable().
			FontSize(design.TextSize(c, design.TextSmall))
	case strings.HasPrefix(mediaType, "image/"):
		a.workflowArtifactImage(c, artifact)
	default:
		// 没有类型的记录不猜成 Markdown，但它已有的正文仍然可读：原样
		// 显示，而不是把内容藏进一张文件卡。
		if artifact.Content != "" {
			ui.Text(c, artifact.Content).FillWidth().Wrap().Selectable().
				FontSize(design.TextSize(c, design.TextSmall))
			return
		}
		a.workflowArtifactFileCard(c, artifact)
	}
}

// workflowArtifactImage renders an image artifact from the bytes kept at
// publish time. It reads the same media cache as the rest of the app.
func (a *App) workflowArtifactImage(c *ui.Context, artifact contracts.WorkflowArtifact) {
	ref := workflowArtifactFileRef(artifact)
	if ref == "" {
		a.workflowArtifactFileCard(c, artifact)
		return
	}
	image := loadMedia(ref)
	if image.svg != nil {
		ui.Image(c, image.svg).FillWidth().MaxHeight(540).Fit(ui.Contain)
		return
	}
	if image.bitmap != nil {
		ui.Image(c, image.bitmap).FillWidth().MaxHeight(540).Fit(ui.Contain)
		return
	}
	a.workflowArtifactFileCard(c, artifact)
}

// workflowArtifactFileCard names what the pane cannot render and offers the
// only honest next step: open the file with the app's own viewer.
func (a *App) workflowArtifactFileCard(c *ui.Context, artifact contracts.WorkflowArtifact) {
	ui.Column(c.Key("workflow-artifact-file:"+artifact.ID)).FillWidth().Gap(8).
		Padding(16).Radius(10).Border(1, a.palette.Border).Background(a.palette.Raised).Children(func() {
		ui.Text(c, artifact.Name).FillWidth().SingleLine().Ellipsis("…").FontWeight(600)
		mediaType := workflowArtifactMediaType(artifact)
		ui.Text(c, mediaType).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
		if artifact.Path != "" {
			ui.Text(c, artifact.Path).FillWidth().Wrap().Selectable().TextColor(a.palette.Muted)
		}
		if artifact.AssetRef == "" {
			ui.Text(c, tr(c, "This artifact has no bytes to preview.")).
				FillWidth().Wrap().TextColor(a.palette.Muted)
			return
		}
		iconButton(c.Key("workflow-artifact-open:"+artifact.ID), "document", tr(c, "Open this file")).
			OnClick(func() { _ = a.workspace.OpenFilePreview(artifact.AssetRef, artifact.Name) })
	})
}
