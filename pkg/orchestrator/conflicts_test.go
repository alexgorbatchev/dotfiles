package orchestrator

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
)

func TestDetectConflicts_AliasShadowsBinary(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:           "flutter",
			ConfigFilePath: "/home/user/dotfiles/tools/flutter.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"fd": "flutter doctor",
					},
				},
			},
		},
		{
			Name:           "fd",
			ConfigFilePath: "/home/user/dotfiles/tools/fd.tool.ts",
			Binaries: []interface{}{
				map[string]interface{}{"name": "fd"},
			},
		},
	}

	conflicts := DetectConflicts(tools, "/home/user/dotfiles")
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}

	c := conflicts[0]
	if c.Kind != ConflictAliasShadowsBinary {
		t.Errorf("expected kind %q, got %q", ConflictAliasShadowsBinary, c.Kind)
	}
	if c.ToolName != "flutter" || c.Name != "fd" || c.OtherTool != "fd" {
		t.Errorf("unexpected conflict fields: %+v", c)
	}
	wantMsg := `alias "fd" ('flutter doctor') shadows shim "fd" from tools/fd.tool.ts`
	if c.Message != wantMsg {
		t.Errorf("got message %q, want %q", c.Message, wantMsg)
	}
}

func TestDetectConflicts_FunctionShadowsBinary(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:           "custom-bat",
			ConfigFilePath: "/home/user/dotfiles/tools/custom-bat.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Bash: &config.ShellTypeConfig{
					Functions: map[string]string{
						"bat": "echo bat wrapper",
					},
				},
			},
		},
		{
			Name:           "bat",
			ConfigFilePath: "/home/user/dotfiles/tools/bat.tool.ts",
			Binaries: []interface{}{
				map[string]interface{}{"name": "bat"},
			},
		},
	}

	conflicts := DetectConflicts(tools, "/home/user/dotfiles")
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}

	c := conflicts[0]
	if c.Kind != ConflictFunctionShadowsBinary {
		t.Errorf("expected kind %q, got %q", ConflictFunctionShadowsBinary, c.Kind)
	}
	if c.ToolName != "custom-bat" || c.Name != "bat" || c.OtherTool != "bat" {
		t.Errorf("unexpected conflict fields: %+v", c)
	}
	wantMsg := `function "bat" shadows shim "bat" from tools/bat.tool.ts`
	if c.Message != wantMsg {
		t.Errorf("got message %q, want %q", c.Message, wantMsg)
	}
}

func TestDetectConflicts_AliasCollision(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:           "tool1",
			ConfigFilePath: "/home/user/dotfiles/tools/tool1.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"ll": "ls -la",
					},
				},
			},
		},
		{
			Name:           "tool2",
			ConfigFilePath: "/home/user/dotfiles/tools/tool2.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"ll": "eza -la",
					},
				},
			},
		},
	}

	conflicts := DetectConflicts(tools, "/home/user/dotfiles")
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}

	c := conflicts[0]
	if c.Kind != ConflictAliasCollision {
		t.Errorf("expected kind %q, got %q", ConflictAliasCollision, c.Kind)
	}
	wantMsg := `alias "ll" ('ls -la') collides with alias from tools/tool2.tool.ts`
	if c.Message != wantMsg {
		t.Errorf("got message %q, want %q", c.Message, wantMsg)
	}
}

func TestDetectConflicts_FunctionCollision(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:           "tool1",
			ConfigFilePath: "/home/user/dotfiles/tools/tool1.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Powershell: &config.ShellTypeConfig{
					Functions: map[string]string{
						"myfn": "Write-Host 1",
					},
				},
			},
		},
		{
			Name:           "tool2",
			ConfigFilePath: "/home/user/dotfiles/tools/tool2.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Powershell: &config.ShellTypeConfig{
					Functions: map[string]string{
						"myfn": "Write-Host 2",
					},
				},
			},
		},
	}

	conflicts := DetectConflicts(tools, "/home/user/dotfiles")
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}

	c := conflicts[0]
	if c.Kind != ConflictFunctionCollision {
		t.Errorf("expected kind %q, got %q", ConflictFunctionCollision, c.Kind)
	}
	wantMsg := `function "myfn" collides with function from tools/tool2.tool.ts`
	if c.Message != wantMsg {
		t.Errorf("got message %q, want %q", c.Message, wantMsg)
	}
}

