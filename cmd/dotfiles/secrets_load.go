package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

var secretsLoadCmd = &cobra.Command{
	Use:   "load",
	Args:  cobra.NoArgs,
	Short: "Load declared 1Password secrets into the current shell session",
	RunE: func(cmd *cobra.Command, args []string) error {
		return fmt.Errorf(`cannot update the parent shell environment directly from a subprocess; source your generated shell script so the dotfiles wrapper intercepts "dotfiles secrets load", or run: eval "$(dotfiles secrets env)" (PowerShell: Invoke-Expression ((dotfiles secrets env --shell powershell) -join "` + "`n" + `"))`)
	},
}

func init() {
	secretsLoadCmd.Flags().String("shell", "", "Target shell (zsh, bash, powershell)")
	secretsLoadCmd.Flags().Bool("refresh", false, "Bypass the encrypted local cache and re-fetch secrets from 1Password")
}
