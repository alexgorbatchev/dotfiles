package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// SecretProviderOnePassword identifies a 1Password-backed secret env reference.
	SecretProviderOnePassword = "1password"

	// OnePasswordModeAuto selects service account or Connect when their environment
	// variables are present, and falls back to desktop/interactive account mode.
	OnePasswordModeAuto    = "auto"
	OnePasswordModeAccount = "account"
	OnePasswordModeService = "service"
	OnePasswordModeConnect = "connect"

	defaultOnePasswordCommand = "op"
	defaultOnePasswordTimeout = 30 * time.Second
)

var validOnePasswordModes = []string{
	OnePasswordModeAuto,
	OnePasswordModeAccount,
	OnePasswordModeService,
	OnePasswordModeConnect,
}

var envVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var reservedSecretEnvVars = map[string]bool{
	"PATH":                       true,
	"__DOTFILES_SECRETS_HASH":    true,
	"__DOTFILES_SECRETS_AUTH":    true,
	"DOTFILES_RESOLVING_SECRETS": true,
}

// OnePasswordModes returns the supported values for secrets.onePassword.mode.
func OnePasswordModes() []string {
	return slices.Clone(validOnePasswordModes)
}

// OnePasswordConfig configures 1Password CLI resolution.
type OnePasswordConfig struct {
	Command string `json:"command,omitempty" yaml:"command,omitempty"`
	Mode    string `json:"mode,omitempty" yaml:"mode,omitempty"`
	Account string `json:"account,omitempty" yaml:"account,omitempty"`
	// Prompt enables interactive 1Password prompts when true or nil.
	Prompt *bool `json:"prompt,omitempty" yaml:"prompt,omitempty"`
	// Timeout bounds a single op CLI invocation, in milliseconds. Zero selects the default (30000 ms).
	Timeout int64 `json:"timeout,omitempty" yaml:"timeout,omitempty"`
}

// EffectiveCommand returns the configured op binary/command, defaulting to "op".
func (c OnePasswordConfig) EffectiveCommand() string {
	if strings.TrimSpace(c.Command) == "" {
		return defaultOnePasswordCommand
	}
	return c.Command
}

// EffectiveMode returns the configured mode, defaulting to "auto".
func (c OnePasswordConfig) EffectiveMode() string {
	if c.Mode == "" {
		return OnePasswordModeAuto
	}
	return c.Mode
}

// IsPromptEnabled reports whether interactive 1Password prompts are allowed.
func (c OnePasswordConfig) IsPromptEnabled() bool {
	return c.Prompt == nil || *c.Prompt
}

// EffectiveTimeout returns the invocation timeout, defaulting to 30 seconds.
func (c OnePasswordConfig) EffectiveTimeout() time.Duration {
	if c.Timeout <= 0 {
		return defaultOnePasswordTimeout
	}
	return time.Duration(c.Timeout) * time.Millisecond
}

// SecretsConfig defines secret provider and encrypted cache settings.
type SecretsConfig struct {
	OnePassword OnePasswordConfig `json:"onePassword" yaml:"onePassword"`
	Cache       CacheConfig       `json:"cache" yaml:"cache"`
}

// SecretEnvRef declares a secret-backed environment variable entry from `op(...)`.
type SecretEnvRef struct {
	Provider string `json:"__dotfilesSecret" yaml:"__dotfilesSecret"`
	Ref      string `json:"ref" yaml:"ref"`
	Account  string `json:"account,omitempty" yaml:"account,omitempty"`
	Optional bool   `json:"optional,omitempty" yaml:"optional,omitempty"`
}

// Validate checks that the SecretEnvRef declares a supported provider and valid reference syntax.
func (r SecretEnvRef) Validate() error {
	if r.Provider != SecretProviderOnePassword {
		return fmt.Errorf("unsupported secret provider %q (expected %q)", r.Provider, SecretProviderOnePassword)
	}
	return ValidateOnePasswordRef(r.Ref)
}

