package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Image hash caches are derived values, never serialized. Values are immutable
// after construction; copies can read the cached strings without synchronization.
type imageContent struct {
	mime, data    string
	width, height int
}

func (image Image) content() imageContent {
	return imageContent{image.MIME, image.Data, image.Width, image.Height}
}

// Equal compares pixels and metadata, independently of derived cache state.
func (image Image) Equal(other Image) bool {
	return image.content() == other.content() && image.BlobSHA256 == other.BlobSHA256 && image.BlobSize == other.BlobSize
}

// WithCachedHashes returns a private enriched value. It never changes a shared
// image, and changing Data or metadata makes the old cache inapplicable.
func (image Image) WithCachedHashes() Image {
	if image.hashSource != image.content() || image.dataHash == "" {
		image.hashSource = image.content()
		image.dataHash = diagnosticHash([]byte(image.Data))
		image.diagnosticHash = diagnosticValueHash(image)
	}
	return image
}

func (image Image) DataSHA256() string {
	if image.hashSource.data == image.Data && image.dataHash != "" {
		return image.dataHash
	}
	return diagnosticHash([]byte(image.Data))
}

func (image Image) DiagnosticSHA256() string {
	if image.hashSource == image.content() && image.diagnosticHash != "" {
		return image.diagnosticHash
	}
	return diagnosticValueHash(image)
}

func (image *Image) UnmarshalJSON(data []byte) error {
	type plainImage Image
	var decoded plainImage
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*image = Image(decoded)
	if image.BlobSHA256 == "" {
		*image = image.WithCachedHashes()
	}
	return nil
}

func diagnosticHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func diagnosticValueHash(value any) string {
	data, _ := json.Marshal(value)
	return diagnosticHash(data)
}

func (image Image) ContentHash() string {
	return diagnosticHash([]byte(fmt.Sprintf("%s:%d:%d:%s", image.MIME, image.Width, image.Height, image.DataSHA256())))
}
