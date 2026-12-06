//go:build linux

package secrets

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

type osKeyctlSyscalls struct{}

func newOSKeyctlSyscalls() keyctlSyscalls {
	return osKeyctlSyscalls{}
}

func mapKeyctlError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, unix.ENOKEY), errors.Is(err, unix.EKEYEXPIRED), errors.Is(err, unix.EKEYREVOKED):
		return ErrKeyNotFound
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EPERM), errors.Is(err, unix.EACCES), errors.Is(err, unix.EOPNOTSUPP):
		return fmt.Errorf("%w: %v", ErrKeyStoreUnavailable, err)
	default:
		return err
	}
}

func (osKeyctlSyscalls) AddKey(keyType, description string, payload []byte) (int, error) {
	id, err := unix.AddKey(keyType, description, payload, unix.KEY_SPEC_USER_KEYRING)
	if err != nil {
		return 0, mapKeyctlError(err)
	}
	return id, nil
}

func (osKeyctlSyscalls) Search(keyType, description string) (int, error) {
	id, err := unix.KeyctlSearch(unix.KEY_SPEC_USER_KEYRING, keyType, description, 0)
	if err != nil {
		return 0, mapKeyctlError(err)
	}
	return id, nil
}

func (osKeyctlSyscalls) Read(keyID int, buf []byte) (int, error) {
	n, err := unix.KeyctlBuffer(unix.KEYCTL_READ, keyID, buf, 0)
	if err != nil {
		return 0, mapKeyctlError(err)
	}
	return n, nil
}

func (osKeyctlSyscalls) Unlink(keyID int) error {
	_, err := unix.KeyctlInt(unix.KEYCTL_UNLINK, keyID, unix.KEY_SPEC_USER_KEYRING, 0, 0)
	return mapKeyctlError(err)
}

func (osKeyctlSyscalls) Revoke(keyID int) error {
	_, err := unix.KeyctlInt(unix.KEYCTL_REVOKE, keyID, 0, 0, 0)
	return mapKeyctlError(err)
}
