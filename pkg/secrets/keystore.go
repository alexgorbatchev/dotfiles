package secrets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"sync"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
)

const (
	// DefaultKeyService names the OS keyring service entry storing the AES cache key.
	DefaultKeyService = "com.alexgorbatchev.dotfiles.secrets"
	cacheKeySize      = 32
)

var (
	// ErrKeyNotFound indicates no cache encryption key is currently stored in the keyring.
	ErrKeyNotFound = errors.New("secret cache key not found in keyring")
	// ErrKeyStoreLocked indicates the OS keyring exists but is currently locked or refuses interaction.
	ErrKeyStoreLocked = errors.New("secret keystore is locked")
	// ErrKeyStoreUnavailable indicates no supported keyring backend is available in this environment.
	ErrKeyStoreUnavailable = errors.New("secret keystore is unavailable")
)

// KeyStore stores and retrieves the 32-byte symmetric encryption key for the local cache.
type KeyStore interface {
	Name() string
	Get(ctx context.Context) ([]byte, error)
	Set(ctx context.Context, key []byte) error
	Delete(ctx context.Context) error
}

// KeyID returns a stable short identifier derived from generatedDir so multiple
// dotfiles checkouts or virtual environments keep distinct keyring entries.
func KeyID(generatedDir string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(generatedDir)))
	return "v1-" + hex.EncodeToString(sum[:])[:24]
}

// KeyStoreAccount returns the keyring account label for generatedDir.
func KeyStoreAccount(generatedDir string) string {
	return "dotfiles-secrets-" + KeyID(generatedDir)
}

// KeyStoreOptions configures platform keystore selection.
type KeyStoreOptions struct {
	GOOS         string
	Runner       execRunner.CommandRunner
	LookPath     func(file string) (string, error)
	Getenv       func(key string) string
	Service      string
	Account      string
	GeneratedDir string
}

// NewDefaultKeyStore selects the zero-dependency OS keystore backend for the host platform.
func NewDefaultKeyStore(opts KeyStoreOptions) KeyStore {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner.NewOSRunner()
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = osexec.LookPath
	}
	service := opts.Service
	if service == "" {
		service = DefaultKeyService
	}
	account := opts.Account
	if account == "" {
		account = KeyStoreAccount(opts.GeneratedDir)
	}

	switch goos {
	case "darwin":
		return NewMacOSKeychainStore(runner, service, account)
	case "linux":
		keyctl := NewKeyctlStore(service, account)
		// Register SecretToolStore whenever secret-tool is installed so D-Bus unavailability
		// falls back to keyctl cleanly while Clear can still report unreachable Secret Service keys.
		if _, err := lookPath("secret-tool"); err == nil {
			return &FallbackKeyStore{
				Primary:   NewSecretToolStore(runner, service, account),
				Secondary: keyctl,
			}
		}
		return keyctl
	default:
		return UnsupportedKeyStore{}
	}
}

// MemoryKeyStore keeps the cache key in memory for unit tests and --dry-run isolation.
type MemoryKeyStore struct {
	mu  sync.RWMutex
	key []byte
}

// NewMemoryKeyStore constructs an empty in-memory keystore.
func NewMemoryKeyStore() *MemoryKeyStore {
	return &MemoryKeyStore{}
}

func (m *MemoryKeyStore) Name() string { return "memory" }

func (m *MemoryKeyStore) Get(_ context.Context) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.key) == 0 {
		return nil, ErrKeyNotFound
	}
	out := make([]byte, len(m.key))
	copy(out, m.key)
	return out, nil
}

func (m *MemoryKeyStore) Set(_ context.Context, key []byte) error {
	if len(key) != cacheKeySize {
		return fmt.Errorf("invalid cache key length %d, want %d", len(key), cacheKeySize)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.key = make([]byte, len(key))
	copy(m.key, key)
	return nil
}

func (m *MemoryKeyStore) Delete(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.key)
	m.key = nil
	return nil
}

// FallbackKeyStore tries Primary (e.g., Freedesktop Secret Service via secret-tool)
// and falls back to Secondary (Linux kernel keyctl) when Primary is unavailable or locked.
type FallbackKeyStore struct {
	Primary   KeyStore
	Secondary KeyStore
}

func (f *FallbackKeyStore) Name() string {
	return fmt.Sprintf("%s+%s", f.Primary.Name(), f.Secondary.Name())
}

// Get retrieves the key from Primary, falling back to Secondary on absence, lock, or unavailability.
func (f *FallbackKeyStore) Get(ctx context.Context) ([]byte, error) {
	key, _, err := f.GetWithBackend(ctx)
	return key, err
}

