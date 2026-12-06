package main

import (
	"fmt"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
	"github.com/alexgorbatchev/dotfiles/pkg/vm"
	"github.com/spf13/cobra"
)

var secretsClearCmd = &cobra.Command{
	Use:     "clear",
	Aliases: []string{"lock"},
	Args:    cobra.NoArgs,
	Short:   "Remove the encrypted secret cache and keyring encryption key",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := withSecretSignalCancel(cmd.Context())
		defer cancel()
		services, err := BootstrapServices(ctx, cfgFile, vm.WithProjectOnly())
		if err != nil {
			return err
		}
		defer services.Close()

		log := GetLogger("secrets-clear", cmd.ErrOrStderr())
		if config.IsDryRunEnabled(ctx) {
			log.Info(logger.Message("Dry run: secret cache clear skipped"))
			return nil
		}

		generatedDir := services.ProjectConfig.Paths.GeneratedDir
		mgr := newSecretManager(services.InMemory, services.FS, services.Runner, generatedDir, log)
		cachePath := secrets.CachePath(generatedDir)
		if err := mgr.Cache.Clear(ctx, cachePath); err != nil {
			return fmt.Errorf("clearing encrypted secret cache: %w", err)
		}
		log.Info(logger.Message(fmt.Sprintf("Cleared encrypted secret cache (backend: %s).", mgr.Cache.KeyStoreName())))
		return nil
	},
}
