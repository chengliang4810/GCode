package desktop

import (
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
//
// mediaHolders names the leaves that still show each cached image
// (docs/workspace-split.md section 9). Closing one leaf releases only what no
// other leaf still shows, and eviction never takes an image a leaf is using:
// two leaves on one screenshot must not make the other lose its picture.
var mediaKeys []string
var mediaCache = map[string]media{}
var mediaHolders = map[string]map[string]bool{}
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
		victim := -1
		for i, key := range mediaKeys {
			if !mediaCacheHeldLocked(key) {
				victim = i
				break
			}
		}
		if victim < 0 {
			// Every cached image is still on a leaf: letting one go would
			// blank a picture the user is looking at, so the cache runs
			// over its limit until a leaf releases its own.
			break
		}
		bytes -= mediaBytes(mediaCache[mediaKeys[victim]])
		delete(mediaCache, mediaKeys[victim])
		mediaKeys = append(mediaKeys[:victim], mediaKeys[victim+1:]...)
	}
}

// mediaCacheHeldLocked reports whether a leaf still shows the image at ref.
func mediaCacheHeldLocked(ref string) bool { return len(mediaHolders[ref]) > 0 }

// retainMedia records exactly the images holder shows now. A leaf registers
// the images of the conversation it shows every time the shell is made again;
// images it held before and no longer shows are released, and dropped from
// the cache when no other leaf still shows them. Without that, switching
// conversations in one leaf would keep every earlier picture on screen size
// and pinned against eviction.
func retainMedia(holder string, refs []string) {
	if holder == "" {
		return
	}
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	wanted := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if ref != "" {
			wanted[ref] = true
		}
	}
	for ref, holders := range mediaHolders {
		if holders[holder] && !wanted[ref] {
			dropMediaHolderLocked(holder, ref)
		}
	}
	for ref := range wanted {
		holders := mediaHolders[ref]
		if holders == nil {
			holders = map[string]bool{}
			mediaHolders[ref] = holders
		}
		holders[holder] = true
	}
}

// dropMediaHolderLocked releases one leaf's claim on ref, and drops the
// cached decoded image and its entries once no leaf still shows it.
func dropMediaHolderLocked(holder, ref string) {
	holders := mediaHolders[ref]
	if !holders[holder] {
		return
	}
	delete(holders, holder)
	if len(holders) > 0 {
		return
	}
	delete(mediaHolders, ref)
	if _, cached := mediaCache[ref]; !cached {
		return
	}
	delete(mediaCache, ref)
	for i, key := range mediaKeys {
		if key == ref {
			mediaKeys = append(mediaKeys[:i], mediaKeys[i+1:]...)
			break
		}
	}
}

// releaseMedia drops every image holder kept. Only images no other leaf still
// shows leave the cache: the release of one leaf must not blank another's.
func releaseMedia(holder string) {
	if holder == "" {
		return
	}
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	for ref, holders := range mediaHolders {
		if holders[holder] {
			dropMediaHolderLocked(holder, ref)
		}
	}
}

// mediaRetainedBy reports whether any leaf still shows the image at ref.
func mediaRetainedBy(ref string) bool {
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	return len(mediaHolders[ref]) > 0
}

// resetMediaCache clears the decoded images between tests.
func resetMediaCache() {
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	mediaCache = map[string]media{}
	mediaKeys = nil
}

// resetMediaHoldings clears the leaf registrations between tests.
func resetMediaHoldings() {
	mediaCacheMu.Lock()
	defer mediaCacheMu.Unlock()
	mediaHolders = map[string]map[string]bool{}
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
		return ui.Image(func() ui.ImageSource { return source }).Fit(ui.Contain).Style(s.Width(width), s.Height(height))
	}
	return ui.Text(tr("Preview unavailable")).Style(s.TextColor(s.Palette.TextMuted))
}

// A picture in a message stays a small preview: it keeps its aspect ratio
// inside these bounds and opens full size in the viewer. Both sides are set
// as the element's size: an image's natural size fills whichever side the
// style leaves out, which made a tall screenshot take over the bubble.
const (
	imagePreviewMaxWidth  = 240
	imagePreviewMaxHeight = 180
)

func imagePreviewSize(w, h float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		// An attachment that recorded no size still gets the bounds, not its
		// picture's pixels: the media itself can be larger than any bubble.
		return imagePreviewMaxWidth, imagePreviewMaxHeight
	}
	scale := min(float32(1), min(imagePreviewMaxWidth/w, imagePreviewMaxHeight/h))
	return max(1, w*scale), max(1, h*scale)
}

func imageThumbnail(image media, w, h float32, label string, open func()) {
	pw, ph := imagePreviewSize(w, h)
	if source := image.source(); source != nil {
		ui.Image(func() ui.ImageSource { return source }).Fit(ui.Contain).Style(
			s.Width(pw), s.Height(ph), s.MaxWidth(s.Percent(100)),
			s.Radius(10), s.Cursor(s.CursorPointer),
		).Focusable().FocusRing(true).Role(ui.RoleButton).Label(label).OnClick(open)
	} else {
		textButton(tr("Preview unavailable")).Label(label).OnClick(open)
	}
}

