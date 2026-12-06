package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/alexgorbatchev/dotfiles/pkg/cliout"
	"github.com/alexgorbatchev/dotfiles/pkg/secrets"
	"github.com/spf13/cobra"
)

var secretsStatusJSON bool

// SecretStatusVar describes one declared 1Password environment variable without revealing any value.
type SecretStatusVar struct {
	Name     string   `json:"name"`
	Tool     string   `json:"tool,omitempty"`
	Shells   []string `json:"shells"`
	Ref      string   `json:"ref"`
	Account  string   `json:"account,omitempty"`
	Optional bool     `json:"optional,omitempty"`
}

// SecretCacheStatus describes the metadata state of the encrypted cache without exposing decrypted values.
type SecretCacheStatus struct {
	Enabled      bool   `json:"enabled"`
	Backend      string `json:"backend"`
	State        string `json:"state"`
	Path         string `json:"path"`
	TTL          int64  `json:"ttl"`
	CreatedAt    string `json:"createdAt,omitempty"`
	ManifestHash string `json:"manifestHash,omitempty"`
	Matches      bool   `json:"matches"`
	Error        string `json:"error,omitempty"`
}

// SecretStatusReport summarizes provider availability, cache state, and declared secret references.
type SecretStatusReport struct {
	Provider     secrets.ProviderStatus `json:"provider"`
	Cache        SecretCacheStatus      `json:"cache"`
	ManifestHash string                 `json:"manifestHash,omitempty"`
	TotalVars    int                    `json:"totalVars"`
	UniqueRefs   int                    `json:"uniqueRefs"`
	Vars         []SecretStatusVar      `json:"vars"`
}

var secretsStatusCmd = &cobra.Command{
	Use:   "status",
	Args:  cobra.NoArgs,
	Short: "Show 1Password secret declarations, provider mode, and cache status",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := withSecretSignalCancel(cmd.Context())
		defer cancel()
		services, err := BootstrapServices(ctx, cfgFile)
		if err != nil {
			return err
		}
		defer services.Close()

		log := GetLogger("secrets-status", cmd.ErrOrStderr())
		manifest, err := secrets.BuildManifest(services.ToolConfigs, services.ProjectConfig)
		if err != nil {
			return fmt.Errorf("building secrets manifest: %w", err)
		}

		mgr := newSecretManager(services.InMemory, services.FS, services.Runner, manifest.GeneratedDir, log)
		providerStatus := mgr.Provider.Inspect(manifest.Secrets.OnePassword)

		cachePath := secrets.CachePath(manifest.GeneratedDir)
		cacheStatus := SecretCacheStatus{
			Enabled: manifest.Secrets.Cache.IsEnabled(),
			Backend: mgr.Cache.KeyStoreName(),
			State:   "disabled",
			Path:    cachePath,
			TTL:     manifest.Secrets.Cache.TTL,
		}
		if cacheStatus.Enabled {
			authFP := secrets.AuthContextFingerprint(manifest.Secrets.OnePassword, secretsGetenv)
			entry, peekErr := mgr.Cache.Peek(ctx, cachePath)
			switch {
			case peekErr == nil:
				cacheStatus.CreatedAt = entry.CreatedAt.UTC().Format(time.RFC3339)
				cacheStatus.ManifestHash = entry.ManifestHash
				cacheStatus.Matches = entry.ManifestHash == manifest.Hash && entry.AuthContext == authFP
				if !cacheStatus.Matches {
					cacheStatus.State = "stale"
				} else if secrets.IsExpired(entry, manifest.Secrets.Cache.TTL, secretsNow()) {
					cacheStatus.State = "expired"
				} else {
					cacheStatus.State = "fresh"
				}
			case errors.Is(peekErr, secrets.ErrCacheMiss):
				cacheStatus.State = "empty"
			case errors.Is(peekErr, secrets.ErrKeyStoreLocked):
				cacheStatus.State = "locked"
				cacheStatus.Error = "keyring is locked"
			case errors.Is(peekErr, secrets.ErrKeyStoreUnavailable):
				cacheStatus.State = "unavailable"
				cacheStatus.Error = "keyring backend unavailable"
			case errors.Is(peekErr, secrets.ErrCacheCorrupt):
				cacheStatus.State = "corrupt"
				cacheStatus.Error = "encrypted cache is corrupt or untrusted"
			default:
				cacheStatus.State = "error"
				cacheStatus.Error = "failed to inspect encrypted cache"
			}
		}

		vars := aggregateStatusVars(manifest)
		report := SecretStatusReport{
			Provider:     providerStatus,
			Cache:        cacheStatus,
			ManifestHash: manifest.Hash,
			TotalVars:    len(vars),
			UniqueRefs:   countUniqueManifestSecrets(manifest),
			Vars:         vars,
		}

		if secretsStatusJSON {
			return cliout.RenderJSON(cmd.OutOrStdout(), report)
		}

		out := cmd.OutOrStdout()
		if cliout.IsAgentMode() {
			fmt.Fprintf(out, "provider:%s available:%t mode:%s configured:%s\n",
				report.Provider.Command, report.Provider.Available, report.Provider.EffectiveMode, report.Provider.ConfiguredMode)
			line := fmt.Sprintf("cache:%s backend:%s matches:%t vars:%d refs:%d",
				report.Cache.State, report.Cache.Backend, report.Cache.Matches, report.TotalVars, report.UniqueRefs)
			if !report.Cache.Enabled {
				line = fmt.Sprintf("cache:disabled backend:%s vars:%d refs:%d",
					report.Cache.Backend, report.TotalVars, report.UniqueRefs)
			}
			if report.Cache.CreatedAt != "" {
				line += " updated:" + report.Cache.CreatedAt
			}
			if report.Cache.Error != "" {
				line += " error:" + report.Cache.Error
			}
			fmt.Fprintln(out, line)
			for _, v := range report.Vars {
				entryLine := fmt.Sprintf("var:%s tool:%s shells:%s ref:%s optional:%t",
					v.Name, v.Tool, strings.Join(v.Shells, ","), v.Ref, v.Optional)
				if v.Account != "" {
					entryLine += " account:" + v.Account
				}
				fmt.Fprintln(out, entryLine)
			}
			return nil
		}

		avail := "not found on PATH"
		if report.Provider.Available {
			avail = fmt.Sprintf("available (%s)", report.Provider.Executable)
		}
		fmt.Fprintf(out, "1Password CLI: %s (%s, mode: %s, configured: %s)\n",
			report.Provider.Command, avail, report.Provider.EffectiveMode, report.Provider.ConfiguredMode)
		if !report.Cache.Enabled {
			fmt.Fprintf(out, "Encrypted Cache: disabled (backend: %s)\n", report.Cache.Backend)
		} else {
			extra := ""
			if report.Cache.CreatedAt != "" {
				extra = ", updated " + report.Cache.CreatedAt
			}
			fmt.Fprintf(out, "Encrypted Cache: %s (backend: %s, path: %s%s)\n",
				report.Cache.State, report.Cache.Backend, report.Cache.Path, extra)
			if report.Cache.Error != "" {
				fmt.Fprintf(out, "Cache Warning: %s\n", report.Cache.Error)
			}
		}

		if len(report.Vars) == 0 {
			fmt.Fprintln(out, "No 1Password secrets declared.")
			return nil
		}
		fmt.Fprintf(out, "Declared Secrets (%d variable(s), %d unique reference(s)):\n", report.TotalVars, report.UniqueRefs)
		for _, v := range report.Vars {
			var tags []string
			if v.Tool != "" {
				tags = append(tags, "tool: "+v.Tool)
			}
			if v.Account != "" {
				tags = append(tags, "account: "+v.Account)
			}
			if v.Optional {
				tags = append(tags, "optional")
			}
			suffix := ""
			if len(tags) > 0 {
				suffix = " (" + strings.Join(tags, ", ") + ")"
			}
			fmt.Fprintf(out, "  • %s [%s] -> %s%s\n", v.Name, strings.Join(v.Shells, ", "), v.Ref, suffix)
		}
		return nil
	},
}

