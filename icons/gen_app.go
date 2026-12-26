//go:build ignore

// Command gen_app writes the app icon and the tray icons of [icons.Files]. Run in the repository root:
//
//	go run icons/gen_app.go
package main

import (
	"bytes"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/cr2007/stillboard/icons"
)

// main writes each file, or stops at the first error.
func main() {
	for path, img := range icons.Files() {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			log.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
