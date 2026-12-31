package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"slices"
	"strconv"

	"gcode/internal/contracts"
)

// A short line costs much more as a DiffLine than in the source file. Page
// inside hunks, before marshaling, even when only one file changed.
const changePageLines = 4096

type changeBody struct {
	Before string `json:"before"`
	After  string `json:"after"`
	Counts []int  `json:"counts"`
	hunks  []hunkPages
}

type hunkPages struct {
	lines int
	pages [][]contracts.DiffLine
}

func largeChanges(changes []contracts.Change) bool {
	var text, lines int
	for _, c := range changes {
		text += len(c.OldContent) + len(c.NewContent)
		for _, h := range c.Hunks {
			lines += len(h.Lines)
		}
	}
	return text > partBytes || lines > changePageLines
}

// During a run, edit results travel in the tool blocks of message.changed.
// The order of non-nil diffs in the message is their order on the wire.
func messageChanges(m *contracts.Message) []contracts.Change {
	var changes []contracts.Change
	for _, block := range m.Blocks {
		if block.Tool != nil && block.Tool.Diff != nil {
			changes = append(changes, *block.Tool.Diff)
		}
	}
	return changes
}

func withMessageChanges(m *contracts.Message, changes []contracts.Change) *contracts.Message {
	out := *m
	out.Blocks = slices.Clone(m.Blocks)
	for i, block := range out.Blocks {
		if block.Tool != nil && block.Tool.Diff != nil {
			tool := *block.Tool
			tool.Diff = &changes[0]
			changes = changes[1:]
			out.Blocks[i].Tool = &tool
		}
	}
	return &out
}

// Match the workspace's common DiffLine layout byte-for-byte, including
// escaping, since the snapshot tag covers each page before Base64 encoding.
const (
	deletionPrefix = `{"kind":"deletion","text":`
	additionPrefix = `{"kind":"addition","text":`
	oldLineKey     = `,"oldLine":`
	newLineKey     = `,"newLine":`
)

type changePageEncoder struct {
	buf  []byte
	html bytes.Buffer
}

func (e *changePageEncoder) encode(lines []contracts.DiffLine) ([]byte, error) {
	dst := append(e.buf[:0], '[')
	for i := range lines {
		if i > 0 {
			dst = append(dst, ',')
		}
		line := &lines[i]
		switch line.Kind {
		case "deletion":
			dst = append(dst, deletionPrefix...)
		case "addition":
			dst = append(dst, additionPrefix...)
		default:
			return json.Marshal(lines)
		}
		var err error
		dst, err = jsontext.AppendQuote(dst, line.Text)
		if err != nil {
			return json.Marshal(lines)
		}
		dst = append(dst, oldLineKey...)
		dst = strconv.AppendInt(dst, int64(line.OldLine), 10)
		dst = append(dst, newLineKey...)
		dst = strconv.AppendInt(dst, int64(line.NewLine), 10)
		dst = append(dst, '}')
	}
	dst = append(dst, ']')
	e.buf = dst
	if bytes.IndexByte(dst, '<') >= 0 || bytes.IndexByte(dst, '>') >= 0 || bytes.IndexByte(dst, '&') >= 0 ||
		bytes.Contains(dst, []byte("\u2028")) || bytes.Contains(dst, []byte("\u2029")) {
		e.html.Reset()
		json.HTMLEscape(&e.html, dst)
		return e.html.Bytes(), nil
	}
	return dst, nil
}

func cutChangeLineNumber(data []byte, delim string) (int, []byte, bool) {
	digits, tail, found := bytes.Cut(data, []byte(delim))
	if !found || len(digits) == 0 || digits[0] < '0' || digits[0] > '9' || (len(digits) > 1 && digits[0] == '0') {
		return 0, nil, false
	}
	n, err := strconv.Atoi(string(digits))
	return n, tail, err == nil
}

// Accept only the exact layout above. Other JSON goes to encoding/json.
func decodeChangePage(data []byte, page []contracts.DiffLine) bool {
	var buf []byte
	sep := byte('[')
	for i := range page {
		if len(data) == 0 || data[0] != sep {
			return false
		}
		sep = ','
		data = data[1:]
		line := &page[i]
		switch {
		case bytes.HasPrefix(data, []byte(deletionPrefix)):
			line.Kind = "deletion"
			data = data[len(deletionPrefix):]
		case bytes.HasPrefix(data, []byte(additionPrefix)):
			line.Kind = "addition"
			data = data[len(additionPrefix):]
		default:
			return false
		}
		text, tail, ok := bytes.Cut(data, []byte(oldLineKey))
		if !ok {
			return false
		}
		var err error
		buf, err = jsontext.AppendUnquote(buf[:0], text)
		if err != nil {
			return false
		}
		line.Text = string(buf)
		line.OldLine, tail, ok = cutChangeLineNumber(tail, newLineKey)
		if !ok {
			return false
		}
		line.NewLine, data, ok = cutChangeLineNumber(tail, "}")
		if !ok {
			return false
		}
	}
	return len(data) == 1 && data[0] == ']'
}

