import fs from "node:fs";
import path from "node:path";
import { $ } from "bun";

// The agent skill path links to the maintained source in pkg/embedded/skill.
const sourceDir = path.resolve(import.meta.dir, "../../.agents/skills/dotfiles");
const destDir = process.env.DOCS_DEST_DIR
  ? path.resolve(process.env.DOCS_DEST_DIR)
  : path.resolve(import.meta.dir, "src/content/docs");
const installerSourcePath = path.resolve(import.meta.dir, "../../scripts/managed-installer/install.sh");
const installerDestPath = process.env.DOCS_DEST_DIR
  ? path.join(destDir, "install.sh")
  : path.resolve(import.meta.dir, "public/install.sh");

// Clean and recreate destination
await $`rm -rf ${destDir} || true`.quiet();
await $`mkdir -p ${destDir}`.quiet();
await $`touch ${destDir}/.gitkeep`.quiet();

// Copy all files from skills references
await $`cp -R ${sourceDir}/references/. ${destDir}/`.quiet();

// Copy the installer
await $`cp ${installerSourcePath} ${installerDestPath}`.quiet();

// Copy the root README.md to be the overview page; src/pages/index.astro is the home page
const rootReadmePath = path.resolve(import.meta.dir, "../../README.md");
const overviewPath = path.join(destDir, "overview.md");
let overviewContent = fs.readFileSync(rootReadmePath, "utf8");

// Parse H1 from the root readme
const rootH1Match = overviewContent.match(/^#\s+(.+)$/m);
const overviewTitle = rootH1Match ? rootH1Match[1] : "Documentation";
if (rootH1Match) {
  overviewContent = overviewContent.replace(/^#\s+(.+)$\n*/m, "");
}
// Rewrite repo-root reference links so rehypeMarkdownLinks maps them to Starlight routes.
overviewContent = overviewContent.replace(
  /\]\((?:\.agents\/skills\/dotfiles|pkg\/embedded\/skill)\/references\//g,
  "](",
);
overviewContent = `---\ntitle: "${overviewTitle.replace(/"/g, '\\"')}"\n---\n\n` + overviewContent;
fs.writeFileSync(overviewPath, overviewContent);

// Add title to references if missing
const files = new Bun.Glob("**/*.md").scanSync({ cwd: destDir });
for (const file of files) {
  if (file === "overview.md") continue;

  const filePath = path.join(destDir, file);
  let content = fs.readFileSync(filePath, "utf8");
  if (!content.startsWith("---")) {
    // try to find first h1
    const h1Match = content.match(/^#\s+(.+)$/m);
    const title = h1Match ? h1Match[1] : path.basename(file, ".md");
    if (h1Match) {
      content = content.replace(/^#\s+(.+)$\n*/m, "");
    }
    content = `---\ntitle: ${title}\n---\n\n` + content;
    fs.writeFileSync(filePath, content);
  } else if (!content.match(/^title:/m)) {
    const h1Match = content.match(/^#\s+(.+)$/m);
    const title = h1Match ? h1Match[1] : path.basename(file, ".md");
    if (h1Match) {
      content = content.replace(/^#\s+(.+)$\n*/m, "");
    }
    content = content.replace(/^---/, `---\ntitle: ${title}`);
    fs.writeFileSync(filePath, content);
  } else {
    const h1Match = content.match(/^#\s+(.+)$/m);
    if (h1Match) {
      content = content.replace(/^#\s+(.+)$\n*/m, "");
      fs.writeFileSync(filePath, content);
    }
  }
}
