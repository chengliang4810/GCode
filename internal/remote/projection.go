package remote

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

// A transfer belongs to one immutable snapshot or update. Only its last
// record carries the envelope and (on SSE) advances the resume cursor.
const (
	projectionLimit    = 64 << 20
	projectedFileLimit = 16 << 20
	partBytes          = 512 << 10
	projectionType     = "application/x-ndjson"
)

type projectionPart struct {
	Number int `json:"part"`
	projectionKey
	More bool   `json:"more,omitempty"`
	Data []byte `json:"data"`
}

type projectionKey struct {
	File    string `json:"file,omitempty"`
	Session string `json:"session,omitempty"`
	Change  int    `json:"change,omitempty"`
	Hunk    int    `json:"hunk,omitempty"`
}

func (k projectionKey) valid() bool {
	if k.Change != 0 || k.Hunk != 0 {
		return k.Change > 0 && k.Hunk >= 0 && k.File == "" && k.Session == ""
	}
	return k.File == "" || k.Session == ""
}

type projectionWriter struct {
	observe    func(projectionKey, []byte) error
	write      func([]byte, bool) error
	number     int
	changeLine bytes.Buffer
}

func (w *projectionWriter) item(key projectionKey, data []byte) error {
	if len(data) == 0 || key.File != "" && len(data) > projectedFileLimit {
		return errInvalidProjection
	}
	if w.observe != nil {
		if err := w.observe(key, data); err != nil || w.write == nil {
			return err
		}
	}
	for {
		n := min(partBytes, len(data))
		w.number++
		part := projectionPart{Number: w.number, projectionKey: key, More: n < len(data), Data: data[:n]}
		line, err := w.encodePart(part)
		if err != nil {
			return err
		}
		if err := w.write(line, !part.More && key == (projectionKey{})); err != nil {
			return err
		}
		if !part.More {
			return nil
		}
		data = data[n:]
	}
}

func (w *projectionWriter) encodePart(part projectionPart) ([]byte, error) {
	if part.Change == 0 {
		return json.Marshal(part)
	}
	// Each change can span hundreds of parts. The writer consumes each line synchronously.
	w.changeLine.Reset()
	err := jsonv2.MarshalWrite(&w.changeLine, &part, json.DefaultOptionsV1())
	return w.changeLine.Bytes(), err
}

func (w *projectionWriter) finish(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if w.number == 0 && len(data) <= partBytes {
		return w.write(data, true)
	}
	if len(data) > projectionLimit {
		return errors.New("remote projection metadata exceeds 64 MiB")
	}
	return w.item(projectionKey{}, data)
}

func (w *projectionWriter) sections(s *contracts.Snapshot, includes func(contracts.Domain) bool, previous map[string]bool) error {
	if includes(contracts.DomainFiles) {
		if err := w.files(s, previous); err != nil {
			return err
		}
	}
	if includes(contracts.DomainMessages) {
		if err := w.messages(s); err != nil {
			return err
		}
	}
	if includes(contracts.DomainChanges) && largeChanges(s.Changes) {
		s.Changes = slices.Clone(s.Changes)
		return w.changes(s.Changes)
	}
	return nil
}

// File identities and versions participate in ordinary tree deltas. Content
// is carried once for a new version, outside the tree's JSON representation.
func (w *projectionWriter) files(s *contracts.Snapshot, previous map[string]bool) error {
	var copied bool
	for i, f := range s.Files {
		if f.Content == "" {
			continue
		}
		if !copied {
			s.Files = slices.Clone(s.Files)
			copied = true
		}
		s.Files[i].Content = ""
		if previous[fileKey(f)] {
			if w.observe != nil {
				if err := w.observe(projectionKey{File: f.ID}, []byte(f.Content)); err != nil {
					return err
				}
			}
			continue
		}
		if err := w.item(projectionKey{File: f.ID}, []byte(f.Content)); err != nil {
			return err
		}
	}
	return nil
}

