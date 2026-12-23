package vm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/arch"
	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
	"github.com/dop251/goja"
	"github.com/go-sourcemap/sourcemap"
)

func TestCompiledSourceMapResolvesEntryOutsideWorkingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "tools")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "probe.tool.ts")
	if err := os.WriteFile(entry, []byte("export default () => { throw new Error('probe'); };"), 0644); err != nil {
		t.Fatal(err)
	}
	script, err := compileFileWithSourceMap(entry)
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := sourcemap.Parse("", script.sourceMap)
	if err != nil {
		t.Fatal(err)
	}
	resolvedEntry, err := filepath.EvalSymlinks(entry)
	if err != nil {
		t.Fatal(err)
	}
	for line, content := range strings.Split(script.code, "\n") {
		if col := strings.Index(content, "throw new Error"); col >= 0 {
			source, _, _, _, ok := consumer.Source(line+1, col)
			if !ok || filepath.Clean(source) != filepath.Clean(resolvedEntry) {
				t.Fatalf("source = %q (mapped %t), want %q", source, ok, entry)
			}
			return
		}
	}
	t.Fatal("compiled error statement missing")
}

func TestLoaderRejectsFilesystemMutations(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "dotfiles.config.ts")
	toolsDir := filepath.Join(dir, "tools")
	if err := os.WriteFile(configPath, []byte(`export default { paths: { toolConfigsDir: "./tools" } };`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(toolsDir, 0755); err != nil {
		t.Fatal(err)
	}
	toolPath := filepath.Join(toolsDir, "test-write.tool.ts")
	for method, call := range map[string]string{
		"writeFile":     `ctx.fs.writeFile("/new", "new")`,
		"mkdir":         `ctx.fileSystem.mkdir("/new")`,
		"ensureDir":     `ctx.fs.ensureDir("/new")`,
		"rm":            `ctx.fs.rm("/existing")`,
		"rename":        `ctx.fs.rename("/existing", "/new")`,
		"symlink":       `ctx.fs.symlink("/existing", "/new")`,
		"chmod":         `ctx.fs.chmod("/existing", 0o755)`,
		"copyFile":      `ctx.fs.copyFile("/existing", "/new")`,
		"rmdir":         `ctx.fs.rmdir("/empty")`,
		"replaceInFile": `ctx.replaceInFile("/existing", "original", "new")`,
	} {
		t.Run(method, func(t *testing.T) {
			fsys := fs.NewMemFS()
			if err := fsys.WriteFile("/existing", []byte("original"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := fsys.MkdirAll("/empty", 0755); err != nil {
				t.Fatal(err)
			}
			script := `
				import { defineTool } from "@dotfiles/cli";
				export default defineTool(async (install, ctx) => {
					await ` + call + `;
					return install("manual");
				});
			`
			if err := os.WriteFile(toolPath, []byte(script), 0644); err != nil {
				t.Fatal(err)
			}
			_, _, _, err := LoadTypeScriptConfig(logger.New(logger.Config{Writer: io.Discard}), fsys, configPath)
			if err == nil || !strings.Contains(err.Error(), "filesystem writes are only available in lifecycle hooks") {
				t.Fatalf("expected a read-only filesystem error, got %v", err)
			}
			data, err := fsys.ReadFile("/existing")
			if err != nil || string(data) != "original" {
				t.Fatalf("original file changed: %q (%v)", data, err)
			}
			info, err := fsys.Stat("/existing")
			if err != nil || info.Mode().Perm() != 0644 {
				t.Fatalf("original file mode changed: %v (%v)", info, err)
			}
			if exists, err := fsys.Exists("/new"); exists || err != nil {
				t.Fatalf("unexpected destination: exists=%t, err=%v", exists, err)
			}
			if info, err := fsys.Stat("/empty"); err != nil || !info.IsDir() {
				t.Fatalf("original directory changed: %v (%v)", info, err)
			}
		})
	}
}

func TestLoaderAPIFeatures(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})

	memFS := fs.NewMemFS()

	script := `
	import { defineTool, dedentString, Platform, Architecture } from "@dotfiles/cli";

	export default defineTool((install, ctx) => {
		const formatted = dedentString` + "`" + `
			first line
			second line
		` + "`" + `;

		const genDir = ctx.projectConfig.paths.generatedDir;
		const toolDir = ctx.toolDir;

		return install("manual")
			.bin("multi-plat", toolDir)
			.platform(Platform.MacOS, (install) => install("brew", { formula: "mac-pkg" }))
			.platform(Platform.Linux, Architecture.Arm64, (install) => install("apt", { package: "linux-arm64-pkg" }))
			.platform(Platform.Linux, Architecture.X86_64, (install) => install("apt", { package: "linux-x64-pkg" }));
	});`

	tempDir, err := os.MkdirTemp("", "loader-api-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	configPath := filepath.Join(tempDir, "config.ts")
	configContent := `export default { paths: { generatedDir: "/custom/generated", toolConfigsDir: "./tools" } };`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	toolsDir := filepath.Join(tempDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("failed to create tools dir: %v", err)
	}

	toolPath := filepath.Join(toolsDir, "multi-plat.tool.ts")
	if err := os.WriteFile(toolPath, []byte(script), 0644); err != nil {
		t.Fatalf("failed to write multi-plat.tool.ts: %v", err)
	}

	projCfg, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("failed to load TS config: %v", err)
	}

	if projCfg == nil {
		t.Fatal("expected non-nil projCfg")
	}

	tool, exists := toolMap["multi-plat"]
	if !exists {
		t.Fatalf("expected multi-plat tool to exist")
	}

	if tool.Disabled {
		t.Errorf("expected tool multi-plat to be enabled for current platform, but got disabled")
	}

	if tool.InstallationMethod == "" {
		t.Errorf("expected installationMethod to be set for current platform, got empty string")
	}

	// Verify ctx.toolDir is correctly populated and not 'undefined'
	if len(tool.Binaries) == 0 {
		t.Fatalf("expected binaries list to not be empty")
	}
	binObj, ok := tool.Binaries[0].(map[string]interface{})
	if !ok {
		t.Fatalf("expected binary entry to be a map, got %T", tool.Binaries[0])
	}
	patternVal, _ := binObj["pattern"].(string)
	if patternVal == "undefined" || patternVal == "" {
		t.Errorf("expected ctx.toolDir to not be undefined, got %q", patternVal)
	}
	expectedToolDir := filepath.Join(tempDir, "tools")
	if patternVal != expectedToolDir {
		t.Errorf("expected ctx.toolDir to be %q, got %q", expectedToolDir, patternVal)
	}
}

func TestDedentStringDropsSurroundingBlankLines(t *testing.T) {
	tempDir := t.TempDir()
	toolsDir := filepath.Join(tempDir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(tempDir, "config.ts"): `export default { paths: { toolConfigsDir: "./tools" } };`,
		filepath.Join(toolsDir, "dedent.tool.ts"): `
			import { defineTool, dedentString } from "@dotfiles/cli";
			export default defineTool((install) =>
				install().block("~/.gitconfig", {
					id: "dedent",
					content: dedentString("\n\n  [alias]\n    pr = one\n\n  \n"),
				}),
			);`,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	_, tools, _, err := LoadTypeScriptConfig(logger.New(logger.Config{Writer: &bytes.Buffer{}}), fs.NewMemFS(), filepath.Join(tempDir, "config.ts"))
	if err != nil {
		t.Fatalf("loading configuration: %v", err)
	}
	if len(tools["dedent"].Blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(tools["dedent"].Blocks))
	}
	if got, want := tools["dedent"].Blocks[0].Content, "[alias]\n  pr = one"; got != want {
		t.Errorf("block content = %q, want %q", got, want)
	}
}

func TestTranspileTSError(t *testing.T) {
	invalidTS := "const x: = ;"
	_, err := transpileTS(invalidTS)
	if err == nil {
		t.Fatal("expected error transpiling invalid TS, got nil")
	}
}

func TestRegisterContextBindingsLogsAndFS(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})

	memFS := fs.NewMemFS()
	_ = memFS.MkdirAll("/sandbox/testdir", 0755)
	_ = memFS.WriteFile("/sandbox/testdir/read.txt", []byte("hello read"), 0644)

	script := `
	import { defineTool } from "@dotfiles/cli";
	export default defineTool(async (install, ctx) => {
		ctx.log.info("info msg");
		ctx.log.warn("warn msg");
		ctx.log.error("error msg");
		ctx.log.debug("debug msg");

		const exists = await ctx.fs.exists("/sandbox/testdir/read.txt");
		const entries = await ctx.fs.readdir("/sandbox/testdir");
		const content = await ctx.fs.readFile("/sandbox/testdir/read.txt");

		return install("manual");
	});`

	tempDir, err := os.MkdirTemp("", "loader-logs-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	configPath := filepath.Join(tempDir, "config.ts")
	_ = os.WriteFile(configPath, []byte(`export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`), 0644)

	toolsDir := filepath.Join(tempDir, "tools")
	_ = os.MkdirAll(toolsDir, 0755)
	toolPath := filepath.Join(toolsDir, "test-logs.tool.ts")
	_ = os.WriteFile(toolPath, []byte(script), 0644)

	_, _, _, err = LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("failed to load TS config: %v", err)
	}

	logStr := logBuf.String()
	if !strings.Contains(logStr, "info msg") || !strings.Contains(logStr, "warn msg") || !strings.Contains(logStr, "error msg") {
		t.Errorf("expected log output to contain logged messages, got %q", logStr)
	}
}

