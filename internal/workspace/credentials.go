package workspace

import (
	"gcode/internal/resources"
	sessionstore "gcode/internal/session/store"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var credentialFiles = []string{
	"engine.json",
	sessionstore.StatisticsFile,
	"connection.json",
	"server.json",
	"settings.json",
	"models.json",
	"credentials.json",
	"mcp.json",
	"mcp-credentials.json",
	"host-signing-key.json",
	"devices.json",
	"tls/tls-key.pem",
	"pairing-code",
	"remote-access.json",
	"local-sharing.json",
	resources.File,
}

func (e *Files) isCredentialFile(path string) bool {
	if projectCredential(path) {
		return true
	}
	return e.anyCredentialPath(func(candidate string) bool {
		return sameLinkedPath(candidate, path)
	})
}

func (e *Files) anyCredentialPath(match func(string) bool) bool {
	if e.config != "" {
		for _, name := range credentialFiles {
			if match(filepath.Join(e.config, name)) {
				return true
			}
		}
	}
	if paths := e.projects.Load(); paths != nil && slices.ContainsFunc(*paths, match) {
		return true
	}
	return slices.ContainsFunc(e.credentialPaths, match)
}

func projectCredential(path string) bool {
	if !strings.EqualFold(filepath.Base(filepath.Dir(path)), ".gcode") {
		return false
	}
	name := filepath.Base(path)
	return strings.EqualFold(name, "credentials.json") || strings.EqualFold(name, "mcp-credentials.json")
}
func (e *Files) IsCredential(opened os.FileInfo) bool {
	return e.anyCredentialPath(func(path string) bool {
		credential, err := os.Stat(path)
		return err == nil && os.SameFile(opened, credential)
	})
}

func (e *Files) credentialFiles() []os.FileInfo {
	entries := make([]os.FileInfo, 0, len(credentialFiles))
	e.anyCredentialPath(func(path string) bool {
		if info, err := os.Stat(path); err == nil {
			entries = append(entries, info)
		}
		return false
	})
	return entries
}

func (e *Files) protectedHandle(file *os.File, info os.FileInfo, credentials []os.FileInfo) bool {
	// Refresh the registered paths for hard links created during a search.
	if credentials == nil || checkFileSaveLinks(file, info) != nil {
		return e.IsCredential(info)
	}
	return slices.ContainsFunc(credentials, func(c os.FileInfo) bool { return os.SameFile(c, info) })
}
