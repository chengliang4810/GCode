// Package storage's read-only probe answers "can this configuration entry serve?"
// without creating, migrating or locking anything. Keeping it separate from Open
// is deliberate: Open intentionally initialises missing files, and a verification
// command must never do that.
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ProbePrefixBudget bounds how much of a configuration file the fingerprint reads.
// A hostile or oversized file must not turn a health check into a disk scan.
const ProbePrefixBudget = 64 << 20

// Probe describes one configuration entry and its active data root as found on disk.
// Every field is a fact read without writing.
type Probe struct {
	ConfigDirectory     string   `json:"configDirectory"`
	ConfigExists        bool     `json:"configExists"`
	LocationVersion     int      `json:"locationVersion"`
	ActiveRootID        string   `json:"activeRootId"`
	ActiveRootDirectory string   `json:"activeRootDirectory"`
	ActiveRootAvailable bool     `json:"activeRootAvailable"`
	RootCount           int      `json:"rootCount"`
	PendingRootID       string   `json:"pendingRootId,omitempty"`
	TokenPresent        bool     `json:"tokenPresent"`
	TokenRestricted     bool     `json:"tokenRestricted"`
	InUse               bool     `json:"inUse"`
	Problems            []string `json:"problems,omitempty"`
}

// Healthy reports whether the entry can serve requests. An entry that another
// process holds open is healthy; the caller decides what that means for its probe.
func (p Probe) Healthy() bool { return len(p.Problems) == 0 }

// ConfigDirectoryFor resolves the fixed configuration entry the way Open would,
// without creating it. Callers that must stay read-only use this instead of
// letting Open initialise the directory.
func ConfigDirectoryFor(options Options) (string, error) {
	home := options.Home
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = userHome
	}
	if options.Directory == "" {
		return filepath.Abs(filepath.Join(home, ".gcode"))
	}
	return expand(options.Directory, home)
}

// ProbeReadOnly inspects the configuration entry described by Options. A missing
// configuration directory is reported as a problem rather than created.
func ProbeReadOnly(options Options) (Probe, error) {
	home := options.Home
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return Probe{}, err
		}
		home = userHome
	}
	ProbeResult := Probe{}
	anchor, err := filepath.Abs(filepath.Join(home, ".gcode"))
	if err != nil {
		return Probe{}, err
	}
	if options.Directory != "" {
		anchor, err = expand(options.Directory, home)
		if err != nil {
			return Probe{}, err
		}
	}
	ProbeResult.ConfigDirectory = anchor
	if err := noSymlinkParents(anchor); err != nil {
		ProbeResult.Problems = append(ProbeResult.Problems, err.Error())
		return ProbeResult, nil
	}
	info, err := os.Lstat(anchor)
	switch {
	case errors.Is(err, os.ErrNotExist):
		ProbeResult.Problems = append(ProbeResult.Problems, "配置目录不存在（宿主从未在此启动）")
		return ProbeResult, nil
	case err != nil:
		ProbeResult.Problems = append(ProbeResult.Problems, "无法读取配置目录: "+err.Error())
		return ProbeResult, nil
	case !info.IsDir():
		ProbeResult.Problems = append(ProbeResult.Problems, "配置入口不是目录")
		return ProbeResult, nil
	}
	ProbeResult.ConfigExists = true
	if inUse, locked, lockErr := configLockHeld(anchor); lockErr != nil {
		ProbeResult.Problems = append(ProbeResult.Problems, "无法试探配置锁: "+lockErr.Error())
	} else {
		ProbeResult.InUse = inUse
		if !locked {
			ProbeResult.Problems = append(ProbeResult.Problems, "配置目录缺少锁文件（不是由本程序初始化的目录）")
		}
	}
	data, err := readRegular(filepath.Join(anchor, locationFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		ProbeResult.Problems = append(ProbeResult.Problems, "缺少 location.json（不是由本程序初始化的目录）")
		return ProbeResult, nil
	case err != nil:
		ProbeResult.Problems = append(ProbeResult.Problems, "无法读取 location.json: "+err.Error())
		return ProbeResult, nil
	}
	var version struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &version); err != nil {
		ProbeResult.Problems = append(ProbeResult.Problems, "location.json 不是合法 JSON: "+err.Error())
		return ProbeResult, nil
	}
	ProbeResult.LocationVersion = version.Version
	if version.Version != locationVersion {
		ProbeResult.Problems = append(ProbeResult.Problems, fmt.Sprintf("location.json 版本 %d 不受支持（当前 %d）", version.Version, locationVersion))
		return ProbeResult, nil
	}
	var located location
	if err := decodeJSON(data, &located); err != nil {
		ProbeResult.Problems = append(ProbeResult.Problems, "无法解析 location.json: "+err.Error())
		return ProbeResult, nil
	}
	if err := validateLocation(located, anchor); err != nil {
		ProbeResult.Problems = append(ProbeResult.Problems, err.Error())
		return ProbeResult, nil
	}
	ProbeResult.RootCount = len(located.Roots)
	ProbeResult.ActiveRootID = located.ActiveRootID
	ProbeResult.PendingRootID = located.PendingRootID
	for _, root := range located.Roots {
		if root.ID != located.ActiveRootID {
			continue
		}
		ProbeResult.ActiveRootDirectory = root.Directory
		if err := verifyRoot(root); err != nil {
			ProbeResult.Problems = append(ProbeResult.Problems, err.Error())
		} else {
			ProbeResult.ActiveRootAvailable = true
		}
	}
	ProbeResult.TokenPresent, ProbeResult.TokenRestricted = tokenFacts(anchor)
	if ProbeResult.TokenPresent && !ProbeResult.TokenRestricted && runtime.GOOS != "windows" {
		ProbeResult.Problems = append(ProbeResult.Problems, "server.json 权限不是 0600")
	}
	return ProbeResult, nil
}