func aggregateStatusVars(manifest *secrets.Manifest) []SecretStatusVar {
	vars := make([]SecretStatusVar, 0)
	if manifest == nil {
		return vars
	}

	type groupKey struct {
		name     string
		tool     string
		ref      string
		account  string
		optional bool
	}

	orderedShells := []string{"zsh", "bash", "powershell"}
	grouped := make(map[groupKey]*SecretStatusVar)
	for _, sh := range orderedShells {
		sm, ok := manifest.Shells[sh]
		if !ok {
			continue
		}
		for _, v := range sm.Vars {
			k := groupKey{
				name:     v.Name,
				tool:     v.Tool,
				ref:      v.Ref,
				account:  v.Account,
				optional: v.Optional,
			}
			existing, exists := grouped[k]
			if !exists {
				item := SecretStatusVar{
					Name:     v.Name,
					Tool:     v.Tool,
					Shells:   []string{sh},
					Ref:      v.Ref,
					Account:  v.Account,
					Optional: v.Optional,
				}
				grouped[k] = &item
				continue
			}
			existing.Shells = append(existing.Shells, sh)
		}
	}

	for _, item := range grouped {
		vars = append(vars, *item)
	}
	sort.Slice(vars, func(i, j int) bool {
		if vars[i].Name != vars[j].Name {
			return vars[i].Name < vars[j].Name
		}
		if vars[i].Tool != vars[j].Tool {
			return vars[i].Tool < vars[j].Tool
		}
		if vars[i].Ref != vars[j].Ref {
			return vars[i].Ref < vars[j].Ref
		}
		return vars[i].Account < vars[j].Account
	})
	return vars
}

func init() {
	secretsStatusCmd.Flags().BoolVar(&secretsStatusJSON, "json", false, "Output secret status in JSON format")
}
