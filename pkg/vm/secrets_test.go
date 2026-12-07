package vm

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
)

func TestLoaderSecretsEnvAndSharedModules(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `import { defineConfig } from "@alexgorbatchev/dotfiles";
export default defineConfig(() => ({
  paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" },
  secrets: {
    onePassword: {
      command: "op-cache",
      mode: "account",
      account: "personal",
      prompt: false,
      timeout: 15000,
    },
    cache: {
      enabled: true,
      ttl: 0,
    },
  },
}));`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatal(err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	sharedDir := filepath.Join(toolsDir, "_shared")
	if err := os.MkdirAll(sharedDir, 0755); err != nil {
		t.Fatal(err)
	}

	sharedSecrets := `import { secret } from "@alexgorbatchev/dotfiles";
export const SHARED_GH_TOKEN = secret("1password", "op://Personal/GitHub/token", { account: "personal" });
`
	if err := os.WriteFile(filepath.Join(sharedDir, "secrets.ts"), []byte(sharedSecrets), 0644); err != nil {
		t.Fatal(err)
	}

	ghTool := `import { defineTool, Platform, secret } from "@alexgorbatchev/dotfiles";
import { SHARED_GH_TOKEN } from "./_shared/secrets";

export default defineTool((install) =>
  install("manual")
    .shell((shell) =>
      shell.env({
        GH_PAGER: "delta",
        GH_TOKEN: SHARED_GH_TOKEN,
      }),
    )
    .zsh((shell) =>
      shell.env({
        OPENAI_API_KEY: secret("1password", "op://Development/OpenAI/api-key", Object.assign(Object.create(null), { optional: true })),
      }),
    )
    .platform(Platform.All, (pInstall) =>
      pInstall().bash((shell) =>
        shell.env({
          PLATFORM_SECRET: secret("1password", "op://Platform/Item/field"),
        }),
      ),
    ),
);`
	if err := os.WriteFile(filepath.Join(toolsDir, "gh.tool.ts"), []byte(ghTool), 0644); err != nil {
		t.Fatal(err)
	}

	otherTool := `import { defineTool } from "@dotfiles/cli";
import { SHARED_GH_TOKEN } from "./_shared/secrets";

export default defineTool((install) =>
  install("manual").zsh((shell) =>
    shell.env({
      GITHUB_TOKEN: SHARED_GH_TOKEN,
    }),
  ),
);`
	if err := os.WriteFile(filepath.Join(toolsDir, "other.tool.ts"), []byte(otherTool), 0644); err != nil {
		t.Fatal(err)
	}

	projCfg, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	if projCfg.Secrets.OnePassword.EffectiveCommand() != "op-cache" {
		t.Errorf("command = %q, want op-cache", projCfg.Secrets.OnePassword.EffectiveCommand())
	}
	if projCfg.Secrets.OnePassword.EffectiveMode() != "account" {
		t.Errorf("mode = %q, want account", projCfg.Secrets.OnePassword.EffectiveMode())
	}
	if projCfg.Secrets.OnePassword.Account != "personal" {
		t.Errorf("account = %q, want personal", projCfg.Secrets.OnePassword.Account)
	}
	if projCfg.Secrets.OnePassword.IsPromptEnabled() {
		t.Error("IsPromptEnabled() = true, want false")
	}
	if projCfg.Secrets.OnePassword.Timeout != 15000 {
		t.Errorf("timeout = %d, want 15000", projCfg.Secrets.OnePassword.Timeout)
	}

	gh := toolMap["gh"]
	if gh == nil || gh.ShellConfigs == nil || gh.ShellConfigs.Zsh == nil || gh.ShellConfigs.Bash == nil {
		t.Fatalf("expected gh shell configs, got %#v", gh)
	}
	if gh.ShellConfigs.Zsh.Env["GH_PAGER"] != "delta" {
		t.Errorf("GH_PAGER = %q, want delta", gh.ShellConfigs.Zsh.Env["GH_PAGER"])
	}
	if _, leaked := gh.ShellConfigs.Zsh.Env["GH_TOKEN"]; leaked {
		t.Error("GH_TOKEN must not appear in plain Env")
	}
	if got := gh.ShellConfigs.Zsh.SecretEnv["GH_TOKEN"]; got.Ref != "op://Personal/GitHub/token" || got.Account != "personal" {
		t.Errorf("zsh SecretEnv[GH_TOKEN] = %+v", got)
	}
	if got := gh.ShellConfigs.Zsh.SecretEnv["OPENAI_API_KEY"]; got.Ref != "op://Development/OpenAI/api-key" || !got.Optional {
		t.Errorf("zsh SecretEnv[OPENAI_API_KEY] = %+v", got)
	}
	if got := gh.ShellConfigs.Bash.SecretEnv["PLATFORM_SECRET"]; got.Ref != "op://Platform/Item/field" {
		t.Errorf("bash SecretEnv[PLATFORM_SECRET] = %+v", got)
	}

	other := toolMap["other"]
	if other == nil || other.ShellConfigs == nil || other.ShellConfigs.Zsh == nil {
		t.Fatalf("expected other tool shell configs")
	}
	if got := other.ShellConfigs.Zsh.SecretEnv["GITHUB_TOKEN"]; got.Ref != "op://Personal/GitHub/token" {
		t.Errorf("other SecretEnv[GITHUB_TOKEN] = %+v", got)
	}
}

func TestLoaderSecretsValidationErrors(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	cases := []struct {
		name       string
		configTS   string
		toolTS     string
		wantSubstr string
	}{
		{
			name:     "invalid op URI",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ TOKEN: secret("1password", "https://not-op") })),
);`,
			wantSubstr: `must start with "op://"`,
		},
		{
			name:     "PATH with op rejected",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ PATH: secret("1password", "op://Vault/Item/field") })),
);`,
			wantSubstr: `prohibited`,
		},
		{
			name:     "OP_SERVICE_ACCOUNT_TOKEN rejected",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ OP_SERVICE_ACCOUNT_TOKEN: secret("1password", "op://Vault/Item/field") })),
);`,
			wantSubstr: `OP_SERVICE_ACCOUNT_TOKEN`,
		},
		{
			name: "account disallowed in service mode",
			configTS: `export default {
  paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" },
  secrets: { onePassword: { mode: "service" } },
};`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ API_KEY: secret("1password", "op://Vault/Item/field", { account: "work" }) })),
);`,
			wantSubstr: `cannot specify an account`,
		},
		{
			name: "unknown secrets config key",
			configTS: `export default {
  paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" },
  secrets: { onePassword: { bogusKey: true } },
};`,
			toolTS: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual"));`,
			wantSubstr: `secrets.onePassword.bogusKey`,
		},
		{
			name:     "unknown dynamic secret() option",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
const opts = { acount: "work" } as any;
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ API_KEY: secret("1password", "op://Vault/Item/field", opts) })),
);`,
			wantSubstr: `unknown option "acount" in secret()`,
		},
		{
			name:     "non-plain secret() options instance",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ API_KEY: secret("1password", "op://Vault/Item/field", new Date() as any) })),
);`,
			wantSubstr: `secret() options must be a plain object`,
		},
		{
			name:     "unknown dynamic secret provider",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool, secret } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ API_KEY: secret("constructor" as any, "op://Vault/Item/field") })),
);`,
			wantSubstr: `unsupported secret provider "constructor"`,
		},
		{
			name:     "invalid numeric env value",
			configTS: `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`,
			toolTS: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
  install("manual").zsh((shell) => shell.env({ BAD_VAL: 123 as any })),
);`,
			wantSubstr: `must be a string or secret(...) reference`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			memFS := fs.NewMemFS()
			tmpDir := t.TempDir()
			cfgPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			if err := os.WriteFile(cfgPath, []byte(tc.configTS), 0644); err != nil {
				t.Fatal(err)
			}
			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(toolsDir, "sample.tool.ts"), []byte(tc.toolTS), 0644); err != nil {
				t.Fatal(err)
			}

			_, _, _, err := LoadTypeScriptConfig(log, memFS, cfgPath)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSubstr)
			}
		})
	}
}

// Verify config.SecretEnvRef import isn't flagged unused if we assert type explicitly.
var _ = config.SecretProviderOnePassword
