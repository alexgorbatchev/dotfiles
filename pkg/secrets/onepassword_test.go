package secrets

import (
	"context"
	"errors"
	"io"
	osexec "os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
)

func TestEffectiveMode(t *testing.T) {
	noEnv := func(string) string { return "" }
	svcEnv := func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return "ops_token"
		}
		return ""
	}
	connectEnv := func(k string) string {
		if k == "OP_CONNECT_HOST" {
			return "https://connect.local"
		}
		if k == "OP_CONNECT_TOKEN" {
			return "tok"
		}
		return ""
	}

	if got := EffectiveMode(config.OnePasswordConfig{}, noEnv); got != config.OnePasswordModeAccount {
		t.Errorf("auto with no env = %q, want account", got)
	}
	if got := EffectiveMode(config.OnePasswordConfig{}, svcEnv); got != config.OnePasswordModeService {
		t.Errorf("auto with OP_SERVICE_ACCOUNT_TOKEN = %q, want service", got)
	}
	if got := EffectiveMode(config.OnePasswordConfig{}, connectEnv); got != config.OnePasswordModeConnect {
		t.Errorf("auto with connect env = %q, want connect", got)
	}
	if got := EffectiveMode(config.OnePasswordConfig{Mode: config.OnePasswordModeAccount}, svcEnv); got != config.OnePasswordModeAccount {
		t.Errorf("explicit account mode = %q, want account", got)
	}
	asciiWS := func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return " \t\r\n\v\f"
		}
		return ""
	}
	if got := EffectiveMode(config.OnePasswordConfig{}, asciiWS); got != config.OnePasswordModeAccount {
		t.Errorf("ASCII whitespace token = %q, want account", got)
	}
	nbspWS := func(k string) string {
		if k == "OP_SERVICE_ACCOUNT_TOKEN" {
			return "\u00a0"
		}
		return ""
	}
	if got := EffectiveMode(config.OnePasswordConfig{}, nbspWS); got != config.OnePasswordModeService {
		t.Errorf("U+00A0 token = %q, want service (ASCII-only trimming)", got)
	}
}

func TestOnePasswordProviderBatchedInjectAndMultiAccount(t *testing.T) {
	runner := execRunner.NewMockRunner()
	valuesByRef := map[string]string{
		"|op://Dev/OpenAI/key":     `line1 "$HOME" $(whoami) ` + "`id`" + "\nline2 'quoted'",
		"|op://Dev/OpenAI/org":     "org-123",
		"work|op://Work/API/token": "work-secret",
	}

	tplPattern := regexp.MustCompile(`__DOTFILES_OP_([0-9a-f]+)_(\d+)_START__\{\{ ([^}]+) \}\}__DOTFILES_OP_[0-9a-f]+_\d+_END__`)

	runner.RegisterFunc("op", func(c *execRunner.MockCmd) error {
		if !c.ProcessGroup() {
			t.Error("expected ProcessGroup=true")
		}
		hasGuard := false
		for _, kv := range c.Env() {
			if kv == resolvingEnvVar+"=1" {
				hasGuard = true
			}
		}
		if !hasGuard {
			t.Errorf("expected %s=1 in child env", resolvingEnvVar)
		}

		if len(c.Args) == 0 || c.Args[0] != "inject" {
			return errors.New("expected inject")
		}
		acct := ""
		if len(c.Args) == 3 && c.Args[1] == "--account" {
			acct = c.Args[2]
		}
		inBytes, _ := io.ReadAll(c.Stdin())
		rendered := tplPattern.ReplaceAllStringFunc(string(inBytes), func(m string) string {
			parts := tplPattern.FindStringSubmatch(m)
			nonce, idx, ref := parts[1], parts[2], parts[3]
			val, ok := valuesByRef[acct+"|"+ref]
			if !ok {
				t.Fatalf("unexpected lookup acct=%q ref=%q", acct, ref)
			}
			return "__DOTFILES_OP_" + nonce + "_" + idx + "_START__" + val + "__DOTFILES_OP_" + nonce + "_" + idx + "_END__"
		})
		_, _ = c.Stdout().Write([]byte(rendered))
		return nil
	})

	provider := NewOnePasswordProvider(runner)
	provider.getenv = func(string) string { return "" }
	provider.environ = func() []string { return []string{"PATH=/usr/bin"} }
	provider.lookPath = func(string) (string, error) { return "/opt/homebrew/bin/op", nil }

	status := provider.Inspect(config.OnePasswordConfig{})
	if !status.Available || status.Executable != "/opt/homebrew/bin/op" {
		t.Fatalf("unexpected Inspect status: %+v", status)
	}

	res, err := provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
		{Name: "OPENAI_API_KEY", Tool: "codex", Ref: "op://Dev/OpenAI/key"},
		{Name: "OPENAI_ORG", Tool: "codex", Ref: "op://Dev/OpenAI/org"},
		{Name: "WORK_TOKEN", Tool: "work", Ref: "op://Work/API/token", Account: "work"},
		// Duplicate ref with same account is fetched once in the batch.
		{Name: "OPENAI_API_KEY_DUP", Tool: "other", Ref: "op://Dev/OpenAI/key"},
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(runner.History) != 2 {
		t.Fatalf("expected 2 batched op inject calls (1 per account group), got %d", len(runner.History))
	}
	if got := res.Values[CanonicalSecretKey("", "op://Dev/OpenAI/key")]; got != valuesByRef["|op://Dev/OpenAI/key"] {
		t.Errorf("multiline/special value mismatch: %q", got)
	}
	if got := res.Values[CanonicalSecretKey("work", "op://Work/API/token")]; got != "work-secret" {
		t.Errorf("work token = %q, want work-secret", got)
	}
}

