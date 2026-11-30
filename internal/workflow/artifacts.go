package workflow

import (
	"path"
	"strings"

	"gcode/internal/contracts"
)

// 产物的类型常量。内容产物恒为 Markdown：它的正文就是实例写的 Markdown。
// 表外的文件类型一律 application/octet-stream，界面给下载卡而不是硬渲染。
const (
	ContentTypeMarkdown = "text/markdown"
	ContentTypeJSON     = "application/json"
	ContentTypeBinary   = "application/octet-stream"
)

// 产物的字节上限。拒绝而不是截断：一份被悄悄截断的报告看起来像正常交付物。
const (
	MaxTextArtifactBytes = 256 << 10
	MaxFileArtifactBytes = 20 << 20
)

// ExtensionContentTypes 是文件产物扩展名到 MIME 的唯一一张表。它只服务
// 产物的发布，不做内容嗅探：两个判据迟早会给出两个答案，而这里必须只有
// 一个。表的大小由界面真正能分派的类型决定，不是 MIME 大全。
var ExtensionContentTypes = map[string]string{
	"csv":      "text/csv",
	"docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"gif":      "image/gif",
	"htm":      "text/html",
	"html":     "text/html",
	"jpeg":     "image/jpeg",
	"jpg":      "image/jpeg",
	"json":     ContentTypeJSON,
	"markdown": ContentTypeMarkdown,
	"md":       ContentTypeMarkdown,
	"pdf":      "application/pdf",
	"png":      "image/png",
	"pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"svg":      "image/svg+xml",
	"txt":      "text/plain",
	"webp":     "image/webp",
	"xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

// ExtensionOf 取文件名的扩展名（小写，不含点）。只认 [a-z0-9]+：
// archive.tar.gz 取 gz，Makefile 与 .gitignore 一律没有扩展名。
func ExtensionOf(name string) string {
	base := path.Base(name)
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot == len(base)-1 {
		return ""
	}
	extension := strings.ToLower(base[dot+1:])
	for _, r := range extension {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return extension
}

// ContentTypeForExtension 按扩展名给类型。表外的返回 octet-stream：界面
// 据此给下载卡，而不是假装读得懂。
func ContentTypeForExtension(extension string) string {
	if mediaType, ok := ExtensionContentTypes[strings.ToLower(extension)]; ok {
		return mediaType
	}
	return ContentTypeBinary
}

// ContentTypeForPath 按文件路径给类型。
func ContentTypeForPath(name string) string {
	return ContentTypeForExtension(ExtensionOf(name))
}

// IsTextContentType 报告一类类型能不能当文本读。文本产物读成字符串再
// 渲染；二进制产物必须保留字节。
func IsTextContentType(mediaType string) bool {
	if mediaType == ContentTypeJSON {
		return true
	}
	return strings.HasPrefix(mediaType, "text/")
}

// The bounded artifact projections. A run card shows at most three links plus
// a static count; a completion card shows at most six index rows, which
// becomes five rows plus a count when it would overflow.
const (
	CardArtifactLimit      = 3
	CompletionIndexLimit   = 6
	CompletionOverflowRows = 5
)

// ArtifactSlice is the bounded projection of a run's artifacts.
type ArtifactSlice struct {
	Shown    []contracts.WorkflowArtifact
	Overflow int
}

// RunArtifacts returns every latest delivery in publication order.
func RunArtifacts(artifacts []contracts.WorkflowArtifact) []contracts.WorkflowArtifact {
	return orderArtifacts(artifacts)
}

// CardArtifacts projects a run's artifacts for a card: ordered, latest version
// only, at most CardArtifactLimit.
func CardArtifacts(artifacts []contracts.WorkflowArtifact) ArtifactSlice {
	return boundArtifacts(orderArtifacts(artifacts), CardArtifactLimit)
}

// CompletionArtifacts projects already ordered artifacts for a completion card.
func CompletionArtifacts(artifacts []contracts.WorkflowArtifact) ArtifactSlice {
	ordered := orderArtifacts(artifacts)
	if len(ordered) <= CompletionIndexLimit {
		return ArtifactSlice{Shown: ordered}
	}
	return boundArtifacts(ordered, CompletionOverflowRows)
}

// PrimaryArtifact picks the artifact a preview shows. An explicit primary wins;
// a single delivery is the primary on its own.
func PrimaryArtifact(artifacts []contracts.WorkflowArtifact) (contracts.WorkflowArtifact, bool) {
	ordered := orderArtifacts(artifacts)
	for _, artifact := range ordered {
		if artifact.Primary {
			return artifact, true
		}
	}
	if len(ordered) == 1 {
		return ordered[0], true
	}
	return contracts.WorkflowArtifact{}, false
}

func boundArtifacts(ordered []contracts.WorkflowArtifact, limit int) ArtifactSlice {
	if len(ordered) <= limit {
		return ArtifactSlice{Shown: ordered}
	}
	return ArtifactSlice{Shown: ordered[:limit], Overflow: len(ordered) - limit}
}

// orderArtifacts keeps publication order stable and leaves only the latest
// version of each name.
func orderArtifacts(artifacts []contracts.WorkflowArtifact) []contracts.WorkflowArtifact {
	if len(artifacts) == 0 {
		return nil
	}
	ordered := make([]contracts.WorkflowArtifact, 0, len(artifacts))
	seen := make(map[string]int, len(artifacts))
	for _, artifact := range artifacts {
		if index, ok := seen[artifact.Name]; ok {
			if artifact.Version >= ordered[index].Version {
				ordered[index] = artifact
			}
			continue
		}
		seen[artifact.Name] = len(ordered)
		ordered = append(ordered, artifact)
	}
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0; j-- {
			left, right := ordered[j-1].Order, ordered[j].Order
			if left <= right {
				break
			}
			ordered[j-1], ordered[j] = ordered[j], ordered[j-1]
		}
	}
	return ordered
}
