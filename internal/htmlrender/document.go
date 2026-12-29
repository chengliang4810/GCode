// Package htmlrender wraps a generated page in the same isolated frame on every client.
package htmlrender

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxBytes      = 512 << 10
	MinHeight     = 80
	MaxHeight     = 4096
	DefaultHeight = 360
	DefaultWidth  = 728
)

//go:embed frame.html
var frame string

func ClampHeight(height int) int {
	return min(MaxHeight, max(MinHeight, height))
}

// Title is also used for the running activity, before schema validation.
func Title(value string) string {
	if len(value) > 120*utf8.UTFMax || utf8.RuneCountInString(value) > 120 || strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && !unicode.IsSpace(r)
	}) >= 0 {
		return ""
	}
	return strings.Join(strings.Fields(value), " ")
}

func Validate(source string) error {
	if len(source) > MaxBytes {
		return errors.New("HTML exceeds 512 KiB")
	}
	if !utf8.ValidString(source) || strings.ContainsRune(source, 0) {
		return errors.New("expected UTF-8 HTML")
	}
	text := strings.TrimSpace(strings.TrimPrefix(source, "\uFEFF"))
	if !strings.HasPrefix(text, "<") || !strings.Contains(text, ">") {
		return errors.New("expected HTML markup with inline styles, scripts and data")
	}
	return nil
}

// Document keeps all generated markup out of the outer HTML parser. Only the
// sandboxed srcdoc receives it, even if it contains closing script or frame tags.
func Document(source string, dark bool) (string, error) {
	if err := Validate(source); err != nil {
		return "", err
	}
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	return strings.NewReplacer(
		"@@SCHEME@@", scheme,
		"@@MAX_HEIGHT@@", strconv.Itoa(MaxHeight),
		"@@SOURCE@@", base64.StdEncoding.EncodeToString([]byte(source)),
	).Replace(frame), nil
}

type Size struct {
	Height, Width, Overflow, Errors int
}

// ParseSize reads only the numeric layout report from the outer document.
func ParseSize(title string) (Size, bool) {
	raw, ok := strings.CutPrefix(title, "gcode-html:")
	if !ok || len(raw) > 32 {
		return Size{}, false
	}
	parts := strings.Split(raw, ":")
	if len(parts) != 4 {
		return Size{}, false
	}
	var size Size
	for i, dest := range []*int{&size.Height, &size.Width, &size.Overflow, &size.Errors} {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 || n > 1_000_000 {
			return Size{}, false
		}
		*dest = n
	}
	return size, size.Width > 0 && size.Height > 0
}
