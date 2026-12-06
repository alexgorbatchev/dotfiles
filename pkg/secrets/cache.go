package secrets

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

const (
	cacheEnvelopeVersion = 1
	cacheFileMode        = 0600
	cacheDirMode         = 0700
)

var (
	// ErrCacheMiss indicates no encrypted cache file or keyring key exists yet.
	ErrCacheMiss = errors.New("secret cache miss")
	// ErrCacheHashMismatch indicates the cached secrets belong to an older manifest.
	ErrCacheHashMismatch = errors.New("secret cache manifest hash mismatch")
	// ErrCacheAuthMismatch indicates the cached secrets belong to a different auth context.
	ErrCacheAuthMismatch = errors.New("secret cache auth context mismatch")
	// ErrCacheCorrupt indicates the encrypted cache file is malformed or failed authentication.
	ErrCacheCorrupt = errors.New("secret cache corrupted or unreadable with current key")
)

// CacheSaveError indicates secrets resolved but persisting the encrypted cache failed.
type CacheSaveError struct {
	Backend string
	Err     error
}

func (e *CacheSaveError) Error() string {
	return fmt.Sprintf("saving encrypted secret cache (%s): %v", e.Backend, e.Err)
}

func (e *CacheSaveError) Unwrap() error { return e.Err }

// CacheEntry holds the decrypted secret map and metadata stored in secrets.enc.
type CacheEntry struct {
	ManifestHash string            `json:"manifestHash"`
	AuthContext  string            `json:"authContext,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
	Values       map[string]string `json:"values"`
}

type cacheEnvelope struct {
	Version    int    `json:"version"`
	Backend    string `json:"backend"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// EncryptedCache manages AES-256-GCM encrypted caching of resolved secret values
// using an encryption key stored exclusively in an OS KeyStore.
type EncryptedCache struct {
	fs    fs.FS
	store KeyStore
	keyID string
}

// NewEncryptedCache constructs an EncryptedCache scoped to generatedDir.
func NewEncryptedCache(fsys fs.FS, store KeyStore, generatedDir string) *EncryptedCache {
	return &EncryptedCache{
		fs:    fs.Untracked(fsys),
		store: store,
		keyID: KeyID(generatedDir),
	}
}

// KeyStoreName returns the active keyring backend name.
func (c *EncryptedCache) KeyStoreName() string {
	if c == nil || c.store == nil {
		return "none"
	}
	return c.store.Name()
}

func (c *EncryptedCache) aad(backend string) []byte {
	return []byte("dotfiles-secrets-v1:" + c.keyID + ":" + backend)
}

// PeekBackend returns the keyring backend label recorded in an existing cache envelope, or "".
func (c *EncryptedCache) PeekBackend(cachePath string) string {
	if c == nil || c.fs == nil {
		return ""
	}
	env, err := c.readEnvelope(cachePath)
	if err != nil {
		return ""
	}
	return env.Backend
}

func (c *EncryptedCache) readEnvelope(cachePath string) (*cacheEnvelope, error) {
	if err := verifyTrustedDir(c.fs, filepath.Dir(cachePath)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrCacheMiss
		}
		return nil, fmt.Errorf("%w: %v", ErrCacheCorrupt, err)
	}
	if err := verifyTrustedFile(c.fs, cachePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrCacheMiss
		}
		return nil, fmt.Errorf("%w: %v", ErrCacheCorrupt, err)
	}
	blob, err := c.fs.ReadFile(cachePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrCacheMiss
		}
		return nil, fmt.Errorf("reading secret cache %q: %w", cachePath, err)
	}

	var env cacheEnvelope
	dec := json.NewDecoder(bytes.NewReader(blob))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&env); err != nil {
		return nil, fmt.Errorf("%w: invalid envelope encoding", ErrCacheCorrupt)
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing envelope data", ErrCacheCorrupt)
	}
	if env.Version != cacheEnvelopeVersion || env.Backend == "" || env.Nonce == "" || env.Ciphertext == "" {
		return nil, fmt.Errorf("%w: invalid envelope header", ErrCacheCorrupt)
	}
	return &env, nil
}

