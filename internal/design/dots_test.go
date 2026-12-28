package design

import (
	"encoding/json"
	"go/scanner"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestInterfaceCopyHasNoSeparatorDots(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".tmp", "tmp", ".mygo", "build", "node_modules", "output", "third_party":
				return filepath.SkipDir
			}
			return nil
		}
		catalog := relative == filepath.Join("internal", "i18n", "zh-CN.json")
		if !catalog && (!strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go")) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if catalog {
			var messages map[string]string
			if err := json.Unmarshal(data, &messages); err != nil {
				return err
			}
			for key, text := range messages {
				if strings.Contains(key, "\u00b7") || strings.Contains(text, "\u00b7") {
					t.Errorf("%s: middle dot in translation for %q", relative, key)
				}
			}
			return nil
		}

		file := token.NewFileSet().AddFile(relative, -1, len(data))
		var source scanner.Scanner
		source.Init(file, data, nil, 0)
		for {
			pos, kind, literal := source.Scan()
			if kind == token.EOF {
				return nil
			}
			if kind == token.STRING || kind == token.CHAR {
				if text, err := strconv.Unquote(literal); err == nil && strings.Contains(text, "\u00b7") {
					t.Errorf("%s: middle dot in interface copy", file.Position(pos))
				}
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}
