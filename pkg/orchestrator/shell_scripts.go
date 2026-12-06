package orchestrator

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
	"github.com/alexgorbatchev/dotfiles/pkg/shell"
	"github.com/alexgorbatchev/dotfiles/pkg/shellinit"
	"github.com/alexgorbatchev/dotfiles/pkg/toolbatch"
	"github.com/alexgorbatchev/dotfiles/pkg/utils"
)

// GenerateShellScripts refreshes shared shell initialization from the complete
// configuration without installing or regenerating other tools' artifacts.
func (o *Orchestrator) GenerateShellScripts(ctx context.Context, tools []*config.ToolConfig, projCfg *config.ProjectConfig) error {
	if projCfg == nil {
		return fmt.Errorf("project configuration is nil")
	}
	active, skipped := partitionTools(tools)
	sorted, err := o.sortActiveTools(active, skipped)
	if err != nil {
		return fmt.Errorf("resolving dependencies: %w", err)
	}
	return o.generateShellScripts(ctx, sorted, projCfg)
}

func (o *Orchestrator) generateShellScripts(ctx context.Context, tools []*config.ToolConfig, projCfg *config.ProjectConfig) error {
	return o.WithShellGenerationLock(ctx, projCfg, func(ctx context.Context) error {
		return o.generateShellScriptsLocked(ctx, tools, projCfg)
	})
}

// WithShellGenerationLock serializes writes to shared initialization scripts with
// development-selection rollback, which may need to restore their previous bytes.
// Callers holding a tool lock acquire this lock second, never the reverse.
func (o *Orchestrator) WithShellGenerationLock(ctx context.Context, projCfg *config.ProjectConfig, action func(context.Context) error) error {
	return o.withToolLock(ctx, "_shell-generation", projCfg, action)
}