func TestOnePasswordProviderFallbackAndOptional(t *testing.T) {
	runner := execRunner.NewMockRunner()
	runner.RegisterFunc("op", func(c *execRunner.MockCmd) error {
		if len(c.Args) > 0 && c.Args[0] == "inject" {
			_, _ = c.Stderr().Write([]byte("[ERROR] could not find item OptionalMissing"))
			return errors.New("exit status 1")
		}
		if len(c.Args) >= 3 && c.Args[0] == "read" && c.Args[1] == "--no-newline" {
			ref := c.Args[len(c.Args)-1]
			if ref == "op://Dev/Good/key" {
				_, _ = c.Stdout().Write([]byte("good-value"))
				return nil
			}
			_, _ = c.Stderr().Write([]byte("could not find item"))
			return errors.New("exit status 1")
		}
		return errors.New("unexpected command")
	})

	provider := NewOnePasswordProvider(runner)
	provider.getenv = func(string) string { return "" }

	// Optional missing item succeeds with warning + resolved good item.
	res, err := provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
		{Name: "GOOD", Tool: "t1", Ref: "op://Dev/Good/key"},
		{Name: "OPT", Tool: "t2", Ref: "op://Dev/OptionalMissing/key", Optional: true},
	})
	if err != nil {
		t.Fatalf("expected optional missing to succeed, got %v", err)
	}
	if res.Values[CanonicalSecretKey("", "op://Dev/Good/key")] != "good-value" {
		t.Errorf("GOOD missing from result: %+v", res.Values)
	}
	if res.OptionalSkipped != 1 || len(res.Warnings) != 1 {
		t.Errorf("expected 1 optional skip & warning, got %+v", res)
	}

	// Required missing item fails with clear error while still resolving GOOD.
	res, err = provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
		{Name: "GOOD", Tool: "t1", Ref: "op://Dev/Good/key"},
		{Name: "REQ", Tool: "t2", Ref: "op://Dev/RequiredMissing/key", Optional: false},
	})
	if err == nil || !strings.Contains(err.Error(), "[t2] REQ") {
		t.Fatalf("expected error naming [t2] REQ, got %v", err)
	}
	if res.Values[CanonicalSecretKey("", "op://Dev/Good/key")] != "good-value" {
		t.Errorf("expected GOOD to still be populated, got %+v", res.Values)
	}
}

