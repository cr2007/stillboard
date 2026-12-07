package lock

import (
	"sync"
	"syscall"
)

// errSharingViolation is ERROR_SHARING_VIOLATION; package syscall does not export it.
const errSharingViolation = syscall.Errno(32)

func tryLock(path string) (func(), error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Share mode 0 lets only one handle open the file.
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if err == errSharingViolation {
			return nil, ErrBusy
		}
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { syscall.CloseHandle(h) }) }, nil
}
