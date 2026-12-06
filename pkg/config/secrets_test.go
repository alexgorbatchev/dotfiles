package config

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestOnePasswordConfigDefaults(t *testing.T) {
	var cfg OnePasswordConfig
	if got := cfg.EffectiveCommand(); got != "op" {
		t.Errorf("EffectiveCommand() = %q, want %q", got, "op")
	}
	if got := cfg.EffectiveMode(); got != "auto" {
		t.Errorf("EffectiveMode() = %q, want %q", got, "auto")
	}
	if !cfg.IsPromptEnabled() {
		t.Error("IsPromptEnabled() = false, want true by default")
	}
	if got := cfg.EffectiveTimeout(); got != 30*time.Second {
		t.Errorf("EffectiveTimeout() = %v, want 30s", got)
	}

	promptFalse := false
	custom := OnePasswordConfig{
		Command: "/usr/local/bin/op-cache",
		Mode:    OnePasswordModeAccount,
		Account: "my-work",
		Prompt:  &promptFalse,
		Timeout: 5000,
	}
	if got := custom.EffectiveCommand(); got != "/usr/local/bin/op-cache" {
		t.Errorf("EffectiveCommand() = %q, want /usr/local/bin/op-cache", got)
	}
	if got := custom.EffectiveMode(); got != OnePasswordModeAccount {
		t.Errorf("EffectiveMode() = %q, want account", got)
	}
	if custom.IsPromptEnabled() {
		t.Error("IsPromptEnabled() = true, want false")
	}
	if got := custom.EffectiveTimeout(); got != 5*time.Second {
		t.Errorf("EffectiveTimeout() = %v, want 5s", got)
	}
}

