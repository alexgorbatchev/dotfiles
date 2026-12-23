import type { IComposerPart, IComposerSource, IInstallMethod, IMachine, IReplayTool } from "./types";

export const MACHINES: IMachine[] = [
  { id: "darwin-arm64", label: "Mac" },
  { id: "linux-amd64", label: "Linux x86-64" },
  { id: "linux-arm64", label: "Linux arm64" },
];

/**
 * Asset names, sizes and version output recorded from dotfiles 3.2.1 on 2026-12-23, running
 * `install("github-release", { repo }).bin(command)` for every tool on every machine listed above.
 */
export const REPLAY_TOOLS: IReplayTool[] = [
  {
    command: "rg",
    repo: "BurntSushi/ripgrep",
    versionOutput: "ripgrep 16.0.0 (rev 669cb4c755)",
    assets: {
      "darwin-arm64": { name: "ripgrep-16.0.0-aarch64-apple-darwin.tar.gz", bytes: 1_750_703 },
      "linux-amd64": { name: "ripgrep-16.0.0-x86_64-unknown-linux-gnu.tar.gz", bytes: 1_970_751 },
      "linux-arm64": { name: "ripgrep-16.0.0-aarch64-unknown-linux-gnu.tar.gz", bytes: 1_857_628 },
    },
  },
  {
    command: "fzf",
    repo: "junegunn/fzf",
    versionOutput: "0.76.0 (96b2a980)",
    assets: {
      "darwin-arm64": { name: "fzf-0.76.0-darwin_arm64.tar.gz", bytes: 2_234_564 },
      "linux-amd64": { name: "fzf-0.76.0-linux_amd64.tar.gz", bytes: 2_375_954 },
      "linux-arm64": { name: "fzf-0.76.0-linux_arm64.tar.gz", bytes: 2_162_638 },
    },
  },
  {
    command: "bat",
    repo: "sharkdp/bat",
    versionOutput: "bat 0.27.0 (a1a7917)",
    assets: {
      "darwin-arm64": { name: "bat-v0.27.0-aarch64-apple-darwin.tar.gz", bytes: 3_720_532 },
      "linux-amd64": { name: "bat-v0.27.0-x86_64-unknown-linux-gnu.tar.gz", bytes: 3_986_830 },
      "linux-arm64": { name: "bat-v0.27.0-aarch64-unknown-linux-gnu.tar.gz", bytes: 3_821_275 },
    },
  },
  {
    command: "jq",
    repo: "jqlang/jq",
    versionOutput: "jq-1.8.2",
    assets: {
      "darwin-arm64": { name: "jq-macos-arm64", bytes: 841_504 },
      "linux-amd64": { name: "jq-linux-amd64", bytes: 2_267_912 },
      "linux-arm64": { name: "jq-linux-arm64", bytes: 1_797_688 },
    },
  },
  {
    command: "fd",
    repo: "sharkdp/fd",
    versionOutput: "fd 10.5.2",
    assets: {
      "darwin-arm64": { name: "fd-v10.5.2-aarch64-apple-darwin.tar.gz", bytes: 1_349_389 },
      "linux-amd64": { name: "fd-v10.5.2-x86_64-unknown-linux-gnu.tar.gz", bytes: 1_747_445 },
      "linux-arm64": { name: "fd-v10.5.2-aarch64-unknown-linux-gnu.tar.gz", bytes: 1_599_113 },
    },
  },
  {
    command: "delta",
    repo: "dandavison/delta",
    versionOutput: "delta 0.25.0",
    assets: {
      "darwin-arm64": { name: "delta-0.25.0-aarch64-apple-darwin.tar.gz", bytes: 7_448_336 },
      "linux-amd64": { name: "delta-0.25.0-x86_64-unknown-linux-gnu.tar.gz", bytes: 8_598_592 },
      "linux-arm64": { name: "delta-0.25.0-aarch64-unknown-linux-gnu.tar.gz", bytes: 7_845_905 },
    },
  },
  {
    command: "zoxide",
    repo: "ajeetdsouza/zoxide",
    versionOutput: "zoxide 0.11.0",
    assets: {
      "darwin-arm64": { name: "zoxide-0.11.0-aarch64-apple-darwin.tar.gz", bytes: 499_142 },
      "linux-amd64": { name: "zoxide-0.11.0-x86_64-unknown-linux-musl.tar.gz", bytes: 604_473 },
      "linux-arm64": { name: "zoxide-0.11.0-aarch64-unknown-linux-musl.tar.gz", bytes: 565_550 },
    },
  },
];

export const COMPOSER_SOURCES: IComposerSource[] = [
  { id: "github-release", label: "GitHub release" },
  { id: "brew", label: "Homebrew" },
  { id: "dnf", label: "dnf" },
  { id: "pacman", label: "pacman" },
];

