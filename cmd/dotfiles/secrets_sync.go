package main

import (
	"fmt"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/logger"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
	"github.com/spf13/cobra"
)

var secretsSyncCmd = &cobra.Command{
	Use:   "sync",
	Args:  cobra.NoArgs,
	Short: "Fetch declared 1Password secrets and update the encrypted local cache",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := withSecretSignalCancel(cmd.Context())
		defer cancel()
		services, err := BootstrapServices(ctx, cfgFile)
		if err != nil {
			return err
		}
		defer services.Close()

		log := GetLogger("secrets-sync", cmd.ErrOrStderr())
		manifest, err := secrets.BuildManifest(services.ToolConfigs, services.ProjectConfig)
		if err != nil {
			return fmt.Errorf("building secrets manifest: %w", err)
		}

		manifestPath := secrets.ManifestPath(manifest.GeneratedDir)
		if !manifest.HasSecrets() {
			if !config.IsDryRunEnabled(ctx) {
				if err := secrets.RemoveManifest(services.FS, manifestPath); err != nil {
					log.Warn(logger.Message(fmt.Sprintf("Could not remove stale secrets manifest: %v", err)))
				}
			}
			log.Info(logger.Message("No 1Password secrets declared in configuration."))
			return nil
		}

		if config.IsDryRunEnabled(ctx) {
			log.Info(logger.Message(fmt.Sprintf("Dry run: would sync %d secret(s) from 1Password into encrypted cache", countUniqueManifestSecrets(manifest))))
			return nil
		}

		if err := secrets.WriteManifest(services.FS, manifestPath, manifest); err != nil {
			return fmt.Errorf("writing secrets manifest: %w", err)
		}

		mgr := newSecretManager(services.InMemory, services.FS, services.Runner, manifest.GeneratedDir, log)
		summary, err := mgr.Sync(ctx, manifest)
		if err != nil {
			return err
		}

		var cacheMsg string
		switch {
		case !manifest.Secrets.Cache.IsEnabled():
			cacheMsg = "cache disabled"
		case summary.CacheSaved:
			cacheMsg = fmt.Sprintf("cache saved (%s)", summary.CacheBackend)
		default:
			cacheMsg = fmt.Sprintf("cache not saved (%s)", summary.CacheBackend)
		}
		log.Info(logger.Message(fmt.Sprintf("Synced %d secret(s) (%s, %d optional skipped)", summary.Resolved, cacheMsg, summary.OptionalSkipped)))
		return nil
	},
}

func countUniqueManifestSecrets(m *secrets.Manifest) int {
	if m == nil {
		return 0
	}
	seen := make(map[string]struct{})
	for _, sm := range m.Shells {
		for _, v := range sm.Vars {
			key := secrets.CanonicalSecretKey(secrets.EffectiveRefAccount(m.Secrets.OnePassword, v.Account), v.Ref)
			seen[key] = struct{}{}
		}
	}
	return len(seen)
}
