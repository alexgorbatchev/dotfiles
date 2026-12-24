// Made-up answers for the dashboard's API. No request reaches the server's own tools, files or registry.
const root = "/home/demo/.dotfiles";
const binaries = `${root}/.generated/binaries`;
const config = "/home/demo/.config";

/** The moment every picture is taken. */
export const now = "2026-06-15T10:00:00Z";

const allowed = { enabled: true, reason: "" };
const refused = (reason) => ({ enabled: false, reason });

function metadata(installed, changes = {}) {
  const first = refused("Install this tool first.");
  return {
    applicability: "active",
    reason: "",
    kind: "installable",
    requestedVersion: "latest",
    updateMode: "update",
    ...changes,
    actions: {
      install: installed ? refused("Already installed. Reinstall is available under More actions.") : allowed,
      check: installed ? allowed : first,
      update: installed ? allowed : first,
      reinstall: installed ? allowed : first,
      ...changes.actions,
    },
  };
}

function tool({ name, version = null, method, params, binary = name, lastUsedAt = null, size = 0, ...rest }) {
  const path = `${binaries}/${name}/${version}`;
  const { dependencies, files = [], drift, metadata: changes } = rest;
  return {
    metadata: metadata(version !== null, changes),
    config: {
      name,
      installationMethod: method,
      installParams: params,
      binaries: binary ? [binary] : [],
      dependencies,
      version: method && "latest",
    },
    runtime: {
      status: version ? "installed" : "not-installed",
      installedVersion: version,
      installedAt: version && "2026-05-20T09:30:00Z",
      installPath: version && path,
      binaryPaths: version && binary ? [`${path}/${binary}`] : null,
    },
    files: files.map(([fileType, filePath]) => ({ toolName: name, fileType, filePath })),
    drift,
    binaryDiskSize: size,
    usage: { totalCount: 0, binaries: binary ? [{ binaryName: binary, count: 0, lastUsedAt }] : [] },
  };
}

const batConfig = `${config}/bat/config`;
const batTheme = `${config}/bat/themes/Harbor.tmTheme`;
const batDrift = [
  {
    toolName: "bat",
    filePath: batConfig,
    type: "template",
    state: "conflict",
    currentContent: '--theme="Harbor"\n--style=plain\n',
    desiredContent: '--theme="Harbor"\n--style=numbers,changes\n',
    diff: `--- ${batConfig} (current)\n+++ ${batConfig} (desired)\n@@ -2,1 +2,1 @@\n---style=plain\n+--style=numbers,changes\n`,
  },
  { toolName: "bat", filePath: batTheme, type: "symlink", state: "in-sync" },
];

const directDownload = "zsh-plugin cannot check for a newer upstream version.";

export const tools = [
  tool({
    name: "bat",
    version: "0.26.1",
    method: "github-release",
    params: { repo: "sharkdp/bat" },
    lastUsedAt: "2026-06-15T08:00:00Z",
    size: 5_872_025,
    files: [
      ["binary", `${root}/.generated/binaries/bat/0.26.1/bat`],
      ["shim", `${root}/.generated/user-bin/bat`],
      ["completion", `${root}/.generated/shell-scripts/zsh/completions/_bat`],
    ],
    drift: batDrift,
  }),
  tool({
    name: "fd",
    version: "10.3.0",
    method: "github-release",
    params: { repo: "sharkdp/fd" },
    lastUsedAt: "2026-06-12T10:00:00Z",
    size: 3_984_588,
    files: [["shim", `${root}/.generated/user-bin/fd`]],
  }),
  tool({
    name: "fzf",
    method: "github-release",
    params: { repo: "junegunn/fzf" },
    dependencies: ["fd"],
  }),
  tool({
    name: "git-settings",
    binary: null,
    metadata: {
      kind: "configuration-only",
      requestedVersion: "",
      actions: Object.fromEntries(
        ["install", "check", "update", "reinstall"].map((action) => [
          action,
          refused(
            "Configuration only. There is no package to install or update; use state generate to apply declarations.",
          ),
        ]),
      ),
    },
  }),
  tool({
    name: "ripgrep",
    version: "14.1.1",
    method: "cargo",
    params: { crate: "ripgrep" },
    binary: "rg",
    lastUsedAt: "2026-04-10T10:00:00Z",
    size: 5_242_880,
    files: [["shim", `${root}/.generated/user-bin/rg`]],
  }),
  tool({
    name: "zsh-vi-mode",
    version: "0.12.0",
    method: "zsh-plugin",
    params: { repo: "jeffreytse/zsh-vi-mode" },
    binary: null,
    metadata: {
      updateMode: "reinstall",
      actions: {
        check: refused(directDownload),
        update: {
          enabled: true,
          reason: `${directDownload} Updating runs the installer again without comparing versions.`,
        },
      },
    },
  }),
];

