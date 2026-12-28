package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"

	"gcode/internal/browser"

	"golang.org/x/image/draw"
)

const (
	browserFrameHeader  = "GCode-Browser-Frame"
	browserFrameMaxSide = 1600
)

func validBrowserFrameTag(tag string) bool {
	if len(tag) != 2*sha256.Size {
		return false
	}
	_, err := hex.DecodeString(tag)
	return err == nil
}

func encodeBrowserFrame(ctx context.Context, data []byte, previous string) (browser.Frame, error) {
	if err := ctx.Err(); err != nil {
		return browser.Frame{}, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > 64<<20 || cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 16<<20 {
		return browser.Frame{}, errors.New("invalid browser frame")
	}
	sum := sha256.Sum256(data)
	tag := hex.EncodeToString(sum[:])
	if err := ctx.Err(); err != nil {
		return browser.Frame{}, err
	}
	if strings.EqualFold(tag, previous) {
		return browser.Frame{Tag: tag}, nil
	}
	frame, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return browser.Frame{}, err
	}
	if err := ctx.Err(); err != nil {
		return browser.Frame{}, err
	}
	if size := max(cfg.Width, cfg.Height); size > browserFrameMaxSide {
		scaled := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*browserFrameMaxSide/size), max(1, cfg.Height*browserFrameMaxSide/size)))
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), frame, frame.Bounds(), draw.Src, nil)
		frame = scaled
	}
	if err := ctx.Err(); err != nil {
		return browser.Frame{}, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, frame, &jpeg.Options{Quality: 78}); err != nil {
		return browser.Frame{}, err
	}
	return browser.Frame{Tag: tag, Data: buf.Bytes()}, nil
}

func decodeBrowserFrame(previous string, tags []string, data []byte) (browser.Frame, error) {
	if len(tags) != 1 || !validBrowserFrameTag(tags[0]) {
		return browser.Frame{}, errBrowserResponse
	}
	tag := strings.ToLower(tags[0])
	if strings.EqualFold(tag, previous) {
		if len(data) != 0 {
			return browser.Frame{}, errBrowserResponse
		}
		return browser.Frame{Tag: tag}, nil
	}
	if !bytes.HasSuffix(data, []byte{0xff, 0xd9}) {
		return browser.Frame{}, errBrowserResponse
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || max(cfg.Width, cfg.Height) > browserFrameMaxSide || min(cfg.Width, cfg.Height) == 0 {
		return browser.Frame{}, errBrowserResponse
	}
	return browser.Frame{Tag: tag, Data: data}, nil
}
