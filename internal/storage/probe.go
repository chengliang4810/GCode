package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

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
	anchor, _, err := options.directories()
	return anchor, err
}

// ProbeReadOnly inspects the configuration entry described by Options. A missing
// configuration directory is reported as a problem rather than created.
func ProbeReadOnly(options Options) (Probe, error) {
	result := Probe{}
	anchor, err := ConfigDirectoryFor(options)
	if err != nil {
		return Probe{}, err
	}
	result.ConfigDirectory = anchor
	if err := noSymlinkParents(anchor); err != nil {
		result.Problems = append(result.Problems, err.Error())
		return result, nil
	}
	info, err := os.Lstat(anchor)
	switch {
	case errors.Is(err, os.ErrNotExist):
		result.Problems = append(result.Problems, "配置目录不存在（宿主从未在此启动）")
		return result, nil
	case err != nil:
		result.Problems = append(result.Problems, "无法读取配置目录: "+err.Error())
		return result, nil
	case !info.IsDir():
		result.Problems = append(result.Problems, "配置入口不是目录")
		return result, nil
	}
	result.ConfigExists = true
	if inUse, locked, lockErr := configLockHeld(anchor); lockErr != nil {
		result.Problems = append(result.Problems, "无法试探配置锁: "+lockErr.Error())
	} else {
		result.InUse = inUse
		if !locked {
			result.Problems = append(result.Problems, "配置目录缺少锁文件（不是由本程序初始化的目录）")
		}
	}
	data, err := readRegular(filepath.Join(anchor, locationFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		result.Problems = append(result.Problems, "缺少 location.json（不是由本程序初始化的目录）")
		return result, nil
	case err != nil:
		result.Problems = append(result.Problems, "无法读取 location.json: "+err.Error())
		return result, nil
	}
	var version struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &version); err != nil {
		result.Problems = append(result.Problems, "location.json 不是合法 JSON: "+err.Error())
		return result, nil
	}
	result.LocationVersion = version.Version
	if version.Version != locationVersion {
		result.Problems = append(result.Problems, fmt.Sprintf("location.json 版本 %d 不受支持（当前 %d）", version.Version, locationVersion))
		return result, nil
	}
	var located location
	if err := decodeJSON(data, &located); err != nil {
		result.Problems = append(result.Problems, "无法解析 location.json: "+err.Error())
		return result, nil
	}
	if err := validateLocation(located, anchor); err != nil {
		result.Problems = append(result.Problems, err.Error())
		return result, nil
	}
	result.RootCount = len(located.Roots)
	result.ActiveRootID = located.ActiveRootID
	result.PendingRootID = located.PendingRootID
	for _, root := range located.Roots {
		if root.ID != located.ActiveRootID {
			continue
		}
		result.ActiveRootDirectory = root.Directory
		if err := verifyRoot(root); err != nil {
			result.Problems = append(result.Problems, err.Error())
		} else {
			result.ActiveRootAvailable = true
		}
	}
	for _, name := range CredentialFiles() {
		if issue := credentialIssue(anchor, name); issue != nil {
			result.Problems = append(result.Problems, fmt.Sprintf("%s: %s", name, issue))
		}
	}
	return result, nil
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

func CredentialFiles() []string {
	return []string{
		"credentials.json", "mcp-credentials.json", "connection.json",
		"host-signing-key.json", "devices.json", "tls/tls-key.pem",
		"pairing-code", "remote-access.json", "local-sharing.json",
	}
}

func credentialIssue(anchor, name string) error {
	path := filepath.Join(anchor, name)
	if parent := filepath.Dir(path); parent != anchor {
		if err := noSymlinkParents(parent); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("凭据必须是普通文件")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("凭据只允许文件所有者访问")
	}
	return nil
}

func (p Probe) ProblemText() string {
	return strings.Join(p.Problems, "；")
}