/** Parts in the order they appear in the composed file. `artifact` lines are what `dotfiles generate` writes. */
export const COMPOSER_PARTS: IComposerPart[] = [
  {
    id: "symlink",
    label: "Link its config file",
    on: true,
    isLiteral: true,
    where: "~/.config/gh/config.yml",
    artifact: "-> ~/.dotfiles/tools/gh/config.yml",
  },
  {
    id: "block",
    label: "Own a few lines of ~/.gitconfig",
    on: true,
    isLiteral: true,
    where: "~/.gitconfig",
    artifact:
      "; >>> dotfiles:gh-alias (managed by dotfiles - do not edit inside block)\n[alias]\n  pr = !gh pr checkout\n; <<< dotfiles:gh-alias",
  },
  {
    id: "env",
    label: "Set an environment variable",
    on: false,
    isLiteral: true,
    where: "main.zsh and main.bash",
    artifact: 'export GH_PAGER="less -FR"',
  },
  {
    id: "alias",
    label: "Add an alias",
    on: true,
    isLiteral: true,
    where: "main.zsh and main.bash",
    artifact: "alias ghp='gh pr'",
  },
  {
    id: "secret",
    label: "Read a token from 1Password",
    on: false,
    isLiteral: false,
    where: ".generated/cache/secrets.enc",
    artifact: "GH_TOKEN, encrypted with AES-256-GCM.\nThe key stays in your OS keyring.",
  },
  {
    id: "completions",
    label: "Generate completions",
    on: false,
    isLiteral: false,
    where: ".generated/shell-scripts/zsh/completions/_gh",
    artifact: "Written by running gh completion -s zsh once, after install.",
  },
];

export const INSTALL_METHODS: IInstallMethod[] = [
  {
    id: "github-release",
    scope: "Any platform",
    use: "Most open source tools. Picks the release asset for your OS and CPU.",
    example: 'install("github-release", { repo: "junegunn/fzf" })\n  .bin("fzf")',
  },
  {
    id: "brew",
    scope: "macOS and Linux",
    use: "Homebrew formulas and casks.",
    example: 'install("brew", { formula: "ripgrep" })\n  .bin("rg")',
  },
  {
    id: "npm",
    scope: "Any platform",
    use: "Command-line packages from npm, installed with npm or Bun.",
    example: 'install("npm", { package: "prettier" })\n  .bin("prettier")',
  },
  {
    id: "cargo",
    scope: "Any platform",
    use: "Rust tools, as precompiled binaries.",
    example: 'install("cargo", { crateName: "ripgrep" })\n  .bin("rg")',
  },
  {
    id: "uv",
    scope: "Any platform",
    use: "Python command-line tools, each in its own virtual environment.",
    example: 'install("uv")\n  .bin("ruff")',
  },
  {
    id: "gitea-release",
    scope: "Any platform",
    use: "Releases on Codeberg, Forgejo or your own Gitea.",
    example:
      'install("gitea-release", {\n  instanceUrl: "https://codeberg.org",\n  repo: "Codeberg/pages-server",\n})\n  .bin("pages-server")',
  },
  {
    id: "curl-script",
    scope: "Any platform",
    use: "Tools that ship an install script.",
    example: 'install("curl-script", {\n  url: "https://bun.sh/install",\n  shell: "bash",\n})\n  .bin("bun")',
  },
  {
    id: "curl-tar",
    scope: "Any platform",
    use: "An archive at a URL.",
    example: 'install("curl-tar", { url: "https://example.com/tool.tar.gz" })\n  .bin("tool")',
  },
  {
    id: "curl-binary",
    scope: "Any platform",
    use: "A bare executable at a URL.",
    example: 'install("curl-binary", {\n  url: "https://example.com/tool-v1.0.0-linux-amd64",\n})\n  .bin("tool")',
  },
  {
    id: "apt",
    scope: "Debian family",
    use: "Distribution packages through apt.",
    example: 'install("apt", { package: "ripgrep" })\n  .bin("rg")\n  .sudo()',
  },
  {
    id: "dnf",
    scope: "Fedora family",
    use: "Distribution packages through dnf.",
    example: 'install("dnf", { package: "ripgrep" })\n  .bin("rg")\n  .sudo()',
  },
  {
    id: "pacman",
    scope: "Arch family",
    use: "Distribution packages through pacman.",
    example: 'install("pacman", { package: "ripgrep" })\n  .bin("rg")\n  .sudo()',
  },
  {
    id: "dmg",
    scope: "macOS",
    use: "Applications that ship as a disk image.",
    example:
      'install("dmg", {\n  source: {\n    type: "url",\n    url: "https://example.com/MyApp-1.0.0.dmg",\n  },\n})',
  },
  {
    id: "pkg",
    scope: "macOS",
    use: "Applications that ship as an installer package.",
    example:
      'install("pkg", {\n  source: {\n    type: "url",\n    url: "https://example.com/releases/my-tool.pkg",\n  },\n})\n  .bin("my-tool")',
  },
  {
    id: "zsh-plugin",
    scope: "zsh",
    use: "Plugins cloned from a Git repository.",
    example: 'install("zsh-plugin", { repo: "jeffreytse/zsh-vi-mode" })',
  },
  {
    id: "manual",
    scope: "Any platform",
    use: "Your own scripts, kept beside the definition.",
    example: 'install("manual", { binaryPath: "./scripts/my-tool.sh" })\n  .bin("my-tool")',
  },
];

/** The recorded version of the template the drift demo starts from, and the edits its buttons make. */
export const DRIFT_BASE = "[user]\n  name = Sam\n[pull]\n  rebase = true\n[core]\n  editor = vim\n";
