//go:build windows

package secrets

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	kernel32Secret   = syscall.NewLazyDLL("kernel32.dll")
	lockFileExProc   = kernel32Secret.NewProc("LockFileEx")
	unlockFileExProc = kernel32Secret.NewProc("UnlockFileEx")
)

func tryCacheFileLock(fd uintptr) (bool, error) {
	var overlap syscall.Overlapped
	result, _, err := lockFileExProc.Call(fd, 3, 0, 1, 0, uintptr(unsafe.Pointer(&overlap)))
	if result != 0 {
		return true, nil
	}
	if errors.Is(err, syscall.Errno(33)) { // ERROR_LOCK_VIOLATION
		return false, nil
	}
	return false, err
}

func unlockCacheFile(fd uintptr) error {
	var overlap syscall.Overlapped
	result, _, err := unlockFileExProc.Call(fd, 0, 1, 0, uintptr(unsafe.Pointer(&overlap)))
	if result != 0 {
		return nil
	}
	return err
}
