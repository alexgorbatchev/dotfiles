# zsh-plugin

The `zsh-plugin` installation method clones Git repositories for zsh plugins and automatically configures them to be sourced in your shell. This is useful for installing plugins that are not available via package managers.

## Configuration

### Basic Usage

#### GitHub Shorthand

The simplest way to install a plugin from GitHub:

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    repo: "jeffreytse/zsh-vi-mode",
  }),
);
```

The plugin is automatically sourced - no additional configuration needed!

#### Full Git URL

For plugins hosted elsewhere (GitLab, Bitbucket, private repos):

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    url: "https://gitlab.com/user/custom-plugin.git",
  }),
);
```

### Install Parameters

| Parameter    | Type    | Required | Description                                                |
| ------------ | ------- | -------- | ---------------------------------------------------------- |
| `repo`       | string  | No\*     | GitHub repository shorthand (e.g., `user/repo`)            |
| `url`        | string  | No\*     | Full Git URL (e.g., `https://github.com/user/repo.git`)    |
| `pluginName` | string  | No       | Custom plugin directory name (defaults to repository name) |
| `source`     | string  | No       | Explicit source file path (auto-detected if not specified) |
| `auto`       | boolean | No       | Auto-install during `generate` command (default: `true`)   |

\* Either `repo` or `url` must be provided.

### Auto-Install Behavior

By default (`auto: true`), `dotfiles state generate` clones missing plugins and adds
their `source` commands to your shell init. Later runs reuse the installed revision.

To disable auto-installation and require explicit `dotfiles tool install`:

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    repo: "jeffreytse/zsh-vi-mode",
    auto: false, // Requires explicit `dotfiles tool install`
  }),
);
```

### Custom Plugin Name

Use `pluginName` when you want the plugin directory name to differ from the repository name:

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    repo: "jeffreytse/zsh-vi-mode",
    pluginName: "vi-mode", // Cloned to <binariesDir>/<toolName>/current/vi-mode instead of .../zsh-vi-mode
  }),
);
```

### Explicit Source File

If the plugin's source file doesn't follow standard naming conventions, specify it explicitly:

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    repo: "some-org/some-plugin",
    source: "custom-init.zsh", // Use this file instead of auto-detection
  }),
);
```

## How It Works

1. **Clone**: The repository is cloned with `--depth 1` to minimize download size
2. **Detect**: The plugin's source file is auto-detected (e.g., `*.plugin.zsh`)
3. **Source**: A `source` command is automatically added to your shell init

### Auto-detected Source Files

The installer checks for these files in order:

- `{pluginName}.plugin.zsh`
- `{pluginName}.zsh`
- `init.zsh`
- `plugin.zsh`
- `{pluginName}.zsh-theme`

## Adding Environment Variables

Use `.zsh()` to add environment variables or other shell configuration:

```typescript
import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("zsh-plugin", {
    repo: "jeffreytse/zsh-vi-mode",
  }).zsh((shell) =>
    shell.env({
      ZVM_VI_INSERT_ESCAPE_BINDKEY: "jj",
      ZVM_CURSOR_STYLE_ENABLED: "false",
    }),
  ),
);
```

The environment variables are set **before** the plugin is sourced, allowing you to configure the plugin's behavior.

## Updating a Plugin

Run `dotfiles tool install --force <tool-name>` to reinstall the plugin from the
configured repository and pick up its latest revision. The installer does not support
checking for updates with `dotfiles tool check`.

## Related

- [Manual Installation](manual.md) - For plugins requiring custom setup
- [Shell Integration](../api-reference/shell-integration.md) - How shell configs are generated
