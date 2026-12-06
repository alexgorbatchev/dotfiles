package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

type cacheLockContextKey struct{}

type processCacheLock struct {
	token chan struct{}
	refs  int
}

var processCacheLocks = struct {
	sync.Mutex
	entries map[string]*processCacheLock
}{entries: make(map[string]*processCacheLock)}

func acquireProcessCacheLock(ctx context.Context, key string) (func(), error) {
	processCacheLocks.Lock()
	entry := processCacheLocks.entries[key]
	if entry == nil {
		entry = &processCacheLock{token: make(chan struct{}, 1)}
		processCacheLocks.entries[key] = entry
	}
	entry.refs++
	processCacheLocks.Unlock()

	unref := func() {
		processCacheLocks.Lock()
		defer processCacheLocks.Unlock()
		entry.refs--
		if entry.refs == 0 {
			delete(processCacheLocks.entries, key)
		}
	}

	select {
	case entry.token <- struct{}{}:
		return func() { <-entry.token; unref() }, nil
	case <-ctx.Done():
		unref()
		return nil, ctx.Err()
	}
}

// WithLock acquires a reentrant per-cache-path in-process and interprocess file lock
// to serialize keystore initialization, encrypted cache writes, and cache clears.
func (c *EncryptedCache) WithLock(ctx context.Context, cachePath string, fn func(context.Context) error) (err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil || c.fs == nil {
		return fn(ctx)
	}

	key := filepath.Clean(cachePath)
	held, _ := ctx.Value(cacheLockContextKey{}).(map[string]bool)
	if held[key] {
		return fn(ctx)
	}

	release, err := acquireProcessCacheLock(ctx, key)
	if err != nil {
		return fmt.Errorf("waiting for secret cache lock: %w", err)
	}
	defer release()

	dir := filepath.Dir(cachePath)
	if err := c.fs.MkdirAll(dir, cacheDirMode); err != nil {
		return fmt.Errorf("creating cache directory for lock: %w", err)
	}
	if err := verifyTrustedDir(c.fs, dir); err != nil {
		return err
	}
	lockPath := key + ".lock"
	if err := refuseSymlinkIfExists(c.fs, lockPath); err != nil {
		return err
	}

	// Never unlink the lock file: waiters may hold the inode across handoffs.
	file, err := c.fs.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, cacheFileMode)
	if err != nil {
		return fmt.Errorf("opening secret cache lock %q: %w", lockPath, err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	if handle, ok := file.(interface{ Fd() uintptr }); ok {
		if lockErr := waitCacheFileLock(ctx, handle.Fd()); lockErr != nil {
			return fmt.Errorf("acquiring secret cache lock %q: %w", lockPath, lockErr)
		}
		defer func() { err = errors.Join(err, unlockCacheFile(handle.Fd())) }()
	}

	next := make(map[string]bool, len(held)+1)
	for k, v := range held {
		next[k] = v
	}
	next[key] = true
	return fn(context.WithValue(ctx, cacheLockContextKey{}, next))
}

func waitCacheFileLock(ctx context.Context, fd uintptr) error {
	for {
		locked, err := tryCacheFileLock(fd)
		if err != nil || locked {
			return err
		}
		timer := time.NewTimer(15 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Unused helper reference guard in case fs import is checked across platforms.
var _ fs.FS
