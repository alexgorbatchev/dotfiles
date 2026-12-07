import fs from "node:fs";
import path from "node:path";

/** Removes a temporary directory if it was created. */
export function cleanupDir(dir?: string): void {
  if (dir) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

/** Collects the `href` of every element matched by `selector`, in document order. */
export async function collectHrefs(html: string, selector: string): Promise<string[]> {
  const hrefs: string[] = [];
  const rewriter = new HTMLRewriter().on(selector, {
    element(element) {
      const href = element.getAttribute("href");
      if (href !== null) {
        hrefs.push(href);
      }
    },
  });

  await rewriter.transform(new Response(html)).text();

  return hrefs;
}

/** Collects every non-empty `id` attribute in an HTML document. */
export async function collectIds(html: string): Promise<Set<string>> {
  const ids = new Set<string>();
  const rewriter = new HTMLRewriter().on("[id]", {
    element(element) {
      const id = element.getAttribute("id");
      if (id !== null && id !== "") {
        ids.add(id);
      }
    },
  });

  await rewriter.transform(new Response(html)).text();

  return ids;
}

/** Checks every internal link and `#anchor` across all built HTML pages in `distDir`. */
export async function findBrokenInternalLinks(distDir: string, base: string, selector: string): Promise<string[]> {
  const pages = new Map<string, string>();
  const idsCache = new Map<string, Set<string>>();

  for await (const file of new Bun.Glob("**/index.html").scan({ cwd: distDir })) {
    pages.set(file, await Bun.file(path.join(distDir, file)).text());
  }

  async function getPageIds(relFile: string): Promise<Set<string>> {
    let ids = idsCache.get(relFile);
    if (ids === undefined) {
      ids = await collectIds(pages.get(relFile) ?? "");
      idsCache.set(relFile, ids);
    }
    return ids;
  }

  const broken: string[] = [];

  for (const [file, html] of pages) {
    const hrefs = await collectHrefs(html, selector);
    for (const href of hrefs) {
      if (/^[a-z][a-z\d+.-]*:/i.test(href) || href.startsWith("//")) {
        continue;
      }
      const hashIdx = href.indexOf("#");
      const rawPath = hashIdx === -1 ? href : href.slice(0, hashIdx);
      const fragment = hashIdx === -1 ? undefined : decodeURIComponent(href.slice(hashIdx + 1));

      let targetFile: string;
      if (rawPath === "") {
        targetFile = file;
      } else if (rawPath.startsWith(base)) {
        const route = rawPath.slice(base.length).replace(/^\/+|\/+$/g, "");
        targetFile = route === "" ? "index.html" : `${route}/index.html`;
      } else {
        broken.push(`${file}: unexpected non-base internal href "${href}"`);
        continue;
      }

      if (!pages.has(targetFile)) {
        broken.push(`${file}: broken link "${href}" (missing ${targetFile})`);
        continue;
      }

      if (fragment !== undefined && fragment !== "") {
        const ids = await getPageIds(targetFile);
        if (!ids.has(fragment)) {
          broken.push(`${file}: broken anchor "${href}" (#${fragment} not found in ${targetFile})`);
        }
      }
    }
  }

  return broken;
}