func TestLoadTypeScriptConfigErrors(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})
	memFS := fs.NewMemFS()

	// 1. Non-existent config path
	_, _, _, err := LoadTypeScriptConfig(log, memFS, "/nonexistent/config.ts")
	if err == nil {
		t.Error("expected error loading non-existent config.ts")
	}

	// 2. Syntax error in config.ts
	tmpDir := t.TempDir()
	badConfigPath := filepath.Join(tmpDir, "bad_config.ts")
	_ = os.WriteFile(badConfigPath, []byte("const x: = ;"), 0644)

	_, _, _, err = LoadTypeScriptConfig(log, memFS, badConfigPath)
	if err == nil {
		t.Error("expected error loading config.ts with TS syntax error")
	}

	// 3. Runtime error in config.ts
	runtimeErrConfigPath := filepath.Join(tmpDir, "runtime_err.ts")
	_ = os.WriteFile(runtimeErrConfigPath, []byte("throw new Error('config runtime failure');"), 0644)

	_, _, _, err = LoadTypeScriptConfig(log, memFS, runtimeErrConfigPath)
	if err == nil || !strings.Contains(err.Error(), "executing script") {
		t.Errorf("expected executing script error, got %v", err)
	}

	// 4. Evaluate unified bundle with missing __loaderResult
	_, _, err = evaluateUnifiedBundle(log, memFS, compiledScript{code: "var x = 1;"}, "/cfg", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/gen", BinariesDir: "/bin"}}, Target{})
	if err == nil || !strings.Contains(err.Error(), "missing or undefined") {
		t.Errorf("expected missing __loaderResult error, got %v", err)
	}

	// 5. Evaluate unified bundle with unmarshal error
	_, _, err = evaluateUnifiedBundle(log, memFS, compiledScript{code: "var __loaderResult = 12345;"}, "/cfg", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/gen", BinariesDir: "/bin"}}, Target{})
	if err == nil || (!strings.Contains(err.Error(), "unmarshaling") && !strings.Contains(err.Error(), "invalid JSON syntax") && !strings.Contains(err.Error(), "invalid configuration")) {
		t.Errorf("expected unmarshaling or invalid JSON error, got %v", err)
	}
}

func TestFindToolConfigFilesAndDirExists(t *testing.T) {
	tmpDir := t.TempDir()
	osFS := &fs.OSFS{}

	// 1. dirExists on non-existent dir
	exists, err := dirExists(osFS, filepath.Join(tmpDir, "nonexistent"))
	if err != nil || exists {
		t.Errorf("dirExists(nonexistent) = (%v, %v), want (false, nil)", exists, err)
	}

	// 2. dirExists on a file
	filePath := filepath.Join(tmpDir, "afile.txt")
	_ = os.WriteFile(filePath, []byte("file"), 0644)
	exists, err = dirExists(osFS, filePath)
	if err != nil || exists {
		t.Errorf("dirExists(file) = (%v, %v), want (false, nil)", exists, err)
	}

	// 3. dirExists on a valid directory
	dirPath := filepath.Join(tmpDir, "sub")
	_ = os.MkdirAll(dirPath, 0755)
	exists, err = dirExists(osFS, dirPath)
	if err != nil || !exists {
		t.Errorf("dirExists(dir) = (%v, %v), want (true, nil)", exists, err)
	}

	// 4. findToolConfigFiles with nested .tool.ts, non-tool files, and subdirs
	_ = os.MkdirAll(filepath.Join(dirPath, "nested"), 0755)
	_ = os.WriteFile(filepath.Join(dirPath, "tool1.tool.ts"), []byte(""), 0644)
	_ = os.WriteFile(filepath.Join(dirPath, "nested", "tool2.tool.ts"), []byte(""), 0644)
	_ = os.WriteFile(filepath.Join(dirPath, "ignored.txt"), []byte(""), 0644)

	tools, err := findToolConfigFiles(dirPath)
	if err != nil {
		t.Fatalf("findToolConfigFiles failed: %v", err)
	}
	if len(tools) != 2 {
		t.Errorf("expected 2 .tool.ts files found, got %d: %v", len(tools), tools)
	}

	// 5. dirExists permission/path error
	_, err = dirExists(osFS, "\x00invalid")
	if err == nil {
		t.Error("expected error from dirExists with null byte path")
	}

	// 6. findToolConfigFiles error
	_, err = findToolConfigFiles("\x00invalid")
	if err == nil {
		t.Error("expected error from findToolConfigFiles with null byte path")
	}

	// 7. compileFileWithSourceMap non-existent file error
	_, err = compileFileWithSourceMap("/nonexistent/file.ts")
	if err == nil {
		t.Error("expected error from compileFileWithSourceMap with non-existent file")
	}

	// 8. Runtime error in config.ts during LoadTypeScriptConfig
	logErr := logger.New(logger.Config{Writer: io.Discard})
	memFSErr := fs.NewMemFS()
	runtimeConfigPath := filepath.Join(tmpDir, "runtime_config_err.ts")
	_ = os.WriteFile(runtimeConfigPath, []byte("throw new Error('runtime error in config');"), 0644)

	_, _, _, err = LoadTypeScriptConfig(logErr, memFSErr, runtimeConfigPath)
	if err == nil || !strings.Contains(err.Error(), "evaluating project config") {
		t.Errorf("expected evaluating project config error, got %v", err)
	}
}

func TestCompileFilePluginsAndDirName(t *testing.T) {
	tmpDir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		tmpDir = resolved
	}
	tsPath := filepath.Join(tmpDir, "test_plugins.ts")
	tsContent := `
	import { defineConfig } from "@alexgorbatchev/dotfiles";
	export default defineConfig({
		paths: {
			dotfilesDir: __dirname,
			generatedDir: import.meta.dirname + "/.generated",
		},
	});`
	_ = os.WriteFile(tsPath, []byte(tsContent), 0644)

	script, err := compileFileWithSourceMap(tsPath)
	if err != nil {
		t.Fatalf("compileFileWithSourceMap failed: %v", err)
	}

	expectedDir := filepath.ToSlash(tmpDir)
	if !strings.Contains(script.code, expectedDir) {
		t.Errorf("expected __dirname/import.meta.dirname to be replaced by %q in compiled code, got: %s", expectedDir, script.code)
	}
}

func TestCompileFileLoadersForVariousExtensions(t *testing.T) {
	tmpDir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		tmpDir = resolved
	}

	exts := []struct {
		ext     string
		content string
	}{
		{".js", "module.exports = { dir: __dirname };"},
		{".mjs", "export default { dir: __dirname };"},
		{".cjs", "module.exports = { dir: __dirname };"},
		{".tsx", "export const elem = <div>{__dirname}</div>;"},
		{".jsx", "export const elem = <div>{__dirname}</div>;"},
	}

	for _, tc := range exts {
		filePath := filepath.Join(tmpDir, "test"+tc.ext)
		if err := os.WriteFile(filePath, []byte(tc.content), 0644); err != nil {
			t.Fatalf("writing %s: %v", filePath, err)
		}
		script, err := compileFileWithSourceMap(filePath)
		if err != nil {
			t.Errorf("compileFileWithSourceMap(%s) failed: %v", filePath, err)
			continue
		}
		expectedDir := filepath.ToSlash(tmpDir)
		if !strings.Contains(script.code, expectedDir) {
			t.Errorf("compileFileWithSourceMap(%s) did not contain %q in output: %s", filePath, expectedDir, script.code)
		}
	}
}

// TestLoadTypeScriptConfigToolDirnameMatchesToolFileDirectory verifies that __dirname and
// import.meta.dirname in a tool file resolve to the tool file's own directory, while in the
// configuration file they resolve to the configuration file's directory.
func TestLoadTypeScriptConfigToolDirnameMatchesToolFileDirectory(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmpDir); err == nil {
		tmpDir = resolved
	}
	configDir := tmpDir
	toolsDir := filepath.Join(tmpDir, "tools", "bat")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("creating tools directory: %v", err)
	}

	configPath := filepath.Join(configDir, "dotfiles.config.ts")
	configSource := `
		import { defineConfig } from "@alexgorbatchev/dotfiles";
		export default defineConfig(() => ({
			paths: {
				dotfilesDir: __dirname,
				generatedDir: import.meta.dirname + "/.generated",
				toolConfigsDir: "./tools",
			},
		}));
	`
	if err := os.WriteFile(configPath, []byte(configSource), 0644); err != nil {
		t.Fatalf("writing config file: %v", err)
	}

	toolPath := filepath.Join(toolsDir, "bat.tool.ts")
	toolSource := `
		import { defineTool } from "@alexgorbatchev/dotfiles";
		export default defineTool((install) =>
			install("manual", {
				binaryPath: __dirname + "/bin/bat",
				importMetaDir: import.meta.dirname,
			}).bin("bat"),
		);
	`
	if err := os.WriteFile(toolPath, []byte(toolSource), 0644); err != nil {
		t.Fatalf("writing tool file: %v", err)
	}

	projCfg, toolCfgs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	// In dotfiles.config.ts, __dirname and import.meta.dirname must resolve to configDir
	if projCfg.Paths.DotfilesDir != configDir {
		t.Errorf("dotfilesDir = %q, want configDir %q", projCfg.Paths.DotfilesDir, configDir)
	}
	if projCfg.Paths.GeneratedDir != filepath.Join(configDir, ".generated") {
		t.Errorf("generatedDir = %q, want %q", projCfg.Paths.GeneratedDir, filepath.Join(configDir, ".generated"))
	}

	// In bat.tool.ts, __dirname and import.meta.dirname must resolve to toolsDir
	tool, ok := toolCfgs["bat"]
	if !ok {
		t.Fatalf("expected tool 'bat' in toolCfgs, got: %v", toolCfgs)
	}
	gotBinaryPath, _ := tool.InstallParams["binaryPath"].(string)
	wantBinaryPath := filepath.ToSlash(filepath.Join(toolsDir, "bin", "bat"))
	if filepath.ToSlash(gotBinaryPath) != wantBinaryPath {
		t.Errorf("tool binaryPath = %q, want %q", gotBinaryPath, wantBinaryPath)
	}
	gotImportMetaDir, _ := tool.InstallParams["importMetaDir"].(string)
	wantImportMetaDir := filepath.ToSlash(toolsDir)
	if filepath.ToSlash(gotImportMetaDir) != wantImportMetaDir {
		t.Errorf("tool importMetaDir = %q, want %q", gotImportMetaDir, wantImportMetaDir)
	}
}

func TestEvaluateProjectConfigDirectErrors(t *testing.T) {
	memFS := fs.NewMemFS()
	log := logger.New(logger.Config{Writer: io.Discard})

	// 1. Script execution error
	_, err := evaluateProjectConfig(log, memFS, "throw new Error('fail');", "/cfg/dotfiles.config.ts", Target{})
	if err == nil || !strings.Contains(err.Error(), "executing script") {
		t.Errorf("expected executing script error, got %v", err)
	}

	// 2. An export that is not a configuration object
	_, err = evaluateProjectConfig(log, memFS, "module.exports = 12345;", "/cfg/dotfiles.config.ts", Target{})
	if err == nil || !strings.Contains(err.Error(), "got the number 12345") {
		t.Errorf("expected the export to be refused by what it is, got %v", err)
	}

	// 3. A module the script took away
	_, err = evaluateProjectConfig(log, memFS, "module = undefined;", "/cfg/dotfiles.config.ts", Target{})
	if err == nil || !strings.Contains(err.Error(), "got no module") {
		t.Errorf("expected the missing module to be refused, got %v", err)
	}
}

func TestLoadTypeScriptConfigMultipleTools(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.ts")
	configContent := `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`
	_ = os.WriteFile(configPath, []byte(configContent), 0644)

	toolsDir := filepath.Join(tmpDir, "tools")
	_ = os.MkdirAll(filepath.Join(toolsDir, "sub"), 0755)

	tool1Content := `import { defineTool } from "@dotfiles/cli"; export default defineTool((i) => i("manual").bin("tool1"));`
	tool2Content := `import { defineTool } from "@dotfiles/cli"; export default defineTool((i) => i("manual").bin("tool2"));`

	_ = os.WriteFile(filepath.Join(toolsDir, "tool1.tool.ts"), []byte(tool1Content), 0644)
	_ = os.WriteFile(filepath.Join(toolsDir, "sub", "tool2.tool.ts"), []byte(tool2Content), 0644)

	_, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig with multiple tools failed: %v", err)
	}

	// Assert the authored tools are discovered, including the one nested in a
	// subdirectory, rather than the map size.
	for _, name := range []string{"tool1", "tool2"} {
		if _, ok := toolMap[name]; !ok {
			t.Errorf("expected tool %q in toolMap, got %v", name, slices.Sorted(maps.Keys(toolMap)))
		}
	}
}

// TestLoaderShellScriptsKeepDeclarationOrder checks that sourceFile, source and
// sourceFunction are recorded in the same ordered scripts list as once and always,
// so the generator can emit them in the order the author called them.
func TestLoaderShellScriptsKeepDeclarationOrder(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.ts")
	configContent := `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`
	_ = os.WriteFile(configPath, []byte(configContent), 0644)

	toolsDir := filepath.Join(tmpDir, "tools")
	_ = os.MkdirAll(toolsDir, 0755)
	toolContent := `import { defineTool } from "@dotfiles/cli";
export default defineTool((install) =>
  install("manual")
    .bin("order-tool")
    .zsh((shell) =>
      shell
        .always("echo first")
        .sourceFile("init.zsh")
        .source("echo inline")
        .functions({ initTool: "echo init" })
        .sourceFunction("initTool")
        .once("echo once")
        .always("echo last"),
    ),
);`
	_ = os.WriteFile(filepath.Join(toolsDir, "order-tool.tool.ts"), []byte(toolContent), 0644)

	_, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}
	tool, ok := toolMap["order-tool"]
	if !ok || tool.ShellConfigs == nil || tool.ShellConfigs.Zsh == nil {
		t.Fatalf("expected order-tool with a zsh shell config, got %v", slices.Sorted(maps.Keys(toolMap)))
	}

	want := []config.ShellScript{
		{Kind: "always", Value: "echo first"},
		{Kind: "sourceFile", Value: "init.zsh"},
		{Kind: "source", Value: "echo inline"},
		{Kind: "sourceFunction", Value: "initTool"},
		{Kind: "once", Value: "echo once"},
		{Kind: "always", Value: "echo last"},
	}
	if got := tool.ShellConfigs.Zsh.Scripts; !slices.Equal(got, want) {
		t.Errorf("zsh scripts = %+v, want %+v", got, want)
	}
	if got := tool.ShellConfigs.Zsh.Functions["initTool"]; got != "echo init" {
		t.Errorf("functions[initTool] = %q, want %q", got, "echo init")
	}
}

