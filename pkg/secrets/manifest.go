package secrets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/alexgorbatchev/dotfiles/pkg/config"
	"github.com/alexgorbatchev/dotfiles/pkg/fs"
)

const (
	// ManifestVersion identifies the schema version of secrets-manifest.json.
	ManifestVersion = 1
	manifestFile    = "secrets-manifest.json"
	cacheFile       = "secrets.enc"
)

var supportedShells = []string{"zsh", "bash", "powershell"}

// ManifestVar describes one declared secret environment variable in a shell.
type ManifestVar struct {
	Name     string `json:"name"`
	Ref      string `json:"ref"`
	Account  string `json:"account,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	Tool     string `json:"tool,omitempty"`
}

// ShellManifest holds the secret environment variables for one shell and their hash.
type ShellManifest struct {
	Hash string        `json:"hash"`
	Vars []ManifestVar `json:"vars"`
}

// Manifest describes every declared secret env reference without storing secret values.
type Manifest struct {
	Version      int                      `json:"version"`
	GeneratedDir string                   `json:"generatedDir"`
	Hash         string                   `json:"hash"`
	Shells       map[string]ShellManifest `json:"shells"`
	Secrets      config.SecretsConfig     `json:"secrets"`
}

// ManifestPath returns the manifest path inside generatedDir.
func ManifestPath(generatedDir string) string {
	return filepath.Join(generatedDir, manifestFile)
}

// CachePath returns the encrypted secret cache path inside generatedDir.
func CachePath(generatedDir string) string {
	return filepath.Join(generatedDir, "cache", cacheFile)
}

// CanonicalSecretKey uniquely identifies a fetched secret by normalized account and op:// reference.
func CanonicalSecretKey(account, ref string) string {
	return account + "\x00" + ref
}

// EffectiveRefAccount resolves the account name applied to a single secret reference
// given project-level 1Password settings. Service and Connect modes never pass --account.
func EffectiveRefAccount(cfg config.OnePasswordConfig, refAccount string) string {
	mode := cfg.EffectiveMode()
	if mode == config.OnePasswordModeService || mode == config.OnePasswordModeConnect {
		return ""
	}
	if refAccount != "" {
		return refAccount
	}
	return cfg.Account
}

// HasSecrets reports whether any shell declares at least one secret variable.
func (m *Manifest) HasSecrets() bool {
	if m == nil {
		return false
	}
	for _, sm := range m.Shells {
		if len(sm.Vars) > 0 {
			return true
		}
	}
	return false
}

// HasShell reports whether sh declares at least one secret variable.
func (m *Manifest) HasShell(sh string) bool {
	if m == nil {
		return false
	}
	sm, ok := m.Shells[sh]
	return ok && len(sm.Vars) > 0
}

// BuildManifest builds a deterministic manifest of secret env refs from sorted tools and projCfg.
func BuildManifest(tools []*config.ToolConfig, projCfg *config.ProjectConfig) (*Manifest, error) {
	if projCfg == nil {
		return nil, fmt.Errorf("project configuration is nil")
	}

	m := &Manifest{
		Version:      ManifestVersion,
		GeneratedDir: projCfg.Paths.GeneratedDir,
		Shells:       make(map[string]ShellManifest),
		Secrets:      projCfg.Secrets,
	}

	for _, sh := range supportedShells {
		byName := make(map[string]ManifestVar)
		for _, tool := range tools {
			if tool == nil || !tool.IsActive() || tool.ShellConfigs == nil {
				continue
			}
			stc := shellTypeConfigFor(tool.ShellConfigs, sh)
			if stc == nil || len(stc.SecretEnv) == 0 {
				continue
			}

			names := make([]string, 0, len(stc.SecretEnv))
			for name := range stc.SecretEnv {
				names = append(names, name)
			}
			sort.Strings(names)

			for _, name := range names {
				ref := stc.SecretEnv[name]
				acct := EffectiveRefAccount(projCfg.Secrets.OnePassword, ref.Account)
				candidate := ManifestVar{
					Name:     name,
					Ref:      ref.Ref,
					Account:  acct,
					Optional: ref.Optional,
					Tool:     tool.Name,
				}
				if existing, ok := byName[name]; ok && existing.Ref == candidate.Ref && existing.Account == candidate.Account {
					// Deduplicate shared imports cleanly; keep required if either declaration is required.
					candidate.Optional = existing.Optional && candidate.Optional
					candidate.Tool = existing.Tool
				}
				byName[name] = candidate
			}
		}

		if len(byName) == 0 {
			continue
		}

		names := make([]string, 0, len(byName))
		for name := range byName {
			names = append(names, name)
		}
		sort.Strings(names)

		vars := make([]ManifestVar, 0, len(names))
		for _, name := range names {
			vars = append(vars, byName[name])
		}

		m.Shells[sh] = ShellManifest{
			Hash: computeShellHash(sh, vars, projCfg.Secrets.OnePassword),
			Vars: vars,
		}
	}

	m.Hash = computeManifestHash(m)
	return m, nil
}

func shellTypeConfigFor(sc *config.ShellConfigs, sh string) *config.ShellTypeConfig {
	switch sh {
	case "zsh":
		return sc.Zsh
	case "bash":
		return sc.Bash
	case "powershell":
		return sc.Powershell
	default:
		return nil
	}
}

func isSupportedShell(sh string) bool {
	for _, s := range supportedShells {
		if s == sh {
			return true
		}
	}
	return false
}

func computeShellHash(sh string, vars []ManifestVar, opCfg config.OnePasswordConfig) string {
	h := sha256.New()
	writeLenPrefixed(h, sh)
	writeLenPrefixed(h, opCfg.EffectiveMode())
	writeLenPrefixed(h, opCfg.Account)
	for _, v := range vars {
		writeLenPrefixed(h, v.Name)
		writeLenPrefixed(h, v.Ref)
		writeLenPrefixed(h, v.Account)
		writeLenPrefixed(h, strconv.FormatBool(v.Optional))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// computeManifestHash hashes fields affecting secret resolution (command, mode,
// account, and per-shell variable hashes), omitting operational knobs such as
// prompt, timeout, and cache TTL so tuning them does not invalidate existing caches.
func computeManifestHash(m *Manifest) string {
	h := sha256.New()
	writeLenPrefixed(h, strconv.Itoa(m.Version))
	writeLenPrefixed(h, filepath.Clean(m.GeneratedDir))
	writeLenPrefixed(h, m.Secrets.OnePassword.EffectiveCommand())
	writeLenPrefixed(h, m.Secrets.OnePassword.EffectiveMode())
	writeLenPrefixed(h, m.Secrets.OnePassword.Account)

	shells := make([]string, 0, len(m.Shells))
	for sh := range m.Shells {
		shells = append(shells, sh)
	}
	sort.Strings(shells)
	for _, sh := range shells {
		sm := m.Shells[sh]
		writeLenPrefixed(h, sh)
		writeLenPrefixed(h, sm.Hash)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeLenPrefixed(h interface{ Write([]byte) (int, error) }, s string) {
	_, _ = fmt.Fprintf(h, "%d:%s|", len(s), s)
}

// WriteManifest persists m atomically via untracked filesystem operations.
func WriteManifest(fsys fs.FS, path string, m *Manifest) error {
	if fsys == nil {
		return fmt.Errorf("filesystem is nil")
	}
	if m == nil {
		return fmt.Errorf("manifest is nil")
	}
	untracked := fs.Untracked(fsys)
	if err := untracked.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("creating manifest directory: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling secrets manifest: %w", err)
	}
	data = append(data, '\n')
	if err := atomicWriteUntracked(untracked, path, data, 0644); err != nil {
		return fmt.Errorf("writing secrets manifest: %w", err)
	}
	return nil
}

// ReadManifest loads, verifies path trust, strictly decodes, validates all fields,
// and verifies content hashes of a secrets manifest on disk.
func ReadManifest(fsys fs.FS, path string) (*Manifest, error) {
	if fsys == nil {
		return nil, fmt.Errorf("filesystem is nil")
	}
	untracked := fs.Untracked(fsys)
	openedDir := filepath.Dir(path)
	if err := verifyTrustedFile(untracked, path); err != nil {
		return nil, fmt.Errorf("reading secrets manifest %q: %w", path, err)
	}
	if err := verifyTrustedDir(untracked, openedDir); err != nil {
		return nil, fmt.Errorf("validating secrets manifest directory %q: %w", openedDir, err)
	}

	data, err := untracked.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading secrets manifest %q: %w", path, err)
	}

	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("decoding secrets manifest %q: %w", path, err)
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("decoding secrets manifest %q: unexpected trailing content", path)
	}

	if err := validateDecodedManifest(untracked, path, &m); err != nil {
		return nil, fmt.Errorf("invalid secrets manifest %q: %w", path, err)
	}
	return &m, nil
}

func validateDecodedManifest(fsys fs.FS, manifestPath string, m *Manifest) error {
	if m.Version != ManifestVersion {
		return fmt.Errorf("unsupported secrets manifest version %d (expected %d)", m.Version, ManifestVersion)
	}
	if m.Shells == nil {
		m.Shells = make(map[string]ShellManifest)
	}
	if err := config.ValidateSecretsConfig(&m.Secrets); err != nil {
		return err
	}

	// Derive expected generatedDir from the opened manifest path so a modified manifest
	// cannot redirect encrypted cache reads/writes elsewhere.
	expectedDir := filepath.Clean(filepath.Dir(manifestPath))
	if absManifest, err := fsys.Abs(manifestPath); err == nil {
		expectedDir = filepath.Clean(filepath.Dir(absManifest))
	}
	manifestGenDir := filepath.Clean(m.GeneratedDir)
	if absGen, err := fsys.Abs(m.GeneratedDir); err == nil && filepath.IsAbs(m.GeneratedDir) {
		manifestGenDir = filepath.Clean(absGen)
	}
	if filepath.Clean(m.GeneratedDir) != filepath.Clean(filepath.Dir(manifestPath)) && manifestGenDir != expectedDir {
		return fmt.Errorf("manifest generatedDir %q does not match opened directory %q", m.GeneratedDir, expectedDir)
	}

	effMode := m.Secrets.OnePassword.EffectiveMode()
	for sh, sm := range m.Shells {
		if !isSupportedShell(sh) {
			return fmt.Errorf("unsupported shell %q in manifest", sh)
		}
		for _, v := range sm.Vars {
			if err := config.ValidateSecretEnvVarName(v.Name); err != nil {
				return err
			}
			if err := config.ValidateOnePasswordRef(v.Ref); err != nil {
				return fmt.Errorf("secret %q: %w", v.Name, err)
			}
			if effMode == config.OnePasswordModeService && v.Account != "" {
				return fmt.Errorf("secret %q cannot set account in %q mode", v.Name, effMode)
			}
		}
		wantShellHash := computeShellHash(sh, sm.Vars, m.Secrets.OnePassword)
		if sm.Hash != wantShellHash {
			return fmt.Errorf("shell %q hash mismatch", sh)
		}
	}

	wantManifestHash := computeManifestHash(m)
	if m.Hash != wantManifestHash {
		return fmt.Errorf("manifest hash mismatch")
	}

	// Normalize to the opened directory path for subsequent cache/lock paths.
	m.GeneratedDir = expectedDir
	if !filepath.IsAbs(manifestPath) {
		m.GeneratedDir = filepath.Clean(filepath.Dir(manifestPath))
	}
	return nil
}

// RemoveManifest deletes path if it exists, ignoring absence.
func RemoveManifest(fsys fs.FS, path string) error {
	if fsys == nil {
		return nil
	}
	untracked := fs.Untracked(fsys)
	exists, err := untracked.Exists(path)
	if err != nil {
		return fmt.Errorf("checking secrets manifest %q: %w", path, err)
	}
	if !exists {
		return nil
	}
	if err := refuseSymlinkIfExists(untracked, path); err != nil {
		return err
	}
	if err := untracked.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing secrets manifest %q: %w", path, err)
	}
	return nil
}
