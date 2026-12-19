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

	"golang.org/x/text/unicode/norm"

	"gcode/internal/model"
)

type editTool struct{}

type textEdit struct {
	OldText string  `json:"oldText"`
	NewText *string `json:"newText"`
}

func (editTool) Definition() model.Tool {
	edit := objectSchema(map[string]any{
		"oldText": map[string]any{"type": "string", "minLength": 1},
		"newText": map[string]any{"type": "string"},
	}, "oldText", "newText")
	return toolDefinition("edit", "Replace unique, non-overlapping text blocks in the original workspace file.", map[string]any{
		"path":  map[string]any{"type": "string", "minLength": 1},
		"edits": map[string]any{"type": "array", "items": edit, "minItems": 1},
	}, "path", "edits")
}

func (editTool) Concurrent() bool { return false }

func (editTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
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
	return mutateFile(ctx, cwd, input.Path, nil, input.Edits)
}

func lineFeeds(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func fuzzyText(text string) string {
	normalized := strings.Map(func(r rune) rune {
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
	}, norm.NFKC.String(text))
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
}

func applyTextEdits(ctx context.Context, original string, edits []textEdit) (string, []map[string]any, error) {
	const bom = "\ufeff"
	source := strings.TrimPrefix(original, bom)
	normalized := lineFeeds(source)
	fuzzy := fuzzyText(normalized)
	approximate := false
	for _, op := range edits {
		if !strings.Contains(normalized, lineFeeds(op.OldText)) {
			approximate = true
			break
		}
	}
	base := normalized
	if approximate {
		base = fuzzy
	}
	matches := make([]textReplacement, 0, len(edits))
	for i, op := range edits {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		target := lineFeeds(op.OldText)
		key := fuzzyText(target)
		if key != "" && strings.Count(fuzzy, key) > 1 {
			return "", nil, fmt.Errorf("edits[%d] matches more than once; include unique context", i)
		}
		if approximate {
			target = key
		}
		start := strings.Index(base, target)
		if start < 0 || target == "" {
			return "", nil, fmt.Errorf("edits[%d] did not match; read the file again", i)
		}
		if strings.Contains(base[start+1:], target) {
			return "", nil, fmt.Errorf("edits[%d] must match a unique block", i)
		}
		matches = append(matches, textReplacement{i, start, start + len(target), lineFeeds(*op.NewText)})
	}
	slices.SortFunc(matches, func(a, b textReplacement) int { return cmp.Compare(a.start, b.start) })
	for i := 1; i < len(matches); i++ {
		if matches[i].start < matches[i-1].end {
			return "", nil, fmt.Errorf("edits[%d] and edits[%d] overlap", matches[i-1].index, matches[i].index)
		}
	}
	if approximate {
		matches = originalLineEdits(base, normalized, matches)
	}
	rawEdits(source, matches)
	updated, hunks := spliceFile(source, matches)
	if updated == source {
		return "", nil, errors.New("edits would not change the file")
	}
	if strings.HasPrefix(original, bom) {
		updated = bom + updated
	}
	return updated, hunks, nil
}

// Only lines touched by a fuzzy match are rewritten in normalized form.
func originalLineEdits(base, original string, edits []textReplacement) []textReplacement {
	var result []textReplacement
	at, raw := 0, 0
	advance := func(until int) int {
		for n := strings.Count(base[at:until], "\n"); n > 0; n-- {
			raw += strings.IndexByte(original[raw:], '\n') + 1
		}
		if until == len(base) && !strings.HasSuffix(base, "\n") {
			raw = len(original)
		}
		at = until
		return raw
	}
	for len(edits) > 0 {
		start := strings.LastIndexByte(base[:edits[0].start], '\n') + 1
		pos, end := start, edits[0].start+1
		var replacement strings.Builder
		for len(edits) > 0 && edits[0].start < end {
			op := edits[0]
			edits = edits[1:]
			replacement.WriteString(base[pos:op.start])
			replacement.WriteString(op.insert)
			pos = op.end
			end = pos
			if base[pos-1] != '\n' {
				end = lineEnd(base, pos)
			}
		}
		replacement.WriteString(base[pos:end])
		result = append(result, textReplacement{start: advance(start), end: advance(end), insert: replacement.String()})
	}
	return result
}

func lineEnd(text string, position int) int {
	if at := strings.IndexByte(text[position:], '\n'); at >= 0 {
		return position + at + 1
	}
	return len(text)
}

func rawEdits(original string, edits []textReplacement) {
	if !strings.ContainsRune(original, '\r') {
		return
	}
	// Only CRLF changes byte offsets during newline normalization.
	shift, next := 0, strings.Index(original, "\r\n")
	toRaw := func(at int) int {
		for next >= 0 && next < at+shift {
			shift++
			from := next + 2
			next = strings.Index(original[from:], "\r\n")
			if next >= 0 {
				next += from
			}
		}
		return at + shift
	}
	for i, op := range edits {
		op.start, op.end = toRaw(op.start), toRaw(op.end)
		newline := lineEnd(original, op.start) - 1
		if original[newline] != '\n' {
			newline = strings.LastIndexByte(original[:op.start], '\n')
		}
		if newline < 0 {
			op.insert = strings.ReplaceAll(op.insert, "\n", "\r")
		} else if newline > 0 && original[newline-1] == '\r' {
			op.insert = strings.ReplaceAll(op.insert, "\n", "\r\n")
		}
		edits[i] = op
	}
}

func spliceFile(source string, edits []textReplacement) (string, []map[string]any) {
	var output strings.Builder
	var patch []map[string]any
	oldLine, newLine, at := 1, 1, 0
	for len(edits) > 0 {
		start := strings.LastIndexByte(source[:edits[0].start], '\n') + 1
		skipped := source[at:start]
		output.WriteString(skipped)
		count := strings.Count(skipped, "\n")
		oldLine += count
		newLine += count
		pos, end := start, edits[0].start+1
		var block strings.Builder
		push := func(text string) {
			if strings.HasPrefix(text, "\n") && strings.HasSuffix(block.String(), "\r") {
				block.WriteByte('\n')
			}
			block.WriteString(text)
		}
		for len(edits) > 0 && edits[0].start < end {
			op := edits[0]
			edits = edits[1:]
			push(source[pos:op.start])
			push(op.insert)
			pos = op.end
			end = lineEnd(source, pos)
		}
		push(source[pos:end])
		old, newBlock := source[start:end], block.String()
		patch = appendHunk(patch, old, newBlock, oldLine, newLine)
		output.WriteString(newBlock)
		oldLine += strings.Count(old, "\n")
		newLine += strings.Count(newBlock, "\n")
		at = end
	}
	output.WriteString(source[at:])
	return output.String(), patch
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