func (o *Orchestrator) generateShellScriptsLocked(ctx context.Context, tools []*config.ToolConfig, projCfg *config.ProjectConfig) error {
	shellScriptsDir := shellScriptsDirOf(projCfg)

	manifestDir := projCfg.Paths.GeneratedDir
	if manifestDir == "" {
		manifestDir = filepath.Dir(shellScriptsDir)
	}
	manifestPath := secrets.ManifestPath(manifestDir)
	manifest, err := secrets.BuildManifest(tools, projCfg)
	if err != nil {
		return fmt.Errorf("building secrets manifest: %w", err)
	}

	var failures toolbatch.Failures
	err = o.reg.WithTx(ctx, func(tx *sql.Tx) error {
		fsys := o.getTrackedFS(ctx, tx, "system", "init")

		// 1. Ensure directories exist
		if err := fsys.MkdirAll(shellScriptsDir, 0755); err != nil {
			return err
		}
		onceDir := filepath.Join(shellScriptsDir, ".once")
		if err := fsys.MkdirAll(onceDir, 0755); err != nil {
			return err
		}

		// Prune existing files in .once/ during consecutive generate commands
		if entries, err := fsys.ReadDir(onceDir); err == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry, "once-") {
					_ = fsys.Remove(filepath.Join(onceDir, entry))
				}
			}
		}

		// We generate for zsh, bash, powershell
		shells := []string{"zsh", "bash", "powershell"}

		for _, sh := range shells {
			var scriptLines []string

			// 1. File Header
			scriptLines = append(scriptLines, shellinit.GenerateFileHeader(projCfg.Paths.DotfilesDir))

			// 2. Dotfiles CLI Section
			scriptLines = append(scriptLines, shellinit.GenerateSectionHeader("Dotfiles CLI"))
			cliCmd := o.CliCommandForShell(sh, projCfg)
			hasShellSecrets := manifest.HasShell(sh)
			varNames := secretVarNames(manifest.Shells[sh])
			scriptLines = append(scriptLines, formatDotfilesShellWrapper(sh, cliCmd, o.configFilePath, hasShellSecrets, manifestPath, varNames))
			scriptLines = append(scriptLines, "")

			// 3. PATH Modifications Section
			scriptLines = append(scriptLines, shellinit.GenerateSectionHeader("PATH Modifications"))

			// Collect and format all tool-defined path modifications
			var pathEntries []string
			cleanTarget := filepath.Clean(utils.ExpandHomePath(projCfg.Paths.HomeDir, projCfg.Paths.TargetDir))
			seenPaths := map[string]bool{
				projCfg.Paths.TargetDir: true,
				cleanTarget:             true,
			}

			for _, tool := range tools {
				if !tool.IsActive() {
					continue
				}
				stc := getShellTypeConfig(tool, sh)
				if stc == nil || len(stc.Paths) == 0 {
					continue
				}

				for _, p := range stc.Paths {
					var rawPath string
					switch v := p.(type) {
					case string:
						rawPath = v
					case map[string]interface{}:
						if pStr, ok := v["path"].(string); ok {
							rawPath = pStr
						}
					}
					rawPath = strings.TrimSpace(rawPath)
					if rawPath == "" {
						continue
					}

					resolvedPath, err := o.resolvePlaceholder(rawPath, tool, projCfg)
					if err != nil {
						failures.Record(o.logger, tool.Name, fmt.Errorf("resolving %s path %q: %w", sh, rawPath, err))
						continue
					}

					if !o.fs.IsAbs(resolvedPath) && tool.ConfigFilePath != "" {
						resolvedPath = filepath.Join(filepath.Dir(tool.ConfigFilePath), resolvedPath)
					}
					if abs, err := o.fs.Abs(resolvedPath); err == nil {
						resolvedPath = abs
					}
					cleanPath := filepath.Clean(resolvedPath)

					if !seenPaths[cleanPath] {
						seenPaths[cleanPath] = true
						pathEntries = append(pathEntries, shellinit.FormatPath(sh, cleanPath))
					}
				}
			}

			if len(pathEntries) > 0 {
				scriptLines = append(scriptLines, strings.Join(pathEntries, "\n"))
			}
			scriptLines = append(scriptLines, shellinit.FormatPath(sh, projCfg.Paths.TargetDir))
			scriptLines = append(scriptLines, "")

			// 4. Environment Variables Section (hoisted)
			var envLines []string
			for _, tool := range tools {
				if !tool.IsActive() {
					continue
				}
				stc := getShellTypeConfig(tool, sh)
				if stc == nil || len(stc.Env) == 0 {
					continue
				}
				envKeys := make([]string, 0, len(stc.Env))
				for k := range stc.Env {
					envKeys = append(envKeys, k)
				}
				sort.Strings(envKeys)
				if tool.ConfigFilePath != "" {
					envLines = append(envLines, shellinit.GenerateToolHeader(tool.ConfigFilePath))
				}
				for _, k := range envKeys {
					vResolved, err := o.resolvePlaceholder(stc.Env[k], tool, projCfg)
					if err != nil {
						failures.Record(o.logger, tool.Name, fmt.Errorf("resolving %s env variable %q: %w", sh, k, err))
						continue
					}
					if sh == "powershell" {
						envLines = append(envLines, fmt.Sprintf("$env:%s = %q", k, vResolved))
					} else {
						envLines = append(envLines, fmt.Sprintf("export %s=%q", k, vResolved))
					}
				}
			}
			if hasShellSecrets {
				sm := manifest.Shells[sh]
				envLines = append(envLines, formatShellSecretLoader(sh, cliCmd, manifestPath, sm.Hash, manifest.Secrets.OnePassword.EffectiveMode(), varNames))
			}
			if len(envLines) > 0 {
				scriptLines = append(scriptLines, shellinit.GenerateSectionHeader("Environment Variables"))
				scriptLines = append(scriptLines, strings.Join(envLines, "\n"))
				scriptLines = append(scriptLines, "")
			}

			// 5. Tool-Specific Initializations
			scriptLines = append(scriptLines, shellinit.GenerateSectionHeader("Tool-Specific Initializations"))

			onceCounter := 1
			for _, tool := range tools {
				if !tool.IsActive() {
					continue
				}

				var toolBlockLines []string

				if sh == "zsh" && tool.InstallationMethod == "zsh-plugin" {
					pluginName := getStringParam(tool.InstallParams, "pluginName", "")
					if pluginName == "" {
						repo := getStringParam(tool.InstallParams, "repo", "")
						if repo != "" {
							parts := strings.Split(repo, "/")
							if len(parts) == 2 {
								pluginName = parts[1]
							} else {
								pluginName = repo
							}
						} else {
							pluginName = tool.Name
						}
					}
					pluginPath := filepath.Join(projCfg.Paths.BinariesDir, tool.Name, "current")
					candidates := []string{
						pluginName + ".plugin.zsh",
						pluginName + ".zsh",
						"init.zsh",
						"plugin.zsh",
						pluginName + ".zsh-theme",
					}
					sourceFile := ""
					explicitSource := getStringParam(tool.InstallParams, "source", "")
					if explicitSource != "" {
						sourceFile = explicitSource
					} else {
						for _, candidate := range candidates {
							subCandidate := filepath.Join(pluginName, candidate)
							if ex, _ := fsys.Exists(filepath.Join(pluginPath, subCandidate)); ex {
								sourceFile = subCandidate
								break
							}
							if ex, _ := fsys.Exists(filepath.Join(pluginPath, candidate)); ex {
								sourceFile = candidate
								break
							}
						}
						if sourceFile == "" {
							sourceFile = filepath.Join(pluginName, pluginName+".plugin.zsh")
						}
					}
					if sourceFile != "" {
						fullSourcePath := filepath.ToSlash(filepath.Join(pluginPath, sourceFile))
						cliCmd := o.CliCommandForShell("zsh", projCfg)
						cfgFile := o.getConfigFilePath()

						toolBlockLines = append(toolBlockLines,
							fmt.Sprintf("if [ ! -f %s ]; then", shell.Quote(fullSourcePath)),
							fmt.Sprintf("  %s install --shim-mode --config %s %s", cliCmd, shell.Quote(cfgFile), shell.Quote(tool.Name)),
							"fi",
							fmt.Sprintf("source %s", shell.Quote(fullSourcePath)),
						)
					}
				}

				stc := getShellTypeConfig(tool, sh)

				if stc != nil {
					// Aliases
					if len(stc.Aliases) > 0 {
						aliasKeys := make([]string, 0, len(stc.Aliases))
						for k := range stc.Aliases {
							aliasKeys = append(aliasKeys, k)
						}
						sort.Strings(aliasKeys)
						for _, k := range aliasKeys {
							vResolved, err := o.resolvePlaceholder(stc.Aliases[k], tool, projCfg)
							if err != nil {
								failures.Record(o.logger, tool.Name, fmt.Errorf("resolving %s alias %q: %w", sh, k, err))
								continue
							}
							if sh == "powershell" {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("Set-Alias -Name %s -Value %q", k, vResolved))
							} else {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("alias %s='%s'", k, strings.ReplaceAll(vResolved, "'", "'\\''")))
							}
						}
					}

					// Functions come before the scripts so that an always script or a
					// sourceFunction can call a function declared on the same tool.
					if len(stc.Functions) > 0 {
						funcKeys := make([]string, 0, len(stc.Functions))
						for name := range stc.Functions {
							funcKeys = append(funcKeys, name)
						}
						sort.Strings(funcKeys)
						for _, name := range funcKeys {
							body := stc.Functions[name]
							formattedBody := formatFunctionBody(body)
							if sh == "powershell" {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("function %s {\n%s\n}", name, formattedBody))
							} else {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("%s() {\n%s\n}", name, formattedBody))
							}
						}
					}

					// Script-like calls are emitted in the order the tool author wrote them:
					// always, once, sourceFile, source and sourceFunction share one list.
					cleanToolName := strings.ReplaceAll(tool.Name, "-", "_")
					inlineSourceCounter := 0
					for _, scr := range stc.Scripts {
						switch scr.Kind {
						case config.ShellScriptAlways:
							valResolved, err := o.resolvePlaceholder(scr.Value, tool, projCfg)
							if err != nil {
								failures.Record(o.logger, tool.Name, fmt.Errorf("resolving %s script: %w", sh, err))
								continue
							}
							toolBlockLines = append(toolBlockLines, unindentString(valResolved))

						case config.ShellScriptOnce:
							valResolved, err := o.resolvePlaceholder(scr.Value, tool, projCfg)
							if err != nil {
								failures.Record(o.logger, tool.Name, fmt.Errorf("resolving %s script: %w", sh, err))
								continue
							}
							ext := sh
							if sh == "powershell" {
								ext = "ps1"
							} else if sh == "bash" {
								ext = "sh"
							}
							onceFileName := fmt.Sprintf("once-%03d.%s", onceCounter, ext)
							onceCounter++
							onceFilePath := filepath.Join(onceDir, onceFileName)

							var scriptContent string
							if sh == "powershell" {
								scriptContent = valResolved + "\nRemove-Item $MyInvocation.MyCommand.Path -ErrorAction SilentlyContinue\n"
							} else if sh == "zsh" {
								scriptContent = valResolved + "\nrm -f \"${(%):-%x}\"\n"
							} else {
								scriptContent = valResolved + "\nrm -f \"${BASH_SOURCE[0]}\"\n"
							}

							err = fsys.WriteFile(onceFilePath, []byte(scriptContent), 0777)
							if err != nil {
								failures.Record(o.logger, tool.Name, fmt.Errorf("writing %s once script: %w", sh, err))
								continue
							}

						case config.ShellScriptSourceFile:
							resolvedPath := o.resolveSourceFilePath(scr.Value, tool)
							if sh == "powershell" {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("if (Test-Path -LiteralPath %s) { . %s }", shell.QuotePowerShell(resolvedPath), shell.QuotePowerShell(resolvedPath)))
							} else {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("[[ -f %s ]] && source %s", shell.Quote(resolvedPath), shell.Quote(resolvedPath)))
							}

						case config.ShellScriptSource:
							funcName := fmt.Sprintf("__dotfiles_source_inline_%s_%d", cleanToolName, inlineSourceCounter)
							inlineSourceCounter++
							formattedContent := formatFunctionBody(scr.Value)
							if sh == "powershell" {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("function %s {\n%s\n}", funcName, formattedContent))
								toolBlockLines = append(toolBlockLines, fmt.Sprintf(". (%s)", funcName))
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("Remove-Item Function:\\%s -ErrorAction SilentlyContinue", funcName))
							} else {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("%s() {\n%s\n}", funcName, formattedContent))
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("source <(%s)", funcName))
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("unset -f %s", funcName))
							}

						case config.ShellScriptSourceFunction:
							if sh == "powershell" {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf(". (%s)", scr.Value))
							} else {
								toolBlockLines = append(toolBlockLines, fmt.Sprintf("source <(%s)", scr.Value))
							}
						}
					}
				}

				if len(toolBlockLines) > 0 {
					scriptLines = append(scriptLines, shellinit.GenerateToolHeader(tool.ConfigFilePath))
					scriptLines = append(scriptLines, strings.Join(toolBlockLines, "\n"))
				}
			}
			scriptLines = append(scriptLines, "")

			// 6. Once script loop
			if onceCounter > 1 {
				scriptLines = append(scriptLines, shellinit.FormatOnceLoop(sh, onceDir))
				scriptLines = append(scriptLines, "")
			}

			// Tool initializations can put their own directories in front of PATH, as `brew shellenv` does, which
			// would let a binary there shadow the tool a shim runs. Place the shims first again after them;
			// FormatPath leaves PATH unchanged when they still are.
			scriptLines = append(scriptLines, shellinit.FormatPath(sh, projCfg.Paths.TargetDir))
			scriptLines = append(scriptLines, "")

			// 7. Shell Completions Setup
			scriptLines = append(scriptLines, shellinit.GenerateSectionHeader("Shell Completions Setup"))
			completionsDir := filepath.Join(shellScriptsDir, sh, "completions")
			if err := fsys.MkdirAll(completionsDir, 0755); err != nil {
				return err
			}
			scriptLines = append(scriptLines, shellinit.FormatCompletionLoad(sh, completionsDir))
			scriptLines = append(scriptLines, "")

			// 8. End of Generated File
			scriptLines = append(scriptLines, shellinit.GenerateEndOfFile())

			// Write main file
			ext := sh
			if sh == "powershell" {
				ext = "ps1"
			}
			mainFilePath := filepath.Join(shellScriptsDir, "main."+ext)
			err := fsys.WriteFile(mainFilePath, []byte(strings.Join(scriptLines, "\n")+"\n"), 0666)
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	var manifestErr error
	if manifest.HasSecrets() {
		if writeErr := secrets.WriteManifest(o.fs, manifestPath, manifest); writeErr != nil {
			manifestErr = fmt.Errorf("writing secrets manifest: %w", writeErr)
		}
	} else {
		if rmErr := secrets.RemoveManifest(o.fs, manifestPath); rmErr != nil {
			manifestErr = fmt.Errorf("cleaning stale secrets manifest: %w", rmErr)
		}
	}
	return errors.Join(manifestErr, failures.Err())
}

