package main

import (
	"errors"
	"os"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

func TestSecretsClear_CommandAndLockAlias(t *testing.T) {
	t.Run("clear and lock remove cache file", func(t *testing.T) {
		p := newE2EProject(t, tsTools{
			"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key") }))`,
		})
		prov := &stubSecretProvider{
			values: map[string]string{
				"op://Dev/OpenAI/key": "clear-secret-value",
			},
		}
		withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)

		if _, err := p.run("secrets", "sync"); err != nil {
			t.Fatalf("sync: %v", err)
		}
		cachePath := secrets.CachePath(p.GeneratedDir)
		if _, err := os.Stat(cachePath); err != nil {
			t.Fatalf("cache missing after sync: %v", err)
		}

		// Dry run keeps the cache file intact.
		dryOut, err := p.run("--dry-run", "secrets", "clear")
		if err != nil {
			t.Fatalf("clear --dry-run: %v\n%s", err, dryOut.Combined)
		}
		mustContain(t, "stderr", dryOut.Stderr, "Dry run: secret cache clear skipped")
		if _, err := os.Stat(cachePath); err != nil {
			t.Fatalf("cache removed by dry run: %v", err)
		}

		out, err := p.run("secrets", "clear")
		if err != nil {
			t.Fatalf("clear: %v\n%s", err, out.Combined)
		}
		mustContain(t, "stderr", out.Stderr, "Cleared encrypted secret cache (backend: memory).")
		if _, err := os.Stat(cachePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cache file still exists after clear: %v", err)
		}

		// Lock alias works identically.
		if _, err := p.run("secrets", "sync"); err != nil {
			t.Fatalf("resync: %v", err)
		}
		lockOut, err := p.run("secrets", "lock")
		if err != nil {
			t.Fatalf("lock: %v\n%s", err, lockOut.Combined)
		}
		if _, err := os.Stat(cachePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cache file still exists after lock: %v", err)
		}
	})

	if _, err := runCommand("secrets", "clear", "extra"); err == nil {
		t.Fatal("secrets clear accepted positional argument")
	}
}
