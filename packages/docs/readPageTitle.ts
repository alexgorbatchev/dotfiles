import fs from "node:fs";
import path from "node:path";

const TITLE_PATTERN = /^title:\s*"?(.+?)"?$/m;

/** Reads the title `sync.ts` gave a page, or nothing when there is no such page. */
export function readPageTitle(contentDir: string, slug: string): string | undefined {
  const file = path.join(contentDir, `${slug}.md`);
  return fs.existsSync(file) ? TITLE_PATTERN.exec(fs.readFileSync(file, "utf8"))?.[1] : undefined;
}
