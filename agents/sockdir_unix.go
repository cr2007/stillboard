//go:build !windows

package agents

import (
	"errors"
	"os"
	"syscall"
)

// privateDir refuses a socket folder that another account owns or can open, or that is a link: such a folder can
// hold a socket of another account (the /tmp fallback). tuios makes its folder with mode 0700. A missing folder
// is an error too: another account could make it between this check and the connect.
func privateDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return errors.New("not a folder")
	case !ok || int(st.Uid) != os.Getuid():
		return errors.New("owned by another account")
	case fi.Mode().Perm()&0o077 != 0:
		return errors.New("other accounts can open it")
	}
	return nil
}
