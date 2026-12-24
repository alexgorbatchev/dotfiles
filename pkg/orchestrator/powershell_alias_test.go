package orchestrator

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/shell"
)

// Set-Alias names one command, so an alias of several words needs generated code of its
// own. Only running that code shows that it works: the cases below are the ones that
// produce plausible-looking scripts which recurse, are never reached, or lose arguments.
func TestGeneratedPowerShellAliasesRun(t *testing.T) {
	pwsh, err := osexec.LookPath("pwsh")
	if err != nil {
		t.Skipf("pwsh is unavailable: %v", err)
	}
	stubShell, err := osexec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable for the executable fixture")
	}

	p := newBashRuntimeProject(t)
	binDir := filepath.Join(p.homeDir, "my tools")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	probe := "#!" + stubShell + "\nprintf '%s' \"${0##*/}\"\nfor arg in \"$@\"; do printf '<%s>' \"$arg\"; done\n[ -z \"$READ_STDIN\" ] || tr '\\n' ','\necho\nexit \"${PROBE_EXIT:-0}\"\n"
	for _, name := range []string{"probe", "selfnamed"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(probe), 0755); err != nil {
			t.Fatal(err)
		}
	}
	probePath := filepath.Join(binDir, "probe")
	firstLine := filepath.Join(p.homeDir, "lines.txt")
	if err := os.WriteFile(firstLine, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	aliases := &config.ShellTypeConfig{Aliases: map[string]string{
		"single":     "probe",
		"gp":         "probe",
		"cd":         "probe",
		"gcm":        "gcm",
		"spacedpath": probePath,
		"quotedpath": `"` + probePath + `" --flag`,
		"ghp":        "probe pr",
		"quoting":    `probe 'it''s $literal' "$env:PROBE_VALUE"`,
		"selfnamed":  "selfnamed --color",
		"chained":    "probe first; chained second",
		"gc":         "gc -TotalCount 1",
		"gl":         "probe log",
		"dir":        "probe dir",
		"..":         "probe up",
		"missing":    "missing --flag",
		"bashonly":   "if [ -f x ]; then probe; fi",
	}}
	// The program an alias shadows can itself be found under the alias's name.
	if err := os.Symlink(probePath, filepath.Join(binDir, "chained")); err != nil {
		t.Fatal(err)
	}
	tool := &config.ToolConfig{
		Name:           "aliases",
		ConfigFilePath: filepath.Join(p.homeDir, "aliases.tool.ts"),
		ShellConfigs:   &config.ShellConfigs{Powershell: aliases},
	}
	if err := p.orch.generateShellScripts(context.Background(), []*config.ToolConfig{tool}, p.projCfg); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, command, want string
	}{
		{"single word", "single a", "probe<a>"},
		{"single word replaces a read-only built-in alias", "gp a", "probe<a>"},
		{"single word replaces an all-scope built-in alias", "cd a", "probe<a>"},
		{"single word that names itself", "(gcm Get-Date).Name", "Get-Date"},
		{"path with spaces is one command", "spacedpath a", "probe<a>"},
		{"quoted path with spaces", "quotedpath a", "probe<--flag><a>"},
		{"several words", "ghp", "probe<pr>"},
		{"extra arguments", `ghp 'a b' '' '$x' "it's" --f=x -Name v '--' z`, "probe<pr><a b><><$x><it's><--f=x><-Name><v><--><z>"},
		{"colon argument keeps its name", "ghp -p:Configuration=Release -k:a,b", "probe<pr><-p:Configuration=Release><-k:a,b>"},
		{"quotes and variables in the value", "quoting a", "probe<it's $literal><expanded value><a>"},
		{"shadows its own program", "selfnamed a", "selfnamed<--color><a>"},
		{"names itself later in the value", "chained a", "probe<first>|chained<second><a>"},
		{"shadows and runs a built-in alias", "gc -Path " + shell.QuotePowerShell(firstLine), "one"},
		{"built-in command keeps a colon parameter", "gc -Path:" + shell.QuotePowerShell(firstLine), "one"},
		{"replaces a read-only built-in alias", "gl a", "probe<log><a>"},
		{"replaces an all-scope built-in alias", "dir a", "probe<dir><a>"},
		{"name with special characters", ".. a", "probe<up><a>"},
		{"piped input", "$env:READ_STDIN = '1'; 'x', 'y' | ghp a; $env:READ_STDIN = ''", "probe<pr><a>x,y,"},
		{"exit status", "$env:PROBE_EXIT = '7'; ghp; $LASTEXITCODE; $env:PROBE_EXIT = ''", "probe<pr>|7"},
		{"shadowed command is absent", "try { missing } catch { \"$_\" }", "The alias 'missing' runs 'missing', which was not found."},
		{"value that is not PowerShell", "try { bashonly } catch { $_.Exception.InnerException.GetType().Name }", "ParseException"},
	}

	// Loading the script twice is what reloading a profile does. The second load finds
	// its own aliases in place of the ones it replaced.
	main := shell.QuotePowerShell(filepath.Join(p.projCfg.Paths.ShellScriptsDir, "main.ps1"))
	script := "$ErrorActionPreference = 'Stop'\n. " + main + "\n. " + main + "\n"
	for _, tt := range cases {
		script += "[Console]::WriteLine('" + tt.name + "=' + (@(" + "& { " + tt.command + " }" + ") -join '|'))\n"
	}
	scriptPath := filepath.Join(p.homeDir, "run.ps1")
	if err := os.WriteFile(scriptPath, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := osexec.CommandContext(ctx, pwsh, "-NoLogo", "-NoProfile", "-NonInteractive", "-File", scriptPath)
	cmd.Env = append(os.Environ(), "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"), "PROBE_VALUE=expanded value", "READ_STDIN=", "PROBE_EXIT=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running generated aliases: %v\n%s", err, output)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		name, value, _ := strings.Cut(line, "=")
		got[name] = strings.TrimRight(value, "\r")
	}
	for _, tt := range cases {
		if got[tt.name] != tt.want {
			t.Errorf("%s: %s printed %q, want %q", tt.name, tt.command, got[tt.name], tt.want)
		}
	}
	if t.Failed() {
		t.Logf("output:\n%s", output)
	}
}

