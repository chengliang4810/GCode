package appinfo

import "runtime/debug"

// MetaFromBuildInfo fills version and commit from the binary's own build
// metadata. A `go run` development build has no VCS stamp, so both stay empty
// instead of inventing a version.
func MetaFromBuildInfo() (version, commit string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", ""
	}
	version = info.Main.Version
	if version == "(devel)" {
		version = ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			commit = setting.Value
		}
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return version, commit
}
