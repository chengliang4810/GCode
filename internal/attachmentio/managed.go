package attachmentio

import (
	"errors"
	"os"
)

const ManagedPrefix = "resource://managed/"

func ManagedRef(rootID, key string) string { return ManagedPrefix + rootID + "/" + key }

func EnsureUploads(directory string) (*os.Root, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll("uploads", 0700); err != nil {
		return nil, err
	}
	return OpenUploads(root)
}

func OpenUploads(root *os.Root) (*os.Root, error) {
	info, err := root.Lstat("uploads")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("managed uploads must be a directory")
	}
	uploads, err := root.OpenRoot("uploads")
	if err != nil {
		return nil, err
	}
	opened, err := uploads.Stat(".")
	if err == nil && os.SameFile(info, opened) {
		return uploads, nil
	}
	uploads.Close()
	if err != nil {
		return nil, err
	}
	return nil, errors.New("managed uploads directory changed while opening it")
}

func ValidComponent(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}
