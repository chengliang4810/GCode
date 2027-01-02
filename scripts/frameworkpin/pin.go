// Package frameworkpin verifies the only permitted local framework replacement.
package frameworkpin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"gcode/internal/appinfo"
	"gcode/internal/processutil"
)

const (
	ModulePath      = "github.com/egoist/mygo"
	UpstreamVersion = appinfo.FrameworkVersion
	Revision        = appinfo.FrameworkRevision
	Replacement     = "./third_party/mygo"
	UpstreamSum     = "h1:oETA0KMQhWFNGQ+iAfmQrbnWRAru7eUY9p2+iHohWOI="

	stampPackage = "gcode/internal/appinfo"

	ExpectedTreeSHA256 = "7db71427ef640f3c7b72ccf95ea1c4db4aab082f132fe66e782a974fa2cdcbbb"
)

// patchChain lists the reviewed local patches in application order over
// the pinned upstream module.
var patchChain = []Patch{
	{Path: "patches/mygo-v1.0.0-beta.20-02-build-and-packaging.patch", SHA256: "f560afb9e1d49ded3cc2327383186c55cf6b24452fdc4d14c825f772e6923ec1"},
	{Path: "patches/mygo-v1.0.0-beta.20-04-inline-link-input.patch", SHA256: "7c5064815ed23988b979c59e62bcd8ceb8786ced022c596f2cd49b463550a5a3"},
	{Path: "patches/mygo-v1.0.0-beta.20-05-headless-e2e.patch", SHA256: "0bbbcb6f6af12d78fe645b6323adba149692220cb20de85d7bb249b85d1818ca"},
	{Path: "patches/mygo-v1.0.0-beta.20-06-loading-start.patch", SHA256: "47dd15a1b92b15ff9a41715dab264dc81c7d6568d54b89d3968632d2b8fea542"},
	{Path: "patches/mygo-v1.0.0-beta.20-08-microphone.patch", SHA256: "f190c8a3540d81857c4dd3cba121f4c96d5bfb377cdae8a0d0b2b498b30f9f4b"},
	{Path: "patches/mygo-v1.0.0-beta.20-09-attachment-names.patch", SHA256: "028d163f3347700f55e734530d1c97b176bd77c66399c010f61d927e85457889"},
	{Path: "patches/mygo-v1.0.0-beta.20-10-paste-command.patch", SHA256: "b23466caecc4fc09d9e053a1927df02cc824d156524105569af337267e4747e0"},
	{Path: "patches/mygo-v1.0.0-beta.20-11-compact-diff.patch", SHA256: "3f1fa54a05150afefa1127a51d2396168f24de1beeed27c0a0a7b0f31d3a0c42"},
	{Path: "patches/mygo-v1.0.0-beta.20-12-selection-escape.patch", SHA256: "402cc38f3fa17341585a028a8ecb6e6dcc4778691be6e8989e0d3bf1726c526f"},
	{Path: "patches/mygo-v1.0.0-beta.20-13-background-webview-capture.patch", SHA256: "2331c2eb5812b02488d5b34b453dc96de5de5d9eaaaf04f1ce25d0437a709b9a"},
	{Path: "patches/mygo-v1.0.0-beta.20-14-release-webview-environment.patch", SHA256: "f21f1325ee186f1998a281b03a715f525b4830fcb89ad942bb74e7ff4f31767e"},
	{Path: "patches/mygo-v1.0.0-beta.20-15-webview-clipping-input.patch", SHA256: "7e457c4209a4607048421ca7de990cf5f9a7b2a0080c023af0ade8bff8c3bcad"},
	{Path: "patches/mygo-v1.0.0-beta.20-16-signal-text-history.patch", SHA256: "2461d52658ea09d6d283a314e4c61a03ab19f78a4ede9f1e07f2c597e675254a"},
	{Path: "patches/mygo-v1.0.0-beta.20-17-updater-activity.patch", SHA256: "866ef91754b047a8281837b01983ef5363939242dd66414ba6477f4da9b72aaa"},
	{Path: "patches/mygo-v1.0.0-beta.20-18-markdown-math.patch", SHA256: "c7ca925aa70becb2e8a202a90ce0a3144ff20111073af692b411a854f31f5984"},
	{Path: "patches/mygo-v1.0.0-beta.20-19-markdown-quote.patch", SHA256: "42e97ff8dbea2225d5f4eb203395bcdf57923820ee2df4464fde51bb85b8f223"},
}

type Patch struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type Lock struct {
	SchemaVersion   int     `json:"schemaVersion"`
	Module          string  `json:"module"`
	UpstreamVersion string  `json:"upstreamVersion"`
	UpstreamSum     string  `json:"upstreamSum"`
	Revision        string  `json:"revision"`
	SourceDir       string  `json:"sourceDir"`
	TreeSHA256      string  `json:"treeSha256"`
	FileCount       int     `json:"fileCount"`
	Patches         []Patch `json:"patches"`
}

// TreeHash hashes sorted relative UTF-8 paths and their content digests. Raw
// bytes are intentional: .gitattributes prevents source newline conversion.
func TreeHash(root string) (string, int, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("framework symlink is not permitted: %s", path)
		}
		if !entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("non-regular framework file: %s", path)
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, path := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return "", 0, err
		}
		digest := sha256.Sum256(data)
		fmt.Fprintf(h, "%s\x00%x\n", path, digest)
	}
	return hex.EncodeToString(h.Sum(nil)), len(paths), nil
}