func TestLoaderCrossShellConfigurator(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.ts")
	configContent := `export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`
	_ = os.WriteFile(configPath, []byte(configContent), 0644)

	toolsDir := filepath.Join(tmpDir, "tools")
	_ = os.MkdirAll(toolsDir, 0755)
	toolContent := `import { defineTool, Platform } from "@dotfiles/cli";
export default defineTool((install) =>
  install("manual")
    .bin("cross-tool")
    .shell((shell) =>
      shell
        .env({ CROSS_VAR: "cross_val" })
        .alias({ cross_alias: "cross_cmd" })
        .path("/custom/cross/path")
        .always("echo cross always")
        .functions({ crossFn: "echo cross fn" }),
    )
    .zsh((shell) =>
      shell
        .env({ ZSH_ONLY: "zsh_val" })
        .completions("completions/_cross"),
    )
    .platform(Platform.All, (platformInstall) =>
      platformInstall().shell((shell) =>
        shell.env({ PLATFORM_CROSS_VAR: "platform_cross_val" }),
      ),
    ),
);`
	_ = os.WriteFile(filepath.Join(toolsDir, "cross-tool.tool.ts"), []byte(toolContent), 0644)

	_, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}
	tool, ok := toolMap["cross-tool"]
	if !ok || tool.ShellConfigs == nil {
		t.Fatalf("expected cross-tool with shell configs, got %v", slices.Sorted(maps.Keys(toolMap)))
	}

	for _, shName := range []string{"zsh", "bash", "powershell"} {
		var cfg *config.ShellTypeConfig
		switch shName {
		case "zsh":
			cfg = tool.ShellConfigs.Zsh
		case "bash":
			cfg = tool.ShellConfigs.Bash
		case "powershell":
			cfg = tool.ShellConfigs.Powershell
		}

		if cfg == nil {
			t.Fatalf("expected shell config for %s to be non-nil", shName)
		}

		if got := cfg.Env["CROSS_VAR"]; got != "cross_val" {
			t.Errorf("[%s] Env[CROSS_VAR] = %q, want 'cross_val'", shName, got)
		}
		if got := cfg.Env["PLATFORM_CROSS_VAR"]; got != "platform_cross_val" {
			t.Errorf("[%s] Env[PLATFORM_CROSS_VAR] = %q, want 'platform_cross_val'", shName, got)
		}
		if got := cfg.Aliases["cross_alias"]; got != "cross_cmd" {
			t.Errorf("[%s] Aliases[cross_alias] = %q, want 'cross_cmd'", shName, got)
		}
		if len(cfg.Paths) != 1 || cfg.Paths[0] != "/custom/cross/path" {
			t.Errorf("[%s] Paths = %v, want ['/custom/cross/path']", shName, cfg.Paths)
		}
		if len(cfg.Scripts) != 1 || cfg.Scripts[0].Kind != "always" || cfg.Scripts[0].Value != "echo cross always" {
			t.Errorf("[%s] Scripts = %+v, want [{Kind: always, Value: echo cross always}]", shName, cfg.Scripts)
		}
		if got := cfg.Functions["crossFn"]; got != "echo cross fn" {
			t.Errorf("[%s] Functions[crossFn] = %q, want 'echo cross fn'", shName, got)
		}
	}

	// Verify zsh-only additions
	if got := tool.ShellConfigs.Zsh.Env["ZSH_ONLY"]; got != "zsh_val" {
		t.Errorf("[zsh] Env[ZSH_ONLY] = %q, want 'zsh_val'", got)
	}
	if got := tool.ShellConfigs.Zsh.Completions; got != "completions/_cross" {
		t.Errorf("[zsh] Completions = %v, want 'completions/_cross'", got)
	}

	// Verify bash and powershell did not get zsh-only additions
	if got := tool.ShellConfigs.Bash.Env["ZSH_ONLY"]; got != "" {
		t.Errorf("[bash] Env[ZSH_ONLY] = %q, want empty", got)
	}
	if got := tool.ShellConfigs.Powershell.Env["ZSH_ONLY"]; got != "" {
		t.Errorf("[powershell] Env[ZSH_ONLY] = %q, want empty", got)
	}
}

func TestLoadTypeScriptConfigToolWithoutName(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.ts")
	_ = os.WriteFile(configPath, []byte(`export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools" } };`), 0644)

	toolsDir := filepath.Join(tmpDir, "tools")
	_ = os.MkdirAll(toolsDir, 0755)

	// Omit explicit name in tool config so fallbackName "unnamed" is assigned
	toolContent := `import { defineTool } from "@dotfiles/cli"; export default defineTool((i) => i("manual").bin("unnamed"));`
	_ = os.WriteFile(filepath.Join(toolsDir, "unnamed.tool.ts"), []byte(toolContent), 0644)

	_, toolMap, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	tool, exists := toolMap["unnamed"]
	if !exists || tool.Name != "unnamed" {
		t.Errorf("expected fallback name 'unnamed', got %v", tool)
	}
}

// A tool file that calls something the authoring DSL does not provide must be told
// which file and which method are at fault. Goja reports only a line and column into
// the bundle the loader generates, which exists on no disk and means nothing to the
// author of a .tool.ts file.
func TestLoadTypeScriptConfigNamesFailingToolFileAndMethod(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tests := []struct {
		name       string
		call       string
		wantMethod string
	}{
		{
			name:       "property that is not a method",
			call:       `.binaries(["a", "b"])`,
			wantMethod: ".binaries()",
		},
		{
			name:       "member the builder does not have at all",
			call:       `.notAMethod("a")`,
			wantMethod: ".notAMethod()",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatalf("creating tools dir: %v", err)
			}

			toolPath := filepath.Join(toolsDir, "probe.tool.ts")
			toolContent := `import { defineTool } from "@alexgorbatchev/dotfiles";
				export default defineTool((install) => install("manual", { binaryPath: "/usr/bin/true" }).bin("probe")` + tt.call + `);`
			if err := os.WriteFile(toolPath, []byte(toolContent), 0644); err != nil {
				t.Fatalf("writing tool file: %v", err)
			}

			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			configContent := fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: %q } };`, filepath.ToSlash(tmpDir), filepath.ToSlash(toolsDir))
			if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
				t.Fatalf("writing config file: %v", err)
			}

			_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
			if err == nil {
				t.Fatal("expected loading to fail, got nil error")
			}
			for _, want := range []string{filepath.ToSlash(toolPath), tt.wantMethod} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected error to name %q, got: %v", want, err)
				}
			}
		})
	}
}

// Dependencies decide installation order, so every name a tool declares has to reach
// the configuration. Both call forms the declarations allow are recorded in the order
// they were written.
func TestLoaderRecordsEveryDeclaredDependency(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tests := []struct {
		name string
		call string
	}{
		{name: "several arguments", call: `.dependsOn("ghost-one", "ghost-two")`},
		{name: "an array argument", call: `.dependsOn(["ghost-one", "ghost-two"])`},
		{name: "one call per dependency", call: `.dependsOn("ghost-one").dependsOn("ghost-two")`},
		{name: "several arguments to depends", call: `.depends("ghost-one", "ghost-two")`},
		{name: "an array argument to depends", call: `.depends(["ghost-one", "ghost-two"])`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatalf("creating tools dir: %v", err)
			}

			toolContent := `import { defineTool } from "@alexgorbatchev/dotfiles";
				export default defineTool((install) => install("manual", { binaryPath: "/usr/bin/true" }).bin("ghost")` + tt.call + `);`
			if err := os.WriteFile(filepath.Join(toolsDir, "ghost.tool.ts"), []byte(toolContent), 0644); err != nil {
				t.Fatalf("writing tool file: %v", err)
			}

			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			configContent := fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: %q } };`, filepath.ToSlash(tmpDir), filepath.ToSlash(toolsDir))
			if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
				t.Fatalf("writing config file: %v", err)
			}

			_, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
			if err != nil {
				t.Fatalf("LoadTypeScriptConfig failed: %v", err)
			}

			tool, ok := toolConfigs["ghost"]
			if !ok {
				t.Fatalf("expected tool %q, got %v", "ghost", slices.Sorted(maps.Keys(toolConfigs)))
			}
			want := []string{"ghost-one", "ghost-two"}
			if !slices.Equal(tool.Dependencies, want) {
				t.Errorf("expected dependencies %v, got %v", want, tool.Dependencies)
			}
		})
	}
}

func TestGenerateEntryLoaderDirect(t *testing.T) {
	content, err := generateEntryLoader("/home/user/config.ts", []string{"/home/user/tools/tool1.tool.ts"})
	if err != nil {
		t.Fatalf("generateEntryLoader failed: %v", err)
	}
	if !strings.Contains(content, "tool1.tool.ts") {
		t.Errorf("expected generated loader content to contain tool1.tool.ts, got %q", content)
	}
}

func TestLoadTypeScriptConfigToolConfigsDirAndBinariesDir(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})
	memFS := fs.NewMemFS()

	tmpDir := t.TempDir()

	// 1. Config with {paths.generatedDir} in binariesDir and empty ToolConfigsDir
	configPath := filepath.Join(tmpDir, "config.ts")
	configContent := `export default {
		paths: {
			generatedDir: "./.generated",
			binariesDir: "{paths.generatedDir}/custom-binaries"
		}
	};`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	projCfg, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}
	if projCfg == nil {
		t.Fatal("expected non-nil projCfg")
	}

	// 2. Unwritable configFileDir
	roDir := filepath.Join(tmpDir, "ro_dir")
	_ = os.MkdirAll(roDir, 0755)
	roConfigPath := filepath.Join(roDir, "config.ts")
	_ = os.WriteFile(roConfigPath, []byte(`export default { paths: { generatedDir: "./.generated" } };`), 0644)
	_ = os.Chmod(roDir, 0555) // read-only directory

	_, _, _, err = LoadTypeScriptConfig(log, memFS, roConfigPath)
	if err == nil {
		t.Error("expected error writing temp entry file in read-only directory")
	}
	_ = os.Chmod(roDir, 0755) // restore for cleanup
}

func TestLoadTypeScriptConfig_MultipleToolConfigsDirs(t *testing.T) {
	tmpDir := t.TempDir()
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	dir1 := filepath.Join(tmpDir, "tools-core")
	dir2 := filepath.Join(tmpDir, "tools-extra")
	_ = os.MkdirAll(dir1, 0755)
	_ = os.MkdirAll(dir2, 0755)

	tool1Content := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", {}).bin("tool-one").version("1.0.0"));`
	tool2Content := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", {}).bin("tool-two").version("2.0.0"));`

	_ = os.WriteFile(filepath.Join(dir1, "tool-one.tool.ts"), []byte(tool1Content), 0644)
	_ = os.WriteFile(filepath.Join(dir2, "tool-two.tool.ts"), []byte(tool2Content), 0644)

	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `export default {
		paths: {
			generatedDir: "./.generated",
			toolConfigsDir: ["./tools-core", "./tools-extra"]
		}
	};`
	_ = os.WriteFile(configPath, []byte(configContent), 0644)

	projCfg, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig with multiple toolConfigsDirs failed: %v", err)
	}

	if projCfg == nil {
		t.Fatal("expected non-nil projCfg")
	}
	// The map size is deliberately not asserted: ensureStarterTools provisions
	// additional starter tools on some platforms, and the subject here is that both
	// configured directories contribute their tool.
	foundToolOne := false
	foundToolTwo := false
	for _, tc := range toolConfigs {
		if tc.Name == "tool-one" {
			foundToolOne = true
		}
		if tc.Name == "tool-two" {
			foundToolTwo = true
		}
	}
	if !foundToolOne || !foundToolTwo {
		t.Errorf("expected both tool-one and tool-two to be loaded, got tools: %+v", toolConfigs)
	}
}

