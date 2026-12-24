import fs from "node:fs";
import path from "node:path";
import { $ } from "bun";
import { afterAll, beforeAll, describe, expect, test } from "bun:test";

import { DOCS_PAGES } from "../docsNav";
import { prepareDocsWorkspace } from "../workspace";
import { cleanupDir, collectHrefs, findBrokenInternalLinks } from "./helpers";

const DOCS_DIR = path.resolve(import.meta.dir, "..");
let fixtureRoot: string;
let distDir: string;
// "Edit page" opens the markdown source on GitHub.
const MARKDOWN_HREF_PATTERN = /^(?!https:\/\/github\.com\/[^/]+\/[^/]+\/edit\/).*\.md(?:#.*)?$/;
const BUILD_TIMEOUT_MS = 180_000;
// Starlight decorates every heading with a `.sl-anchor-link`; only the links written in the source count.
const CONTENT_LINK_SELECTOR = ".sl-markdown-content a:not(.sl-anchor-link)";
// Links the site adds to calls in code examples. HTMLRewriter does not take a list inside `:not()`.
const API_LINK_SELECTOR = ".sl-markdown-content a.api-link";
const WRITTEN_LINK_SELECTOR = ".sl-markdown-content a:not(.sl-anchor-link):not(.api-link)";
const HOME_LINK_SELECTOR = ".hero a, .band a, .start a";

async function readPage(route: string): Promise<string> {
  return Bun.file(path.join(distDir, route, "index.html")).text();
}

describe("site build", () => {
  beforeAll(async () => {
    const scratch = process.env.TMPDIR ?? path.resolve(DOCS_DIR, "../../.tmp");
    fs.mkdirSync(scratch, { recursive: true });
    fixtureRoot = fs.mkdtempSync(path.join(scratch, "docs-build-"));
    const fixtureDocs = await prepareDocsWorkspace(fixtureRoot);
    distDir = path.join(fixtureDocs, "dist");
    await $`bun run build`
      .cwd(fixtureDocs)
      .env({ ...process.env, TMPDIR: fixtureRoot, NODE_COMPILE_CACHE: path.join(fixtureRoot, "node-compile-cache") })
      .quiet();
  }, BUILD_TIMEOUT_MS);

  afterAll(() => cleanupDir(fixtureRoot));

  test("leaves no markdown hrefs in any built page", async () => {
    const markdownHrefs: string[] = [];

    for await (const file of new Bun.Glob("**/index.html").scan({ cwd: distDir })) {
      const hrefs = await collectHrefs(await Bun.file(path.join(distDir, file)).text(), "a[href]");
      markdownHrefs.push(...hrefs.filter((href) => MARKDOWN_HREF_PATTERN.test(href)).map((href) => `${file}: ${href}`));
    }

    expect(markdownHrefs).toEqual([]);
  });

  test("resolves every internal link and anchor across all built pages", async () => {
    expect(await findBrokenInternalLinks(distDir, "/dotfiles/", CONTENT_LINK_SELECTOR)).toEqual([]);
  });

  test("resolves every link on the home page", async () => {
    expect(await collectHrefs(await readPage("."), HOME_LINK_SELECTOR)).toContain("/dotfiles/docs/");
    expect(await findBrokenInternalLinks(distDir, "/dotfiles/", HOME_LINK_SELECTOR)).toEqual([]);
  });

  test("links the calls in a code example to their reference", async () => {
    expect(await collectHrefs(await readPage("overview"), API_LINK_SELECTOR)).toContain(
      "/dotfiles/api-reference/shell-integration/#managed-blocks",
    );
  });

  test("ships the stylesheet its code examples ask for", async () => {
    const stylesheets = await collectHrefs(await readPage("make-tool"), "link[rel=stylesheet][href]");
    const codeStyles = stylesheets.filter((href) => href.includes("/_astro/ec."));

    expect(codeStyles).toHaveLength(1);
    for (const href of codeStyles) {
      expect(fs.existsSync(path.join(distDir, href.replace("/dotfiles/", "")))).toBe(true);
    }
  });

  test("lists every documentation page on the documentation front page", async () => {
    const hrefs = await collectHrefs(await readPage("docs"), ".docs-index a");

    expect(hrefs).toEqual(DOCS_PAGES.map(({ slug }) => `/dotfiles/${slug}/`));
    expect(await findBrokenInternalLinks(distDir, "/dotfiles/", ".docs-index a")).toEqual([]);
  });

  test("spells the name of the project on the documentation front page", async () => {
    expect(await readPage("docs")).toContain('data-word="dotfiles"');
  });

  test("offers the list of pages at an address that does not exist", async () => {
    const page = await Bun.file(path.join(distDir, "404.html")).text();

    expect(page).toContain('data-word="404"');
    expect(page).toContain('<a href="/dotfiles/docs/">list of all pages</a>');
  });

  test("renders GitHub alerts as asides", async () => {
    const page = await readPage("configuration/getting-started");

    expect(page).toContain("starlight-aside--caution");
    expect(page).not.toContain("[!IMPORTANT]");
  });

  test("rewrites a parent-relative link with a fragment", async () => {
    const hrefs = await collectHrefs(await readPage("configuration/virtual-environments"), WRITTEN_LINK_SELECTOR);

    expect(hrefs).toEqual(["/dotfiles/getting-started/cli-reference/#dotfiles-venv"]);
  });

  test("rewrites a parent-relative link to another section", async () => {
    const hrefs = await collectHrefs(await readPage("installation-methods/manual"), WRITTEN_LINK_SELECTOR);

    expect(hrefs).toEqual([
      "/dotfiles/installation-methods/curl-script/#scripts-that-install-themselves",
      "#binarypath-resolution",
      "/dotfiles/api-reference/core-api/#binary-patterns",
      "/dotfiles/installation-methods/curl-script/#scripts-that-install-themselves",
      "/dotfiles/api-reference/lifecycle-hooks/",
    ]);
  });

  test("rewrites current-directory and parent-relative links on the same page", async () => {
    const hrefs = await collectHrefs(await readPage("configuration/common-patterns"), WRITTEN_LINK_SELECTOR);

    expect(hrefs).toEqual([
      "/dotfiles/installation-methods/overview/",
      "/dotfiles/configuration/getting-started/",
      "/dotfiles/configuration/project-configuration/",
      "/dotfiles/make-tool/",
    ]);
  });
});
