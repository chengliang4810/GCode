package appinfo

import (
	"encoding/hex"
	"fmt"
)

const (
	FrameworkVersion  = "v1.0.0-beta.11"
	FrameworkRevision = "rcode-native-ui.45"
)

// SourcePatch identifies the MyGo source used to build GCode.
type SourcePatch struct {
	UpstreamVersion string
	Revision        string
	SourceSHA256    string
}

// The release linker records these values. Development builds omit the hash
// and stamp, which release verification requires.
var (
	sourcePatchRevision = FrameworkRevision
	sourcePatchSHA256   string
	sourcePatchIdentity string
)

// FrameworkPatch reports the MyGo version and patch used by this binary.
func FrameworkPatch() SourcePatch {
	return SourcePatch{
		UpstreamVersion: FrameworkVersion,
		Revision:        sourcePatchRevision,
		SourceSHA256:    sourcePatchSHA256,
	}
}

// BinaryStamp encodes the source identity embedded in a release executable.
func (p SourcePatch) BinaryStamp() string {
	return "RCODE_MYGO_PATCH[" + p.UpstreamVersion + "|" + p.Revision + "|" + p.SourceSHA256 + "]"
}

func init() {
	if sourcePatchRevision != FrameworkRevision {
		panic("gcode: unexpected MyGo patch revision: " + sourcePatchRevision)
	}
	if sourcePatchSHA256 != "" {
		decoded, err := hex.DecodeString(sourcePatchSHA256)
		if err != nil || len(decoded) != 32 {
			panic(fmt.Sprintf("gcode: invalid MyGo source fingerprint: %q", sourcePatchSHA256))
		}
	}
	if sourcePatchIdentity != "" && sourcePatchIdentity != FrameworkPatch().BinaryStamp() {
		panic("gcode: inconsistent MyGo release identity")
	}
}
