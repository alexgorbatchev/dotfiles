# API Reference

Reference for the public API available in `@alexgorbatchev/dotfiles`.

## Exports

```typescript
import {
  Architecture, // Architecture enum
  dedentString, // Utility function and tagged template for dedenting
  dedentTemplate, // Alias of dedentString for tagged template dedenting
  defineConfig, // Create project configuration
  definePlugin, // Create typed project plugins
  defineTool, // Create tool configurations
  Libc, // Linux C library enum (Gnu, Musl, Unknown)
  Platform, // Platform enum for cross-platform configs
  secret, // Secret reference for shell.env() (see shell-integration.md)
} from "@alexgorbatchev/dotfiles";

import type {
  ConfigFactory,
  IAfterDownloadContext,
  IAfterExtractContext,
  IAfterInstallContext,
  IBeforeInstallContext,
  IConfigContext,
  IDownloadContext,
  IExtractContext,
  IHookContext,
  IInstallFunction,
  IPlatformConfigBuilder,
  IPlatformInstallFunction,
  IToolConfigBuilder,
  IToolConfigContext,
} from "@alexgorbatchev/dotfiles";
```

Authoring helper types used by `defineTool` callbacks are also exported from the top-level package, including:

- `ConfigFactory`
- `IConfigContext`
- `IInstallFunction`
- `IPlatformInstallFunction`
- `IToolConfigBuilder`
- `IPlatformConfigBuilder`
- `IToolConfigContext`
- `IHookContext` (base context shared by all lifecycle hooks)
- `IBeforeInstallContext` (`before-install` hook context)
- `IAfterDownloadContext` / `IDownloadContext` (`after-download` hook context)
- `IAfterExtractContext` / `IExtractContext` (`after-extract` hook context)
- `IAfterInstallContext` (`after-install` hook context)

## defineTool

Creates a tool configuration.

```typescript
export default defineTool((install, ctx) => install("github-release", { repo: "owner/tool" }).bin("tool"));
```

### Parameters

- `install(method, params)` - Function to select installation method
- `install(method)` - Some methods (e.g. `manual`) can be called without params
- `install()` - Configuration-only tool (no installation method)
- `ctx` - Context object with `projectConfig`, `toolName`, `systemInfo`

### Naming and Load-Time Checks