// resolveSourceFilePath turns a .sourceFile() argument into the absolute,
// forward-slash path the generated script sources: relative paths are anchored at
// the tool's configuration directory.
func (o *Orchestrator) resolveSourceFilePath(path string, tool *config.ToolConfig) string {
	resolved := path
	if !o.fs.IsAbs(path) {
		resolved = filepath.Join(filepath.Dir(tool.ConfigFilePath), path)
	}
	if abs, err := o.fs.Abs(resolved); err == nil {
		resolved = abs
	}
	return filepath.ToSlash(resolved)
}

func getShellTypeConfig(tool *config.ToolConfig, sh string) *config.ShellTypeConfig {
	if tool == nil || tool.ShellConfigs == nil {
		return nil
	}
	switch sh {
	case "zsh":
		return tool.ShellConfigs.Zsh
	case "bash":
		return tool.ShellConfigs.Bash
	case "powershell":
		return tool.ShellConfigs.Powershell
	default:
		return nil
	}
}

func unindentString(s string) string {
	lines := strings.Split(s, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}

	firstLine := lines[0]
	baseIndent := len(firstLine) - len(strings.TrimLeft(firstLine, " \t"))

	var formatted []string
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			formatted = append(formatted, "")
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " \t"))
		cut := baseIndent
		if indent < cut {
			cut = indent
		}
		formatted = append(formatted, l[cut:])
	}
	return strings.Join(formatted, "\n")
}

