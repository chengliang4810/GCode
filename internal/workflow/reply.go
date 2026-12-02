package workflow

import (
	"path"
	"strings"

	"gcode/internal/contracts"
)

// 实例用标记与宿主沟通。标记只存在于实例回复，不进入投影文本。
const (
	QuestionMarker = "<<workflow:question>>"
	HoleMarker     = "<<workflow:hole>>"
	ArtifactMarker = "<<workflow:artifact>>"
	// ArtifactFileMarker 发布工作区里的一个真实文件。内容产物的标记不带
	// 种类，是因为实例回复的正文天然是 Markdown：那里不需要猜。
	ArtifactFileMarker    = "<<workflow:artifact:file>>"
	PrimaryArtifactMarker = "<<workflow:artifact:primary>>"
)

// ArtifactDraft 是实例发布的一个交付物草稿。内容产物用 Name 与 Content；
// 文件产物用 Name、Path，字节由宿主读取。
type ArtifactDraft struct {
	Kind    string
	Name    string
	Content string
	Path    string
	Primary bool
}

// ActorReply 是一次实例回复被解析后的结构。
type ActorReply struct {
	Text      string
	Question  string
	Hole      string
	Artifacts []ArtifactDraft
}

// ParseActorReply 拆出升级问题、留白和产物。产物不等于最终回复本身：
// 只有显式标记的内容才是交付物。文件产物先解析：它的标记比内容产物的
// 标记长，先取长的那一个，内容产物就不会把它截成半段。
func ParseActorReply(text string) ActorReply {
	reply := ActorReply{}
	for {
		value, rest, found := takeMarked(text, ArtifactFileMarker)
		if !found {
			break
		}
		text = rest
		given, name, _ := strings.Cut(strings.TrimSpace(value), "|")
		given, name = strings.TrimSpace(given), strings.TrimSpace(name)
		if given == "" {
			continue
		}
		if name == "" {
			name = path.Base(given)
		}
		reply.Artifacts = append(reply.Artifacts, ArtifactDraft{
			Kind: contracts.WorkflowArtifactFile, Name: name, Path: given,
		})
	}
	for {
		value, rest, found := takeMarked(text, ArtifactMarker)
		if !found {
			break
		}
		text = rest
		name, content, _ := strings.Cut(strings.TrimSpace(value), "|")
		if title, body, multiline := strings.Cut(strings.TrimSpace(value), "\n"); multiline && !strings.Contains(title, "|") {
			name, content = title, body
		}
		name, content = strings.TrimSpace(name), strings.TrimSpace(content)
		if content == "" {
			continue
		}
		if name == "" {
			name = content
		}
		reply.Artifacts = append(reply.Artifacts, ArtifactDraft{
			Kind: contracts.WorkflowArtifactText, Name: name, Content: content,
		})
	}
	if value, rest, found := takeMarked(text, QuestionMarker); found {
		reply.Question, text = strings.TrimSpace(value), rest
	}
	if value, rest, found := takeMarked(text, HoleMarker); found {
		reply.Hole, text = strings.TrimSpace(value), rest
	}
	var primary string
	for {
		name, rest, found := takeMarked(text, PrimaryArtifactMarker)
		if !found {
			break
		}
		if primary == "" {
			primary = strings.TrimSpace(name)
		}
		text = rest
	}
	for i := range reply.Artifacts {
		reply.Artifacts[i].Primary = primary != "" && reply.Artifacts[i].Name == primary
	}
	reply.Text = strings.TrimSpace(text)
	return reply
}

// takeMarked 取出一段由同一标记包裹的内容。
func takeMarked(text, marker string) (value, rest string, found bool) {
	start := strings.Index(text, marker)
	if start < 0 {
		return "", text, false
	}
	end := strings.Index(text[start+len(marker):], marker)
	if end < 0 {
		return "", text, false
	}
	value = text[start+len(marker) : start+len(marker)+end]
	before, after := text[:start], text[start+len(marker)+end+len(marker):]
	return value, strings.TrimSpace(before + "\n" + after), true
}
