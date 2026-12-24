# Shell Integration

Configure shell environments, aliases, completions, and functions.

## Shell Methods

| Method                  | Shell                                        |
| ----------------------- | -------------------------------------------- |
| `.shell(callback)`      | All supported shells (Zsh, Bash, PowerShell) |
| `.zsh(callback)`        | Zsh                                          |
| `.bash(callback)`       | Bash                                         |
| `.powershell(callback)` | PowerShell                                   |

Each callback receives `shell`, a shell configurator for setting up environment, aliases, completions, functions, etc.

For context properties (`toolDir`, `currentDir`, `projectConfig`, etc.), use the outer `ctx` from `defineTool`.

## Configurator Methods

```typescript builder
.zsh((shell) =>
  shell
    .env({ VAR: 'value', API_KEY: secret('1password', 'op://Dev/Tool/api-key') }) // Environment variables (PATH prohibited)
    .path('$HOME/.local/bin')            // Add directory to PATH
    .aliases({ t: 'tool' })             // Shell aliases
    .functions({ myFunc: 'cmd' })       // Shell functions
    .completions('completions/_tool')   // Completion file path
    .sourceFile('shell/init.zsh')       // Source a file (skips if missing)
    .sourceFunction('myFunc')           // Source output of a function (source <(myFunc))
    .source('tool env --shell zsh')     // Source output of inline shell code
    .always(`eval "$(tool init)"`)      // Run every shell startup
    .once(`tool cache rebuild`)         // Run once at the next shell start
)
```

Two further spellings exist for calls above, and record exactly the same thing:

- `.alias(values)` is `.aliases(values)`.
- `.script(content)` is `.always(content)`, and `.script('once' | 'always', content)`
  names the timing as an argument instead of in the method name.

Prefer `.aliases()`, `.always()` and `.once()`: they say the same thing and are what the
rest of this documentation uses.

`.always()`, `.once()`, `.sourceFile()`, `.sourceFunction()` and `.source()` share one
ordered list, so the generated shell block runs them in the order they were called.
Environment variables are hoisted into a section of their own above every tool block;
inside the tool's block, aliases come first, then functions, then that list -- which is
why a function declared with `.functions()` can be called from a script that follows it.

Resolved filesystem paths are emitted as literal arguments in Bash, Zsh and
PowerShell, including paths containing spaces, quotes, dollar signs or backticks.
PowerShell filesystem discovery uses literal paths so brackets do not become
wildcards. Its filesystem provider still treats backslashes as directory separators,
including on Unix; directory names containing a literal backslash cannot be used for
PowerShell startup scripts. Shell code passed to `.always()`, `.once()`, `.source()`
and `.sourceFunction()` retains its normal shell evaluation.

## Basic Example

```typescript
export default defineTool((install, ctx) =>
  install("github-release", { repo: "owner/tool" })
    .bin("tool")
    .zsh((shell) =>
      shell
        .env({ TOOL_HOME: ctx.currentDir })
        .path(`${ctx.currentDir}/bin`) // Add tool's bin directory to PATH
        .aliases({ t: "tool", ts: "tool status" })
        .completions("completions/_tool")
        .functions({
          "tool-helper": 'tool --config "$TOOL_HOME/config.toml" "$@"',
        }),
    ),
);
```

## Aliases

### `.aliases()` - Define Shell Aliases

Define aliases as an object of names and the command each one runs. Arguments given to an alias are passed on after the arguments in its value.

```typescript builder
.shell((shell) => shell.aliases({ g: "git", ghp: "gh pr" }))
```

### PowerShell Aliases

An alias replaces one that PowerShell provides under the same name, including protected ones such as `gc`, `cd` or `dir`. The new meaning applies to everything that uses the name in that session.

A value that names one command becomes a PowerShell alias, and so does the path of an existing file, even with spaces in it. PowerShell aliases cannot hold more than one command name, so for a value of several words `dotfiles` generates a function that runs it and points the alias at that function. Such an alias takes extra arguments and piped input, and:

