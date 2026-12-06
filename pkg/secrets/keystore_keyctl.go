package secrets

import (
	"context"
	"errors"
	"fmt"
)

type keyctlSyscalls interface {
	AddKey(keyType, description string, payload []byte) (int, error)
	Search(keyType, description string) (int, error)
	Read(keyID int, buf []byte) (int, error)
	Unlink(keyID int) error
	Revoke(keyID int) error
}

// KeyctlStore stores the cache key in the Linux kernel user keyring (`@u`, unswappable kernel RAM).
// Keys live only in kernel memory and are cleared automatically on reboot.
type KeyctlStore struct {
	description string
	sys         keyctlSyscalls
}

// NewKeyctlStore creates a KeyctlStore scoped to service and account.
func NewKeyctlStore(service, account string) *KeyctlStore {
	return &KeyctlStore{
		description: fmt.Sprintf("%s:%s", service, account),
		sys:         newOSKeyctlSyscalls(),
	}
}

func (k *KeyctlStore) Name() string { return "linux-keyctl" }

func (k *KeyctlStore) Get(_ context.Context) ([]byte, error) {
	if k.sys == nil {
		return nil, ErrKeyStoreUnavailable
	}
	keyID, err := k.sys.Search("user", k.description)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, cacheKeySize*2)
	n, err := k.sys.Read(keyID, buf)
	if err != nil {
		return nil, err
	}
	if n > len(buf) {
		buf = make([]byte, n)
		n, err = k.sys.Read(keyID, buf)
		if err != nil {
			return nil, err
		}
	}
	key := make([]byte, n)
	copy(key, buf[:n])
	if len(key) != cacheKeySize {
		return nil, fmt.Errorf("unexpected keyctl key length %d, want %d", len(key), cacheKeySize)
	}
	return key, nil
}

func (k *KeyctlStore) Set(_ context.Context, key []byte) error {
	if k.sys == nil {
		return ErrKeyStoreUnavailable
	}
	if len(key) != cacheKeySize {
		return fmt.Errorf("invalid cache key length %d, want %d", len(key), cacheKeySize)
	}
	_, err := k.sys.AddKey("user", k.description, key)
	return err
}

func (k *KeyctlStore) Delete(_ context.Context) error {
	if k.sys == nil {
		return nil
	}
	keyID, err := k.sys.Search("user", k.description)
	if err != nil {
		if errors.Is(err, ErrKeyNotFound) || errors.Is(err, ErrKeyStoreUnavailable) {
			return nil
		}
		return err
	}
	var errs []error
	if err := k.sys.Unlink(keyID); err != nil && !errors.Is(err, ErrKeyNotFound) {
		errs = append(errs, err)
	}
	if err := k.sys.Revoke(keyID); err != nil && !errors.Is(err, ErrKeyNotFound) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
