//go:build !windows

package agents

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"
)

// Class: a file or folder that other accounts can open (see docs/bug-classes.md).
// Rule: for any folder mode, the tuios client dials a live socket only when no group or other bit is set on its folder.

func TestDialFolderProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := os.FileMode(0o700 | rapid.IntRange(0, 0o77).Draw(t, "group and other bits"))
		dir, err := os.MkdirTemp("", "sp")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "tuios.sock")
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		if err := os.Chmod(dir, m); err != nil {
			t.Fatal(err)
		}
		conn, err := dial(context.Background(), path)
		if conn != nil {
			conn.Close()
		}
		if (err == nil) != (m&0o077 == 0) {
			t.Fatalf("folder mode %o: dial error %v", m, err)
		}
	})
}
