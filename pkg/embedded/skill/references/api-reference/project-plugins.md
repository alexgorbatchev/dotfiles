# Project plugins

Register shared installer and shell methods in `dotfiles.config.ts`. Tool files import the project's named `defineTool` to get completion and argument checking for exactly those methods. The package-level `defineTool` continues to expose the standard methods.

## Install a skill after its tool

This complete config adds `.installSkill()` to installer chains. By default it uses the configured installer's repository and the current tool name. A tool can override either. The example uses the external `skills` CLI to install globally and non-interactively. Substitute your project's existing registry hook if it manages a shared checkout.

```typescript
import { defineConfig, definePlugin } from "@alexgorbatchev/dotfiles";

const skills = definePlugin({
  installer: {
    installSkill({ installer, tool, source }, options: { source?: string; skill?: string } = {}) {
      const repo = options.source ?? source.repo;
      const skill = options.skill ?? tool.toolName;
      if (!repo || !/^[\w.-]+\/[\w.-]+$/.test(repo) || !/^[\w][\w.-]*$/.test(skill)) {
        throw new Error(`Expected owner/repository and a skill name for ${tool.toolName}`);
      }
      installer.dependsOn("skills").hook("after-install", async ({ $ }) => {
        await $`skills add '${repo}' --skill '${skill}' --global --yes`;
      });
    },
  },
});

const project = defineConfig(() => ({})).use(skills);
export default project;
export const defineTool = project.defineTool;
```

In a tool file one directory below the config, import the named export. The release repository here is `owner/search-cli`; a tool named `search` installs the skill named `search`.

```js
import { defineTool } from "../dotfiles.config";

export default defineTool((install) =>
  install("github-release", { repo: "owner/search-cli" }).bin("search").installSkill(),
);
```

For a registry package with a separate skill repository, supply both values. Hooks run in registration order, so this tool initializes before the plugin's hook runs.

```js
import { defineTool } from "../dotfiles.config";

export default defineTool((install) =>
  install("npm", { package: "search-cli" })
    .bin("search")
    .hook("after-install", async ({ $ }) => {
      await $`search init`;
    })
    .installSkill({ source: "owner/shared-skills", skill: "search-agent" }),
);
```

## Add shell methods and compose plugins

A plugin can provide either method group or both. Chain `.use()` calls and export the final project's `defineTool`. Here an installer method declares a shared dependency and a shell method defines an alias. Applying the alias with `.shell()` reaches every supported shell; the Linux branch also adds a Bash-specific alias.

```typescript
import { defineConfig, definePlugin } from "@alexgorbatchev/dotfiles";

const dependencies = definePlugin({
  installer: {
    needsGit({ installer }) {
      installer.dependsOn("git");
    },
  },
});
const shortcuts = definePlugin({
  shell: {
    shortcut({ shell, tool }, name: string, command = tool.toolName) {
      shell.aliases({ [name]: command });
    },
  },
});
const project = defineConfig(() => ({}))
  .use(dependencies)
  .use(shortcuts);
export default project;
export const defineTool = project.defineTool;
```

Use the configured methods inside a platform block in the tool module.

```js
import { Platform } from "@alexgorbatchev/dotfiles";
import { defineTool } from "../dotfiles.config";

export default defineTool((install) =>
  install().platform(Platform.Linux, (linux) =>
    linux("github-release", { repo: "owner/search-cli" })
      .bin("search")
      .needsGit()
      .shell((sh) => sh.shortcut("s"))
      .bash((sh) => sh.shortcut("sf", "search --files")),
  ),
);
```

## Method contract

The first parameter is supplied by dotfiles. Installer methods receive the current installer, the [tool context](context-api.md), and a snapshot of the current install parameters' optional `repo` field as `source.repo`. Shell methods receive the current [shell configurator](shell-integration.md) and the tool context. All remaining parameters are the public method signature, including optional arguments and defaults. Methods register configuration synchronously and the caller receives the same builder for chaining.

Put installation-time work inside a [lifecycle hook](lifecycle-hooks.md). Its callback receives the execution context for that event, including the installed directory for `after-install`. Platform callbacks also build configuration for inactive branches; a hook on an inactive installer is never registered for execution.

Choose distinct names within each method group. A collision with another plugin or an existing builder member fails when that builder is extended. Keep project settings and their side effects inside the config factory; tool and hook runtimes import the module to load its named export.
