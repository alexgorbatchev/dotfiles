package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EHookArtifacts(t *testing.T) {
	for _, mode := range []string{"uninstall", "orphan"} {
		t.Run(mode, func(t *testing.T) {
			h := NewTestHarness(t, HarnessOptions{ConfigPath: "config.ts"})
			h.CopyFixture("main")
			const name = "hook-artifacts"
			dir := filepath.Join(h.TempDir, "tools", name)
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			tool := filepath.Join(dir, name+".tool.ts")
			if err := os.WriteFile(tool, []byte(`
import { defineTool } from "@dotfiles/cli";
export default defineTool((install) => install("manual").hook("after-install", async ({fileSystem, installedDir, replaceInFile, projectConfig}) => {
	const homeDir = projectConfig.paths.homeDir;
	const source = installedDir + "/payload";
	await fileSystem.writeFile(source, "generated");
	await fileSystem.copyFile(source, homeDir + "/published");
	await fileSystem.rm(source);
	await fileSystem.writeFile(homeDir + "/edited", "generated");
	await replaceInFile(homeDir + "/shared", "color=red", "color=blue");
}));
`), 0644); err != nil {
				t.Fatal(err)
			}
			home := filepath.Join(h.TempDir, ".generated", "user-home")
			if err := os.MkdirAll(home, 0755); err != nil {
				t.Fatal(err)
			}
			shared := filepath.Join(home, "shared")
			edited := filepath.Join(home, "edited")
			published := filepath.Join(home, "published")
			write := func(path, data string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			assertFile := func(path, want string) {
				t.Helper()
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want {
					t.Fatalf("%s: got %q, %v, want %q", path, got, err, want)
				}
			}
			write(shared, "header\ncolor=red\nfooter\n")
			if stdout, stderr, exit, err := h.Generate(); err != nil || exit != 0 {
				t.Fatalf("generation: %d %v\n%s\n%s", exit, err, stdout, stderr)
			}
			if _, err := os.Lstat(published); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("generation created hook output: %v", err)
			}
			if stdout, stderr, exit, err := h.Install([]string{name}, "--dry-run"); err != nil || exit != 0 {
				t.Fatalf("dry-run: %d %v\n%s\n%s", exit, err, stdout, stderr)
			}
			if _, err := os.Lstat(published); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("dry-run created hook output: %v", err)
			}
			assertFile(shared, "header\ncolor=red\nfooter\n")
			if stdout, stderr, exit, err := h.Install([]string{name}); err != nil || exit != 0 {
				t.Fatalf("installation: %d %v\n%s\n%s", exit, err, stdout, stderr)
			}
			assertFile(published, "generated")
			assertFile(shared, "header\ncolor=blue\nfooter\n")
			journal := filepath.Join(h.TempDir, ".generated", ".hook-files", "edits")
			patches, err := os.ReadDir(journal)
			if err != nil || len(patches) != 1 {
				t.Fatalf("expected one private patch: %v, %v", patches, err)
			}
			if info, err := patches[0].Info(); err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("unexpected patch permissions: %v, %v", info, err)
			}
			out, stderr, exit, err := h.RunCommand("state", "log", "--config", h.ConfigPath, "--json", "--type", "text-edit")
			if err != nil || exit != 0 || !strings.Contains(out, "text-edit") || strings.Contains(out, "color=") {
				t.Fatalf("state log did not show a redacted text edit: %d %v\n%s\n%s", exit, err, out, stderr)
			}
			write(shared, "# local\nheader\ncolor=blue\nfooter\n")
			write(edited, "local")

			if mode == "uninstall" {
				if stdout, stderr, exit, err := h.RunCommand("tool", "uninstall", "--config", h.ConfigPath, name); err != nil || exit != 0 {
					t.Fatalf("uninstall: %d %v\n%s\n%s", exit, err, stdout, stderr)
				}
			} else {
				if err := os.Remove(tool); err != nil {
					t.Fatal(err)
				}
				if stdout, stderr, exit, err := h.Generate(); err != nil || exit != 0 {
					t.Fatalf("orphan cleanup: %d %v\n%s\n%s", exit, err, stdout, stderr)
				}
			}
			if _, err := os.Lstat(published); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("published file survived: %v", err)
			}
			assertFile(edited, "local")
			assertFile(shared, "# local\nheader\ncolor=red\nfooter\n")
			if patches, err := os.ReadDir(journal); err != nil || len(patches) != 0 {
				t.Fatalf("cleanup retained private patches: %v, %v", patches, err)
			}
		})
	}
}
