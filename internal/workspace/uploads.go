package workspace

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/MoeForge/moego/base64"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func (u Uploads) Read(ref string) ([]byte, error) {
	file, size, err := u.open(ref)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return attachmentio.Read(file, size, contracts.MaxAttachmentBytes)
}

func (u Uploads) open(ref string) (*os.File, int64, error) {
	if !strings.HasPrefix(ref, attachmentio.ManagedPrefix) {
		return nil, 0, errors.New("unknown resource")
	}
	parts := strings.Split(strings.TrimPrefix(ref, attachmentio.ManagedPrefix), "/")
	if len(parts) != 2 || !attachmentio.ValidComponent(parts[0]) || !attachmentio.ValidComponent(parts[1]) {
		return nil, 0, errors.New("invalid managed resource")
	}
	directory, err := u.Roots.Resolve(parts[0])
	if err != nil {
		return nil, 0, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	uploads, err := attachmentio.OpenUploads(root)
	if err != nil {
		return nil, 0, err
	}
	defer uploads.Close()
	file, size, err := u.Files.OpenFile(uploads, parts[1])
	if err != nil {
		return nil, 0, err
	}
	if size > contracts.MaxAttachmentBytes {
		_ = file.Close()
		return nil, 0, errors.New("managed resource exceeds size limit")
	}
	return file, size, nil
}

func ResolveAttachments(inputs, catalog []contracts.Attachment) ([]contracts.Attachment, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > contracts.MaxAttachmentCount {
		return nil, errors.New("too many attachments")
	}
	files := make([]contracts.Attachment, len(inputs))
	for i, input := range inputs {
		j := slices.IndexFunc(catalog, func(stored contracts.Attachment) bool { return stored.ID == input.ID })
		if j < 0 {
			return nil, errors.New("attachment not found")
		}
		files[i] = catalog[j]
	}
	return files, nil
}

func (u Uploads) Check(attachments []contracts.Attachment) error {
	for _, stored := range attachments {
		if stored.LocalPath != "" {
			continue
		}
		file, _, err := u.open(stored.AssetRef)
		if err != nil {
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (u Uploads) Input(text string, attachments []contracts.Attachment) (model.Message, error) {
	message := model.Message{Role: "user", Text: text, UserInput: true}
	for _, stored := range attachments {
		if stored.LocalPath != "" {
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q />", stored.Name, stored.LocalPath)
			continue
		}
		file, size, err := u.open(stored.AssetRef)
		if err != nil {
			return message, err
		}
		path := file.Name()
		isImage := strings.HasPrefix(stored.MIME, "image/")
		var data []byte
		if isImage {
			data, err = attachmentio.Read(file, size, contracts.MaxAttachmentBytes)
		}
		if err := errors.Join(err, file.Close()); err != nil {
			return message, err
		}
		if isImage {
			message.Images = append(message.Images, (model.Image{
				MIME: stored.MIME, Data: base64.StdEncoding.EncodeToString(data),
				Width: stored.Width, Height: stored.Height,
			}).WithCachedHashes())
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q image=%q />", stored.Name, path, "original")
		} else {
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q />", stored.Name, path)
		}
	}
	return message, nil
}

func (u Uploads) Remove(rootID, id string) error {
	if !strings.HasPrefix(id, "attachment-") || !attachmentio.ValidComponent(id) {
		return errors.New("invalid managed upload name")
	}
	directory, err := u.Roots.Resolve(rootID)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	uploads, err := attachmentio.OpenUploads(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer uploads.Close()
	info, err := uploads.Lstat(id)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return nil
	}
	if err != nil {
		return err
	}
	return storage.RemoveRoot(uploads, id)
}
