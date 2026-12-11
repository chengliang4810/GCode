package desktop

import (
	"os"
	"strings"
	"sync"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/providerlogo"
	s "github.com/egoist/mygo/style"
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

func drawMedia(image media, width, height float32) ui.Element {
	if source := image.source(); source != nil {
		return ui.Image(source).Fit(ui.Contain).Style(s.Width(width), s.Height(height))
	}
	return ui.Text(tr("Preview unavailable")).Style(s.TextColor(s.Palette.TextMuted))
}

func imageThumbnail(image media, w, h float32, label string, open func()) {
	if w <= 0 || h <= 0 {
		w, h = 240, 180
	}
	scale := min(float32(1), min(360/w, 260/h))
	if source := image.source(); source != nil {
		// TODO(mygo 1.0): .Width(w * scale) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Image(source).Fit(ui.Contain).Style(s.Width(w*scale), s.MaxWidth(s.Percent(100)), s.AspectRatio(w/h), s.Radius(10), s.Cursor(s.CursorPointer)).Focusable().FocusRing(true).Role(ui.RoleButton).Label(label).OnClick(open)
	} else {
		textButton(tr("Preview unavailable")).Label(label).OnClick(open)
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

func (a *App) imageAttachment(item contracts.Attachment) {
	image := a.attachmentMedia(item.AssetRef)
	ui.Column().Style(s.Gap(6)).Children(func() {
		imageThumbnail(image, float32(item.Width), float32(item.Height), tr("Open ")+item.Name, func() {
			a.openImage(item.AssetRef)
		})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(item.Name).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	})
}
func (a *App) imageDialog() {
	c := ui.Current()
	if !a.imageOpen {
		a.stopImageGIF()
	}
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.imageOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.imageOpen, func(back, panel ui.Element) {
		panel.OnShortcut(0, ui.KeyEscape, a.closeImage)
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(s.RGBA(0, 0, 0, .8))
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(max(320, width-100)).Height(max(280, height-100)).Padding(12).Radius(12).Background(a.palette.Background)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Spacer()
				iconButton("minus", tr("Zoom out")).OnClick(func() { a.imageZoom = max(.25, a.imageZoom-.25) })
				textButton(tr("Reset zoom")).OnClick(func() { a.imageZoom = 1 })
				iconButton("plus", tr("Zoom in")).OnClick(func() { a.imageZoom = min(4, a.imageZoom+.25) })
				iconButton("close", tr("Close image")).OnClick(a.closeImage)
			})
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				image := a.attachmentMedia(a.imageRef)
				w, h := (width-160)*a.imageZoom, (height-190)*a.imageZoom
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if player := a.previewImageGIF(image.gif); player != nil {
					// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Video(player).Fit(ui.Contain).Style(s.Width(w), s.Height(h)).Label(tr("Image preview"))
				} else {
					drawMedia(image, w, h)
				}
			})
		})
	})
}