func formatFunctionBody(body string) string {
	lines := strings.Split(body, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}

	// Base indent is defined by the first non-empty line of the function body
	firstLine := lines[0]
	baseIndent := len(firstLine) - len(strings.TrimLeft(firstLine, " \t"))

	var formatted []string
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			formatted = append(formatted, "")
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " \t"))
		cut := baseIndent
		if indent < cut {
			cut = indent
		}
		formatted = append(formatted, "  "+l[cut:])
	}
	return strings.Join(formatted, "\n")
}

// CliCommandForShell returns this CLI's invocation with each argument quoted for
// bash/zsh or PowerShell. Prompts and generated wrappers share this rendering.
func (o *Orchestrator) CliCommandForShell(sh string, projCfg *config.ProjectConfig) string {
	args, searchPath := o.shellCLIArgsForProject(projCfg)
	quote := shell.Quote
	if sh == "powershell" {
		quote = shell.QuotePowerShell
	}
	if len(args) == 1 && args[0] == "dotfiles" {
		if sh != "powershell" {
			return "command dotfiles"
		}
		if searchPath {
			return "(Get-Command dotfiles -CommandType Application -ErrorAction Stop).Source"
		}
		if projCfg != nil && projCfg.Paths.TargetDir != "" {
			args[0] = filepath.Join(projCfg.Paths.TargetDir, "dotfiles")
		}
	}
	for i, arg := range args {
		args[i] = quote(arg)
	}
	command := strings.Join(args, " ")
	if assignment := o.getCliEnvironment(); assignment != "" {
		name, value, _ := strings.Cut(assignment, "=")
		if sh == "powershell" {
			// Environment variables are process-wide, even inside a script block.
			// Restore the caller's value after success or failure.
			return fmt.Sprintf("{ $__dotfiles_previous_root = $env:%s; try { $env:%s = %s; & %s @args } finally { $env:%s = $__dotfiles_previous_root } }", name, name, quote(value), command, name)
		}
		return name + "=" + quote(value) + " " + command
	}
	return command
}