// ValidateSecretsConfig validates project-level secrets settings syntactically.
func ValidateSecretsConfig(cfg *SecretsConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.OnePassword.Mode != "" && !slices.Contains(validOnePasswordModes, cfg.OnePassword.Mode) {
		return fmt.Errorf("secrets.onePassword.mode must be one of %s, got %q", strings.Join(validOnePasswordModes, ", "), cfg.OnePassword.Mode)
	}
	if cfg.OnePassword.Mode == OnePasswordModeService && strings.TrimSpace(cfg.OnePassword.Account) != "" {
		return fmt.Errorf("secrets.onePassword.account cannot be set when secrets.onePassword.mode is %q", OnePasswordModeService)
	}
	for i := 0; i < len(cfg.OnePassword.Command); i++ {
		if c := cfg.OnePassword.Command[i]; c < 0x20 || c == 0x7f {
			return fmt.Errorf("secrets.onePassword.command contains invalid control characters")
		}
	}
	if cfg.OnePassword.Timeout < 0 {
		return fmt.Errorf("secrets.onePassword.timeout must not be negative")
	}
	if cfg.Cache.TTL < 0 {
		return fmt.Errorf("secrets.cache.ttl must not be negative")
	}
	return nil
}

// ValidateSecretEnvVarName checks that an environment variable name is a valid shell identifier
// and does not overwrite PATH, OP_* bootstrap/session variables, or internal secret markers.
func ValidateSecretEnvVarName(name string) error {
	if !envVarNamePattern.MatchString(name) {
		return fmt.Errorf("invalid environment variable name %q: must match %s", name, envVarNamePattern.String())
	}
	upper := strings.ToUpper(name)
	if upper == "PATH" {
		return fmt.Errorf("environment variable %q is prohibited in shell.env(); use shell.path() instead", name)
	}
	if reservedSecretEnvVars[upper] || strings.HasPrefix(upper, "OP_") {
		return fmt.Errorf("environment variable %q cannot be populated from a secret reference", name)
	}
	return nil
}

// ValidateOnePasswordRef checks that ref is a well-formed op:// secret reference URI
// without template markers or control characters that could break op inject framing.
func ValidateOnePasswordRef(ref string) error {
	if ref == "" {
		return fmt.Errorf("1Password secret reference cannot be empty")
	}
	if !strings.HasPrefix(ref, "op://") {
		return fmt.Errorf("1Password secret reference %q must start with \"op://\"", ref)
	}
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c < 0x20 || c == 0x7f {
			return fmt.Errorf("1Password secret reference %q contains invalid control characters", ref)
		}
	}
	if strings.Contains(ref, "{{") || strings.Contains(ref, "}}") {
		return fmt.Errorf("1Password secret reference %q must not contain template delimiters \"{{\" or \"}}\"", ref)
	}

	rest := strings.TrimPrefix(ref, "op://")
	if pathPart, queryPart, hasQuery := strings.Cut(rest, "?"); hasQuery {
		if strings.TrimSpace(queryPart) == "" {
			return fmt.Errorf("1Password secret reference %q has an empty query string", ref)
		}
		rest = pathPart
	}

	parts := strings.Split(rest, "/")
	if len(parts) != 3 && len(parts) != 4 {
		return fmt.Errorf("1Password secret reference %q must have the form op://<vault>/<item>[/<section>]/<field>", ref)
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return fmt.Errorf("1Password secret reference %q contains an empty path segment", ref)
		}
	}
	return nil
}

func validateToolSecretsWithProject(tools []*ToolConfig, projCfg *ProjectConfig) error {
	if projCfg == nil || projCfg.Secrets.OnePassword.Mode != OnePasswordModeService {
		return nil
	}
	for _, tool := range tools {
		if !tool.IsActive() || tool.ShellConfigs == nil {
			continue
		}
		shells := []struct {
			name string
			cfg  *ShellTypeConfig
		}{
			{"zsh", tool.ShellConfigs.Zsh},
			{"bash", tool.ShellConfigs.Bash},
			{"powershell", tool.ShellConfigs.Powershell},
		}
		for _, sh := range shells {
			if sh.cfg == nil {
				continue
			}
			for envName, ref := range sh.cfg.SecretEnv {
				if strings.TrimSpace(ref.Account) != "" {
					if tool.ConfigFilePath != "" {
						return fmt.Errorf("invalid tool configuration in %q: tool %q (%s) secret env %q cannot specify an account when secrets.onePassword.mode is %q",
							tool.ConfigFilePath, tool.Name, sh.name, envName, OnePasswordModeService)
					}
					return fmt.Errorf("invalid tool configuration: tool %q (%s) secret env %q cannot specify an account when secrets.onePassword.mode is %q",
						tool.Name, sh.name, envName, OnePasswordModeService)
				}
			}
		}
	}
	return nil
}
