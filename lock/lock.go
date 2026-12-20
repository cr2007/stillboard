// Package lock holds the instance lock. The device lock is [devicelock].
package lock

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrBusy means another holder has the lock.
var ErrBusy = errors.New("another process holds the lock")

// Try takes an exclusive lock on path with no wait and makes the folder. The file stays on disk.
// It writes the holder name for [Holder]. release unlocks and closes; it is safe to call twice.
func Try(path string) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	release, err = tryLock(path)
	if err == nil {
		name := ""
		if len(os.Args) > 1 {
			name = os.Args[1]
		}
		_ = os.WriteFile(path+".holder", []byte(name), 0o600) // Windows cannot read a held lock file
	}
	return release, err
}

// Holder gives the first argument of the process that took the lock at path last, for example "watchdog".
// It gives "" when that process had no argument or the name cannot be read.
func Holder(path string) string {
	b, _ := os.ReadFile(path + ".holder")
	return string(b)
}

// InstancePath is the lock that lets one of run and app drive the display.
func InstancePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "stillboard", "instance.lock"), nil
}
