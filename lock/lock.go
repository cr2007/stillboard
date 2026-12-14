// Package lock holds the instance lock. The device lock is [devicelock].
package lock

import (
	"errors"
	"os"
	"path/filepath"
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

// InstancePath is the lock that lets one of run and app drive the display.
func InstancePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "stillboard", "instance.lock"), nil
}