func (a *App) openImage(ref string) {
	a.stopImageGIF()
	a.imageRef, a.imageZoom, a.imageOpen = ref, 1, true
	a.imageVisibility().Set(true)
	a.imageScale.Set(1)
	a.refreshImageMedia()
}

func (a *App) closeImage() {
	a.stopImageGIF()
	a.imageOpen = false
	a.imageVisibility().Set(false)
}

// mediaUpdates tells the previews on screen that a picture they asked for has
// landed: the composer chip and the message bubble read it, so an image
// attachment turns from a placeholder into its thumbnail in place.
func (a *App) mediaUpdates() *ui.Signal[uint64] {
	if a.mediaRev == nil {
		a.mediaRev = ui.NewSignal(uint64(0))
	}
	return a.mediaRev
}

func (a *App) publishMediaUpdate() {
	if a.mediaRev != nil {
		a.mediaRev.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// attachmentMediaFor is the picture of ref as it is known now, and whether a
// first load still runs. It starts the load when none is cached, and the view
// reading it through mediaUpdates draws the preview once it lands.
func (a *App) attachmentMediaFor(ref string) (image media, loading bool) {
	if ref == "" {
		return media{}, false
	}
	if image = a.attachmentMedia(ref); image.source() != nil {
		return image, false
	}
	return media{}, a.mediaLoading[ref]
}

// imagePreviewPlaceholder holds the room of the preview while it loads, so
// the words under it do not move when the picture appears.
func (a *App) imagePreviewPlaceholder(w, h float32, label string, open func()) {
	pw, ph := imagePreviewSize(w, h)
	ui.ButtonBase().Label(label).Style(
		s.Width(pw), s.Height(ph), s.MaxWidth(s.Percent(100)),
		s.Radius(10), s.Background(a.activityInk(.05)), s.Cursor(s.CursorPointer),
	).OnClick(open).Children(func() {
		ui.Spinner().Style(s.Width(14), s.Height(14))
	})
}

func (a *App) imageAttachment(item contracts.Attachment) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Dynamic(func() {
			a.mediaUpdates().Get()
			image, loading := a.attachmentMediaFor(item.AssetRef)
			w, h := image.size()
			if w <= 0 || h <= 0 {
				w, h = float32(item.Width), float32(item.Height)
			}
			label := tr("Open ") + item.Name
			open := func() { a.openImage(item.AssetRef) }
			switch {
			case image.source() != nil:
				imageThumbnail(image, w, h, label, open)
			case loading:
				a.imagePreviewPlaceholder(w, h, label, open)
			default:
				textButton(tr("Preview unavailable")).Label(label).OnClick(open)
			}
		})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(item.Name).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	})
}
func (a *App) imageVisibility() *ui.Signal[bool] {
	if a.imageVisible == nil {
		a.imageVisible = ui.NewSignal(a.imageOpen)
		a.imageScale = ui.NewSignal(a.imageZoom)
	}
	return a.imageVisible
}

func (a *App) imageDialog() {
	viewport := ui.Current().Size()
	visible := a.imageVisibility()
	if a.imageMediaRevision == nil {
		a.imageMediaRevision = ui.NewSignal(uint64(0))
	}
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open {
			a.closeImage()
		}
	})
	zoom := func(scale float32) {
		a.imageZoom = max(.25, min(4, scale))
		a.imageScale.Set(a.imageZoom)
	}
	ui.DialogBase(visible, func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, .8)))
		panel.OnShortcut(0, ui.KeyEscape, a.closeImage).Label(tr("Image preview")).Style(
			s.Width(func() float32 { return max(1, viewport.Get().Width-100) }),
			s.Height(func() float32 { return max(1, viewport.Get().Height-100) }),
			s.Padding(12), s.Radius(12), s.Background(a.palette.Background))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Spacer()
				iconButton("minus", tr("Zoom out")).OnClick(func() { zoom(a.imageScale.Peek() - .25) })
				textButton(tr("Reset zoom")).OnClick(func() { zoom(1) })
				iconButton("plus", tr("Zoom in")).OnClick(func() { zoom(a.imageScale.Peek() + .25) })
				iconButton("close", tr("Close image")).OnClick(a.closeImage)
			})
			ui.ScrollView().Style(s.Grow(1), s.Overflow(s.ScrollBoth)).Children(func() {
				ui.Dynamic(func() {
					a.imageMediaRevision.Get()
					image := a.attachmentMedia(a.imageRef)
					width := func() float32 { return max(1, viewport.Get().Width-160) * a.imageScale.Get() }
					height := func() float32 { return max(1, viewport.Get().Height-190) * a.imageScale.Get() }
					if player := a.previewImageGIF(image.gif); player != nil {
						ui.Video(player).Fit(ui.Contain).Style(s.Width(width), s.Height(height)).Label(tr("Image preview"))
					} else if source := image.source(); source != nil {
						ui.Image(func() ui.ImageSource { return source }).Fit(ui.Contain).Style(s.Width(width), s.Height(height))
					} else {
						ui.Text(tr("Preview unavailable")).Style(s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		})
	})
}

func (a *App) refreshImageMedia() {
	if revision := a.imageMediaRevision; revision != nil {
		revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}