// GetForBackend retrieves the key specifically from the named backend when it matches
// Primary or Secondary, falling back to Get otherwise.
func (f *FallbackKeyStore) GetForBackend(ctx context.Context, backend string) ([]byte, error) {
	switch backend {
	case f.Primary.Name():
		return f.Primary.Get(ctx)
	case f.Secondary.Name():
		return f.Secondary.Get(ctx)
	default:
		return f.Get(ctx)
	}
}

// GetWithBackend returns the retrieved key along with the backend name that supplied it.
//
// Fallback error precedence table:
//   - Primary succeeds -> Primary key & Primary.Name()
//   - Primary unexpected error -> Primary error (no fallback)
//   - Secondary succeeds -> Secondary key & Secondary.Name()
//   - Primary=Locked & Secondary=NotFound -> ErrKeyStoreLocked (locked primary may hold key)
//   - Primary=NotFound & Secondary=Unavailable -> ErrKeyNotFound
//   - Primary=Unavailable & Secondary=Unavailable -> ErrKeyStoreUnavailable
//   - Otherwise -> Secondary error (e.g., ErrKeyNotFound when key absent in both)
func (f *FallbackKeyStore) GetWithBackend(ctx context.Context) ([]byte, string, error) {
	key, primaryErr := f.Primary.Get(ctx)
	if primaryErr == nil {
		return key, f.Primary.Name(), nil
	}
	if !isFallbackEligibleError(primaryErr) {
		return nil, "", primaryErr
	}

	secKey, secErr := f.Secondary.Get(ctx)
	if secErr == nil {
		return secKey, f.Secondary.Name(), nil
	}
	switch {
	case errors.Is(primaryErr, ErrKeyStoreLocked) && errors.Is(secErr, ErrKeyNotFound):
		return nil, "", primaryErr
	case errors.Is(primaryErr, ErrKeyNotFound) && errors.Is(secErr, ErrKeyStoreUnavailable):
		return nil, "", primaryErr
	default:
		return nil, "", secErr
	}
}

// Set stores the key in Primary, or in Secondary if Primary is unavailable or locked.
func (f *FallbackKeyStore) Set(ctx context.Context, key []byte) error {
	_, err := f.SetWithBackend(ctx, key)
	return err
}

// SetWithBackend writes the key to Primary or falls back to Secondary and reports which store accepted it.
func (f *FallbackKeyStore) SetWithBackend(ctx context.Context, key []byte) (string, error) {
	err := f.Primary.Set(ctx, key)
	if err == nil {
		return f.Primary.Name(), nil
	}
	if errors.Is(err, ErrKeyStoreUnavailable) || errors.Is(err, ErrKeyStoreLocked) {
		if secErr := f.Secondary.Set(ctx, key); secErr != nil {
			return "", secErr
		}
		return f.Secondary.Name(), nil
	}
	return "", err
}

// Delete removes keys from both Primary and Secondary without masking Primary lock or unavailability.
func (f *FallbackKeyStore) Delete(ctx context.Context) error {
	return f.DeleteForRecordedBackend(ctx, "")
}

// DeleteForRecordedBackend clears both stores while respecting which store originally wrote the cache.
func (f *FallbackKeyStore) DeleteForRecordedBackend(ctx context.Context, recordedBackend string) error {
	err1 := f.Primary.Delete(ctx)
	err2 := f.Secondary.Delete(ctx)

	var errs []error
	if err1 != nil && !errors.Is(err1, ErrKeyNotFound) {
		// If the cache envelope proves the key only lived in Secondary, do not fail when Primary is absent.
		if !(recordedBackend == f.Secondary.Name() && errors.Is(err1, ErrKeyStoreUnavailable)) {
			errs = append(errs, fmt.Errorf("clearing %s key: %w", f.Primary.Name(), err1))
		}
	}
	if err2 != nil && !errors.Is(err2, ErrKeyNotFound) {
		if !(recordedBackend == f.Primary.Name() && errors.Is(err2, ErrKeyStoreUnavailable)) {
			errs = append(errs, fmt.Errorf("clearing %s key: %w", f.Secondary.Name(), err2))
		}
	}
	return errors.Join(errs...)
}

func isFallbackEligibleError(err error) bool {
	return errors.Is(err, ErrKeyStoreUnavailable) ||
		errors.Is(err, ErrKeyStoreLocked) ||
		errors.Is(err, ErrKeyNotFound)
}

// UnsupportedKeyStore reports ErrKeyStoreUnavailable on unsupported platforms.
type UnsupportedKeyStore struct{}

func (UnsupportedKeyStore) Name() string                        { return "unsupported" }
func (UnsupportedKeyStore) Get(context.Context) ([]byte, error) { return nil, ErrKeyStoreUnavailable }
func (UnsupportedKeyStore) Set(context.Context, []byte) error   { return ErrKeyStoreUnavailable }
func (UnsupportedKeyStore) Delete(context.Context) error        { return nil }
