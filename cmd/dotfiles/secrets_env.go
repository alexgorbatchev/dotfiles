package main

import (
	"io"

	"github.com/spf13/cobra"
)

var (
	secretsEnvShell    string
	secretsEnvManifest string
	secretsEnvRefresh  bool
)

var secretsEnvCmd = &cobra.Command{
	Use:   "env",
	Args:  cobra.NoArgs,
	Short: "Print shell export statements for declared 1Password secrets",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := withSecretSignalCancel(cmd.Context())
		defer cancel()

		sh, err := detectSecretShell(secretsEnvShell)
		if err != nil {
			return err
		}

		log := GetLogger("secrets-env", cmd.ErrOrStderr())
		mc, err := resolveSecretManifest(ctx, secretsEnvManifest, log)
		if err != nil {
			return err
		}
		defer mc.Close()

		if mc.manifest == nil || !mc.manifest.HasShell(sh) {
			return nil
		}

		mgr := newSecretManager(mc.inMemory, mc.fs, mc.runner, mc.manifest.GeneratedDir, log)
		exports, resolveErr := mgr.ResolveForShell(ctx, mc.manifest, sh, secretsEnvRefresh)
		if exports != "" {
			if _, writeErr := io.WriteString(cmd.OutOrStdout(), exports); writeErr != nil {
				return writeErr
			}
		}
		return resolveErr
	},
}

func init() {
	secretsEnvCmd.Flags().StringVar(&secretsEnvShell, "shell", "", "Target shell (zsh, bash, powershell)")
	secretsEnvCmd.Flags().StringVar(&secretsEnvManifest, "manifest", "", "Path to generated secrets-manifest.json (fast startup path)")
	secretsEnvCmd.Flags().BoolVar(&secretsEnvRefresh, "refresh", false, "Bypass the encrypted local cache and re-fetch secrets from 1Password")
}