// The machine running the tests may have no pwsh, so the choice between a plain alias and a
// wrapper is also checked in the script itself.
func TestGeneratedPowerShellAliasForms(t *testing.T) {
	t.Parallel()
	memFS := newMemFS()
	orch := newTestOrchestrator(t, memFS, "")
	projCfg := &config.ProjectConfig{Paths: config.PathsConfig{
		HomeDir:         "/home/user",
		GeneratedDir:    "/home/user/.generated",
		ShellScriptsDir: "/home/user/.generated/shell-scripts",
		TargetDir:       "/home/user/.generated/user-bin",
	}}
	if err := memFS.MkdirAll("/opt/my app", 0755); err != nil {
		t.Fatal(err)
	}
	if err := memFS.WriteFile("/opt/my app/run", nil, 0755); err != nil {
		t.Fatal(err)
	}
	toolWith := func(name string, aliases map[string]string) *config.ToolConfig {
		return &config.ToolConfig{
			Name:           name,
			ConfigFilePath: "/home/user/tools/" + name + ".tool.ts",
			ShellConfigs:   &config.ShellConfigs{Powershell: &config.ShellTypeConfig{Aliases: aliases}},
		}
	}
	generate := func(tools ...*config.ToolConfig) string {
		t.Helper()
		if err := orch.generateShellScripts(context.Background(), tools, projCfg); err != nil {
			t.Fatal(err)
		}
		content, err := memFS.ReadFile("/home/user/.generated/shell-scripts/main.ps1")
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}

	const helper = "function __dotfiles_run_alias("
	single := generate(toolWith("one", map[string]string{"g": "git", "app": "/opt/my app/run"}))
	for _, want := range []string{`__dotfiles_set_alias 'g' "git"`, `__dotfiles_set_alias 'app' "/opt/my app/run"`} {
		if !strings.Contains(single, want) {
			t.Errorf("expected %q in:\n%s", want, single)
		}
	}
	if strings.Contains(single, helper) {
		t.Error("aliases that name one command should not need the function that runs text")
	}

	several := generate(
		toolWith("one", map[string]string{"ghp": "gh pr"}),
		toolWith("two", map[string]string{"app": "/opt/my app/run --flag", "q": "'quoted' $x"}),
	)
	for _, want := range []string{
		"__dotfiles_run_alias 'ghp' 'gh pr' $args",
		"__dotfiles_run_alias 'app' '/opt/my app/run --flag' $args",
		"__dotfiles_run_alias 'q' '& ''quoted'' $x' $args",
	} {
		if !strings.Contains(several, want) {
			t.Errorf("expected %q in:\n%s", want, several)
		}
	}
	for _, definition := range []string{helper, "function __dotfiles_set_alias("} {
		if count := strings.Count(several, definition); count != 1 {
			t.Errorf("%q defined %d times, want once", definition, count)
		}
	}
	if strings.Contains(several, `-Value "gh pr"`) {
		t.Error("a value of several words must not be the name of one command")
	}
}