func fileKey(f contracts.File) string {
	return fmt.Sprintf("%x-%x", contracts.FileVersion([]byte(f.ID)), f.Version)
}

func fileVersions(files []contracts.File) map[string]bool {
	versions := make(map[string]bool)
	for _, f := range files {
		if f.Content != "" {
			versions[fileKey(f)] = true
		}
	}
	return versions
}

// Detach whole transcripts together. A prefix must never be mistaken for an
// entry delta by the patch encoder when multiple sessions are selected.
func (w *projectionWriter) messages(s *contracts.Snapshot) error {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
large:
	for _, messages := range s.Messages {
		for i := range messages {
			if err := encoder.Encode(&messages[i]); err != nil {
				return err
			}
			if buf.Len() > partBytes {
				break large
			}
		}
	}
	if buf.Len() <= partBytes {
		return nil
	}
	index := make(map[string][]contracts.Message, len(s.Messages))
	buf.Reset()
	for _, id := range slices.Sorted(maps.Keys(s.Messages)) {
		messages := s.Messages[id]
		index[id] = messages[:0]
		for i := range messages {
			if err := encoder.Encode(&messages[i]); err != nil {
				return err
			}
			if buf.Len() < partBytes && i+1 < len(messages) {
				continue
			}
			if err := w.item(projectionKey{Session: id}, buf.Bytes()); err != nil {
				return err
			}
			buf.Reset()
		}
	}
	s.Messages = index
	return nil
}

type projectionReader struct {
	number int
	key    projectionKey
	buf    bytes.Buffer
	bodies projectionBodies
}

type projectionBodies struct {
	files    map[string]string
	messages map[string][]contracts.Message
	changes  []changeBody
}

var errInvalidProjection = errors.New("invalid remote projection record")

func (r *projectionReader) accept(line []byte) (final []byte, err error) {
	if len(line) > 2*partBytes {
		return nil, errInvalidProjection
	}
	var part projectionPart
	if change, ok := decodeChangePart(line, r.buf.AvailableBuffer()); ok {
		part = change
	} else if err := json.Unmarshal(line, &part); err != nil {
		return nil, err
	}
	if part.Number != r.number+1 || len(part.Data) == 0 || len(part.Data) > partBytes ||
		!part.valid() || (r.buf.Len() != 0 && r.key != part.projectionKey) {
		return nil, errInvalidProjection
	}
	r.number, r.key = part.Number, part.projectionKey
	if part.File != "" && r.buf.Len()+len(part.Data) > projectedFileLimit ||
		part.File == "" && part.Session == "" && r.buf.Len()+len(part.Data) > projectionLimit {
		return nil, errInvalidProjection
	}
	r.buf.Write(part.Data)
	if part.More {
		return nil, nil
	}
	switch {
	case part.Change != 0:
		if err := r.bodies.acceptChange(r.key, r.buf.Bytes()); err != nil {
			return nil, err
		}
	case part.File != "":
		if r.bodies.files == nil {
			r.bodies.files = make(map[string]string)
		}
		if _, duplicate := r.bodies.files[part.File]; duplicate {
			return nil, errInvalidProjection
		}
		r.bodies.files[part.File] = r.buf.String()
	case part.Session != "":
		if r.bodies.messages == nil {
			r.bodies.messages = make(map[string][]contracts.Message)
		}
		for _, line := range bytes.Split(bytes.TrimSuffix(r.buf.Bytes(), []byte{'\n'}), []byte{'\n'}) {
			var message contracts.Message
			if err := json.Unmarshal(line, &message); err != nil {
				return nil, err
			}
			if message.SessionID != "" && message.SessionID != part.Session {
				return nil, errInvalidProjection
			}
			r.bodies.messages[part.Session] = append(r.bodies.messages[part.Session], message)
		}
	default:
		return r.buf.Bytes(), nil
	}
	r.buf.Reset()
	return nil, nil
}

