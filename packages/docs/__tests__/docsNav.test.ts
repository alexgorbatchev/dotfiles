import path from "node:path";
import { describe, expect, test } from "bun:test";

import { DOCS_PAGES } from "../docsNav";
import { INSTALL_METHODS } from "../src/home/constants";

const REFERENCES_DIR = path.resolve(import.meta.dir, "../../../.agents/skills/dotfiles/references");

describe("documentation navigation", () => {
  test("lists every reference page and the overview exactly once", () => {
    const references = [...new Bun.Glob("**/*.md").scanSync({ cwd: REFERENCES_DIR })].map((file) =>
      file.replaceAll("\\", "/").replace(/\.md$/, ""),
    );

    expect(DOCS_PAGES.map(({ slug }) => slug).sort()).toEqual([...references, "overview"].sort());
  });

  test("lists every installation method the home page offers", () => {
    const slugs = DOCS_PAGES.map(({ slug }) => slug);

    expect(INSTALL_METHODS.filter(({ id }) => !slugs.includes(`installation-methods/${id}`))).toEqual([]);
  });

  test("describes a method by what it is for and where it works", () => {
    const brew = DOCS_PAGES.find(({ slug }) => slug === "installation-methods/brew");

    expect(brew).toEqual({
      slug: "installation-methods/brew",
      word: "mac+linux",
      summary: "Homebrew formulas and casks. macOS and Linux.",
    });
  });
});
