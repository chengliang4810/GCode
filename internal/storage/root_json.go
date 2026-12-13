package storage

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func singleFilename(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `\/:`) && strings.TrimRight(name, " .") == name
}

// WriteJSONRoot atomically replaces one file directly within an already opened
// directory. The root keeps both staging and replacement within that directory.
func WriteJSONRoot(root *os.Root, name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	// MarshalIndent has already produced valid JSON.
	return WriteBytesRoot(root, name, data)
}

// WriteJSONBytesRoot atomically replaces one file directly within an opened
// directory using already encoded JSON, without marshaling the value again.
func WriteJSONBytesRoot(root *os.Root, name string, data []byte) error {
	if !json.Valid(data) {
		return errors.New("invalid encoded JSON")
	}
	return WriteBytesRoot(root, name, data)
}

// WriteBytesRoot durably replaces a single owned file without following a
// destination symlink or exposing partial output to readers.
func WriteBytesRoot(root *os.Root, name string, data []byte) error {
	return WriteStreamRoot(root, name, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// WriteStreamRoot stages a single file under root. The callback must propagate
// write errors and must not retain the writer. A failed write is never published.
func WriteStreamRoot(root *os.Root, name string, write func(io.Writer) error) error {
	if root == nil {
		return errors.New("JSON storage root is required")
	}
	if write == nil {
		return errors.New("storage writer is required")
	}
	if !singleFilename(name) {
		return errors.New("JSON storage name must be a single filename")
	}
	var file *os.File
	var temp string
	var err error
	for {
		temp = ".write-" + strings.ToLower(rand.Text()) + ".tmp"
		file, err = root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	defer func() {
		if file != nil {
			_ = file.Close()
		}
		if temp != "" {
			_ = root.Remove(temp)
		}
	}()
	if err = write(file); err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	file = nil
	if err != nil {
		return err
	}
	err = replaceJSONRoot(root, temp, name)
	if replacementPublished(err) {
		temp = ""
	}
	return err
}
