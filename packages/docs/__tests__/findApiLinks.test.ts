import { describe, expect, test } from "bun:test";

import { findApiLinks } from "../findApiLinks";

/** Pairs the linked text with its target, which is what a reader sees. */
function linkedText(line: string): string[][] {
  return findApiLinks(line).map(({ start, end, target }) => [line.slice(start, end), target]);
}

describe("findApiLinks", () => {
  test("links a chained method at the start of a line", () => {
    expect(linkedText('    .symlink("./rc", "~/.rc")')).toEqual([
      ["symlink", "api-reference/shell-integration/#symbolic-links"],
    ]);
  });

  test("links an installation method and what is chained after it", () => {
    expect(linkedText('install("brew", { formula: "ripgrep" }).bin("rg")')).toEqual([
      ["brew", "installation-methods/brew/"],
      ["bin", "api-reference/core-api/#binname-runtime-behavior"],
    ]);
  });

  test("links a method called on the shell configurator", () => {
    expect(linkedText('.zsh((shell) => shell.aliases({ g: "git" }))')).toEqual([
      ["zsh", "api-reference/shell-integration/#shell-methods"],
      ["aliases", "api-reference/shell-integration/#configurator-methods"],
    ]);
  });

  test("links a top-level function", () => {
    expect(linkedText("export default defineTool((install) =>")).toEqual([
      ["defineTool", "api-reference/core-api/#definetool"],
    ]);
  });

  test("ignores methods of other objects that share a name", () => {
    expect(linkedText("await fileSystem.copy(from, to); path.version(); toString();")).toEqual([]);
  });

  test("ignores a call inside a comment", () => {
    expect(linkedText('install("npm") // then .bin("x") and secret("y")')).toEqual([
      ["npm", "installation-methods/npm/"],
    ]);
  });
});