// VerifySource checks the lock, all framework bytes, patch files and the actual
// module selected by Go. It does not accept an arbitrary replace or go.work.
func VerifySource(root string) (Lock, error) {
	var lock Lock
	data, err := os.ReadFile(filepath.Join(root, "third_party", "mygo.lock.json"))
	if err != nil {
		return lock, err
	}
	if err = json.Unmarshal(data, &lock); err != nil {
		return lock, err
	}
	if lock.SchemaVersion != 1 || lock.Module != ModulePath || lock.UpstreamVersion != UpstreamVersion || lock.UpstreamSum != UpstreamSum || lock.Revision != Revision || lock.SourceDir != "third_party/mygo" || lock.TreeSHA256 != ExpectedTreeSHA256 {
		return lock, fmt.Errorf("unexpected framework lock identity")
	}
	wantPatches := patchChain
	if len(lock.Patches) != len(wantPatches) {
		return lock, fmt.Errorf("unexpected framework patch list")
	}
	for i, patch := range lock.Patches {
		if patch != wantPatches[i] {
			return lock, fmt.Errorf("unexpected framework patch identity: %s", patch.Path)
		}
	}
	for _, patch := range lock.Patches {
		bytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(patch.Path)))
		if err != nil {
			return lock, err
		}
		digest := sha256.Sum256(bytes)
		if hex.EncodeToString(digest[:]) != patch.SHA256 {
			return lock, fmt.Errorf("framework patch checksum mismatch: %s", patch.Path)
		}
	}
	digest, count, err := TreeHash(filepath.Join(root, lock.SourceDir))
	if err != nil {
		return lock, err
	}
	if digest != lock.TreeSHA256 || count != lock.FileCount {
		return lock, fmt.Errorf("framework source fingerprint mismatch: %s (%d files)", digest, count)
	}
	var module struct {
		Path    string
		Version string
		Replace *struct{ Path, Version, Dir string }
	}
	cmd := exec.Command("go", "list", "-m", "-json", ModulePath)
	processutil.HideConsole(cmd)
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		return lock, fmt.Errorf("resolve framework module: %w", err)
	}
	if err = json.Unmarshal(output, &module); err != nil {
		return lock, err
	}
	if module.Path != ModulePath || module.Version != UpstreamVersion || module.Replace == nil || filepath.ToSlash(module.Replace.Path) != Replacement || module.Replace.Version != "" {
		return lock, fmt.Errorf("framework must use %s %s => %s", ModulePath, UpstreamVersion, Replacement)
	}
	want, err := filepath.Abs(filepath.Join(root, lock.SourceDir))
	if err != nil {
		return lock, err
	}
	if filepath.Clean(module.Replace.Dir) != filepath.Clean(want) {
		return lock, fmt.Errorf("unexpected framework replacement directory: %s", module.Replace.Dir)
	}
	return lock, nil
}

func LinkerFlags(lock Lock) string {
	return "-X " + strings.Join(linkerAssignments(lock), " -X ")
}

func linkerAssignments(lock Lock) []string {
	return []string{
		stampPackage + ".sourcePatchRevision=" + lock.Revision,
		stampPackage + ".sourcePatchSHA256=" + lock.TreeSHA256,
		stampPackage + ".sourcePatchIdentity=" + BinaryStamp(lock),
	}
}

func BinaryStamp(lock Lock) string {
	return appinfo.SourcePatch{
		UpstreamVersion: UpstreamVersion,
		Revision:        lock.Revision,
		SourceSHA256:    lock.TreeSHA256,
	}.BinaryStamp()
}

// VerifyBinaryStamp works with -trimpath builds, which omit -ldflags from Go
// build settings. GCode's init validation retains the stamped variable.
// Pass one PE or Mach-O slice at a time, including for a Universal application.
func VerifyBinaryStamp(binary []byte, lock Lock) error {
	if bytes.Count(binary, []byte(BinaryStamp(lock))) != 1 {
		return fmt.Errorf("missing or duplicated framework binary fingerprint")
	}
	return nil
}

// VerifyBuildInfo requires the exact Go version and framework replacement and
// validates linker settings when Go retains them. Also call VerifyBinaryStamp:
// -trimpath omits those settings, while the fingerprint remains in the executable.
func VerifyBuildInfo(info *debug.BuildInfo, lock Lock) error {
	if info.GoVersion != "go1.27.5" {
		return fmt.Errorf("unexpected Go version: %s", info.GoVersion)
	}
	found := false
	for _, dep := range info.Deps {
		if dep.Path != ModulePath {
			continue
		}
		found = true
		if dep.Version != UpstreamVersion || dep.Replace == nil || filepath.ToSlash(dep.Replace.Path) != Replacement || dep.Replace.Version != "(devel)" {
			return fmt.Errorf("binary does not use the pinned patched MyGo replacement")
		}
	}
	if !found {
		return fmt.Errorf("binary has no MyGo build metadata")
	}
	var ldflags string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "-ldflags":
			ldflags = setting.Value
		case "-tags":
			for _, tag := range strings.Fields(strings.ReplaceAll(setting.Value, ",", " ")) {
				if tag == "e2e" || tag == "framegate" {
					return fmt.Errorf("release includes test build tag %q", tag)
				}
			}
		}
	}
	if ldflags == "" {
		return nil
	}
	for _, value := range linkerAssignments(lock) {
		key := strings.SplitN(value, "=", 2)[0] + "="
		found := false
		fields := strings.Fields(ldflags)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "-X" && fields[i+1] == value {
				found = true
			}
		}
		if !found || strings.Count(ldflags, key) != 1 {
			return fmt.Errorf("missing or ambiguous framework release stamp: %s", key)
		}
	}
	return nil
}