// Save encrypts entry with AES-256-GCM and writes it atomically under the cache lock to cachePath at mode 0600.
func (c *EncryptedCache) Save(ctx context.Context, cachePath string, entry CacheEntry) error {
	if c == nil || c.fs == nil || c.store == nil {
		return ErrKeyStoreUnavailable
	}
	return c.WithLock(ctx, cachePath, func(ctx context.Context) error {
		dir := filepath.Dir(cachePath)
		if err := c.fs.MkdirAll(dir, cacheDirMode); err != nil {
			return fmt.Errorf("creating cache directory: %w", err)
		}
		if err := verifyTrustedDir(c.fs, dir); err != nil {
			return err
		}

		key, backendUsed, err := c.ensureKey(ctx)
		if err != nil {
			return err
		}
		defer clear(key)

		plaintext, err := json.Marshal(entry)
		if err != nil {
			return fmt.Errorf("encoding cache entry: %w", err)
		}
		defer clear(plaintext)

		block, err := aes.NewCipher(key)
		if err != nil {
			return fmt.Errorf("initializing AES cipher: %w", err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return fmt.Errorf("initializing GCM: %w", err)
		}

		nonce := make([]byte, gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return fmt.Errorf("generating cache nonce: %w", err)
		}
		ciphertext := gcm.Seal(nil, nonce, plaintext, c.aad(backendUsed))

		env := cacheEnvelope{
			Version:    cacheEnvelopeVersion,
			Backend:    backendUsed,
			Nonce:      base64.StdEncoding.EncodeToString(nonce),
			Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
		}
		blob, err := json.Marshal(env)
		if err != nil {
			return fmt.Errorf("encoding secret cache envelope: %w", err)
		}

		return atomicWriteUntracked(c.fs, cachePath, blob, cacheFileMode)
	})
}

// Peek decrypts and returns the cached entry at cachePath without enforcing manifest hash matching.
func (c *EncryptedCache) Peek(ctx context.Context, cachePath string) (*CacheEntry, error) {
	if c == nil || c.fs == nil || c.store == nil {
		return nil, ErrKeyStoreUnavailable
	}
	env, err := c.readEnvelope(cachePath)
	if err != nil {
		return nil, err
	}

	nonce, err := base64.StdEncoding.Strict().DecodeString(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid nonce encoding", ErrCacheCorrupt)
	}
	ciphertext, err := base64.StdEncoding.Strict().DecodeString(env.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ciphertext encoding", ErrCacheCorrupt)
	}

	key, err := c.getKeyForBackend(ctx, env.Backend)
	if err != nil {
		if errors.Is(err, ErrKeyNotFound) {
			return nil, ErrCacheMiss
		}
		return nil, err
	}
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initializing AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initializing GCM: %w", err)
	}
	if len(nonce) != gcm.NonceSize() || len(ciphertext) < gcm.Overhead() {
		return nil, fmt.Errorf("%w: invalid ciphertext frame size", ErrCacheCorrupt)
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, c.aad(env.Backend))
	if err != nil {
		return nil, fmt.Errorf("%w: authentication check failed", ErrCacheCorrupt)
	}
	defer clear(plaintext)

	var entry CacheEntry
	if err := json.Unmarshal(plaintext, &entry); err != nil {
		return nil, fmt.Errorf("%w: invalid decrypted cache JSON", ErrCacheCorrupt)
	}
	if entry.Values == nil {
		entry.Values = make(map[string]string)
	}
	return &entry, nil
}

// Load decrypts the cache entry and verifies it matches expectedManifestHash and expectedAuthContext.
func (c *EncryptedCache) Load(ctx context.Context, cachePath, expectedManifestHash, expectedAuthContext string) (*CacheEntry, error) {
	entry, err := c.Peek(ctx, cachePath)
	if err != nil {
		return nil, err
	}
	if expectedManifestHash != "" && entry.ManifestHash != expectedManifestHash {
		return nil, ErrCacheHashMismatch
	}
	if expectedAuthContext != "" && entry.AuthContext != expectedAuthContext {
		return nil, ErrCacheAuthMismatch
	}
	return entry, nil
}