- The value is PowerShell code, read each time the alias runs. A value written for another shell that PowerShell cannot parse reports an error when it is used and does not affect the rest of the startup script.
- A value that starts with a quoted word runs that word as a command, so `"C:/Program Files/Tool/tool.exe" --flag` needs no `&`.
- Inside its own value, the alias's name keeps its previous meaning: the alias PowerShell provides, or else the function, cmdlet or program. `ls: "ls --color"` therefore runs `ls` once.

PowerShell reads the arguments of a function before the function runs. Quote `'--'` to pass it on, and quote a list such as `'a,b'` to pass it as one argument. The exit code of a program is in `$LASTEXITCODE`; `$?` describes the function, not the program.

## PATH Modifications

### `.path()` - Add Directory to PATH

Add a directory to the PATH environment variable. Paths are deduplicated during shell init generation.

```typescript builder
.zsh((shell) =>
  shell
    .path('$HOME/.local/bin')           // Static path with shell variable
    .path(`${ctx.currentDir}/bin`)      // Dynamic path using context
)
```

**Why use `.path()` instead of `.env({ PATH: ... })`?**

- Paths are automatically deduplicated across all tools
- Proper ordering is maintained (prepended to PATH; the dotfiles shim target directory is placed ahead of tool-defined paths). A path already on PATH moves to the front rather than staying where it is, so a profile that runs earlier and reorders PATH, such as macOS `path_helper` putting Homebrew first in a login shell, cannot shadow the shims. The shims are placed first once more after the tool initializations, because a tool script such as `brew shellenv` can prepend its own directories
- TypeScript prevents using `PATH` in `.env()` with a clear error message

**Note**: Setting `PATH` via `.env({ PATH: '...' })` is prohibited. Use `.path()` instead.

## Shell Functions

### `.functions()` - Define Shell Functions

Define shell functions that are generated into the shell init file.

```typescript builder
.zsh((shell) =>
  shell.functions({
    'my-command': 'echo "Hello, world!"',
    'tool-setup': 'cd /some/path && ./setup.sh',
  })
)
```

**Generated output:**

```zsh
my-command() {
  echo "Hello, world!"
}

tool-setup() {
  cd /some/path && ./setup.sh
}
```

This is useful for defining wrapper functions or custom commands.

## Sourcing Files and Functions

### `.sourceFile()` - Source a Script File

Source a script file during shell initialization. If the file doesn't exist, it's silently skipped.
The file is sourced in a way that respects the configured HOME directory while still affecting the current shell.

```typescript builder
.zsh((shell) =>
  shell
    .sourceFile('init.zsh')                    // Relative to toolDir
    .sourceFile(`${ctx.currentDir}/shell.zsh`) // Absolute path for installed archives
)
```

- **Relative paths** -> resolve to `toolDir` (directory containing `.tool.ts`)
- **Absolute paths** -> used as-is
- File existence is checked before sourcing

**Generated output (zsh/bash):**

```zsh
__dotfiles_source_mytool_0() {
  [[ -f "/path/to/init.zsh" ]] && cat "/path/to/init.zsh"
}
source <(__dotfiles_source_mytool_0)
unset -f __dotfiles_source_mytool_0
```

The function is automatically cleaned up after sourcing to avoid shell pollution.

### `.sourceFunction()` - Source Function Output

Source the output of a shell function defined via `.functions()`. This is ideal for tools requiring dynamic initialization (e.g., `eval "$(tool init)"`).

**Important**: When a function is used with `.sourceFunction()`, its body must **output shell code to stdout**. This output is then sourced (executed) in the current shell. Common tools like `fnm`, `pyenv`, `rbenv`, and `zoxide` have commands that print shell code for this purpose.

```typescript builder
.zsh((shell) =>
  shell
    .functions({
      // fnm env --use-on-cd PRINTS shell code like:
      // export FNM_DIR="/Users/me/.fnm"
      // export PATH="...fnm/bin:$PATH"
      initFnm: 'fnm env --use-on-cd',
    })
    .sourceFunction('initFnm')
)
```

