package desktop

import (
	"os"
	"strings"
	"sync"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/providerlogo"
	"github.com/egoist/mygo/ui"
)

type media struct {
	bitmap *ui.Bitmap
	svg    *ui.SVG
	bytes  int
	gif    []byte
}

// mediaCache keeps recently shown attachment images decodable once. Entries
// hold full decoded bitmaps, so the cache is bounded: the oldest image falls
// out past mediaCacheLimit and decodes again when it is shown later.
var mediaKeys []string
var mediaCache = map[string]media{}
var mediaCacheMu sync.Mutex

const mediaCacheLimit = 128
const mediaCacheBytes = 64 << 20

func loadMedia(ref string) media {
	mediaCacheMu.Lock()
	if hit, ok := mediaCache[ref]; ok {
		for i, key := range mediaKeys {
			if key == ref {
				mediaKeys = append(mediaKeys[:i], mediaKeys[i+1:]...)
				break
			}
		}
		mediaKeys = append(mediaKeys, ref)
		mediaCacheMu.Unlock()
		return hit
	}
	mediaCacheMu.Unlock()
	var data []byte
	var err error
	svg := strings.HasSuffix(strings.ToLower(ref), ".svg")
	switch {
	case strings.HasPrefix(ref, "data:image/"):
		data, svg, err = providerlogo.ImageData(ref)
	case strings.HasPrefix(ref, "file://"):
		// 工作流产物把字节复制进数据目录后留下绝对路径：这里按路径读，
		// 与内嵌资源走同一个缓存。
		data, err = os.ReadFile(strings.TrimPrefix(ref, "file://"))
	default:
		data, err = assets.Read(strings.TrimPrefix(ref, "asset://"))
	}
	if err != nil {
		return media{}
	}
	result := decodeMedia(data, svg)
	storeMedia(ref, result)
	return result
}

func decodeMedia(data []byte, svg bool) media {
	result := media{bytes: len(data)}
	if svg {
		result.svg, _ = ui.ParseSVG(data)
	} else {
		result.bitmap, _ = ui.DecodeBitmap(data)
		if result.bitmap != nil && isGIF(data) {
			result.gif = data
		}
	}
	return result
}

// hasMedia reports whether a decoded image for ref is cached, for preload
// loops that would otherwise decode it again.
func hasMedia(ref string) bool {
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	_, ok := mediaCache[ref]
	return ok
}

// storeMedia caches a decoded image, evicting the least recently shown one
// past the limit.
func storeMedia(ref string, result media) {
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	for i, key := range mediaKeys {
		if key == ref {
			mediaKeys = append(mediaKeys[:i], mediaKeys[i+1:]...)
			break
		}
	}
	mediaKeys = append(mediaKeys, ref)
	mediaCache[ref] = result
	bytes := 0
	for _, value := range mediaCache {
		bytes += mediaBytes(value)
	}
	for len(mediaKeys) > 1 && (len(mediaKeys) > mediaCacheLimit || bytes > mediaCacheBytes) {
		bytes -= mediaBytes(mediaCache[mediaKeys[0]])
		delete(mediaCache, mediaKeys[0])
		mediaKeys = mediaKeys[1:]
	}
}

func mediaBytes(value media) int {
	if value.bitmap != nil {
		w, h := value.bitmap.Size()
		return w*h*4 + value.bytes
	}
	return value.bytes
}

// Managed resources are requested through a guarded controller queue on cache
// misses. Scrolling back to an evicted image can therefore load it again.
func (a *App) attachmentMedia(ref string) media {
	if hasMedia(ref) || strings.HasPrefix(ref, "asset://") || strings.HasPrefix(ref, "data:") {
		return loadMedia(ref)
	}
	a.requestMedia(ref, true)
	if hasMedia(ref) {
		return loadMedia(ref)
	}
	return media{}
}
func (image media) source() ui.ImageSource {
	if image.svg != nil {
		return image.svg
	}
	if image.bitmap != nil {
		return image.bitmap
	}
	return nil
}

func (image media) size() (float32, float32) {
	if image.svg != nil {
		return image.svg.Size()
	}
	if image.bitmap != nil {
		w, h := image.bitmap.Size()
		return float32(w), float32(h)
	}
	return 0, 0
}

func drawMedia(c *ui.Context, image media, width, height float32) ui.Element {
	if source := image.source(); source != nil {
		return ui.Image(c, source).Size(width, height).Fit(ui.Contain)
	}
	return ui.Text(c, tr(c, "Preview unavailable")).TextColor(c.Theme().TextMuted)
}

func imageThumbnail(c *ui.Context, image media, w, h float32, label string, open func()) {
	if w <= 0 || h <= 0 {
		w, h = 240, 180
	}
	scale := min(float32(1), min(360/w, 260/h))
	if source := image.source(); source != nil {
		ui.Image(c, source).Width(w * scale).MaxWidthPercent(100).AspectRatio(w / h).Fit(ui.Contain).
			Radius(10).Cursor(ui.CursorPointer).Focusable().FocusRing(true).Role(ui.RoleButton).Label(label).OnClick(open)
	} else {
		textButton(c, tr(c, "Preview unavailable")).Label(label).OnClick(open)
	}
}

func (a *App) openImage(ref string) {
	a.stopImageGIF()
	a.imageRef, a.imageZoom, a.imageOpen = ref, 1, true
}

func (a *App) closeImage() {
	a.stopImageGIF()
	a.imageOpen = false
}

func (a *App) imageAttachment(c *ui.Context, item contracts.Attachment) {
	image := a.attachmentMedia(item.AssetRef)
	ui.Column(c).Gap(6).Children(func() {
		imageThumbnail(c, image, float32(item.Width), float32(item.Height), tr(c, "Open ")+item.Name, func() {
			a.openImage(item.AssetRef)
		})
		ui.Text(c, item.Name).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
	})
}
func (a *App) imageDialog(c *ui.Context) {
	if !a.imageOpen {
		a.stopImageGIF()
	}
	ui.DialogBase(c, &a.imageOpen, func(back, panel ui.Element) {
		panel.OnShortcut(0, ui.KeyEscape, a.closeImage)
		width, height := c.Size()
		back.Background(ui.RGBA(0, 0, 0, .8))
		panel.Width(max(320, width-100)).Height(max(280, height-100)).Padding(12).Radius(12).Background(a.palette.Background)
		ui.Column(c).Fill().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				iconButton(c, "minus", tr(c, "Zoom out")).OnClick(func() { a.imageZoom = max(.25, a.imageZoom-.25) })
				textButton(c, tr(c, "Reset zoom")).OnClick(func() { a.imageZoom = 1 })
				iconButton(c, "plus", tr(c, "Zoom in")).OnClick(func() { a.imageZoom = min(4, a.imageZoom+.25) })
				iconButton(c, "close", tr(c, "Close image")).OnClick(a.closeImage)
			})
			ui.Scroll(c).Grow(1).Children(func() {
				image := a.attachmentMedia(a.imageRef)
				w, h := (width-160)*a.imageZoom, (height-190)*a.imageZoom
				if player := a.previewImageGIF(c, image.gif); player != nil {
					ui.Video(c, player).Size(w, h).Fit(ui.Contain).Label(tr(c, "Image preview"))
				} else {
					drawMedia(c, image, w, h)
				}
			})
		})
	})
}