// Clear removes the encrypted cache file first and then deletes the encryption key
// from the keyring under the cache lock, surfacing partial key-deletion failures.
func (c *EncryptedCache) Clear(ctx context.Context, cachePath string) error {
	if c == nil {
		return nil
	}
	return c.WithLock(ctx, cachePath, func(ctx context.Context) error {
		recordedBackend := c.PeekBackend(cachePath)

		var errs []error
		if c.fs != nil {
			if info, err := c.fs.Lstat(cachePath); err == nil {
				if info.Mode()&os.ModeSymlink != 0 {
					errs = append(errs, fmt.Errorf("refusing to remove symbolic link cache path %q", cachePath))
				} else if rmErr := c.fs.Remove(cachePath); rmErr != nil && !os.IsNotExist(rmErr) {
					errs = append(errs, fmt.Errorf("removing secret cache %q: %w", cachePath, rmErr))
				}
			} else if !os.IsNotExist(err) {
				errs = append(errs, fmt.Errorf("checking secret cache %q: %w", cachePath, err))
			}
		}

		if c.store != nil {
			if delErr := c.deleteKeyForRecordedBackend(ctx, recordedBackend); delErr != nil {
				errs = append(errs, delErr)
			}
		}
		return errors.Join(errs...)
	})
}

func (c *EncryptedCache) deleteKeyForRecordedBackend(ctx context.Context, recordedBackend string) error {
	if fb, ok := c.store.(*FallbackKeyStore); ok {
		return fb.DeleteForRecordedBackend(ctx, recordedBackend)
	}
	delErr := c.store.Delete(ctx)
	if delErr == nil || errors.Is(delErr, ErrKeyNotFound) {
		return nil
	}
	if recordedBackend == "" && errors.Is(delErr, ErrKeyStoreUnavailable) {
		return nil
	}
	return delErr
}

func (c *EncryptedCache) ensureKey(ctx context.Context) ([]byte, string, error) {
	if err := c.validateKeyStore(); err != nil {
		return nil, "", err
	}
	key, backendUsed, err := c.getKeyWithBackend(ctx)
	if err == nil && len(key) == cacheKeySize {
		return key, backendUsed, nil
	}
	if err != nil && !errors.Is(err, ErrKeyNotFound) {
		return nil, "", err
	}

	newKey := make([]byte, cacheKeySize)
	defer clear(newKey)
	if _, err := rand.Read(newKey); err != nil {
		return nil, "", fmt.Errorf("generating cache key: %w", err)
	}
	setBackend, err := c.setKeyWithBackend(ctx, newKey)
	if err != nil {
		return nil, "", err
	}

	// Re-read the key immediately so we always encrypt using the canonical key verified in the store.
	verified, readBackend, readErr := c.getKeyWithBackend(ctx)
	if readErr != nil {
		return nil, "", fmt.Errorf("verifying stored cache key: %w", readErr)
	}
	if len(verified) != cacheKeySize {
		clear(verified)
		return nil, "", fmt.Errorf("verifying stored cache key: unexpected key length %d, want %d", len(verified), cacheKeySize)
	}
	if readBackend == "" {
		readBackend = setBackend
	}
	return verified, readBackend, nil
}

func (c *EncryptedCache) validateKeyStore() error {
	if c.store == nil {
		return ErrKeyStoreUnavailable
	}
	return nil
}

type backendKeyGetter interface {
	GetForBackend(ctx context.Context, backend string) ([]byte, error)
}

func (c *EncryptedCache) getKeyForBackend(ctx context.Context, backend string) ([]byte, error) {
	if getter, ok := c.store.(backendKeyGetter); ok && backend != "" {
		return getter.GetForBackend(ctx, backend)
	}
	return c.store.Get(ctx)
}

func (c *EncryptedCache) getKeyWithBackend(ctx context.Context) ([]byte, string, error) {
	if fb, ok := c.store.(*FallbackKeyStore); ok {
		return fb.GetWithBackend(ctx)
	}
	key, err := c.store.Get(ctx)
	if err != nil {
		return nil, "", err
	}
	return key, c.store.Name(), nil
}

func (c *EncryptedCache) setKeyWithBackend(ctx context.Context, key []byte) (string, error) {
	if fb, ok := c.store.(*FallbackKeyStore); ok {
		return fb.SetWithBackend(ctx, key)
	}
	if err := c.store.Set(ctx, key); err != nil {
		return "", err
	}
	return c.store.Name(), nil
}

// IsExpired reports whether entry is older than ttlMs at now. A ttlMs <= 0 never expires by time.
func IsExpired(entry *CacheEntry, ttlMs int64, now time.Time) bool {
	if entry == nil || ttlMs <= 0 {
		return false
	}
	return now.Sub(entry.CreatedAt) > time.Duration(ttlMs)*time.Millisecond
}
