package engine

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"gcode/internal/model"
	"gcode/internal/storage"
)

type sessionImageRefs struct {
	RootID      string   `json:"rootId"`
	Hashes      []string `json:"hashes,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	Queued      []string `json:"queued,omitempty"`
}

func (r sessionImageRefs) valid() bool {
	for i, hash := range r.Hashes {
		if !validRecordHash(hash) || i > 0 && r.Hashes[i-1] >= hash {
			return false
		}
	}
	for _, ids := range [][]string{r.Attachments, r.Queued} {
		for i, id := range ids {
			if id == "" || i > 0 && ids[i-1] >= id {
				return false
			}
		}
	}
	return len(r.Hashes)+len(r.Attachments)+len(r.Queued) > 0
}

type imageBlob struct {
	hash string
	size int64
}

type rootImage struct {
	RootID string `json:"rootId"`
	Hash   string `json:"hash"`
}

var (
	errImageDirectoryMissing = errors.New("conversation image directory is missing")
	errImageTypeOrSize       = errors.New("conversation image has an invalid type or size")
	errImageChecksum         = errors.New("conversation image checksum mismatch")
)

// The directory handle is opened only for actual blob I/O. Text-only saves and
// opening even an image-heavy transcript do not need the image directory.
type sessionImageStore struct {
	storage *storage.Store
	rootID  string
	folder  *os.Root
}

func (s *sessionImageStore) open(create bool) error {
	if s.folder != nil {
		return nil
	}
	dir, err := s.storage.Resolve(s.rootID)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if create {
		if err := storage.MkdirRoot(root, "session-images", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	s.folder, err = openRealDirectory(root, "session-images")
	if errors.Is(err, os.ErrNotExist) {
		return errors.Join(errImageDirectoryMissing, err)
	}
	return err
}

func (s *sessionImageStore) close() {
	if s.folder != nil {
		_ = s.folder.Close()
	}
}

// copyVerified does not expose the result to a caller until the raw byte
// count and digest match. A negative size is used only to verify a GC candidate.
func (s *sessionImageStore) copyVerified(blob imageBlob, dst io.Writer) error {
	if !validRecordHash(blob.hash) {
		return errors.New("invalid conversation image digest")
	}
	name := blob.hash
	before, err := s.folder.Lstat(name)
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() || (blob.size >= 0 && before.Size() != blob.size) {
		return errImageTypeOrSize
	}
	file, err := s.folder.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(before, opened) {
		return errors.New("conversation image changed while opening")
	}
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(digest, dst), io.LimitReader(file, before.Size()+1))
	if err != nil {
		return err
	}
	if n != before.Size() || hex.EncodeToString(digest.Sum(nil)) != blob.hash {
		return errImageChecksum
	}
	return nil
}

// Only image-bearing rows need a private slice, and only when an image changes.
func mapMessageImages(messages []model.Message, transform func(model.Image) (model.Image, error)) ([]model.Message, error) {
	out := messages
	detached := false
	for i, message := range messages {
		images := message.Images
		changed := false
		for j, image := range message.Images {
			next, err := transform(image)
			if err != nil {
				return nil, err
			}
			if next == image {
				continue
			}
			if !changed {
				images = slices.Clone(images)
				changed = true
			}
			images[j] = next
		}
		if changed {
			if !detached {
				out = slices.Clone(messages)
				detached = true
			}
			out[i].Images = images
		}
	}
	return out, nil
}

func (d *sessionDisk) mapImages(transform func(model.Image) (model.Image, error)) error {
	var err error
	if d.History, err = mapMessageImages(d.History, transform); err != nil {
		return err
	}
	if d.Context, err = mapMessageImages(d.Context, transform); err != nil {
		return err
	}
	return nil
}

type sessionImageReader struct {
	sessionImageStore
	encoded map[imageBlob]string
}

func (r *sessionImageReader) resolve(image model.Image) (model.Image, error) {
	if image.BlobSHA256 == "" {
		if image.BlobSize != 0 {
			return model.Image{}, errors.New("conversation image size has no digest")
		}
		return image, nil
	}
	blob := imageBlob{image.BlobSHA256, image.BlobSize}
	if image.Data != "" || blob.size <= 0 || !validRecordHash(blob.hash) {
		return model.Image{}, errors.New("invalid stored conversation image reference")
	}
	data, ok := r.encoded[blob]
	if !ok {
		if err := r.open(false); err != nil {
			return model.Image{}, fmt.Errorf("read conversation image %s: %w", blob.hash, err)
		}
		var encoded strings.Builder
		writer := base64.NewEncoder(base64.StdEncoding, &encoded)
		if err := errors.Join(r.copyVerified(blob, writer), writer.Close()); err != nil {
			return model.Image{}, fmt.Errorf("read conversation image %s: %w", blob.hash, err)
		}
		data = encoded.String()
		if r.encoded == nil {
			r.encoded = make(map[imageBlob]string)
		}
		r.encoded[blob] = data
	}
	image.Data, image.BlobSHA256, image.BlobSize = data, "", 0
	return image.WithCachedHashes(), nil
}

func (e *Engine) executionImages(rootID string, messages []model.Message) ([]model.Message, error) {
	reader := sessionImageReader{sessionImageStore: sessionImageStore{storage: e.storage, rootID: rootID}}
	defer reader.close()
	return mapMessageImages(messages, reader.resolve)
}

type sessionImageWriter struct {
	sessionImageStore
	cache      *sessionEncoding
	previous   []string
	seen       map[string]int64
	candidates map[rootImage]struct{}
}

func (w *sessionImageWriter) reference(image model.Image) (model.Image, error) {
	blob := imageBlob{image.BlobSHA256, image.BlobSize}
	var raw []byte
	if blob.hash == "" {
		if blob.size != 0 {
			return model.Image{}, errors.New("conversation image size has no digest")
		}
		if image.Data == "" {
			return image, nil
		}
		encodedHash := image.DataSHA256()
		var ok bool
		blob, ok = w.cache.imageDigests[encodedHash]
		if !ok {
			// Prepared images are canonical Base64. Preserve opaque or noncanonical
			// tool payloads inline: re-encoding those would change replay bytes.
			var err error
			if strings.ContainsAny(image.Data, "\r\n") {
				return image, nil
			}
			raw, err = base64.StdEncoding.Strict().DecodeString(image.Data)
			if err != nil {
				return image, nil
			}
			sum := sha256.Sum256(raw)
			blob = imageBlob{hex.EncodeToString(sum[:]), int64(len(raw))}
			const digestEntryCost = 256
			if w.cache.entries < sessionEncodingEntries && w.cache.weight+digestEntryCost <= sessionEncodingLimit {
				if w.cache.imageDigests == nil {
					w.cache.imageDigests = make(map[string]imageBlob)
				}
				w.cache.imageDigests[encodedHash] = blob
				w.cache.weight += digestEntryCost
				w.cache.entries++
			}
		}
	} else if image.Data != "" || blob.size <= 0 || !validRecordHash(blob.hash) {
		return model.Image{}, errors.New("invalid stored conversation image reference")
	}
	seenSize, seen := w.seen[blob.hash]
	if seen && seenSize != blob.size {
		return model.Image{}, errors.New("inconsistent conversation image size")
	}
	if _, committed := slices.BinarySearch(w.previous, blob.hash); !seen && !committed {
		if err := w.open(image.Data != ""); err != nil {
			return model.Image{}, err
		}
		err := w.copyVerified(blob, io.Discard)
		if errors.Is(err, os.ErrNotExist) && image.Data != "" {
			if raw == nil {
				raw, err = base64.StdEncoding.DecodeString(image.Data)
				if err != nil {
					return model.Image{}, err
				}
			}
			w.candidates[rootImage{w.rootID, blob.hash}] = struct{}{}
			err = storage.WriteBytesRoot(w.folder, blob.hash, raw)
		}
		if err != nil {
			return model.Image{}, fmt.Errorf("store conversation image %s: %w", blob.hash, err)
		}
	}
	if w.seen == nil {
		w.seen = make(map[string]int64)
	}
	w.seen[blob.hash] = blob.size
	return model.Image{MIME: image.MIME, Width: image.Width, Height: image.Height, BlobSHA256: blob.hash, BlobSize: blob.size}, nil
}

func (e *Engine) storeSessionImages(disk *sessionDisk, candidates map[rootImage]struct{}) ([]string, error) {
	writer := sessionImageWriter{
		sessionImageStore: sessionImageStore{storage: e.storage, rootID: disk.RootID},
		cache:             e.recordEncoding(disk.SessionID), previous: e.sessionImages[disk.SessionID].Hashes, candidates: candidates,
	}
	defer writer.close()
	if err := disk.mapImages(writer.reference); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(writer.seen)), nil
}

func updateSessionImageRefs(index map[string]sessionImageRefs, id string, next sessionImageRefs, candidates map[rootImage]struct{}) {
	previous := index[id]
	if !slices.Equal(previous.Hashes, next.Hashes) || previous.RootID != next.RootID {
		for _, hash := range previous.Hashes {
			candidates[rootImage{previous.RootID, hash}] = struct{}{}
		}
	}
	if len(next.Hashes)+len(next.Attachments)+len(next.Queued) == 0 {
		delete(index, id)
	} else {
		index[id] = next
	}
}

// Only a blob we wrote or an indexed predecessor is eligible. Produce stable
// index bytes regardless of the order in which sessions were saved.
func unreferencedImages(index map[string]sessionImageRefs, candidates map[rootImage]struct{}) []rootImage {
	if len(candidates) == 0 {
		return nil
	}
	unused := maps.Clone(candidates)
	for _, refs := range index {
		for _, hash := range refs.Hashes {
			delete(unused, rootImage{refs.RootID, hash})
		}
	}
	return slices.SortedFunc(maps.Keys(unused), func(a, b rootImage) int {
		if a.RootID != b.RootID {
			return strings.Compare(a.RootID, b.RootID)
		}
		return strings.Compare(a.Hash, b.Hash)
	})
}

// Run under the persistence transaction or before the engine starts. Keep an
// offline root's candidates for another attempt, across restarts if necessary.
func (e *Engine) collectSessionImages(unused []rootImage) []rootImage {
	var pending []rootImage
	var store sessionImageStore
	var openErr error
	defer store.close()
	for _, candidate := range unused {
		if candidate.RootID != store.rootID {
			store.close()
			store = sessionImageStore{storage: e.storage, rootID: candidate.RootID}
			openErr = store.open(false)
		}
		if openErr != nil {
			if !errors.Is(openErr, errImageDirectoryMissing) {
				pending = append(pending, candidate)
			}
			continue
		}
		err := store.copyVerified(imageBlob{candidate.Hash, -1}, io.Discard)
		if err == nil {
			err = storage.RemoveRoot(store.folder, candidate.Hash)
		}
		// A replaced entry no longer proves ownership. Leave it in place.
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errImageTypeOrSize) && !errors.Is(err, errImageChecksum) {
			pending = append(pending, candidate)
		}
	}
	return pending
}

func (e *Engine) resolveDiskImages(rootID string, disk *sessionDisk) error {
	reader := sessionImageReader{sessionImageStore: sessionImageStore{storage: e.storage, rootID: rootID}}
	defer reader.close()
	return disk.mapImages(reader.resolve)
}

func (e *Engine) cleanDeletedSessionImages(gate sync.Locker, rootID string, hashes []string) bool {
	if len(hashes) == 0 {
		return true
	}
	store := sessionImageStore{storage: e.storage, rootID: rootID}
	if err := store.open(false); err != nil {
		return errors.Is(err, errImageDirectoryMissing)
	}
	defer store.close()
	for _, hash := range hashes {
		// Hash the file without blocking commits. Recheck committed references
		// under the transaction gate immediately before unlinking it.
		err := store.copyVerified(imageBlob{hash, -1}, io.Discard)
		if err == nil {
			gate.Lock()
			referenced := false
			for _, refs := range e.sessionImages {
				if refs.RootID == rootID && slices.Contains(refs.Hashes, hash) {
					referenced = true
					break
				}
			}
			if !referenced {
				err = storage.RemoveRoot(store.folder, hash)
			}
			gate.Unlock()
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errImageTypeOrSize) && !errors.Is(err, errImageChecksum) {
			return false
		}
	}
	return true
}
