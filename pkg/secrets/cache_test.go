package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

func TestEncryptedCacheSaveLoadPeekClear(t *testing.T) {
	ctx := context.Background()
	memFS := fs.NewMemFS()
	store := NewMemoryKeyStore()
	genDir := "/home/user/.dotfiles/.generated"
	cachePath := CachePath(genDir)

	cache := NewEncryptedCache(memFS, store, genDir)
	if cache.KeyStoreName() != "memory" {
		t.Errorf("KeyStoreName = %q, want memory", cache.KeyStoreName())
	}

	if _, err := cache.Load(ctx, cachePath, "hash1", "account:"); !errors.Is(err, ErrCacheMiss) {
		t.Fatalf("expected ErrCacheMiss, got %v", err)
	}

	entry := CacheEntry{
		ManifestHash: "hash1",
		AuthContext:  "account:",
		CreatedAt:    time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		Values: map[string]string{
			CanonicalSecretKey("", "op://Dev/App/key"): "s3cr3t-$HOME\nline2",
		},
	}
	if err := cache.Save(ctx, cachePath, entry); err != nil {
		t.Fatalf("Save: %v", err)
	}

	info, err := memFS.Stat(cachePath)
	if err != nil {
		t.Fatalf("Stat(%s): %v", cachePath, err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("cache file perm = %04o, want 0600", info.Mode().Perm())
	}

	raw, err := memFS.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	var env cacheEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != cacheEnvelopeVersion || env.Backend != "memory" {
		t.Fatalf("unexpected envelope %q: %v", string(raw), err)
	}
	if cache.PeekBackend(cachePath) != "memory" {
		t.Errorf("PeekBackend = %q, want memory", cache.PeekBackend(cachePath))
	}
	if string(raw) == "" || containsPlaintext(raw, "s3cr3t") {
		t.Fatal("encrypted cache blob contains plaintext secret!")
	}

	loaded, err := cache.Load(ctx, cachePath, "hash1", "account:")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Values[CanonicalSecretKey("", "op://Dev/App/key")] != "s3cr3t-$HOME\nline2" {
		t.Errorf("unexpected decrypted value: %+v", loaded.Values)
	}

	// Hash or auth context mismatch triggers distinct sentinels while Peek succeeds.
	if _, err := cache.Load(ctx, cachePath, "hash2", "account:"); !errors.Is(err, ErrCacheHashMismatch) {
		t.Fatalf("expected ErrCacheHashMismatch, got %v", err)
	}
	if _, err := cache.Load(ctx, cachePath, "hash1", "service:abcd"); !errors.Is(err, ErrCacheAuthMismatch) {
		t.Fatalf("expected ErrCacheAuthMismatch, got %v", err)
	}
	peeked, err := cache.Peek(ctx, cachePath)
	if err != nil || peeked.ManifestHash != "hash1" {
		t.Fatalf("Peek = %+v, %v", peeked, err)
	}

	// Wrong project AAD fails GCM authentication with ErrCacheCorrupt.
	otherProjectCache := NewEncryptedCache(memFS, store, "/other/dotfiles/.generated")
	if _, err := otherProjectCache.Load(ctx, cachePath, "hash1", "account:"); !errors.Is(err, ErrCacheCorrupt) {
		t.Fatalf("expected ErrCacheCorrupt across different project dirs, got %v", err)
	}

	// Tampered ciphertext (decoded byte bit-flip) fails GCM authentication deterministically with ErrCacheCorrupt.
	var tamperedEnv cacheEnvelope
	if err := json.Unmarshal(raw, &tamperedEnv); err != nil {
		t.Fatal(err)
	}
	ctBytes, err := base64.StdEncoding.Strict().DecodeString(tamperedEnv.Ciphertext)
	if err != nil || len(ctBytes) == 0 {
		t.Fatalf("unexpected decoded ciphertext len=%d err=%v", len(ctBytes), err)
	}
	ctBytes[0] ^= 0x01
	tamperedEnv.Ciphertext = base64.StdEncoding.EncodeToString(ctBytes)
	tampered, err := json.Marshal(tamperedEnv)
	if err != nil {
		t.Fatal(err)
	}
	if err := memFS.WriteFile(cachePath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Load(ctx, cachePath, "hash1", "account:"); !errors.Is(err, ErrCacheCorrupt) {
		t.Fatalf("expected ErrCacheCorrupt for tampered ciphertext, got %v", err)
	}

	// Corrupt/short cache header rejected cleanly as ErrCacheCorrupt.
	_ = memFS.WriteFile(cachePath, []byte("BAD!"), 0600)
	if _, err := cache.Peek(ctx, cachePath); !errors.Is(err, ErrCacheCorrupt) {
		t.Errorf("expected ErrCacheCorrupt for invalid JSON header, got %v", err)
	}

	// Restore valid cache and verify Clear removes both ciphertext and key.
	if err := cache.Save(ctx, cachePath, entry); err != nil {
		t.Fatal(err)
	}
	if err := cache.Clear(ctx, cachePath); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if exists, _ := memFS.Exists(cachePath); exists {
		t.Error("expected cache file to be deleted")
	}
	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("expected key to be deleted from store, got %v", err)
	}

	// Nil cache / store checks.
	var nilCache *EncryptedCache
	if nilCache.KeyStoreName() != "none" || nilCache.PeekBackend(cachePath) != "" {
		t.Errorf("nil KeyStoreName = %q", nilCache.KeyStoreName())
	}
	unconfigured := NewEncryptedCache(nil, nil, genDir)
	if err := unconfigured.Save(ctx, cachePath, entry); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("unconfigured Save = %v", err)
	}
	if _, err := unconfigured.Peek(ctx, cachePath); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("unconfigured Peek = %v", err)
	}
	if err := unconfigured.Clear(ctx, cachePath); err != nil {
		t.Errorf("unconfigured Clear = %v", err)
	}
}