**Generated output (zsh/bash):**

```zsh
initFnm() {
  fnm env --use-on-cd
}
source <(initFnm)
```

**Key differences from `.always()`:**

- `.sourceFunction()` emits `source <(fnName)` directly without any wrapping
- The function's stdout is sourced as shell code, running in the current shell
- Pass the name of a function defined via `.functions()`

### `.source()` - Source Inline Shell Code Output

Source the output of inline shell code without defining a named function. The content must **print shell code to stdout** - this output is then sourced.

```typescript builder
.zsh((shell) =>
  shell
    // fnm env prints shell code like "export PATH=..."
    .source('fnm env --use-on-cd')
    // Or echo shell code directly
    .source('echo "export MY_VAR=value"')
)
```

**Generated output (zsh/bash):**

```zsh
__dotfiles_source_mytool_0() {
  fnm env --use-on-cd
}
source <(__dotfiles_source_mytool_0)
unset -f __dotfiles_source_mytool_0
```

Use `.source()` when:

- You need to source command output inline without a named function
- The command prints shell code that should be executed in the current shell
- You don't need to call the function by name elsewhere

For reusable functions, use `.functions()` + `.sourceFunction()` instead.

## Script Timing

### `.always()` - Every Shell Startup

For fast inline operations that run on every shell startup:

```typescript builder
.zsh((shell) =>
  shell.always(`
    eval "$(tool init zsh)"
  `)
)
```

### `.once()` - After Installation

For work that is too expensive to repeat on every shell start, such as building a
cache. The script is written to a generated once-file that runs at the next shell
start and deletes itself afterwards:

```typescript
export default defineTool((install) =>
  install("github-release", { repo: "owner/tool" })
    .bin("tool")
    .zsh((shell) =>
      shell.once(`
        tool cache rebuild --quiet
      `),
    ),
);
```

Do not generate a completion file this way. `.completions({ cmd })` runs the command
against the installed binary and owns the output path, while a once script runs at the
next shell start, after the point where the completion had to exist. See
[shell-completions.md](shell-completions.md).

## Cross-Shell Configuration

Configure environment variables, PATH modifications, aliases, functions, and scripts across all supported shells (`zsh`, `bash`, `powershell`) using `.shell()`:

```typescript
export default defineTool((install, ctx) =>
  install("github-release", { repo: "owner/tool" })
    .bin("tool")
    .shell((shell) => {
      shell.env({ TOOL_HOME: ctx.currentDir }).aliases({ t: "tool" }).path(`${ctx.currentDir}/bin`);
    })
    .zsh((shell) => {
      shell.completions("completions/_tool");
    }),
);
```

## Path References

Always use context variables from the outer `ctx`:

```typescript
export default defineTool((install, ctx) =>
  install("github-release", { repo: "owner/tool" })
    .bin("tool")
    .zsh((shell) =>
      shell.env({
        TOOL_CONFIG: ctx.toolDir, // Tool config directory
        TOOL_DATA: "~/.local/share/tool",
      }).always(`
          FZF_DIR="${ctx.projectConfig.paths.binariesDir}/fzf"
          [[ -d "$FZF_DIR" ]] && export FZF_BASE="$FZF_DIR"
        `),
    ),
);
```

## Best Practices

- Use declarative methods (`.env()`, `.aliases()`) for simple config
- Use `.always()` for fast runtime setup only
- Use `.once()` for expensive one-off work such as cache building, never for completions
- Use context variables for all paths - never hardcode
- Avoid shadowing binaries with shell aliases or functions across different tools (the system detects and warns on alias/function/binary collisions during `dotfiles state generate` and `dotfiles tool validate`)

## Symbolic Links

Create symlinks for configuration files with `.symlink()`.

### Syntax

```typescript no-typecheck
.symlink(source, target, options?)
```

