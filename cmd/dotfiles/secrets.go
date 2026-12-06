package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
	"github.com/alexgorbatchev/dotfiles/pkg/vm"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

var secretsCmd = &cobra.Command{
	Use:   "secrets",
	Short: "Manage 1Password-backed shell environment secrets",
}

func init() {
	secretsCmd.AddCommand(secretsEnvCmd)
	secretsCmd.AddCommand(secretsSyncCmd)
	secretsCmd.AddCommand(secretsLoadCmd)
	secretsCmd.AddCommand(secretsClearCmd)
	secretsCmd.AddCommand(secretsStatusCmd)
	rootCmd.AddCommand(secretsCmd)
}

var (
	secretsKeyStoreFactory  = defaultSecretsKeyStore
	secretsProviderFactory  = func(runner execRunner.CommandRunner) secrets.Provider { return secrets.NewOnePasswordProvider(runner) }
	secretsRunnerFactory    func() execRunner.CommandRunner
	secretsDefaultRunner    = execRunner.NewOSRunner
	secretsManifestInMemory = func() bool { return dryRun }
	secretsInteractiveCheck = defaultSecretsInteractive
	secretsGetenv           = os.Getenv
	secretsNow              = time.Now
)

func withSecretSignalCancel(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

func defaultSecretsInteractive() bool {
	fd := os.Stdin.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func effectiveSecretsRunner(servicesRunner execRunner.CommandRunner) execRunner.CommandRunner {
	if secretsRunnerFactory != nil {
		return secretsRunnerFactory()
	}
	if servicesRunner != nil {
		return servicesRunner
	}
	return secretsDefaultRunner()
}

func defaultSecretsKeyStore(inMemory bool, runner execRunner.CommandRunner, generatedDir string) secrets.KeyStore {
	if inMemory {
		return secrets.NewMemoryKeyStore()
	}
	return secrets.NewDefaultKeyStore(secrets.KeyStoreOptions{
		Runner:       runner,
		GeneratedDir: generatedDir,
	})
}

func newSecretManager(inMemory bool, fsys fs.FS, runner execRunner.CommandRunner, generatedDir string, log *logger.Logger) *secrets.Manager {
	effRunner := effectiveSecretsRunner(runner)
	keyStore := secretsKeyStoreFactory(inMemory, effRunner, generatedDir)
	return &secrets.Manager{
		Provider:    secretsProviderFactory(effRunner),
		Cache:       secrets.NewEncryptedCache(fsys, keyStore, generatedDir),
		Interactive: secretsInteractiveCheck(),
		Getenv:      secretsGetenv,
		Now:         secretsNow,
		Logger:      log,
	}
}

func detectSecretShell(flagVal string) (string, error) {
	if trimmed := strings.ToLower(strings.TrimSpace(flagVal)); trimmed != "" {
		switch trimmed {
		case "zsh", "bash", "powershell":
			return trimmed, nil
		case "pwsh":
			return "powershell", nil
		default:
			return "", fmt.Errorf("unsupported shell %q: supported shells are zsh, bash, powershell", flagVal)
		}
	}

	if shellEnv := strings.TrimSpace(secretsGetenv("SHELL")); shellEnv != "" {
		base := strings.ToLower(filepath.Base(shellEnv))
		switch base {
		case "zsh", "bash":
			return base, nil
		case "pwsh", "powershell":
			return "powershell", nil
		}
	}
	if secretsGetenv("PSModulePath") != "" {
		return "powershell", nil
	}
	return "", fmt.Errorf("could not detect target shell from $SHELL; pass --shell (zsh, bash, powershell)")
}

type secretManifestContext struct {
	manifest *secrets.Manifest
	fs       fs.FS
	runner   execRunner.CommandRunner
	inMemory bool
	closeFn  func()
}

func (c *secretManifestContext) Close() {
	if c != nil && c.closeFn != nil {
		c.closeFn()
	}
}

// resolveSecretManifest loads the secret manifest using either the fast --manifest path
// (skipping TypeScript/Goja bootstrap and SQLite entirely) or config discovery.
func resolveSecretManifest(ctx context.Context, manifestFlag string, log *logger.Logger) (*secretManifestContext, error) {
	if manifestFlag != "" {
		inMemory := secretsManifestInMemory()
		var fsys fs.FS
		if inMemory {
			fsys = fs.NewDryRunFS()
		} else {
			fsys = fs.NewOSFS()
		}
		runner := effectiveSecretsRunner(nil)
		manifest, err := secrets.ReadManifest(fsys, manifestFlag)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if log != nil {
					log.Debug(logger.Message(fmt.Sprintf("No secrets manifest at %s; skipping", manifestFlag)))
				}
				return &secretManifestContext{fs: fsys, runner: runner, inMemory: inMemory}, nil
			}
			return nil, err
		}
		return &secretManifestContext{manifest: manifest, fs: fsys, runner: runner, inMemory: inMemory}, nil
	}

	services, err := BootstrapServices(ctx, cfgFile, vm.WithProjectOnly())
	if err != nil {
		return nil, err
	}
	closeFn := func() { _ = services.Close() }

	manifestPath := secrets.ManifestPath(services.ProjectConfig.Paths.GeneratedDir)
	manifest, err := secrets.ReadManifest(services.FS, manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if log != nil {
				log.Info(logger.Message("No secrets manifest found; run \"dotfiles generate\" first"))
			}
			return &secretManifestContext{
				fs:       services.FS,
				runner:   services.Runner,
				inMemory: services.InMemory,
				closeFn:  closeFn,
			}, nil
		}
		closeFn()
		return nil, err
	}
	return &secretManifestContext{
		manifest: manifest,
		fs:       services.FS,
		runner:   services.Runner,
		inMemory: services.InMemory,
		closeFn:  closeFn,
	}, nil
}