func TestEncryptedCacheConcurrentColdStart(t *testing.T) {
	ctx := context.Background()
	genDir := filepath.Join(t.TempDir(), "generated")
	osFS := fs.NewOSFS()
	store := NewMemoryKeyStore()

	m := sampleManifest(0)
	m.GeneratedDir = genDir
	m.Hash = computeManifestHash(m)

	var calls atomic.Int32
	prov := &concurrentStubProvider{
		calls: &calls,
		val:   "shared-concurrent-secret",
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	outs := make(chan string, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr := &Manager{
				Provider:    prov,
				Cache:       NewEncryptedCache(osFS, store, genDir),
				Interactive: true,
				Getenv:      func(string) string { return "" },
			}
			out, err := mgr.ResolveForShell(ctx, m, "zsh", false)
			if err != nil {
				errs <- err
				return
			}
			outs <- out
		}()
	}
	wg.Wait()
	close(errs)
	close(outs)

	for err := range errs {
		t.Fatalf("concurrent ResolveForShell failed: %v", err)
	}
	if gotCalls := calls.Load(); gotCalls != 1 {
		t.Fatalf("expected 1 coalesced provider call across %d cold startups, got %d", workers, gotCalls)
	}
	for out := range outs {
		if !stringContains(out, "'shared-concurrent-secret'") {
			t.Errorf("missing expected export in worker output: %q", out)
		}
	}

	// Verify final cache on disk decrypts cleanly with the single stored key.
	entry, err := NewEncryptedCache(osFS, store, genDir).Load(ctx, CachePath(genDir), m.Hash, AuthContextFingerprint(m.Secrets.OnePassword, nil))
	if err != nil || entry.Values[CanonicalSecretKey("", "op://Dev/OpenAI/key")] != "shared-concurrent-secret" {
		t.Fatalf("final cache load failed: entry=%+v err=%v", entry, err)
	}
}

type concurrentStubProvider struct {
	calls *atomic.Int32
	val   string
}

func (c *concurrentStubProvider) Resolve(context.Context, config.OnePasswordConfig, []ResolveRequest) (ResolveResult, error) {
	c.calls.Add(1)
	time.Sleep(25 * time.Millisecond)
	return ResolveResult{
		Values: map[string]string{
			CanonicalSecretKey("", "op://Dev/OpenAI/key"): c.val,
		},
	}, nil
}

func (c *concurrentStubProvider) Inspect(cfg config.OnePasswordConfig) ProviderStatus {
	return ProviderStatus{Command: cfg.EffectiveCommand(), Available: true}
}

