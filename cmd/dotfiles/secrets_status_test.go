package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

type fixedErrorKeyStore struct {
	name string
	err  error
}

func (f fixedErrorKeyStore) Name() string                        { return f.name }
func (f fixedErrorKeyStore) Get(context.Context) ([]byte, error) { return nil, f.err }
func (f fixedErrorKeyStore) Set(context.Context, []byte) error   { return f.err }
func (f fixedErrorKeyStore) Delete(context.Context) error        { return nil }

func TestSecretsStatus_OutputModesAndStates(t *testing.T) {
	const secretVal = "status-secret-must-never-appear"

	p := newE2EProject(t, tsTools{
		"openai": `install().shell(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key", { account: "work", optional: true }) }))`,
	})
	prov := &stubSecretProvider{
		values: map[string]string{
			secrets.CanonicalSecretKey("work", "op://Dev/OpenAI/key"): secretVal,
		},
	}

	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	withSecretTestHooks(t, prov, true, func(string) string { return "" }, func() time.Time { return now })

	// 1. Before sync: state = empty
	emptyOut, err := p.run("secrets", "status", "--json")
	if err != nil {
		t.Fatalf("status --json empty: %v\n%s", err, emptyOut.Combined)
	}
	var report SecretStatusReport
	if err := json.Unmarshal([]byte(emptyOut.Stdout), &report); err != nil {
		t.Fatalf("unmarshal status JSON: %v\n%s", err, emptyOut.Stdout)
	}
	if report.Cache.State != "empty" || report.TotalVars != 1 || report.UniqueRefs != 1 {
		t.Fatalf("unexpected empty report: %+v", report)
	}
	if len(report.Vars) != 1 || len(report.Vars[0].Shells) != 3 || report.Vars[0].Account != "work" || !report.Vars[0].Optional {
		t.Fatalf("unexpected status vars: %+v", report.Vars)
	}

	// 2. Sync -> state = fresh, test human and AGENT=1 modes without leaking secret value.
	if _, err := p.run("secrets", "sync"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	humanOut, err := p.run("secrets", "status")
	if err != nil {
		t.Fatalf("status human: %v\n%s", err, humanOut.Combined)
	}
	mustContain(t, "human stdout", humanOut.Stdout,
		"Encrypted Cache: fresh",
		"OPENAI_API_KEY [zsh, bash, powershell] -> op://Dev/OpenAI/key (tool: openai, account: work, optional)",
	)
	mustNotContain(t, "human output", humanOut.Combined, secretVal)

	t.Setenv("AGENT", "1")
	agentOut, err := p.run("secrets", "status")
	if err != nil {
		t.Fatalf("status agent: %v\n%s", err, agentOut.Combined)
	}
	mustContain(t, "agent stdout", agentOut.Stdout,
		"provider:op available:true",
		"cache:fresh backend:memory matches:true vars:1 refs:1",
		"var:OPENAI_API_KEY tool:openai shells:zsh,bash,powershell ref:op://Dev/OpenAI/key optional:true account:work",
	)
	mustNotContain(t, "agent output", agentOut.Combined, secretVal)
	t.Setenv("AGENT", "")

	// 3. Stale cache when manifest changes without re-sync.
	p.writeConfig(t, tsTools{
		"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/other-key") }))`,
	}, "", "")
	staleOut, err := p.run("secrets", "status", "--json")
	if err != nil {
		t.Fatalf("status stale: %v", err)
	}
	if err := json.Unmarshal([]byte(staleOut.Stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Cache.State != "stale" || report.Cache.Matches {
		t.Fatalf("expected stale report, got %+v", report.Cache)
	}

	// 4. Expired cache when TTL > 0 and clock advances past CreatedAt.
	p.writeConfig(t, tsTools{
		"openai": `install().zsh(s => s.env({ OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/key") }))`,
	}, "", `secrets: { cache: { ttl: 1000 } }`)
	prov.values["op://Dev/OpenAI/key"] = secretVal
	if _, err := p.run("secrets", "sync"); err != nil {
		t.Fatalf("resync: %v", err)
	}
	now = now.Add(5 * time.Second)
	expOut, err := p.run("secrets", "status", "--json")
	if err != nil {
		t.Fatalf("status expired: %v", err)
	}
	if err := json.Unmarshal([]byte(expOut.Stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Cache.State != "expired" {
		t.Fatalf("expected expired state, got %+v", report.Cache)
	}

	// 5. Locked & Unavailable keystore reporting with safe non-leaking error messages.
	origKS := secretsKeyStoreFactory
	const rawErrSentinel = "RAW_KEYRING_STDERR_SECRET"
	for state, ksErr := range map[string]error{
		"locked":      fmt.Errorf("%w: %s", secrets.ErrKeyStoreLocked, rawErrSentinel),
		"unavailable": fmt.Errorf("%w: %s", secrets.ErrKeyStoreUnavailable, rawErrSentinel),
	} {
		secretsKeyStoreFactory = func(bool, execRunner.CommandRunner, string) secrets.KeyStore {
			return fixedErrorKeyStore{name: state + "-store", err: ksErr}
		}
		errOut, err := p.run("secrets", "status", "--json")
		if err != nil {
			t.Fatalf("status %s: %v", state, err)
		}
		if err := json.Unmarshal([]byte(errOut.Stdout), &report); err != nil {
			t.Fatal(err)
		}
		if report.Cache.State != state || report.Cache.Error == "" || strings.Contains(report.Cache.Error, rawErrSentinel) {
			t.Fatalf("expected sanitized %s state, got %+v", state, report.Cache)
		}
	}

	// 6. AuthContext switch invalidates match (reported as stale) even with matching manifestHash.
	secretsKeyStoreFactory = origKS
	secretsGetenv = func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return "ops_rotated_token"
		}
		return ""
	}
	authOut, err := p.run("secrets", "status", "--json")
	if err != nil {
		t.Fatalf("status auth mismatch: %v", err)
	}
	if err := json.Unmarshal([]byte(authOut.Stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Cache.State != "stale" || report.Cache.Matches {
		t.Fatalf("expected stale state when AuthContext changed, got %+v", report.Cache)
	}
	secretsGetenv = func(string) string { return "" }

	// 7. Corrupt cache file reports sanitized corrupt state.
	_ = os.WriteFile(filepath.Join(p.GeneratedDir, "cache", "secrets.enc"), []byte("corrupt"), 0600)
	corruptOut, err := p.run("secrets", "status", "--json")
	if err != nil {
		t.Fatalf("status corrupt: %v", err)
	}
	if err := json.Unmarshal([]byte(corruptOut.Stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Cache.State != "corrupt" || report.Cache.Error == "" {
		t.Fatalf("expected corrupt state, got %+v", report.Cache)
	}

	// 7. Disabled cache & empty vars.
	p.writeConfig(t, nil, "", `secrets: { cache: { enabled: false } }`)
	disOut, err := p.run("secrets", "status")
	if err != nil {
		t.Fatalf("status disabled: %v", err)
	}
	mustContain(t, "disabled stdout", disOut.Stdout, "Encrypted Cache: disabled", "No 1Password secrets declared.")

	if _, err := runCommand("secrets", "status", "extra"); err == nil {
		t.Fatal("secrets status accepted positional argument")
	}
}
