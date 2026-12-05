package main

import (
	"net/url"
	"strings"
)

// hostFileLink recognizes host paths without using the phone's OS path rules.
// The host still resolves and authorizes the result before reading anything.
func hostFileLink(target string) (string, bool) {
	if strings.HasPrefix(strings.ToLower(target), "file:") {
		u, err := url.Parse(target)
		if err != nil || u.Opaque != "" || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
			return "", false
		}
		target = u.Path
		if len(target) > 3 && target[0] == '/' && target[2] == ':' {
			target = target[1:]
		}
	}
	if strings.ContainsRune(target, 0) || strings.HasPrefix(target, "//") || strings.HasPrefix(target, `\\`) {
		return "", false
	}
	if strings.HasPrefix(target, "/") {
		return target, true
	}
	if len(target) >= 3 && ((target[0] >= 'A' && target[0] <= 'Z') || (target[0] >= 'a' && target[0] <= 'z')) && target[1] == ':' && (target[2] == '/' || target[2] == '\\') {
		return target, true
	}
	return "", false
}
