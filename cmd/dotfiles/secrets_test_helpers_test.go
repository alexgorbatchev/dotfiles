package main

import (
	"os"
	"sync"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
)

var (
	devTestKeyStoresMu sync.Mutex
	devTestKeyStores   = make(map[string]*secrets.MemoryKeyStore)
)

func init() {
	secretsKeyStoreFactory = testDefaultSecretsKeyStore
	secretsDefaultRunner = func() execRunner.CommandRunner {
		if os.Getenv("DOTFILES_E2E_USE_REAL_INSTALLERS") != "true" {
			return execRunner.NewMockRunner()
		}
		return execRunner.NewOSRunner()
	}
	secretsManifestInMemory = func() bool {
		return dryRun || os.Getenv("DOTFILES_E2E_TEST") != "true"
	}
}

func testDefaultSecretsKeyStore(inMemory bool, runner execRunner.CommandRunner, generatedDir string) secrets.KeyStore {
	if inMemory {
		return secrets.NewMemoryKeyStore()
	}
	// Never touch the host OS keyring during in-process `go test` runs unless explicitly opted in.
	if os.Getenv("DOTFILES_E2E_USE_REAL_KEYSTORE") != "true" {
		account := secrets.KeyStoreAccount(generatedDir)
		devTestKeyStoresMu.Lock()
		defer devTestKeyStoresMu.Unlock()
		ks, ok := devTestKeyStores[account]
		if !ok {
			ks = secrets.NewMemoryKeyStore()
			devTestKeyStores[account] = ks
		}
		return ks
	}
	return defaultSecretsKeyStore(inMemory, runner, generatedDir)
}
