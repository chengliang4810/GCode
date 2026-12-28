// Export the same unpacked extension as the desktop's "Open folder" button.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gcode/internal/browser/extension"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] == "" {
		log.Fatal("usage: go run ./scripts/export-chrome-extension <output-directory>")
	}
	directory, err := filepath.Abs(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		log.Fatal(err)
	}
	dir, err := extension.Export(directory)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(dir)
}