func (b projectionBodies) restoreFiles(files, previous []contracts.File) error {
	held := make(map[string]contracts.File)
	for _, f := range previous {
		if f.Content != "" {
			held[f.ID] = f
		}
	}
	remaining := len(b.files)
	empty := contracts.FileVersion(nil)
	for i := range files {
		f := &files[i]
		if content, ok := b.files[f.ID]; ok {
			if !f.Loaded || f.Version != contracts.FileVersion([]byte(content)) {
				return fmt.Errorf("remote file version mismatch: %s", f.ID)
			}
			f.Content = content
			remaining--
		} else if prior, ok := held[f.ID]; ok && f.Loaded && f.Kind == "file" && f.Version == prior.Version {
			f.Content = prior.Content
		} else if f.Loaded && f.Kind == "file" && f.Content == "" && f.Version != empty {
			return fmt.Errorf("remote file content missing: %s", f.ID)
		}
	}
	if remaining != 0 {
		return errInvalidProjection
	}
	return nil
}

func (b projectionBodies) restore(s *contracts.Snapshot, previous []contracts.File) error {
	if err := b.restoreFiles(s.Files, previous); err != nil {
		return err
	}
	return b.restoreSections(s)
}

func (b projectionBodies) restoreSections(s *contracts.Snapshot) error {
	if len(b.changes) != 0 {
		if err := b.restoreChanges(s.Changes); err != nil {
			return err
		}
	}
	for id, messages := range b.messages {
		if prefix, ok := s.Messages[id]; !ok || len(prefix) != 0 {
			return errInvalidProjection
		}
		s.Messages[id] = make([]contracts.Message, len(messages))
		for i := range messages {
			s.Messages[id][i] = messages[i].Clone()
		}
	}
	return nil
}

type projectionPatch struct {
	*wire.PatchSet
	bodies projectionBodies
	files  bool
}

func (p *projectionPatch) ApplyTo(dst *contracts.Snapshot) (bool, error) {
	next := *dst
	if p.files {
		next.Files = slices.Clone(dst.Files)
		for i := range next.Files {
			next.Files[i].Content = ""
		}
	}
	applied, err := p.PatchSet.ApplyTo(&next)
	if err != nil || !applied {
		return false, err
	}
	if p.files {
		if err := p.bodies.restoreFiles(next.Files, dst.Files); err != nil {
			return false, err
		}
	}
	if err := p.bodies.restoreSections(&next); err != nil {
		return false, err
	}
	*dst = next
	return true, nil
}

func (b projectionBodies) event(frame wire.Frame, cached []contracts.File) (contracts.Event, error) {
	event := frame.Native()
	if event.Snapshot != nil {
		return event, b.restore(event.Snapshot, cached)
	}
	if event.Message != nil && frame.Patch == nil && len(b.changes) != 0 {
		changes := messageChanges(event.Message)
		if err := b.restoreChanges(changes); err != nil {
			return contracts.Event{}, err
		}
		event.Message = withMessageChanges(event.Message, changes)
		b.changes = nil
	}
	if frame.Patch != nil {
		files := frame.Patch.Replaces(contracts.DomainFiles) || slices.ContainsFunc(frame.Patch.Ops, func(op wire.PatchOp) bool {
			return op.Domain == contracts.DomainFiles
		})
		if !files && len(b.files) != 0 ||
			!frame.Patch.Replaces(contracts.DomainMessages) && len(b.messages) != 0 ||
			!frame.Patch.Replaces(contracts.DomainChanges) && len(b.changes) != 0 {
			return contracts.Event{}, errInvalidProjection
		}
		if files || len(b.messages) > 0 || len(b.changes) > 0 {
			event.Update = &projectionPatch{PatchSet: frame.Patch, bodies: b, files: files}
			return event, nil
		}
	}
	if len(b.files) != 0 || len(b.messages) != 0 || len(b.changes) != 0 {
		return contracts.Event{}, errInvalidProjection
	}
	return event, nil
}
