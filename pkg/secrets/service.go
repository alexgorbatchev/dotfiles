package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
)

// EnsureStatus classifies the result of EnsureFresh without exposing resolved values.
type EnsureStatus string

const (
	EnsureStatusSkipped        EnsureStatus = "skipped"
	EnsureStatusFresh          EnsureStatus = "fresh"
	EnsureStatusSynced         EnsureStatus = "synced"
	EnsureStatusNonInteractive EnsureStatus = "skipped-noninteractive"
)

// EnsureOutcome describes what EnsureFresh did.
type EnsureOutcome struct {
	Status  EnsureStatus
	Summary SyncSummary
}

// SyncSummary describes the outcome of refreshing secrets from 1Password into cache.
type SyncSummary struct {
	Resolved        int      `json:"resolved"`
	OptionalSkipped int      `json:"optionalSkipped"`
	Warnings        []string `json:"warnings,omitempty"`
	CacheSaved      bool     `json:"cacheSaved"`
	CacheBackend    string   `json:"cacheBackend,omitempty"`
}

// Manager coordinates secret resolution, encrypted caching, and shell export generation.
type Manager struct {
	Provider    Provider
	Cache       *EncryptedCache
	Interactive bool
	Getenv      func(string) string
	Now         func() time.Time
	Logger      *logger.Logger
}

func (m *Manager) getenv(key string) string {
	if m.Getenv != nil {
		return m.Getenv(key)
	}
	return os.Getenv(key)
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) warn(msg string) {
	if m.Logger != nil {
		m.Logger.WithTag("secrets").Warn(logger.Message(msg))
	}
}

func (m *Manager) debug(msg string) {
	if m.Logger != nil {
		m.Logger.WithTag("secrets").Debug(logger.Message(msg))
	}
}

func (m *Manager) isNonInteractiveAccount(cfg config.OnePasswordConfig) bool {
	return EffectiveMode(cfg, m.getenv) == config.OnePasswordModeAccount && (!m.Interactive || !cfg.IsPromptEnabled())
}

