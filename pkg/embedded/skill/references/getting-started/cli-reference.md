# CLI Reference

The `dotfiles` CLI is organized around a subject-first command hierarchy (`dotfiles <subject> <verb> [args]`):

```bash
# Managed tool configurations (.tool.ts) & packages
dotfiles tool list
dotfiles tool info fzf
dotfiles tool which fzf
dotfiles tool which --bin fzf
dotfiles tool install fzf
dotfiles tool dev list
dotfiles tool uninstall fzf
dotfiles tool update fzf
dotfiles tool update --interactive
dotfiles tool check --json
dotfiles tool validate fzf --json
dotfiles tool files fzf
dotfiles tool scaffold
dotfiles tool add owner/my-tool # example: a repository publishing my-tool.tool.ts
dotfiles tool make https://github.com/muesli/duf with config

# System, binary, and storage path queries
dotfiles path
dotfiles path list
dotfiles path get target
dotfiles path get binaries

# Interactive shell integration & collision audits
dotfiles shell init zsh
dotfiles shell audit

# 1Password-backed shell secrets
dotfiles secrets status
dotfiles secrets sync
dotfiles secrets load
dotfiles secrets env --shell zsh
dotfiles secrets clear

# Isolated dotfiles virtual environments
dotfiles venv list
dotfiles venv create myenv
dotfiles venv delete myenv

# System state, drift detection, and orchestration
dotfiles state generate
dotfiles state pull
dotfiles state diff
dotfiles state cleanup
dotfiles state log fzf --tail 50

# Download cache cleanup
dotfiles cache clear

# Web dashboard UI
dotfiles dashboard
dotfiles dashboard start --port 8080

# AI Agent skill definitions
dotfiles skill
dotfiles skill copy .agents/skills/

# Self-management
dotfiles self version
dotfiles self upgrade
dotfiles self upgrade --check

# Top-level convenience shortcuts
dotfiles g                     # shortcut for dotfiles state generate
dotfiles pull                  # shortcut for dotfiles state pull
dotfiles i fzf                 # shortcut for dotfiles tool install fzf
dotfiles u                     # shortcut for dotfiles tool update
dotfiles version               # shortcut for dotfiles self version
```

## Top-Level Shortcuts

For everyday convenience, the most high-frequency commands provide top-level root shortcuts (registered as hidden commands to preserve clean `--help` output) along with single-letter aliases:

| Shortcut                                   | Canonical Command                 | Description                                             |
| :----------------------------------------- | :-------------------------------- | :------------------------------------------------------ |
| `dotfiles generate`, `dotfiles g`          | `dotfiles state generate`         | Compile and link shims, symlinks, blocks, and templates |
| `dotfiles pull`                            | `dotfiles state pull`             | Update the configuration from git, then regenerate      |
| `dotfiles install [tool...]`, `dotfiles i` | `dotfiles tool install [tool...]` | Install one or all configured tools                     |
| `dotfiles update [tool...]`, `dotfiles u`  | `dotfiles tool update [tool...]`  | Upgrade tools to their latest available release         |
| `dotfiles version`                         | `dotfiles self version`           | Print the dotfiles CLI version                          |

Inside their respective domains, the same single-letter aliases are supported:

- `dotfiles state g` -> `dotfiles state generate`
- `dotfiles tool i` -> `dotfiles tool install`
- `dotfiles tool u` -> `dotfiles tool update`

## Batch Failures

Commands that process multiple tools report a tool's failure on stderr and continue
with the remaining tools, including when several tool names are supplied explicitly.
An unknown tool name is reported without preventing other requested tools from running.
The command exits 1 after processing if any tool failed; successful work is retained.
Configuration-load errors, an invalid dependency graph, cancellation, and failures of
shared resources can stop the command before every tool has been processed.

Generation still writes the combined shell scripts, CLI completion, and configured
shell-profile integration after a tool fails. A failed generation does not print `DONE`.
An invalid shell entry is reported and omitted while other entries are generated.
During dependency-ordered installation, a tool whose required provider failed is
reported and skipped, while independent tools continue. During uninstallation in
reverse dependency order, dependencies of a tool that could not be removed are kept.
Scaffolding also attempts every starter file and reports successful writes even when
another starter file cannot be checked, backed up, or written.

## Command Details

### `dotfiles cache`

Manage cached upstream archives and binaries under `paths.generatedDir/cache/downloads`.

#### `dotfiles cache clear`

Remove cached downloads for versions no longer installed. Keep downloads belonging
to a currently installed version of any tool, including downloads shared by tools.
Use the recorded installed versions, including pinned versions, rather than the
latest version available upstream. Accept no positional arguments or command-specific flags.

