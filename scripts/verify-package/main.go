// Verify-package checks release binary architectures, pinned Go/MyGo metadata,
// terminal native libraries, and records SHA-256 for every delivered file.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"gcode/scripts/distribution"
	"gcode/scripts/frameworkpin"
	"gcode/scripts/licenseresources"
)

type fileRecord struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type packageRecord struct {
	Target            string       `json:"target"`
	Executable        string       `json:"executable"`
	NativeLibrary     string       `json:"nativeLibrary"`
	Architectures     []string     `json:"architectures"`
	GoVersion         string       `json:"goVersion"`
	MyGoVersion       string       `json:"mygoVersion"`
	MyGoPatchRevision string       `json:"mygoPatchRevision"`
	MyGoSourceSHA256  string       `json:"mygoSourceSha256"`
	Files             []fileRecord `json:"files"`
	LicenseFiles      int          `json:"licenseFiles"`
}
type manifest struct {
	SchemaVersion int                 `json:"schemaVersion"`
	BuiltAt       string              `json:"builtAt"`
	GitCommit     string              `json:"gitCommit"`
	GitDirty      bool                `json:"gitDirty"`
	Packages      []packageRecord     `json:"packages"`
	Framework     frameworkpin.Lock   `json:"framework"`
	Distribution  distribution.Config `json:"distribution"`
}