// EnsureFresh checks whether manifest has enabled cached secrets that are already fresh
// and matching the active auth context, and otherwise refreshes them when permitted.
func (m *Manager) EnsureFresh(ctx context.Context, manifest *Manifest) (EnsureOutcome, error) {
	if manifest == nil || !manifest.HasSecrets() || !manifest.Secrets.Cache.IsEnabled() {
		return EnsureOutcome{Status: EnsureStatusSkipped}, nil
	}
	if m.getenv(resolvingEnvVar) == "1" {
		return EnsureOutcome{}, fmt.Errorf("recursive secret resolution detected (%s=1); ensure the `op` tool itself does not depend on 1Password-backed shell environment variables", resolvingEnvVar)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cachePath := CachePath(manifest.GeneratedDir)
	authFP := AuthContextFingerprint(manifest.Secrets.OnePassword, m.getenv)

	var outcome EnsureOutcome
	err := m.withCacheLock(ctx, cachePath, func(ctx context.Context) error {
		if m.Cache != nil {
			if entry, loadErr := m.Cache.Load(ctx, cachePath, manifest.Hash, authFP); loadErr == nil && !IsExpired(entry, manifest.Secrets.Cache.TTL, m.now()) {
				outcome = EnsureOutcome{Status: EnsureStatusFresh}
				return nil
			}
		}
		if m.isNonInteractiveAccount(manifest.Secrets.OnePassword) {
			outcome = EnsureOutcome{Status: EnsureStatusNonInteractive}
			return nil
		}
		summary, syncErr := m.Sync(ctx, manifest)
		outcome = EnsureOutcome{Status: EnsureStatusSynced, Summary: summary}
		return syncErr
	})
	return outcome, err
}

// Sync resolves every unique secret declared in manifest via Provider and persists the
// encrypted cache when caching is enabled. Returns *CacheSaveError if persistence fails.
func (m *Manager) Sync(ctx context.Context, manifest *Manifest) (SyncSummary, error) {
	var summary SyncSummary
	if manifest == nil || !manifest.HasSecrets() {
		return summary, nil
	}
	if m.Provider == nil {
		return summary, fmt.Errorf("secrets provider is nil")
	}
	if m.getenv(resolvingEnvVar) == "1" {
		return summary, fmt.Errorf("recursive secret resolution detected (%s=1); ensure the `op` tool itself does not depend on 1Password-backed shell environment variables", resolvingEnvVar)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cachePath := CachePath(manifest.GeneratedDir)
	err := m.withCacheLock(ctx, cachePath, func(ctx context.Context) error {
		reqs := collectManifestRequests(manifest)
		res, resolveErr := m.Provider.Resolve(ctx, manifest.Secrets.OnePassword, reqs)
		summary.Warnings = append(summary.Warnings, res.Warnings...)
		summary.OptionalSkipped = res.OptionalSkipped
		summary.Resolved = len(res.Values)

		for _, w := range res.Warnings {
			m.warn(w)
		}
		if resolveErr != nil {
			return resolveErr
		}

		if manifest.Secrets.Cache.IsEnabled() && m.Cache != nil {
			summary.CacheBackend = m.Cache.KeyStoreName()
			authFP := AuthContextFingerprint(manifest.Secrets.OnePassword, m.getenv)
			entry := CacheEntry{
				ManifestHash: manifest.Hash,
				AuthContext:  authFP,
				CreatedAt:    m.now().UTC(),
				Values:       res.Values,
			}
			if saveErr := m.Cache.Save(ctx, cachePath, entry); saveErr != nil {
				return &CacheSaveError{Backend: summary.CacheBackend, Err: saveErr}
			}
			summary.CacheSaved = true
		}
		return nil
	})
	return summary, err
}

// ResolveForShell returns formatted shell exports for sh, using the encrypted cache
// when fresh and coalescing concurrent cold-cache resolution under an interprocess lock.
// If some tools fail while others resolve, partial exports are returned alongside the error.
func (m *Manager) ResolveForShell(ctx context.Context, manifest *Manifest, sh string, refresh bool) (string, error) {
	if manifest == nil || !manifest.HasShell(sh) {
		return "", nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sm := manifest.Shells[sh]
	cacheEnabled := manifest.Secrets.Cache.IsEnabled() && m.Cache != nil
	cachePath := CachePath(manifest.GeneratedDir)
	authMode := AuthModeLabel(manifest.Secrets.OnePassword, m.getenv)
	authFP := AuthContextFingerprint(manifest.Secrets.OnePassword, m.getenv)
	nonInteractiveAccount := m.isNonInteractiveAccount(manifest.Secrets.OnePassword)

	staleEntry, exports, skipResolve, err := m.tryCachedExports(ctx, cachePath, manifest, sh, authMode, authFP, refresh, cacheEnabled, nonInteractiveAccount)
	if err != nil {
		return "", err
	}
	if exports != "" {
		return exports, nil
	}
	if skipResolve {
		return "", nil
	}
	if nonInteractiveAccount {
		if staleEntry != nil {
			m.debug("Serving expired encrypted secret cache in non-interactive shell; run `dotfiles secrets load --refresh` or `dotfiles secrets sync` to refresh.")
			return FormatShellExportsWithOptions(sh, manifest, staleEntry.Values, ExportOptions{AuthMode: authMode})
		}
		m.warn("Encrypted secret cache is unavailable in this non-interactive shell; run `dotfiles secrets sync` in an interactive terminal or set OP_SERVICE_ACCOUNT_TOKEN.")
		return "", nil
	}
	if m.getenv(resolvingEnvVar) == "1" {
		return "", fmt.Errorf("recursive secret resolution detected (%s=1); ensure the `op` tool itself does not depend on 1Password-backed shell environment variables", resolvingEnvVar)
	}

	var resultExports string
	err = m.withCacheLock(ctx, cachePath, func(ctx context.Context) error {
		// Re-check cache inside lock so N parallel cold shell startups share a single prompt & save.
		if !refresh && cacheEnabled {
			staleInner, hitExports, _, loadErr := m.tryCachedExports(ctx, cachePath, manifest, sh, authMode, authFP, false, cacheEnabled, false)
			if loadErr == nil && hitExports != "" {
				resultExports = hitExports
				return nil
			}
			if staleInner != nil {
				staleEntry = staleInner
			}
		}

		if m.Provider == nil {
			return fmt.Errorf("secrets provider is nil")
		}

		reqs := requestsForShell(manifest, sm)
		// When caching is enabled, sync the full manifest so other shells stay cached in one prompt.
		if cacheEnabled {
			reqs = collectManifestRequests(manifest)
		}

		res, resolveErr := m.Provider.Resolve(ctx, manifest.Secrets.OnePassword, reqs)
		for _, w := range res.Warnings {
			m.warn(w)
		}
		if resolveErr != nil {
			if len(res.Values) == 0 && staleEntry != nil {
				m.warn(fmt.Sprintf("Failed refreshing secrets (%v); serving cached values.", resolveErr))
				staleOut, fmtErr := FormatShellExportsWithOptions(sh, manifest, staleEntry.Values, ExportOptions{AuthMode: authMode})
				if fmtErr != nil {
					return fmtErr
				}
				resultExports = staleOut
				return nil
			}
			if len(res.Values) > 0 {
				partialOut, fmtErr := FormatShellExportsWithOptions(sh, manifest, res.Values, ExportOptions{AuthMode: authMode, AllowPartial: true})
				if fmtErr == nil {
					resultExports = partialOut
				}
			}
			return resolveErr
		}

		if cacheEnabled {
			entry := CacheEntry{
				ManifestHash: manifest.Hash,
				AuthContext:  authFP,
				CreatedAt:    m.now().UTC(),
				Values:       res.Values,
			}
			if saveErr := m.Cache.Save(ctx, cachePath, entry); saveErr != nil {
				if errors.Is(saveErr, ErrKeyStoreUnavailable) {
					m.debug(fmt.Sprintf("Skipping encrypted secret cache (%s): %v", m.Cache.KeyStoreName(), saveErr))
				} else {
					m.warn(fmt.Sprintf("Could not save encrypted secret cache (%s): %v", m.Cache.KeyStoreName(), saveErr))
				}
			}
		}

		formatted, fmtErr := FormatShellExportsWithOptions(sh, manifest, res.Values, ExportOptions{AuthMode: authMode})
		if fmtErr != nil {
			return fmtErr
		}
		resultExports = formatted
		return nil
	})
	return resultExports, err
}

func (m *Manager) tryCachedExports(ctx context.Context, cachePath string, manifest *Manifest, sh, authMode, authFP string, refresh, cacheEnabled, nonInteractiveAccount bool) (*CacheEntry, string, bool, error) {
	if refresh || !cacheEnabled || m.Cache == nil {
		return nil, "", false, nil
	}
	entry, err := m.Cache.Load(ctx, cachePath, manifest.Hash, authFP)
	switch {
	case err == nil:
		if !IsExpired(entry, manifest.Secrets.Cache.TTL, m.now()) {
			out, fmtErr := FormatShellExportsWithOptions(sh, manifest, entry.Values, ExportOptions{AuthMode: authMode})
			return nil, out, false, fmtErr
		}
		return entry, "", false, nil
	case errors.Is(err, ErrCacheMiss), errors.Is(err, ErrCacheHashMismatch), errors.Is(err, ErrCacheAuthMismatch), errors.Is(err, ErrCacheCorrupt):
		m.debug(fmt.Sprintf("Secret cache miss (%v)", err))
		return nil, "", false, nil
	case errors.Is(err, ErrKeyStoreUnavailable):
		m.debug(fmt.Sprintf("Secret keystore unavailable (%v)", err))
		return nil, "", false, nil
	case errors.Is(err, ErrKeyStoreLocked):
		if nonInteractiveAccount {
			m.warn("Keyring is locked; skipping cached secret load. Unlock your keyring or run `dotfiles secrets sync`.")
			return nil, "", true, nil
		}
		m.debug(fmt.Sprintf("Keyring locked, falling back to 1Password CLI: %v", err))
		return nil, "", false, nil
	default:
		m.debug(fmt.Sprintf("Secret cache unusable (%v)", err))
		return nil, "", false, nil
	}
}

func (m *Manager) withCacheLock(ctx context.Context, cachePath string, fn func(context.Context) error) error {
	if m.Cache != nil {
		return m.Cache.WithLock(ctx, cachePath, fn)
	}
	return fn(ctx)
}

func collectManifestRequests(manifest *Manifest) []ResolveRequest {
	var reqs []ResolveRequest
	for _, sh := range supportedShells {
		sm, ok := manifest.Shells[sh]
		if !ok {
			continue
		}
		reqs = append(reqs, requestsForShell(manifest, sm)...)
	}
	return reqs
}

func requestsForShell(manifest *Manifest, sm ShellManifest) []ResolveRequest {
	reqs := make([]ResolveRequest, 0, len(sm.Vars))
	for _, v := range sm.Vars {
		reqs = append(reqs, ResolveRequest{
			Name:     v.Name,
			Tool:     v.Tool,
			Ref:      v.Ref,
			Account:  EffectiveRefAccount(manifest.Secrets.OnePassword, v.Account),
			Optional: v.Optional,
		})
	}
	return reqs
}
