package secrets

import (
	"bytes"
	"context"
	"errors"
	osexec "os/exec"
	"strings"
	"testing"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
)

type stubProvider struct {
	calls  int
	result ResolveResult
	err    error
}

func (s *stubProvider) Resolve(_ context.Context, _ config.OnePasswordConfig, _ []ResolveRequest) (ResolveResult, error) {
	s.calls++
	return s.result, s.err
}

func (s *stubProvider) Inspect(cfg config.OnePasswordConfig) ProviderStatus {
	return ProviderStatus{Command: cfg.EffectiveCommand(), Available: true}
}

type lockedKeyStore struct{}

func (lockedKeyStore) Name() string                        { return "locked-mock" }
func (lockedKeyStore) Get(context.Context) ([]byte, error) { return nil, ErrKeyStoreLocked }
func (lockedKeyStore) Set(context.Context, []byte) error   { return ErrKeyStoreLocked }
func (lockedKeyStore) Delete(context.Context) error        { return ErrKeyStoreLocked }

func sampleManifest(ttlMs int64) *Manifest {
	m, _ := BuildManifest([]*config.ToolConfig{
		{
			Name: "openai",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"OPENAI_API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/OpenAI/key"},
						"OPT_KEY":        {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Opt/key", Optional: true},
					},
				},
				Powershell: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"OPENAI_API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/OpenAI/key"},
					},
				},
			},
		},
	}, &config.ProjectConfig{
		Paths: config.PathsConfig{GeneratedDir: "/home/user/.dotfiles/.generated"},
		Secrets: config.SecretsConfig{
			Cache: config.CacheConfig{TTL: ttlMs},
		},
	})
	return m
}

func TestFormatShellExportsQuoting(t *testing.T) {
	m := sampleManifest(0)
	vals := map[string]string{
		CanonicalSecretKey("", "op://Dev/OpenAI/key"): "val'with\"quotes $HOME $(id) `uname`\nnextline",
	}

	zshOut, err := FormatShellExports("zsh", m, vals)
	if err != nil {
		t.Fatalf("FormatShellExports(zsh): %v", err)
	}
	if !strings.Contains(zshOut, "export OPENAI_API_KEY=$'") {
		t.Errorf("expected $'...' POSIX quoting for newline secret, got:\n%s", zshOut)
	}
	if !strings.Contains(zshOut, "export "+HashEnvVar+"=") || !strings.Contains(zshOut, "export "+AuthEnvVar+"=") {
		t.Errorf("expected %s and %s exports, got:\n%s", HashEnvVar, AuthEnvVar, zshOut)
	}
	if strings.Contains(zshOut, "OPT_KEY") {
		t.Errorf("skipped optional key should not be exported, got:\n%s", zshOut)
	}

	// Zsh `=cmd` / `a:=cmd` must always single-quote so zsh EQUALS expansion does not rewrite values.
	zshEqManifest, _ := BuildManifest([]*config.ToolConfig{
		{
			Name: "eqtool",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"EQ_START": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Eq/start"},
						"EQ_MID":   {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Eq/mid"},
					},
				},
			},
		},
	}, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/home/user/.dotfiles/.generated"}})
	eqOut, err := FormatShellExports("zsh", zshEqManifest, map[string]string{
		CanonicalSecretKey("", "op://Dev/Eq/start"): "=ls",
		CanonicalSecretKey("", "op://Dev/Eq/mid"):   "a:=ls",
	})
	if err != nil {
		t.Fatalf("FormatShellExports eq: %v", err)
	}
	if !strings.Contains(eqOut, "export EQ_START='=ls'") || !strings.Contains(eqOut, "export EQ_MID='a:=ls'") {
		t.Fatalf("expected strict single quoting for =ls/a:=ls, got:\n%s", eqOut)
	}
	if zshBin, err := osexec.LookPath("zsh"); err == nil {
		evalScript := eqOut + "\nprintf '%s|%s' \"$EQ_START\" \"$EQ_MID\""
		evalOut, evalErr := osexec.Command(zshBin, "-fc", evalScript).Output()
		if evalErr != nil {
			t.Fatalf("zsh -fc eval failed: %v", evalErr)
		}
		if string(evalOut) != "=ls|a:=ls" {
			t.Fatalf("zsh evaluated eq secrets to %q, want '=ls|a:=ls'", string(evalOut))
		}
	}

	// PowerShell typographic single quotes must all be doubled.
	psOut, err := FormatShellExports("powershell", m, map[string]string{
		CanonicalSecretKey("", "op://Dev/OpenAI/key"): "x\u2018\u2019\u201a\u201b; iwr evil",
	})
	if err != nil {
		t.Fatalf("FormatShellExports(powershell): %v", err)
	}
	if !strings.Contains(psOut, "$env:OPENAI_API_KEY = 'x\u2018\u2018\u2019\u2019\u201a\u201a\u201b\u201b; iwr evil'") {
		t.Errorf("unexpected powershell smart-quote escaping:\n%s", psOut)
	}

	// Missing required value returns error unless AllowPartial is requested.
	if _, err := FormatShellExports("zsh", m, map[string]string{}); err == nil {
		t.Error("expected error when required secret is missing")
	}
	partialOut, err := FormatShellExportsWithOptions("zsh", m, map[string]string{}, ExportOptions{AllowPartial: true})
	if err != nil || partialOut != "" {
		t.Errorf("empty partial exports = %q, %v", partialOut, err)
	}
	// Nil or empty shell returns empty output cleanly, and invalid env names are rejected.
	if out, err := FormatShellExports("zsh", nil, vals); err != nil || out != "" {
		t.Errorf("nil manifest FormatShellExports = %q, %v", out, err)
	}
	badManifest := &Manifest{
		Shells: map[string]ShellManifest{
			"zsh": {Vars: []ManifestVar{{Name: "PATH", Ref: "op://Dev/X/k"}}},
		},
	}
	if _, err := FormatShellExports("zsh", badManifest, vals); err == nil {
		t.Error("expected FormatShellExports to reject reserved env var PATH")
	}
}