func TestOnePasswordProviderFatalErrorsAndGuards(t *testing.T) {
	t.Run("recursion guard", func(t *testing.T) {
		provider := NewOnePasswordProvider(execRunner.NewMockRunner())
		provider.getenv = func(k string) string {
			if k == resolvingEnvVar {
				return "1"
			}
			return ""
		}
		_, err := provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "A", Ref: "op://V/I/f"},
		})
		if err == nil || !strings.Contains(err.Error(), "recursive secret resolution detected") {
			t.Fatalf("expected recursion guard error, got %v", err)
		}
	})

	t.Run("missing binary short-circuits without op read retries", func(t *testing.T) {
		runner := execRunner.NewMockRunner()
		runner.RegisterFunc("op", func(*execRunner.MockCmd) error {
			return osexec.ErrNotFound
		})
		provider := NewOnePasswordProvider(runner)
		provider.getenv = func(string) string { return "" }
		_, err := provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "A", Ref: "op://V/I/f1"},
			{Name: "B", Ref: "op://V/I/f2"},
		})
		if err == nil || !strings.Contains(err.Error(), "not found in PATH") {
			t.Fatalf("expected not found error, got %v", err)
		}
		if len(runner.History) != 1 {
			t.Errorf("expected 1 call (no per-ref retries), got %d", len(runner.History))
		}
	})

	t.Run("auth failure short-circuits without op read retries", func(t *testing.T) {
		runner := execRunner.NewMockRunner()
		runner.RegisterFunc("op", func(c *execRunner.MockCmd) error {
			_, _ = c.Stderr().Write([]byte("[ERROR] You are not currently signed in. Please run `op signin`."))
			return errors.New("exit status 1")
		})
		provider := NewOnePasswordProvider(runner)
		provider.getenv = func(string) string { return "" }
		_, err := provider.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "A", Ref: "op://V/I/f1"},
			{Name: "B", Ref: "op://V/I/f2"},
		})
		if err == nil || !strings.Contains(err.Error(), "1Password authentication failed") {
			t.Fatalf("expected auth error, got %v", err)
		}
		if len(runner.History) != 1 {
			t.Errorf("expected 1 call (no Touch ID retry storm), got %d", len(runner.History))
		}
	})

	t.Run("service mode omits --account flag", func(t *testing.T) {
		runner := execRunner.NewMockRunner()
		tplPattern := regexp.MustCompile(`__DOTFILES_OP_([0-9a-f]+)_(\d+)_START__\{\{ ([^}]+) \}\}__DOTFILES_OP_[0-9a-f]+_\d+_END__`)
		runner.RegisterFunc("op", func(c *execRunner.MockCmd) error {
			for _, arg := range c.Args {
				if arg == "--account" {
					t.Errorf("unexpected --account flag in service mode: %v", c.Args)
				}
			}
			inBytes, _ := io.ReadAll(c.Stdin())
			rendered := tplPattern.ReplaceAllStringFunc(string(inBytes), func(m string) string {
				parts := tplPattern.FindStringSubmatch(m)
				return "__DOTFILES_OP_" + parts[1] + "_" + parts[2] + "_START__svc-val__DOTFILES_OP_" + parts[1] + "_" + parts[2] + "_END__"
			})
			_, _ = c.Stdout().Write([]byte(rendered))
			return nil
		})
		provider := NewOnePasswordProvider(runner)
		provider.getenv = func(k string) string {
			if k == "OP_SERVICE_ACCOUNT_TOKEN" {
				return "ops_123"
			}
			return ""
		}
		res, err := provider.Resolve(context.Background(), config.OnePasswordConfig{Account: "personal"}, []ResolveRequest{
			{Name: "K", Ref: "op://V/I/f", Account: "personal"},
		})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if res.Values[CanonicalSecretKey("personal", "op://V/I/f")] != "svc-val" {
			t.Errorf("unexpected result map: %+v", res.Values)
		}
	})

	t.Run("malformed inject output and nil runner / empty reqs", func(t *testing.T) {
		if _, err := parseInjectOutput("broken", "00", 1); err == nil {
			t.Error("expected missing start marker error")
		}
		if _, err := parseInjectOutput("__DOTFILES_OP_00_0_START__val", "00", 1); err == nil {
			t.Error("expected missing end marker error")
		}

		p := NewOnePasswordProvider(nil)
		if res, err := p.Resolve(context.Background(), config.OnePasswordConfig{}, nil); err != nil || len(res.Values) != 0 {
			t.Errorf("empty reqs = %+v, %v", res, err)
		}
		p.runner = nil
		if _, err := p.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{{Name: "A", Ref: "op://V/I/f"}}); err == nil {
			t.Error("expected nil runner error")
		}

		// Timeout error classifies as fatal without retries, even when runner wraps an exit error after ctx expiry.
		runner := execRunner.NewMockRunner()
		runner.RegisterFunc("op", func(*execRunner.MockCmd) error {
			return context.DeadlineExceeded
		})
		pTimeout := NewOnePasswordProvider(runner)
		pTimeout.getenv = func(string) string { return "" }
		if _, err := pTimeout.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "A", Ref: "op://V/I/f1"},
			{Name: "B", Ref: "op://V/I/f2"},
		}); err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Errorf("expected timeout error, got %v", err)
		} else if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected error to unwrap to context.DeadlineExceeded, got %v", err)
		}

		// Parent context expiry must short-circuit even if subprocess returns generic exit status 137.
		expCtx, expCancel := context.WithCancel(context.Background())
		expCancel()
		runnerCtx := execRunner.NewMockRunner()
		runnerCtx.RegisterFunc("op", func(*execRunner.MockCmd) error {
			return errors.New("signal: killed")
		})
		pExp := NewOnePasswordProvider(runnerCtx)
		pExp.getenv = func(string) string { return "" }
		if _, err := pExp.Resolve(expCtx, config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "A", Ref: "op://V/I/f1"},
			{Name: "B", Ref: "op://V/I/f2"},
		}); err == nil || len(runnerCtx.History) > 0 {
			t.Errorf("expected canceled parent ctx to abort before op fallback, err=%v calls=%d", err, len(runnerCtx.History))
		}

		// Item name containing "Authorization" must not trigger fatal auth classification or leak raw stderr.
		const opSentinel = "PRIVATE_DIAGNOSTIC_STDERR_SENTINEL"
		authNameRunner := execRunner.NewMockRunner()
		authNameRunner.RegisterFunc("op", func(c *execRunner.MockCmd) error {
			if c.Args[0] == "inject" {
				_, _ = c.Stderr().Write([]byte("[ERROR] could not find item op://Dev/Authorization Server/token " + opSentinel))
				return errors.New("exit status 1")
			}
			ref := c.Args[len(c.Args)-1]
			if ref == "op://Dev/Good/key" {
				_, _ = c.Stdout().Write([]byte("good"))
				return nil
			}
			_, _ = c.Stderr().Write([]byte("[ERROR] could not find item " + ref + " " + opSentinel))
			return errors.New("exit status 1")
		})
		pAuthName := NewOnePasswordProvider(authNameRunner)
		pAuthName.getenv = func(string) string { return "" }
		res, err := pAuthName.Resolve(context.Background(), config.OnePasswordConfig{}, []ResolveRequest{
			{Name: "GOOD", Tool: "t1", Ref: "op://Dev/Good/key"},
			{Name: "AUTH_ITEM", Tool: "t2", Ref: "op://Dev/Authorization Server/token"},
		})
		if err == nil || strings.Contains(err.Error(), opSentinel) {
			t.Fatalf("expected non-leaking error, got %v", err)
		}
		if res.Values[CanonicalSecretKey("", "op://Dev/Good/key")] != "good" {
			t.Fatalf("expected non-fatal fallback to resolve GOOD alongside Authorization item error, got %+v", res.Values)
		}

		// Stripping existing DOTFILES_RESOLVING_SECRETS from parent env in childEnv.
		pEnv := NewOnePasswordProvider(runner)
		pEnv.environ = func() []string { return []string{"FOO=bar", resolvingEnvVar + "=0"} }
		child := pEnv.childEnv(config.OnePasswordConfig{})
		count := 0
		for _, kv := range child {
			if strings.HasPrefix(kv, resolvingEnvVar+"=") {
				count++
				if kv != resolvingEnvVar+"=1" {
					t.Errorf("unexpected guard value: %q", kv)
				}
			}
		}
		if count != 1 {
			t.Errorf("expected 1 %s entry, got %d (%v)", resolvingEnvVar, count, child)
		}

		// AuthContextFingerprint & AuthModeLabel distinguish mode and credentials without leaking tokens.
		svcFP := AuthContextFingerprint(config.OnePasswordConfig{Mode: config.OnePasswordModeService}, func(k string) string {
			if k == "OP_SERVICE_ACCOUNT_TOKEN" {
				return "secret-token-123"
			}
			return ""
		})
		if !strings.HasPrefix(svcFP, "service:") || strings.Contains(svcFP, "secret-token-123") || svcFP == "service:none" {
			t.Errorf("unexpected service fingerprint: %q", svcFP)
		}
		if emptySvcFP := AuthContextFingerprint(config.OnePasswordConfig{Mode: config.OnePasswordModeService}, nil); emptySvcFP != "service:none" {
			t.Errorf("expected service:none, got %q", emptySvcFP)
		}
		connectFP := AuthContextFingerprint(config.OnePasswordConfig{Mode: config.OnePasswordModeConnect}, func(k string) string {
			switch k {
			case "OP_CONNECT_HOST":
				return "https://connect.example.com"
			case "OP_CONNECT_TOKEN":
				return "connect-tok"
			}
			return ""
		})
		if !strings.HasPrefix(connectFP, "connect:https://connect.example.com:") || strings.Contains(connectFP, "connect-tok") {
			t.Errorf("unexpected connect fingerprint: %q", connectFP)
		}
		if label := AuthModeLabel(config.OnePasswordConfig{}, func(string) string { return "" }); label != config.OnePasswordModeAccount {
			t.Errorf("AuthModeLabel = %q, want account", label)
		}

		// Direct classifyOnePasswordError cases for timeout/canceled/generic stderr.
		canceledParent, pCancel := context.WithCancel(context.Background())
		pCancel()
		if cErr := classifyOnePasswordError("op", canceledParent, context.Background(), errors.New("x"), "", nil); !errors.Is(cErr, context.Canceled) {
			t.Errorf("canceled parent classify = %v", cErr)
		}
		timedOutCtx, tCancel := context.WithTimeout(context.Background(), 0)
		defer tCancel()
		if tErr := classifyOnePasswordError("op", context.Background(), timedOutCtx, errors.New("x"), "", nil); !errors.Is(tErr, context.DeadlineExceeded) {
			t.Errorf("timeout classify = %v", tErr)
		}
		if gErr := classifyOnePasswordError("op", context.Background(), context.Background(), errors.New("raw err"), "opaque error", nil); gErr == nil || strings.Contains(gErr.Error(), "opaque error") {
			t.Errorf("generic classify leaked stderr: %v", gErr)
		}
		if acctFP := AuthContextFingerprint(config.OnePasswordConfig{Account: "my-acct"}, func(string) string { return "" }); acctFP != "account:"+shortDigest("my-acct")+":none:none" {
			t.Errorf("AuthContextFingerprint = %q", acctFP)
		}
		if ctxMsg := formatItemContext(&uniqueRefItem{tools: []string{"codex", "opencode"}, names: []string{"OPENAI_API_KEY"}}); ctxMsg != "[codex, opencode] OPENAI_API_KEY" {
			t.Errorf("formatItemContext = %q", ctxMsg)
		}
		if ctxMsg := formatItemContext(&uniqueRefItem{names: []string{"FOO"}}); ctxMsg != "FOO" {
			t.Errorf("formatItemContext(no tools) = %q", ctxMsg)
		}
	})
}

