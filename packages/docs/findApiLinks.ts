import type { IApiLink } from "./types";

const CORE = "api-reference/core-api/";
const SHELL = "api-reference/shell-integration/";
const BUILDER = `${CORE}#builder-methods`;
const CONFIGURATOR = `${SHELL}#configurator-methods`;

/** Where each chained method is documented. The skill keeps one canonical page per API. */
const METHOD_TARGETS: Record<string, string> = {
  bin: `${CORE}#binname-runtime-behavior`,
  version: BUILDER,
  dependsOn: BUILDER,
  updateCheck: `${CORE}#updatecheckconfig`,
  sudo: BUILDER,
  disable: BUILDER,
  hostname: BUILDER,
  platform: "configuration/platform-specific/",
  arch: "configuration/platform-specific/#with-architecture",
  hook: "api-reference/lifecycle-hooks/#hook-events",
  symlink: `${SHELL}#symbolic-links`,
  copy: `${SHELL}#copies`,
  ensureDir: `${SHELL}#directories`,
  block: `${SHELL}#managed-blocks`,
  template: `${SHELL}#templates`,
  shell: `${SHELL}#shell-methods`,
  zsh: `${SHELL}#shell-methods`,
  bash: `${SHELL}#shell-methods`,
  powershell: `${SHELL}#shell-methods`,
  env: CONFIGURATOR,
  aliases: CONFIGURATOR,
  path: `${SHELL}#path---add-directory-to-path`,
  functions: `${SHELL}#functions---define-shell-functions`,
  sourceFile: `${SHELL}#sourcefile---source-a-script-file`,
  sourceFunction: `${SHELL}#sourcefunction---source-function-output`,
  source: `${SHELL}#source---source-inline-shell-code-output`,
  always: `${SHELL}#always---every-shell-startup`,
  once: `${SHELL}#once---after-installation`,
  completions: "api-reference/shell-completions/",
};

const FUNCTION_TARGETS: Record<string, string> = {
  defineTool: `${CORE}#definetool`,
  defineConfig: "configuration/project-configuration/",
  definePlugin: "api-reference/project-plugins/",
  secret: `${SHELL}#1password-secrets`,
  replaceInFile: "api-reference/utilities/#ctxreplaceinfile",
};

const METHOD_CALL = /(?:^\s*|\)|\bshell)\.(\w+)(?=\()/g;
const FUNCTION_CALL = /(?<![\w.])(\w+)(?=\()/g;
const INSTALL_CALL = /(?<![\w.])install\((["'])([a-z-]+)\1/g;
const LINE_COMMENT = /(?:^|\s)\/\/.*$/;

function toLink(match: RegExpExecArray, name: string, target: string): IApiLink {
  const start = match.index + match[0].lastIndexOf(name);
  return { start, end: start + name.length, target };
}

/** Finds the documented calls in one line of a TypeScript example. */
export function findApiLinks(line: string): IApiLink[] {
  const code = line.replace(LINE_COMMENT, "");
  const links: IApiLink[] = [];

  for (const [pattern, targets] of [
    [METHOD_CALL, METHOD_TARGETS],
    [FUNCTION_CALL, FUNCTION_TARGETS],
  ] as const) {
    for (const match of code.matchAll(pattern)) {
      const name = match[1] ?? "";
      const target = Object.hasOwn(targets, name) ? targets[name] : undefined;
      if (target !== undefined) {
        links.push(toLink(match, name, target));
      }
    }
  }
  for (const match of code.matchAll(INSTALL_CALL)) {
    const method = match[2] ?? "";
    links.push(toLink(match, method, `installation-methods/${method}/`));
  }

  return links.sort((left, right) => left.start - right.start);
}
