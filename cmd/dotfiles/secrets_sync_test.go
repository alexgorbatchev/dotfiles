package main

import (
	"context"
	"errors"
	"os"
	"testing"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

type failingSetKeyStore struct {
	err error
}

func (f failingSetKeyStore) Name() string                        { return "failing-sync-store" }
func (f failingSetKeyStore) Get(context.Context) ([]byte, error) { return nil, secrets.ErrKeyNotFound }
func (f failingSetKeyStore) Set(context.Context, []byte) error   { return f.err }
func (f failingSetKeyStore) Delete(context.Context) error        { return nil }

func TestSecretsSync_Command(t *testing.T) {
	t.Run("no secrets configured", func(t *testing.T) {
		p := newE2EProject(t, tsTools{"bat": `install()`})
		out, err := p.run("secrets", "sync")
		if err != nil {
			t.Fatalf("secrets sync: %v\n%s", err, out.Combined)
		}
		mustContain(t, "stderr", out.Stderr, "No 1Password secrets declared in configuration.")
	})

	t.Run("dry run skips op invocation", func(t *testing.T) {
		p := newE2EProject(t, tsTools{
			"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key") }))`,
		})
		prov := &stubSecretProvider{}
		withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)

		out, err := p.run("--dry-run", "secrets", "sync")
		if err != nil {
			t.Fatalf("secrets sync --dry-run: %v\n%s", err, out.Combined)
		}
		if prov.calls != 0 {
			t.Fatalf("expected 0 provider calls in dry run, got %d", prov.calls)
		}
		mustContain(t, "stderr", out.Stderr, "Dry run: would sync 1 secret(s)")
	})

	t.Run("resolves secrets and writes encrypted cache", func(t *testing.T) {
		p := newE2EProject(t, tsTools{
			"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key"), ORG: secret("1password", "op://Dev/OpenAI/org", { optional: true }) }))`,
		})
		const secretVal = "super-secret-value-sync-test"
		prov := &stubSecretProvider{
			values: map[string]string{
				"op://Dev/OpenAI/key": secretVal,
			},
		}
		withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)

		out, err := p.run("secrets", "sync")
		if err != nil {
			t.Fatalf("secrets sync: %v\n%s", err, out.Combined)
		}
		mustContain(t, "stderr", out.Stderr, "Synced 1 secret(s) (cache saved (memory), 1 optional skipped)")
		mustNotContain(t, "combined", out.Combined, secretVal)

		if _, err := os.Stat(secrets.ManifestPath(p.GeneratedDir)); err != nil {
			t.Fatalf("manifest not written: %v", err)
		}
		if _, err := os.Stat(secrets.CachePath(p.GeneratedDir)); err != nil {
			t.Fatalf("cache not written: %v", err)
		}
	})

	t.Run("reports provider error", func(t *testing.T) {
		p := newE2EProject(t, tsTools{
			"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key") }))`,
		})
		prov := &stubSecretProvider{err: errors.New("op session locked")}
		withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)

		if _, err := p.run("secrets", "sync"); err == nil {
			t.Fatal("expected error when provider fails")
		}
	})

	t.Run("fails nonzero when cache save fails", func(t *testing.T) {
		p := newE2EProject(t, tsTools{
			"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key") }))`,
		})
		prov := &stubSecretProvider{
			values: map[string]string{
				"op://Dev/OpenAI/key": "resolved-but-unsaved",
			},
		}
		withSecretTestHooks(t, prov, true, func(string) string { return "" }, nil)
		secretsKeyStoreFactory = func(bool, execRunner.CommandRunner, string) secrets.KeyStore {
			return failingSetKeyStore{err: secrets.ErrKeyStoreLocked}
		}

		_, err := p.run("secrets", "sync")
		var saveErr *secrets.CacheSaveError
		if !errors.As(err, &saveErr) {
			t.Fatalf("expected *secrets.CacheSaveError when keystore save fails, got %v", err)
		}
	})

	if _, err := runCommand("secrets", "sync", "extra"); err == nil {
		t.Fatal("secrets sync accepted positional argument")
	}
}
