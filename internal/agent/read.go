package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"gcode/internal/model"
)

const (
	maxToolLines = 2000
	maxToolBytes = 50 * 1024
)

type readTool struct {
	versions   *fileVersions
	openOutput func(context.Context) (io.WriteCloser, string, error)
}

func (readTool) Definition() model.Tool {
	return toolDefinition("read", "Read UTF-8 text or an image. Text is limited to 2,000 lines or 50 KiB.", map[string]any{
		"path":   map[string]any{"type": "string", "minLength": 1},
		"offset": map[string]any{"type": "integer", "minimum": 1, "description": "First line (1-based)"},
		"limit":  map[string]any{"type": "integer", "minimum": 1, "description": "Number of lines"},
	}, "path")
}

func (readTool) Concurrent() bool { return true }

func toolPath(cwd, path string, existing bool) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("path is required")
	}
	if strings.HasPrefix(path, "file://") {
		u, err := url.Parse(path)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", errors.New("expected a local file URL")
		}
		path = u.Path
		if runtime.GOOS == "windows" && len(path) > 2 && path[2] == ':' {
			path = strings.TrimPrefix(path, "/")
		}
		if !filepath.IsAbs(path) {
			return "", errors.New("file URL requires an absolute path")
		}
	}
	if path == "~" || strings.HasPrefix(filepath.ToSlash(path), "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cwd, path = home, strings.TrimPrefix(filepath.ToSlash(path[1:]), "/")
	}
	if filepath.IsAbs(path) {
		cwd = ""
	} else if cwd == "" {
		return "", errors.New("relative paths require a working directory")
	}
	if existing {
		path = existingSpelling(cwd, path)
	}
	return filepath.Abs(filepath.Join(cwd, path))
}

var screenshotTime = regexp.MustCompile(`(?i) (am|pm)\.`)

func existingSpelling(cwd, path string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Zs, r) {
			return ' '
		}
		return r
	}, path)
	seen := map[string]bool{}
	for _, base := range []string{path, plain} {
		decomposed := norm.NFD.String(base)
		for _, candidate := range []string{
			base, screenshotTime.ReplaceAllString(base, "\u202f$1."), decomposed,
			strings.ReplaceAll(base, "'", "’"), strings.ReplaceAll(decomposed, "'", "’"),
		} {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			if _, err := os.Lstat(filepath.Join(cwd, candidate)); !errors.Is(err, os.ErrNotExist) {
				return candidate
			}
		}
	}
	return path
}

func (t readTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		Path   string `json:"path"`
		Offset *int   `json:"offset"`
		Limit  *int   `json:"limit"`
	}
	if err := decodeToolInput(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	offset, limit := 1, math.MaxInt
	if args.Offset != nil {
		offset = *args.Offset
	}
	if args.Limit != nil {
		limit = *args.Limit
	}
	if offset < 1 || limit < 1 {
		return model.ToolOutput{}, errors.New("offset and limit must be positive")
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	path, err := toolPath(cwd, args.Path, true)
	if err != nil {
		return model.ToolOutput{}, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		t.versions.forget(path)
	}
	if err != nil {
		return model.ToolOutput{}, err
	}
	if !info.Mode().IsRegular() {
		return model.ToolOutput{}, errors.New("read requires a regular file; use rg --files in shell to find files")
	}
	file, err := os.Open(path)
	if err != nil {
		return model.ToolOutput{}, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return model.ToolOutput{}, err
	}
	if !info.Mode().IsRegular() {
		return model.ToolOutput{}, errors.New("read requires a regular file")
	}
	digest := sha256.New()
	reader := bufio.NewReaderSize(io.TeeReader(file, digest), maxToolBytes+2)
	header, err := reader.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return model.ToolOutput{}, err
	}
	mime := http.DetectContentType(header)
	if strings.HasPrefix(mime, "image/") || hasImageExtension(path) {
		if args.Offset != nil || args.Limit != nil {
			return model.ToolOutput{}, errors.New("offset and limit apply only to text")
		}
		return readImage(ctx, reader, info.Size(), path)
	}
	if bytes.HasPrefix(header, []byte("%PDF-")) || bytes.IndexByte(header, 0) >= 0 {
		return model.ToolOutput{}, errors.New("unsupported binary file; read accepts UTF-8 text or supported images")
	}
	selected := boundedOutput{ctx: ctx, openOutput: t.openOutput}
	var page readCoverage
	result, err := page.readText(ctx, reader, path, offset, limit, &selected)
	if err = errors.Join(err, selected.Close()); err != nil {
		return model.ToolOutput{}, err
	}
	if info.Size() <= fileMutationLimit {
		t.versions.record(path, [sha256.Size]byte(digest.Sum(nil)), offset, page.shown, page.total)
	}
	result.OutputFile = selected.OutputPath()
	return result, nil
}

func hasImageExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".heic", ".avif", ".ico":
		return true
	}
	return false
}

type readCoverage struct{ shown, total int }

func (page *readCoverage) readText(ctx context.Context, r *bufio.Reader, path string, offset, limit int, output *boundedOutput) (model.ToolOutput, error) {
	var body strings.Builder
	digest := sha256.New()
	var total, shown, fragment, oversized int
	var cut bool
	for {
		if err := ctx.Err(); err != nil {
			return model.ToolOutput{}, err
		}
		part, err := r.ReadSlice('\n')
		index := total + 1 - offset
		selected := index >= 0 && index < limit
		if selected && output.openOutput != nil {
			chunk := part
			if index == limit-1 {
				chunk = bytes.TrimSuffix(chunk, []byte{'\n'})
			}
			digest.Write(chunk)
			if _, writeErr := output.Write(chunk); writeErr != nil {
				return model.ToolOutput{}, writeErr
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			fragment += len(part)
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return model.ToolOutput{}, err
		}
		total++
		line := bytes.TrimSuffix(part, []byte{'\n'})
		size := fragment + len(line)
		if selected && !cut {
			extra := 0
			if shown > 0 {
				extra = 1
			}
			trailingNewline := size == 0 && (err == io.EOF || index == limit-1)
			switch {
			case shown >= maxToolLines && !trailingNewline:
				cut = true
			case size+extra+body.Len() > maxToolBytes:
				cut = true
				if shown == 0 {
					oversized = size
				}
			case !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0:
				return model.ToolOutput{}, errors.New("file is not UTF-8 text")
			default:
				if shown > 0 {
					body.WriteByte('\n')
				}
				body.Write(line)
				shown++
			}
		}
		fragment = 0
		if err != nil {
			break
		}
		if index == limit-1 || (cut && output.openOutput == nil) {
			remaining, err := countRemainingLines(ctx, r)
			if err != nil {
				return model.ToolOutput{}, err
			}
			total += remaining
			break
		}
	}
	if offset > total {
		return model.ToolOutput{}, fmt.Errorf("offset %d exceeds file length (%d lines)", offset, total)
	}
	page.shown, page.total = shown, total
	content := body.String()
	text := readPage(content, offset, shown, total)
	if oversized > 0 {
		text = fmt.Sprintf("[Line %d is %d bytes, exceeding 50 KiB. Use shell to read a smaller range.]", offset, oversized)
	} else if toolTextTooLarge(text) {
		// A continuation hint can put an exact-size page over the generic preview limit.
		if err := output.preserve(); err != nil {
			return model.ToolOutput{}, err
		}
	}
	var key string
	if output.stream != nil {
		key = hex.EncodeToString(digest.Sum(nil))
	}
	return model.ToolOutput{Text: text, ContentHash: key, Data: map[string]any{"type": "text", "file": map[string]any{
		"filePath": path, "content": content, "numLines": shown, "startLine": offset, "totalLines": total,
	}}}, nil
}

func countRemainingLines(ctx context.Context, r *bufio.Reader) (int, error) {
	lines := 1 // The last selected newline starts a line even at EOF.
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		chunk, err := r.Peek(r.Size())
		lines += bytes.Count(chunk, []byte{'\n'})
		if err == io.EOF {
			return lines, nil
		}
		if err != nil {
			return 0, err
		}
		r.Discard(len(chunk))
	}
}

func readPage(content string, offset, shown, total int) string {
	if last := offset + shown - 1; last < total {
		return content + fmt.Sprintf("\n\n[Showing lines %d-%d of %d. Use offset=%d to continue.]", offset, last, total, last+1)
	}
	return content
}