func TestManagerSyncAndResolveModes(t *testing.T) {
	ctx := context.Background()
	memFS := fs.NewMemFS()
	store := NewMemoryKeyStore()
	genDir := "/home/user/.dotfiles/.generated"
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	prov := &stubProvider{
		result: ResolveResult{
			Values: map[string]string{
				CanonicalSecretKey("", "op://Dev/OpenAI/key"): "sk-test-123",
			},
			OptionalSkipped: 1,
			Warnings:        []string{"optional missing"},
		},
	}

	var logBuf bytes.Buffer
	log := logger.New(logger.Config{Writer: &logBuf, Level: logger.LogLevelVerbose})

	m := sampleManifest(60000) // 60s TTL
	mgr := &Manager{
		Provider:    prov,
		Cache:       NewEncryptedCache(memFS, store, genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Now:         func() time.Time { return now },
		Logger:      log,
	}

	summary, err := mgr.Sync(ctx, m)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if summary.Resolved != 1 || !summary.CacheSaved || summary.CacheBackend != "memory" {
		t.Fatalf("unexpected SyncSummary: %+v", summary)
	}

	// Warm hit: provider must NOT be called again (even in non-interactive mode!).
	prov.calls = 0
	mgr.Interactive = false
	out, err := mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil {
		t.Fatalf("ResolveForShell warm: %v", err)
	}
	if prov.calls != 0 || !strings.Contains(out, "export OPENAI_API_KEY='sk-test-123'") {
		t.Fatalf("expected warm cache hit without provider call, calls=%d out=%q", prov.calls, out)
	}

	// Switching OP_SERVICE_ACCOUNT_TOKEN triggers auth context miss rather than reusing account cache.
	mgr.Getenv = func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return "ops_token_one"
		}
		return ""
	}
	prov.result.Values[CanonicalSecretKey("", "op://Dev/OpenAI/key")] = "sk-service-1"
	outSvc, err := mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil {
		t.Fatalf("ResolveForShell switched to service: %v", err)
	}
	if prov.calls != 1 || !strings.Contains(outSvc, "export OPENAI_API_KEY='sk-service-1'") || !strings.Contains(outSvc, "export __DOTFILES_SECRETS_AUTH='service'") {
		t.Fatalf("expected service-mode resolve on context change, calls=%d out=%q", prov.calls, outSvc)
	}

	// Switching to a second service token must also bypass the first service token's cache.
	mgr.Getenv = func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return "ops_token_two"
		}
		return ""
	}
	prov.result.Values[CanonicalSecretKey("", "op://Dev/OpenAI/key")] = "sk-service-2"
	outSvc2, err := mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil {
		t.Fatalf("ResolveForShell second service token: %v", err)
	}
	if prov.calls != 2 || !strings.Contains(outSvc2, "export OPENAI_API_KEY='sk-service-2'") {
		t.Fatalf("expected re-resolve on second token, calls=%d out=%q", prov.calls, outSvc2)
	}

	// Restore matching account context & expire TTL to test non-interactive stale serving.
	mgr.Getenv = func(string) string { return "" }
	mgr.Interactive = true
	prov.result.Values[CanonicalSecretKey("", "op://Dev/OpenAI/key")] = "sk-account-fresh"
	if _, err := mgr.Sync(ctx, m); err != nil {
		t.Fatalf("Sync account: %v", err)
	}
	prov.calls = 0
	mgr.Interactive = false
	mgr.Now = func() time.Time { return now.Add(2 * time.Minute) }
	out, err = mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil {
		t.Fatalf("ResolveForShell expired non-interactive: %v", err)
	}
	if prov.calls != 0 || !strings.Contains(out, "export OPENAI_API_KEY='sk-account-fresh'") {
		t.Fatalf("expected stale cache without provider call, calls=%d out=%q", prov.calls, out)
	}

	// Cold cache in non-interactive account mode warns and returns empty output (exit 0).
	if err := mgr.Cache.Clear(ctx, CachePath(genDir)); err != nil {
		t.Fatal(err)
	}
	prov.calls = 0
	logBuf.Reset()
	out, err = mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil {
		t.Fatalf("ResolveForShell cold non-interactive: %v", err)
	}
	if prov.calls != 0 || out != "" || !strings.Contains(logBuf.String(), "dotfiles secrets sync") {
		t.Fatalf("expected non-interactive skip warning, calls=%d out=%q log=%q", prov.calls, out, logBuf.String())
	}
}