Successful installations record download ownership, including cache hits, and run
this cleanup automatically by default. Configure the policy with
[`downloader.pruneCache`](../configuration/project-configuration.md#downloader).
An explicit `--prune-cache=true` or `--prune-cache=false` overrides configuration
for the current command. Ownership is still
recorded with that flag, so a later manual clear can prune those versions.
Manual clearing bypasses the automatic policy and also works when
`downloader.cache.enabled` is false. Failed installations do not change ownership
or trigger pruning. Cleanup errors after an installation are warnings; errors
during manual clearing fail the command.

Match downloads cached before ownership tracking against recorded download URLs
and configured sources for installed versions. Scan both the current layout and
the older separate `metadata/` and `binaries/` layout. Remove entries without an
installed match and unusable current records. Keep shared legacy blobs whenever
any installed URL references them. If an older installation records only `latest`,
keep downloads from its configured release repository until a successful install
records a concrete version. Protect downloads used by an installation in progress.
The manual command reports the number of removed downloads and bytes reclaimed,
and warns about skipped unsafe or unrecognized entries, on stderr in both output
modes. It leaves other caches, installed binaries, and the installation registry
untouched. With `--dry-run`, report that cleanup was skipped and remove nothing.

```bash
dotfiles tool update --prune-cache=false
dotfiles cache clear --prune-cache=false # manual cleanup still runs
dotfiles cache clear --dry-run
```

### `dotfiles tool`

Commands that manage configured tools, lifecycles, and binary lookups.

#### `dotfiles tool list`

Lists all configured tools, including their installation method, status, version, and binaries.

- `--json`: Output tool list in JSON format.

#### `dotfiles tool info <tool>`

Displays detailed metadata, dependencies, configuration paths, and on-disk binary locations for a specific tool.

- `--json`: Output tool metadata and locations in JSON format.

#### `dotfiles tool which <name>`

Finds the `.tool.ts` configuration file that configures a tool or binary name. When passed `--bin`, resolves and prints the absolute path of the installed executable binary on disk.

- `--bin`: Output the path to the installed binary executable instead of the configuration file.
- `--json`: Output result in JSON format.

#### `dotfiles tool install [tool...]`

_(Alias: `i`, Root shortcuts: `dotfiles install`, `dotfiles i`)_

Installs the named tools, by tool name or by binary name. With no argument, installs every configured tool, in dependency order.

Named installation also refreshes the combined shell initialization from all active tools in dependency order, preserving other tools' shell setup without generating their other artifacts. A tool without an installation method reports `[<tool>] Generating configuration...` at INFO level on stderr; batch, quiet, and shim modes suppress that message. Reload the shell to activate the generated setup. A failure to write shell initialization makes installation fail.

Named disabled tools, including tools disabled by a non-matching platform block, are skipped with `[<tool>] Skipping installation: tool is disabled for this configuration` at INFO level on stderr. Skipping leaves the exit status at 0 and continues to the next named tool without installation or artifact generation. `--force` does not override a disabled tool. Batch installation skips disabled tools silently; quiet and shim modes suppress the INFO message.

- `-f, --force`: Force reinstallation even if already installed.
- `--shim-mode`: Quiet output, used by generated shims when they install on first use.

Registered [development tools](tool-dev.md) remain protected during install,
uninstall, and update, including forced operations. Disable their development
registration explicitly to resume managed installation.

#### `dotfiles tool dev`

Register a local build, list active registrations, or return a tool to its managed
installation. See [Development Builds](tool-dev.md) for the command syntax,
registration requirements, and maintenance behavior.

#### `dotfiles tool uninstall [tool...]`

Removes installed tools: runs each tool's installer uninstall, then removes what dotfiles recorded for it as [orphaned artifact cleanup](../configuration/getting-started.md#orphaned-artifact-cleanup) describes. With no argument, uninstalls every configured tool in reverse dependency order.

#### `dotfiles tool update [tool...]`

_(Alias: `u`, Root shortcuts: `dotfiles update`, `dotfiles u`)_

Updates installed tools to their latest available release. With no argument, updates all installed tools. Tools that are not installed, disabled tools, tools with no installation method, and tools with [`updateCheck.enabled: false`](../api-reference/core-api.md#updatecheckconfig) are skipped during batch updates. Passing a named tool whose `updateCheck.enabled` is `false` fails with an error and exits non-zero. Every other tool a batch update cannot update, such as one whose installation record cannot be read, is logged with its cause, and the update goes on to the next tool.

Exit status: 0 when every requested tool was updated or was left alone by design: already up to date, ahead of the latest release, pinned, not installed or disabled during a batch update, or skipped during a batch update because its installation method cannot check for updates. Non-zero when any tool could not be updated: its installation record could not be read, its update check failed, or its reinstall failed. Both named-tool updates and updating everything follow [batch failure handling](#batch-failures), logging each failure with its cause, processing the remaining tools, and then exiting non-zero. A tool name that is not configured or a named tool that is not installed also exits non-zero, including among several named tools; the remaining tools are still processed. `<binary> @update` from a shim exits with the status of `update`.

A tool whose configuration pins a version is not updated, whatever its installation method. A version is pinned when the one its installation asks for is anything other than `"latest"`, and it is named in one of two places:

- `.version()`, which counts as a pin whatever the installation method. `update` reports ``Tool "<tool>" is pinned to version `<version>`. Set version to "latest" in the tool config to enable updates``.
- An install parameter, for the methods that take one: `version` for `github-release`, `gitea-release`, `apt`, `dnf`, `pacman`, `npm` and `uv`, and `source.version` for `dmg` and `pkg` installed from a GitHub release. The parameter takes precedence over `.version()`, so when both are set it is the parameter that pins the tool, and `update` names it: ``Tool "<tool>" is pinned to version `<version>` by its "<parameter>" install parameter. Set "<parameter>" to "latest" in the tool config to enable updates``.

This holds for named tools, for updating everything, for `<binary> @update` from a shim, and for the dashboard's update action, with or without `--force`. Nothing is checked upstream or installed for the tool, `update` exits successfully, and the dashboard returns the same message as its error. [`tool check`](#dotfiles-tool-check-tool) still reports a newer upstream release for a pinned tool, since reporting installs nothing.

Some installation methods have no way to learn the latest version upstream: `manual`, `curl-binary`, `curl-tar`, `curl-script`, `zsh-plugin`, and `dmg`/`pkg` downloaded from a direct URL rather than a GitHub release. Nothing can tell whether such a tool is current, so `update` never reports it as up to date:

- Named tools (`dotfiles tool update <tool>`, `<binary> @update` from a shim, and the dashboard's update action): warns `Update check not supported for installer "<method>", performing regular install instead` and reinstalls the tool, with or without `--force`.
- Updating everything (no tool names): warns `Update check not supported for installer "<method>"` and skips the tool. With `--force` it is reinstalled like every other installed tool.

Reinstalling such a tool records the version the installer detects, such as through the `versionArgs` of [`curl-script`](../installation-methods/curl-script.md). If the installer detects none, the reinstall records a new `YYYY-MM-DD-HH-MM-SS` timestamp. It never records the version the previous installation left.

A tool installed at a version newer than the latest release upstream, such as a prerelease or a release upstream has since withdrawn, is never moved back to that older release. `update` reports `<installed> is ahead of the latest known version (<latest>)` and leaves the tool alone. With `--force` it reinstalls the installed version, announced as `Force updating: reinstalling installed version <installed>, which is ahead of the latest known version (<latest>)`. To move to the older release, run `dotfiles tool install --force <tool>`, which installs the release the configuration resolves.

A forced reinstall of a tool that had no update finishes with `Successfully reinstalled version <version>`; `Successfully updated to version <version>` is reported only for an update, or for a reinstall of a tool nothing could check.

A tool counts as up to date only when its installation method's query says so. The update check fails when that query fails, prints no version, or cannot tell a current package from a failed lookup. Examples are a registry that cannot be reached, an `apt`, `brew`, `dnf` or `pacman` package that is not installed, or a `github-release` or `gitea-release` tool without a valid `repo`. `dotfiles tool update <tool>` then fails with the query's error, which names the command and either what it printed or the line of its answer that decided. Updating everything logs `Update check failed: <error>` for the tool and moves on to the next one. `--force` does not bypass a failed check, named or not; `dotfiles tool install --force <tool>` reinstalls a tool without checking upstream.

Rolling release tags such as `latest` are retained as the installation target, including with `--force`. A timestamp recorded for an unversioned installation is not used in place of the upstream release tag.

The dashboard's update action makes the same decisions as `dotfiles tool update <tool>`. A failed check answers with the query's error and installs nothing, and a tool that is not installed is refused. A tool whose check finds no newer release is not reinstalled; it is reported as up to date, or as `<installed> is ahead of the latest known version (<latest>)` when the installed version is newer.

- `-f, --force`: Re-download and reinstall even if already up to date. A failed update check still fails the update.
- `-i, --interactive`: Check every installed tool, then choose which available updates to install from a menu. Nothing is selected at first. Space or `x` toggles a tool, `/` filters the list, Enter installs the selection, and Ctrl-C leaves without updating anything and without an error. Tools a batch update leaves alone are not offered. A tool whose check fails is logged before the menu opens, and the command exits non-zero at the end. Requires an interactive terminal and is refused with `AGENT=1`. Cannot be combined with tool names, `--force` or `--shim-mode`.
- `--shim-mode`: Used by generated shims running `<binary> @update`, which print nothing of their own. `update` then reports only what became of the tool: that it is pinned, already up to date, ahead of the latest release, moving to a new release, updated, or reinstalled without an update check. The progress of checking and installing is left out, and errors are reported as always.

#### `dotfiles tool check [tool...]`

Checks available updates from upstream releases without installing.

Active [development tools](tool-dev.md#maintenance-behavior) are reported without
querying upstream, including when `--installed` is supplied.

Each tool is reported with one status:

| Status             | Output                                                                 | Meaning                                                                                                                                                                                                                                                             |
| ------------------ | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `update-available` | `<tool>: update available (<installed> -> <latest>)`                   | A newer release counts as an update.                                                                                                                                                                                                                                |
| `up-to-date`       | `<tool>: up to date (<installed>)`                                     | The installed version is the latest, or no newer one counts as an update (the package manager says so, or [`updateCheck.constraint`](../api-reference/core-api.md#updatecheckconfig) excludes it).                                                                  |
| `ahead-of-latest`  | `<tool> (<installed>) is ahead of the latest known version (<latest>)` | The installed version is newer than the latest release upstream. [`tool update`](#dotfiles-tool-update-tool) never replaces it with the older release.                                                                                                              |
| `unsupported`      | `<tool>: update check not supported (<method>)`                        | The installation method cannot check for updates (see [`tool update`](#dotfiles-tool-update-tool)), or a [development registration](tool-dev.md#maintenance-behavior) protects the tool, so nothing was compared.                                                   |
| `not-installed`    | `<tool>: not installed (latest: <latest>)`, or `<tool>: not installed` | dotfiles has not installed the tool, so there is nothing to compare. The latest release is named when the installation method can find it without an installation. `brew`, `apt`, `dnf` and `pacman` can only describe an installed package, so they are not asked. |

In agent mode (`AGENT=1`) each tool is one line, `tool:<tool> status:<status> current:<installed> latest:<latest> cached:<true|false>`, or `tool:<tool> status:unsupported current:<installed> installer:<method>`. `current` is empty for a tool that is not installed.

A tool is reported as up to date only when its installation method's query says so. When the query fails, the check fails, whether the tool is installed or not (see [`tool update`](#dotfiles-tool-update-tool)); `tool check` logs `Update check failed: <error>` for that tool and leaves it out of its plain and agent-mode output. A tool whose installation record cannot be read is logged as `Reading the installation record failed: <error>` and left out the same way. Under `--json`, either is listed with the status `failed`.

Exit status: 0 unless the check of a tool failed, whatever the checks found, including an available update, a tool that is not installed, and an installation method that cannot check for updates. Disabled tools, tools with no installation method, and tools whose update checks are turned off with [`updateCheck.enabled`](../api-reference/core-api.md#updatecheckconfig) are skipped, named or not. Non-zero when the check of any tool failed or a named tool is not configured, following [batch failure handling](#batch-failures). `tool check` still checks and reports every other tool first, and under `--json` prints the whole array, including failed entries for unknown tool names, before exiting.

- `--installed`: Check only tools recorded as installed, excluding uninstalled tools before any upstream query. Without tool names, uninstalled tools are omitted; explicitly named uninstalled tools report `not-installed` without a latest version or a network request. Unknown names and unreadable installation records still fail. The default without this flag checks all configured tools.

For routine maintenance, run `dotfiles tool check --installed --json`; omit `--installed` when inspecting upstream versions for all configured recipes. Failed queries, including rate limits, retain `status: "failed"` and their error instead of being reported as current.

- `--json`: Output update status in JSON format. Each entry carries `tool`, `status`, `currentVersion`, `latestVersion`, and `cached`. `status` is one of the statuses above, or `failed` for a tool whose check failed, whose entry also carries `error`, the cause that was logged. `currentVersion` is absent for a tool that is not installed or whose installation record could not be read, and `latestVersion` when nothing upstream named one.

#### `dotfiles tool validate [tool]`

Validates tool configuration files for syntax, schema, or structural errors, then type-checks the TypeScript configuration.

A tool that breaks a [load-time check](../api-reference/core-api.md#naming-and-load-time-checks) fails the configuration load, as it does for every other command, so `validate` exits non-zero with that error instead of listing it among its findings (and prints no JSON under `--json`).

The type-check runs the TypeScript compiler over the CLI-owned `.generated/tsconfig.json` (regenerated first, so the bin-name registry is current) and reports each diagnostic as a validation error attributed to the tool whose `.tool.ts` it is in, with the file, line, and column. The compiler is the `tsc` binary declared by a configured tool -- the scaffolded `typescript.tool.ts` installs `microsoft/typescript-go` pinned to `typescript/v7.0.2` -- and is run from that tool's `current` directory; it is deliberately not exposed on PATH, so it never shadows another project's TypeScript. When no tool declares `tsc`, `validate` fails with a message naming `dotfiles tool scaffold` and `dotfiles tool install typescript`; when a tool declares `tsc` but is not installed yet, it fails naming `dotfiles tool install <tool>`. It never skips silently. A JavaScript-configured (`.js`) project has nothing to type-check, and `--dry-run` skips the step because the generated program is not written to disk; both are announced.

- `--json`: Output validation results in JSON format (type-check diagnostics appear in `errors`).

#### `dotfiles tool files [tool]`

Displays a tree view of files in the tool installation directory or lists all managed files.

- `--json`: Output file tree in JSON format.

#### `dotfiles tool scaffold [name]`

Writes starter `.tool.ts` configuration files into the primary tool configs directory, creating that directory if it does not exist. Loading a configuration never creates tool files. When a name is provided, generates a single starter `<name>.tool.ts` file.

An existing file or symlink, including a dangling symlink, is left untouched, so running it again adds what is missing without discarding local edits. With `--force`, a symlink is replaced at its own path; its destination is never overwritten. Batch scaffolding backs up an existing symlink before replacement.

Scaffolding loads the project configuration without evaluating existing tool configurations, so a broken tool file does not prevent its repair. Errors in the project configuration still fail the command.

The bundled `dotfiles.tool.ts` starter refreshes the exported skill after every installation, reinstall, or tool update. Its awaited hook runs the newly installed binary's [`skill copy`](#dotfiles-skill-copy-path) command against `.agents/skills` under the configured `paths.dotfilesDir`, independent of the current working directory. An export failure fails the installation command. Merely scaffolding or updating the CLI outside this tool does not run the hook.

An older starter remains unchanged and is reported as outdated. To adopt the current starters, review the existing tool files and run `dotfiles tool scaffold --force`; edited files are backed up before replacement. Custom tool configurations only gain this behavior when you add an equivalent hook yourself.

- `-f, --force`: Overwrite tool configurations that already exist.

#### `dotfiles tool add <owner/repo>`

Downloads a remote tool configuration into the first configured `toolConfigsDir` directory (normally `tools/` in your dotfiles project). The tool name is the repository name: a repository named `my-tool` must publish `my-tool.tool.ts`.

Accepted argument forms, using an example repository `owner/my-tool`:

```bash
dotfiles tool add owner/my-tool
dotfiles tool add https://github.com/owner/my-tool
dotfiles tool add http://github.com/owner/my-tool
dotfiles tool add github.com/owner/my-tool
dotfiles tool add owner/my-tool.git
dotfiles tool add owner/my-tool/
dotfiles tool add owner/my-tool.tool.ts
```

The `.git`, trailing `/`, and `.tool.ts` forms also work with the GitHub URL prefixes above. Do not combine `.git` with a trailing `/`: `.git` is stripped before `/`, so `owner/my-tool.git/` retains `.git` in the repository name and requests `my-tool.git.tool.ts` from `owner/my-tool.git`. A `.tool.ts` suffix selects the repository `owner/my-tool`, not a path inside it. File browser URLs containing `/blob/` or `/tree/` and subdirectory paths are not accepted. There is no option for selecting a branch.

**Remote repository layout:** Place `<repo-name>.tool.ts` at the root of the repository's default branch, exporting a default `defineTool` configuration. For the example above:

```text
my-tool/                 # repository, on its default branch
└── my-tool.tool.ts
```

The command requests only this root file. It does not search `tools/` or `.dotfiles/`, select another branch, or copy companion files used by imports, symlinks, templates, or shell configuration. Provide any required companion files separately. An upstream binary repository is usable only if it also publishes the required tool configuration at this location.

Fails with an error if the remote configuration is missing or the local file or symlink already exists without `--force`. A dangling symlink also counts as an existing configuration. With `--force`, the symlink itself is replaced without writing through to its destination. Existing tool configurations are not evaluated before the download; the project configuration must still be valid.

- `-f, --force`: Overwrite existing tool configuration.

**After adding:** `tool add` only downloads the configuration. It does not generate shims or completions, load shell configuration, or install the tool binary. Review the downloaded configuration before generating or installing it, then run:

```bash
# Continue the owner/my-tool example from your dotfiles project
dotfiles generate           # generate shims, completions, and shell integration
dotfiles install my-tool    # install the configured tool immediately
```

`dotfiles generate` and `dotfiles install` are shortcuts for [`state generate`](#dotfiles-state-generate) and [`tool install`](#dotfiles-tool-install-tool). Alternatively, run a binary declared with a shim to trigger installation on first use; its name can differ from `my-tool`. Ensure your generated shell configuration is [loaded](../configuration/getting-started.md#load-generated-config) when using shell aliases, functions, or completions.

#### `dotfiles tool make <request...>`

Starts the AI coding assistant configured as [`ai.harness`](../configuration/project-configuration.md#ai) and asks it to create a `.tool.ts` configuration for the request. The request is usually a repository URL, optionally followed by further wishes. Every argument is joined with single spaces into one request, so it needs no quoting:

```bash
dotfiles tool make https://github.com/muesli/duf
dotfiles tool make https://github.com/muesli/duf with config
```

The assistant receives instructions to:

1. Read this skill with `dotfiles skill`, follow its tool-creation procedure, and export the reference files with `dotfiles skill copy` to read them.
2. Run every `dotfiles` command with `--config <path>` naming the configuration file in use.
3. Create the tool file in the first configured `toolConfigsDir` directory, following the layout of the tool files already there.
4. When the tool reads a configuration file from the home directory, create that file beside the tool file, prefilled with the tool's documented settings, and link it into place with [`.symlink()`](../api-reference/shell-integration.md#symbolic-links).
5. Run `dotfiles generate` and fix every error it reports.

Each of these commands names the `dotfiles` program that is running `tool make`, the way the generated shell integration does, rather than whichever `dotfiles` the assistant would find on `PATH`, and the configuration path is shell-quoted.

The assistant runs from the directory holding the configuration file and shares the terminal: it reads your input and writes its output directly, and an interrupt (`Ctrl-C`) goes to the assistant without ending `dotfiles`. There is no timeout. `tool make` exits with the assistant's exit status; when the status is not 0 it also reports the status on stderr. When the assistant cannot be started or is ended by a signal, `tool make` reports why and exits 1. `dotfiles` itself writes nothing else while the assistant runs.

Fails before starting anything when the request is empty, when `ai.harness` is not set, or when it has no `"PROMPT"` element or no executable before one.

- `--dry-run`: Print the instructions to stdout and log the configured command on stderr instead of starting the assistant.

---

### `dotfiles path`

Queries configured system, target, binary, cache, and storage directories.

With no arguments, `dotfiles path` prints all resolved directories. Specifying a path name (or using `dotfiles path get <name>`) prints that specific directory path.

Supported directory names: `target`, `binaries`, `devTools`, `cache`, `dotfiles`, `generated`, `toolConfigs`, `shellScripts`, `home`. `devToolsDir` is also accepted for the development store.

- `--json`: Output paths in JSON format.

#### `dotfiles path list`

Prints all resolved configuration and runtime directories.

- `--json`: Output directory list in JSON format.

#### `dotfiles path get <name>`

Prints the absolute path of a specific configuration or runtime directory.

- `--json`: Output result in JSON format.

---

### `dotfiles shell`

Interactive shell integration, PATH exports, completion scripts, and collision audits.

#### `dotfiles shell init [shell]`

Emits shell export strings and initialization hooks (similar to `brew shellenv`). Supports `zsh`, `bash`, `powershell` (or `pwsh`), and `fish`.

#### `dotfiles shell audit`

Reports every shim `dotfiles state generate` would have to write over an existing non-shim file in `paths.targetDir`. Run it before `dotfiles state generate --overwrite`. (Cross-tool alias, function, and binary conflicts are checked by [`dotfiles tool validate`](#dotfiles-tool-validate-tool).)

Filesystem inspection errors follow [batch failure handling](#batch-failures):
other paths are still audited, confirmed conflicts are reported, and the command
exits 1. An incomplete audit does not print a no-conflicts success message. Under
`--json`, the report lists confirmed conflicts; stderr diagnostics and the nonzero
exit status indicate incomplete inspection.
Existing files can also be inspected with [`--dry-run`](#global-flags).

- `--json`: Output conflict analysis in JSON format.

---

### `dotfiles secrets`

Manage 1Password-backed shell environment variables declared with [`secret()`](../api-reference/shell-integration.md#1password-secrets) and configured via [`secrets`](../configuration/project-configuration.md#secrets).

#### `dotfiles secrets status`

Reports `op` CLI availability, authentication mode, encrypted cache state (`fresh`, `empty`, `stale`, `expired`, `locked`, `unavailable`, `disabled`, `corrupt`, `error`), and declared secret variables without ever printing secret values.

- `--json`: Output secret status report in JSON format.

#### `dotfiles secrets sync`

Evaluates the configuration, writes `.generated/secrets-manifest.json`, resolves all declared `op://` references via `op` CLI, and updates `.generated/cache/secrets.enc` with the encryption key stored in the OS keyring (exits nonzero if cache persistence fails). Accepts `--dry-run` (reports planned secret count without invoking `op`).

#### `dotfiles secrets load`

Loads declared secrets into the current interactive shell session via the generated `dotfiles()` shell wrapper (`--shell <zsh|bash|powershell>`, `--refresh`). Fails with an `eval` hint if called outside the generated wrapper.

#### `dotfiles secrets env`

Emits quoted shell `export` (Zsh/Bash) or `$env:` (PowerShell) statements plus `__DOTFILES_SECRETS_HASH` and `__DOTFILES_SECRETS_AUTH` on stdout, serving from `.generated/cache/secrets.enc` when fresh or falling back to `op` when permitted (on partial batch failure, emits resolved exports without completion markers and exits nonzero).

- `--shell <shell>`: Target shell (`zsh`, `bash`, `powershell`; auto-detected from `$SHELL` when omitted).
- `--manifest <path>`: Read `.generated/secrets-manifest.json` directly, bypassing TypeScript/Goja configuration loading and SQLite (fast path used at shell startup).
- `--refresh`: Bypass the encrypted local cache and re-fetch values from 1Password.

#### `dotfiles secrets clear`

_(Alias: `lock`)_

Removes the encryption key from the OS keyring and deletes `.generated/cache/secrets.enc`. Skipped when `--dry-run` is set.

---

### `dotfiles venv`

Manages isolated dotfiles environments -- a directory with its own `dotfiles.config.ts`, `tools/` and `XDG_CONFIG_HOME`, activated by prepending its bin directory to PATH. See [virtual-environments.md](../configuration/virtual-environments.md). It is the dotfiles equivalent of a Python virtual environment, not a Python one.

#### `dotfiles venv list`

Lists detected virtual environments in the current working directory and indicates which environment is currently active.

- `--json`: Output environment list in JSON format.

#### `dotfiles venv create [name]`

Creates an environment directory, named `env` by default.

#### `dotfiles venv delete [name]`

Removes an environment directory. On an interactive terminal it first asks `Delete environment at '<dir>'? [y/N]` and only `y` or `yes` deletes; anything else cancels. Without a terminal to ask on (pipes, CI, `AGENT=1`) it refuses and exits non-zero instead of deleting.

- `-f, --force`: Skip the confirmation prompt. Required when there is no interactive terminal.

---

### `dotfiles state`

System state, drift detection, and orchestration.

#### `dotfiles state generate`

_(Alias: `g`, Root shortcuts: `dotfiles generate`, `dotfiles g`)_

Writes the shims, symlinks, copies, shell initialization scripts and completions the configuration calls for, and removes the artifacts of declarations that have gone.

- `--overwrite`: Replace files that the generator did not create, instead of leaving them in place. See [`shell audit`](#dotfiles-shell-audit) for finding them first.
- `--skip-secrets`: Skip post-generation synchronization of `.generated/cache/secrets.enc` (still writes `.generated/secrets-manifest.json` and shell loaders).

#### `dotfiles state pull`

_(Root shortcut: `dotfiles pull`)_

Updates the configuration from its git repository, then runs [`state generate`](#dotfiles-state-generate) against the updated files. Accepts no positional arguments.

- The repository is the git work tree containing the configuration file, found with `git rev-parse --show-toplevel` after following symlinks, so a `~/.dotfiles.config.ts` symlinked into a checkout pulls that checkout. The configuration file is chosen the same way as for every other command (`--config`, the active virtual environment, then the working directory).
- The current branch is updated with `git pull --ff-only --no-rebase`: it moves forward to its upstream branch or not at all, whatever `pull.rebase` is configured to. Diverged history (local commits while the upstream branch also moved on), uncommitted changes the update would overwrite, a detached `HEAD`, and a branch without an upstream make git refuse; the command then exits 1 without generating. A branch that is only ahead of its upstream is left unchanged and generation runs. Uncommitted changes git can keep are kept.
- A configuration that is not inside a git repository, or a missing `git` executable, is an error, and nothing is generated.
- git's output is logged on stderr, prefixed with `|`, at the default log level; `--quiet` hides it. git runs attached to the terminal without a timeout, so it can ask for credentials or an SSH key passphrase.
- `--dry-run` checks that the configuration is in a git repository, skips the pull, and simulates generation against the current checkout.
- `--overwrite`: Passed to generation; see [`state generate`](#dotfiles-state-generate).
- `--skip-secrets`: Passed to generation; see [`state generate`](#dotfiles-state-generate).

#### `dotfiles state diff [tool]`

Inspects 3-way differences and drift status between repository declarations, the files currently on disk, and the recorded base state in SQLite.

Reports state across all symlinks, copies, templates, and managed blocks: `in-sync`, `local-drift`, `upstream-update`, `conflict`, `missing`, or `unmanaged`. When differences exist, prints a unified line diff.

- `--json`: Output drift evaluation and diffs in JSON format.

#### `dotfiles state cleanup`

Runs [orphaned artifact cleanup](../configuration/getting-started.md#orphaned-artifact-cleanup) for tools that are removed, disabled, or excluded by hostname, including tools with recorded files but no installation record. It uses the same package-identity and artifact-ownership rules as `dotfiles state generate`. Artifacts of active tools are reconciled by `dotfiles state generate`.

#### `dotfiles state log [tool]`

Displays file operations and installation log entries.

- `-n, --tail <N>`: Number of lines to show from the end of the disk log fallback (`usage.log` / `dotfiles.log`) when no SQLite operation history is present (default: `50`).
- `--since <YYYY-MM-DD>`: Only show operations recorded on or after that date.
- `--type <kind>`: Filter by file kind (`shim`, `binary`, `symlink`, `copy`, `config`, `completion`, ...).
- `--status`: Show current file states for tools instead of operation history.
- `--json`: Output log entries in JSON format.

With `--status`, registry and filesystem inspection errors follow
[batch failure handling](#batch-failures). An entry whose file or target cannot be
inspected is reported on stderr and omitted from the status output in every mode;
it is never labeled `MISSING`. Other entries are still reported, and the command
exits 1. A failure listing registered tools stops the status command because the
tool list is unavailable. A confirmed missing file or target remains a normal
status result.

---

### `dotfiles dashboard`

Launches the local web dashboard visualization client and server.

- `-p, --port <port>`: Dashboard HTTP port (default: `8080`).
- `-H, --host <address>`: Address to bind to (default: `127.0.0.1`).

#### `dotfiles dashboard start`

Starts the local HTTP dashboard server and prints its URL.

---

### `dotfiles skill`

Prints the embedded `dotfiles` skill's complete `SKILL.md`, including frontmatter,
to stdout. Output is identical in human and agent modes. It works offline without
configuration files or credentials. Output-write failures return an error.
The command takes no positional arguments or command-specific flags.

#### `dotfiles skill copy <path>`

Extracts the single bundled `dotfiles` skill and its references into `<path>/dotfiles`.
It includes tool-creation instructions for `~/.dotfiles`, preferring GitHub release
binaries and Bun for npm packages. Existing bundled files are overwritten with
the embedded contents.

---

### `dotfiles self`

CLI binary version and upgrade management.

#### `dotfiles self version`

Prints the CLI version string.

#### `dotfiles self upgrade [version]`

Upgrades or downgrades the `dotfiles` CLI binary from GitHub Releases. With a version argument, moves to exactly that release.

- `--check`: Check for available updates without applying them.
- `-f, --force`: Re-download and reinstall even if already up to date.
- `--prerelease`: Consider prereleases when looking for the latest version.

---

## Configuration Lookup

An explicit `--config` selects its named file. Relative paths are resolved from the
working directory. When omitted, configuration lookup checks the active virtual
environment (`DOTFILES_ENV_DIR`) before the working directory, using the supported
default configuration filenames. A parent Go module does not change that lookup.
The explicit development-root fallback is documented under
[CLI development invocation](development.md#cli-development-invocation).

## Global Flags

The following flags are available on all commands:

- `-c, --config <path>`: Path to configuration file. When omitted, auto-discovers `dotfiles.config.ts`, `.dotfiles.config.ts`, `dotfiles.config.js`, or `.dotfiles.config.js` (see [Configuration Lookup](#configuration-lookup)).
- `-d, --dry-run`: Simulate operations using an in-memory filesystem overlay and an isolated snapshot of the existing installation registry. Existing source and destination contents, installed tools and recorded file operations remain visible. Filesystem changes and registry writes affect only these private copies. A missing registry starts empty; an unreadable registry fails. Generated files and installation state on disk remain unchanged.
- `--prune-cache <bool>`: Override automatic cleanup after successful installs. When omitted, use [`downloader.pruneCache`](../configuration/project-configuration.md#downloader), whose default is `true`. See [cache cleanup](#dotfiles-cache-clear) for retention and manual clearing.
- `--trace`: Enable source location tracing in logs.
- `--log <level>`: Set log level (`verbose`, `default`, `quiet`).
- `--platform <os>`: Override target platform (`macos`, `linux`, `windows`; `darwin` is accepted as a spelling of `macos`). Any other value is rejected.
- `--arch <arch>`: Override target architecture (`amd64`, `arm64`; `x86_64` and `x64` are accepted as spellings of `amd64`, `aarch64` of `arm64`). Any other value is rejected.
- `--libc <libc>`: Override the detected C library (`gnu`, `musl`, `unknown`), which is what [`ctx.systemInfo.libc`](../api-reference/context-api.md#ctxsysteminfo) reports on a Linux target. Off Linux there is no C library to select, so the flag is ignored and `libc` stays `unknown`. Any other value is rejected.
- `-v, --verbose`: Enable verbose logging.
- `-q, --quiet`: Enable quiet logging.
- `--version`: Print the version and exit, like `dotfiles self version`.

`--platform`, `--arch` and `--libc` resolve to one target that governs the whole run: the configuration is loaded for it, `install` selects release assets for it, and every [hook](../api-reference/lifecycle-hooks.md) and function-valued install parameter reports it through [`ctx.systemInfo`](../api-reference/context-api.md#ctxsysteminfo). Each flag that overrides what the machine reports is warned about, because the output of a run carried out for another machine otherwise looks like this machine's.

## Dual-Mode Output (`AGENT=1`)

The CLI automatically adapts its output stream based on the `AGENT` environment variable:

- **Agent Mode (`AGENT=1`)**: Token-conservative output designed for LLMs and automated agents:
  - JSON (`--json`) is minified onto a single line with zero extra whitespace.
  - Directory trees (`dotfiles tool files`) render using compact indented bullets (`* file`).
  - Terminal dividers and decorative whitespace are omitted.
  - Query outputs emit flat key-value pairs, such as the lines of [`tool check`](#dotfiles-tool-check-tool).
  - ANSI colors in diagnostic logs are suppressed.
- **Human Mode (`AGENT=0` or unset)**: Visually polished interactive output:
  - JSON (`--json`) is pretty-printed with 2-space indentation.
  - Directory trees render with box-drawing glyphs (`├─`, `└─`, `│  `).
  - Validation tags use structured tags (`[OK]`, `[WARN]`, `[ERROR]`).

## Shell Completions

`dotfiles state generate` writes the CLI's own zsh completion script, so no tool configuration has to declare it.

- The script is written to `${shellScriptsDir}/zsh/completions/_dotfiles`. `shellScriptsDir` defaults to `${generatedDir}/shell-scripts`, and the generated `main.zsh` adds that `completions` directory to `fpath`.
- Subcommands that take a tool name (`tool info`, `tool install`, `tool update`, `tool uninstall`, `tool check`, `tool which`, `tool files`, `tool validate`, `tool dev use`, `tool dev off`, `state diff`, `state log`, plus root shortcuts `install` and `update`) complete it from the configured tools; `tool which` also completes configured binary names.
- Reload completions with `autoload -U compinit && compinit` (or restart your shell) after running `dotfiles state generate`.
- `dotfiles completion zsh` still prints the same script for manual use.
