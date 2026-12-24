package shellinit

import (
	"fmt"
	"strings"

	shellquote "github.com/alexgorbatchev/dotfiles/pkg/shell"
)

// PowerShellSetAliasHelper defines the function that sets every alias. The generated
// script needs it once, before its first alias. Set-Alias alone fails for a name that
// PowerShell protects, such as gc or cd, and leaves the built-in alias in place.
const PowerShellSetAliasHelper = `function __dotfiles_set_alias([string]$Name, [string]$Value) {
  try {
    Set-Alias -Name $Name -Value $Value -Scope 1 -Force -ErrorAction Stop
  } catch {
    # PowerShell refuses to replace an AllScope alias, such as cd, without this option.
    Set-Alias -Name $Name -Value $Value -Scope 1 -Force -Option AllScope
  }
}`

// PowerShellRunAliasHelper defines the function every PowerShellAliasWrapper calls. The
// generated script needs it once, before its first wrapper and after
// PowerShellSetAliasHelper, which it uses.
//
// An alias in bash and zsh is text the shell reads when the alias is used. The helper
// reproduces that in PowerShell:
//
//   - The text is parsed when the alias runs. A value that is not valid PowerShell, such
//     as one written for bash in a block shared by every shell, then fails on its own
//     instead of preventing the whole generated script from loading.
//   - Within the text, the alias's own name means what it meant without the alias: the
//     alias PowerShell ships under that name, or else the function, cmdlet or program. A
//     local alias provides that, at whichever position in the text the name appears.
//   - PowerShell splits -name:value into two arguments before a function sees them, and
//     then drops the name when it hands them to a program, so they are joined again.
//
// The variables are prefixed because the alias's text can see them.
const PowerShellRunAliasHelper = `function __dotfiles_run_alias([string]$__dotfiles_name, [string]$__dotfiles_text, [object[]]$__dotfiles_args) {
  $__dotfiles_piped = $MyInvocation.ExpectingInput
  if ($__dotfiles_piped) { $__dotfiles_text = '$input | ' + $__dotfiles_text }
  $__dotfiles_script = [scriptblock]::Create($__dotfiles_text + ' @args')
  $__dotfiles_commands = @($__dotfiles_script.Ast.FindAll({ $args[0] -is [System.Management.Automation.Language.CommandAst] }, $true))
  if (@($__dotfiles_commands | ForEach-Object { $_.GetCommandName() }) -contains $__dotfiles_name) {
    $__dotfiles_target = [System.Management.Automation.Runspaces.InitialSessionState]::CreateDefault().Commands[$__dotfiles_name] |
      Where-Object { $_.CommandType -eq 'Alias' } | Select-Object -First 1 -ExpandProperty Definition
    if (-not $__dotfiles_target) {
      $__dotfiles_target = Get-Command -Name $__dotfiles_name -CommandType Function, Cmdlet, ExternalScript, Application -TotalCount 1 -ErrorAction Ignore |
        ForEach-Object { if ($_.CommandType -in 'ExternalScript', 'Application') { $_.Source } else { $_.Name } }
    }
    if (-not $__dotfiles_target) { throw "The alias '$__dotfiles_name' runs '$__dotfiles_name', which was not found." }
    __dotfiles_set_alias $__dotfiles_name $__dotfiles_target
  }
  if (@($__dotfiles_args | Where-Object { $_ -is [string] -and $_.EndsWith(':') -and $_.PSObject.Properties['<CommandParameterName>'] }).Count) {
    $__dotfiles_last = $__dotfiles_commands | Where-Object { $_.Extent.EndOffset -eq $__dotfiles_script.Ast.Extent.EndOffset } | Select-Object -First 1
    $__dotfiles_info = if ($__dotfiles_last) { Get-Command -Name $__dotfiles_last.GetCommandName() -TotalCount 1 -ErrorAction Ignore }
    if ($__dotfiles_info -and $__dotfiles_info.CommandType -eq 'Alias') { $__dotfiles_info = $__dotfiles_info.ResolvedCommand }
    if ($__dotfiles_info -and $__dotfiles_info.CommandType -eq 'Application') {
      $__dotfiles_args = @(for ($__dotfiles_i = 0; $__dotfiles_i -lt $__dotfiles_args.Count; $__dotfiles_i++) {
        $__dotfiles_arg = $__dotfiles_args[$__dotfiles_i]
        if ($__dotfiles_arg -is [string] -and $__dotfiles_arg.EndsWith(':') -and $__dotfiles_arg.PSObject.Properties['<CommandParameterName>']) {
          $__dotfiles_i++
          $__dotfiles_arg + ($__dotfiles_args[$__dotfiles_i] -join ',')
        } else {
          , $__dotfiles_arg
        }
      })
    }
  }
  if ($__dotfiles_piped) { $input | & $__dotfiles_script @__dotfiles_args } else { & $__dotfiles_script @__dotfiles_args }
}`

// PowerShellAliasWrapper returns the code that makes name run a value of more than one
// word. Set-Alias can only name one command, so the alias names a function that runs the
// text with the caller's arguments and piped input. Keeping an alias in front of the
// function, rather than naming the function itself, is what replaces an alias PowerShell
// ships: aliases are looked up before functions.
func PowerShellAliasWrapper(name, value string) string {
	text := strings.TrimSpace(value)
	if text[0] == '"' || text[0] == '\'' {
		// PowerShell reads a leading quoted word as a string to print, not as a command.
		text = "& " + text
	}
	function := powerShellAliasFunctionName(name)
	run := fmt.Sprintf("__dotfiles_run_alias %s %s $args", shellquote.QuotePowerShell(name), shellquote.QuotePowerShell(text))
	return fmt.Sprintf(`function %s {
  if ($MyInvocation.ExpectingInput) { $input | %s } else { %s }
}
__dotfiles_set_alias %s %s`, function, run, run, shellquote.QuotePowerShell(name), function)
}

// powerShellAliasFunctionName names an alias's function. Alias names such as ".." or "?"
// hold characters that a function definition or a command lookup interprets, so all but
// ASCII letters and digits are written as code points.
func powerShellAliasFunctionName(name string) string {
	var b strings.Builder
	b.WriteString("__dotfiles_alias_")
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "_%x_", r)
		}
	}
	return b.String()
}
