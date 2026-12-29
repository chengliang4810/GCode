package host

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"golang.org/x/image/draw"
)

func browserScreenshot(data []byte) (model.ToolOutput, error) {
	full, capture, err := screenshotImage(data, 0)
	if err != nil {
		return model.ToolOutput{}, err
	}
	thumb := browserImage(full, 200)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, thumb); err != nil {
		return model.ToolOutput{}, err
	}
	return model.ToolOutput{
		Text:   fmt.Sprintf("Browser viewport (%d × %d)", capture.Width, capture.Height),
		Images: []model.Image{capture},
		Data: contracts.Attachment{Name: "screenshot.png", MIME: "image/png", Width: thumb.Bounds().Dx(),
			Height: thumb.Bounds().Dy(), Size: int64(encoded.Len()), AssetRef: "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())},
	}, nil
}

func screenshotImage(data []byte, contentHeight int) (image.Image, model.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > 24<<20 || cfg.Width > 32768 || cfg.Height > 32768 || cfg.Width*cfg.Height > 32_000_000 {
		return nil, model.Image{}, errors.New("invalid or oversized browser screenshot")
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, model.Image{}, err
	}
	if contentHeight > 0 && contentHeight < cfg.Height {
		if crop, ok := src.(interface {
			SubImage(image.Rectangle) image.Image
		}); ok {
			src = crop.SubImage(image.Rect(0, 0, cfg.Width, contentHeight))
		}
	}
	full := browserImage(src, 2000)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, full, &jpeg.Options{Quality: 88}); err != nil {
		return nil, model.Image{}, err
	}
	capture := model.Image{MIME: "image/jpeg", Width: full.Bounds().Dx(), Height: full.Bounds().Dy(),
		Data: base64.StdEncoding.EncodeToString(encoded.Bytes())}
	return full, capture.WithCachedHashes(), nil
}

func browserImage(src image.Image, limit int) image.Image {
	size := src.Bounds().Size()
	if side := max(size.X, size.Y); side > limit {
		size = image.Pt(max(1, size.X*limit/side), max(1, size.Y*limit/side))
		dst := image.NewRGBA(image.Rectangle{Max: size})
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	return src
}
