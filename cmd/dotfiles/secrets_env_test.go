package main

import (
	"bytes"
	"context"
	"fmt"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

type stubSecretProvider struct {
	status  secrets.ProviderStatus
	values  map[string]string
	err     error
	partial bool
	skipped int
	calls   int
}

func (s *stubSecretProvider) Inspect(cfg config.OnePasswordConfig) secrets.ProviderStatus {
	if s.status.Command != "" {
		return s.status
	}
	return secrets.ProviderStatus{
		Command:        cfg.EffectiveCommand(),
		Available:      true,
		Executable:     "/usr/local/bin/op",
		ConfiguredMode: cfg.EffectiveMode(),
		EffectiveMode:  secrets.EffectiveMode(cfg, secretsGetenv),
	}
}

func (s *stubSecretProvider) Resolve(_ context.Context, cfg config.OnePasswordConfig, reqs []secrets.ResolveRequest) (secrets.ResolveResult, error) {
	s.calls++
	if s.err != nil && !s.partial {
		return secrets.ResolveResult{}, s.err
	}
	out := secrets.ResolveResult{
		Values:          make(map[string]string),
		OptionalSkipped: s.skipped,
	}
	var firstErr error
	for _, req := range reqs {
		acct := secrets.EffectiveRefAccount(cfg, req.Account)
		key := secrets.CanonicalSecretKey(acct, req.Ref)
		if val, ok := s.values[key]; ok {
			out.Values[key] = val
		} else if val, ok := s.values[req.Ref]; ok {
			out.Values[key] = val
		} else if !req.Optional {
			if s.partial {
				if firstErr == nil {
					firstErr = fmt.Errorf("missing stub value for %s", req.Ref)
				}
				continue
			}
			return secrets.ResolveResult{}, fmt.Errorf("missing stub value for %s", req.Ref)
		} else {
			out.OptionalSkipped++
		}
	}
	if firstErr != nil {
		return out, firstErr
	}
	if s.err != nil {
		return out, s.err
	}
	return out, nil
}

func withSecretTestHooks(t *testing.T, provider secrets.Provider, interactive bool, getenv func(string) string, now func() time.Time) {
	t.Helper()
	origKS := secretsKeyStoreFactory
	origProv := secretsProviderFactory
	origRun := secretsRunnerFactory
	origInt := secretsInteractiveCheck
	origEnv := secretsGetenv
	origNow := secretsNow

	t.Cleanup(func() {
		secretsKeyStoreFactory = origKS
		secretsProviderFactory = origProv
		secretsRunnerFactory = origRun
		secretsInteractiveCheck = origInt
		secretsGetenv = origEnv
		secretsNow = origNow
	})

	if provider != nil {
		secretsProviderFactory = func(execRunner.CommandRunner) secrets.Provider {
			return provider
		}
	}
	secretsInteractiveCheck = func() bool { return interactive }
	if getenv != nil {
		secretsGetenv = getenv
	}
	if now != nil {
		secretsNow = now
	}
}

func TestSecretsEnv_FastPathManifestAndRealBashEval(t *testing.T) {
	t.Setenv("DOTFILES_E2E_TEST", "true")
	tmpDir := t.TempDir()
	genDir := filepath.Join(tmpDir, "generated")
	manifestPath := secrets.ManifestPath(genDir)

	trickyValue := `line1 "$HOME" $(whoami) ` + "`id`" + "\nline2 'single' \\back\\end"
	projCfg := &config.ProjectConfig{
		Paths: config.PathsConfig{
			GeneratedDir: genDir,
		},
	}
	tools := []*config.ToolConfig{
		{
			Name: "openai",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"TRICKY_VAR": {
							Provider: config.SecretProviderOnePassword,
							Ref:      "op://Dev/App/key",
						},
					},
				},
				Bash: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"TRICKY_VAR": {
							Provider: config.SecretProviderOnePassword,
							Ref:      "op://Dev/App/key",
						},
					},
				},
			},
		},
	}
	manifest, err := secrets.BuildManifest(tools, projCfg)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if err := secrets.WriteManifest(fs.NewOSFS(), manifestPath, manifest); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}

	prov := &stubSecretProvider{
		values: map[string]string{
			"op://Dev/App/key": trickyValue,
		},
	}
	withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)

	// Run from an empty directory with NO dotfiles.config.ts to verify --manifest fast path.
	enterTempDir(t)

	out, err := runCommand("secrets", "env", "--shell", "zsh", "--manifest", manifestPath)
	if err != nil {
		t.Fatalf("secrets env first call: %v\n%s", err, out.Combined)
	}
	if prov.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", prov.calls)
	}
	mustContain(t, "zsh exports", out.Stdout, "export TRICKY_VAR=", secrets.HashEnvVar+"=")

	// Second call must hit encrypted cache (zero provider calls).
	out2, err := runCommand("secrets", "env", "--shell", "zsh", "--manifest", manifestPath)
	if err != nil {
		t.Fatalf("secrets env cached call: %v\n%s", err, out2.Combined)
	}
	if prov.calls != 1 {
		t.Fatalf("expected cache hit on second call, got provider calls = %d", prov.calls)
	}

	// --refresh must bypass cache and re-fetch.
	out3, err := runCommand("secrets", "env", "--shell", "zsh", "--manifest", manifestPath, "--refresh")
	if err != nil {
		t.Fatalf("secrets env --refresh: %v\n%s", err, out3.Combined)
	}
	if prov.calls != 2 {
		t.Fatalf("expected refresh to call provider, got %d", prov.calls)
	}

	// Real bash and zsh evaluations under set -x prove xtrace leaks nothing and =cmd/a:=cmd stay literal.
	trickyZsh := "=ls\n" + trickyValue
	prov.values["op://Dev/App/key"] = trickyZsh
	for _, sh := range []string{"bash", "zsh"} {
		shBin, lookErr := osexec.LookPath(sh)
		if lookErr != nil {
			continue
		}
		shOut, shErr := runCommand("secrets", "env", "--shell", sh, "--manifest", manifestPath, "--refresh")
		if shErr != nil {
			t.Fatalf("secrets env %s: %v\n%s", sh, shErr, shOut.Combined)
		}
		evalScript := "case \"$-\" in *x*) __x=1; set +x ;; esac\n" +
			shOut.Stdout +
			"\nif [ \"${__x:-0}\" -eq 1 ]; then set -x; fi\necho AFTER_XTRACE_RESTORED\nset +x\nprintf '%s' \"$TRICKY_VAR\""
		cmd := osexec.Command(shBin, "-x", "-c", evalScript)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if runErr := cmd.Run(); runErr != nil {
			t.Fatalf("%s -x eval failed: %v\nstderr:\n%s", sh, runErr, stderr.String())
		}
		if got := strings.TrimPrefix(stdout.String(), "AFTER_XTRACE_RESTORED\n"); got != trickyZsh {
			t.Fatalf("%s evaluated secret mismatch:\n got: %q\nwant: %q", sh, got, trickyZsh)
		}
		if !strings.Contains(stderr.String(), "AFTER_XTRACE_RESTORED") {
			t.Fatalf("%s expected set -x to be restored after secret block, stderr:\n%s", sh, stderr.String())
		}
		if strings.Contains(stderr.String(), "single") || strings.Contains(stderr.String(), "=ls") {
			t.Fatalf("%s xtrace leaked secret in stderr:\n%s", sh, stderr.String())
		}
	}

	// Partial batch resolution writes resolved exports to stdout while still returning nonzero error.
	partialManifestPath := secrets.ManifestPath(filepath.Join(tmpDir, "partial"))
	partialTools := []*config.ToolConfig{
		{
			Name: "a",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"GOOD_VAR": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/App/good"},
						"BAD_VAR":  {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/App/bad"},
					},
				},
			},
		},
	}
	partialM, err := secrets.BuildManifest(partialTools, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: filepath.Join(tmpDir, "partial")}})
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.WriteManifest(fs.NewOSFS(), partialManifestPath, partialM); err != nil {
		t.Fatal(err)
	}
	provPartial := &stubSecretProvider{
		values:  map[string]string{"op://Dev/App/good": "good-partial-val"},
		partial: true,
	}
	withSecretTestHooks(t, provPartial, true, func(string) string { return "" }, nil)
	partOut, partErr := runCommand("secrets", "env", "--shell", "zsh", "--manifest", partialManifestPath)
	if partErr == nil {
		t.Fatal("expected nonzero error on partial secret failure")
	}
	mustContain(t, "partial stdout", partOut.Stdout, "export GOOD_VAR='good-partial-val'")
	mustNotContain(t, "partial stdout", partOut.Stdout, secrets.HashEnvVar, secrets.AuthEnvVar)
}

