package secrets

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"sort"
	"strings"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
)

const resolvingEnvVar = "DOTFILES_RESOLVING_SECRETS"

// ResolveRequest identifies one secret reference to resolve from 1Password.
type ResolveRequest struct {
	Name     string
	Tool     string
	Ref      string
	Account  string
	Optional bool
}

// ResolveResult contains resolved secret values keyed by CanonicalSecretKey(account, ref),
// along with non-fatal optional-secret warnings and skip count.
type ResolveResult struct {
	Values          map[string]string
	Warnings        []string
	OptionalSkipped int
}

// ProviderStatus describes the detected CLI availability and authentication mode.
type ProviderStatus struct {
	Command        string `json:"command"`
	Available      bool   `json:"available"`
	Executable     string `json:"executable,omitempty"`
	ConfiguredMode string `json:"configuredMode"`
	EffectiveMode  string `json:"effectiveMode"`
}

// Provider resolves 1Password secret references.
type Provider interface {
	Resolve(ctx context.Context, cfg config.OnePasswordConfig, reqs []ResolveRequest) (ResolveResult, error)
	Inspect(cfg config.OnePasswordConfig) ProviderStatus
}

// OnePasswordProvider resolves secrets using the 1Password CLI (`op`) via pkg/exec.CommandRunner.
type OnePasswordProvider struct {
	runner   execRunner.CommandRunner
	getenv   func(string) string
	environ  func() []string
	lookPath func(string) (string, error)
}

// NewOnePasswordProvider creates a OnePasswordProvider backed by runner.
func NewOnePasswordProvider(runner execRunner.CommandRunner) *OnePasswordProvider {
	if runner == nil {
		runner = execRunner.NewOSRunner()
	}
	return &OnePasswordProvider{
		runner:   runner,
		getenv:   os.Getenv,
		environ:  os.Environ,
		lookPath: osexec.LookPath,
	}
}

// trimASCIIWhitespace trims only the 6 ASCII whitespace bytes so Go, POSIX shells
// (under any locale including LC_ALL=C), and PowerShell classify auth tokens identically.
func trimASCIIWhitespace(s string) string {
	return strings.Trim(s, " \t\r\n\v\f")
}

// EffectiveMode determines the authentication mode used for op CLI calls.
func EffectiveMode(cfg config.OnePasswordConfig, getenv func(string) string) string {
	mode := cfg.EffectiveMode()
	if mode != config.OnePasswordModeAuto {
		return mode
	}
	if getenv != nil {
		if trimASCIIWhitespace(getenv("OP_CONNECT_HOST")) != "" && trimASCIIWhitespace(getenv("OP_CONNECT_TOKEN")) != "" {
			return config.OnePasswordModeConnect
		}
		if trimASCIIWhitespace(getenv("OP_SERVICE_ACCOUNT_TOKEN")) != "" {
			return config.OnePasswordModeService
		}
	}
	return config.OnePasswordModeAccount
}

// AuthModeLabel returns the active 1Password mode label ("account", "service", or "connect").
func AuthModeLabel(cfg config.OnePasswordConfig, getenv func(string) string) string {
	return EffectiveMode(cfg, getenv)
}

// AuthContextFingerprint returns a deterministic non-secret identifier binding cache entries
// to the active authentication mode, Connect host, or service/connect token digest.
func AuthContextFingerprint(cfg config.OnePasswordConfig, getenv func(string) string) string {
	mode := EffectiveMode(cfg, getenv)
	switch mode {
	case config.OnePasswordModeService:
		var tok string
		if getenv != nil {
			tok = getenv("OP_SERVICE_ACCOUNT_TOKEN")
		}
		return "service:" + shortDigest(tok)
	case config.OnePasswordModeConnect:
		var host, tok string
		if getenv != nil {
			host = getenv("OP_CONNECT_HOST")
			tok = getenv("OP_CONNECT_TOKEN")
		}
		return "connect:" + host + ":" + shortDigest(tok)
	default:
		account := cfg.Account
		var configDir, session string
		if getenv != nil {
			if account == "" {
				account = getenv("OP_ACCOUNT")
			}
			configDir = getenv("OP_CONFIG_DIR")
			session = getenv("OP_SESSION")
		}
		return "account:" + shortDigest(account) + ":" + shortDigest(configDir) + ":" + shortDigest(session)
	}
}

