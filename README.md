# @alexgorbatchev/dotfiles

A modern CLI for automated management of local dotfiles, tool installations, and shell configurations across different systems.

## Why? The Problem It Solves

Traditional dotfiles are often a collection of scattered shell scripts and manual installation steps, leading to:

- **Inconsistent Environments**: Your setup on your work machine drifts from your personal machine.
- **Tedious Manual Setup**: Setting up a new machine takes hours of manual `brew install`, `git clone`, and `cp` commands.
- **Shell-Only Tools**: Tools installed via shell scripts are often not available to GUI applications like VS Code or Raycast.
- **No registry**: Most tool managers depend on external registries. While most popular tools are in those registries, majority of other tools are not.
- **Fragile Scripts**: Shell scripts break easily and are hard to maintain and test.

This project replaces that fragile, manual system with a declarative, programmatic, and automated solution.

## Documentation

For complete documentation, guides, and API references, visit **[https://alexgorbatchev.github.io/dotfiles/](https://alexgorbatchev.github.io/dotfiles/)**.

## Example: A Complete Tool Configuration

Define everything about a tool—installation, binary path, config file symlinks, managed comment blocks, and shell environment—in one place.

```typescript
// ~/.dotfiles/tools/ripgrep.tool.ts
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install, ctx) =>
  install("github-release", {
    repo: "BurntSushi/ripgrep",
  })
    // 1. Define the binary name
    .bin("rg")
    // 2. Declare required binaries that must exist before this tool runs
    .dependsOn("pcre2")
    // 3. Create symlinks for configuration files
    .symlink("./ripgreprc", "~/.ripgreprc")
    // 4. Own a managed comment block inside shared configuration files
    .block("~/.bashrc", {
      id: "ripgrep-config",
      content: "export RIPGREP_CONFIG_PATH=~/.ripgreprc",
    })
    // 5. Configure shell-specific integration (aliases, functions, env vars, PATH)
    .zsh((shell) =>
      shell
        // Add custom directories to PATH
        .path(`${ctx.currentDir}/bin`)
        // Set environment variables (PATH is prohibited here - use .path() instead)
        .env({
          RIPGREP_CONFIG_PATH: "~/.ripgreprc",
        })
        .aliases({
          rgi: "rg -i", // Case-insensitive search alias
        }),
    ),
);
```

## Core Features

- **Automated On-Demand Installation**: Tools are installed automatically the first time you try to run them. No need to pre-install everything.
- **Declarative Tool Management**: Define every tool, from installation to shell integration, in a typed TypeScript file (`.tool.ts`).
- **Declarative Files, Templates & Managed Blocks**: Manage templates, symlinks, copies, and delimited comment blocks inside shared files (`~/.bashrc`, `~/.ssh/config`) with automatic syntax detection.
- **3-Way Drift & Diff Inspection**: Inspect drift and 3-way differences across declared files and disk state with visual line diffing (`dotfiles state diff`).
- **Non-Destructive Backups**: Automatic incremental backup preservation (`.bak`, `.bak.2`) ensures existing user files are never overwritten or destroyed.
- **Zero-Overhead Shell Startup**: Your shell's startup time is unaffected. All tool loading is deferred until the moment you actually run a command, adding no latency to your shell's initialization.
- **Powerful Shell Integration**: Centrally manage aliases, environment variables, shell functions, and completions for Zsh, Bash, and PowerShell.
- **1Password-Backed Shell Secrets**: Declare secret environment variables with `secret("1password", "op://...")` in `shell.env()`—cached locally with AES-256-GCM encryption and an OS keyring key so plaintext secrets never touch disk.
- **Global Tool Access**: Automatically generates executable shims, making every tool available system-wide to all applications, not just your interactive shell.
- **Lightweight Usage Tracking**: Shim executions can be appended to a local usage log and compacted into SQLite for usage insights with near-zero user-visible overhead (100% local).
- **Atomic, Versioned Installs**: Each installation is timestamped, and updates are atomic. Rollbacks are as simple as changing a symlink.
- **Cross-Platform by Design**: Define platform-specific configurations for macOS, Linux, and Windows within the same file.

## How It Works

1. **Define**: You describe a tool's installation, configuration files, managed blocks, and shell settings in a `.tool.ts` file.
2. **Generate**: You run `dotfiles generate`. This creates lightweight executable **shims** for all your defined tools, reconciles declared files and managed blocks, and generates shell files to source.
3. **Run & Auto-Install**: The first time you execute a tool's command (e.g., `rg --version`), the shim intercepts the call, triggers the generator to download and install the tool, and then seamlessly executes your command. All subsequent calls are instantaneous. Each execution can also be appended to a local usage log, which the dashboard compacts into SQLite on startup.
4. **Source**: Your shell profile sources the generated init files, and all your tools, aliases, and functions become available everywhere.

## Quick Start

### Bootstrap Install

Use the hosted installer to provision dotfiles in the current directory. It provisions missing configuration and runs `dotfiles generate` for you.

```bash
curl -fsSL https://alexgorbatchev.github.io/dotfiles/install.sh | bash
```

### Upgrading or Migrating from v1.x (TypeScript)

If you are upgrading from v1.x (or an existing TypeScript setup), simply run the installer in your dotfiles directory:

```bash
curl -fsSL https://alexgorbatchev.github.io/dotfiles/install.sh | bash
```

This installs the standalone native Go binary to `~/.local/bin/dotfiles` and updates your shims. Your `dotfiles.config.ts`, `.tool.ts` files, and `~/.zshrc` / `~/.bashrc` initialization lines require **zero changes**. You can optionally remove the old global npm package: `npm uninstall -g @alexgorbatchev/dotfiles`.

### Upgrading the CLI Binary (`dotfiles self upgrade`)

Keep the `dotfiles` CLI binary updated to the latest release directly from GitHub Releases:

```bash
# Check for available updates
$ dotfiles self upgrade --check

# Upgrade to latest stable release
$ dotfiles self upgrade

# Upgrade or downgrade to a specific version
$ dotfiles self upgrade 2.2.0
```

### Inspecting Drift (`dotfiles state diff`)

Inspect 3-way differences and drift status between repository declarations, on-disk files, and recorded base state:

```bash
# Inspect drift across all configured tools
$ dotfiles state diff

# Inspect drift for a single tool
$ dotfiles state diff fzf

# Output drift analysis in JSON format
$ dotfiles state diff --json
```

### 1Password Secrets

Declare 1Password-backed shell environment variables in `.tool.ts` files with `secret("1password", "op://...")` inside `shell.env()` (see [Shell Integration](.agents/skills/dotfiles/references/api-reference/shell-integration.md#1password-secrets), [Project Configuration](.agents/skills/dotfiles/references/configuration/project-configuration.md#secrets), and [`dotfiles secrets`](.agents/skills/dotfiles/references/getting-started/cli-reference.md#dotfiles-secrets)):

```typescript
import { defineTool, secret } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("npm", { package: "@openai/codex", packageManager: "bun" })
    .bin("codex")
    .shell((shell) => shell.env({ OPENAI_API_KEY: secret("1password", "op://Development/OpenAI/api-key") })),
);
```

Resolved secrets are cached in `.generated/cache/secrets.enc` (`0600`, AES-256-GCM) with only the 32-byte encryption key stored in the OS keyring (`dotfiles secrets sync` / `dotfiles secrets load`). On macOS the key lives in Login Keychain (protecting secrets against disk or backup exposure rather than same-user processes); on Linux it uses `secret-tool` (D-Bus Secret Service / `libsecret-tools`) when available for persistence across reboots, and automatically falls back with zero external dependencies to the Linux kernel user keyring (`keyctl`), which clears on reboot and requires one `dotfiles secrets sync` after reboot if `secret-tool` is not installed. See [1Password Secrets](.agents/skills/dotfiles/references/api-reference/shell-integration.md#1password-secrets).

### Manual Install

Run the provided install script directly, or extract the embedded `dotfiles` skill with the CLI binary:

```bash
# Run the provided install script
$ ./scripts/managed-installer/install.sh

# Extract the embedded dotfiles skill to your project
$ dotfiles skill copy .agents/skills/
```

### Making First `.tool.ts` file

Use [`dotfiles tool scaffold`](.agents/skills/dotfiles/references/getting-started/cli-reference.md#dotfiles-tool-scaffold-name) for starter configurations, or [`dotfiles tool add`](.agents/skills/dotfiles/references/getting-started/cli-reference.md#dotfiles-tool-add-ownerrepo) to download a configuration published by a GitHub repository. The command reference covers accepted URLs, the required repository layout, and the follow-up generation and installation steps.

The fastest way to make `.tool.ts` files is to ask an agent. For example:

> /skills:dotfiles https://github.com/junegunn/fzf

This should produce `fzf.tool.ts`. After you generate and source the shell config below, you should be able to run `fzf` from your current shell without restarting it.

```bash
# Generate shims and shell configuration files
$ dotfiles generate
```

If you are using the default project layout, add the generated zsh config to `~/.zshrc`:

```bash
source "/absolute/path/to/your/dotfiles/.generated/shell-scripts/main.zsh"
```

Bootstrap bash as well:

`~/.bashrc`

```bash
if [ -f "$HOME/.dotfiles/.generated/shell-scripts/main.bash" ]; then
  # shellcheck disable=SC1090
  . "$HOME/.dotfiles/.generated/shell-scripts/main.bash"
fi
```

`~/.profile`

```bash
if [ -n "${BASH_VERSION:-}" ] && [ -f "$HOME/.bashrc" ]; then
  . "$HOME/.bashrc"
fi
```

> [!IMPORTANT]
> Configure bash even if your interactive shell is zsh. AI harnesses, CI helpers, and other non-interactive tooling often start bash and read `~/.bashrc` or `~/.profile`, so skipping bash setup leaves those tools without the same `dotfiles` environment.

Then reload zsh:

```bash
source ~/.zshrc
```
