// Package lock holds the device lock and the instance lock.
package lock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// ErrBusy means another holder has the lock.
var ErrBusy = errors.New("another process holds the lock")

// Try takes an exclusive lock on path with no wait. It makes the folder.
// The file stays on disk. release unlocks and closes.
func Try(path string) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return tryLock(path)
}

// DevicePath is the shared display lock. It is empty on Windows (no device lock in v1).
func DevicePath() string {
	switch runtime.GOOS {
	case "windows":
		return ""
	case "darwin":
		return filepath.Join(os.TempDir(), "opendisplay-device.lock")
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return filepath.Join(dir, "opendisplay-device.lock")
}

// InstancePath is the lock that lets one of run and app drive the display.
func InstancePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "stillboard", "instance.lock"), nil
}