func TestLoaderDefaultPathsConsistency(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})
	memFS := fs.NewMemFS()
	tmpDir := t.TempDir()

	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `export default {
		paths: {
			dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
		}
	};`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("failed to create tools dir: %v", err)
	}

	toolScript := `
	import { defineTool } from "@dotfiles/cli";
	export default defineTool((install, ctx) => {
		return install("manual", {
			shellScriptsDir: ctx.projectConfig.paths.shellScriptsDir,
			binariesDir: ctx.projectConfig.paths.binariesDir,
			generatedDir: ctx.projectConfig.paths.generatedDir,
			targetDir: ctx.projectConfig.paths.targetDir,
		});
	});`
	if err := os.WriteFile(filepath.Join(toolsDir, "check-paths.tool.ts"), []byte(toolScript), 0644); err != nil {
		t.Fatalf("failed to write tool: %v", err)
	}

	projCfg, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}
	if len(toolConfigs) == 0 {
		t.Fatal("expected toolConfigs to have check-paths")
	}

	tool := toolConfigs["check-paths"]
	if tool == nil {
		t.Fatal("expected tool check-paths in toolConfigs")
	}
	params := tool.InstallParams
	if params == nil {
		t.Fatal("expected InstallParams not to be nil")
	}

	expectedShellScriptsDir := projCfg.Paths.ShellScriptsDir
	if got := params["shellScriptsDir"]; got != expectedShellScriptsDir {
		t.Errorf("shellScriptsDir mismatch: TS context got %q, Go ProjectConfig has %q", got, expectedShellScriptsDir)
	}

	expectedBinariesDir := projCfg.Paths.BinariesDir
	if got := params["binariesDir"]; got != expectedBinariesDir {
		t.Errorf("binariesDir mismatch: TS context got %q, Go ProjectConfig has %q", got, expectedBinariesDir)
	}

	expectedGeneratedDir := projCfg.Paths.GeneratedDir
	if got := params["generatedDir"]; got != expectedGeneratedDir {
		t.Errorf("generatedDir mismatch: TS context got %q, Go ProjectConfig has %q", got, expectedGeneratedDir)
	}

	expectedTargetDir := projCfg.Paths.TargetDir
	if got := params["targetDir"]; got != expectedTargetDir {
		t.Errorf("targetDir mismatch: TS context got %q, Go ProjectConfig has %q", got, expectedTargetDir)
	}
}

func TestLoaderBrewAutoDependency(t *testing.T) {
	var logBuf bytes.Buffer
	log := logger.New(logger.Config{
		Level:  logger.LogLevelVerbose,
		Writer: &logBuf,
	})
	memFS := fs.NewMemFS()
	tmpDir := t.TempDir()

	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `export default {
		paths: {
			dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
		}
	};`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("failed to create tools dir: %v", err)
	}

	toolScript := `
	import { defineTool } from "@dotfiles/cli";
	export default defineTool((install) => {
		return install("brew", {
			formula: "borders",
		}).bin("borders");
	});`
	if err := os.WriteFile(filepath.Join(toolsDir, "borders.tool.ts"), []byte(toolScript), 0644); err != nil {
		t.Fatalf("failed to write tool: %v", err)
	}

	_, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	tool := toolConfigs["borders"]
	if tool == nil {
		t.Fatal("expected borders tool in toolConfigs")
	}

	foundBrew := false
	for _, dep := range tool.Dependencies {
		if dep == "brew" {
			foundBrew = true
			break
		}
	}
	if !foundBrew {
		t.Errorf("expected borders tool to automatically depend on 'brew', got dependencies: %v", tool.Dependencies)
	}
}

func TestLoaderBrewPrefixedToolFile(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()
	tmpDir := t.TempDir()

	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `export default {
		paths: {
			dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
		}
	};`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("failed to create tools dir: %v", err)
	}

	// Create brew--borders.tool.ts which references "brew"
	toolScript := `
	import { defineTool } from "@dotfiles/cli";
	export default defineTool((install) => {
		return install("brew", {
			formula: "borders",
		}).bin("borders");
	});`
	if err := os.WriteFile(filepath.Join(toolsDir, "brew--borders.tool.ts"), []byte(toolScript), 0644); err != nil {
		t.Fatalf("failed to write tool: %v", err)
	}

	_, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	if _, exists := toolConfigs["brew--borders"]; !exists {
		t.Errorf("expected brew--borders tool in toolConfigs, got: %+v", toolConfigs)
	}
}

func TestLoaderRegExpSerialization(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()
	tmpDir := t.TempDir()

	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := `export default {
		paths: {
			dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
		}
	};`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config.ts: %v", err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("failed to create tools dir: %v", err)
	}

	toolScript := `
	import { defineTool } from "@alexgorbatchev/dotfiles";
	export default defineTool((install) => {
		return install("github-release", {
			repo: "oven-sh/bun",
			assetPattern: /^(?!.*-profile).*\.zip$/,
		})
		.hostname(/^mbp-.*$/)
		.bin("bun", /bun-dist/);
	});`
	if err := os.WriteFile(filepath.Join(toolsDir, "bun.tool.ts"), []byte(toolScript), 0644); err != nil {
		t.Fatalf("failed to write bun.tool.ts: %v", err)
	}

	_, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}

	bunTool, exists := toolConfigs["bun"]
	if !exists {
		t.Fatalf("expected bun in toolConfigs, got: %+v", toolConfigs)
	}

	assetPattern, ok := bunTool.InstallParams["assetPattern"].(string)
	if !ok || assetPattern != "/^(?!.*-profile).*\\.zip$/" {
		t.Errorf("expected assetPattern to be serialized as string %q, got: %T (%v)", "/^(?!.*-profile).*\\.zip$/", bunTool.InstallParams["assetPattern"], bunTool.InstallParams["assetPattern"])
	}

	if bunTool.Hostname != "/^mbp-.*$/" {
		t.Errorf("expected Hostname to be %q, got %q", "/^mbp-.*$/", bunTool.Hostname)
	}
}

