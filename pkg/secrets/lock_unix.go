//go:build !windows

package secrets

import (
	"errors"
	"syscall"
)

func tryCacheFileLock(fd uintptr) (bool, error) {
	err := syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, err
}

func unlockCacheFile(fd uintptr) error {
	return syscall.Flock(int(fd), syscall.LOCK_UN)
}
