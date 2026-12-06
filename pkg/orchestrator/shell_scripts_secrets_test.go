package orchestrator

import (
	"bytes"
	"context"
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

func TestGenerateShellScripts_SecretsManifestAndLoader(t *testing.T) {
	ctx := context.Background()
	memFS := newMemFS()
	orch := newTestOrchestrator(t, memFS, "/home/user/.dotfiles/dotfiles.config.ts")

	projCfg := &config.ProjectConfig{
		Paths: config.PathsConfig{
			HomeDir:         "/home/user",
			DotfilesDir:     "/home/user/.dotfiles",
			GeneratedDir:    "/home/user/.dotfiles/.generated",
			ShellScriptsDir: "/home/user/.dotfiles/.generated/shell-scripts",
			TargetDir:       "/home/user/.dotfiles/.generated/bin",
		},
	}

	tools := []*config.ToolConfig{
		{
			Name:           "openai",
			ConfigFilePath: "/home/user/.dotfiles/tools/openai.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Env: map[string]string{
						"OPENAI_BASE": "https://api.openai.com",
					},
					SecretEnv: map[string]config.SecretEnvRef{
						"OPENAI_API_KEY": {
							Provider: config.SecretProviderOnePassword,
							Ref:      "op://Development/OpenAI/api-key",
						},
					},
				},
				Powershell: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"OPENAI_API_KEY": {
							Provider: config.SecretProviderOnePassword,
							Ref:      "op://Development/OpenAI/api-key",
						},
					},
				},
			},
		},
	}

	if err := orch.generateShellScripts(ctx, tools, projCfg); err != nil {
		t.Fatalf("generateShellScripts: %v", err)
	}

	manifestPath := secrets.ManifestPath(projCfg.Paths.GeneratedDir)
	manifest, err := secrets.ReadManifest(memFS, manifestPath)
	if err != nil {
		t.Fatalf("ReadManifest: %v", err)
	}
	if !manifest.HasShell("zsh") || manifest.HasShell("bash") || !manifest.HasShell("powershell") {
		t.Fatalf("unexpected shell flags in manifest: %+v", manifest.Shells)
	}

	// Zsh gets both hash-guarded secret loader and `dotfiles secrets load` wrapper intercept.
	zshBytes, err := memFS.ReadFile("/home/user/.dotfiles/.generated/shell-scripts/main.zsh")
	if err != nil {
		t.Fatal(err)
	}
	zshStr := string(zshBytes)
	for _, want := range []string{
		`export OPENAI_BASE="https://api.openai.com"`,
		secrets.HashEnvVar,
		secrets.AuthEnvVar,
		manifest.Shells["zsh"].Hash,
		`secrets env --shell zsh --manifest /home/user/.dotfiles/.generated/secrets-manifest.json`,
		`[ "${1:-}" = "secrets" ] && [ "${2:-}" = "load" ]`,
		`-h|--help) __dotfiles_help=1; break ;;`,
		`*x*) __dotfiles_xtrace=1; set +x ;;`,
		`eval "$__dotfiles_secrets_out" || true`,
		`__dotfiles_secrets_out="$(`,
		`|| __dotfiles_rc=$?`,
		`__dotfiles_auth_mode='service'`,
		`*[!$' \t\r\n\v\f']*)`,
		`[ "$__dotfiles_auth_mode" != 'account' ]`,
		`unset __DOTFILES_SECRETS_HASH __DOTFILES_SECRETS_AUTH OPENAI_API_KEY`,
	} {
		if !strings.Contains(zshStr, want) {
			t.Errorf("main.zsh missing %q:\n%s", want, zshStr)
		}
	}
	if xIdx, tokIdx := strings.Index(zshStr, "set +x"), strings.Index(zshStr, "OP_SERVICE_ACCOUNT_TOKEN"); xIdx < 0 || tokIdx < 0 || xIdx > tokIdx {
		t.Errorf("set +x must precede OP_SERVICE_ACCOUNT_TOKEN expansion in main.zsh (x=%d tok=%d)", xIdx, tokIdx)
	}
	// Never embed op:// or secrets directly as static exports in main.zsh.
	if strings.Contains(zshStr, "op://") {
		t.Errorf("main.zsh should not contain raw op:// references:\n%s", zshStr)
	}

	// Bash had no declared secrets on this tool, so its wrapper and env stay untouched.
	bashBytes, err := memFS.ReadFile("/home/user/.dotfiles/.generated/shell-scripts/main.bash")
	if err != nil {
		t.Fatal(err)
	}
	bashStr := string(bashBytes)
	if strings.Contains(bashStr, secrets.HashEnvVar) || strings.Contains(bashStr, `"secrets"`) {
		t.Errorf("main.bash should not emit secret loader when bash has no secrets:\n%s", bashStr)
	}

	// PowerShell emits Invoke-Expression loader + wrapper intercept + auth mode guard.
	psBytes, err := memFS.ReadFile("/home/user/.dotfiles/.generated/shell-scripts/main.ps1")
	if err != nil {
		t.Fatal(err)
	}
	psStr := string(psBytes)
	for _, want := range []string{
		"$__dotfiles_auth_mode -ne 'account' -or $env:" + secrets.HashEnvVar + " -ne '" + manifest.Shells["powershell"].Hash + "' -or $env:" + secrets.AuthEnvVar + " -ne 'account'",
		"Remove-Item Env:__DOTFILES_SECRETS_HASH, Env:__DOTFILES_SECRETS_AUTH, Env:OPENAI_API_KEY -ErrorAction SilentlyContinue",
		"$__dotfiles_ws = [char[]]@(0x20, 0x09, 0x0a, 0x0b, 0x0c, 0x0d)",
		".Trim($__dotfiles_ws)",
		"secrets env --shell powershell --manifest '/home/user/.dotfiles/.generated/secrets-manifest.json'",
		"[System.Text.UTF8Encoding]::new($false)",
		"Invoke-Expression $__dotfiles_secrets_out",
		"$global:LASTEXITCODE = $__dotfiles_rc",
		"-and -not ($args -contains '-h' -or $args -contains '--help')",
	} {
		if !strings.Contains(psStr, want) {
			t.Errorf("main.ps1 missing %q:\n%s", want, psStr)
		}
	}

	// Registry must NOT track secrets-manifest.json.
	state, err := orch.reg.GetFileState(ctx, manifestPath)
	if err != nil {
		t.Fatalf("GetFileState: %v", err)
	}
	if state != nil {
		t.Errorf("secrets-manifest.json must be untracked in registry, got state=%+v", state)
	}

	// Removing all secret declarations cleans up the stale manifest.
	if err := orch.generateShellScripts(ctx, nil, projCfg); err != nil {
		t.Fatalf("generateShellScripts without secrets: %v", err)
	}
	if exists, _ := memFS.Exists(manifestPath); exists {
		t.Error("expected stale secrets-manifest.json to be removed when no secrets remain")
	}

	// Failed WithTx must NOT persist secrets-manifest.json.
	failFS := newMemFS()
	failOrch := newTestOrchestrator(t, failFS, "/home/user/.dotfiles/dotfiles.config.ts")
	_ = failFS.MkdirAll("/home/user/.dotfiles/.generated", 0755)
	_ = failFS.WriteFile(projCfg.Paths.ShellScriptsDir, []byte("file-blocks-dir"), 0644)
	if err := failOrch.generateShellScripts(ctx, tools, projCfg); err == nil {
		t.Fatal("expected generateShellScripts to fail when shell-scripts dir is blocked")
	}
	if exists, _ := failFS.Exists(manifestPath); exists {
		t.Error("secrets-manifest.json must not be written when WithTx fails")
	}

	// Explicit onePassword.mode skips runtime auto-detection in generated loader.
	explicitCfg := *projCfg
	explicitCfg.Secrets = config.SecretsConfig{
		OnePassword: config.OnePasswordConfig{Mode: config.OnePasswordModeService},
	}
	memFSExplicit := newMemFS()
	explicitOrch := newTestOrchestrator(t, memFSExplicit, "/home/user/.dotfiles/dotfiles.config.ts")
	if err := explicitOrch.generateShellScripts(ctx, tools, &explicitCfg); err != nil {
		t.Fatalf("explicit generateShellScripts: %v", err)
	}
	explicitZsh, _ := memFSExplicit.ReadFile("/home/user/.dotfiles/.generated/shell-scripts/main.zsh")
	if !strings.Contains(string(explicitZsh), "__dotfiles_auth_mode=service") {
		t.Errorf("expected explicit mode auth literal in zsh loader:\n%s", string(explicitZsh))
	}

	// Real bash -x and zsh -x tests on generated loader snippet prove:
	// 1. OP_SERVICE_ACCOUNT_TOKEN never appears in xtrace stderr.
	// 2. Service/connect identities always revalidate (even when parent hash+mode matched), preventing token-A -> token-B inheritance.
	// 3. Whitespace-only OP_SERVICE_ACCOUNT_TOKEN resolves to 'account' and fast-skips when account markers match.
	// 4. xtrace is restored cleanly after both skip and load paths.
	const tokenSentinel = "ops_SUPER_SECRET_TOKEN_SENTINEL"
	for _, sh := range []string{"bash", "zsh"} {
		shBin, lookErr := osexec.LookPath(sh)
		if lookErr != nil {
			continue
		}
		loader := formatShellSecretLoader(sh, "fakecli", "/tmp/m.json", "hash123", config.OnePasswordModeAuto, []string{"TOKEN_VAL", "OPT_VAL"})

		// Case A: service token set + parent markers already set to hash123/service -> must NOT skip and must NOT trace token.
		scriptService := "fakecli() { echo CALLED >&2; printf 'export TOKEN_VAL=%s\\nexport __DOTFILES_SECRETS_HASH=hash123\\nexport __DOTFILES_SECRETS_AUTH=service\\n' \"'new-from-b'\"; }\n" +
			"export OP_SERVICE_ACCOUNT_TOKEN=" + tokenSentinel + "\n" +
			"export __DOTFILES_SECRETS_HASH=hash123\n" +
			"export __DOTFILES_SECRETS_AUTH=service\n" +
			"export TOKEN_VAL=old-from-a\n" +
			"export OPT_VAL=old-opt-from-a\n" +
			"set -x\n" +
			loader + "\n" +
			"echo AFTER_SERVICE_BLOCK\n" +
			"set +x\n" +
			"printf 'VAL=%s OPT=%s\\n' \"${TOKEN_VAL:-UNSET}\" \"${OPT_VAL:-UNSET}\"\n"
		cmdSvc := osexec.Command(shBin, "-c", scriptService)
		var outSvc, errSvc bytes.Buffer
		cmdSvc.Stdout = &outSvc
		cmdSvc.Stderr = &errSvc
		if runErr := cmdSvc.Run(); runErr != nil {
			t.Fatalf("%s service loader failed: %v\nstderr:\n%s", sh, runErr, errSvc.String())
		}
		if strings.Contains(errSvc.String(), tokenSentinel) {
			t.Fatalf("%s xtrace leaked OP_SERVICE_ACCOUNT_TOKEN in stderr:\n%s", sh, errSvc.String())
		}
		if !strings.Contains(errSvc.String(), "CALLED") {
			t.Fatalf("%s expected service mode to revalidate via fakecli, stderr:\n%s", sh, errSvc.String())
		}
		if !strings.Contains(errSvc.String(), "AFTER_SERVICE_BLOCK") {
			t.Fatalf("%s expected set -x to be restored after load path, stderr:\n%s", sh, errSvc.String())
		}
		if !strings.Contains(outSvc.String(), "VAL=new-from-b OPT=UNSET") {
			t.Fatalf("%s expected stale OPT_VAL cleared when omitted under rotated token, got %q", sh, outSvc.String())
		}

		// Case A2: rotated token where fakecli fails -> inherited TOKEN_VAL, OPT_VAL, and completion markers MUST ALL be cleared.
		scriptFail := "fakecli() { return 1; }\n" +
			"export OP_SERVICE_ACCOUNT_TOKEN=token-b\n" +
			"export __DOTFILES_SECRETS_HASH=hash123\n" +
			"export __DOTFILES_SECRETS_AUTH=service\n" +
			"export TOKEN_VAL=stale-from-a\n" +
			"export OPT_VAL=stale-opt-a\n" +
			loader + "\n" +
			"printf 'VAL=%s OPT=%s HASH=%s AUTH=%s\\n' \"${TOKEN_VAL:-UNSET}\" \"${OPT_VAL:-UNSET}\" \"${__DOTFILES_SECRETS_HASH:-UNSET}\" \"${__DOTFILES_SECRETS_AUTH:-UNSET}\"\n"
		outFail, errFail := osexec.Command(shBin, "-c", scriptFail).CombinedOutput()
		if errFail != nil {
			t.Fatalf("%s failed refresh test error: %v\n%s", sh, errFail, string(outFail))
		}
		if string(bytes.TrimSpace(outFail)) != "VAL=UNSET OPT=UNSET HASH=UNSET AUTH=UNSET" {
			t.Fatalf("%s retained stale values/markers after failed refresh: %q", sh, string(outFail))
		}

		// Case B: ASCII whitespace-only token + matching account markers -> computes 'account', fast-skips (NO fakecli call), restores set -x.
		scriptBlank := "fakecli() { echo UNEXPECTED_CALL >&2; }\n" +
			"export OP_SERVICE_ACCOUNT_TOKEN=$'  \\t\\r\\n\\v\\f '\n" +
			"export __DOTFILES_SECRETS_HASH=hash123\n" +
			"export __DOTFILES_SECRETS_AUTH=account\n" +
			"set -x\n" +
			loader + "\n" +
			"echo AFTER_SKIP_BLOCK\n"
		cmdBlank := osexec.Command(shBin, "-c", scriptBlank)
		var outBlank, errBlank bytes.Buffer
		cmdBlank.Stdout = &outBlank
		cmdBlank.Stderr = &errBlank
		if runErr := cmdBlank.Run(); runErr != nil {
			t.Fatalf("%s blank token skip failed: %v\nstderr:\n%s", sh, runErr, errBlank.String())
		}
		if strings.Contains(errBlank.String(), "UNEXPECTED_CALL") {
			t.Fatalf("%s expected whitespace-only OP_SERVICE_ACCOUNT_TOKEN to resolve to 'account' and fast-skip, stderr:\n%s", sh, errBlank.String())
		}
		if !strings.Contains(errBlank.String(), "AFTER_SKIP_BLOCK") {
			t.Fatalf("%s expected set -x to be restored after skip path, stderr:\n%s", sh, errBlank.String())
		}

		// Case C: U+00A0 NBSP under LC_ALL=C matches Go EffectiveMode (both classify as non-blank service mode).
		scriptNBSP := "fakecli() { echo NBSP_CALLED >&2; }\n" +
			"export OP_SERVICE_ACCOUNT_TOKEN=$'\\xc2\\xa0'\n" +
			"export __DOTFILES_SECRETS_HASH=hash123\n" +
			"export __DOTFILES_SECRETS_AUTH=account\n" +
			loader + "\n"
		cmdNBSP := osexec.Command(shBin, "-c", scriptNBSP)
		cmdNBSP.Env = append(cmdNBSP.Environ(), "LC_ALL=C")
		nbspOut, nbspErr := cmdNBSP.CombinedOutput()
		if nbspErr != nil {
			t.Fatalf("%s LC_ALL=C NBSP failed: %v\n%s", sh, nbspErr, string(nbspOut))
		}
		if !strings.Contains(string(nbspOut), "NBSP_CALLED") {
			t.Fatalf("%s under LC_ALL=C should treat U+00A0 consistently as non-blank (matching Go), got: %q", sh, string(nbspOut))
		}
	}

	// Verify secretVarNames deduplication/sorting and default empty opMode.
	gotNames := secretVarNames(secrets.ShellManifest{Vars: []secrets.ManifestVar{{Name: ""}, {Name: "Z"}, {Name: "A"}, {Name: "Z"}}})
	if len(gotNames) != 2 || gotNames[0] != "A" || gotNames[1] != "Z" {
		t.Fatalf("secretVarNames = %v, want [A Z]", gotNames)
	}
	if defLoader := formatShellSecretLoader("zsh", "dotfiles", "/tmp/m.json", "h", "", nil); !strings.Contains(defLoader, "OP_SERVICE_ACCOUNT_TOKEN") {
		t.Errorf("expected empty opMode to default to auto:\n%s", defLoader)
	}
	// Symlink manifest path triggers clean error return after WithTx commits.
	symFS := newMemFS()
	symOrch := newTestOrchestrator(t, symFS, "/home/user/.dotfiles/dotfiles.config.ts")
	_ = symFS.MkdirAll("/home/user/.dotfiles/.generated", 0755)
	_ = symFS.MkdirAll("/other", 0755)
	_ = symFS.WriteFile("/other/target", []byte("keep"), 0644)
	_ = symFS.Symlink("/other/target", manifestPath)
	if err := symOrch.generateShellScripts(ctx, tools, projCfg); err == nil {
		t.Error("expected WriteManifest symlink refusal error")
	}
	if err := symOrch.generateShellScripts(ctx, nil, projCfg); err == nil {
		t.Error("expected RemoveManifest symlink refusal error")
	}
}