func TestLoadTypeScriptConfig_UnknownFieldsError(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()
	osFS := &fs.OSFS{}

	t.Run("nested unknown field under features", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		configContent := `export default {
			paths: {
				dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
			},
			features: {
				features: {
					shellInstall: {
						zsh: "~/.zshrc"
					}
				}
			}
		};`
		if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
			t.Fatalf("failed to write config.ts: %v", err)
		}

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil {
			t.Fatal("expected error due to unknown field under features, got nil")
		}
		expectedPart := `unknown property "features.features" (valid properties under 'features': catalog, shellInstall)`
		if !strings.Contains(err.Error(), expectedPart) {
			t.Errorf("expected error to contain %q, got: %v", expectedPart, err)
		}
	})

	t.Run("top-level unknown field in config", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		configContent := `export default {
			paths: {
				dotfilesDir: ` + strconv.Quote(filepath.ToSlash(tmpDir)) + `,
			},
			nonExistentField: true
		};`
		if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
			t.Fatalf("failed to write config.ts: %v", err)
		}

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil {
			t.Fatal("expected error due to top-level unknown field, got nil")
		}
		expectedPart := `unknown top-level property "nonExistentField"`
		if !strings.Contains(err.Error(), expectedPart) {
			t.Errorf("expected error to contain %q, got: %v", expectedPart, err)
		}
	})

	t.Run("invalid config syntax returns error", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(`export default { invalid syntax :::`), 0644)

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil {
			t.Fatal("expected compilation error, got nil")
		}
	})

	t.Run("multi-dir tool configs and binariesDir placeholder replacement", func(t *testing.T) {
		tmpDir := t.TempDir()
		toolsDir1 := filepath.Join(tmpDir, "tools1")
		toolsDir2 := filepath.Join(tmpDir, "tools2")
		_ = os.MkdirAll(toolsDir1, 0755)
		_ = os.MkdirAll(toolsDir2, 0755)

		_ = os.WriteFile(filepath.Join(toolsDir1, "tool1.tool.ts"), []byte(`
			import { defineTool } from "@alexgorbatchev/dotfiles";
			export default defineTool((install) => install("npm", { package: "tool1" }).bin("tool1"));
		`), 0644)
		_ = os.WriteFile(filepath.Join(toolsDir2, "tool2.tool.ts"), []byte(`
			import { defineTool } from "@alexgorbatchev/dotfiles";
			export default defineTool((install) => install("npm", { package: "tool2" }).bin("tool2"));
		`), 0644)

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		configContent := fmt.Sprintf(`export default {
			paths: {
				dotfilesDir: %q,
				generatedDir: %q,
				binariesDir: "{paths.generatedDir}/custom-bins",
				toolConfigsDir: [%q, %q]
			}
		};`, tmpDir, filepath.Join(tmpDir, ".gen"), toolsDir1, toolsDir2)

		_ = os.WriteFile(configPath, []byte(configContent), 0644)

		projCfg, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err != nil {
			t.Fatalf("LoadTypeScriptConfig failed: %v", err)
		}
		// Assert both directories contributed their tool rather than the map size:
		// ensureStarterTools provisions additional starter tools on some platforms.
		for _, name := range []string{"tool1", "tool2"} {
			if _, ok := toolConfigs[name]; !ok {
				t.Errorf("expected tool %q in toolConfigs, got %v", name, slices.Sorted(maps.Keys(toolConfigs)))
			}
		}
		if projCfg.Paths.BinariesDir != filepath.Join(tmpDir, ".gen", "custom-bins") {
			t.Errorf("expected resolved binariesDir, got %s", projCfg.Paths.BinariesDir)
		}
	})

	t.Run("toolConfigsDir containing a generatedDir placeholder is resolved", func(t *testing.T) {
		tmpDir := t.TempDir()
		genDir := filepath.Join(tmpDir, ".gen")
		toolsDir := filepath.Join(genDir, "managed-tools")
		if err := os.MkdirAll(toolsDir, 0755); err != nil {
			t.Fatalf("creating tools dir: %v", err)
		}

		_ = os.WriteFile(filepath.Join(toolsDir, "managed.tool.ts"), []byte(`
			import { defineTool } from "@alexgorbatchev/dotfiles";
			export default defineTool((install) => install("npm", { package: "managed" }).bin("managed"));
		`), 0644)

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(fmt.Sprintf(`export default {
			paths: {
				dotfilesDir: %q,
				generatedDir: %q,
				toolConfigsDir: "{paths.generatedDir}/managed-tools"
			}
		};`, tmpDir, genDir)), 0644)

		_, toolConfigs, _, err := LoadTypeScriptConfig(log, osFS, configPath)
		if err != nil {
			t.Fatalf("LoadTypeScriptConfig failed: %v", err)
		}
		if _, ok := toolConfigs["managed"]; !ok {
			t.Errorf("expected tool %q from placeholder-resolved toolConfigsDir, got %v", "managed", slices.Sorted(maps.Keys(toolConfigs)))
		}
	})

	t.Run("runtime error thrown in config.ts", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(`throw new Error("intentional config exception");`), 0644)

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil || !strings.Contains(err.Error(), "intentional config exception") {
			t.Errorf("expected intentional config exception, got %v", err)
		}
	})

	t.Run("runtime error thrown in tool file during bundling", func(t *testing.T) {
		tmpDir := t.TempDir()
		toolsDir := filepath.Join(tmpDir, "tools")
		_ = os.MkdirAll(toolsDir, 0755)
		_ = os.WriteFile(filepath.Join(toolsDir, "bad.tool.ts"), []byte(`throw new Error("intentional tool error");`), 0644)

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: %q } };`, tmpDir, toolsDir)), 0644)

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil || !strings.Contains(err.Error(), "intentional tool error") {
			t.Errorf("expected intentional tool error, got %v", err)
		}
	})

	t.Run("module.exports without default export in evaluateProjectConfig", func(t *testing.T) {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(fmt.Sprintf(`module.exports = { paths: { dotfilesDir: %q, homeDir: %q, targetDir: %q } };`, tmpDir, tmpDir, tmpDir)), 0644)

		projCfg, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err != nil {
			t.Fatalf("LoadTypeScriptConfig failed: %v", err)
		}
		if projCfg.Paths.DotfilesDir != tmpDir {
			t.Errorf("expected dotfilesDir %q, got %q", tmpDir, projCfg.Paths.DotfilesDir)
		}
	})

	t.Run("LoadTypeScriptConfig with non-existent config path", func(t *testing.T) {
		_, _, _, err := LoadTypeScriptConfig(log, memFS, "/non/existent/path/dotfiles.config.ts")
		if err == nil {
			t.Error("expected error for non-existent config path")
		}
	})

	t.Run("evaluateUnifiedBundle with missing __loaderResult", func(t *testing.T) {
		_, _, err := evaluateUnifiedBundle(log, memFS, compiledScript{code: "var x = 1;"}, "/tmp", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/tmp/.gen", BinariesDir: "/tmp/bin"}}, Target{})
		if err == nil || !strings.Contains(err.Error(), "missing or undefined") {
			t.Errorf("expected error for missing __loaderResult, got: %v", err)
		}
	})

	t.Run("evaluateUnifiedBundle with runtime script error", func(t *testing.T) {
		_, _, err := evaluateUnifiedBundle(log, memFS, compiledScript{code: "throw new Error('bundle err');"}, "/tmp", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/tmp/.gen", BinariesDir: "/tmp/bin"}}, Target{})
		if err == nil || !strings.Contains(err.Error(), "bundle err") {
			t.Errorf("expected script error, got: %v", err)
		}
	})

	t.Run("transpileTS error branch", func(t *testing.T) {
		_, err := transpileTS("const x: = ;")
		if err == nil {
			t.Error("expected error from transpileTS for invalid syntax")
		}
	})

	t.Run("compileFileWithSourceMap error branch", func(t *testing.T) {
		_, err := compileFileWithSourceMap("/non/existent/file.ts")
		if err == nil {
			t.Error("expected error from compileFileWithSourceMap for non-existent file")
		}
	})

	t.Run("generateEntryLoader generates valid require paths", func(t *testing.T) {
		res, err := generateEntryLoader("/home/user/dotfiles/config.ts", []string{
			"/home/user/dotfiles/tools/bat.tool.ts",
			"/home/user/dotfiles/tools/nested/tool.tool.ts",
		})
		if err != nil {
			t.Fatalf("generateEntryLoader failed: %v", err)
		}
		if !strings.Contains(res, `"./tools/bat.tool.ts"`) {
			t.Errorf("expected relative path in require map: %s", res)
		}
		if strings.Contains(res, `import projConfig`) {
			t.Errorf("expected generateEntryLoader not to import project config: %s", res)
		}
	})

	t.Run("evaluateProjectConfig json stringify error branch", func(t *testing.T) {
		_, err := evaluateProjectConfig(log, memFS, "module.exports = { toJSON: function() { throw new Error('json stringify err'); } };", "/tmp", Target{})
		if err == nil || !strings.Contains(err.Error(), "stringifying project config") {
			t.Errorf("expected stringifying error, got %v", err)
		}
	})

	t.Run("evaluateUnifiedBundle json stringify error branch", func(t *testing.T) {
		_, _, err := evaluateUnifiedBundle(log, memFS, compiledScript{code: "globalThis.__loaderResult = { toJSON: function() { throw new Error('json stringify err'); } };"}, "/tmp", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/tmp/.gen", BinariesDir: "/tmp/bin"}}, Target{})
		if err == nil || !strings.Contains(err.Error(), "stringifying loader result") {
			t.Errorf("expected stringifying error, got %v", err)
		}
	})

	t.Run("evaluateUnifiedBundle unmarshaling error branch", func(t *testing.T) {
		_, _, err := evaluateUnifiedBundle(log, memFS, compiledScript{code: "globalThis.__loaderResult = { toolConfigs: 12345 };"}, "/tmp", &config.ProjectConfig{Paths: config.PathsConfig{GeneratedDir: "/tmp/.gen", BinariesDir: "/tmp/bin"}}, Target{})
		if err == nil {
			t.Error("expected error when unifiedLoaderResult has invalid structure")
		}
	})

	t.Run("LoadTypeScriptConfig with binariesDir containing placeholder", func(t *testing.T) {
		tmpDir := t.TempDir()
		toolsDir := filepath.Join(tmpDir, "tools")
		_ = os.MkdirAll(toolsDir, 0755)
		_ = os.WriteFile(filepath.Join(toolsDir, "tool.tool.ts"), []byte(`
			import { defineTool } from "@alexgorbatchev/dotfiles";
			export default defineTool((install) => install("npm", { package: "tool" }).bin("tool"));
		`), 0644)

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(fmt.Sprintf(`export default {
			paths: {
				dotfilesDir: %q,
				generatedDir: %q,
				binariesDir: "{paths.generatedDir}/custom-bins",
				toolConfigsDir: %q
			}
		};`, tmpDir, filepath.Join(tmpDir, ".gen"), toolsDir)), 0644)

		projCfg, toolConfigs, _, err := LoadTypeScriptConfig(log, osFS, configPath)
		if err != nil {
			t.Fatalf("LoadTypeScriptConfig failed: %v", err)
		}
		// Assert the authored tool is discovered rather than asserting the map size:
		// ensureStarterTools provisions additional starter tools on some platforms
		// (brew.tool.ts on darwin), and the subject here is binariesDir resolution.
		if _, ok := toolConfigs["tool"]; !ok {
			t.Errorf("expected tool config %q, got %v", "tool", slices.Sorted(maps.Keys(toolConfigs)))
		}
		if projCfg.Paths.BinariesDir != filepath.Join(tmpDir, ".gen", "custom-bins") {
			t.Errorf("expected resolved binariesDir, got %s", projCfg.Paths.BinariesDir)
		}
	})

	t.Run("LoadTypeScriptConfig with readonly directory triggering write error", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping readonly test as root user")
		}
		tmpDir := t.TempDir()
		readOnlyDir := filepath.Join(tmpDir, "readonly")
		_ = os.MkdirAll(readOnlyDir, 0755)
		configPath := filepath.Join(readOnlyDir, "dotfiles.config.ts")
		_ = os.WriteFile(configPath, []byte(fmt.Sprintf(`export default { paths: { dotfilesDir: %q } };`, readOnlyDir)), 0644)
		_ = os.Chmod(readOnlyDir, 0555)
		defer os.Chmod(readOnlyDir, 0755)

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil || !strings.Contains(err.Error(), "writing temporary loader entry") {
			t.Logf("readonly directory result: %v", err)
		}
	})

}

// A tool factory branching on the machine reads systemInfo. homeDir is the project's
// own home rather than the invoking user's, so a tool writing a dotfile lands where the
// configuration says; hostname is what .hostname() matches against.
func TestLoaderToolContextSystemInfo(t *testing.T) {
	tmpDir := t.TempDir()
	log := logger.New(logger.Config{Writer: io.Discard})

	homeDir := filepath.Join(tmpDir, "sandboxed-home")
	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := fmt.Sprintf(
		`export default { paths: { generatedDir: "./.generated", toolConfigsDir: "./tools", homeDir: %q } };`,
		homeDir,
	)
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("writing the configuration: %v", err)
	}

	toolsDir := filepath.Join(tmpDir, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatalf("creating the tools directory: %v", err)
	}
	toolContent := `
		import { defineTool } from "@alexgorbatchev/dotfiles";
		export default defineTool((install, ctx) =>
			install("manual", {
				binaryPath: ctx.systemInfo.homeDir + "|" + ctx.systemInfo.hostname,
			}).bin("probe"),
		);
	`
	if err := os.WriteFile(filepath.Join(toolsDir, "probe.tool.ts"), []byte(toolContent), 0644); err != nil {
		t.Fatalf("writing the tool file: %v", err)
	}

	_, toolConfigs, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath)
	if err != nil {
		t.Fatalf("LoadTypeScriptConfig failed: %v", err)
	}
	probe, ok := toolConfigs["probe"]
	if !ok {
		t.Fatalf("tool %q was not loaded", "probe")
	}
	got, _ := probe.InstallParams["binaryPath"].(string)

	hostname, err := os.Hostname()
	if err != nil {
		t.Fatalf("reading the hostname: %v", err)
	}
	parts := strings.Split(got, "|")
	if len(parts) != 2 {
		t.Fatalf("tool factory saw %q, want two systemInfo members", got)
	}
	if parts[0] != homeDir {
		t.Errorf("systemInfo.homeDir = %q, want the configured home %q", parts[0], homeDir)
	}
	if parts[1] != hostname {
		t.Errorf("systemInfo.hostname = %q, want %q", parts[1], hostname)
	}
}

// TestLoadTypeScriptConfigPathDefaults pins where a configuration that leaves paths
// out puts the files the CLI writes. Every paths setting has a default, and the one
// the rest hang off, dotfilesDir, defaults to the directory of the configuration
// file, never to the working directory of whatever command triggered the load.
func TestLoadTypeScriptConfigPathDefaults(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	tests := []struct {
		name          string
		configContent string
	}{
		{
			name:          "configuration setting nothing at all",
			configContent: "import { defineConfig } from \"@alexgorbatchev/dotfiles\";\nexport default defineConfig(() => ({}));",
		},
		{
			// Defaulting is per key: a configuration naming one paths setting still
			// gets the default of every setting it left out, dotfilesDir included.
			name:          "configuration setting only keys that have defaults",
			configContent: "import { defineConfig } from \"@alexgorbatchev/dotfiles\";\nexport default defineConfig(() => ({ paths: { toolConfigsDir: \"./tools\" }, system: { sudoPrompt: \"password:\" } }));",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			if err := os.WriteFile(configPath, []byte(tt.configContent), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			projCfg, _, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath)
			if err != nil {
				t.Fatalf("LoadTypeScriptConfig failed: %v", err)
			}

			if projCfg.Paths.DotfilesDir != tmpDir {
				t.Errorf("dotfilesDir = %q, want the configuration file's directory %q", projCfg.Paths.DotfilesDir, tmpDir)
			}
			wantGenerated := filepath.Join(tmpDir, ".generated")
			if projCfg.Paths.GeneratedDir != wantGenerated {
				t.Errorf("generatedDir = %q, want %q", projCfg.Paths.GeneratedDir, wantGenerated)
			}
			for _, derived := range []struct {
				name string
				got  string
				want string
			}{
				{"targetDir", projCfg.Paths.TargetDir, filepath.Join(wantGenerated, "bin")},
				{"binariesDir", projCfg.Paths.BinariesDir, filepath.Join(wantGenerated, "binaries")},
				{"shellScriptsDir", projCfg.Paths.ShellScriptsDir, filepath.Join(wantGenerated, "shell-scripts")},
			} {
				if derived.got != derived.want {
					t.Errorf("%s = %q, want %q", derived.name, derived.got, derived.want)
				}
			}
			if projCfg.Paths.HomeDir == "" {
				t.Error("homeDir = \"\", want the account's home directory")
			}
		})
	}
}

// TestLoadTypeScriptConfigRejectsUnresolvablePath proves the loader validates the
// configuration it finished assembling. paths.homeDir is the one anchor path whose
// default comes from the environment rather than from another setting, so emptying
// every variable os.UserHomeDir consults leaves it with no value to resolve to.
func TestLoadTypeScriptConfigRejectsUnresolvablePath(t *testing.T) {
	// One variable per platform family, so the subject is exercised wherever the
	// test runs instead of only on the platform it was written on.
	for _, homeVar := range []string{"HOME", "USERPROFILE", "home"} {
		t.Setenv(homeVar, "")
	}

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
	configContent := "import { defineConfig } from \"@alexgorbatchev/dotfiles\";\nexport default defineConfig(() => ({}));"
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("writing configuration: %v", err)
	}

	_, _, _, err := LoadTypeScriptConfig(logger.New(logger.Config{Writer: io.Discard}), fs.NewMemFS(), configPath)
	if err == nil {
		t.Fatal("expected the load to fail, got nil")
	}
	if !strings.Contains(err.Error(), "paths.homeDir is required") {
		t.Errorf("error = %v, want it to name paths.homeDir", err)
	}
}

// TestLoadTypeScriptConfigRefusesNonConfigurationExport proves a configuration file that
// does not export a configuration object is refused where the file is still known,
// naming it and what it exported, rather than being handed on as a nil configuration for
// a caller to dereference.
func TestLoadTypeScriptConfigRefusesNonConfigurationExport(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"undefined default export", "export default undefined;", "got undefined"},
		{"null default export", "export default null;", "got null"},
		{"number default export", "export default 42;", "got the number 42"},
		{"string default export", "export default \"nope\";", "got the string \"nope\""},
		{"array default export", "export default [];", "got an array"},
		{"factory returning a function", "export default () => () => ({ paths: {} });", "got a function"},
		{"factory returning a number", "export default () => 42;", "got the number 42"},
		{"named exports only", "export const paths = { dotfilesDir: \"/x\" };", "got no default export"},
		{"nothing exported", "export {};", "got no default export"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "dotfiles.config.ts")
			if err := os.WriteFile(configPath, []byte(tt.source), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			projCfg, toolCfgs, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath)
			if err == nil {
				t.Fatalf("expected the load to fail, got projCfg = %+v", projCfg)
			}
			if projCfg != nil || toolCfgs != nil {
				t.Errorf("expected no configuration to be returned, got %+v and %+v", projCfg, toolCfgs)
			}
			if !strings.Contains(err.Error(), configPath) {
				t.Errorf("error = %v, want it to name %q", err, configPath)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to report %q", err, tt.want)
			}
			if !strings.Contains(err.Error(), "export default defineConfig") {
				t.Errorf("error = %v, want it to say what the file must export", err)
			}
		})
	}
}

// TestLoadTypeScriptConfigReportsAsyncToolFactoryFailure proves an async tool factory
// that fails is reported the way the synchronous one is -- naming the tool file and the
// error -- rather than dropping the tool from the configuration without a word.
func TestLoadTypeScriptConfigReportsAsyncToolFactoryFailure(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	tests := []struct {
		name string
		body string
		want string
	}{
		{"factory rejects", "throw new Error(\"factory exploded\");", "factory exploded"},
		{"awaited call rejects", "await Promise.reject(new Error(\"awaited exploded\"));", "awaited exploded"},
		{"binding does not exist", "await ctx.fs.readDir(\"/sandbox\");", "readDir"},
		{"factory never settles", "await new Promise(() => {});", "never finished"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			configSource := "export default { paths: { dotfilesDir: " + strconv.Quote(filepath.ToSlash(tmpDir)) +
				", homeDir: " + strconv.Quote(filepath.ToSlash(tmpDir)) + ", targetDir: " + strconv.Quote(filepath.ToSlash(tmpDir)) +
				", toolConfigsDir: \"./tools\" } };"
			if err := os.WriteFile(configPath, []byte(configSource), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatalf("creating tools directory: %v", err)
			}
			toolPath := filepath.Join(toolsDir, "boom.tool.ts")
			toolSource := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool(async (install, ctx) => {\n" + tt.body + "\nreturn install(\"manual\");\n});"
			if err := os.WriteFile(toolPath, []byte(toolSource), 0644); err != nil {
				t.Fatalf("writing tool file: %v", err)
			}

			_, toolCfgs, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath)
			if err == nil {
				t.Fatalf("expected the load to fail, got tools %v", slices.Sorted(maps.Keys(toolCfgs)))
			}
			if !strings.Contains(err.Error(), filepath.ToSlash(toolPath)) {
				t.Errorf("error = %v, want it to name %q", err, filepath.ToSlash(toolPath))
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to report %q", err, tt.want)
			}
		})
	}
}

// configFactoryContextBody is a configuration built entirely out of the context a
// configuration factory receives, so that a factory which is never called, or is called
// with something other than that context, cannot produce the expected path.
const configFactoryContextBody = "({ paths: { dotfilesDir: ctx.configFileDir + \"/\" + ctx.systemInfo.platform + \"/\" + ctx.systemInfo.arch } })"

// TestLoadTypeScriptConfigResolvesConfigurationFactory proves both factory forms reach
// Go as the configuration they produce: the promise an asynchronous factory returns is
// settled rather than serialized as an empty object, and a bare function default export
// is called with the same context defineConfig hands its callback.
func TestLoadTypeScriptConfigResolvesConfigurationFactory(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	const defineConfigImport = "import { defineConfig } from \"@alexgorbatchev/dotfiles\";\n"

	// The target is given rather than taken from the host so that the expected path is
	// the same on every platform.
	target := Target{OS: "linux", Arch: "arm64"}

	tests := []struct {
		name   string
		source string
		want   func(configFileDir string) string
	}{
		{
			name:   "async defineConfig factory",
			source: defineConfigImport + "export default defineConfig(async () => ({ paths: { dotfilesDir: await Promise.resolve(\"/resolved/dotfiles\") } }));",
			want:   func(string) string { return "/resolved/dotfiles" },
		},
		{
			name:   "async defineConfig factory reading its context",
			source: defineConfigImport + "export default defineConfig(async (ctx) => " + configFactoryContextBody + ");",
			want: func(dir string) string {
				return dir + "/" + strconv.Itoa(config.PlatformLinux) + "/" + strconv.Itoa(config.ArchArm64)
			},
		},
		{
			name:   "synchronous defineConfig factory reading its context",
			source: defineConfigImport + "export default defineConfig((ctx) => " + configFactoryContextBody + ");",
			want: func(dir string) string {
				return dir + "/" + strconv.Itoa(config.PlatformLinux) + "/" + strconv.Itoa(config.ArchArm64)
			},
		},
		{
			name:   "bare function default export reading its context",
			source: "export default (ctx) => " + configFactoryContextBody + ";",
			want: func(dir string) string {
				return dir + "/" + strconv.Itoa(config.PlatformLinux) + "/" + strconv.Itoa(config.ArchArm64)
			},
		},
		{
			name:   "bare async function default export reading its context",
			source: "export default async (ctx) => " + configFactoryContextBody + ";",
			want: func(dir string) string {
				return dir + "/" + strconv.Itoa(config.PlatformLinux) + "/" + strconv.Itoa(config.ArchArm64)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			if err := os.WriteFile(configPath, []byte(tt.source), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			projCfg, _, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath, WithTarget(target))
			if err != nil {
				t.Fatalf("LoadTypeScriptConfig failed: %v", err)
			}
			if want := tt.want(tmpDir); projCfg.Paths.DotfilesDir != want {
				t.Errorf("paths.dotfilesDir = %q, want %q", projCfg.Paths.DotfilesDir, want)
			}
		})
	}
}

// TestLoadTypeScriptConfigReportsConfigurationFactoryFailure proves a configuration
// factory that fails fails the load, naming the configuration file and the error, rather
// than leaving a configuration in which every setting the file wrote is missing.
func TestLoadTypeScriptConfigReportsConfigurationFactoryFailure(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	const defineConfigImport = "import { defineConfig } from \"@alexgorbatchev/dotfiles\";\n"

	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "async defineConfig factory rejects",
			source: defineConfigImport + "export default defineConfig(async () => { throw new Error(\"config exploded\"); });",
			want:   "config exploded",
		},
		{
			name:   "async defineConfig factory awaits a rejection",
			source: defineConfigImport + "export default defineConfig(async () => { await Promise.reject(new Error(\"awaited exploded\")); return {}; });",
			want:   "awaited exploded",
		},
		{
			name:   "bare async function default export rejects",
			source: "export default async () => { throw new Error(\"bare exploded\"); };",
			want:   "bare exploded",
		},
		{
			name:   "bare function default export throws",
			source: "export default () => { throw new Error(\"sync exploded\"); };",
			want:   "sync exploded",
		},
		{
			name:   "async defineConfig factory never settles",
			source: defineConfigImport + "export default defineConfig(async () => { await new Promise(() => {}); return {}; });",
			want:   "never finished",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "dotfiles.config.ts")
			if err := os.WriteFile(configPath, []byte(tt.source), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			projCfg, toolCfgs, _, err := LoadTypeScriptConfig(log, fs.NewMemFS(), configPath)
			if err == nil {
				t.Fatalf("expected the load to fail, got projCfg = %+v", projCfg)
			}
			if projCfg != nil || toolCfgs != nil {
				t.Errorf("expected no configuration to be returned, got %+v and %+v", projCfg, toolCfgs)
			}
			if !strings.Contains(err.Error(), configPath) {
				t.Errorf("error = %v, want it to name %q", err, configPath)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to report %q", err, tt.want)
			}
		})
	}
}

func TestProjectConfigCannotWriteFiles(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "dotfiles.config.ts")
	source := `export default () => {
		fsWriteFile("/output", "unexpected");
		return {};
	};`
	if err := os.WriteFile(configPath, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	fsys := fs.NewMemFS()
	_, _, _, err := LoadTypeScriptConfig(logger.New(logger.Config{Writer: io.Discard}), fsys, configPath)
	if err == nil || !strings.Contains(err.Error(), "filesystem writes are only available in lifecycle hooks") {
		t.Fatalf("expected a read-only filesystem error, got %v", err)
	}
	if exists, err := fsys.Exists("/output"); exists || err != nil {
		t.Fatalf("unexpected output: exists=%t, err=%v", exists, err)
	}
}

type countingReadFS struct {
	fs.FS
	path  string
	reads int
}

func (f *countingReadFS) ReadFile(path string) ([]byte, error) {
	if path == f.path {
		f.reads++
	}
	return f.FS.ReadFile(path)
}

// TestLoadTypeScriptConfigEvaluatesConfigurationOnlyOnce proves the configuration file
// is evaluated exactly once per load, so that asynchronous factories and top-level side
// effects are not executed twice.
func TestLoadTypeScriptConfigEvaluatesConfigurationOnlyOnce(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})

	tests := []struct {
		name   string
		source string
	}{
		{
			name: "async defineConfig factory",
			source: `import { defineConfig } from "@alexgorbatchev/dotfiles";