func shortDigest(secret string) string {
	if secret == "" {
		return "none"
	}
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:8])
}

func (p *OnePasswordProvider) Inspect(cfg config.OnePasswordConfig) ProviderStatus {
	cmdName := cfg.EffectiveCommand()
	status := ProviderStatus{
		Command:        cmdName,
		ConfiguredMode: cfg.EffectiveMode(),
		EffectiveMode:  EffectiveMode(cfg, p.getenv),
	}
	if p.lookPath != nil {
		if exe, err := p.lookPath(cmdName); err == nil {
			status.Available = true
			status.Executable = exe
		}
	}
	return status
}

type uniqueRefItem struct {
	key      string
	account  string
	ref      string
	optional bool
	names    []string
	tools    []string
}

func (p *OnePasswordProvider) Resolve(ctx context.Context, cfg config.OnePasswordConfig, reqs []ResolveRequest) (ResolveResult, error) {
	result := ResolveResult{
		Values: make(map[string]string),
	}
	if len(reqs) == 0 {
		return result, nil
	}
	if p.runner == nil {
		return result, fmt.Errorf("command runner is nil")
	}
	if p.getenv != nil && p.getenv(resolvingEnvVar) == "1" {
		return result, fmt.Errorf("recursive secret resolution detected (%s=1); ensure the `op` tool itself does not depend on 1Password-backed shell environment variables", resolvingEnvVar)
	}

	effMode := EffectiveMode(cfg, p.getenv)
	if p.getenv != nil {
		switch effMode {
		case config.OnePasswordModeService:
			if trimASCIIWhitespace(p.getenv("OP_SERVICE_ACCOUNT_TOKEN")) == "" {
				return result, fmt.Errorf("1Password service mode requires OP_SERVICE_ACCOUNT_TOKEN")
			}
		case config.OnePasswordModeConnect:
			if trimASCIIWhitespace(p.getenv("OP_CONNECT_HOST")) == "" || trimASCIIWhitespace(p.getenv("OP_CONNECT_TOKEN")) == "" {
				return result, fmt.Errorf("1Password Connect mode requires OP_CONNECT_HOST and OP_CONNECT_TOKEN")
			}
		}
	}

	byCacheKey := make(map[string]*uniqueRefItem)
	order := make([]string, 0, len(reqs))
	declaredRefs := make([]string, 0, len(reqs))
	for _, r := range reqs {
		cacheAccount := EffectiveRefAccount(cfg, r.Account)
		cliAccount := cacheAccount
		if effMode == config.OnePasswordModeService || effMode == config.OnePasswordModeConnect {
			cliAccount = ""
		}
		k := CanonicalSecretKey(cacheAccount, r.Ref)
		if existing, ok := byCacheKey[k]; ok {
			existing.optional = existing.optional && r.Optional
			existing.names = append(existing.names, r.Name)
			if r.Tool != "" {
				existing.tools = appendUniqueSorted(existing.tools, r.Tool)
			}
			continue
		}
		var tools []string
		if r.Tool != "" {
			tools = []string{r.Tool}
		}
		byCacheKey[k] = &uniqueRefItem{
			key:      k,
			account:  cliAccount,
			ref:      r.Ref,
			optional: r.Optional,
			names:    []string{r.Name},
			tools:    tools,
		}
		order = append(order, k)
		declaredRefs = append(declaredRefs, r.Ref)
	}

	// Group by CLI --account flag so we run one batched `op inject` per account.
	groups := make(map[string][]*uniqueRefItem)
	var accounts []string
	for _, k := range order {
		item := byCacheKey[k]
		if _, seen := groups[item.account]; !seen {
			accounts = append(accounts, item.account)
		}
		groups[item.account] = append(groups[item.account], item)
	}
	sort.Strings(accounts)

	var errs []error
	for _, acct := range accounts {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = append(errs, fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q canceled: %w", cfg.EffectiveCommand(), ctxErr)})
			return result, errors.Join(errs...)
		}
		items := groups[acct]
		if err := p.resolveGroupBatch(ctx, cfg, acct, items, declaredRefs, &result); err != nil {
			if isFatalOnePasswordError(err) || ctx.Err() != nil {
				errs = append(errs, err)
				return result, errors.Join(errs...)
			}
			// Batch `op inject` is all-or-nothing; fall back on non-auth errors to isolate
			// which specific variable/tool failed while keeping all remaining secrets.
			for _, item := range items {
				if ctxErr := ctx.Err(); ctxErr != nil {
					errs = append(errs, fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q canceled: %w", cfg.EffectiveCommand(), ctxErr)})
					return result, errors.Join(errs...)
				}
				val, readErr := p.readSingle(ctx, cfg, acct, item.ref, declaredRefs)
				if readErr != nil {
					if isFatalOnePasswordError(readErr) || ctx.Err() != nil {
						errs = append(errs, readErr)
						return result, errors.Join(errs...)
					}
					if item.optional {
						result.OptionalSkipped++
						result.Warnings = append(result.Warnings, fmt.Sprintf("optional secret %s (%s): %v", strings.Join(item.names, ","), item.ref, readErr))
						continue
					}
					errs = append(errs, fmt.Errorf("%s (%s): %w", formatItemContext(item), item.ref, readErr))
					continue
				}
				result.Values[item.key] = val
			}
		}
	}

	if len(errs) > 0 {
		return result, errors.Join(errs...)
	}
	return result, nil
}

func appendUniqueSorted(items []string, val string) []string {
	for _, existing := range items {
		if existing == val {
			return items
		}
	}
	items = append(items, val)
	sort.Strings(items)
	return items
}

func formatItemContext(item *uniqueRefItem) string {
	names := strings.Join(item.names, ", ")
	if len(item.tools) == 0 {
		return names
	}
	return fmt.Sprintf("[%s] %s", strings.Join(item.tools, ", "), names)
}

func (p *OnePasswordProvider) childEnv(cfg config.OnePasswordConfig) []string {
	mode := EffectiveMode(cfg, p.getenv)
	var env []string
	if p.environ != nil {
		for _, kv := range p.environ() {
			key, _, _ := strings.Cut(kv, "=")
			switch strings.ToUpper(key) {
			case resolvingEnvVar:
				continue
			case "OP_SERVICE_ACCOUNT_TOKEN":
				if mode != config.OnePasswordModeService {
					continue
				}
			case "OP_CONNECT_HOST", "OP_CONNECT_TOKEN":
				if mode != config.OnePasswordModeConnect {
					continue
				}
			}
			env = append(env, kv)
		}
	}
	return append(env, resolvingEnvVar+"=1")
}

func (p *OnePasswordProvider) resolveGroupBatch(ctx context.Context, cfg config.OnePasswordConfig, account string, items []*uniqueRefItem, declaredRefs []string, result *ResolveResult) error {
	var nonceBytes [16]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return fmt.Errorf("generating batch delimiter nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes[:])

	var templateBuf strings.Builder
	for i, item := range items {
		fmt.Fprintf(&templateBuf, "__DOTFILES_OP_%s_%d_START__{{ %s }}__DOTFILES_OP_%s_%d_END__\n", nonce, i, item.ref, nonce, i)
	}

	args := []string{"inject"}
	if account != "" {
		args = append(args, "--account", account)
	}

	tCtx, cancel := context.WithTimeout(ctx, cfg.EffectiveTimeout())
	defer cancel()

	cmd := p.runner.CommandContext(tCtx, cfg.EffectiveCommand(), args...)
	cmd.SetProcessGroup(true)
	cmd.SetEnv(p.childEnv(cfg))
	cmd.SetStdin(strings.NewReader(templateBuf.String()))

	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return classifyOnePasswordError(cfg.EffectiveCommand(), ctx, tCtx, err, stderr.String(), declaredRefs)
	}

	parsed, err := parseInjectOutput(stdout.String(), nonce, len(items))
	if err != nil {
		return err
	}
	for i, item := range items {
		result.Values[item.key] = parsed[i]
	}
	return nil
}

func parseInjectOutput(out, nonce string, count int) ([]string, error) {
	values := make([]string, count)
	cursor := 0
	for i := 0; i < count; i++ {
		startMarker := fmt.Sprintf("__DOTFILES_OP_%s_%d_START__", nonce, i)
		endMarker := fmt.Sprintf("__DOTFILES_OP_%s_%d_END__", nonce, i)

		startRel := strings.Index(out[cursor:], startMarker)
		if startRel < 0 {
			return nil, fmt.Errorf("unexpected op inject output: missing start delimiter for item %d", i)
		}
		valStart := cursor + startRel + len(startMarker)

		endRel := strings.Index(out[valStart:], endMarker)
		if endRel < 0 {
			return nil, fmt.Errorf("unexpected op inject output: missing end delimiter for item %d", i)
		}
		valEnd := valStart + endRel
		values[i] = out[valStart:valEnd]
		cursor = valEnd + len(endMarker)
	}
	return values, nil
}

func (p *OnePasswordProvider) readSingle(ctx context.Context, cfg config.OnePasswordConfig, account, ref string, declaredRefs []string) (string, error) {
	args := []string{"read", "--no-newline"}
	if account != "" {
		args = append(args, "--account", account)
	}
	args = append(args, ref)

	tCtx, cancel := context.WithTimeout(ctx, cfg.EffectiveTimeout())
	defer cancel()

	cmd := p.runner.CommandContext(tCtx, cfg.EffectiveCommand(), args...)
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(""))
	cmd.SetEnv(p.childEnv(cfg))

	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return "", classifyOnePasswordError(cfg.EffectiveCommand(), ctx, tCtx, err, stderr.String(), declaredRefs)
	}
	return stdout.String(), nil
}

