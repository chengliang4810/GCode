package main

import (
	"bytes"
	"testing"
)

func TestHostFileCacheReplacesCompleteVersion(t *testing.T) {
	root := t.TempDir()
	path := hostFileCachePath(root, "host1", "project", "/work/image.png")
	other := hostFileCachePath(root, "host2", "project", "/work/image.png")
	if path == other {
		t.Fatal("cache entry shared by two hosts")
	}
	for _, version := range []hostFileVersion{
		{ETag: `"first"`, Body: []byte{1, 2}},
		{ETag: `"second"`, ContentType: "image/png", Body: []byte{2, 1}},
	} {
		if err := storeHostFileVersion(path, version); err != nil {
			t.Fatal(err)
		}
		got, err := loadHostFileVersion(path)
		if err != nil || got.ETag != version.ETag || got.ContentType != version.ContentType || !bytes.Equal(got.Body, version.Body) {
			t.Fatalf("loaded %+v, err %v; want %+v", got, err, version)
		}
	}
}

func TestHostFileLinkUsesHostPathSyntax(t *testing.T) {
	for target, want := range map[string]string{
		"/work/output.png":                      "/work/output.png",
		`D:\project\output.png`:                 "D:/project/output.png",
		"/work/mobile/transcript_view.go:133":   "/work/mobile/transcript_view.go",
		`D:\project\main.go:133:2`:              "D:/project/main.go",
		"mobile/transcript_view.go:133":         "mobile/transcript_view.go",
		"file:///work/main.go#L133-L135":        "/work/main.go",
		"file:///D:/project/output%20image.png": "D:/project/output image.png",
		"file://localhost/work/output.png":      "/work/output.png",
		"file://other/work/output.png":          "",
		"https://example.com/file.png":          "",
		"//192.168.1.1/share":                   "",
		"D:output.png":                          "",
	} {
		if got, ok := hostFileLink(target); got != want || ok != (want != "") {
			t.Errorf("hostFileLink(%q) = %q, %v; want %q", target, got, ok, want)
		}
	}
}