func (w *projectionWriter) changes(changes []contracts.Change) error {
	var encoder changePageEncoder
	for i := range changes {
		c := &changes[i]
		body := changeBody{Before: c.OldContent, After: c.NewContent, Counts: make([]int, len(c.Hunks))}
		c.OldContent, c.NewContent = "", ""
		c.Hunks = slices.Clone(c.Hunks)
		for j, h := range c.Hunks {
			body.Counts[j] = len(h.Lines)
		}
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := w.item(projectionKey{Change: i + 1}, data); err != nil {
			return err
		}
		for j, h := range c.Hunks {
			c.Hunks[j].Lines = h.Lines[:0:0]
			for page := range slices.Chunk(h.Lines, changePageLines) {
				data, err := encoder.encode(page)
				if err != nil {
					return err
				}
				if err := w.item(projectionKey{Change: i + 1, Hunk: j + 1}, data); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *projectionBodies) acceptChange(key projectionKey, data []byte) error {
	if key.Hunk == 0 {
		if key.Change != len(b.changes)+1 {
			return errInvalidProjection
		}
		var body changeBody
		if err := json.Unmarshal(data, &body); err != nil {
			return err
		}
		body.hunks = make([]hunkPages, len(body.Counts))
		b.changes = append(b.changes, body)
		return nil
	}
	if key.Change != len(b.changes) {
		return errInvalidProjection
	}
	body := &b.changes[key.Change-1]
	if key.Hunk > len(body.Counts) {
		return errInvalidProjection
	}
	j := key.Hunk - 1
	h := &body.hunks[j]
	if body.Counts[j] <= h.lines {
		return errInvalidProjection
	}
	want := min(changePageLines, body.Counts[j]-h.lines)
	page := make([]contracts.DiffLine, want)
	if !decodeChangePage(data, page) {
		// A missing field must not inherit a partially decoded value.
		clear(page)
		if err := json.Unmarshal(data, &page); err != nil {
			return err
		}
	}
	if len(page) != want {
		return errInvalidProjection
	}
	h.pages = append(h.pages, page)
	h.lines += len(page)
	return nil
}

func (b projectionBodies) restoreChanges(changes []contracts.Change) error {
	if len(changes) != len(b.changes) {
		return errInvalidProjection
	}
	for i, body := range b.changes {
		c := &changes[i]
		if c.OldContent != "" || c.NewContent != "" || len(c.Hunks) != len(body.Counts) {
			return errInvalidProjection
		}
		c.OldContent, c.NewContent = body.Before, body.After
		for j, count := range body.Counts {
			h := &c.Hunks[j]
			if len(h.Lines) != 0 || body.hunks[j].lines != count {
				return errInvalidProjection
			}
			// The mirror and subscribers can apply the same patch independently.
			if count > 0 {
				h.Lines = slices.Concat(body.hunks[j].pages...)
			}
		}
	}
	return nil
}

// A change record ends in a single Base64 string. Decode into the reader's
// spare capacity without scanning that string twice as JSON.
func decodeChangePart(line, dst []byte) (projectionPart, bool) {
	var part projectionPart
	header, payload, ok := bytes.Cut(line, []byte(`,"data":"`))
	if !ok || !bytes.Contains(header, []byte(`,"change":`)) {
		return part, false
	}
	payload, ok = bytes.CutSuffix(payload, []byte(`"}`))
	// The Base64 decoder ignores CR and LF, which JSON strings cannot contain.
	if !ok || bytes.IndexByte(payload, '\r') >= 0 || bytes.IndexByte(payload, '\n') >= 0 {
		return part, false
	}
	if json.Unmarshal(append(slices.Clone(header), '}'), &part) != nil || part.Change == 0 {
		return part, false
	}
	data, err := base64.StdEncoding.AppendDecode(dst, payload)
	if err != nil {
		return part, false
	}
	part.Data = data
	return part, true
}
