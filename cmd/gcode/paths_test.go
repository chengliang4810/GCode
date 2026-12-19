package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

func TestNativeDirectoriesSeparatePreferencesFromRuntimeData(t *testing.T) {
	config := filepath.Join(t.TempDir(), ".gcode")
	for _, runtimeRoot := range []string{config, filepath.Join(t.TempDir(), "运行数据")} {
		t.Run(filepath.Base(runtimeRoot), func(t *testing.T) {
			got := nativeDirectoryPaths(config, runtimeRoot)
			want := nativeDirectories{
				userData:  filepath.Join(config, "native"),
				cache:     filepath.Join(runtimeRoot, "cache", "gcode"),
				logs:      filepath.Join(runtimeRoot, "logs"),
				temp:      filepath.Join(runtimeRoot, "tmp", "gcode"),
				browser:   filepath.Join(runtimeRoot, "browser"),
				downloads: filepath.Join(runtimeRoot, "downloads"),
			}
			if got != want {
				t.Fatalf("native directories = %+v, want %+v", got, want)
			}
		})
	}
}

func TestConfigureNativeDirectoriesSetsRuntimeDownloads(t *testing.T) {
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", "")
	previous := mygo.App
	mygo.App = &mygo.Application{}
	defer func() { mygo.App = previous }()
	config, runtimeRoot := t.TempDir(), t.TempDir()
	if err := configureNativeDirectories(config, runtimeRoot); err != nil {
		t.Fatal(err)
	}
	want := nativeDirectoryPaths(config, runtimeRoot)
	if runtime.GOOS == "windows" {
		if got := os.Getenv("WEBVIEW2_USER_DATA_FOLDER"); got != want.browser {
			t.Fatalf("WebView2 directory = %q, want %q", got, want.browser)
		}
		explicit := t.TempDir()
		t.Setenv("WEBVIEW2_USER_DATA_FOLDER", explicit)
		if err := configureNativeDirectories(config, runtimeRoot); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("WEBVIEW2_USER_DATA_FOLDER") != explicit {
			t.Fatal("external WebView2 directory was overridden")
		}
	}
	for name, directory := range map[mygo.PathName]string{
		mygo.PathUserData: want.userData, mygo.PathCache: want.cache,
		mygo.PathLogs: want.logs, mygo.PathTemp: want.temp, mygo.PathDownloads: want.downloads,
	} {
		got, err := mygo.App.Path(name)
		if err != nil || got != directory {
			t.Fatalf("native %s = %q, %v; want %q", name, got, err, directory)
		}
		if info, err := os.Stat(directory); err != nil || !info.IsDir() {
			t.Fatalf("native %s directory unavailable: %v", name, err)
		}
	}
}