| Parameter | Description                                                              |
| --------- | ------------------------------------------------------------------------ |
| `source`  | Path to source file/directory. `./` is relative to tool config directory |
| `target`  | Absolute path for symlink. Use context variables or `~`                  |
| `options` | Optional settings (`ISymlinkOptions`): `{ mode?: Mode }`                 |

### Options

A symbolic link carries no permission bits of its own on Unix filesystems. When `mode` is provided (e.g. `'0600'`), dotfiles enforces the permission bits on the link's source file in the repository. This guarantees sensitive files (such as SSH private keys or token files) have restrictive permissions without requiring an imperative `chmod` hook.

### Path Resolution

| Source           | Resolution                       |
| ---------------- | -------------------------------- |
| `./config.toml`  | Relative to `.tool.ts` directory |
| `/etc/tool.conf` | Absolute path                    |

| Target           | Resolution                                     |
| ---------------- | ---------------------------------------------- |
| `~/.config/tool` | Expanded automatically via home path expansion |

### Example

```
tools/my-tool/
├── my-tool.tool.ts
├── config.toml
└── themes/
    ├── dark.toml
    └── light.toml
```

```typescript
export default defineTool((install) =>
  install("github-release", { repo: "owner/my-tool" })
    .bin("my-tool")
    .symlink("./config.toml", "~/.config/my-tool/config.toml")
    .symlink("./themes/", "~/.config/my-tool/themes")
    .zsh((shell) =>
      shell.env({
        MY_TOOL_CONFIG: "~/.config/my-tool/config.toml",
      }),
    ),
);
```

### Common Patterns

```typescript builder
// Configuration files
.symlink('./gitconfig', '~/.gitconfig')

// Sensitive files with permissions enforced on the source file
.symlink('./id_ed25519', '~/.ssh/id_ed25519', { mode: '0600' })

// Directories
.symlink('./themes/', '~/.config/tool/themes')

// Scripts
.symlink('./scripts/helper.sh', '~/bin/helper')
```

### Correct vs Incorrect

```typescript builder
// ✅ Tilde expansion (recommended)
.symlink('./config.toml', '~/.config/tool/config.toml')

// ❌ Hardcoded path
.symlink('./config.toml', '/home/user/.config/tool/config.toml')
```

## Directories

Ensure directories exist with explicit permissions using `.ensureDir()`. Useful for sensitive directories such as `~/.ssh` or `~/.gnupg`.

```typescript builder
.ensureDir('~/.ssh', { mode: '0700' })
```

## Copies