func main() {
	root := flag.String("root", "build", "Release directory")
	apk := flag.String("apk", "", "Android APK to verify")
	targets := flag.String("targets", "windows/amd64", "Comma-separated GOOS/GOARCH targets")
	local := flag.Bool("local", false, "Validate a local desktop build without signed updates")
	prepare := flag.Bool("prepare", false, "Check source and signing key and print the linker flags")
	flag.Parse()
	if err := run(*root, strings.Split(*targets, ","), *apk, *local, *prepare); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, targets []string, apk string, local, prepare bool) error {
	config, err := distribution.Load("mygo.json")
	if err != nil {
		return err
	}
	lock, err := frameworkpin.VerifySource(".")
	if err != nil {
		return err
	}
	if prepare {
		if !local {
			if err := config.CheckSigningKey(os.Getenv("MYGO_UPDATER_PRIVATE_KEY")); err != nil {
				return err
			}
		}
		fmt.Println(frameworkpin.LinkerFlags(lock))
		return nil
	}
	if apk != "" {
		return verifyAPK(apk)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	m := manifest{SchemaVersion: 2, BuiltAt: time.Now().UTC().Format(time.RFC3339), GitCommit: git("rev-parse", "HEAD"), GitDirty: git("status", "--porcelain") != ""}
	m.Framework = lock
	m.Distribution = config
	for _, target := range targets {
		r, err := verify(root, target, lock, config)
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if !local {
			platform := strings.ReplaceAll(target, "/", "-")
			if err := config.VerifyUpdates(filepath.Join(root, platform), platform); err != nil {
				return fmt.Errorf("%s: %w", target, err)
			}
		}
		m.Packages = append(m.Packages, r)
		fmt.Printf("Verified %s: %s; native library %s; %d files\n", target, strings.Join(r.Architectures, ","), r.NativeLibrary, len(r.Files))
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	manifestName := "release-manifest-" + strings.ReplaceAll(strings.Join(targets, "_"), "/", "-") + ".json"
	return os.WriteFile(filepath.Join(root, manifestName), append(data, '\n'), 0644)
}

func git(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "unavailable"
	}
	return strings.TrimSpace(string(out))
}

func verify(root, target string, lock frameworkpin.Lock, config distribution.Config) (packageRecord, error) {
	r := packageRecord{Target: target}
	r.MyGoPatchRevision = lock.Revision
	r.MyGoSourceSHA256 = lock.TreeSHA256
	parts := strings.Split(target, "/")
	if len(parts) != 2 {
		return r, fmt.Errorf("invalid target")
	}
	if target != "windows/amd64" && target != "darwin/amd64" && target != "darwin/arm64" && target != "darwin/universal" {
		return r, fmt.Errorf("unsupported target")
	}
	dir := filepath.Join(root, parts[0]+"-"+parts[1])
	exe, library := config.Executable(parts[0]), "ghostty-vt.dll"
	if parts[0] == "darwin" {
		if err := config.VerifyInfoPlist(filepath.Join(dir, config.BundleFile(), "Contents", "Info.plist")); err != nil {
			return r, err
		}
		library = "libghostty-vt.dylib"
	}
	exePath := filepath.Join(dir, exe)
	arch, err := architectures(exePath)
	if err != nil {
		return r, err
	}
	want := []string{parts[1]}
	if parts[1] == "universal" {
		want = []string{"amd64", "arm64"}
	}
	if strings.Join(arch, ",") != strings.Join(want, ",") {
		return r, fmt.Errorf("executable architectures %v, expected %v", arch, want)
	}
	r.Architectures = arch
	r.Executable = filepath.ToSlash(exe)
	var nativePath string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.Name() == library {
			if nativePath != "" {
				return fmt.Errorf("duplicate terminal native library")
			}
			nativePath = p
			r.NativeLibrary = filepath.ToSlash(rel)
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		r.Files = append(r.Files, fileRecord{Path: filepath.ToSlash(rel), Bytes: n, SHA256: hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	if err != nil {
		return r, err
	}
	if parts[0] == "windows" {
		setup := filepath.Join(dir, "gcode-setup-"+config.Version+"-x86.exe")
		installer, err := pe.Open(setup)
		if err != nil {
			return r, fmt.Errorf("verify Windows installer: %w", err)
		}
		if err := installer.Close(); err != nil {
			return r, err
		}
	}
	if nativePath == "" {
		return r, fmt.Errorf("missing bundled %s; packaged terminals must not download a native library", library)
	}
	nativeArch, err := architectures(nativePath)
	if err != nil {
		return r, err
	}
	if strings.Join(nativeArch, ",") != strings.Join(want, ",") {
		return r, fmt.Errorf("terminal library architectures %v, expected %v", nativeArch, want)
	}
	infos, err := binaryBuildInfo(exePath)
	if err != nil {
		return r, err
	}
	if err := verifyFrameworkStamp(exePath, lock); err != nil {
		return r, err
	}
	for _, info := range infos {
		if info.Path != "gcode/cmd/gcode" {
			return r, fmt.Errorf("unexpected desktop entry %s", info.Path)
		}
		if err := frameworkpin.VerifyBuildInfo(info, lock); err != nil {
			return r, err
		}
		r.GoVersion = info.GoVersion
		for _, dep := range info.Deps {
			if dep.Path == frameworkpin.ModulePath {
				r.MyGoVersion = dep.Version
			}
		}
	}
	sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Path < r.Files[j].Path })
	resourcesDir := config.Resources(dir, parts[0])
	r.LicenseFiles, err = licenseresources.VerifyCopy("resources", resourcesDir)
	if err != nil {
		return r, fmt.Errorf("license resource bundle: %w", err)
	}
	return r, nil
}

func verifyAPK(name string) error {
	apk, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer apk.Close()
	if err := verifyDictationAssets(&apk.Reader); err != nil {
		return err
	}
	count := 0
	for _, entry := range apk.File {
		if !strings.HasPrefix(entry.Name, "lib/") || !strings.HasSuffix(entry.Name, "/libgojni.so") {
			continue
		}
		const maxSize = 256 << 20
		if entry.UncompressedSize64 > maxSize {
			return fmt.Errorf("oversized library %s", entry.Name)
		}
		f, err := entry.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
		f.Close()
		if err != nil {
			return err
		}
		if len(data) > maxSize {
			return fmt.Errorf("oversized library %s", entry.Name)
		}
		info, err := buildinfo.Read(bytes.NewReader(data))
		if err != nil {
			return err
		}
		if info.Path != "gobind/gobind" {
			return fmt.Errorf("unexpected mobile entry %s", info.Path)
		}
		hasGCode, hasMobile := false, false
		for _, d := range info.Deps {
			switch d.Path {
			case "gcode":
				hasGCode = true
			case "golang.org/x/mobile":
				hasMobile = true
			case "github.com/egoist/mygo":
				return fmt.Errorf("unexpected MyGo dependency in %s", entry.Name)
			}
		}
		if !hasGCode || !hasMobile {
			return fmt.Errorf("missing native host binding in %s", entry.Name)
		}
		fmt.Printf("Verified %s (%s, %s)\n", entry.Name, info.Path, info.GoVersion)
		count++
	}
	if count == 0 {
		return fmt.Errorf("missing hostkit JNI library in %s", name)
	}
	return nil
}

func verifyDictationAssets(apk *zip.Reader) error {
	for _, name := range []string{"assets/model.int8.onnx", "assets/tokens.txt", "lib/arm64-v8a/libsherpa-onnx-jni.so"} {
		info, err := fs.Stat(apk, name)
		if err != nil {
			return fmt.Errorf("check Android dictation assets: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid Android dictation asset %s", name)
		}
	}
	return nil
}

func verifyFrameworkStamp(name string, lock frameworkpin.Lock) error {
	if fat, err := macho.OpenFat(name); err == nil {
		defer fat.Close()
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		for _, arch := range fat.Arches {
			data, err := io.ReadAll(io.NewSectionReader(file, int64(arch.Offset), int64(arch.Size)))
			if err != nil {
				return err
			}
			if err := frameworkpin.VerifyBinaryStamp(data, lock); err != nil {
				return fmt.Errorf("%s slice: %w", arch.Cpu, err)
			}
		}
		return nil
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return frameworkpin.VerifyBinaryStamp(data, lock)
}

func binaryBuildInfo(name string) ([]*debug.BuildInfo, error) {
	if info, err := buildinfo.ReadFile(name); err == nil {
		return []*debug.BuildInfo{info}, nil
	}
	fat, err := macho.OpenFat(name)
	if err != nil {
		return nil, err
	}
	defer fat.Close()
	raw, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer raw.Close()
	var infos []*debug.BuildInfo
	for _, arch := range fat.Arches {
		info, err := buildinfo.Read(io.NewSectionReader(raw, int64(arch.Offset), int64(arch.Size)))
		if err != nil {
			return nil, fmt.Errorf("read %v build metadata: %w", arch.Cpu, err)
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func architectures(name string) ([]string, error) {
	if p, err := pe.Open(name); err == nil {
		defer p.Close()
		if p.Machine == pe.IMAGE_FILE_MACHINE_AMD64 {
			return []string{"amd64"}, nil
		}
		return nil, fmt.Errorf("unsupported PE machine %#x", p.Machine)
	}
	if f, err := macho.OpenFat(name); err == nil {
		defer f.Close()
		var result []string
		for _, a := range f.Arches {
			n, err := cpu(a.Cpu)
			if err != nil {
				return nil, err
			}
			result = append(result, n)
		}
		sort.Strings(result)
		return result, nil
	}
	f, err := macho.Open(name)
	if err != nil {
		return nil, fmt.Errorf("invalid PE/Mach-O file %s: %w", name, err)
	}
	defer f.Close()
	n, err := cpu(f.Cpu)
	if err != nil {
		return nil, err
	}
	return []string{n}, nil
}
func cpu(c macho.Cpu) (string, error) {
	switch c {
	case macho.CpuAmd64:
		return "amd64", nil
	case macho.CpuArm64:
		return "arm64", nil
	default:
		return "", fmt.Errorf("unsupported Mach-O CPU %v", c)
	}
}