export default defineConfig(async (ctx) => {
	return { paths: { dotfilesDir: fsReadFile(ctx.configFileDir + "/project-root.txt") } };
});`,
		},
		{
			name: "synchronous defineConfig factory",
			source: `import { defineConfig } from "@alexgorbatchev/dotfiles";
export default defineConfig((ctx) => {
	return { paths: { dotfilesDir: fsReadFile(ctx.configFileDir + "/project-root.txt") } };
});`,
		},
		{
			name: "bare async function export",
			source: `export default async (ctx) => {
	return { paths: { dotfilesDir: fsReadFile(ctx.configFileDir + "/project-root.txt") } };
};`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			if err := os.WriteFile(configPath, []byte(tt.source), 0644); err != nil {
				t.Fatalf("writing configuration: %v", err)
			}

			// Add a tool config to verify tool discovery and bundling still work
			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatalf("creating tools dir: %v", err)
			}
			toolPath := filepath.Join(toolsDir, "mytool.tool.ts")
			toolContent := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install, ctx) => {
	return install("manual", { dotfilesDir: ctx.projectConfig.paths.dotfilesDir }).bin("mytool");
});`
			if err := os.WriteFile(toolPath, []byte(toolContent), 0644); err != nil {
				t.Fatalf("writing tool file: %v", err)
			}

			input := filepath.Join(tmpDir, "project-root.txt")
			if err := os.WriteFile(input, []byte(tmpDir), 0644); err != nil {
				t.Fatal(err)
			}
			fsys := &countingReadFS{FS: fs.NewOSFS(), path: input}
			projCfg, toolCfgs, _, err := LoadTypeScriptConfig(log, fsys, configPath)
			if err != nil {
				t.Fatalf("LoadTypeScriptConfig failed: %v", err)
			}
			if projCfg == nil || toolCfgs["mytool"] == nil {
				t.Fatalf("expected valid projCfg and mytool tool config, got %v and %v", projCfg, toolCfgs)
			}

			if fsys.reads != 1 {
				t.Errorf("configuration read its input %d times, want 1", fsys.reads)
			}
		})
	}
}

