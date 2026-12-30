package session

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func readOSVersion() string {
	for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(data)) {
			if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				if name := strings.Trim(strings.TrimSpace(value), "'\""); name != "" {
					return name
				}
			}
		}
		break
	}
	var info unix.Utsname
	if err := unix.Uname(&info); err != nil {
		return ""
	}
	return "Linux " + unix.ByteSliceToString(info.Release[:])
}