func TestSecretsEnv_ValidationAndShellDetection(t *testing.T) {
	p := newE2EProject(t, tsTools{"bat": `install()`})

	// Missing manifest via config lookup exits 0 cleanly.
	out, err := p.run("secrets", "env", "--shell", "zsh")
	if err != nil {
		t.Fatalf("secrets env missing manifest: %v\n%s", err, out.Combined)
	}
	if out.Stdout != "" {
		t.Fatalf("expected empty stdout, got %q", out.Stdout)
	}
	mustContain(t, "stderr", out.Stderr, "No secrets manifest found")

	// Missing explicit --manifest exits 0 silently so shell startup never fails.
	out, err = runCommand("secrets", "env", "--shell", "zsh", "--manifest", filepath.Join(p.Root, "missing.json"))
	if err != nil {
		t.Fatalf("secrets env explicit missing manifest: %v\n%s", err, out.Combined)
	}
	if out.Stdout != "" {
		t.Fatalf("expected empty stdout for missing manifest, got %q", out.Stdout)
	}

	// Unsupported shell returns error.
	if _, err := runCommand("secrets", "env", "--shell", "fish"); err == nil {
		t.Fatal("expected unsupported shell error")
	}

	// Extra positional arg is rejected.
	if _, err := runCommand("secrets", "env", "extra"); err == nil {
		t.Fatal("expected positional arg error")
	}

	// Shell auto-detection cases.
	for _, tc := range []struct {
		flag string
		env  map[string]string
		want string
		ok   bool
	}{
		{flag: "pwsh", want: "powershell", ok: true},
		{env: map[string]string{"SHELL": "/bin/zsh"}, want: "zsh", ok: true},
		{env: map[string]string{"SHELL": "/usr/local/bin/bash"}, want: "bash", ok: true},
		{env: map[string]string{"SHELL": "/usr/bin/pwsh"}, want: "powershell", ok: true},
		{env: map[string]string{"PSModulePath": "/usr/share/powershell/Modules"}, want: "powershell", ok: true},
		{env: map[string]string{}, ok: false},
	} {
		withSecretTestHooks(t, nil, false, func(k string) string { return tc.env[k] }, nil)
		got, err := detectSecretShell(tc.flag)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("detectSecretShell(%q, %v) = (%q, %v), want (%q, nil)", tc.flag, tc.env, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Errorf("detectSecretShell(%q, %v) succeeded, want error", tc.flag, tc.env)
		}
	}

	// Verify effectiveSecretsRunner handles nil and explicit runner factory cleanly.
	withSecretTestHooks(t, nil, false, nil, nil)
	mockR := execRunner.NewMockRunner()
	secretsRunnerFactory = func() execRunner.CommandRunner { return mockR }
	if got := effectiveSecretsRunner(nil); got != mockR {
		t.Fatalf("effectiveSecretsRunner did not return hook runner")
	}
	secretsRunnerFactory = nil
	if got := effectiveSecretsRunner(nil); got == nil {
		t.Fatal("effectiveSecretsRunner(nil) returned nil")
	}
	if strings.TrimSpace(out.Stdout) != "" {
		t.Fatalf("unexpected stdout: %q", out.Stdout)
	}
}
