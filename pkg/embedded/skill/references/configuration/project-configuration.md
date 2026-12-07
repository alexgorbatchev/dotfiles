---
title: Project Configuration
sidebar:
  order: 1
---

# Project Configuration

The project configuration file defines paths, features, and API settings for your dotfiles system.

## Basic Configuration

```typescript
import { defineConfig } from "@alexgorbatchev/dotfiles";

export default defineConfig(() => ({
  paths: {
    dotfilesDir: "~/.dotfiles",
    toolConfigsDir: "~/.dotfiles/tools",
    generatedDir: "~/.dotfiles/.generated",
    targetDir: "~/.local/bin",
  },
}));
```

## defineConfig Options

### Async Configuration

```typescript
async function loadGithubHost(): Promise<string> {
  return process.env.GITHUB_API_HOST ?? "https://api.github.com";
}

export default defineConfig(async () => {
  const host = await loadGithubHost();
  return {
    paths: { dotfilesDir: "~/.dotfiles" },
    github: { host },
  };
});
```

### Context-Aware Configuration

```typescript
export default defineConfig(({ configFileDir, systemInfo }) => ({
  paths: {
    generatedDir: `${configFileDir}/.generated`,
  },
}));
```

## Configuration Reference

A configuration may set nine top-level keys: the eight sections below and the
[`platform`](#platform-overrides) override list. Any other key aborts the load with an
"unknown property" error that lists the ones that are accepted, so a misspelling is
never silently ignored.

Every section is optional, and so is every key inside it: each one has a default, and a
configuration that sets nothing keeps every generated file beside the configuration file
itself. A setting that ends up with no value after the defaults are applied -- `homeDir`
on a machine with no discoverable home directory, for instance -- aborts the load and
names the setting.

### paths

Where everything the CLI manages lives. A value may be written in terms of another one
with a `{paths.<setting>}` placeholder, of the directory holding the configuration file
with `{configFileDir}`, or of the home directory with `{HOME}`; a placeholder nothing can
fill aborts the load rather than becoming part of a directory name. A `~` is expanded
afterwards, and a value that is still relative is resolved against the directory of the
configuration file, so the same configuration describes the same layout whichever
directory the command was run from.

| Key               | Default                         | Effect                                                                                                               |
| ----------------- | ------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `homeDir`         | the account's home directory    | What `~` expands to                                                                                                  |
| `dotfilesDir`     | `<config file directory>`       | Root of the dotfiles repository; everything below hangs off it                                                       |
| `generatedDir`    | `<dotfilesDir>/.generated`      | Everything the CLI writes, including the registry database                                                           |
| `targetDir`       | `<generatedDir>/bin`            | Where shims are written; this is the directory that has to be on PATH                                                |
| `binariesDir`     | `<generatedDir>/binaries`       | Installed tools, one versioned directory and a `current` link per tool                                               |
| `devToolsDir`     | `<generatedDir>/dev-tools`      | Local development build copies and their registration state; see [Development Tools](../getting-started/tool-dev.md) |
| `shellScriptsDir` | `<generatedDir>/shell-scripts`  | `main.zsh`, `main.bash`, `main.ps1`, once-scripts and completions                                                    |
| `toolConfigsDir`  | `<config file directory>/tools` | Where `*.tool.ts` files are found; a string, or an array to search several                                           |

```typescript config
paths: {
  dotfilesDir: "~/.dotfiles",
  toolConfigsDir: ["~/.dotfiles/tools", "~/.dotfiles/work-tools"],
}
```

`devToolsDir` is optional. Its default follows `generatedDir`, and an override may
also live beneath `generatedDir`. Merely setting this path does not activate a
development build; use the [development commands](../getting-started/tool-dev.md)
to register one. Maintenance preserves registered builds through ownership checks,
regardless of which permitted directory stores them. Manually deleting their store
still deletes the builds and registration state.

The development store must be separate from `binariesDir`,
`shellScriptsDir`, and the `node_modules`, `cache`, and `usage` subdirectories of
`generatedDir`: it cannot equal, contain, or sit inside one of those managed
trees. Those directories have their own replacement and cleanup operations.
It cannot equal or contain `targetDir`. A dedicated subtree beneath `targetDir`
is allowed because shim generation owns individual entries, not that entire tree.
The CLI checks existing symbolic links when validating these locations.

### features

```typescript config
features: {
  shellInstall: {
    zsh: "~/.zshrc",
    bash: "~/.bashrc",
    powershell: "~/.config/powershell/profile.ps1",
  },
}
```

`shellInstall` names the profile of each shell that `dotfiles generate` adds its
sourcing line to. A shell left out is skipped. Only a profile that already exists is
updated: `dotfiles generate` warns about a configured profile that is missing and leaves
creating it to you.

`catalog` (`generate`, `filePath`) is accepted by the loader, but no command writes a
catalog file; both keys default to empty.

### github

| Key             | Default                     | Effect                                                         |
| --------------- | --------------------------- | -------------------------------------------------------------- |
| `host`          | `https://api.github.com`    | API root every release lookup addresses, for GitHub Enterprise |
| `token`         | none                        | Authenticates API requests and asset downloads for every tool  |
| `userAgent`     | `dotfiles-installer/1.0`    | The `User-Agent` sent with GitHub API requests                 |
| `cache.enabled` | `true`                      | Whether a fetched release description is reused at all         |
| `cache.ttl`     | `3600000` (one hour), in ms | How long a fetched release description is reused               |

`host` applies to every method that resolves GitHub releases -- `github-release`,
`cargo`, `dmg` and `pkg` -- and to the dashboard's README lookup. It is the API root
only: a `cargo` crate's version is looked up here only with
`versionSource: 'github-releases'`, while its crates.io metadata, its `Cargo.toml` and
its archive come from the hosts of the [`cargo`](#cargo) section.

`token` is the project-wide default. A tool that sets the `token` parameter of its
installation method overrides it. When neither names one, the environment is consulted
following the `gh` CLI convention: `GH_TOKEN`, then `GITHUB_TOKEN`, for `github.com`
(including `api.github.com`) and `*.ghe.com`; `GH_ENTERPRISE_TOKEN`, then
`GITHUB_ENTERPRISE_TOKEN`, for any other host (such as GitHub Enterprise Server).
It applies to every method that resolves GitHub releases -- `github-release`, `cargo`,
`dmg` and `pkg` -- and to the dashboard's README lookup. When asset downloads are
authenticated with the token, it is scoped to the host it is sent to and is dropped
across any redirect leaving that host, preventing the token from leaking to storage
providers, subdomains, or other ports.

`dotfiles self upgrade` is the exception: it upgrades the CLI itself from the public API
rather than from `host`, so it authenticates from `GH_TOKEN` or `GITHUB_TOKEN` alone
and never sends a token written for your `host`.

### system

| Key          | Default             | Effect                                             |
| ------------ | ------------------- | -------------------------------------------------- |
| `sudoPrompt` | the system's prompt | Passed to `sudo -p` when a tool declares `.sudo()` |

### downloader

| Key             | Default                       | Effect                                                                                          |
| --------------- | ----------------------------- | ----------------------------------------------------------------------------------------------- |
| `timeout`       | none, in ms                   | Bounds one download attempt; a slower download is abandoned                                     |
| `retryCount`    | `0`                           | How many times a failed download is attempted again                                             |
| `retryDelay`    | `1000` (one second), in ms    | Base delay between attempts, multiplied by the attempt number                                   |
| `pruneCache`    | `true`                        | Automatically remove downloads for versions no longer installed after a successful installation |
| `cache.enabled` | `true`                        | Whether a downloaded asset is reused at all                                                     |
| `cache.ttl`     | `2592000000` (30 days), in ms | How long a downloaded asset is reused                                                           |

A download renders a progress line on stderr while it runs, and only when stderr is a
terminal.

Cached downloads live in `cache/downloads` under `paths.generatedDir`, each with a
record of the SHA-256 and size it had when it was stored. A cached download is reused
only while its content still matches that record. One that no longer does, or whose
record is missing or unreadable, is removed with a warning and downloaded again.

Set `downloader.pruneCache` to `false` to retain old downloads automatically:

```typescript config
downloader: { pruneCache: false },
```

An explicitly supplied [`--prune-cache`](../getting-started/cli-reference.md#global-flags)
flag overrides this setting in either direction. Manual
[`cache clear`](../getting-started/cli-reference.md#dotfiles-cache-clear) applies
installed-version retention regardless of the setting or flag. This policy is
independent of `downloader.cache.enabled`.

### cargo

The hosts the [`cargo`](../installation-methods/cargo.md) method fetches a crate's
version and prebuilt archive from.

| Key                       | Default                                                   | Effect                                                                 |
| ------------------------- | --------------------------------------------------------- | ---------------------------------------------------------------------- |
| `userAgent`               | `dotfiles-installer (github.com/alexgorbatchev/dotfiles)` | The `User-Agent` sent with crates.io and `Cargo.toml` requests         |
| `cratesIo.host`           | `https://crates.io`                                       | Site root of the registry; its API is addressed under `/api/v1/crates` |
| `cratesIo.token`          | none                                                      | Sent as the `Authorization` header of crates.io API requests           |
| `cratesIo.cache.enabled`  | `true`                                                    | Whether a crates.io response is reused at all                          |
| `cratesIo.cache.ttl`      | `86400000` (one day), in ms                               | How long a crates.io response is reused                                |
| `githubRaw.host`          | `https://raw.githubusercontent.com`                       | Host a `githubRepo`'s `Cargo.toml` is read from                        |
| `githubRaw.token`         | none                                                      | Authenticates `Cargo.toml` requests to `githubRaw.host`                |
| `githubRaw.cache.enabled` | `true`                                                    | Whether a fetched `Cargo.toml` is reused at all                        |
| `githubRaw.cache.ttl`     | `86400000` (one day), in ms                               | How long a fetched `Cargo.toml` is reused                              |
| `githubRelease.host`      | `https://github.com`                                      | Host of cargo-quickinstall and `github-releases` archive downloads     |
| `githubRelease.token`     | none                                                      | Authenticates archive downloads from `githubRelease.host`              |

A token is only ever sent to the host it is configured for, and is dropped when that
host redirects elsewhere. `cratesIo.token` is sent as it is, the way Cargo
authenticates to a registry. The two GitHub tokens are sent in the `token <value>`
form, and a `cargoTomlUrl` on any host other than `githubRaw.host` is fetched without
one. `github.token` and the `GITHUB_TOKEN`/`GH_TOKEN` variables never
reach these hosts.

Cached responses live in `cache/cargo/crates-io` and `cache/cargo/github-raw` under
`paths.generatedDir`. They are keyed by URL alone, so no token is written to disk, and
`--force` fetches fresh data. The archives themselves are cached by the `downloader`
section.

### ai

The AI coding assistant that
[`dotfiles tool make`](../getting-started/cli-reference.md#dotfiles-tool-make-request)
starts to write a tool configuration.

| Key       | Default | Effect                                                                 |
| --------- | ------- | ---------------------------------------------------------------------- |
| `harness` | none    | The assistant's command, as a list: the executable, then its arguments |

```typescript config
ai: {
  harness: ["claude", "PROMPT"],
},
```

Every element that is exactly `"PROMPT"` is replaced with the instructions `tool make`
generates; an element that merely contains the word is passed unchanged. The list is
run directly, without a shell, so the instructions reach the assistant as one argument
and nothing in them needs quoting or escaping. A bare executable name is looked up on
`PATH`. A leading `~` (or `$HOME`) in the executable expands to `paths.homeDir`, as in
the path settings; any other relative path is resolved from the configuration file's
directory. Every other element is passed exactly as written, with no `~` or variable
expansion.

The list needs at least one `"PROMPT"` element and an executable before it. Without
`harness`, `tool make` stops with an error naming the setting; nothing else reads it.
Like every array, a platform override's `harness` replaces the base list rather than
adding to it.

### secrets

Configures 1Password CLI (`op`) resolution and encrypted local caching for secret
environment variables declared with
[`secret()`](../api-reference/shell-integration.md#1password-secrets).

| Key                   | Default  | Effect                                                                                                              |
| --------------------- | -------- | ------------------------------------------------------------------------------------------------------------------- |
| `onePassword.command` | `"op"`   | 1Password CLI binary name or path invoked via `pkg/exec`                                                            |
| `onePassword.mode`    | `"auto"` | Authentication mode: `"auto"`, `"account"`, `"service"`, or `"connect"`                                             |
| `onePassword.account` | none     | Default 1Password account shorthand/UUID in desktop `"account"` mode                                                |
| `onePassword.prompt`  | `true`   | Allow interactive 1Password desktop/biometric prompts in interactive TTY sessions                                   |
| `onePassword.timeout` | `30000`  | Timeout per `op` invocation in ms (`0` uses default 30s; negative values are rejected)                              |
| `cache.enabled`       | `true`   | Cache resolved secrets encrypted in `.generated/cache/secrets.enc` with key in OS keyring                           |
| `cache.ttl`           | `0`      | Cache TTL in ms (`0` never expires by time; refreshes on manifest/auth change, `secrets sync`, or `load --refresh`) |

```typescript config
secrets: {
  onePassword: {
    mode: "auto",
    account: "my.1password.com",
    prompt: true,
    timeout: 30000,
  },
  cache: {
    enabled: true,
    ttl: 0,
  },
},
```

With `mode: "auto"`, dotfiles selects `"connect"` when both `OP_CONNECT_HOST` and `OP_CONNECT_TOKEN` are set.
It otherwise selects `"service"` when `OP_SERVICE_ACCOUNT_TOKEN` is set, or desktop `"account"` mode. Manage synchronization and cache lifecycle with
[`dotfiles secrets`](../getting-started/cli-reference.md#dotfiles-secrets).

## Platform Overrides

The `platform` list applies partial configuration only on matching machines. Each entry
names one or more matchers and the sections to override:

```typescript
export default defineConfig(() => ({
  paths: {
    targetDir: "~/.local/bin",
  },
  platform: [
    {
      match: [{ os: "macos", arch: "arm64" }],
      config: {
        paths: { targetDir: "/opt/homebrew/bin" },
      },
    },
  ],
}));
```

- `match` is a non-empty array of matchers. A matcher sets `os` (`"macos"`, `"linux"`,
  `"windows"`) and/or `arch` (`"x86_64"`, `"arm64"`); at least one is required, and a
  field left out matches any value. An entry applies when any of its matchers matches.
- `config` may set any of the sections above (`paths`, `system`,
  `github`, `cargo`, `downloader`, `features`, `ai`, `secrets`). Objects merge into the base
  configuration recursively; every other value, including arrays such as
  `toolConfigsDir`, replaces the base value.
- Entries apply in order, so a later matching entry wins over an earlier one.
- Matching uses the same target as tool-level `.platform()` blocks, so the
  `--platform`/`--arch` flags (see the [CLI reference](../getting-started/cli-reference.md))
  select project overrides too.

Overrides are resolved before placeholders such as `{paths.generatedDir}` and before
anything reads the paths, so shims, shell scripts and tool files all see the overridden
values.

## CLI Usage

```bash
dotfiles --config ~/.dotfiles/dotfiles.config.ts install
dotfiles install  # Uses dotfiles.config.ts in current directory
```

## Directory Structure

With the defaults above and `dotfilesDir: '~/.dotfiles'`:

```
~/.dotfiles/
├── dotfiles.config.ts    # Project configuration
├── tools/                # Tool definitions (*.tool.ts)
└── .generated/           # Not version controlled
    ├── bin/              # Shims
    ├── shell-scripts/    # Shell init scripts
    ├── binaries/         # Installed tools
    ├── cache/            # Downloaded assets and release metadata
    └── registry.db       # What the CLI has written, per tool
```

`.generated/` belongs to the machine that generated it: installed binaries are built for
its platform, and shims name its bash by absolute path (see
[`.bin(name)` runtime behavior](../api-reference/core-api.md#binname-runtime-behavior)).
Share `dotfiles.config.ts` and `tools/` between machines, and run `dotfiles generate` on
each.
