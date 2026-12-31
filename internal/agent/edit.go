package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"gcode/internal/model"
)

type editTool struct{ versions *fileVersions }

type textEdit struct {
	OldText    string  `json:"oldText"`
	NewText    *string `json:"newText"`
	ReplaceAll bool    `json:"replace_all"`
}

func (editTool) Definition() model.Tool {
	edit := objectSchema(map[string]any{
		"oldText":     map[string]any{"type": "string", "minLength": 1, "description": "Use a short, unique match unless replace_all is true."},
		"newText":     map[string]any{"type": "string"},
		"replace_all": map[string]any{"type": "boolean", "description": "Replace all exact matches."},
	}, "oldText", "newText")
	return toolDefinition("edit", "Edit parts of a file. Read the relevant lines first and batch changes to the same file in one call.", map[string]any{
		"path":  map[string]any{"type": "string", "minLength": 1},
		"edits": map[string]any{"type": "array", "items": edit, "minItems": 1},
	}, "path", "edits")
}

func (editTool) Concurrent() bool { return false }

func (t editTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	var input struct {
		Path  string     `json:"path"`
		Edits []textEdit `json:"edits"`
	}
	if err := decodeToolInput(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	if len(input.Edits) == 0 {
		return model.ToolOutput{}, errors.New("edits must contain at least one replacement")
	}
	for i, op := range input.Edits {
		if op.OldText == "" || op.NewText == nil {
			return model.ToolOutput{}, fmt.Errorf("edits[%d] requires nonempty oldText and a newText string", i)
		}
		if len(*op.NewText) > fileMutationLimit || strings.IndexByte(*op.NewText, 0) >= 0 {
			return model.ToolOutput{}, fmt.Errorf("edits[%d] requires UTF-8 replacement text up to 32 MiB", i)
		}
	}
	return t.versions.mutateFile(ctx, cwd, input.Path, nil, input.Edits)
}

func lineFeeds(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func fuzzyRune(r rune) rune {
	switch {
	case r >= 0x2018 && r <= 0x201b:
		return '\''
	case r >= 0x201c && r <= 0x201f:
		return '"'
	case r >= 0x2010 && r <= 0x2015 || r == 0x2212:
		return '-'
	case unicode.Is(unicode.Zs, r):
		return ' '
	}
	return r
}

func fuzzyText(text string) string {
	normalized := strings.Map(fuzzyRune, norm.NFKC.String(text))
	var out strings.Builder
	for line := range strings.SplitAfterSeq(normalized, "\n") {
		out.WriteString(strings.TrimRightFunc(line, unicode.IsSpace))
		if strings.HasSuffix(line, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

type textReplacement struct {
	index, start, end int
	insert            string
	repeat            string
}

func applyTextEdits(ctx context.Context, original string, edits []textEdit) (string, []map[string]any, int, error) {
	const bom = "\ufeff"
	source := strings.TrimPrefix(original, bom)
	normalized := lineFeeds(source)
	var fuzzy string
	matches := make([]textReplacement, 0, len(edits))
	for i, op := range edits {
		if err := ctx.Err(); err != nil {
			return "", nil, 0, err
		}
		target := lineFeeds(op.OldText)
		start := strings.Index(normalized, target)
		if op.ReplaceAll {
			if start < 0 || target == "" {
				return "", nil, 0, fmt.Errorf("edits[%d] did not match exactly; read the file again", i)
			}
			matches = append(matches, textReplacement{i, start, start + len(target), lineFeeds(*op.NewText), target})
			continue
		}
		if fuzzy == "" {
			fuzzy = fuzzyText(normalized)
		}
		key := fuzzyText(target)
		if key != "" && strings.Count(fuzzy, key) > 1 {
			return "", nil, 0, fmt.Errorf("edits[%d] matches more than once; include unique context", i)
		}
		end := start + len(target)
		if start >= 0 {
			if strings.Contains(normalized[start+1:], target) {
				return "", nil, 0, fmt.Errorf("edits[%d] must match a unique block", i)
			}
		} else {
			at := strings.Index(fuzzy, key)
			if key == "" || at < 0 {
				return "", nil, 0, fmt.Errorf("edits[%d] did not match; read the file again", i)
			}
			if strings.Contains(fuzzy[at+1:], key) {
				return "", nil, 0, fmt.Errorf("edits[%d] must match a unique block", i)
			}
			start = fuzzyOffset(normalized, fuzzy, at)
			end = fuzzyOffset(normalized, fuzzy, at+len(key))
			if start < 0 || end <= start || fuzzyText(normalized[start:end]) != key {
				return "", nil, 0, fmt.Errorf("edits[%d] has no exact source boundaries; include more context", i)
			}
		}
		matches = append(matches, textReplacement{i, start, end, lineFeeds(*op.NewText), ""})
	}
	slices.SortFunc(matches, func(a, b textReplacement) int { return cmp.Compare(a.start, b.start) })
	updated, hunks, count, err := spliceFile(ctx, source, normalized, matches)
	if err != nil {
		return "", nil, 0, err
	}
	if updated == source {
		return "", nil, 0, errors.New("edits would not change the file")
	}
	if strings.HasPrefix(original, bom) {
		updated = bom + updated
	}
	return updated, hunks, count, nil
}

// Map only match boundaries back to the original bytes. A compatibility
// expansion (for example a ligature) cannot be edited one fragment at a time.
func fuzzyOffset(source, folded string, offset int) int {
	pos := 0
	for n := strings.Count(folded[:offset], "\n"); n > 0; n-- {
		pos = lineEnd(source, pos)
	}
	column := offset - (strings.LastIndexByte(folded[:offset], '\n') + 1)
	if column == 0 {
		return pos
	}
	var it norm.Iter
	it.InitString(norm.NFKC, source[pos:lineEnd(source, pos)])
	for !it.Done() {
		before := it.Pos()
		for _, r := range string(it.Next()) {
			column -= utf8.RuneLen(fuzzyRune(r))
		}
		if column == 0 && it.Pos() > before {
			return pos + it.Pos()
		}
		if column <= 0 {
			break
		}
	}
	return -1
}

func lineEnd(text string, position int) int {
	if at := strings.IndexByte(text[position:], '\n'); at >= 0 {
		return position + at + 1
	}
	return len(text)
}

// Keep only one pending occurrence per edit, even for a dense replace_all.
func nextReplacement(source string, edits []textReplacement) []textReplacement {
	op := edits[0]
	if op.repeat == "" {
		return edits[1:]
	}
	offset := strings.Index(source[op.end:], op.repeat)
	if offset < 0 {
		return edits[1:]
	}
	op.start = op.end + offset
	op.end = op.start + len(op.repeat)
	i := 0
	for i+1 < len(edits) && edits[i+1].start < op.start {
		edits[i] = edits[i+1]
		i++
	}
	edits[i] = op
	return edits
}

// Only CRLF changes byte offsets. Consume normalized positions in order.
func rawEditOffsets(source string) func(int) int {
	shift, next := 0, strings.Index(source, "\r\n")
	return func(at int) int {
		for next >= 0 && next < at+shift {
			shift++
			from := next + 2
			next = strings.Index(source[from:], "\r\n")
			if next >= 0 {
				next += from
			}
		}
		return at + shift
	}
}

func spliceFile(ctx context.Context, source, normalized string, edits []textReplacement) (string, []map[string]any, int, error) {
	toRaw := rawEditOffsets(source)
	hasCR := strings.ContainsRune(source, '\r')
	lastLF := strings.LastIndexByte(source, '\n')
	var output strings.Builder
	var patch []map[string]any
	oldLine, newLine, at := 1, 1, 0
	count, previous, previousEnd := 0, 0, 0
	for len(edits) > 0 {
		first := toRaw(edits[0].start)
		start := strings.LastIndexByte(source[:first], '\n') + 1
		skipped := source[at:start]
		output.WriteString(skipped)
		lines := strings.Count(skipped, "\n")
		oldLine += lines
		newLine += lines
		pos, end := start, lineEnd(source, first)
		var block strings.Builder
		push := func(text string) {
			if strings.HasPrefix(text, "\n") && strings.HasSuffix(block.String(), "\r") {
				block.WriteByte('\n')
			}
			block.WriteString(text)
		}
		for len(edits) > 0 {
			if err := ctx.Err(); err != nil {
				return "", nil, 0, err
			}
			op := edits[0]
			if op.start < previousEnd {
				return "", nil, 0, fmt.Errorf("edits[%d] and edits[%d] overlap", previous, op.index)
			}
			from := toRaw(op.start)
			if from >= end {
				break
			}
			previous, previousEnd = op.index, op.end
			edits = nextReplacement(normalized, edits)
			push(source[pos:from])
			insert := op.insert
			if hasCR && strings.Contains(insert, "\n") {
				newline := end - 1
				if source[newline] != '\n' {
					newline = lastLF
				}
				if newline < 0 {
					insert = strings.ReplaceAll(insert, "\n", "\r")
				} else if newline > 0 && source[newline-1] == '\r' {
					insert = strings.ReplaceAll(insert, "\n", "\r\n")
				}
			}
			if len(insert) > fileMutationLimit-output.Len()-block.Len() {
				return "", nil, 0, errors.New("output exceeds the 32 MiB file edit limit")
			}
			push(insert)
			pos = toRaw(op.end)
			if pos >= end {
				end = lineEnd(source, pos)
			}
			count++
		}
		push(source[pos:end])
		old, newBlock := source[start:end], block.String()
		if len(patch) < maxToolLines {
			patch = appendHunk(patch, old, newBlock, oldLine, newLine)
		} else {
			patch[len(patch)-1]["truncated"] = true
		}
		output.WriteString(newBlock)
		oldLine += strings.Count(old, "\n")
		newLine += strings.Count(newBlock, "\n")
		at = end
	}
	output.WriteString(source[at:])
	return output.String(), patch, count, nil
}

func appendHunk(hunks []map[string]any, before, after string, oldLine, newLine int) []map[string]any {
	if before == after {
		return hunks
	}
	for before != "" && after != "" {
		a, b := lineEnd(before, 0), lineEnd(after, 0)
		if before[:a] != after[:b] {
			break
		}
		before, after = before[a:], after[b:]
		oldLine++
		newLine++
	}
	for before != "" && after != "" {
		a := strings.LastIndexByte(before[:len(before)-1], '\n') + 1
		b := strings.LastIndexByte(after[:len(after)-1], '\n') + 1
		if before[a:] != after[b:] {
			break
		}
		before, after = before[:a], after[:b]
	}
	hunk := map[string]any{"oldStart": oldLine, "newStart": newLine}
	lines := []string{}
	remaining := maxToolBytes
	add := func(prefix, text string) int {
		if text == "" {
			return 0
		}
		for line := range strings.Lines(text) {
			remaining -= 1 + len(line)
			if len(lines) == maxToolLines || remaining < 0 {
				hunk["truncated"] = true
				break
			}
			lines = append(lines, prefix+strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"))
		}
		return 1 + strings.Count(strings.TrimSuffix(text, "\n"), "\n")
	}
	hunk["oldLines"] = add("-", before)
	hunk["newLines"] = add("+", after)
	hunk["lines"] = lines
	return append(hunks, hunk)
}