func TestValidateSecretsConfig(t *testing.T) {
	if err := ValidateSecretsConfig(nil); err != nil {
		t.Fatalf("ValidateSecretsConfig(nil): %v", err)
	}

	validCases := []SecretsConfig{
		{},
		{OnePassword: OnePasswordConfig{Mode: OnePasswordModeAuto}},
		{OnePassword: OnePasswordConfig{Mode: OnePasswordModeAccount, Account: "personal"}},
		{OnePassword: OnePasswordConfig{Mode: OnePasswordModeService}},
		{OnePassword: OnePasswordConfig{Mode: OnePasswordModeConnect}},
		{OnePassword: OnePasswordConfig{Timeout: 1000}, Cache: CacheConfig{TTL: 0}},
	}
	for i, cfg := range validCases {
		if err := ValidateSecretsConfig(&cfg); err != nil {
			t.Errorf("case %d: unexpected error: %v", i, err)
		}
	}

	invalidCases := []struct {
		name string
		cfg  SecretsConfig
		want string
	}{
		{
			name: "unknown mode",
			cfg:  SecretsConfig{OnePassword: OnePasswordConfig{Mode: "biometric"}},
			want: "secrets.onePassword.mode",
		},
		{
			name: "account in service mode",
			cfg:  SecretsConfig{OnePassword: OnePasswordConfig{Mode: OnePasswordModeService, Account: "work"}},
			want: "cannot be set when secrets.onePassword.mode is \"service\"",
		},
		{
			name: "control character in command",
			cfg:  SecretsConfig{OnePassword: OnePasswordConfig{Command: "op\nbad"}},
			want: "control characters",
		},
		{
			name: "negative timeout",
			cfg:  SecretsConfig{OnePassword: OnePasswordConfig{Timeout: -1}},
			want: "timeout must not be negative",
		},
		{
			name: "negative cache ttl",
			cfg:  SecretsConfig{Cache: CacheConfig{TTL: -5}},
			want: "cache.ttl must not be negative",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSecretsConfig(&tc.cfg)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestValidateSecretEnvVarName(t *testing.T) {
	valid := []string{"FOO", "_BAR_123", "OPENAI_API_KEY", "a1"}
	for _, name := range valid {
		if err := ValidateSecretEnvVarName(name); err != nil {
			t.Errorf("ValidateSecretEnvVarName(%q): %v", name, err)
		}
	}

	invalid := []struct {
		name string
		want string
	}{
		{"", "invalid environment variable name"},
		{"1BAD", "invalid environment variable name"},
		{"BAD-NAME", "invalid environment variable name"},
		{"PATH", "prohibited"},
		{"Path", "prohibited"},
		{"path", "prohibited"},
		{"OP_SERVICE_ACCOUNT_TOKEN", "cannot be populated from a secret reference"},
		{"op_service_account_token", "cannot be populated from a secret reference"},
		{"OP_CONNECT_HOST", "cannot be populated from a secret reference"},
		{"OP_CONNECT_TOKEN", "cannot be populated from a secret reference"},
		{"OP_ACCOUNT", "cannot be populated from a secret reference"},
		{"OP_SESSION_work", "cannot be populated from a secret reference"},
		{"__DOTFILES_SECRETS_HASH", "cannot be populated from a secret reference"},
		{"__dotfiles_secrets_hash", "cannot be populated from a secret reference"},
		{"__DOTFILES_SECRETS_AUTH", "cannot be populated from a secret reference"},
		{"DOTFILES_RESOLVING_SECRETS", "cannot be populated from a secret reference"},
	}
	for _, tc := range invalid {
		err := ValidateSecretEnvVarName(tc.name)
		if err == nil {
			t.Errorf("ValidateSecretEnvVarName(%q) = nil, want error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ValidateSecretEnvVarName(%q) = %q, want %q", tc.name, err.Error(), tc.want)
		}
	}
}

func TestValidateOnePasswordRef(t *testing.T) {
	valid := []string{
		"op://Development/OpenAI/api-key",
		"op://Work Vault/AWS Prod/Access Keys/secret_key",
		"op://Vault/Item/password?attribute=otp",
		"op://Vault/Item/Section/field?ssh-format=openssh",
	}
	for _, ref := range valid {
		if err := ValidateOnePasswordRef(ref); err != nil {
			t.Errorf("ValidateOnePasswordRef(%q): %v", ref, err)
		}
	}

	invalid := []string{
		"",
		"https://example.com",
		"op://vault/only-two",
		"op://vault/item/section/field/extra",
		"op://vault//field",
		"op://vault/item/",
		"op://vault/item/field?",
		"op://vault/item/field\n",
		"op://vault/item/{{inject}}",
		"op://vault/item/field}}",
	}
	for _, ref := range invalid {
		if err := ValidateOnePasswordRef(ref); err == nil {
			t.Errorf("ValidateOnePasswordRef(%q) = nil, want error", ref)
		}
	}
}

func TestShellTypeConfigUnmarshalAndRoundTrip(t *testing.T) {
	t.Run("mixed plain strings and op descriptors", func(t *testing.T) {
		raw := `{
			"env": {
				"PLAIN": "hello"
			},
			"secretEnv": {
				"API_KEY": {
					"__dotfilesSecret": "1password",
					"ref": "op://Dev/OpenAI/api-key",
					"account": "personal",
					"optional": true
				}
			},
			"aliases": {"a": "b"}
		}`
		var stc ShellTypeConfig
		if err := json.Unmarshal([]byte(raw), &stc); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if stc.Env["PLAIN"] != "hello" {
			t.Errorf("Env[PLAIN] = %q, want hello", stc.Env["PLAIN"])
		}
		got := stc.SecretEnv["API_KEY"]
		if got.Provider != SecretProviderOnePassword || got.Ref != "op://Dev/OpenAI/api-key" || got.Account != "personal" || !got.Optional {
			t.Errorf("SecretEnv[API_KEY] = %+v", got)
		}
		if err := stc.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}

		// Go JSON round-trip preserves both maps.
		encoded, err := json.Marshal(stc)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var roundTripped ShellTypeConfig
		if err := json.Unmarshal(encoded, &roundTripped); err != nil {
			t.Fatalf("Unmarshal round-trip: %v", err)
		}
		if roundTripped.Env["PLAIN"] != "hello" || roundTripped.SecretEnv["API_KEY"] != got {
			t.Errorf("round-trip mismatch: env=%v secretEnv=%v", roundTripped.Env, roundTripped.SecretEnv)
		}
	})

	t.Run("rejects invalid env entries", func(t *testing.T) {
		stc := ShellTypeConfig{
			Env:       map[string]string{"A": "x"},
			SecretEnv: map[string]SecretEnvRef{"A": {Provider: SecretProviderOnePassword, Ref: "op://v/i/f"}},
		}
		if err := stc.Validate(); err == nil || !strings.Contains(err.Error(), "both env and secretEnv") {
			t.Errorf("expected overlap error, got %v", err)
		}

		var badNum ShellTypeConfig
		if err := json.Unmarshal([]byte(`{"env":{"A":123}}`), &badNum); err == nil {
			t.Error("expected error decoding number into Env map")
		}
	})
}

func TestShellTypeConfigMergeWithSecrets(t *testing.T) {
	base := &ShellTypeConfig{
		Env: map[string]string{
			"KEEP":   "keep",
			"TO_SEC": "plain-dev",
		},
		SecretEnv: map[string]SecretEnvRef{
			"TO_PLAIN": {Provider: SecretProviderOnePassword, Ref: "op://Dev/App/key"},
			"SHARED":   {Provider: SecretProviderOnePassword, Ref: "op://Dev/App/shared"},
		},
	}
	override := &ShellTypeConfig{
		Env: map[string]string{
			"TO_PLAIN": "override-plain",
		},
		SecretEnv: map[string]SecretEnvRef{
			"TO_SEC": {Provider: SecretProviderOnePassword, Ref: "op://Prod/App/key"},
			"NEW":    {Provider: SecretProviderOnePassword, Ref: "op://Prod/App/new"},
		},
	}

	base.Merge(override)

	if base.Env["KEEP"] != "keep" || base.Env["TO_PLAIN"] != "override-plain" {
		t.Errorf("unexpected Env after merge: %v", base.Env)
	}
	if _, exists := base.Env["TO_SEC"]; exists {
		t.Error("expected TO_SEC to be removed from plain Env when overridden by SecretEnv")
	}
	if _, exists := base.SecretEnv["TO_PLAIN"]; exists {
		t.Error("expected TO_PLAIN to be removed from SecretEnv when overridden by plain Env")
	}
	if base.SecretEnv["TO_SEC"].Ref != "op://Prod/App/key" || base.SecretEnv["NEW"].Ref != "op://Prod/App/new" || base.SecretEnv["SHARED"].Ref != "op://Dev/App/shared" {
		t.Errorf("unexpected SecretEnv after merge: %v", base.SecretEnv)
	}
}

func TestValidateSecretsProjectRawJSON(t *testing.T) {
	valid := []byte(`{
		"secrets": {
			"onePassword": {
				"command": "op-cache",
				"mode": "account",
				"account": "personal",
				"prompt": false,
				"timeout": 15000
			},
			"cache": {
				"enabled": true,
				"ttl": 0
			}
		},
		"platform": [
			{
				"match": [{"os": "linux"}],
				"config": {
					"secrets": {
						"onePassword": {
							"mode": "service"
						}
					}
				}
			}
		]
	}`)
	if err := ValidateProjectConfigRawJSON(valid); err != nil {
		t.Fatalf("ValidateProjectConfigRawJSON(valid): %v", err)
	}

	invalidCases := []struct {
		name string
		json string
		want string
	}{
		{
			name: "typo under secrets",
			json: `{"secrets":{"onePasword":{}}}`,
			want: `did you mean "secrets.onePassword"`,
		},
		{
			name: "invalid mode value",
			json: `{"secrets":{"onePassword":{"mode":"magic"}}}`,
			want: `secrets.onePassword.mode`,
		},
		{
			name: "unknown key under onePassword",
			json: `{"secrets":{"onePassword":{"vault":"foo"}}}`,
			want: `secrets.onePassword.vault`,
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateProjectConfigRawJSON([]byte(tc.json))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestValidateToolConfigsServiceModeRejectsPerRefAccount(t *testing.T) {
	projCfg := &ProjectConfig{
		Paths: PathsConfig{
			HomeDir:     "/home/user",
			DotfilesDir: "/home/user/.dotfiles",
			TargetDir:   "/home/user/bin",
		},
		Secrets: SecretsConfig{
			OnePassword: OnePasswordConfig{Mode: OnePasswordModeService},
		},
	}
	tools := []*ToolConfig{
		{
			Name:           "gh",
			ConfigFilePath: "/home/user/.dotfiles/tools/gh.tool.ts",
			ShellConfigs: &ShellConfigs{
				Zsh: &ShellTypeConfig{
					SecretEnv: map[string]SecretEnvRef{
						"GH_TOKEN": {
							Provider: SecretProviderOnePassword,
							Ref:      "op://Work/GitHub/token",
							Account:  "my-work",
						},
					},
				},
			},
		},
	}

	err := ValidateToolConfigs(tools, projCfg)
	if err == nil || !strings.Contains(err.Error(), "cannot specify an account") {
		t.Fatalf("expected account-in-service-mode error, got: %v", err)
	}

	// Inactive/disabled tools are skipped.
	tools[0].Disabled = true
	if err := ValidateToolConfigs(tools, projCfg); err != nil {
		t.Fatalf("disabled tool should not fail service-mode account check: %v", err)
	}
}
