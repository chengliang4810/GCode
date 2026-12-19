package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"strconv"
	"strings"
)

const SessionJournal = "session.jsonl"

type JournalPosition struct {
	Cursor string
	digest hash.Hash
	file   os.FileInfo
}

func journalCursor(length int64, digest hash.Hash) string {
	return strconv.FormatInt(length, 10) + ":" + hex.EncodeToString(digest.Sum(nil))
}

func journalSize(cursor string) (int64, error) {
	size, checksum, ok := strings.Cut(cursor, ":")
	length, err := strconv.ParseInt(size, 10, 64)
	if !ok || err != nil || length <= 0 || strconv.FormatInt(length, 10) != size || len(checksum) != 2*sha256.Size {
		return 0, errors.New("invalid session journal cursor")
	}
	if _, err = hex.DecodeString(checksum); err != nil || strings.ToLower(checksum) != checksum {
		return 0, errors.New("invalid session journal checksum")
	}
	return length, nil
}

func ValidJournalCursor(cursor string) bool {
	_, err := journalSize(cursor)
	return err == nil
}

func openJournal(dir *os.Root, flags int) (*os.File, os.FileInfo, error) {
	before, err := dir.Lstat(SessionJournal)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("session journal must be a regular file")
	}
	file, err := dir.OpenFile(SessionJournal, flags|journalOpenFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	current, err := file.Stat()
	if err == nil && !os.SameFile(before, current) {
		err = errors.New("session journal changed while opening")
	}
	if err == nil && flags == os.O_RDWR {
		var single bool
		single, err = singleJournalLink(file, current)
		if err == nil && !single {
			err = errors.New("cannot append to a hard-linked session journal")
		}
	}
	if err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, current, nil
}

func verifiedPrefix(file *os.File, length int64, cursor string, dst io.Writer) (hash.Hash, error) {
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(digest, dst), io.NewSectionReader(file, 0, length))
	if err != nil {
		return nil, err
	}
	if n != length || journalCursor(n, digest) != cursor {
		return nil, errors.New("session journal checksum does not match its index")
	}
	return digest, nil
}

// The index publishes one prefix across all journals. Extra bytes may belong
// to a transaction that lost power before its index was committed.
func ReadSessionJournal(dir *os.Root, cursor string, dst io.Writer) (JournalPosition, error) {
	length, err := journalSize(cursor)
	if err != nil {
		return JournalPosition{}, err
	}
	file, info, err := openJournal(dir, os.O_RDONLY)
	if err != nil {
		return JournalPosition{}, err
	}
	digest, err := verifiedPrefix(file, length, cursor, dst)
	if err = errors.Join(err, file.Close()); err != nil {
		return JournalPosition{}, err
	}
	return JournalPosition{Cursor: cursor, digest: digest, file: info}, nil
}

func (p JournalPosition) prefix(file *os.File, info os.FileInfo, length int64) (hash.Hash, error) {
	if p.file != nil && p.digest != nil && length == info.Size() && p.file.ModTime().Equal(info.ModTime()) && os.SameFile(p.file, info) && journalCursor(length, p.digest) == p.Cursor {
		if h, ok := p.digest.(hash.Cloner); ok {
			if clone, err := h.Clone(); err == nil {
				return clone, nil
			}
		}
	}
	return verifiedPrefix(file, length, p.Cursor, io.Discard)
}

func AppendSessionJournal(dir *os.Root, prior JournalPosition, write func(io.Writer) error) (JournalPosition, error) {
	if prior.Cursor == "" {
		return createJournal(dir, write)
	}
	length, err := journalSize(prior.Cursor)
	if err != nil {
		return JournalPosition{}, err
	}
	file, info, err := openJournal(dir, os.O_RDWR)
	if err != nil {
		return JournalPosition{}, err
	}
	digest, err := prior.prefix(file, info, length)
	if err == nil && info.Size() > length {
		err = file.Truncate(length)
	}
	if err == nil && write != nil {
		if _, err = file.Seek(length, io.SeekStart); err == nil {
			err = write(io.MultiWriter(file, digest))
		}
		if err == nil {
			length, err = file.Seek(0, io.SeekCurrent)
		}
	}
	if err == nil && (write != nil || info.Size() > length) {
		err = file.Sync()
	}
	if err == nil {
		info, err = file.Stat()
	}
	if err == nil && info.Size() != length {
		err = errors.New("session journal changed during append")
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return JournalPosition{}, err
	}
	return JournalPosition{Cursor: journalCursor(info.Size(), digest), digest: digest, file: info}, nil
}

func createJournal(dir *os.Root, write func(io.Writer) error) (JournalPosition, error) {
	if write == nil {
		return JournalPosition{}, errors.New("empty session journal")
	}
	file, err := dir.OpenFile(SessionJournal, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return JournalPosition{}, err
	}
	digest := sha256.New()
	err = write(io.MultiWriter(file, digest))
	if err == nil {
		err = file.Sync()
	}
	info, statErr := file.Stat()
	err = errors.Join(err, statErr, file.Close())
	if err == nil && info.Size() == 0 {
		err = errors.New("empty session journal")
	}
	if err == nil {
		err = syncDirectoryRoot(dir)
	}
	if err != nil {
		if current, check := dir.Lstat(SessionJournal); check == nil && statErr == nil && os.SameFile(current, info) {
			err = errors.Join(err, RemoveRoot(dir, SessionJournal))
		}
		return JournalPosition{}, err
	}
	return JournalPosition{Cursor: journalCursor(info.Size(), digest), digest: digest, file: info}, nil
}

func RemoveSessionJournal(dir *os.Root, cursor string) error {
	position, err := ReadSessionJournal(dir, cursor, io.Discard)
	if err != nil {
		return err
	}
	current, err := dir.Lstat(SessionJournal)
	if err != nil {
		return err
	}
	if !os.SameFile(current, position.file) {
		return fmt.Errorf("%s changed during cleanup", SessionJournal)
	}
	return RemoveRoot(dir, SessionJournal)
}