const sourceFile = (name) => ({
  name: `${name}.tool.ts`,
  path: `${root}/tools/${name}.tool.ts`,
  type: "file",
  toolName: name,
});

const missingBinary = `${binaries}/ripgrep/14.1.1/rg`;
const unusedVersion = `${binaries}/bat/0.25.0`;

const answers = {
  "/tools": tools,
  "/config": {
    configFilePath: `${root}/dotfiles.config.ts`,
    dotfilesDir: root,
    generatedDir: `${root}/.generated`,
    binariesDir: binaries,
    targetDir: `${root}/.generated/user-bin`,
    toolConfigsDir: [`${root}/tools`],
    version: "3.0.0",
  },
  "/tool-configs-tree": {
    roots: [
      { label: "~/.dotfiles/tools", path: `${root}/tools`, entries: tools.map((t) => sourceFile(t.config.name)) },
    ],
  },
  "/recent-tools": {
    tools: [
      ["fzf", "2 hours ago", "mtime"],
      ["git-settings", "3 days ago", "git"],
      ["ripgrep", "2 weeks ago", "git"],
    ].map(([name, relativeTime, timestampSource]) => ({
      name,
      relativeTime,
      timestampSource,
      configFilePath: `${root}/tools/${name}.tool.ts`,
    })),
  },
  "/health": {
    overall: "warning",
    lastCheck: "2026-06-15T09:58:00Z",
    checks: [
      {
        id: "tool-installations",
        name: "Tool Installations",
        status: "warn",
        message: "1 missing installed binary path(s)",
        details: [`Tool ripgrep: missing installed binary ${missingBinary}`],
        findings: [
          { kind: "missing-binary", toolName: "ripgrep", path: missingBinary, severity: "warning", configured: true },
        ],
      },
      {
        id: "registry-integrity",
        name: "Registry Integrity",
        status: "pass",
        message: "Recorded installation paths are present",
        details: [],
        findings: [],
      },
      {
        id: "unused-binary-versions",
        name: "Unused Binary Versions",
        status: "warn",
        message: "Found 1 unused binary version(s)",
        details: [unusedVersion],
        findings: [
          { kind: "unused-version", toolName: "bat", path: unusedVersion, severity: "warning", configured: true },
        ],
      },
    ],
  },
  "/tools/bat/history": {
    totalCount: 4,
    installedAt: "2026-05-20T09:30:00Z",
    dotfilesDir: root,
    entries: [
      ["symlink", "symlink", batTheme, "2 days ago"],
      ["writeFile", "completion", `${root}/.generated/shell-scripts/zsh/completions/_bat`, "3 weeks ago"],
      ["chmod", "shim", `${root}/.generated/user-bin/bat`, "3 weeks ago"],
      ["writeFile", "shim", `${root}/.generated/user-bin/bat`, "3 weeks ago"],
    ].map(([operationType, fileType, filePath, relativeTime], index) => ({
      id: 4 - index,
      operationType,
      fileType,
      filePath,
      relativeTime,
    })),
  },
  "/tools/bat/source": {
    filePath: `${root}/tools/bat.tool.ts`,
    content: `import { defineTool } from "@alexgorbatchev/dotfiles";

export default defineTool((install) =>
  install("github-release", { repo: "sharkdp/bat" })
    .bin("bat")
    .zsh((shell) => shell.aliases({ cat: "bat" })),
);
`,
  },
  "/tools/bat/readme": {
    content: `# bat

Prints a file with syntax colors and line numbers.

## Usage

- \`bat notes.md\` shows one file.
- \`bat --plain notes.md\` leaves out the decorations.
`,
  },
};
const emptyHistory = { entries: [], totalCount: 0, installedAt: null, dotfilesDir: root };

/** Marks a request the server never answers, so that its loading state stays. */
export const pending = Symbol("pending");
export const failed = (error) => ({ error });

/** Answer every API request of the page. `changes` replaces answers by path. */
export async function stub(page, changes = {}) {
  await page.route(
    (url) => url.pathname.startsWith("/api/"),
    async (route) => {
      const path = new URL(route.request().url()).pathname.slice("/api".length);
      const answer = changes[path] ?? answers[path] ?? (path.endsWith("/history") ? emptyHistory : undefined);
      if (answer === pending) return;
      if (answer === undefined) {
        await route.fulfill({ status: 404, json: { success: false, error: `No made-up answer for ${path}` } });
        return;
      }
      await route.fulfill({ json: answer.error ? { success: false, ...answer } : { success: true, data: answer } });
    },
  );
}
