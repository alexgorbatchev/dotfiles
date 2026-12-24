import fs from "node:fs";
import path from "node:path";
import { $ } from "bun";
import { afterAll, beforeAll, describe, expect, test } from "bun:test";

import { cleanupDir } from "./helpers";

const DOCS_DIR = path.resolve(import.meta.dir, "..");
const REPO_ROOT = path.resolve(DOCS_DIR, "../..");
const CANONICAL_REFERENCES_DIR = path.join(REPO_ROOT, ".agents/skills/dotfiles/references");

describe("documentation sync", () => {
  let tmpDir: string;

  beforeAll(async () => {
    const tmpBase = process.env.TMPDIR ?? path.join(REPO_ROOT, ".tmp");
    fs.mkdirSync(tmpBase, { recursive: true });
    tmpDir = fs.mkdtempSync(path.join(tmpBase, "docs-sync-test-"));
    await $`bun ${path.join(DOCS_DIR, "sync.ts")}`
      .env({
        ...process.env,
        DOCS_DEST_DIR: tmpDir,
      })
      .quiet();
  });

  afterAll(() => {
    cleanupDir(tmpDir);
  });

  test("content docs contains every reference from canonical skill", () => {
    const canonicalFiles = Array.from(new Bun.Glob("**/*.md").scanSync({ cwd: CANONICAL_REFERENCES_DIR })).sort();

    expect(canonicalFiles.length).toBeGreaterThan(0);

    for (const relFile of canonicalFiles) {
      const destPath = path.join(tmpDir, relFile);
      expect(fs.existsSync(destPath)).toBe(true);
    }
  });

  test("content docs contains no extra or orphaned files", () => {
    const contentFiles = Array.from(new Bun.Glob("**/*").scanSync({ cwd: tmpDir }))
      .filter((file) => !fs.statSync(path.join(tmpDir, file)).isDirectory())
      .filter((file) => file !== "overview.md" && file !== ".gitkeep" && file !== "install.sh")
      .sort();

    for (const relFile of contentFiles) {
      const canonicalPath = path.join(CANONICAL_REFERENCES_DIR, relFile);
      expect(fs.existsSync(canonicalPath)).toBe(true);
    }

    const canonicalFiles = Array.from(new Bun.Glob("**/*.md").scanSync({ cwd: CANONICAL_REFERENCES_DIR })).sort();
    expect(contentFiles).toEqual(canonicalFiles);
  });

  test("content docs matches canonical skill references content", () => {
    const canonicalFiles = Array.from(new Bun.Glob("**/*.md").scanSync({ cwd: CANONICAL_REFERENCES_DIR }));

    for (const relFile of canonicalFiles) {
      const canonicalContent = fs.readFileSync(path.join(CANONICAL_REFERENCES_DIR, relFile), "utf8");
      const docContent = fs.readFileSync(path.join(tmpDir, relFile), "utf8");

      // sync.ts adds frontmatter (title) and strips the first H1 heading.
      // After stripping frontmatter from doc and leading H1 from canonical, bodies must match.
      const docBody = docContent.replace(/^---[\s\S]*?---\n*/, "").trim();
      const canonicalBody = canonicalContent
        .replace(/^---[\s\S]*?---\n*/, "")
        .replace(/^#\s+(.+)$\n*/m, "")
        .trim();

      expect(docBody).toBe(canonicalBody);
    }
  });

  test("gives each page the description, edit link and contents depth the website uses", () => {
    const page = fs.readFileSync(path.join(tmpDir, "getting-started/cli-reference.md"), "utf8");

    expect(page).toStartWith(
      [
        "---",
        'description: "Every command and flag."',
        "editUrl: https://github.com/alexgorbatchev/dotfiles/edit/main/pkg/embedded/skill/references/getting-started/cli-reference.md",
        "tableOfContents: { minHeadingLevel: 2, maxHeadingLevel: 4 }",
        "title: CLI Reference",
        "---",
      ].join("\n"),
    );
  });

  test("cli-reference includes the tool add command documentation", () => {
    const cliRefPath = path.join(tmpDir, "getting-started/cli-reference.md");
    const content = fs.readFileSync(cliRefPath, "utf8");
    expect(content).toContain("dotfiles tool add");
  });

  test("creates install.sh and overview.md in output directory", () => {
    const installerPath = path.join(tmpDir, "install.sh");
    expect(fs.existsSync(installerPath)).toBe(true);
    const expectedInstaller = fs.readFileSync(path.join(REPO_ROOT, "scripts/managed-installer/install.sh"), "utf8");
    expect(fs.readFileSync(installerPath, "utf8")).toBe(expectedInstaller);

    const overviewPath = path.join(tmpDir, "overview.md");
    expect(fs.existsSync(overviewPath)).toBe(true);
    const overviewContent = fs.readFileSync(overviewPath, "utf8");

    const rootReadme = fs.readFileSync(path.join(REPO_ROOT, "README.md"), "utf8");
    expect(overviewContent).toMatch(/^---\ndescription: .+\neditUrl: .+\/README\.md\ntitle: Overview\n---/);

    const expectedBody = rootReadme
      .replace(/^#\s+(.+)$\n*/m, "")
      .replace(/^## Documentation\n[\s\S]*?(?=^## )/m, "")
      .replace(/\]\((?:\.agents\/skills\/dotfiles|pkg\/embedded\/skill)\/references\//g, "](")
      .trim();
    const actualBody = overviewContent.replace(/^---[\s\S]*?---\n*/, "").trim();
    expect(actualBody).toBe(expectedBody);
    expect(actualBody).not.toContain("## Documentation");
    expect(actualBody).not.toContain("pkg/embedded/skill/references/");
    expect(actualBody).not.toContain(".agents/skills/dotfiles/references/");
  });
});