func secretVarNames(sm secrets.ShellManifest) []string {
	if len(sm.Vars) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(sm.Vars))
	names := make([]string, 0, len(sm.Vars))
	for _, v := range sm.Vars {
		if v.Name == "" {
			continue
		}
		if _, ok := seen[v.Name]; ok {
			continue
		}
		seen[v.Name] = struct{}{}
		names = append(names, v.Name)
	}
	sort.Strings(names)
	return names
}

func formatClearSecretEnv(sh string, varNames []string) string {
	targets := make([]string, 0, 2+len(varNames))
	targets = append(targets, secrets.HashEnvVar, secrets.AuthEnvVar)
	targets = append(targets, varNames...)
	if sh == "powershell" {
		psTargets := make([]string, 0, len(targets))
		for _, name := range targets {
			psTargets = append(psTargets, "Env:"+name)
		}
		return fmt.Sprintf("Remove-Item %s -ErrorAction SilentlyContinue", strings.Join(psTargets, ", "))
	}
	return fmt.Sprintf("unset %s", strings.Join(targets, " "))
}

func formatDotfilesShellWrapper(sh, cliCmd, configFilePath string, hasShellSecrets bool, manifestPath string, varNames []string) string {
	var baseCall string
	if sh == "powershell" {
		if configFilePath != "" {
			baseCall = fmt.Sprintf("& %s --config %s $args", cliCmd, shell.QuotePowerShell(configFilePath))
		} else {
			baseCall = fmt.Sprintf("& %s $args", cliCmd)
		}
		if !hasShellSecrets {
			return fmt.Sprintf("function dotfiles {\n  %s\n}", baseCall)
		}
		return fmt.Sprintf(`function dotfiles {
  if ($args.Count -ge 2 -and $args[0] -eq 'secrets' -and $args[1] -eq 'load' -and -not ($args -contains '-h' -or $args -contains '--help')) {
    $__dotfiles_rest = if ($args.Count -gt 2) { $args[2..($args.Count - 1)] } else { @() }
    %s
    $__dotfiles_prev_enc = [Console]::OutputEncoding
    $__dotfiles_rc = 0
    try {
      [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
      $__dotfiles_secrets_out = (& %s secrets env --shell powershell --manifest %s @__dotfiles_rest) -join "`+"`n"+`"
      $__dotfiles_rc = $LASTEXITCODE
    } finally {
      [Console]::OutputEncoding = $__dotfiles_prev_enc
    }
    if ($__dotfiles_secrets_out) {
      Invoke-Expression $__dotfiles_secrets_out
    }
    Remove-Variable __dotfiles_secrets_out, __dotfiles_rest, __dotfiles_prev_enc -ErrorAction SilentlyContinue
    $global:LASTEXITCODE = $__dotfiles_rc
    Remove-Variable __dotfiles_rc -ErrorAction SilentlyContinue
    return
  }
  %s
}`, formatClearSecretEnv(sh, varNames), cliCmd, shell.QuotePowerShell(filepath.ToSlash(manifestPath)), baseCall)
	}

	if configFilePath != "" {
		baseCall = fmt.Sprintf("%s --config %s \"$@\"", cliCmd, shell.Quote(configFilePath))
	} else {
		baseCall = fmt.Sprintf("%s \"$@\"", cliCmd)
	}
	if !hasShellSecrets {
		return fmt.Sprintf("dotfiles() {\n  %s\n}", baseCall)
	}
	return fmt.Sprintf(`dotfiles() {
  if [ "${1:-}" = "secrets" ] && [ "${2:-}" = "load" ]; then
    local __dotfiles_help=0 __dotfiles_arg
    for __dotfiles_arg in "$@"; do
      case "$__dotfiles_arg" in
        -h|--help) __dotfiles_help=1; break ;;
      esac
    done
    if [ "$__dotfiles_help" -eq 0 ]; then
      shift 2
      local __dotfiles_xtrace=0 __dotfiles_rc=0 __dotfiles_eval_rc=0 __dotfiles_secrets_out
      case "$-" in
        *x*) __dotfiles_xtrace=1; set +x ;;
      esac
      %s
      __dotfiles_secrets_out="$(%s secrets env --shell %s --manifest %s "$@")" || __dotfiles_rc=$?
      if [ -n "$__dotfiles_secrets_out" ]; then
        eval "$__dotfiles_secrets_out" || __dotfiles_eval_rc=$?
        if [ "$__dotfiles_rc" -eq 0 ] && [ "$__dotfiles_eval_rc" -ne 0 ]; then
          __dotfiles_rc=$__dotfiles_eval_rc
        fi
      fi
      unset __dotfiles_secrets_out
      if [ "$__dotfiles_xtrace" -eq 1 ]; then
        set -x
      fi
      return "$__dotfiles_rc"
    fi
  fi
  %s
}`, formatClearSecretEnv(sh, varNames), cliCmd, sh, shell.Quote(filepath.ToSlash(manifestPath)), baseCall)
}