func TestOnePasswordAuthenticationContext(t *testing.T) {
	env := map[string]string{
		"OP_CONNECT_HOST":          "https://connect.example.com",
		"OP_CONNECT_TOKEN":         "connect-token",
		"OP_SERVICE_ACCOUNT_TOKEN": "service-token",
		"OP_ACCOUNT":               "personal",
	}
	getenv := func(key string) string { return env[key] }
	p := NewOnePasswordProvider(execRunner.NewMockRunner())
	p.getenv = getenv
	p.environ = func() []string {
		var entries []string
		for key, value := range env {
			entries = append(entries, key+"="+value)
		}
		return entries
	}
	for _, tt := range []struct {
		mode             string
		connect, service bool
	}{
		{config.OnePasswordModeAuto, true, false},
		{config.OnePasswordModeConnect, true, false},
		{config.OnePasswordModeService, false, true},
		{config.OnePasswordModeAccount, false, false},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			cfg := config.OnePasswordConfig{Mode: tt.mode}
			child := p.childEnv(cfg)
			if slices.Contains(child, "OP_CONNECT_HOST="+env["OP_CONNECT_HOST"]) != tt.connect ||
				slices.Contains(child, "OP_CONNECT_TOKEN="+env["OP_CONNECT_TOKEN"]) != tt.connect ||
				slices.Contains(child, "OP_SERVICE_ACCOUNT_TOKEN="+env["OP_SERVICE_ACCOUNT_TOKEN"]) != tt.service {
				t.Fatal("subprocess credentials do not match the selected mode")
			}
		})
	}

	auto := config.OnePasswordConfig{}
	connect := AuthContextFingerprint(auto, getenv)
	delete(env, "OP_CONNECT_HOST")
	delete(env, "OP_CONNECT_TOKEN")
	service := AuthContextFingerprint(auto, getenv)
	if !strings.HasPrefix(connect, "connect:") || !strings.HasPrefix(service, "service:") {
		t.Fatal("removing Connect credentials did not change the cache binding to the service account")
	}
	delete(env, "OP_SERVICE_ACCOUNT_TOKEN")
	for _, mode := range []string{config.OnePasswordModeService, config.OnePasswordModeConnect} {
		_, err := p.Resolve(context.Background(), config.OnePasswordConfig{Mode: mode}, []ResolveRequest{{Ref: "op://Vault/Item/field"}})
		if err == nil || !strings.Contains(err.Error(), "mode requires") {
			t.Fatalf("expected missing credentials error in %s mode, got %v", mode, err)
		}
	}
	personal := AuthContextFingerprint(auto, getenv)
	env["OP_ACCOUNT"] = "work"
	if personal == AuthContextFingerprint(auto, getenv) {
		t.Fatal("switching desktop accounts reused the cache binding")
	}
}
