package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

func TestBuildManifestDeterministicAndDeduplicated(t *testing.T) {
	projCfg := &config.ProjectConfig{
		Paths: config.PathsConfig{
			GeneratedDir: "/home/user/.dotfiles/.generated",
		},
		Secrets: config.SecretsConfig{
			OnePassword: config.OnePasswordConfig{
				Account: "default-acct",
			},
		},
	}

	tools := []*config.ToolConfig{
		{
			Name: "gh",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"Z_KEY":    {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Z/key", Optional: true},
						"GH_TOKEN": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/GitHub/token", Optional: true},
					},
				},
				Bash: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"GH_TOKEN": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/GitHub/token"},
					},
				},
			},
		},
		{
			Name: "copilot",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"GH_TOKEN": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/GitHub/token", Optional: false},
					},
				},
			},
		},
		{
			Name:     "disabled-tool",
			Disabled: true,
			ShellConfigs: &config.ShellConfigs{
				Powershell: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"SKIP_ME": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/Skip/key"},
					},
				},
			},
		},
	}

	m, err := BuildManifest(tools, projCfg)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if !m.HasSecrets() {
		t.Fatal("expected HasSecrets() to be true")
	}
	if !m.HasShell("zsh") || !m.HasShell("bash") || m.HasShell("powershell") {
		t.Fatalf("unexpected shell presence: zsh=%t bash=%t ps=%t", m.HasShell("zsh"), m.HasShell("bash"), m.HasShell("powershell"))
	}

	zshVars := m.Shells["zsh"].Vars
	if len(zshVars) != 2 || zshVars[0].Name != "GH_TOKEN" || zshVars[1].Name != "Z_KEY" {
		t.Fatalf("unexpected sorted zsh vars: %+v", zshVars)
	}
	if zshVars[0].Account != "default-acct" {
		t.Errorf("expected default account propagation, got %q", zshVars[0].Account)
	}
	if zshVars[0].Optional {
		t.Error("expected shared GH_TOKEN to be required when either declaration is non-optional")
	}

	// Operational knobs (prompt, timeout, cache enabled/TTL) must NOT invalidate the manifest hash.
	promptFalse := false
	disabled := false
	projTuned := *projCfg
	projTuned.Secrets.OnePassword.Prompt = &promptFalse
	projTuned.Secrets.OnePassword.Timeout = 5000
	projTuned.Secrets.Cache = config.CacheConfig{Enabled: &disabled, TTL: 9999}
	mTuned, err := BuildManifest(tools, &projTuned)
	if err != nil {
		t.Fatalf("BuildManifest tuned: %v", err)
	}
	if mTuned.Hash != m.Hash {
		t.Errorf("manifest hash changed when only prompt/timeout/cache changed: %q vs %q", mTuned.Hash, m.Hash)
	}
}

func TestBuildManifestServiceModeOmitsAccount(t *testing.T) {
	projCfg := &config.ProjectConfig{
		Paths: config.PathsConfig{GeneratedDir: "/tmp/gen"},
		Secrets: config.SecretsConfig{
			OnePassword: config.OnePasswordConfig{
				Mode: config.OnePasswordModeService,
			},
		},
	}
	tools := []*config.ToolConfig{
		{
			Name: "tool",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://V/I/f", Account: "ignored"},
					},
				},
			},
		},
	}

	m, err := BuildManifest(tools, projCfg)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if got := m.Shells["zsh"].Vars[0].Account; got != "" {
		t.Errorf("expected empty account in service mode, got %q", got)
	}
}