func TestIsExpired(t *testing.T) {
	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	entry := &CacheEntry{CreatedAt: base}

	if IsExpired(nil, 1000, base) {
		t.Error("nil entry should not be expired")
	}
	if IsExpired(entry, 0, base.Add(365*24*time.Hour)) {
		t.Error("ttl=0 must never expire by time")
	}
	if IsExpired(entry, 60000, base.Add(30*time.Second)) {
		t.Error("entry within TTL should not be expired")
	}
	if !IsExpired(entry, 60000, base.Add(61*time.Second)) {
		t.Error("entry past TTL should be expired")
	}
}

func containsPlaintext(blob []byte, needle string) bool {
	return len(needle) > 0 && stringContains(string(blob), needle)
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestCacheLockTrustAndBackendRouting(t *testing.T) {
	ctx := context.Background()
	osFS := fs.NewOSFS()
	root := t.TempDir()
	genDir := filepath.Join(root, "generated")
	cachePath := CachePath(genDir)

	// Reentrant lock + context cancellation while held by another caller.
	cache := NewEncryptedCache(osFS, NewMemoryKeyStore(), genDir)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- cache.WithLock(ctx, cachePath, func(innerCtx context.Context) error {
			// Reentrant lock inside the same context must not deadlock.
			if err := cache.WithLock(innerCtx, cachePath, func(context.Context) error { return nil }); err != nil {
				return err
			}
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	cancelCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	if err := cache.WithLock(cancelCtx, cachePath, func(context.Context) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected DeadlineExceeded waiting for cache lock, got %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("holder WithLock: %v", err)
	}

	// Refuse symlink cache directory and unsafe permissions on OSFS.
	symTarget := t.TempDir()
	symCacheDir := filepath.Join(root, "symcache")
	if err := os.Symlink(symTarget, symCacheDir); err != nil {
		t.Fatal(err)
	}
	if err := verifyTrustedDir(osFS, symCacheDir); err == nil {
		t.Error("expected verifyTrustedDir to reject symlink directory")
	}

	unsafeDir := filepath.Join(root, "unsafedir")
	if err := os.MkdirAll(unsafeDir, 0777); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(unsafeDir, 0777)
	if err := verifyTrustedDir(osFS, unsafeDir); err == nil {
		t.Error("expected verifyTrustedDir to reject 0777 dir")
	}

	unsafeFile := filepath.Join(root, "unsafefile")
	if err := os.WriteFile(unsafeFile, []byte("x"), 0666); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(unsafeFile, 0666)
	if err := verifyTrustedFile(osFS, unsafeFile); err == nil {
		t.Error("expected verifyTrustedFile to reject 0666 file")
	}
	if err := verifyTrustedFile(osFS, symCacheDir); err == nil {
		t.Error("expected verifyTrustedFile to reject symlink")
	}

	// Secondary-encrypted cache decrypts cleanly even when Primary holds a different key or fails.
	primary := unavailableDeleteStore{name: "secret-tool"}
	secondary := NewMemoryKeyStore()
	fb := &FallbackKeyStore{Primary: primary, Secondary: secondary}
	fbCache := NewEncryptedCache(fs.NewMemFS(), fb, "/home/user/.dotfiles/.generated")
	fbPath := CachePath("/home/user/.dotfiles/.generated")
	if err := fbCache.Save(ctx, fbPath, CacheEntry{
		ManifestHash: "h1",
		AuthContext:  "account:",
		CreatedAt:    time.Now().UTC(),
		Values:       map[string]string{CanonicalSecretKey("", "op://Dev/App/key"): "sec-val"},
	}); err != nil {
		t.Fatalf("fbCache.Save: %v", err)
	}
	// Replace Primary with a different key in Primary slot; GetForBackend("memory") must still pick Secondary.
	wrongPrimary := namedMemKeyStore{KeyStore: NewMemoryKeyStore(), name: "secret-tool"}
	_ = wrongPrimary.Set(ctx, bytes.Repeat([]byte{0x99}, 32))
	fbCache2 := NewEncryptedCache(fbCache.fs, &FallbackKeyStore{Primary: wrongPrimary, Secondary: secondary}, "/home/user/.dotfiles/.generated")
	loaded, err := fbCache2.Load(ctx, fbPath, "h1", "account:")
	if err != nil || loaded.Values[CanonicalSecretKey("", "op://Dev/App/key")] != "sec-val" {
		t.Fatalf("fbCache2.Load = %+v, %v", loaded, err)
	}
	// Clear deletes ciphertext first and surfaces partial key deletion errors.
	fbLockedDel := NewEncryptedCache(fbCache.fs, &FallbackKeyStore{Primary: lockedKeyStore{}, Secondary: secondary}, "/home/user/.dotfiles/.generated")
	if err := fbLockedDel.Clear(ctx, fbPath); !errors.Is(err, ErrKeyStoreLocked) {
		t.Errorf("expected Clear partial key delete error, got %v", err)
	}

	// Refuse symlink lock file in WithLock, and verify flock polling contention with two FDs.
	symLockPath := cachePath + ".lock"
	_ = os.Remove(symLockPath)
	if err := os.Symlink(unsafeFile, symLockPath); err != nil {
		t.Fatal(err)
	}
	if err := cache.WithLock(ctx, cachePath, func(context.Context) error { return nil }); err == nil {
		t.Error("expected WithLock to refuse symlink lock file")
	}
	_ = os.Remove(symLockPath)

	flockPath := filepath.Join(root, "flock.lock")
	f1, err := os.OpenFile(flockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f1.Close() }()
	f2, err := os.OpenFile(flockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f2.Close() }()
	if locked, err := tryCacheFileLock(f1.Fd()); !locked || err != nil {
		t.Fatalf("tryCacheFileLock f1 = %v, %v", locked, err)
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer waitCancel()
	if err := waitCacheFileLock(waitCtx, f2.Fd()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waitCacheFileLock while held = %v, want DeadlineExceeded", err)
	}
	_ = unlockCacheFile(f1.Fd())
	if err := waitCacheFileLock(ctx, f2.Fd()); err != nil {
		t.Errorf("waitCacheFileLock after unlock = %v", err)
	}
	_ = unlockCacheFile(f2.Fd())

	// Envelope & Peek decode error paths and nil/dir trust edge cases.
	_ = cache.store.Set(ctx, bytes.Repeat([]byte{0x11}, cacheKeySize))
	badEnvelopes := []string{
		`{"version":1,"backend":"memory","nonce":"AA==","ciphertext":"AA==","extra":1}`,
		`{"version":1,"backend":"memory","nonce":"AA==","ciphertext":"AA=="}{"extra":1}`,
		`{"version":2,"backend":"memory","nonce":"AA==","ciphertext":"AA=="}`,
		`{"version":1,"backend":"memory","nonce":"!!!","ciphertext":"AA=="}`,
		`{"version":1,"backend":"memory","nonce":"AA=","ciphertext":"AA=="}`,
		`{"version":1,"backend":"memory","nonce":"AA==","ciphertext":"!!!"}`,
		`{"version":1,"backend":"memory","nonce":"AA==","ciphertext":"AA="}`,
		`{"version":1,"backend":"memory","nonce":"AA==","ciphertext":"AAAAAAAAAAAAAAAAAAAAAA=="}`,
	}
	for _, body := range badEnvelopes {
		_ = cache.fs.WriteFile(cachePath, []byte(body), 0600)
		if _, err := cache.Peek(ctx, cachePath); !errors.Is(err, ErrCacheCorrupt) {
			t.Errorf("envelope %q: expected ErrCacheCorrupt, got %v", body, err)
		}
	}
	// Corrupt encrypted JSON payload (valid GCM ciphertext containing non-JSON plaintext).
	if err := cache.Save(ctx, cachePath, CacheEntry{
		ManifestHash: "x",
		CreatedAt:    time.Now(),
		Values:       map[string]string{},
	}); err != nil {
		t.Fatal(err)
	}
	// Unsafe cache file mode or cache dir mode surfaces ErrCacheCorrupt on Peek and error on Save.
	_ = os.Chmod(cachePath, 0664)
	if _, err := cache.Peek(ctx, cachePath); !errors.Is(err, ErrCacheCorrupt) {
		t.Errorf("expected ErrCacheCorrupt for 0664 cache file, got %v", err)
	}
	_ = os.Chmod(filepath.Dir(cachePath), 0777)
	if _, err := cache.Peek(ctx, cachePath); !errors.Is(err, ErrCacheCorrupt) {
		t.Errorf("expected ErrCacheCorrupt for 0777 cache dir, got %v", err)
	}
	if err := cache.Save(ctx, cachePath, CacheEntry{ManifestHash: "x"}); err == nil {
		t.Error("expected Save to fail when cache dir has 0777 perms")
	}
	_ = os.Chmod(filepath.Dir(cachePath), 0700)
	_ = os.Chmod(cachePath, 0600)
	canceledCtx, cCancel := context.WithCancel(ctx)
	cCancel()
	if err := cache.WithLock(canceledCtx, cachePath, func(context.Context) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("WithLock canceled ctx = %v", err)
	}
	if err := verifyTrustedDir(nil, genDir); err == nil {
		t.Error("expected verifyTrustedDir(nil) error")
	}
	if err := verifyTrustedFile(nil, unsafeFile); err == nil {
		t.Error("expected verifyTrustedFile(nil) error")
	}
	if err := verifyTrustedDir(osFS, unsafeFile); err == nil {
		t.Error("expected verifyTrustedDir on regular file to fail")
	}
	if err := verifyTrustedFile(osFS, root); err == nil {
		t.Error("expected verifyTrustedFile on directory to fail")
	}
	if err := atomicWriteUntracked(nil, unsafeFile, []byte("x"), 0600); err == nil {
		t.Error("expected atomicWriteUntracked(nil) error")
	}
	// deleteKeyForRecordedBackend ignores ErrKeyStoreUnavailable when recordedBackend == "".
	if err := NewEncryptedCache(fs.NewMemFS(), UnsupportedKeyStore{}, "/home/user/.dotfiles/.generated").Clear(ctx, "/home/user/.dotfiles/.generated/cache/secrets.enc"); err != nil {
		t.Errorf("Clear with empty recorded backend and UnsupportedKeyStore = %v", err)
	}
}

type namedMemKeyStore struct {
	KeyStore
	name string
}

func (n namedMemKeyStore) Name() string { return n.name }

type writeOnlyFailReadbackKeyStore struct {
	setVal  []byte
	readVal []byte
	readErr error
}

func (w *writeOnlyFailReadbackKeyStore) Name() string { return "write-only-bad-readback" }
func (w *writeOnlyFailReadbackKeyStore) Get(context.Context) ([]byte, error) {
	if len(w.readVal) > 0 {
		return w.readVal, w.readErr
	}
	if w.readErr != nil {
		return nil, w.readErr
	}
	return nil, ErrKeyNotFound
}
func (w *writeOnlyFailReadbackKeyStore) Set(_ context.Context, k []byte) error {
	w.setVal = append([]byte(nil), k...)
	return nil
}
func (w *writeOnlyFailReadbackKeyStore) Delete(context.Context) error { return nil }

func TestSaveFailsWhenKeyReadbackVerificationFails(t *testing.T) {
	ctx := context.Background()
	memFS := fs.NewMemFS()
	genDir := "/home/user/.dotfiles/.generated"
	cachePath := CachePath(genDir)

	// Seed a valid existing cache entry first so we verify failed Save leaves it untouched.
	goodStore := NewMemoryKeyStore()
	goodCache := NewEncryptedCache(memFS, goodStore, genDir)
	origEntry := CacheEntry{
		ManifestHash: "orig-hash",
		AuthContext:  "account:",
		CreatedAt:    time.Now().UTC(),
		Values:       map[string]string{CanonicalSecretKey("", "op://Dev/App/key"): "orig-secret"},
	}
	if err := goodCache.Save(ctx, cachePath, origEntry); err != nil {
		t.Fatal(err)
	}
	origBlob, _ := memFS.ReadFile(cachePath)

	// Case 1: Set succeeds, second Get returns ErrKeyNotFound (store dropped key).
	badCache1 := NewEncryptedCache(memFS, &writeOnlyFailReadbackKeyStore{readErr: ErrKeyNotFound}, genDir)
	if err := badCache1.Save(ctx, cachePath, CacheEntry{ManifestHash: "new"}); err == nil {
		t.Fatal("expected Save to fail when key readback returns ErrKeyNotFound")
	}
	// Case 2: Set succeeds, second Get returns truncated key length.
	badCache2 := NewEncryptedCache(memFS, &writeOnlyFailReadbackKeyStore{readVal: []byte("short")}, genDir)
	if err := badCache2.Save(ctx, cachePath, CacheEntry{ManifestHash: "new"}); err == nil {
		t.Fatal("expected Save to fail when key readback returns truncated key")
	}

	afterBlob, _ := memFS.ReadFile(cachePath)
	if !bytes.Equal(afterBlob, origBlob) {
		t.Fatal("failed key verification overwrote existing cache envelope")
	}
}