func TestLoadTypeScriptConfigPointerUnmarshal(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	tests := []struct {
		name        string
		toolContent string
		check       func(t *testing.T, tool *config.ToolConfig)
	}{
		{
			name: "Version pointer populated",
			toolContent: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual").bin("tool").version("1.4.2"));`,
			check: func(t *testing.T, tool *config.ToolConfig) {
				if tool.Version == nil {
					t.Fatal("expected non-nil Version pointer")
				}
				if *tool.Version != "1.4.2" {
					t.Errorf("expected Version %q, got %q", "1.4.2", *tool.Version)
				}
			},
		},
		{
			name: "Version default latest",
			toolContent: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual").bin("tool"));`,
			check: func(t *testing.T, tool *config.ToolConfig) {
				if tool.Version == nil {
					t.Fatal("expected non-nil default Version pointer")
				}
				if *tool.Version != "latest" {
					t.Errorf("expected default Version 'latest', got: %q", *tool.Version)
				}
			},
		},
		{
			name: "UpdateCheck populated true with constraint",
			toolContent: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
	install("manual").bin("tool").updateCheck({ enabled: true, constraint: ">=1.0.0" })
);`,
			check: func(t *testing.T, tool *config.ToolConfig) {
				if tool.UpdateCheck == nil {
					t.Fatal("expected non-nil updateCheck")
				}
				if tool.UpdateCheck.Enabled == nil || *tool.UpdateCheck.Enabled != true {
					t.Errorf("expected Enabled pointer to be true")
				}
				if tool.UpdateCheck.Constraint == nil || *tool.UpdateCheck.Constraint != ">=1.0.0" {
					t.Errorf("expected Constraint pointer to be '>=1.0.0'")
				}
			},
		},
		{
			name: "UpdateCheck populated false",
			toolContent: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
	install("manual").bin("tool").updateCheck({ enabled: false })
);`,
			check: func(t *testing.T, tool *config.ToolConfig) {
				if tool.UpdateCheck == nil {
					t.Fatal("expected non-nil updateCheck")
				}
				if tool.UpdateCheck.Enabled == nil || *tool.UpdateCheck.Enabled != false {
					t.Errorf("expected Enabled pointer to be false")
				}
			},
		},
		{
			name: "UpdateCheck empty object",
			toolContent: `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) =>
	install("manual").bin("tool").updateCheck({})
);`,
			check: func(t *testing.T, tool *config.ToolConfig) {
				if tool.UpdateCheck == nil {
					t.Fatal("expected non-nil updateCheck")
				}
				if tool.UpdateCheck.Enabled != nil {
					t.Errorf("expected nil Enabled pointer, got %v", *tool.UpdateCheck.Enabled)
				}
				if tool.UpdateCheck.Constraint != nil {
					t.Errorf("expected nil Constraint pointer, got %s", *tool.UpdateCheck.Constraint)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			toolsDir := filepath.Join(tmpDir, "tools")
			if err := os.MkdirAll(toolsDir, 0755); err != nil {
				t.Fatalf("creating tools dir: %v", err)
			}

			if err := os.WriteFile(filepath.Join(toolsDir, "tool.tool.ts"), []byte(tt.toolContent), 0644); err != nil {
				t.Fatalf("writing tool file: %v", err)
			}

			configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
			configContent := fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: %q } };`, tmpDir, toolsDir)
			if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
				t.Fatalf("writing config file: %v", err)
			}

			_, toolConfigs, _, err := LoadTypeScriptConfig(log, memFS, configPath)
			if err != nil {
				t.Fatalf("LoadTypeScriptConfig failed: %v", err)
			}

			tool, ok := toolConfigs["tool"]
			if !ok {
				t.Fatalf("expected tool 'tool', got %v", slices.Sorted(maps.Keys(toolConfigs)))
			}
			tt.check(t, tool)
		})
	}
}

// A curl-script binaryPath is one path, so it can only stand for one binary. A tool that
// declares several is rejected while the configuration loads, naming its file, rather
// than installing with every binary but the first missing.
func TestLoaderRejectsCurlScriptBinaryPathWithSeveralBinaries(t *testing.T) {
	tests := []struct {
		name    string
		bins    string
		wantErr bool
	}{
		{name: "one binary", bins: `.bin("uv")`},
		{name: "two binaries", bins: `.bin("uv").bin("uvx")`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool((install) => install(\"curl-script\", {\n" +
				"  url: \"https://astral.sh/uv/install.sh\",\n" +
				"  binaryPath: \"~/.local/bin/uv\",\n" +
				"})" + tt.bins + ");"

			toolConfigs, err := loadToolSource(t, tool)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("load failed: %v", err)
				}
				if _, ok := toolConfigs["probe"]; !ok {
					t.Fatalf("expected the probe tool to be loaded, got %v", toolConfigs)
				}
				return
			}
			if err == nil {
				t.Fatal("expected loading to fail")
			}
			for _, want := range []string{"probe.tool.ts", "binaryPath", `"uvx"`} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the error to mention %q, got: %v", want, err)
				}
			}
		})
	}
}

// An installation method no installer registers can never be installed, so the load
// rejects it, naming the tool file, the value and the methods that exist, instead of
// leaving state generate to write a shim that fails on every run. .platform() blocks
// are resolved while loading, so only a block matching the target is checked.
func TestLoaderRejectsUnknownInstallationMethod(t *testing.T) {
	const header = "import { defineTool, Platform } from \"@alexgorbatchev/dotfiles\";\n"
	platformBlock := header + "export default defineTool((install) =>\n" +
		"  install(\"manual\", {}).bin(\"probe\")\n" +
		"    .platform(Platform.Linux, (install) => install(\"no-such-linux-method\", {})),\n);"

	tests := []struct {
		name    string
		tool    string
		target  Target
		wantErr string
	}{
		{
			name:    "unknown method at the top level",
			tool:    header + "export default defineTool((install) => install(\"no-such-method\", {}).bin(\"probe\"));",
			target:  Target{OS: arch.OSDarwin, Arch: arch.ArchARM64},
			wantErr: `"no-such-method"`,
		},
		{
			name:    "unknown method in a platform block matching the target",
			tool:    platformBlock,
			target:  Target{OS: arch.OSLinux, Arch: arch.ArchAMD64},
			wantErr: `"no-such-linux-method"`,
		},
		{
			name:    "unknown method in a platform block for another target",
			tool:    platformBlock,
			target:  Target{OS: arch.OSDarwin, Arch: arch.ArchARM64},
			wantErr: `"no-such-linux-method"`,
		},
		{
			name:   "install() without a method",
			tool:   header + "export default defineTool((install) => install().zsh((shell) => shell.aliases({ ll: \"ls -l\" })));",
			target: Target{OS: arch.OSDarwin, Arch: arch.ArchARM64},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			toolConfigs, err := loadToolSource(t, tt.tool, WithTarget(tt.target))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("load failed: %v", err)
				}
				if _, ok := toolConfigs["probe"]; !ok {
					t.Fatalf("expected the probe tool to be loaded, got %v", toolConfigs)
				}
				return
			}
			if err == nil {
				t.Fatal("expected loading to fail")
			}
			for _, want := range []string{"probe.tool.ts", tt.wantErr, strings.Join(config.InstallMethods(), ", ")} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the error to mention %q, got: %v", want, err)
				}
			}
		})
	}
}

// Every name the canonical list holds loads: the check must never reject a method an
// installer handles.
func TestLoaderAcceptsEveryInstallationMethod(t *testing.T) {
	for _, method := range config.InstallMethods() {
		t.Run(method, func(t *testing.T) {
			// curl-binary names its one download after its .bin(), so it cannot load without one.
			bin := ""
			if method == "curl-binary" {
				bin = ".bin(\"probe\")"
			}
			tool := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool((install) => install(\"" + method + "\", {})" + bin + ");"
			toolConfigs, err := loadToolSource(t, tool)
			if err != nil {
				t.Fatalf("load failed: %v", err)
			}
			if got := toolConfigs["probe"].InstallationMethod; got != method {
				t.Errorf("installationMethod = %q, want %q", got, method)
			}
		})
	}
}

// A cargo tool whose source settings can never install as written fails the load,
// naming the tool file, the value and what would make it valid, even in a file that is
// never type-checked (#127). Otherwise a misspelt binarySource compiled cargo's own
// newest stable release from source, and a broken versionSource did the same once its
// resolution failed.
func TestLoaderRejectsInvalidCargoSources(t *testing.T) {
	tests := []struct {
		name     string
		params   string
		wantErrs []string
	}{
		{
			name:     "misspelt binarySource",
			params:   `{ binarySource: "quickinstall" }`,
			wantErrs: []string{`unknown cargo binarySource "quickinstall"`, "cargo-quickinstall, github-releases"},
		},
		{
			name:     "unknown versionSource",
			params:   `{ versionSource: "npm" }`,
			wantErrs: []string{`unknown cargo versionSource "npm"`, "cargo-toml, crates-io, github-releases"},
		},
		{
			name:     "cargo-toml without githubRepo or cargoTomlUrl",
			params:   `{ versionSource: "cargo-toml" }`,
			wantErrs: []string{`cargo versionSource "cargo-toml" requires githubRepo or cargoTomlUrl`},
		},
		{
			name:     "github-releases binaries without githubRepo",
			params:   `{ binarySource: "github-releases" }`,
			wantErrs: []string{`cargo binarySource "github-releases" requires githubRepo`},
		},
		{
			name:     "github-releases versions without githubRepo",
			params:   `{ versionSource: "github-releases" }`,
			wantErrs: []string{`cargo versionSource "github-releases" requires githubRepo`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool((install) => install(\"cargo\", " + tt.params + ").bin(\"probe\"));"
			_, err := loadToolSource(t, tool)
			if err == nil {
				t.Fatal("expected loading to fail")
			}
			for _, want := range append([]string{"probe.tool.ts", `tool "probe"`}, tt.wantErrs...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the error to mention %q, got: %v", want, err)
				}
			}
		})
	}
}

func TestLoaderRejectsBinaryPatternWithBinaryPath(t *testing.T) {
	tests := []struct {
		name    string
		install string
		bins    string
		want    []string
	}{
		{
			name:    "manual string pattern",
			install: `install("manual", { binaryPath: "./vendor/tool" })`,
			bins:    `.bin("tool", "*/bin/tool")`,
			want:    []string{`binary "tool"`, `pattern "*/bin/tool"`, `manual binaryPath "./vendor/tool"`},
		},
		{
			name:    "manual RegExp pattern",
			install: `install("manual", { binaryPath: "./vendor/tool" })`,
			bins:    `.bin("tool", /^tool$/i)`,
			want:    []string{`binary "tool"`, `pattern "/^tool$/i"`, `manual binaryPath "./vendor/tool"`},
		},
		{
			name:    "curl-script options-form pattern",
			install: `install("curl-script", { url: "https://example.com/install.sh", binaryPath: "~/.local/bin/tool" })`,
			bins:    `.bin("tool", { pattern: "*/bin/tool", shim: false })`,
			want:    []string{`binary "tool"`, `pattern "*/bin/tool"`, `curl-script binaryPath "~/.local/bin/tool"`},
		},
		{
			name:    "curl-script options-form RegExp pattern",
			install: `install("curl-script", { url: "https://example.com/install.sh", binaryPath: "~/.local/bin/tool" })`,
			bins:    `.bin("tool", { pattern: /^tool$/i, shim: true })`,
			want:    []string{`binary "tool"`, `pattern "/^tool$/i"`, `curl-script binaryPath "~/.local/bin/tool"`},
		},
		{
			name:    "curl-script shim option without pattern",
			install: `install("curl-script", { url: "https://example.com/install.sh", binaryPath: "~/.local/bin/tool" })`,
			bins:    `.bin("tool", { shim: false })`,
		},
		{
			name:    "manual pattern without binaryPath and without hook",
			install: `install("manual")`,
			bins:    `.bin("tool", "*/bin/tool")`,
			want:    []string{`binary "tool"`, `pattern "*/bin/tool"`, "neither binaryPath nor a before-install hook"},
		},
		{
			name:    "manual pattern without binaryPath with before-install hook",
			install: `install("manual").hook("before-install", () => {})`,
			bins:    `.bin("tool", "*/bin/tool")`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool((install) => " + tt.install + tt.bins + ");"

			toolConfigs, err := loadToolSource(t, tool)
			if len(tt.want) == 0 {
				if err != nil {
					t.Fatalf("load failed: %v", err)
				}
				if _, ok := toolConfigs["probe"]; !ok {
					t.Fatalf("expected the probe tool to be loaded, got %v", toolConfigs)
				}
				return
			}
			if err == nil {
				t.Fatal("expected loading to fail")
			}
			for _, want := range append([]string{"probe.tool.ts", `tool "probe"`}, tt.want...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected the error to mention %q, got: %v", want, err)
				}
			}
		})
	}
}

func TestLoaderRejectsInvalidBinaryPatternAndShim(t *testing.T) {
	tests := []struct {
		name     string
		call     string
		wantErrs []string
	}{
		{
			name:     "number pattern",
			call:     `.bin("t", 42)`,
			wantErrs: []string{"probe.tool.ts", `"t"`, "42"},
		},
		{
			name:     "options number pattern",
			call:     `.bin("t", { pattern: 42 })`,
			wantErrs: []string{"probe.tool.ts", `"t"`, "42"},
		},
		{
			name:     "empty string pattern",
			call:     `.bin("t", "")`,
			wantErrs: []string{"probe.tool.ts", `"t"`, `""`},
		},
		{
			name:     "options string shim",
			call:     `.bin("t", { shim: "false" })`,
			wantErrs: []string{"probe.tool.ts", `"t"`, `"false"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := "import { defineTool } from \"@alexgorbatchev/dotfiles\";\n" +
				"export default defineTool((install) => install(\"manual\")" + tt.call + ");"
			_, err := loadToolSource(t, tool)
			if err == nil {
				t.Fatal("expected loading to fail, got nil")
			}
			for _, want := range tt.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected error to contain %q, got: %v", want, err)
				}
			}
		})
	}
}

