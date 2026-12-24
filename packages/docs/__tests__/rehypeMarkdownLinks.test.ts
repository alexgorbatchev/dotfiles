import { describe, expect, test } from "bun:test";

import { rehypeMarkdownLinks } from "../rehypeMarkdownLinks";
import type { IHastNode } from "../types";

const CONTENT_DIR = "/site/src/content/docs";

const TITLES = new Map([["api-reference/core-api", "Core API"]]);

function titleOf(slug: string): string | undefined {
  return TITLES.get(slug);
}

function createTree(href: unknown, text?: string): IHastNode {
  return {
    type: "root",
    children: [
      {
        type: "element",
        tagName: "p",
        properties: {},
        children: [
          { type: "text" },
          { type: "element", tagName: "a", properties: { href }, children: [{ type: "text", value: text }] },
        ],
      },
    ],
  };
}

function readAnchorHref(tree: IHastNode): unknown {
  return tree.children?.[0]?.children?.[1]?.properties?.["href"];
}

describe("rehypeMarkdownLinks", () => {
  const transform = rehypeMarkdownLinks({ base: "/dotfiles/", contentDir: CONTENT_DIR, titleOf });

  test("rewrites a relative markdown link of a page inside the content directory", () => {
    const tree = createTree("../api-reference/core-api.md#hooks");

    transform(tree, { path: `${CONTENT_DIR}/configuration/x.md` });

    expect(readAnchorHref(tree)).toBe("/dotfiles/api-reference/core-api/#hooks");
  });

  test.each([
    ["core-api.md", "Core API"],
    ["api-reference/core-api.md", "Core API"],
    ["the builder methods", "the builder methods"],
  ])("shows a link written as %p as %p", (text, expected) => {
    const tree = createTree("api-reference/core-api.md#builder-methods", text);

    transform(tree, { path: `${CONTENT_DIR}/make-tool.md` });

    expect(tree.children?.[0]?.children?.[1]?.children?.[0]?.value).toBe(expected);
  });

  test("keeps the file name of a page without a title", () => {
    const tree = createTree("missing.md", "missing.md");

    transform(tree, { path: `${CONTENT_DIR}/make-tool.md` });

    expect(tree.children?.[0]?.children?.[1]?.children?.[0]?.value).toBe("missing.md");
  });

  test("accepts a content directory with a trailing slash and Windows separators in the file path", () => {
    const windowsTransform = rehypeMarkdownLinks({ base: "/dotfiles/", contentDir: `${CONTENT_DIR}/`, titleOf });
    const tree = createTree("api-reference/lifecycle-hooks.md");

    windowsTransform(tree, { path: "\\site\\src\\content\\docs\\make-tool.md" });

    expect(readAnchorHref(tree)).toBe("/dotfiles/api-reference/lifecycle-hooks/");
  });

  test("leaves the tree alone when the file has no path", () => {
    const tree = createTree("make-tool.md");

    transform(tree, {});

    expect(readAnchorHref(tree)).toBe("make-tool.md");
  });

  test("leaves the tree alone when the file is outside the content directory", () => {
    const tree = createTree("make-tool.md");

    transform(tree, { path: "/site/src/pages/about.md" });

    expect(readAnchorHref(tree)).toBe("make-tool.md");
  });

  test("leaves anchors without a string href alone", () => {
    const tree = createTree(["a.md", "b.md"]);

    transform(tree, { path: `${CONTENT_DIR}/make-tool.md` });

    expect(readAnchorHref(tree)).toEqual(["a.md", "b.md"]);
  });

  test("leaves external links alone", () => {
    const tree = createTree("https://github.com/alexgorbatchev/dotfiles/blob/main/README.md");

    transform(tree, { path: `${CONTENT_DIR}/make-tool.md` });

    expect(readAnchorHref(tree)).toBe("https://github.com/alexgorbatchev/dotfiles/blob/main/README.md");
  });
});
