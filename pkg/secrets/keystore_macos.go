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
	defaultSecurityPath    = "/usr/bin/security"
	macosKeychainTimeout   = 5 * time.Second
	errSecInteractionCode  = 36
	errSecItemNotFoundCode = 44
)

// MacOSKeychainStore stores the cache key in the macOS Login Keychain via
// `/usr/bin/security -i` (passing secrets strictly over stdin, never argv).
type MacOSKeychainStore struct {
	runner       execRunner.CommandRunner
	securityPath string
	service      string
	account      string
}

// NewMacOSKeychainStore creates a macOS Keychain KeyStore backed by runner.
func NewMacOSKeychainStore(runner execRunner.CommandRunner, service, account string) *MacOSKeychainStore {
	return &MacOSKeychainStore{
		runner:       runner,
		securityPath: defaultSecurityPath,
		service:      service,
		account:      account,
	}
}

func (m *MacOSKeychainStore) Name() string { return "macos-keychain" }

func (m *MacOSKeychainStore) validateLabels() error {
	if m.runner == nil {
		return fmt.Errorf("%w: command runner is nil", ErrKeyStoreUnavailable)
	}
	if strings.TrimSpace(m.service) == "" || strings.TrimSpace(m.account) == "" {
		return fmt.Errorf("keychain service and account must not be empty")
	}
	for _, s := range []string{m.service, m.account} {
		if strings.ContainsAny(s, " \t\r\n\"'\\") {
			return fmt.Errorf("keychain label %q contains unsupported whitespace or quote characters", s)
		}
	}
	return nil
}

func (m *MacOSKeychainStore) Get(ctx context.Context) ([]byte, error) {
	if err := m.validateLabels(); err != nil {
		return nil, err
	}
	tCtx, cancel := context.WithTimeout(ctx, macosKeychainTimeout)
	defer cancel()

	cmd := m.runner.CommandContext(tCtx, m.securityPath, "find-generic-password", "-s", m.service, "-a", m.account, "-w")
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(""))
	var stdout, stderr bytes.Buffer
	cmd.SetStdout(&stdout)
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return nil, classifyMacOSKeychainError(tCtx, err, stderr.String())
	}

	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return nil, ErrKeyNotFound
	}
	key, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decoding macOS keychain key: %w", err)
	}
	if len(key) != cacheKeySize {
		return nil, fmt.Errorf("unexpected macOS keychain key length %d, want %d", len(key), cacheKeySize)
	}
	return key, nil
}

func (m *MacOSKeychainStore) Set(ctx context.Context, key []byte) error {
	if err := m.validateLabels(); err != nil {
		return err
	}
	if len(key) != cacheKeySize {
		return fmt.Errorf("invalid cache key length %d, want %d", len(key), cacheKeySize)
	}
	encoded := base64.RawURLEncoding.EncodeToString(key)

	tCtx, cancel := context.WithTimeout(ctx, macosKeychainTimeout)
	defer cancel()

	cmd := m.runner.CommandContext(tCtx, m.securityPath, "-i")
	cmd.SetProcessGroup(true)
	cmdLine := fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", m.service, m.account, encoded)
	cmd.SetStdin(strings.NewReader(cmdLine))
	var stderr bytes.Buffer
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		return classifyMacOSKeychainError(tCtx, err, stderr.String())
	}
	if errText := strings.TrimSpace(stderr.String()); errText != "" && containsKeychainFailure(errText) {
		return classifyMacOSKeychainError(tCtx, errors.New("security stdin command error"), errText)
	}
	return nil
}

func (m *MacOSKeychainStore) Delete(ctx context.Context) error {
	if err := m.validateLabels(); err != nil {
		return err
	}
	tCtx, cancel := context.WithTimeout(ctx, macosKeychainTimeout)
	defer cancel()

	cmd := m.runner.CommandContext(tCtx, m.securityPath, "delete-generic-password", "-s", m.service, "-a", m.account)
	cmd.SetProcessGroup(true)
	cmd.SetStdin(strings.NewReader(""))
	var stderr bytes.Buffer
	cmd.SetStderr(&stderr)

	if err := cmd.Run(); err != nil {
		classified := classifyMacOSKeychainError(tCtx, err, stderr.String())
		if errors.Is(classified, ErrKeyNotFound) {
			return nil
		}
		return classified
	}
	return nil
}

func containsKeychainFailure(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "seckeychain") ||
		strings.Contains(lower, "user interaction is not allowed") ||
		strings.Contains(lower, "error:")
}

// classifyMacOSKeychainError maps security CLI failures to fixed safe error categories
// without exposing raw stderr output.
func classifyMacOSKeychainError(tCtx context.Context, err error, stderr string) error {
	if ctxErr := tCtx.Err(); ctxErr != nil {
		return fmt.Errorf("macOS keychain error: command %w", ctxErr)
	}

	lower := strings.ToLower(stderr + " " + err.Error())

	var exitErr *osexec.ExitError
	exitCode := -1
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}

	switch {
	case errors.Is(err, osexec.ErrNotFound) || strings.Contains(lower, "executable file not found") || strings.Contains(lower, "no such file or directory"):
		return fmt.Errorf("%w: macOS security binary not found", ErrKeyStoreUnavailable)
	case exitCode == errSecInteractionCode || strings.Contains(lower, "user interaction is not allowed"):
		return fmt.Errorf("%w: macOS login keychain is locked (run `security unlock-keychain` or `dotfiles secrets sync`)", ErrKeyStoreLocked)
	case exitCode == errSecItemNotFoundCode || strings.Contains(lower, "could not be found"):
		return ErrKeyNotFound
	default:
		if exitCode >= 0 {
			return fmt.Errorf("macOS keychain error: command failed (exit %d)", exitCode)
		}
		return fmt.Errorf("macOS keychain error: command failed")
	}
}