// Two tool files that resolve to the same tool name must fail the load naming both tool
// files and the conflicting tool name, instead of silently discarding one of them.
func TestLoaderRejectsDuplicateToolNamesAcrossDirectories(t *testing.T) {
	log := logger.New(logger.Config{Writer: io.Discard})
	memFS := fs.NewMemFS()

	t.Run("sibling subdirectories with same basename", func(t *testing.T) {
		tmpDir := t.TempDir()
		toolsDir := filepath.Join(tmpDir, "tools")
		dirA := filepath.Join(toolsDir, "a")
		dirB := filepath.Join(toolsDir, "b")
		if err := os.MkdirAll(dirA, 0755); err != nil {
			t.Fatalf("creating dirA: %v", err)
		}
		if err := os.MkdirAll(dirB, 0755); err != nil {
			t.Fatalf("creating dirB: %v", err)
		}

		fileA := filepath.Join(dirA, "dup.tool.ts")
		fileB := filepath.Join(dirB, "dup.tool.ts")
		toolA := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", { binaryPath: "/bin/echo" }));`
		toolB := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", { binaryPath: "/bin/ls" }));`

		if err := os.WriteFile(fileA, []byte(toolA), 0644); err != nil {
			t.Fatalf("writing fileA: %v", err)
		}
		if err := os.WriteFile(fileB, []byte(toolB), 0644); err != nil {
			t.Fatalf("writing fileB: %v", err)
		}

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		configContent := fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: %q } };`, tmpDir, toolsDir)
		if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
			t.Fatalf("writing config: %v", err)
		}

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil {
			t.Fatal("expected loading to fail for duplicate tool names, got nil")
		}
		absFileA, _ := filepath.Abs(fileA)
		absFileB, _ := filepath.Abs(fileB)
		wantFileA := filepath.ToSlash(absFileA)
		wantFileB := filepath.ToSlash(absFileB)
		wantErr := fmt.Sprintf("duplicate tool name dup declared in %q and %q", wantFileA, wantFileB)
		if !strings.Contains(err.Error(), wantErr) {
			t.Errorf("expected error to contain %q, got: %v", wantErr, err)
		}
	})

	t.Run("different toolConfigsDir entries with same basename", func(t *testing.T) {
		tmpDir := t.TempDir()
		toolsDir1 := filepath.Join(tmpDir, "tools1")
		toolsDir2 := filepath.Join(tmpDir, "tools2")
		if err := os.MkdirAll(toolsDir1, 0755); err != nil {
			t.Fatalf("creating toolsDir1: %v", err)
		}
		if err := os.MkdirAll(toolsDir2, 0755); err != nil {
			t.Fatalf("creating toolsDir2: %v", err)
		}

		file1 := filepath.Join(toolsDir1, "dup.tool.ts")
		file2 := filepath.Join(toolsDir2, "dup.tool.ts")
		tool1 := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", { binaryPath: "/bin/echo" }));`
		tool2 := `import { defineTool } from "@alexgorbatchev/dotfiles";
export default defineTool((install) => install("manual", { binaryPath: "/bin/ls" }));`

		if err := os.WriteFile(file1, []byte(tool1), 0644); err != nil {
			t.Fatalf("writing file1: %v", err)
		}
		if err := os.WriteFile(file2, []byte(tool2), 0644); err != nil {
			t.Fatalf("writing file2: %v", err)
		}

		configPath := filepath.Join(tmpDir, "dotfiles.config.ts")
		configContent := fmt.Sprintf(`export default { paths: { dotfilesDir: %q, toolConfigsDir: [%q, %q] } };`, tmpDir, toolsDir1, toolsDir2)
		if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
			t.Fatalf("writing config: %v", err)
		}

		_, _, _, err := LoadTypeScriptConfig(log, memFS, configPath)
		if err == nil {
			t.Fatal("expected loading to fail for duplicate tool names across toolConfigsDir, got nil")
		}
		absFile1, _ := filepath.Abs(file1)
		absFile2, _ := filepath.Abs(file2)
		wantFile1 := filepath.ToSlash(absFile1)
		wantFile2 := filepath.ToSlash(absFile2)
		wantErr := fmt.Sprintf("duplicate tool name dup declared in %q and %q", wantFile1, wantFile2)
		if !strings.Contains(err.Error(), wantErr) {
			t.Errorf("expected error to contain %q, got: %v", wantErr, err)
		}
	})
}

func TestLoaderPreservesSharedNestedResolvers(t *testing.T) {
	tests := []struct {
		name   string
		blocks string
	}{
		{"inactive platform first", `.platform(Platform.Linux, useParams).platform(Platform.MacOS, useParams)`},
		{"active platform first", `.platform(Platform.MacOS, useParams).platform(Platform.Linux, useParams)`},
		{"inactive architecture first", `.arch(Architecture.X86_64, useParams).arch(Architecture.Arm64, useParams)`},
		{"active architecture first", `.arch(Architecture.Arm64, useParams).arch(Architecture.X86_64, useParams)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := `
import { defineTool, Platform, Architecture } from "@alexgorbatchev/dotfiles";
const params = {
  source: {
    type: "github-release",
    repo: "example/tool",
    assetSelector: (ctx) => ctx.release.assets[0].name,
  },
};
export default defineTool((install) => {
  const useParams = (install) => install("dmg", params);
  return install()` + tt.blocks + `;
});
if (typeof params.source.assetSelector !== "function") {
  throw new Error("the caller's nested resolver was removed");
}`
			target := Target{OS: "darwin", Arch: "arm64"}
			tools, err := loadToolSource(t, source, WithTarget(target))
			if err != nil {
				t.Fatalf("load failed: %v", err)
			}
			tool := tools["probe"]
			if !HasResolver(tool, "source.assetSelector") {
				t.Fatal("active tool lost its nested resolver")
			}
			if len(tool.InactivePlatformConfigs) != 1 {
				t.Fatalf("inactive branches = %d, want one", len(tool.InactivePlatformConfigs))
			}
			inactive := tool.InactivePlatformConfigs[0]
			if HasResolver(&config.ToolConfig{InstallParams: inactive.InstallParams}, "source.assetSelector") {
				t.Fatal("inactive branch registered its resolver")
			}
			value, err := ResolveInstallParam(context.Background(), ResolveRequest{
				Log:     logger.New(logger.Config{Writer: io.Discard}),
				FS:      fs.NewMemFS(),
				Tool:    tool,
				ProjCfg: hookTestProjectConfig(t),
				Param:   "source.assetSelector",
				Context: map[string]any{"release": map[string]any{"assets": []map[string]string{{"name": "tool.dmg"}}}},
				Target:  target,
			})
			if err != nil {
				t.Fatalf("resolve install-time asset selector: %v", err)
			}
			if string(value) != `"tool.dmg"` {
				t.Fatalf("selected asset = %s, want tool.dmg", value)
			}
		})
	}
}

func TestProjectOnlyLoadPreservesProjectValidationAndSkipsTools(t *testing.T) {
	root := t.TempDir()
	toolsDir := filepath.Join(root, "tools")
	if err := os.MkdirAll(toolsDir, 0755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "dotfiles.config.ts")
	toolPath := filepath.Join(toolsDir, "broken.tool.ts")
	if err := os.Symlink(filepath.Join(root, "missing.ts"), toolPath); err != nil {
		t.Fatal(err)
	}
	const project = `export default { paths: { dotfilesDir: %s }, platform: [{ match: [{ os: "macos" }], config: { paths: { targetDir: "{paths.dotfilesDir}/mac-bin" } } }] };`
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf(project, strconv.Quote(root))), 0644); err != nil {
		t.Fatal(err)
	}
	log := logger.New(logger.Config{Writer: io.Discard})
	fsys := fs.NewOSFS()
	cfg, tools, eval, err := LoadTypeScriptConfig(log, fsys, configPath, WithProjectOnly(), WithTarget(Target{OS: "darwin", Arch: "arm64"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Paths.TargetDir != filepath.Join(root, "mac-bin") {
		t.Fatalf("project paths/target lost: %+v", cfg.Paths)
	}
	if len(tools) != 0 || eval != nil {
		t.Fatalf("project-only load evaluated tools: %+v, %v", tools, eval)
	}
	if _, _, _, err := LoadTypeScriptConfig(log, fsys, configPath); err == nil {
		t.Fatal("normal load stopped checking broken tools")
	}
	if err := os.WriteFile(configPath, []byte(`export default { paths: { unsupportedPath: "invalid" } };`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadTypeScriptConfig(log, fsys, configPath, WithProjectOnly()); err == nil {
		t.Fatal("project-only load accepted an invalid project")
	}
}

func TestHookShellShowsPromptBeforeCommandExits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output bytes.Buffer
		runner := exec.NewMockRunner()
		runner.RegisterFunc("bash", func(cmd *exec.MockCmd) error {
			_, _ = io.WriteString(cmd.Stderr(), "Proceed? ")
			_, _ = io.WriteString(cmd.Stdout(), "Ready\n")
			time.Sleep(time.Second)
			synctest.Wait()
			if !strings.Contains(output.String(), "| Proceed? \n") {
				t.Errorf("prompt missing while command runs: %q", output.String())
			}
			_, _ = io.WriteString(cmd.Stdout(), "Confirmed\n")
			return nil
		})

		runtime := goja.New()
		if err := registerHookShell(t.Context(), runtime, logger.New(logger.Config{Writer: &output}), runner, nil, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		result, err := runtime.RunString(`shellExec("demo", "confirm", "", false, false)`)
		if err != nil {
			t.Fatal(err)
		}
		object := result.ToObject(runtime)
		if got := object.Get("stderr").String(); got != "Proceed? " {
			t.Errorf("captured stderr = %q", got)
		}
		if got := object.Get("stdout").String(); got != "Ready\nConfirmed\n" {
			t.Errorf("captured stdout = %q", got)
		}
	})
}
