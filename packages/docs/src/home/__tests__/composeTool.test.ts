import fs from "node:fs";
import path from "node:path";
import { $ } from "bun";
import { afterAll, beforeAll, describe, expect, test } from "bun:test";

import { composeTool } from "../composeTool";
import { COMPOSER_PARTS, COMPOSER_SOURCES, INSTALL_METHODS } from "../constants";
import type { ComposerPartId, ComposerSourceId } from "../types";

const REPO_ROOT = path.resolve(import.meta.dir, "../../../../..");
const PART_IDS = COMPOSER_PARTS.map(({ id }) => id);

function compose(source: ComposerSourceId, parts: ComposerPartId[]): string {
  return composeTool(source, new Set(parts))
    .map(({ text }) => text)
    .join("\n");
}

/** Every subset of the parts, each in page order. */
function listSubsets(): ComposerPartId[][] {
  return Array.from({ length: 2 ** PART_IDS.length }, (_, mask) =>
    PART_IDS.filter((_id, index) => Math.floor(mask / 2 ** index) % 2 === 1),
  );
}

describe("composeTool", () => {
  let root: string;

  beforeAll(() => {
    const scratch = path.join(REPO_ROOT, ".tmp");
    fs.mkdirSync(scratch, { recursive: true });
    root = fs.mkdtempSync(path.join(scratch, "docs-compose-"));
  });

  afterAll(() => fs.rmSync(root, { recursive: true, force: true }));

  test("writes only the source when no part is chosen", () => {
    expect(compose("brew", [])).toMatchInlineSnapshot(`
      "import { defineTool } from "@alexgorbatchev/dotfiles";

      export default defineTool((install) =>
        install("brew", { formula: "gh" })
          .bin("gh")
      );"
    `);
  });

  test("groups shell settings and imports the helpers it uses", () => {
    expect(compose("pacman", ["alias", "secret"])).toMatchInlineSnapshot(`
      "import { defineTool, secret } from "@alexgorbatchev/dotfiles";

      export default defineTool((install) =>
        install("pacman", { package: "github-cli" })
          .bin("gh")
          .sudo()
          .shell((shell) =>
            shell
              .aliases({ ghp: "gh pr" })
              .env({ GH_TOKEN: secret("1password", "op://Dev/GitHub/token") })
          )
      );"
    `);
  });

  test("every definition the page can show type-checks against the published declarations", async () => {
    const definitions = COMPOSER_SOURCES.flatMap(({ id }) => listSubsets().map((parts) => compose(id, parts)));
    const examples = INSTALL_METHODS.map(
      ({ example }) =>
        `import { defineTool } from "@alexgorbatchev/dotfiles";\nexport default defineTool((install) => ${example});`,
    );
    await Promise.all(
      [...definitions, ...examples].map((source, index) => Bun.write(path.join(root, `${index}.tool.ts`), source)),
    );
    await Bun.write(
      path.join(root, "tsconfig.json"),
      JSON.stringify({ extends: path.join(REPO_ROOT, "tsconfig.json"), include: ["*.tool.ts"], exclude: [] }),
    );

    const result = await $`${path.join(REPO_ROOT, "node_modules/.bin/tsc")} -p ${root}`.quiet().nothrow();

    expect(result.stdout.toString()).toBe("");
    expect(result.exitCode).toBe(0);
  });
});