The tool is named after its file with `.tool.ts` removed, so `tools/ripgrep.tool.ts` defines `ripgrep`. A file named just `.tool.ts` leaves the tool without a name and fails the load, naming the file. Every tool is checked as the configuration loads, and the first tool that breaks a rule fails the whole load, so no command runs against a partly valid configuration. The rules for file and shell-script declarations are listed under [Declaration Checks](shell-integration.md#declaration-checks).

The method passed to `install(method, ...)` must be one of the [installation methods](../installation-methods/overview.md). Any other name, such as `github-releases` for `github-release`, fails the load with an error that names the tool file, the value, and the valid methods, even in a file that is never type-checked. Both active and inactive `.platform()` or `.arch()` blocks are validated when the configuration loads, while `--platform` and `--arch` select which branch is active. `install()` with no method is a configuration-only tool and loads.

### Builder Methods

| Method                        | Description                                                                                           |
| ----------------------------- | ----------------------------------------------------------------------------------------------------- |
| `.bin(name, pattern?)`        | Define one binary, with an optional match pattern (`string \| RegExp`)                                |
| `.bin(name, options)`         | Same, with `{ pattern?, shim? }`; `shim: false` installs the binary without a PATH shim               |
| `.version(v)`                 | Set version (`'latest'` or specific)                                                                  |
| `.dependsOn(...bins)`         | Declare binary dependencies                                                                           |
| `.symlink(src, dest, opts?)`  | Link a file or directory into place ([details](shell-integration.md#symbolic-links))                  |
| `.copy(src, dest, opts?)`     | Copy a file or directory into place instead of linking it ([details](shell-integration.md#copies))    |
| `.ensureDir(path, opts?)`     | Ensure a directory exists with the declared permissions ([details](shell-integration.md#directories)) |
| `.block(target, opts)`        | Own a managed block region within a shared file ([details](shell-integration.md#managed-blocks))      |
| `.template(src, dest, opts?)` | Render a template file with 3-way drift resolution ([details](shell-integration.md#templates))        |
| `.updateCheck(config)`        | Record update-check settings on the tool (see below)                                                  |
| `.hook(event, fn)`            | Lifecycle hooks ([details](lifecycle-hooks.md))                                                       |
| `.shell(fn)`                  | Shell configuration across all supported shells (Zsh, Bash, PowerShell)                               |
| `.zsh(fn)`                    | Zsh shell configuration                                                                               |
| `.bash(fn)`                   | Bash shell configuration                                                                              |
| `.powershell(fn)`             | PowerShell configuration                                                                              |
| `.platform(p, fn)`            | Platform-specific overrides                                                                           |
| `.platform(p, a, fn)`         | Overrides for one platform and architecture                                                           |
| `.arch(a, fn)`                | Architecture-specific overrides, on any platform                                                      |
| `.sudo()`                     | Require an interactive sudo step during install                                                       |
| `.disable()`                  | Skip tool during generation (logs warning)                                                            |
| `.hostname(pattern)`          | Restrict tool to specific hostname(s) (`string \| RegExp`)                                            |

Every method above is also available inside a `.platform()` or `.arch()` callback, on
the `IPlatformConfigBuilder`, except `.platform()` and `.arch()` themselves: the blocks
do not nest.

`.depends()` is accepted as another spelling of `.dependsOn()`. Prefer `.dependsOn()`;
the two record the same thing.

A tool that is `.disable()`d, or whose `.hostname()` pattern does not match the machine,
is skipped with a warning, and whatever it generated before, its downloaded binaries
included, is removed on the next `dotfiles generate` as
[orphaned artifact cleanup](../configuration/getting-started.md#orphaned-artifact-cleanup)
describes -- the configuration is kept, the artifacts are not.
An active [development registration](../getting-started/tool-dev.md) protects the
tool from this cleanup until that registration is disabled explicitly.

#### `.bin(name)` runtime behavior

An active [development registration](../getting-started/tool-dev.md) takes priority
over the managed installation behavior below. Its shim runs the registered build
and reports a missing build instead of falling back to another executable.

A tool provides exactly the binaries it declares with `.bin()`. A tool that declares none, such as a configuration-only tool or an application installed without a command, provides no binary: nothing is shimmed, linked or recorded under its name, and its name never collides with another tool's binary. `.dependsOn()` can still name such a tool by its tool name.

Declaring `.bin(name)` generates a shim for `name` in `paths.targetDir`. The one exception is a `manual` tool with neither `binaryPath` nor a `before-install` hook: nothing could ever place a binary where the shim would point, so no shim is written and `dotfiles generate` warns; such a command comes from shell functions instead (see [manual.md](../installation-methods/manual.md)).

Externally-managed installers (`apt`, `brew`, `dnf`, `dmg`, `npm`, `pacman`, `pkg`) follow the same rule: declare `.bin()` for every executable the package provides, exactly as for any other method. The shim targets `<binariesDir>/<tool>/current/<name>`; after installation dotfiles records where the package manager placed each binary (for example `/opt/homebrew/bin/htop`) and links `current/<name>` to it, so a shim run before installation installs the tool and then executes the freshly installed binary. A tool that is not installed is never shimmed to a same-named binary found elsewhere, such as `/usr/bin/<name>`: that would run a program dotfiles did not install and keep the shim from ever installing the tool. When an installed tool's `current/<name>` and recorded binary are both missing, the shim runs the binary of that name on PATH, and `dotfiles install` and `dotfiles generate` warn that dotfiles did not install it; that binary is never recorded as the tool's own.

- Running the shim auto-installs the tool on first use (if needed)
- Running `{binary} @update` triggers a shim-driven update flow
- Shim invocations record best-effort last-used activity to help identify forgotten tools
- A shim names the bash that runs it by absolute path: `dotfiles generate` writes the first `bash` on PATH (or in `/usr/bin`, `/usr/local/bin`, `/bin` or `/opt/homebrew/bin`) that is not one of its own shims, so the shim starts even under a PATH without bash, as from launchd or cron. Generation fails when it finds no bash. That path belongs to the machine that ran `generate`, so a dotfiles directory shared between machines needs `dotfiles generate` on each of them; copying `.generated/` to a machine whose bash lives elsewhere leaves every shim unable to start
- Removing a `.bin(name)` declaration and rerunning `dotfiles generate` cleans up the stale shim automatically
- `.bin(name, { shim: false })` declares the binary without a shim: it is installed under the tool's `current` directory and remains a `dependsOn()` target, but nothing is written to `paths.targetDir` (this is how the scaffolded `typescript.tool.ts` keeps `tsc` off PATH)
- During `dotfiles generate`, declared binaries, aliases, and functions are checked for shadowing against external system commands on PATH and shell builtins; see [Troubleshooting](../configuration/troubleshooting.md#shadow-warnings-during-generate)

Usage tracking is enabled by default. Each shim invocation updates the modification time of one zero-byte marker per tool/binary using a shell builtin. Repeated invocations do not grow a log or start a logging process. Project-aware commands and dashboard reads refresh the recorded last-used time; occasional missed observations are acceptable. Existing event logs are imported for their latest timestamps and removed only after that import commits. Regenerate existing shims with `dotfiles generate` to switch them to markers.

The dashboard shows last-used activity rather than invocation counts. “No usage recorded” is a prompt to investigate, not proof a tool was never used: direct binary calls and binaries without shims are not observed. Tracking never removes tools automatically. Set `DOTFILES_LOCAL_USAGE_TRACKING=0` to disable new observations; existing history remains.

#### Binary patterns

For a method that unpacks an archive, the second argument of `.bin()` says where in the
unpacked tree the executable is. Without one, the pattern is `{,*/}<name>`: the binary at
the archive root or exactly one directory down.

A pattern is matched against each file's path relative to the archive root, with `*` and
`?` matching anything but `/`, `[abc]`, `[a-z]` and `[!abc]` character classes, and
nestable `{a,b}` alternation. `**`, numeric ranges such as `{1..3}` and extglob are not
supported, and directories never match.

| Pattern             | Matches                            |
| ------------------- | ---------------------------------- |
| `'tool'`            | Exactly `tool` at the archive root |
| `'*/bin/tool'`      | `tool` in any directory's `bin`    |
| `'tool-*/bin/tool'` | A versioned directory's `bin`      |

When several files match, the one that is executable and named after the binary wins,
then any executable, then a file named after the binary, then the first match in path
order.

A match that is a symlink is judged by the file its links finally name, which must be a
regular file. dotfiles makes the binary executable only when that file is inside the
directory it searched. A link out of an unpacked archive (a `.dmg` volume keeps its
links, including ones pointing anywhere on the machine) fails the installation with an
error naming the link and its target. A `curl-script` staging directory or a
`cargo install --root` may leave the binary as a link to the tool's own files
elsewhere: the link is kept, the file it names is left as it is, and the installation
fails if that file is not executable.

A `manual` or `curl-script` tool that sets `binaryPath` installs that one file and
searches nothing, so a pattern cannot be combined with it; see
[binaryPath and Binary Patterns](../installation-methods/manual.md#binarypath-and-binary-patterns).

#### `.updateCheck(config)`

Records `{ enabled?: boolean, constraint?: string }` on the tool configuration.
Platform overrides merge it field by field.

`enabled: false` takes the tool out of update checks and updates: `dotfiles tool check` skips it,
bulk `dotfiles tool update` excludes it, targeted updates (`dotfiles tool update <tool>`
and the dashboard update route) are refused, and the dashboard reports no update for it without
asking the installer. Omitted, it is checked.

`constraint` is a semver range (`^1.2.3`, `~1.2.0`, `>=1.0.0`, or an exact version) that
bounds which releases count as an available update. A release outside the range is still
reported as the latest version upstream, but not as an update: with `~1.2.0` installed at
`1.2.3`, `1.2.9` is an update and `1.3.0` is not.

`dotfiles install` is unaffected by `updateCheck`. To hold a tool at one version, pin it
with `.version()`, or with the version install parameter of a method that takes one:
`dotfiles install` installs that version, and `dotfiles update` refuses the tool
([`tool update`](../getting-started/cli-reference.md#dotfiles-tool-update-tool)).

### Base Install Parameters

Every installation method accepts this parameter in addition to its own:

| Parameter | Type      | Description                                                   |
| --------- | --------- | ------------------------------------------------------------- |
| `auto`    | `boolean` | Install during `dotfiles generate` as well (default: `false`) |

When `auto: true`, the tool is installed during `dotfiles generate` without requiring a separate `dotfiles install` step, together with the tools it depends on.

Lifecycle hooks are registered with `.hook()` (see [lifecycle-hooks.md](lifecycle-hooks.md)), not through an install parameter. An `env` parameter exists only for `curl-script`, whose installer runs a script; see [curl-script.md](../installation-methods/curl-script.md).

### Shell Configuration

The shell methods (`.shell`, `.zsh`, `.bash`, `.powershell`) receive a configurator:

```typescript builder
.zsh((shell) =>
  shell
    .completions('completions/_tool')
    .env({ VAR: 'value' })
    .aliases({ t: 'tool' })
    .always(/* zsh */`
      function my-func() { tool "$@"; }
    `)
)
```

| Shell Method                   | Description                                                                                                      |
| ------------------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `.completions(path \| config)` | Completion file, or `{ cmd }` run against the installed binary (generated after install only)                    |
| `.env(obj)`                    | Environment variables (PATH prohibited - use `.path()`)                                                          |
| `.path(dir)`                   | Add directory to PATH (deduplicated)                                                                             |
| `.aliases(obj)`                | Shell aliases                                                                                                    |
| `.functions(obj)`              | Shell functions                                                                                                  |
| `.sourceFile(path)`            | Source a file (skips if missing)                                                                                 |
| `.sourceFunction(name)`        | Source output of a function defined via `.functions()`                                                           |
| `.source(content)`             | Source stdout of inline shell code                                                                               |
| `.always(script)`              | Script run on every shell init                                                                                   |
| `.once(script)`                | Script written to a generated once-file, attributed to its `.tool.ts` source, then removed after first execution |

**Completions examples:**

```typescript shell
.completions('completions/_tool')                    // Static path (relative to toolDir)
.completions(`${ctx.currentDir}/completions/_tool`)  // Absolute path (from extracted archive)
.completions({ cmd: 'tool completion zsh' })         // Generated by running the installed binary
```

## defineConfig

Creates project configuration. See Project Configuration section.

```typescript
export default defineConfig(() => ({
  paths: { dotfilesDir: "~/.dotfiles" },
}));
```

## Platform

Enum for platform-specific configurations.

```typescript
import { defineTool, Platform } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("github-release", { repo: "owner/tool" })
    .bin("tool")
    .platform(Platform.MacOS, (install) => install("brew", { formula: "tool" })),
);
```

| Value              | Description     |
| ------------------ | --------------- |
| `Platform.Linux`   | Linux systems   |
| `Platform.MacOS`   | macOS           |
| `Platform.Windows` | Windows systems |
| `Platform.All`     | All platforms   |

## Architecture

Enum for architecture-specific configurations.

| Value                 | Description                      |
| --------------------- | -------------------------------- |
| `Architecture.X86_64` | Intel/AMD 64-bit                 |
| `Architecture.Arm64`  | ARM 64-bit (Apple Silicon, etc.) |
| `Architecture.All`    | All architectures                |
