package desktop

import (
	"encoding/binary"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

// The preview owns one player. Thumbnails cache the first frame and the
// original bytes without starting a decoder for the remaining frames.
type imageGIFPlayback struct {
	ref    string
	player *ui.VideoPlayer
}

func (a *App) stopImageGIF() {
	if a.imageGIF != nil && a.imageGIF.player != nil {
		a.imageGIF.player.Close()
	}
	a.imageGIF = nil
}

func (a *App) previewImageGIF(data []byte) *ui.VideoPlayer {
	if a.imageGIF != nil && a.imageGIF.ref != a.imageRef {
		a.stopImageGIF()
	}
	if len(data) == 0 || a.reduceMotion() {
		return nil
	}
	if a.imageGIF == nil && !a.imageGIFLoading && !a.closed {
		playback := &imageGIFPlayback{ref: a.imageRef}
		a.imageGIF, a.imageGIFLoading = playback, true
		a.backgroundTask(func() func() {
			player := decodePreviewGIF(data)
			return func() {
				a.imageGIFLoading = false
				if a.imageGIF == playback && a.imageOpen {
					playback.player = player
					if player != nil {
						a.refreshImageMedia()
					}
				} else if player != nil {
					player.Close()
				}
				if a.imageGIF != playback && a.imageOpen {
					a.refreshImageMedia()
				}
			}
		})
	}
	if a.imageGIF == nil {
		return nil
	}
	return a.imageGIF.player
}

func decodePreviewGIF(data []byte) *ui.VideoPlayer {
	if !canAnimateGIF(data) {
		return nil
	}
	decoder, err := ui.NewGIFDecoder(data)
	if err != nil {
		return nil
	}
	player, err := ui.NewVideoPlayer(decoder)
	if err != nil {
		return nil
	}
	return player.SetLoop(true)
}

func isGIF(data []byte) bool {
	return len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a")
}

// MyGo decodes the indexed frames in one allocation batch and buffers several
// full RGBA canvases. Check the GIF block sizes before decoding so compressed
// input cannot bypass the preview's memory budget.
func canAnimateGIF(data []byte) bool {
	const maxCanvasPixels, maxFramePixels, maxFrames = 4_000_000, 48_000_000, 1024
	if len(data) < 13 || len(data) > contracts.MaxAttachmentBytes || !isGIF(data) {
		return false
	}
	width, height := gifWord(data[6:]), gifWord(data[8:])
	if width == 0 || height == 0 || int64(width)*int64(height) > maxCanvasPixels {
		return false
	}
	frames, pixels := 0, int64(0)
	for i := 13 + gifColorTableBytes(data[10]); i < len(data); {
		kind := data[i]
		i++
		switch kind {
		case 0x3b: // trailer
			return frames > 1
		case 0x21: // extension label, then sub-blocks
			i++
		case 0x2c: // image descriptor, color table and LZW code size
			if len(data)-i < 9 {
				return false
			}
			x, y := gifWord(data[i:]), gifWord(data[i+2:])
			w, h := gifWord(data[i+4:]), gifWord(data[i+6:])
			if w == 0 || h == 0 || x+w > width || y+h > height {
				return false
			}
			frames++
			pixels += int64(w) * int64(h)
			if pixels > maxFramePixels || frames > maxFrames {
				return false
			}
			i += 10 + gifColorTableBytes(data[i+8])
		default:
			return false
		}
		var ok bool
		i, ok = skipGIFSubBlocks(data, i)
		if !ok {
			return false
		}
	}
	return false
}

func gifWord(data []byte) int { return int(binary.LittleEndian.Uint16(data)) }

func gifColorTableBytes(flags byte) int {
	if flags&0x80 == 0 {
		return 0
	}
	return 6 << (flags & 7)
}

func skipGIFSubBlocks(data []byte, start int) (int, bool) {
	for i := start; i < len(data); {
		size := int(data[i])
		i++
		if size == 0 {
			return i, true
		}
		i += size
	}
	return 0, false
}
