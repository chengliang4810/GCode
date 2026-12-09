package main

import (
	"strings"

	"gcode/internal/linktarget"
)

// hostFileLink removes source positions before a path is sent to the host.
func hostFileLink(raw string) (string, bool) {
	const localFile = "file://localhost/"
	if strings.HasPrefix(strings.ToLower(raw), localFile) {
		raw = "file:///" + raw[len(localFile):]
	}
	target, err := linktarget.Parse(raw)
	if err != nil || target.Kind != linktarget.File {
		return "", false
	}
	if !target.IsAbsoluteFile() && target.Line == 0 {
		return "", false
	}
	return target.Path, true
}
