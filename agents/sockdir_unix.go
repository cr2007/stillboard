//go:build !windows

package agents

import (
	"errors"
	"os"
	"syscall"
)

// privateDir refuses a socket folder that another account owns or can write, or that is a link: such a folder can
// hold a socket of another account (the /tmp fallback). tuios makes its folder with mode 0700. A missing folder
// passes; the dial then fails.
func privateDir(dir string) error {
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return errors.New("not a folder")
	case !ok || int(st.Uid) != os.Getuid():
		return errors.New("owned by another account")
	case fi.Mode().Perm()&0o022 != 0:
		return errors.New("other accounts can write it")
	}
	return nil
}