func TestDetectConflicts_BinaryCollision(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:           "tool1",
			ConfigFilePath: "/home/user/dotfiles/tools/tool1.tool.ts",
			Binaries: []interface{}{
				map[string]interface{}{"name": "shared-bin"},
			},
		},
		{
			Name:           "tool2",
			ConfigFilePath: "/home/user/dotfiles/tools/tool2.tool.ts",
			Binaries: []interface{}{
				config.BinaryConfig{Name: "shared-bin"},
			},
		},
	}

	conflicts := DetectConflicts(tools, "/home/user/dotfiles")
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d: %+v", len(conflicts), conflicts)
	}

	c := conflicts[0]
	if c.Kind != ConflictBinaryCollision {
		t.Errorf("expected kind %q, got %q", ConflictBinaryCollision, c.Kind)
	}
	wantMsg := `binary "shared-bin" collides with binary from tools/tool2.tool.ts`
	if c.Message != wantMsg {
		t.Errorf("got message %q, want %q", c.Message, wantMsg)
	}
}

func TestDetectConflicts_DisabledAndHostnameFiltering(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name:     "disabled-tool",
			Disabled: true,
			Binaries: []interface{}{
				map[string]interface{}{"name": "fd"},
			},
		},
		{
			Name:     "wrong-host-tool",
			Hostname: "non-existent-hostname-xyz-999",
			Binaries: []interface{}{
				map[string]interface{}{"name": "fd"},
			},
		},
		{
			Name: "flutter",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"fd": "flutter doctor",
					},
				},
			},
		},
	}

	conflicts := DetectConflicts(tools)
	if len(conflicts) != 0 {
		t.Fatalf("expected 0 conflicts when other tools are disabled or host-mismatched, got %d: %+v", len(conflicts), conflicts)
	}
}

// Only a shim is on PATH, so an alias or function cannot shadow a binary that gets
// none: one declared with `shim: false`, or a tool that declares no binaries at all.
func TestDetectConflicts_UnshimmedBinariesAreNotShadowed(t *testing.T) {
	shellConfigs := &config.ShellConfigs{
		Zsh: &config.ShellTypeConfig{
			Aliases:   map[string]string{"node": "node --inspect", "flutter": "flutter doctor"},
			Functions: map[string]string{"node": "echo node", "flutter": "echo flutter"},
		},
	}
	tools := []*config.ToolConfig{
		{Name: "wrappers", ShellConfigs: shellConfigs},
		{
			Name:     "nodejs",
			Binaries: []interface{}{map[string]interface{}{"name": "node", "shim": false}},
		},
		{Name: "flutter"},
	}

	if conflicts := DetectConflicts(tools); len(conflicts) != 0 {
		t.Fatalf("expected no conflicts for binaries without shims, got %d: %+v", len(conflicts), conflicts)
	}
}

func TestDetectConflicts_SameToolNoSelfConflict(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name: "mytool",
			Binaries: []interface{}{
				map[string]interface{}{"name": "mytool"},
			},
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"mytool": "mytool --extra",
					},
					Functions: map[string]string{
						"mytool": "echo mytool",
					},
				},
			},
		},
	}

	conflicts := DetectConflicts(tools)
	if len(conflicts) != 0 {
		t.Fatalf("expected 0 conflicts for self alias/function/binary, got %d: %+v", len(conflicts), conflicts)
	}
}

func TestDetectConflicts_FallbackToolOrigin(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name: "tool1",
			Binaries: []interface{}{
				map[string]interface{}{"name": "dup"},
			},
		},
		{
			Name: "tool2",
			Binaries: []interface{}{
				map[string]interface{}{"name": "dup"},
			},
		},
	}

	conflicts := DetectConflicts(tools)
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d", len(conflicts))
	}
	wantMsg := `binary "dup" collides with binary from tool2`
	if conflicts[0].Message != wantMsg {
		t.Errorf("got %q, want %q", conflicts[0].Message, wantMsg)
	}
}

func TestWarnConflicts(t *testing.T) {
	var buf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelDefault,
		Writer: &buf,
	})

	orch := &Orchestrator{
		logger: log,
	}

	tools := []*config.ToolConfig{
		{
			Name:           "flutter",
			ConfigFilePath: "/dotfiles/tools/flutter.tool.ts",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{
						"fd": "flutter doctor",
					},
				},
			},
		},
		{
			Name:           "fd",
			ConfigFilePath: "/dotfiles/tools/fd.tool.ts",
			Binaries: []interface{}{
				map[string]interface{}{"name": "fd"},
			},
		},
	}

	projCfg := &config.ProjectConfig{
		Paths: config.PathsConfig{
			DotfilesDir: "/dotfiles",
		},
	}

	orch.WarnConflicts(tools, projCfg)

	output := buf.String()
	if !strings.Contains(output, "WARN\t[flutter] alias \"fd\" ('flutter doctor') shadows shim \"fd\" from tools/fd.tool.ts") {
		t.Errorf("expected warning in log output, got:\n%s", output)
	}

	buf.Reset()
	orch.WarnConflicts(tools, nil)
	outputNil := buf.String()
	if !strings.Contains(outputNil, "WARN\t[flutter] alias \"fd\" ('flutter doctor') shadows shim \"fd\" from /dotfiles/tools/fd.tool.ts") {
		t.Errorf("expected warning with full path when projCfg is nil, got:\n%s", outputNil)
	}
}