// configLockHeld tries to take the configuration lock without creating the file.
// Releasing it immediately keeps the probe side-effect free; a held lock means
// another process owns this entry right now.
func configLockHeld(anchor string) (held, exists bool, err error) {
	path := filepath.Join(anchor, configLockFile)
	if info, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
		return false, false, nil
	} else if statErr != nil {
		return false, false, statErr
	} else if !info.Mode().IsRegular() {
		return false, true, errors.New("锁文件不是普通文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return false, true, err
	}
	defer file.Close()
	if err := lockFile(file); err != nil {
		return true, true, nil
	}
	return false, true, nil
}

// tokenFacts reports whether a token file exists and whether it is restricted.
// The token value itself is never read here.
func tokenFacts(anchor string) (present, restricted bool) {
	path := filepath.Join(anchor, "server.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, false
	}
	if runtime.GOOS == "windows" {
		return true, true
	}
	return true, info.Mode().Perm()&0o077 == 0
}

// DirectoryFingerprint hashes every regular file below directory in path order.
// It is used to prove that a read-only command did not mutate the entry.
func DirectoryFingerprint(directory string) (fingerprint string, files int, err error) {
	entries := []string{}
	err = filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		// 锁文件只有独占标记、没有内容，而且在另一进程持锁时无法读取；
		// 指纹跳过它们，既不改语义，也避免把"被别人锁着"当成校验失败。
		if entry.IsDir() || !entry.Type().IsRegular() || strings.HasSuffix(entry.Name(), ".lock") {
			return nil
		}
		entries = append(entries, path)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(entries)
	combined := sha256.New()
	for _, path := range entries {
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return "", 0, err
		}
		content, err := os.Open(path)
		if err != nil {
			return "", 0, err
		}
		digest := sha256.New()
		limited := io.LimitReader(content, ProbePrefixBudget)
		if _, err := io.Copy(digest, limited); err != nil {
			_ = content.Close()
			return "", 0, err
		}
		if err := content.Close(); err != nil {
			return "", 0, err
		}
		fmt.Fprintf(combined, "%s\x00%s\n", filepath.ToSlash(relative), hex.EncodeToString(digest.Sum(nil)))
	}
	return hex.EncodeToString(combined.Sum(nil)), len(entries), nil
}

// ProbeProblems joins the probe's problems for one-line diagnostics.
func (p Probe) ProblemText() string {
	if len(p.Problems) == 0 {
		return ""
	}
	return strings.Join(p.Problems, "；")
}