func TestManagerPartialFailureAndEnsureFresh(t *testing.T) {
	ctx := context.Background()
	memFS := fs.NewMemFS()
	store := NewMemoryKeyStore()
	genDir := "/home/user/.dotfiles/.generated"

	m, _ := BuildManifest([]*config.ToolConfig{
		{
			Name: "good-tool",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"GOOD_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Good/key"},
					},
				},
			},
		},
		{
			Name: "broken-tool",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"BAD_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Bad/key"},
					},
				},
			},
		},
	}, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: genDir}})

	partialProv := &stubProvider{
		result: ResolveResult{
			Values: map[string]string{
				CanonicalSecretKey("", "op://Dev/Good/key"): "good-val",
			},
		},
		err: errors.New("[broken-tool] BAD_KEY: not found"),
	}

	mgr := &Manager{
		Provider:    partialProv,
		Cache:       NewEncryptedCache(memFS, store, genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
	}
	out, err := mgr.ResolveForShell(ctx, m, "zsh", false)
	if err == nil {
		t.Fatal("expected error when broken-tool ref failed")
	}
	if !strings.Contains(out, "export GOOD_KEY='good-val'") {
		t.Fatalf("expected healthy GOOD_KEY to be exported alongside error, got %q", out)
	}
	if strings.Contains(out, HashEnvVar) || strings.Contains(out, AuthEnvVar) {
		t.Fatalf("partial export must omit completion markers %s/%s, got:\n%s", HashEnvVar, AuthEnvVar, out)
	}

	// Cross-shell batch failure: Bash vars all resolve while zsh-only required var fails ->
	// partial Bash output must STILL omit completion markers so shell startup never marks complete!
	crossM, _ := BuildManifest([]*config.ToolConfig{
		{
			Name: "bash-only",
			ShellConfigs: &config.ShellConfigs{
				Bash: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"BASH_OK": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Bash/ok"},
					},
				},
			},
		},
		{
			Name: "zsh-only",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"ZSH_FAIL": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Zsh/fail"},
					},
				},
			},
		},
	}, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: genDir}})
	crossProv := &stubProvider{
		result: ResolveResult{
			Values: map[string]string{
				CanonicalSecretKey("", "op://Dev/Bash/ok"): "bash-val",
			},
		},
		err: errors.New("[zsh-only] ZSH_FAIL: not found"),
	}
	crossMgr := &Manager{
		Provider:    crossProv,
		Cache:       NewEncryptedCache(fs.NewMemFS(), NewMemoryKeyStore(), genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
	}
	crossOut, crossErr := crossMgr.ResolveForShell(ctx, crossM, "bash", false)
	if crossErr == nil {
		t.Fatal("expected error when zsh-only secret failed during full cached batch")
	}
	if !strings.Contains(crossOut, "export BASH_OK='bash-val'") {
		t.Fatalf("expected resolved Bash var in partial output, got %q", crossOut)
	}
	if strings.Contains(crossOut, HashEnvVar) || strings.Contains(crossOut, AuthEnvVar) {
		t.Fatalf("cross-shell partial export must omit completion markers %s/%s, got:\n%s", HashEnvVar, AuthEnvVar, crossOut)
	}

	// PowerShell CRLF and typographic quotes format onto a single line preserving exact \r and \n.
	psM, _ := BuildManifest([]*config.ToolConfig{
		{
			Name: "ps-crlf",
			ShellConfigs: &config.ShellConfigs{
				Powershell: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"PS_MULTILINE": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/PS/multi"},
					},
				},
			},
		},
	}, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: genDir}})
	psOut, err := FormatShellExports("powershell", psM, map[string]string{
		CanonicalSecretKey("", "op://Dev/PS/multi"): "first\r\nsecond’\n",
	})
	if err != nil {
		t.Fatalf("FormatShellExports powershell CRLF: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(psOut, "\n"), "\n") {
		if !strings.HasPrefix(line, "$env:") {
			t.Fatalf("expected every PowerShell export assignment on a single line, got:\n%s", psOut)
		}
	}
	if !strings.Contains(psOut, "(@('first', [char]13, [char]10, 'second’’', [char]10) -join '')") {
		t.Fatalf("unexpected PowerShell CRLF quoting:\n%s", psOut)
	}

	// Recursive resolution (DOTFILES_RESOLVING_SECRETS=1) fails immediately BEFORE acquiring cache lock.
	lockDir := t.TempDir()
	lockCache := NewEncryptedCache(fs.NewOSFS(), NewMemoryKeyStore(), lockDir)
	lockPath := CachePath(lockDir)
	entered := make(chan struct{})
	release := make(chan struct{})
	lockDone := make(chan error, 1)
	go func() {
		lockDone <- lockCache.WithLock(ctx, lockPath, func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	recursiveMgr := &Manager{
		Provider:    &stubProvider{},
		Cache:       lockCache,
		Interactive: false,
		Getenv: func(k string) string {
			if k == resolvingEnvVar {
				return "1"
			}
			if k == "OP_SERVICE_ACCOUNT_TOKEN" {
				return "ops_tok"
			}
			return ""
		},
	}
	recM := sampleManifest(0)
	recM.GeneratedDir = lockDir
	recM.Hash = computeManifestHash(recM)
	recErrCh := make(chan error, 3)
	go func() {
		_, e := recursiveMgr.ResolveForShell(ctx, recM, "zsh", false)
		recErrCh <- e
	}()
	go func() {
		_, e := recursiveMgr.Sync(ctx, recM)
		recErrCh <- e
	}()
	go func() {
		_, e := recursiveMgr.EnsureFresh(ctx, recM)
		recErrCh <- e
	}()
	for i := 0; i < 3; i++ {
		select {
		case e := <-recErrCh:
			if e == nil || !strings.Contains(e.Error(), resolvingEnvVar) {
				t.Errorf("expected immediate recursive resolution error, got %v", e)
			}
		case <-time.After(300 * time.Millisecond):
			t.Fatal("recursive resolution blocked on held parent cache lock")
		}
	}
	close(release)
	if err := <-lockDone; err != nil {
		t.Fatal(err)
	}

	// EnsureFresh states:
	outcome, err := mgr.EnsureFresh(ctx, nil)
	if err != nil || outcome.Status != EnsureStatusSkipped {
		t.Fatalf("EnsureFresh(nil) = %+v, %v", outcome, err)
	}

	fullProv := &stubProvider{
		result: ResolveResult{
			Values: map[string]string{
				CanonicalSecretKey("", "op://Dev/Good/key"): "good-val",
				CanonicalSecretKey("", "op://Dev/Bad/key"):  "fixed-val",
			},
		},
	}
	mgr.Provider = fullProv
	mgr.Interactive = false
	outcome, err = mgr.EnsureFresh(ctx, m)
	if err != nil || outcome.Status != EnsureStatusNonInteractive {
		t.Fatalf("EnsureFresh non-interactive = %+v, %v", outcome, err)
	}

	mgr.Interactive = true
	outcome, err = mgr.EnsureFresh(ctx, m)
	if err != nil || outcome.Status != EnsureStatusSynced || fullProv.calls != 1 {
		t.Fatalf("EnsureFresh sync = %+v, %v, calls=%d", outcome, err, fullProv.calls)
	}

	outcome, err = mgr.EnsureFresh(ctx, m)
	if err != nil || outcome.Status != EnsureStatusFresh || fullProv.calls != 1 {
		t.Fatalf("EnsureFresh warm hit = %+v, %v, calls=%d", outcome, err, fullProv.calls)
	}
}

func TestManagerLockedKeyringNonInteractiveAndStaleProviderFailure(t *testing.T) {
	ctx := context.Background()
	memFS := fs.NewMemFS()
	genDir := "/home/user/.dotfiles/.generated"
	m := sampleManifest(0)
	if err := memFS.MkdirAll(genDir+"/cache", 0700); err != nil {
		t.Fatal(err)
	}
	if err := memFS.WriteFile(CachePath(genDir), []byte(`{"version":1,"backend":"locked-mock","nonce":"AAAAAAAAAAAAAAAA","ciphertext":"AAAAAAAAAAAAAAAAAAAAAA=="}`), 0600); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	mgr := &Manager{
		Provider:    &stubProvider{err: errors.New("op failed")},
		Cache:       NewEncryptedCache(memFS, lockedKeyStore{}, genDir),
		Interactive: false,
		Getenv:      func(string) string { return "" },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}

	out, err := mgr.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || out != "" || !strings.Contains(logBuf.String(), "Keyring is locked") {
		t.Fatalf("expected locked keyring skip in non-interactive mode, out=%q err=%v log=%q", out, err, logBuf.String())
	}

	// Interactive mode with expired cache falls back to stale cache if op refresh fails.
	store := NewMemoryKeyStore()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	cache := NewEncryptedCache(memFS, store, genDir)
	if err := cache.Save(ctx, CachePath(genDir), CacheEntry{
		ManifestHash: m.Hash,
		AuthContext:  AuthContextFingerprint(m.Secrets.OnePassword, nil),
		CreatedAt:    now,
		Values:       map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "cached-stale"},
	}); err != nil {
		t.Fatal(err)
	}
	mgrStale := &Manager{
		Provider:    &stubProvider{err: errors.New("op offline")},
		Cache:       cache,
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Now:         func() time.Time { return now.Add(2 * time.Minute) },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}
	m.Secrets.Cache.TTL = 1000
	out, err = mgrStale.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "cached-stale") {
		t.Fatalf("expected stale cache fallback on provider error, out=%q err=%v", out, err)
	}

	// Cache disabled still fetches live when interactive.
	disabled := false
	mNoCache := sampleManifest(0)
	mNoCache.Secrets.Cache.Enabled = &disabled
	mgrNoCache := &Manager{
		Provider: &stubProvider{
			result: ResolveResult{
				Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "live-only"},
			},
		},
		Interactive: true,
		Getenv:      func(string) string { return "" },
	}
	out, err = mgrNoCache.ResolveForShell(ctx, mNoCache, "zsh", false)
	if err != nil || !strings.Contains(out, "export OPENAI_API_KEY='live-only'") {
		t.Fatalf("expected live-only resolve with cache disabled, out=%q err=%v", out, err)
	}

	out, err = mgrNoCache.ResolveForShell(ctx, mNoCache, "fish", false)
	if err != nil || out != "" {
		t.Fatalf("expected empty for fish, out=%q err=%v", out, err)
	}

	// Interactive resolve succeeds with UnsupportedKeyStore without WARN spam (debug only).
	logBuf.Reset()
	mgrUnsupported := &Manager{
		Provider: &stubProvider{
			result: ResolveResult{
				Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "ok-val"},
			},
		},
		Cache:       NewEncryptedCache(fs.NewMemFS(), UnsupportedKeyStore{}, genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Logger:      logger.New(logger.Config{Writer: &logBuf, Level: logger.LogLevelDefault}),
	}
	out, err = mgrUnsupported.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "export OPENAI_API_KEY='ok-val'") || strings.Contains(logBuf.String(), "WARN") {
		t.Fatalf("expected export without WARN spam on UnsupportedKeyStore, out=%q err=%v log=%q", out, err, logBuf.String())
	}

	// Explicit Sync with locked/failing keyring returns *CacheSaveError.
	lockedSaveSync := &Manager{
		Provider: &stubProvider{result: ResolveResult{Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "v"}}},
		Cache:    NewEncryptedCache(memFS, lockedKeyStore{}, genDir),
		Logger:   logger.New(logger.Config{Writer: &logBuf}),
	}
	_, err = lockedSaveSync.Sync(ctx, m)
	var saveErr *CacheSaveError
	if !errors.As(err, &saveErr) || !errors.Is(err, ErrKeyStoreLocked) || !strings.Contains(saveErr.Error(), "locked-mock") {
		t.Fatalf("expected Sync to return *CacheSaveError wrapping ErrKeyStoreLocked, got %v", err)
	}

	// Exercise tryCachedExports cache miss/corrupt/unavailable/interactive-locked paths.
	mgrFallback := &Manager{
		Provider:    &stubProvider{result: ResolveResult{Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "fallback-val"}}},
		Cache:       NewEncryptedCache(memFS, lockedKeyStore{}, genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}
	out, err = mgrFallback.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "'fallback-val'") {
		t.Fatalf("expected interactive locked keyring to fall back to provider, out=%q err=%v", out, err)
	}

	// Corrupt cache file falls back to provider cleanly.
	corruptFS := fs.NewMemFS()
	_ = corruptFS.MkdirAll(genDir+"/cache", 0700)
	_ = corruptFS.WriteFile(CachePath(genDir), []byte("{corrupt"), 0600)
	mgrCorrupt := &Manager{
		Provider:    &stubProvider{result: ResolveResult{Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "fresh-after-corrupt"}}},
		Cache:       NewEncryptedCache(corruptFS, NewMemoryKeyStore(), genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}
	out, err = mgrCorrupt.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "'fresh-after-corrupt'") {
		t.Fatalf("expected provider resolve after corrupt cache, out=%q err=%v", out, err)
	}

	// Unavailable keystore on read falls back cleanly.
	mgrUnavailRead := &Manager{
		Provider:    &stubProvider{result: ResolveResult{Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "unavail-read"}}},
		Cache:       NewEncryptedCache(memFS, UnsupportedKeyStore{}, genDir),
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}
	out, err = mgrUnavailRead.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "'unavail-read'") {
		t.Fatalf("expected provider resolve on ErrKeyStoreUnavailable read, out=%q err=%v", out, err)
	}

	// Nil / empty edge cases for Sync and EnsureFresh.
	if s, err := mgrUnavailRead.Sync(ctx, nil); err != nil || s.Resolved != 0 {
		t.Errorf("Sync(nil manifest) = %+v, %v", s, err)
	}
	nilProv := &Manager{Interactive: true}
	if _, err := nilProv.Sync(ctx, m); err == nil {
		t.Error("Sync(nil provider) should fail")
	}
	if _, err := nilProv.ResolveForShell(ctx, m, "zsh", false); err == nil {
		t.Error("ResolveForShell(nil provider) should fail")
	}
	if outEF, err := nilProv.EnsureFresh(ctx, nil); err != nil || outEF.Status != EnsureStatusSkipped {
		t.Errorf("EnsureFresh(nil manifest) = %+v, %v", outEF, err)
	}
	// ResolveForShell when AuthContext changes forces cache invalidation & re-resolve.
	authSwitchStore := NewMemoryKeyStore()
	authSwitchCache := NewEncryptedCache(fs.NewMemFS(), authSwitchStore, genDir)
	_ = authSwitchCache.Save(ctx, CachePath(genDir), CacheEntry{
		ManifestHash: m.Hash,
		AuthContext:  "service:deadbeef",
		CreatedAt:    now,
		Values:       map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "old-svc"},
	})
	mgrAuthSwitch := &Manager{
		Provider:    &stubProvider{result: ResolveResult{Values: map[string]string{CanonicalSecretKey("", "op://Dev/OpenAI/key"): "new-acct"}}},
		Cache:       authSwitchCache,
		Interactive: true,
		Getenv:      func(string) string { return "" },
		Now:         func() time.Time { return now },
		Logger:      logger.New(logger.Config{Writer: &logBuf}),
	}
	out, err = mgrAuthSwitch.ResolveForShell(ctx, m, "zsh", false)
	if err != nil || !strings.Contains(out, "'new-acct'") {
		t.Fatalf("expected AuthContext change to invalidate cache and re-resolve, out=%q err=%v", out, err)
	}
}
