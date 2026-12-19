package diagnostics

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const Hidden = "[redacted]"

var (
	privateField = regexp.MustCompile("(?i)^(?:authorization|proxy[-_]?authorization|cookie|set[-_]?cookie|x[-_]?api[-_]?key|api[-_]?key|password|passwd|secret|(?:access|refresh|auth|id|bearer)?[-_]?token|client[-_]?secret|private[-_]?key|signature|encrypted_content)$")
	credential   = regexp.MustCompile(`(?i)(\b(?:authorization|proxy-authorization|(?:[a-z0-9]+[_-])?(?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|token|password|passwd|secret|client[_-]?secret|signature))\s*["']?\s*[:=]\s*["']?(?:(?:bearer|basic)\s+)?)[^\s"',;&}\]]+`)
	token        = regexp.MustCompile(`(?i)\b(?:(?:Bearer|Basic)\s+[a-z0-9_.+/=-]{6,}|(?:sk-|github_pat_|gh[pousr]_|xox[baprs]-)[a-z0-9_.-]{10,}|eyJ[a-z0-9_-]{8,}\.[a-z0-9_-]+\.[a-z0-9_-]+)`)
	inlineMedia  = regexp.MustCompile(`(?i)data:[a-z0-9.+/-]+;base64,[a-z0-9/+=_-]+`)
	urlPassword  = regexp.MustCompile(`(://)[^/\s:@]+:[^/\s@]+@`)
	privateKey   = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)
)

type Redactor struct {
	known *strings.Replacer
}

func NewRedactor(secrets ...string) Redactor {
	var values []string
	for _, s := range secrets {
		if strings.TrimSpace(s) == "" {
			continue
		}
		values = append(values, s, url.QueryEscape(s), url.PathEscape(s))
		if encoded, err := json.Marshal(s); err == nil {
			values = append(values, string(encoded[1:len(encoded)-1]))
		}
	}
	slices.Sort(values)
	values = slices.Compact(values)
	slices.Reverse(values)
	pairs := make([]string, 0, 2*len(values))
	for _, s := range values {
		pairs = append(pairs, s, Hidden)
	}
	return Redactor{known: strings.NewReplacer(pairs...)}
}

func (r Redactor) Text(s string) string {
	if s == "" || s == Hidden {
		return s
	}
	if r.known != nil {
		s = r.known.Replace(s)
	}
	s = privateKey.ReplaceAllString(s, Hidden)
	s = credential.ReplaceAllString(s, "$1"+Hidden)
	s = token.ReplaceAllString(s, Hidden)
	s = urlPassword.ReplaceAllString(s, "$1"+Hidden+"@")
	return inlineMedia.ReplaceAllString(s, Hidden)
}

func (r Redactor) JSON(data []byte) []byte {
	return r.clean(data, false, nil)
}

func (r Redactor) clean(data []byte, hideContent bool, joined *strings.Builder) []byte {
	if !json.Valid(data) {
		return []byte(r.Text(string(data)))
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return []byte("null")
	}
	next, changed := r.visit(value, "", hideContent, joined)
	if !changed {
		return data
	}
	out, err := json.Marshal(next)
	if err != nil {
		return []byte("null")
	}
	return out
}

func (r Redactor) visit(value any, key string, hideContent bool, joined *strings.Builder) (any, bool) {
	changed := false
	switch v := value.(type) {
	case map[string]any:
		for name, child := range v {
			if privateField.MatchString(name) || (name == "data" && (v["type"] == "base64" || v["mime_type"] != nil)) {
				v[name] = Hidden
				changed = true
				continue
			}
			next, modified := r.visit(child, name, hideContent, joined)
			if modified {
				v[name] = next
				changed = true
			}
		}
	case []any:
		for i, item := range v {
			next, modified := r.visit(item, key, hideContent, joined)
			if modified {
				v[i] = next
				changed = true
			}
		}
	case string:
		switch key {
		case "text", "content", "reasoning", "reasoning_content", "delta", "thinking", "arguments", "partial_json":
			if hideContent && v != "" {
				return Hidden, true
			}
			if joined != nil {
				joined.WriteString(v)
			}
		}
		next := r.Text(v)
		return next, next != v
	}
	return value, changed
}

func (r Redactor) Stream(raw []byte) []byte {
	if json.Valid(raw) {
		return r.JSON(raw)
	}
	var joined strings.Builder
	clean := r.streamLines(raw, false, &joined)
	// A provider can split a credential between separate SSE delta events.
	if joined.Len() > 0 && r.Text(joined.String()) != joined.String() {
		return r.streamLines(raw, true, nil)
	}
	return clean
}

func (r Redactor) streamLines(raw []byte, hideContent bool, joined *strings.Builder) []byte {
	var out bytes.Buffer
	for line := range bytes.Lines(raw) {
		content := bytes.TrimRight(line, "\r\n")
		payload := bytes.TrimSpace(content)
		if bytes.HasPrefix(payload, []byte("data:")) {
			payload = bytes.TrimSpace(payload[len("data:"):])
		}
		if len(payload) > 0 {
			start := bytes.Index(line, payload)
			out.Write(line[:start])
			out.Write(r.clean(payload, hideContent, joined))
			line = line[start+len(payload):]
		}
		out.Write(line)
	}
	return out.Bytes()
}