type fatalOnePasswordError struct {
	err error
}

func (e fatalOnePasswordError) Error() string { return e.err.Error() }
func (e fatalOnePasswordError) Unwrap() error { return e.err }

func isFatalOnePasswordError(err error) bool {
	var fe fatalOnePasswordError
	return errors.As(err, &fe)
}

// classifyOnePasswordError inspects context state and scrubbed op stderr using fixed safe
// error categories so raw op diagnostics or vault item names cannot cause false positives or leaks.
func classifyOnePasswordError(command string, parentCtx, timeoutCtx context.Context, err error, stderr string, declaredRefs []string) error {
	if parentCtx != nil && parentCtx.Err() != nil {
		return fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q canceled: %w", command, parentCtx.Err())}
	}
	if timeoutCtx != nil && timeoutCtx.Err() != nil {
		return fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q timed out: %w", command, timeoutCtx.Err())}
	}
	if errors.Is(err, context.Canceled) {
		return fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q canceled: %w", command, err)}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q timed out: %w", command, err)}
	}

	errLower := strings.ToLower(err.Error())
	if errors.Is(err, osexec.ErrNotFound) || strings.Contains(errLower, "executable file not found") {
		return fatalOnePasswordError{err: fmt.Errorf("1Password CLI %q not found in PATH: %w", command, osexec.ErrNotFound)}
	}

	sanitized := stderr
	for _, ref := range declaredRefs {
		if ref != "" {
			sanitized = strings.ReplaceAll(sanitized, ref, "<ref>")
		}
	}
	lower := strings.ToLower(sanitized)

	fatalHints := []string{
		"not currently signed in",
		"session expired",
		"please sign in",
		"could not connect to 1password",
		"account is locked",
		"authorization failed",
		"unauthorized",
		"service account token is invalid",
		"invalid service account token",
		"service account token is missing",
		"connect host unreachable",
		"invalid connect token",
		"cannot prompt in non-interactive",
		"user canceled",
		"user cancelled",
		"prompt dismissed",
		"authentication dismissed",
		"touch id",
		"biometric",
	}
	for _, hint := range fatalHints {
		if strings.Contains(lower, hint) {
			return fatalOnePasswordError{err: fmt.Errorf("1Password authentication failed for CLI %q (%s)", command, hint)}
		}
	}

	if strings.Contains(lower, "could not find") || strings.Contains(lower, "isn't an item") || strings.Contains(lower, "is not a valid") || strings.Contains(lower, "doesn't exist") {
		return fmt.Errorf("1Password CLI %q could not resolve secret reference (item, vault, or field not found)", command)
	}

	var exitErr *osexec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("1Password CLI %q command failed (exit %d)", command, exitErr.ExitCode())
	}
	return fmt.Errorf("1Password CLI %q command failed", command)
}
