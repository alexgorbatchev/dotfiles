# @dotfiles/docs

Static documentation site for `@alexgorbatchev/dotfiles`, built with Astro and Starlight.

## Overview

The documentation site is served at `https://alexgorbatchev.github.io/dotfiles/`. It renders markdown references, installation guides, configuration docs, and API specifications.

## Source of Truth & Content Synchronization

The canonical source of truth for all documentation is `pkg/embedded/skill/`. `.agents/skills/dotfiles` is a relative symlink to that directory.

- `src/pages/index.astro` is the home page. Its sections are in `src/sections/` and their behavior is in `src/home/`.
- `docsNav.ts` lists every documentation page in reading order. The sidebar, the front page at `/docs/` (`src/pages/docs.astro`) and the page descriptions come from it.
- `packages/docs/sync.ts` copies the root `README.md` to the Overview page at `/overview/`.
- `packages/docs/sync.ts` copies skill references from `.agents/skills/dotfiles/` into `src/content/docs/`.
- It rewrites relative markdown links (`.md`) to clean Starlight web routes at build time.
- It also copies `scripts/managed-installer/install.sh` to `public/install.sh` so the hosted install script is always published from the current tree.

## Publishing

Every push to `main` publishes the site and the install script, after all CI checks pass on that commit. The last job of `.github/workflows/ci.yml` calls `.github/workflows/docs.yml`, which has no trigger of its own.

- To publish without a commit, run `gh workflow run ci.yml --ref main`. It runs the checks first. On any other branch it runs only the checks.
- Re-running CI for an old commit publishes nothing when a newer run on `main` has succeeded. To undo a published change, revert it.

## Documentation pages

Starlight renders the pages. `src/starlight/` replaces its header, page title, table of contents and column layout, `src/docs/` holds the browser behavior, and `src/styles/docs.css` the style.

- Add a page to `docsNav.ts` when you add a reference file. Its `word` is what the disc board beside the title spells.
- `findApiLinks.ts` links calls in TypeScript examples to their reference. Add an entry when a builder or shell method is added. The build test checks every target.
- `rehypeAlerts.ts` renders GitHub alerts such as `> [!TIP]` as asides.

`src/discs/` draws the flip discs for both the home page and the documentation.

## Home page

The home page replays recorded CLI behavior in the browser. Keep it accurate when the CLI changes:

- `REPLAY_TOOLS` in `src/home/constants.ts` holds release asset names, sizes and version output recorded from a real run. Record them again rather than editing them by hand.
- `src/home/mergeText.ts` reproduces `drift.Merge` from `pkg/drift`, including which lines a conflict covers. Its test cases are outputs of the Go function.
- Every definition the page can show is type-checked against the generated declarations by `src/home/__tests__/composeTool.test.ts`, which needs `just prepare`.

Overpass and Overpass Mono are bundled in `src/assets/fonts/` under the SIL Open Font License.

## Commands

All commands are run from the workspace root or inside `packages/docs`:

| Command                           | Action                                                   |
| :-------------------------------- | :------------------------------------------------------- |
| `bun --cwd packages/docs dev`     | Starts local development server at `localhost:4321`      |
| `bun --cwd packages/docs build`   | Builds the production site to `./dist/`                  |
| `bun --cwd packages/docs preview` | Previews the production build locally                    |
| `bun --cwd packages/docs sync`    | Syncs content from `.agents/skills/dotfiles/`            |
| `just docs-links`                 | Validates documentation links, anchors, and reachability |
