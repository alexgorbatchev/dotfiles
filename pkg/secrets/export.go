package secrets

import (
	"fmt"
	"strings"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/shell"
)

const (
	// HashEnvVar is exported by `dotfiles secrets env` so child shells inherit the loaded
	// manifest hash and skip invoking `dotfiles secrets env` again when already synced.
	HashEnvVar = "__DOTFILES_SECRETS_HASH"
	// AuthEnvVar records the effective 1Password authentication mode used when exporting
	// secrets so switching to or from OP_SERVICE_ACCOUNT_TOKEN / OP_CONNECT_* refreshes child shells.
	AuthEnvVar = "__DOTFILES_SECRETS_AUTH"
)

// ExportOptions controls shell export formatting and partial-batch resilience.
type ExportOptions struct {
	AuthMode     string
	AllowPartial bool
}

// FormatShellExports formats complete resolved secret environment variables as safe,
// properly quoted shell assignments for sh ("zsh", "bash", or "powershell").
func FormatShellExports(sh string, manifest *Manifest, values map[string]string) (string, error) {
	return FormatShellExportsWithOptions(sh, manifest, values, ExportOptions{})
}

// FormatShellExportsWithOptions formats resolved secret environment variables and exports
// state markers when the full shell secret set resolved without error.
func FormatShellExportsWithOptions(sh string, manifest *Manifest, values map[string]string, opts ExportOptions) (string, error) {
	if manifest == nil {
		return "", nil
	}
	sm, ok := manifest.Shells[sh]
	if !ok || len(sm.Vars) == 0 {
		return "", nil
	}

	var lines []string
	allRequiredResolved := true
	for _, v := range sm.Vars {
		if err := config.ValidateSecretEnvVarName(v.Name); err != nil {
			return "", err
		}
		acct := EffectiveRefAccount(manifest.Secrets.OnePassword, v.Account)
		key := CanonicalSecretKey(acct, v.Ref)
		val, found := values[key]
		if !found {
			if v.Optional {
				continue
			}
			if !opts.AllowPartial {
				return "", fmt.Errorf("missing resolved secret value for %s (%s)", v.Name, v.Ref)
			}
			allRequiredResolved = false
			continue
		}
		lines = append(lines, formatAssignment(sh, v.Name, val))
	}

	if allRequiredResolved && !opts.AllowPartial {
		lines = append(lines, formatAssignment(sh, HashEnvVar, sm.Hash))
		authMode := opts.AuthMode
		if authMode == "" {
			authMode = manifest.Secrets.OnePassword.EffectiveMode()
			if authMode == config.OnePasswordModeAuto {
				authMode = config.OnePasswordModeAccount
			}
		}
		lines = append(lines, formatAssignment(sh, AuthEnvVar, authMode))
	}
	if len(lines) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func formatAssignment(sh, name, value string) string {
	switch sh {
	case "powershell":
		return fmt.Sprintf("$env:%s = %s", name, quotePowerShellSecret(value))
	default:
		return fmt.Sprintf("export %s=%s", name, quotePOSIXSecret(value))
	}
}

// quotePowerShellSecret keeps PowerShell assignments on a single line while preserving
// CR and LF bytes cleanly across native command output splitting and Invoke-Expression.
func quotePowerShellSecret(value string) string {
	if !strings.ContainsAny(value, "\r\n") {
		return shell.QuotePowerShell(value)
	}
	var parts []string
	start := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\r', '\n':
			if i > start {
				parts = append(parts, shell.QuotePowerShell(value[start:i]))
			}
			if value[i] == '\r' {
				parts = append(parts, "[char]13")
			} else {
				parts = append(parts, "[char]10")
			}
			start = i + 1
		}
	}
	if start < len(value) {
		parts = append(parts, shell.QuotePowerShell(value[start:]))
	}
	return fmt.Sprintf("(@(%s) -join '')", strings.Join(parts, ", "))
}

// quotePOSIXSecret always single-quotes or $'...' escapes secret values so zsh
// EQUALS expansion (`=cmd`, `a:=cmd`) cannot rewrite bare words.
func quotePOSIXSecret(value string) string {
	if !strings.ContainsFunc(value, isASCIIControlRune) {
		return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
	}
	return shell.Quote(value)
}

func isASCIIControlRune(r rune) bool {
	return r < 0x20 || r == 0x7f
}