Copy static files or directory trees into place using `.copy()`. Use `.copy()` when the tool must own a real file (such as a file rewritten in place by the program, or when a tool refuses to follow symlinks) and [`.symlink()`](#symbolic-links) otherwise, so configuration changes remain versioned in the dotfiles repository.

### Syntax

```typescript no-typecheck
.copy(source, target, options?)
```

| Parameter | Description                                                                      |
| --------- | -------------------------------------------------------------------------------- |
| `source`  | Path to source file or directory tree. `./` is relative to tool config directory |
| `target`  | Destination file or directory path. Use context variables or `~`                 |
| `options` | Optional settings (`ICopyOptions`): `{ mode?: Mode, conflict?: ConflictPolicy }` |

### Path Resolution and Directories

A relative `source` resolves against the directory containing the `.tool.ts` file; `target` expands `~` to the configured home directory.

Copies can target a single file or an entire directory tree:

- When copying a single file, a symlink at the target counts as a file dotfiles never wrote, so dotfiles never reads or writes through it.
- When copying a directory, it is settled file by file: every directory in the source is created at the target (empty ones included), an edit to one file does not affect other files, and unmanaged files created inside the target directory that do not exist in the source are left alone. If a file or symlink sits where a source directory belongs, it is treated as an unmanaged entry dotfiles never wrote.

### Drift Engine Settlement and Conflict Policies

Copies are applied by `dotfiles generate` and again by `dotfiles install`. Each copied file is settled through the 3-way drift engine under its declared `conflict` policy against three versions: the repository version dotfiles last recorded, what is on disk now, and what the repository would write now.

`dotfiles state diff` reports each copied file in the state the next run acts on (`in-sync`, `local-drift`, `upstream-update`, `conflict`, `missing`, or `unmanaged`).

The `conflict` option (defaults to `'merge'`) controls how differences are resolved:

- `merge` (the default): Merges line by line. Conflicting lines that cannot be merged automatically are marked with standard `<<<<<<<` conflict markers. If the file was edited locally but the repository has not changed, the local file is kept as local drift. Binary files that cannot be merged are kept with a warning.
- `keep-local`: Preserves the local file on disk unchanged whenever it differs.
- `overwrite`: Backs up the existing file to `<target>.bak` (or `<target>.bak.2` and upwards if the backup name exists) and replaces it with the repository source.
- `prompt`: Keeps the local file unchanged and issues a warning to inspect and resolve differences with `dotfiles state diff`.

See [Conflict Policies](#conflict-policies) for the complete 3-way settlement matrix.

### Permissions (`mode`)

The `mode` option sets the octal permission (e.g. `'0644'`, `'0600'`) enforced on every run on every copied file dotfiles owns. Without `mode`, a newly created file inherits the permission bits of its source file. A kept file that dotfiles never wrote is neither chmodded nor adopted.

### Lifecycle and Cleanup

A file removed from the source directory stops being declared, like the entire copy when its declaration is removed. On the next `dotfiles generate`:

- A file that still matches what dotfiles wrote is removed.
- A file that was edited locally since dotfiles wrote it is moved aside to a backup (`<target>.bak`).
- A kept file that dotfiles never wrote is left untouched.
- Only files are removed; directories created by a copy remain in place.

### Example

```typescript builder
.copy('./config', '~/.config/tool/config', { mode: '0644', conflict: 'keep-local' })
```

## Managed Blocks

Own a delimited section of a shared configuration file (e.g. `~/.ssh/config`, `~/.bashrc`, `~/.gitconfig`) with `.block()`. Changes made by the user or external tools outside the marker lines are never touched or conflicted. Any number of tools may own blocks in one file, as long as each block has its own `id`; see [Conflicting File Declarations](#conflicting-file-declarations).

```typescript builder
.block('~/.ssh/config', {
  id: 'includes',
  mode: '0600',
  position: 'top',
  conflict: 'merge',
  content: ({ toolDir }) => `Include ${toolDir}/config`,
})
```

## Templates

Render dynamic configuration templates using `.template()`. Variables support project placeholders (e.g. `{paths.homeDir}`, `{toolName}`) and author-defined values, resolved with 3-way drift detection.

```typescript builder
.template('./gitconfig.template', '~/.gitconfig', {
  mode: '0644',
  conflict: 'merge',
  variables: {
    email: 'alex@example.com',
  },
})
```

## Conflict Policies

A block, a template and each file of a copy are settled against three versions: the
repository's version dotfiles last recorded, what is on disk now, and what the repository
would write now. When only the repository moved, or the file dotfiles wrote was deleted, the
new version is written. When the file already holds what would be written, it is left
as it is. A template or copied file in that state that dotfiles had not written is
adopted as dotfiles' own: it gets the declared `mode` and is removed with its
declaration like any other. The `conflict` option decides the remaining cases:

| Policy                | Edited on disk, repository unchanged  | Edited on disk and changed in the repository                                       | Already on disk, never written by dotfiles |
| --------------------- | ------------------------------------- | ---------------------------------------------------------------------------------- | ------------------------------------------ |
| `merge` (the default) | kept                                  | merged line by line; lines that cannot be merged are marked with `<<<<<<<` markers | moved aside to a backup, then written      |
| `keep-local`          | kept                                  | kept                                                                               | kept                                       |
| `overwrite`           | moved aside to a backup, then written | moved aside to a backup, then written                                              | moved aside to a backup, then written      |
| `prompt`              | kept                                  | kept                                                                               | kept                                       |

A kept file is reported with a warning and stays reported by `dotfiles state diff`
until the two versions agree. `prompt` keeps the file because `generate` and `install`
cannot ask; review it with `dotfiles state diff`. A file that cannot be merged (binary
content) is kept with a warning. A merged file holds the user's side as well, so the
next run treats it as edited on disk with the repository unchanged, and keeps it. A
backup is named `<target>.bak`, or `<target>.bak.2` and upwards when that name is
taken, so an earlier backup is never replaced.

A kept template or copied file that dotfiles never wrote stays the user's: the declared
`mode` is not applied to it and removing the declaration leaves it in place. A template
or copied file that stops being declared, and a copied file whose tool is removed, is
removed on the next `dotfiles generate` when it still holds what dotfiles wrote, and
moved aside to a backup when it was edited since. Only files are removed: the
directories a copy created stay in place.

## Declaration Checks

The declarations below are checked when the configuration loads, before any command acts on it. A declaration that breaks one of the rules below fails the load with an error that names the tool's configuration file, the tool and the offending value, so nothing is linked, copied or written for any tool. A value that is not recognised is never replaced by its default: a misspelled `conflict` policy on a block, template or copy would otherwise back up and replace a file the author asked to keep.

| Declaration    | Rule                                                                                                                                                                                                                         |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `.symlink()`   | `source` and `target` must not be empty                                                                                                                                                                                      |
| `.copy()`      | `source` and `target` must not be empty                                                                                                                                                                                      |
| `.ensureDir()` | `path` must not be blank                                                                                                                                                                                                     |
| `.block()`     | `target` must not be blank; `id` must not be empty and may contain only letters, digits, `.`, `-` and `_`                                                                                                                    |
| `.template()`  | `source` and `target` must not be blank                                                                                                                                                                                      |
| shell scripts  | the argument of `.once()`, `.always()`, `.script()`, `.sourceFile()`, `.sourceFunction()` and `.source()` must not be empty; in `.script(kind, content)`, `kind` must be `once` or `always` (any other value fails the load) |

The options are checked the same way wherever they appear. Leaving an option out selects its default; only an unrecognised value is rejected.

| Option     | Accepted values                                                                                                                                       |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `mode`     | An octal permission from `0000` to `0777`, written as `0600`, `600` or `0o600`                                                                        |
| `position` | `top` or `bottom` (the default), on `.block()`; decides where a block not yet in the file is inserted                                                 |
| `conflict` | `merge` (the default), `keep-local`, `overwrite` or `prompt`, on `.block()`, `.template()` and `.copy()`; see [Conflict Policies](#conflict-policies) |

### Conflicting File Declarations

A file that `.symlink()`, `.copy()` or `.template()` writes has one owner, and so does each block `id` within a file that `.block()` writes. This is checked across all tools when the configuration loads. Targets are compared as paths, after placeholders and `~` are resolved, so `~/.ssh/config`, `$HOME/.ssh/config` and `{paths.homeDir}/.ssh/config` name the same file. The load fails, naming both tools, their configuration files, both declarations and the resolved path, when:

- two blocks share a file and an `id`, whether they belong to one tool or to two. Blocks with different ids sharing a file are what `.block()` is for, and pass.
- two `.symlink()`, `.copy()` or `.template()` declarations, in any combination, write the same file.
- a block targets a file a `.symlink()`, `.copy()` or `.template()` writes. Such a declaration replaces the whole file, so the block would be taken for a local edit, or, through a symlink, written into the source file in your repository.

A disabled tool, and a tool whose `hostname` does not match the machine, write nothing and are left out of the check. Only equal paths are compared: a declaration that writes beneath a directory another declaration links or copies is not detected. To use a different file on each platform, declare the target once in each `.platform()` block rather than once outside them and again inside one.

## 1Password Secrets

Declare a secret-backed environment variable by passing `secret(provider, ref, options?)` to `.env()` on `.shell()`, `.zsh()`, `.bash()`, or `.powershell()`. The provider determines the accepted reference and options. Dotfiles currently supports `"1password"`.

### Syntax

```typescript no-typecheck
secret("1password", ref, options?)
```

| Parameter  | Type                     | Description                                                                                                                                                                                                                                        |
| ---------- | ------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `provider` | `"1password"`            | Credential manager.                                                                                                                                                                                                                                |
| `ref`      | `OnePasswordRef`         | 1Password secret reference URI matching `` `op://${string}/${string}/${string}` `` (`op://<vault>/<item>[/<section>]/<field>[?query]`; see [1Password Secret Reference Syntax](https://developer.1password.com/docs/cli/secret-reference-syntax/)) |
| `options`  | `IOnePasswordRefOptions` | Optional `{ account?: string; optional?: boolean }` (defaults: none and `false`)                                                                                                                                                                   |

- `options.account`: Override [`secrets.onePassword.account`](../configuration/project-configuration.md#secrets) for this reference in desktop/account CLI mode (rejected when `secrets.onePassword.mode` is `'service'`).
- `options.optional`: When `true`, a missing item or field logs a warning and skips exporting the variable instead of failing `dotfiles secrets sync` or shell loading.

### Usage Example

```typescript
import { defineTool, secret } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("npm", { package: "@openai/codex", packageManager: "bun" })
    .bin("codex")
    .shell((shell) =>
      shell.env({
        OPENAI_API_HOST: "https://api.openai.com/v1",
        OPENAI_API_KEY: secret("1password", "op://Development/OpenAI/api-key"),
        OPENAI_ORG_ID: secret("1password", "op://Development/OpenAI/org-id", { optional: true }),
      }),
    ),
);
```

Multiple `.tool.ts` files declaring the same `secret("1password", ref)` with the same effective account deduplicate cleanly without a collision warning; if two active tools declare different values or references for the same environment variable in the same shell, `dotfiles` logs a collision warning and the last active tool in topological/name order wins.

### Runtime Caching and Shell Behavior

- **Zero plaintext on disk:** `dotfiles generate` writes only `.generated/secrets-manifest.json` (variable names, `op://` refs, and settings — never resolved values). Generated `main.zsh`, `main.bash`, and `main.ps1` contain no secret values or `op://` refs.
- **Encrypted local cache (`secrets.enc`):** Resolved values are stored in `.generated/cache/secrets.enc` (`0600`) encrypted with AES-256-GCM. Only the random 32-byte encryption key is stored in the OS keyring: macOS Login Keychain via `/usr/bin/security` (which protects cached secrets against disk or backup exposure rather than same-user processes), or Linux `secret-tool` when D-Bus Secret Service is available with automatic fallback to Linux kernel user keyring `keyctl`.
- **Shell startup:** Shells load secrets via [`dotfiles secrets env`](../getting-started/cli-reference.md#dotfiles-secrets), which checks the encrypted cache against the current credential context. Bash and Zsh suspend `xtrace` while evaluating secret assignments. PowerShell reads the assignments as UTF-8.
- **TTL, manual rotation, and serve-stale fallback:** With the default `secrets.cache.ttl` of `0`, cached values never expire by time and are reused across shell startups and `dotfiles generate` runs until the manifest or active auth context changes; run `dotfiles secrets sync` or `dotfiles secrets load --refresh` after rotating credentials in 1Password. When a positive TTL expires in a non-interactive shell in `account` mode (or when an interactive refresh fails), dotfiles serves the stale encrypted cache instead of blocking on a Touch ID prompt.
- **Project settings and commands:** Configure `op` mode, account, timeouts, and cache TTL in [`secrets`](../configuration/project-configuration.md#secrets), and manage or reload cached secrets with [`dotfiles secrets`](../getting-started/cli-reference.md#dotfiles-secrets).