func formatShellSecretLoader(sh, cliCmd, manifestPath, shellHash, opMode string, varNames []string) string {
	slashManifest := filepath.ToSlash(manifestPath)
	if opMode == "" {
		opMode = config.OnePasswordModeAuto
	}
	clearEnv := formatClearSecretEnv(sh, varNames)
	if sh == "powershell" {
		authExpr := fmt.Sprintf("$__dotfiles_auth_mode = %s", shell.QuotePowerShell(opMode))
		if opMode == config.OnePasswordModeAuto {
			authExpr = `$__dotfiles_ws = [char[]]@(0x20, 0x09, 0x0a, 0x0b, 0x0c, 0x0d)
$__dotfiles_auth_mode = if ($env:OP_SERVICE_ACCOUNT_TOKEN -and $env:OP_SERVICE_ACCOUNT_TOKEN.Trim($__dotfiles_ws)) {
  'service'
} elseif ($env:OP_CONNECT_HOST -and $env:OP_CONNECT_HOST.Trim($__dotfiles_ws) -and $env:OP_CONNECT_TOKEN -and $env:OP_CONNECT_TOKEN.Trim($__dotfiles_ws)) {
  'connect'
} else {
  'account'
}
Remove-Variable __dotfiles_ws -ErrorAction SilentlyContinue`
		}
		return fmt.Sprintf(`# 1Password-backed environment secrets
%s
if ($__dotfiles_auth_mode -ne 'account' -or $env:%s -ne %s -or $env:%s -ne 'account') {
  %s
  $__dotfiles_prev_enc = [Console]::OutputEncoding
  try {
    [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
    $__dotfiles_secrets_out = (& %s secrets env --shell powershell --manifest %s) -join "`+"`n"+`"
  } finally {
    [Console]::OutputEncoding = $__dotfiles_prev_enc
  }
  if ($__dotfiles_secrets_out) {
    Invoke-Expression $__dotfiles_secrets_out
  }
  Remove-Variable __dotfiles_secrets_out, __dotfiles_prev_enc -ErrorAction SilentlyContinue
}
Remove-Variable __dotfiles_auth_mode -ErrorAction SilentlyContinue`,
			authExpr,
			secrets.HashEnvVar, shell.QuotePowerShell(shellHash),
			secrets.AuthEnvVar,
			clearEnv,
			cliCmd, shell.QuotePowerShell(slashManifest),
		)
	}

	authSetup := fmt.Sprintf("__dotfiles_auth_mode=%s", shell.Quote(opMode))
	if opMode == config.OnePasswordModeAuto {
		authSetup = `case "${OP_SERVICE_ACCOUNT_TOKEN:-}" in
  *[!$' \t\r\n\v\f']*)
    __dotfiles_auth_mode='service'
    ;;
  *)
    case "${OP_CONNECT_HOST:-}" in
      *[!$' \t\r\n\v\f']*)
        case "${OP_CONNECT_TOKEN:-}" in
          *[!$' \t\r\n\v\f']*) __dotfiles_auth_mode='connect' ;;
          *) __dotfiles_auth_mode='account' ;;
        esac
        ;;
      *)
        __dotfiles_auth_mode='account'
        ;;
    esac
    ;;
esac`
	}
	return fmt.Sprintf(`# 1Password-backed environment secrets
__dotfiles_xtrace=0
case "$-" in
  *x*) __dotfiles_xtrace=1; set +x ;;
esac
%s
if [ "$__dotfiles_auth_mode" != 'account' ] || [ "${%s:-}" != %s ] || [ "${%s:-}" != 'account' ]; then
  %s
  __dotfiles_secrets_out="$(%s secrets env --shell %s --manifest %s)" || true
  if [ -n "$__dotfiles_secrets_out" ]; then
    eval "$__dotfiles_secrets_out" || true
  fi
  unset __dotfiles_secrets_out
fi
unset __dotfiles_auth_mode
if [ "$__dotfiles_xtrace" -eq 1 ]; then
  set -x
fi
unset __dotfiles_xtrace`,
		authSetup,
		secrets.HashEnvVar, shell.Quote(shellHash),
		secrets.AuthEnvVar,
		clearEnv,
		cliCmd, sh, shell.Quote(slashManifest),
	)
}
