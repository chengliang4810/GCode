package workspace

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Uploads struct {
	Roots *storage.Store
	Files *Files
}

type Batch struct {
	Items   []contracts.Attachment
	dir     *os.Root
	created map[string]os.FileInfo
}

func (b *Batch) Commit() { b.created = nil }

func (b *Batch) Close() error {
	if b.dir == nil {
		return nil
	}
	var err error
	for name, owned := range b.created {
		current, statErr := b.dir.Lstat(name)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			err = errors.Join(err, statErr)
			continue
		}
		if os.SameFile(current, owned) {
			err = errors.Join(err, storage.RemoveRoot(b.dir, name))
		}
	}
	err = errors.Join(err, b.dir.Close())
	b.dir = nil
	return err
}

func (u Uploads) Stage(ctx context.Context, rootID string, request contracts.AttachmentImportRequest) (*Batch, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files, err := attachmentio.Plan(request)
	if err != nil {
		return nil, err
	}
	directory, err := u.Roots.Resolve(rootID)
	if err != nil {
		return nil, err
	}
	b := &Batch{created: make(map[string]os.FileInfo)}
	remaining := int64(contracts.MaxAttachmentBatchBytes)
	if request.Clipboard != nil {
		remaining -= int64(len(request.Clipboard.Data))
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, b.Close())
		}
		if file.Reference {
			b.Items = append(b.Items, contracts.Attachment{StorageRootID: rootID, ID: contracts.NewID("attachment"), Name: file.Name, LocalPath: file.Path, Size: file.Size, Status: "ready"})
			continue
		}
		source, size, err := attachmentio.Open(file, remaining)
		if err != nil {
			return nil, errors.Join(err, b.Close())
		}
		err = b.write(ctx, directory, rootID, file.Name, source, size)
		if err = errors.Join(err, source.Close()); err != nil {
			return nil, errors.Join(err, b.Close())
		}
		remaining -= size
	}
	if clip := request.Clipboard; clip != nil {
		err = b.write(ctx, directory, rootID, clip.Name, bytes.NewReader(clip.Data), int64(len(clip.Data)))
		if err != nil {
			return nil, errors.Join(err, b.Close())
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, b.Close())
	}
	return b, nil
}

func (b *Batch) write(ctx context.Context, directory, rootID, name string, source io.Reader, size int64) (err error) {
	if b.dir == nil {
		b.dir, err = attachmentio.EnsureUploads(directory)
		if err != nil {
			return err
		}
	}
	id := contracts.NewID("attachment")
	if ext := filepath.Ext(name); attachmentio.ValidComponent(ext) {
		id += ext
	}
	file, err := b.dir.OpenFile(id, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	b.created[id] = info
	if err = ctx.Err(); err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(source, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("attachment changed size while reading")
	}
	var header [512]byte
	read, err := file.ReadAt(header[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	mime := http.DetectContentType(header[:read])
	item := contracts.Attachment{ID: id, Name: name, MIME: mime, Size: n, Status: "ready", StorageRootID: rootID, AssetRef: attachmentio.ManagedRef(rootID, id)}
	if strings.HasPrefix(mime, "image/") {
		cfg, _, err := image.DecodeConfig(io.NewSectionReader(file, 0, n))
		if err != nil {
			return err
		}
		if cfg.Width > contracts.MaxAttachmentImageDimension || cfg.Height > contracts.MaxAttachmentImageDimension || cfg.Width*cfg.Height > contracts.MaxAttachmentImagePixels {
			return errors.New("image dimensions are too large")
		}
		item.Width, item.Height = cfg.Width, cfg.Height
	}
	b.Items = append(b.Items, item)
	return nil
}
