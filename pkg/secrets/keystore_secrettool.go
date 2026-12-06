package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	osexec "os/exec"
	"strings"
	"time"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
)

const (
	defaultSecretToolCommand = "secret-tool"
	secretToolTimeout        = 3 * time.Second
)

// SecretToolStore persists the cache key using the Freedesktop `secret-tool` CLI
// (backed by GNOME Keyring / KWallet over D-Bus).
type SecretToolStore struct {
	runner  execRunner.CommandRunner
	command string
	service string
	account string
}

// NewSecretToolStore creates a Secret Service KeyStore via secret-tool.
func NewSecretToolStore(runner execRunner.CommandRunner, service, account string) *SecretToolStore {
	return &SecretToolStore{
		runner:  runner,
		command: defaultSecretToolCommand,
		service: service,
		account: account,
	}
}

func (s *SecretToolStore) Name() string { return "secret-tool" }

func (s *SecretToolStore) Get(ctx context.Context) ([]byte, error) {
	if s.runner == nil {
		return nil, fmt.Errorf("%w: command runner is nil", ErrKeyStoreUnavailable)
	}
	tCtx, cancel := context.WithTimeout(ctx, secretToolTimeout)
	defer cancel()

	cmd := s.runner.CommandContext(tCtx, s.command, "lookup", "service", s.service, "account", s.account)
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(""))
	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return nil, classifySecretToolError(tCtx, err, stderr.String(), true)
	}

	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return nil, ErrKeyNotFound
	}
	key, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding secret-tool key: %w", err)
	}
	if len(key) != cacheKeySize {
		return nil, fmt.Errorf("unexpected secret-tool key length %d, want %d", len(key), cacheKeySize)
	}
	return key, nil
}

func (s *SecretToolStore) Set(ctx context.Context, key []byte) error {
	if s.runner == nil {
		return fmt.Errorf("%w: command runner is nil", ErrKeyStoreUnavailable)
	}
	if len(key) != cacheKeySize {
		return fmt.Errorf("invalid cache key length %d, want %d", len(key), cacheKeySize)
	}
	encoded := base64.RawURLEncoding.EncodeToString(key)

	tCtx, cancel := context.WithTimeout(ctx, secretToolTimeout)
	defer cancel()

	cmd := s.runner.CommandContext(tCtx, s.command, "store", "--label=dotfiles-secrets", "service", s.service, "account", s.account)
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(encoded))
	var stderr bytes.Buffer
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return classifySecretToolError(tCtx, err, stderr.String(), false)
	}
	return nil
}

func (s *SecretToolStore) Delete(ctx context.Context) error {
	if s.runner == nil {
		return fmt.Errorf("%w: command runner is nil", ErrKeyStoreUnavailable)
	}
	tCtx, cancel := context.WithTimeout(ctx, secretToolTimeout)
	defer cancel()

	cmd := s.runner.CommandContext(tCtx, s.command, "clear", "service", s.service, "account", s.account)
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(""))
	var stderr bytes.Buffer
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		classified := classifySecretToolError(tCtx, err, stderr.String(), false)
		if errors.Is(classified, ErrKeyNotFound) {
			return nil
		}
		return classified
	}
	return nil
}

// classifySecretToolError maps secret-tool failures to fixed safe error categories
// without exposing raw stderr output.
func classifySecretToolError(tCtx context.Context, err error, stderr string, isLookup bool) error {
	if ctxErr := tCtx.Err(); ctxErr != nil {
		return fmt.Errorf("secret-tool error: command %w", ctxErr)
	}

	lower := strings.ToLower(stderr + " " + err.Error())

	var exitErr *osexec.ExitError
	exitCode := -1
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}

	switch {
	case errors.Is(err, osexec.ErrNotFound) ||
		strings.Contains(lower, "executable file not found") ||
		strings.Contains(lower, "dbus") ||
		strings.Contains(lower, "org.freedesktop") ||
		strings.Contains(lower, "cannot autolaunch") ||
		strings.Contains(lower, "secret service") ||
		strings.Contains(lower, "connection refused") ||
		strings.Contains(lower, "failed to execute child process"):
		return fmt.Errorf("%w: secret-tool service unavailable", ErrKeyStoreUnavailable)
	case strings.Contains(lower, "locked") || strings.Contains(lower, "prompt dismissed") || strings.Contains(lower, "dismissed"):
		return fmt.Errorf("%w: secret-tool keyring locked or prompt dismissed", ErrKeyStoreLocked)
	case isLookup && strings.TrimSpace(stderr) == "":
		// `secret-tool lookup` exits 1 with no stderr when the attribute set is simply absent.
		return ErrKeyNotFound
	default:
		if exitCode >= 0 {
			return fmt.Errorf("secret-tool error: command failed (exit %d)", exitCode)
		}
		return fmt.Errorf("secret-tool error: command failed")
	}
}