func TestManifestReadWriteRemoveAndValidation(t *testing.T) {
	memFS := fs.NewMemFS()
	genDir := "/home/user/.dotfiles/.generated"
	path := ManifestPath(genDir)

	m, err := BuildManifest([]*config.ToolConfig{
		{
			Name: "openai",
			ShellConfigs: &config.ShellConfigs{
				Zsh: &config.ShellTypeConfig{
					SecretEnv: map[string]config.SecretEnvRef{
						"API_KEY": {Provider: config.SecretProviderOnePassword, Ref: "op://Dev/OpenAI/key"},
					},
				},
			},
		},
	}, &config.ProjectConfig{
		Paths: config.PathsConfig{GeneratedDir: genDir},
	})
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if err := WriteManifest(memFS, path, m); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}

	loaded, err := ReadManifest(memFS, path)
	if err != nil {
		t.Fatalf("ReadManifest: %v", err)
	}
	if loaded.Hash != m.Hash || loaded.Shells["zsh"].Vars[0].Ref != "op://Dev/OpenAI/key" {
		t.Errorf("unexpected loaded manifest: %+v", loaded)
	}

	// Tampering checks at ReadManifest boundary.
	tamperCases := []struct {
		name    string
		content string
	}{
		{"unsupported version", `{"version":99}`},
		{"bad json", `{bad-json`},
		{"unknown field", `{"version":1,"evil":true}`},
		{"trailing content", `{"version":1}{"extra":1}`},
		{"bad hash", strings.Replace(string(mustRead(t, memFS, path)), m.Hash, "deadbeef", 1)},
		{"tampered generatedDir", strings.Replace(string(mustRead(t, memFS, path)), genDir, "/evil/dir", 1)},
		{"tampered var name", strings.Replace(string(mustRead(t, memFS, path)), `"API_KEY"`, `"BAD;KEY"`, 1)},
		{"tampered ref", strings.Replace(string(mustRead(t, memFS, path)), "op://Dev/OpenAI/key", "https://evil.test/x", 1)},
		{"unsupported shell", strings.Replace(string(mustRead(t, memFS, path)), `"zsh"`, `"fish"`, 1)},
	}
	for _, tc := range tamperCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := memFS.WriteFile(path, []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadManifest(memFS, path); err == nil {
				t.Errorf("expected error for tampered manifest (%s), got nil", tc.name)
			}
		})
	}

	// Valid empty manifest generated by BuildManifest still reads cleanly.
	emptyManifest, _ := BuildManifest(nil, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: genDir}})
	if err := WriteManifest(memFS, path, emptyManifest); err != nil {
		t.Fatalf("WriteManifest empty: %v", err)
	}
	loadedEmpty, err := ReadManifest(memFS, path)
	if err != nil || loadedEmpty.Hash != emptyManifest.Hash {
		t.Fatalf("ReadManifest empty = %+v, %v", loadedEmpty, err)
	}

	// Unsafe permissions and symlink checks on MemFS & OSFS.
	if err := memFS.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(memFS, path); err == nil || !strings.Contains(err.Error(), "permissions") {
		t.Errorf("expected unsafe permission rejection for file, got %v", err)
	}
	_ = memFS.Remove(path)
	if err := memFS.Symlink("/other/target", path); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(memFS, path); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("expected symlink rejection on ReadManifest, got %v", err)
	}
	if err := WriteManifest(memFS, path, m); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("expected symlink rejection on WriteManifest, got %v", err)
	}
	_ = memFS.Remove(path)

	if err := WriteManifest(memFS, path, emptyManifest); err != nil {
		t.Fatal(err)
	}
	if err := RemoveManifest(memFS, path); err != nil {
		t.Fatalf("RemoveManifest: %v", err)
	}
	if exists, _ := memFS.Exists(path); exists {
		t.Error("expected manifest to be removed")
	}
	if err := RemoveManifest(memFS, path); err != nil {
		t.Fatalf("RemoveManifest idempotent: %v", err)
	}

	if got := CachePath(genDir); got != filepath.Join(genDir, "cache", "secrets.enc") {
		t.Errorf("CachePath = %q", got)
	}

	// OSFS real atomic write & symlink test.
	osFS := fs.NewOSFS()
	realDir := t.TempDir()
	victimPath := filepath.Join(realDir, "victim")
	_ = os.WriteFile(victimPath, []byte("DO_NOT_TRUNCATE"), 0644)
	realManifestPath := ManifestPath(realDir)
	_ = os.Symlink(victimPath, realManifestPath)
	realM, _ := BuildManifest(nil, &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: realDir}})
	if err := WriteManifest(osFS, realManifestPath, realM); err == nil {
		t.Fatal("expected WriteManifest to refuse symlink destination on OSFS")
	}
	victimData, _ := os.ReadFile(victimPath)
	if string(victimData) != "DO_NOT_TRUNCATE" {
		t.Fatalf("victim file was truncated through symlink: %q", string(victimData))
	}

	// Nil / missing input checks.
	var nilManifest *Manifest
	if nilManifest.HasSecrets() || nilManifest.HasShell("zsh") {
		t.Error("nil manifest should report false for HasSecrets and HasShell")
	}
	if _, err := BuildManifest(nil, nil); err == nil {
		t.Error("BuildManifest with nil config should fail")
	}
	if err := WriteManifest(nil, path, m); err == nil {
		t.Error("WriteManifest with nil fs should fail")
	}
	if err := WriteManifest(memFS, path, nil); err == nil {
		t.Error("WriteManifest with nil manifest should fail")
	}
	if _, err := ReadManifest(memFS, "/nonexistent/secrets-manifest.json"); err == nil {
		t.Error("ReadManifest missing file should fail")
	}
	if _, err := ReadManifest(nil, path); err == nil {
		t.Error("ReadManifest nil fs should fail")
	}
	if err := RemoveManifest(nil, path); err != nil {
		t.Errorf("RemoveManifest(nil) = %v, want nil", err)
	}
	symRemove := ManifestPath(filepath.Join(realDir, "symremove"))
	_ = osFS.MkdirAll(filepath.Dir(symRemove), 0755)
	_ = os.Symlink(victimPath, symRemove)
	if err := RemoveManifest(osFS, symRemove); err == nil {
		t.Error("expected RemoveManifest to refuse removing a symlink")
	}
}

func mustRead(t *testing.T, fsys fs.FS, path string) []byte {
	t.Helper()
	b, err := fsys.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
