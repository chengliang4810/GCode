package session

import (
	"strings"
	"sync"
)

var osVersion = sync.OnceValue(func() string {
	if version := strings.TrimSpace(readOSVersion()); version != "" {
		return version
	}
	return "unknown"
})
