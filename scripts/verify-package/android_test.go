package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestAPKRequiresOfflineDictation(t *testing.T) {
	files := []string{"assets/model.int8.onnx", "assets/tokens.txt", "lib/arm64-v8a/libsherpa-onnx-jni.so"}
	for _, missing := range append(files, "") {
		for _, empty := range []bool{false, true} {
			var b bytes.Buffer
			w := zip.NewWriter(&b)
			for _, name := range files {
				if name == missing && !empty {
					continue
				}
				f, err := w.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if name != missing {
					if _, err := f.Write([]byte{1}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
			if err != nil {
				t.Fatal(err)
			}
			err = verifyDictationAssets(r)
			if missing == "" && err != nil || missing != "" && (err == nil || !strings.Contains(err.Error(), missing)) {
				t.Fatalf("asset %q empty=%t: %v", missing, empty, err)
			}
		}
	}
}