func TestDetectConflicts_SortingTiebreakers(t *testing.T) {
	tools := []*config.ToolConfig{
		{
			Name: "alpha",
			ShellConfigs: &config.ShellConfigs{
				Bash: &config.ShellTypeConfig{
					Aliases: map[string]string{"foo": "bar", "aaa": "111"},
				},
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{"foo": "bar"},
				},
			},
			Binaries: []interface{}{
				map[string]interface{}{"name": "foo"},
			},
		},
		{
			Name: "beta1",
			ShellConfigs: &config.ShellConfigs{
				Bash: &config.ShellTypeConfig{
					Aliases: map[string]string{"foo": "bar2", "aaa": "222"},
				},
				Zsh: &config.ShellTypeConfig{
					Aliases: map[string]string{"foo": "bar2"},
				},
			},
			Binaries: []interface{}{
				map[string]interface{}{"name": "foo"},
			},
		},
		{
			Name: "beta2",
			ShellConfigs: &config.ShellConfigs{
				Bash: &config.ShellTypeConfig{
					Aliases: map[string]string{"foo": "bar3"},
				},
			},
		},
	}

	conflicts := DetectConflicts(tools)
	if len(conflicts) < 3 {
		t.Fatalf("expected multiple conflicts for sorting test, got %d", len(conflicts))
	}
}

func TestDetectConflicts_SecretEnvCollisions(t *testing.T) {
	t.Run("identical shared secret ref does not conflict", func(t *testing.T) {
		tools := []*config.ToolConfig{
			{
				Name:           "gh",
				ConfigFilePath: "/home/user/dotfiles/tools/gh.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"GH_TOKEN": {Provider: config.SecretProviderOnePassword, Ref: "op://Personal/GitHub/token", Account: "personal"},
						},
					},
				},
			},
			{
				Name:           "copilot",
				ConfigFilePath: "/home/user/dotfiles/tools/copilot.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"GH_TOKEN": {Provider: config.SecretProviderOnePassword, Ref: "op://Personal/GitHub/token", Account: "personal"},
						},
					},
				},
			},
		}

		conflicts := DetectConflicts(tools, "/home/user/dotfiles")
		if len(conflicts) != 0 {
			t.Fatalf("expected 0 conflicts for identical shared secret reference, got %+v", conflicts)
		}
	})

	t.Run("differing secret refs or mixed secret vs plain env warns", func(t *testing.T) {
		tools := []*config.ToolConfig{
			{
				Name:           "tool-a",
				ConfigFilePath: "/home/user/dotfiles/tools/tool-a.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/A/key"},
						},
						Env: map[string]string{
							"MIXED": "plain",
						},
					},
				},
			},
			{
				Name:           "tool-b",
				ConfigFilePath: "/home/user/dotfiles/tools/tool-b.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/B/key"},
							"MIXED":   {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Mixed/val"},
						},
					},
				},
			},
		}

		conflicts := DetectConflicts(tools, "/home/user/dotfiles")
		if len(conflicts) != 2 {
			t.Fatalf("expected 2 secret env conflicts, got %d: %+v", len(conflicts), conflicts)
		}
		for _, c := range conflicts {
			if c.Kind != ConflictSecretEnvCollision {
				t.Errorf("unexpected conflict kind %q: %+v", c.Kind, c)
			}
		}
	})

	t.Run("implicit default account matches explicit same account and different shells do not collide", func(t *testing.T) {
		projCfg := &config.ProjectConfig{
			Paths: config.PathsConfig{DotfilesDir: "/home/user/dotfiles"},
			Secrets: config.SecretsConfig{
				OnePassword: config.OnePasswordConfig{Account: "work"},
			},
		}
		tools := []*config.ToolConfig{
			{
				Name:           "tool-implicit",
				ConfigFilePath: "/home/user/dotfiles/tools/tool-implicit.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Work/API/key"},
						},
					},
					Bash: &config.ShellTypeConfig{
						Env: map[string]string{"API_KEY": "bash-plain"},
					},
				},
			},
			{
				Name:           "tool-explicit",
				ConfigFilePath: "/home/user/dotfiles/tools/tool-explicit.tool.ts",
				ShellConfigs: &config.ShellConfigs{
					Zsh: &config.ShellTypeConfig{
						SecretEnv: map[string]config.SecretEnvRef{
							"API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Work/API/key", Account: "work"},
						},
					},
				},
			},
		}

		conflicts := DetectConflictsWithConfig(tools, projCfg)
		if len(conflicts) != 0 {
			t.Fatalf("expected 0 conflicts when implicit default account matches explicit account and shells differ, got %+v", conflicts)
		}
	})
}
