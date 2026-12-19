package resources

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

func parseArgs(text string) []string {
	var args []string
	for len(text) > 0 {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			break
		}
		arg := ""
		if text[0] == '\'' || text[0] == '"' {
			if quoted, rest, ok := quotedArg(text); ok {
				arg, text = quoted, rest
			}
		}
		if at := strings.IndexFunc(text, unicode.IsSpace); at >= 0 {
			arg += text[:at]
			text = text[at:]
		} else {
			arg += text
			text = ""
		}
		args = append(args, arg)
	}
	return args
}

func quotedArg(text string) (string, string, bool) {
	quote := text[0]
	var b strings.Builder
	for i := 1; i < len(text); i++ {
		if text[i] == quote {
			return b.String(), text[i+1:], true
		}
		if text[i] == '\\' && i+1 < len(text) && text[i+1] == quote {
			i++
		}
		b.WriteByte(text[i])
	}
	return "", text, false
}

var parameter = regexp.MustCompile(`\$\{(\d+|ARGUMENTS|@):-([^}]*)\}|\$\{@:(\d+)(?::(\d+))?\}|\$(ARGUMENTS|@|\d+)`)

func substitute(body string, args []string) string {
	all := strings.Join(args, " ")
	return parameter.ReplaceAllStringFunc(body, func(expression string) string {
		parts := parameter.FindStringSubmatch(expression)
		if parts[3] != "" {
			start, _ := strconv.Atoi(parts[3])
			start = min(max(start-1, 0), len(args))
			remaining := args[start:]
			if parts[4] != "" {
				count, _ := strconv.Atoi(parts[4])
				remaining = remaining[:min(count, len(remaining))]
			}
			return strings.Join(remaining, " ")
		}
		target := parts[1] + parts[5]
		var value string
		if target == "@" || target == "ARGUMENTS" {
			value = all
		} else if at, err := strconv.Atoi(target); err == nil && at > 0 && at <= len(args) {
			value = args[at-1]
		}
		if value == "" {
			return parts[2]
		}
		return value
	})
}
