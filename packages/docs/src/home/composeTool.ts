import type { ComposerPartId, ComposerSourceId, IComposedLine } from "./types";

const SOURCE_LINES: Record<ComposerSourceId, string[]> = {
  "github-release": ['  install("github-release", { repo: "cli/cli" })', '    .bin("gh", "*/bin/gh")'],
  brew: ['  install("brew", { formula: "gh" })', '    .bin("gh")'],
  dnf: ['  install("dnf", { package: "gh" })', '    .bin("gh")', "    .sudo()"],
  pacman: ['  install("pacman", { package: "github-cli" })', '    .bin("gh")', "    .sudo()"],
};

const BUILDER_LINES: Partial<Record<ComposerPartId, string[]>> = {
  symlink: ['    .symlink("./config.yml", "~/.config/gh/config.yml")'],
  block: [
    '    .block("~/.gitconfig", {',
    '      id: "gh-alias",',
    '      content: "[alias]\\n  pr = !gh pr checkout",',
    "    })",
  ],
};

const SHELL_LINES: Partial<Record<ComposerPartId, string[]>> = {
  env: ['        .env({ GH_PAGER: "less -FR" })'],
  alias: ['        .aliases({ ghp: "gh pr" })'],
  secret: ['        .env({ GH_TOKEN: secret("1password", "op://Dev/GitHub/token") })'],
};

const COMPLETION_LINES = ["    .zsh((shell) =>", '      shell.completions({ cmd: "gh completion -s zsh" }),', "    )"];

function frame(...texts: string[]): IComposedLine[] {
  return texts.map((text) => ({ text, part: "frame" }));
}

function selectLines(
  table: Partial<Record<ComposerPartId, string[]>>,
  parts: ReadonlySet<ComposerPartId>,
): IComposedLine[] {
  return [...parts].flatMap((part) => (table[part] ?? []).map((text): IComposedLine => ({ text, part })));
}

/**
 * Writes `gh.tool.ts` for the chosen source and parts. `parts` is iterated in insertion order, so
 * callers pass it in the order the parts should appear.
 */
export function composeTool(source: ComposerSourceId, parts: ReadonlySet<ComposerPartId>): IComposedLine[] {
  const imports = ["defineTool"];
  if (parts.has("secret")) {
    imports.push("secret");
  }

  const shellLines = selectLines(SHELL_LINES, parts);
  const completionLines = parts.has("completions")
    ? COMPLETION_LINES.map((text): IComposedLine => ({ text, part: "completions" }))
    : [];

  return [
    ...frame(
      `import { ${imports.join(", ")} } from "@alexgorbatchev/dotfiles";`,
      "",
      "export default defineTool((install) =>",
    ),
    ...SOURCE_LINES[source].map((text): IComposedLine => ({ text, part: "source" })),
    ...selectLines(BUILDER_LINES, parts),
    ...(shellLines.length === 0
      ? []
      : [...frame("    .shell((shell) =>", "      shell"), ...shellLines, ...frame("    )")]),
    ...completionLines,
    ...frame(");"),
  ];
}
