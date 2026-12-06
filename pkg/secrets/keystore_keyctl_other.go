//go:build !linux

package secrets

type osKeyctlSyscalls struct{}

func newOSKeyctlSyscalls() keyctlSyscalls {
	return osKeyctlSyscalls{}
}

func (osKeyctlSyscalls) AddKey(string, string, []byte) (int, error) {
	return 0, ErrKeyStoreUnavailable
}

func (osKeyctlSyscalls) Search(string, string) (int, error) {
	return 0, ErrKeyStoreUnavailable
}

func (osKeyctlSyscalls) Read(int, []byte) (int, error) {
	return 0, ErrKeyStoreUnavailable
}

func (osKeyctlSyscalls) Unlink(int) error {
	return ErrKeyStoreUnavailable
}

func (osKeyctlSyscalls) Revoke(int) error {
	return ErrKeyStoreUnavailable
}
