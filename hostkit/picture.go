package hostkit

import (
	"strings"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
)

type attachmentPicture struct {
	Ref           string
	Width, Height int
}

func pictureOf(a *contracts.Attachment) *attachmentPicture {
	if !strings.HasPrefix(a.AssetRef, attachmentio.ManagedPrefix) || a.Width <= 0 || a.Height <= 0 ||
		a.Width > contracts.MaxAttachmentImageDimension || a.Height > contracts.MaxAttachmentImageDimension ||
		a.Width*a.Height > contracts.MaxAttachmentImagePixels {
		return nil
	}
	switch a.MIME {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp":
		return &attachmentPicture{Ref: a.AssetRef, Width: a.Width, Height: a.Height}
	default:
		return nil
	}
}
