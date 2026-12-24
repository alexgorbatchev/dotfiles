// How to photograph each entry of site/entries.js. `node refresh.mjs --help` lists the commands.
import { failed, now, pending, stub } from "./demo.mjs";

const client = "packages/dashboard/src/client";
// A file, or the block that starts at the one line of it holding `text`.
const at = (file, text) => (text ? `${client}/${file}#${text}` : `${client}/${file}`);
const component = (name, text) => at(`components/${name}.tsx`, text);
const template = (name, text) => at(`templates/${name}.tsx`, text);

const row = (name) => `[aria-label="Tool inventory"] > li:has([aria-label="View ${name}"])`;
const card = (title) => `[data-testid="Card"]:has([data-testid="CardTitle"]:text-is("${title}"))`;
const bat = "/tools/bat";
const batRow = row("bat");
const notice = '[data-testid="RequestStateNotice"]';
const operations = '[data-testid="OperationStatus"]';

/** Click, then take the pointer away so that nothing looks hovered. */
async function click(page, target) {
  await target.click();
  await page.mouse.move(0, 0);
}

/** Bring a part to the middle of the window, away from the edges that would cut its outline. */
const centre = (selector) => (page) =>
  page.locator(selector).evaluate((element) => element.scrollIntoView({ block: "center" }));

/** The same, once `content` has loaded and the part has its full height. */
const centreAfter = (content, selector) => async (page) => {
  await page.locator(content).waitFor();
  await centre(selector)(page);
};

/** Open a <details> element by its summary. */
const open = (summary) => async (page) => {
  const target = page.locator("summary", { hasText: summary }).first();
  await click(page, target);
  await target.locator("..").evaluate((element) => element.scrollIntoView({ block: "center" }));
};

/** Load the page again with some of the made-up answers replaced. */
const answering = (changes, next) => async (page) => {
  await stub(page, changes);
  await page.reload();
  await next?.(page);
};

const press = (name) => (page) => click(page, page.getByRole("button", { name, exact: true }).first());

async function search(page, query) {
  await click(page, page.getByRole("button", { name: /^Search/ }));
  await page.getByRole("combobox", { name: "Search tools by name or binary" }).fill(query);
}

const checked = answering(
  {
    "/tools/bat/check-update": {
      status: "update-available",
      currentVersion: "0.26.1",
      latestVersion: "0.27.0",
    },
  },
  press("Check for updates"),
);

const trust =
  "Error: Refusing to load cask demo/tap/fzf from untrusted tap demo/tap.\n" +
  "Run `brew trust --cask demo/tap/fzf` or `brew trust demo/tap` to trust it.";

export default {
  url: process.env.GLOSSARY_URL ?? "http://127.0.0.1:18791",
  // The real dashboard on the fixture project. `setup` answers its API requests instead of the server.
  serve: ["just", "dashboard", "--port", "18791"],
  root: new URL("..", import.meta.url),
  scale: 2,

  // Narrow enough to read the text of full-width parts.
  viewport: { width: 680, height: 1000 },

  async setup(page) {
    await page.clock.setFixedTime(now);
    await stub(page);
  },

  shared: [at("styles/globals.css")],

  screens: {
    "Tools list": {
      path: "/",
      viewport: { width: 1280, height: 1400 },
      parts: ["N01", "N02", "N03", "N04", "T01", "T02", "T04", "T05", "T06", "T09", "A02", "H06"],
    },
    "Filtered list": {
      path: "/?status=installed&sort=last-used",
      viewport: { width: 1280, height: 800 },
      parts: ["T03", "T07"],
    },
    "Tool page": {
      path: bat,
      viewport: { width: 1280, height: 1240 },
      parts: ["D01", "D02", "D03", "D04", "D05", "D07", "D08", "D09", "D10", "D11", "D17", "A01", "A03"],
    },
    "Tool page, end": {
      path: bat,
      viewport: { width: 1280, height: 1240 },
      prepare: (page) => page.locator("#readme").scrollIntoViewIfNeeded(),
      parts: ["D12", "D13", "D14", "D15"],
    },
    Health: {
      path: "/health",
      viewport: { width: 1280, height: 1240 },
      parts: ["H01", "H02", "H03", "H04", "H05"],
    },
    Settings: { path: "/settings", viewport: { width: 1280, height: 900 }, parts: ["H07"] },
    Search: {
      viewport: { width: 1280, height: 800 },
      prepare: (page) => search(page, "f"),
      parts: ["N05"],
    },
    "After an update check": {
      path: bat,
      viewport: { width: 1280, height: 800 },
      prepare: checked,
      parts: ["A05"],
    },
    "First start": { viewport: { width: 1280, height: 1000 }, prepare: answering({ "/tools": [] }), parts: ["T12"] },
  },

  captures: {
    N01: { spotlight: true, source: component("Nav", "export function Nav("), target: '[data-testid="Nav"]' },
    N02: {
      spotlight: true,
      source: component("Nav", "{links.map((link) => {"),
      target: '[data-testid="Nav"] a[aria-current="page"]',
    },
    N03: {
      spotlight: true,
      source: component("Nav", "{formattedVersion && ("),
      target: '[data-testid="Nav"] [data-testid="Badge"]',
    },
    N04: {
      spotlight: true,
      source: component("Nav", '<details class="w-full'),
      target: '[data-testid="Nav"] details',
      prepare: open("Project ·"),
    },
    N05: {
      source: component("CommandPalette", "<dialog"),
      target: '[data-testid="CommandPalette"]',
      prepare: (page) => search(page, "f"),
    },
    N06: {
      source: component("CommandPalette", "{!loading && !error && tools !== null && searchTerm"),
      target: '[data-testid="CommandPalette"]',
      prepare: (page) => search(page, "terraform"),
    },

    T01: { spotlight: true, source: template("Tools", '<section id="overview"'), target: "#overview > p" },
    T02: {
      spotlight: true,
      source: [
        component("ToolsTreeView", "grid min-w-0 grid-cols-2"),
        component("ToolsTreeView", '<label class="col-span-2'),
        component("ToolsTreeView", "{methods.map((method) => ("),
        component("ToolsTreeView", "{roots.map((root) => ("),
        component("ToolsTreeView", '<option value="last-used">'),
      ],
      target: '[role="search"]',
    },
    T03: {
      spotlight: true,
      source: component("ToolsTreeView", "flex min-h-8 flex-wrap"),
      path: "/?status=installed",
      target: 'div:has(> button:text-is("Reset filters"))',
    },
    T04: {
      spotlight: true,
      source: [component("ToolsTreeView", "Health checked: {"), component("ToolsTreeView", "{findingCount === 1")],
      target: 'p:has(> a:text-is("Review health"))',
    },
    T05: {
      spotlight: true,
      source: component("ToolsTreeView", "{rows.map(({ tool, binaries, sources }) => {"),
      target: batRow,
    },
    T06: {
      spotlight: true,
      source: component("ToolsTreeView", "{sources.map((source) => ("),
      target: `${batRow} details:has-text("bat.tool.ts")`,
      prepare: (page) => click(page, page.locator(batRow).getByText("bat.tool.ts", { exact: true })),
    },
    T07: {
      spotlight: true,
      source: component("ToolsTreeView", '{query.sort === "last-used" && ('),
      path: "/?sort=last-used",
      target: 'p:has-text("No usage recorded comes first")',
    },
    T08: {
      spotlight: true,
      source: component("ToolsTreeView", "No tools match these filters"),
      path: "/?q=terraform",
      target: 'p:has-text("No tools match these filters")',
    },
    T09: {
      spotlight: true,
      source: template("Tools", '<details id="activity"'),
      target: "#activity",
      prepare: open("Activity ·"),
    },
    T10: {
      spotlight: true,
      source: component("RecentTools"),
      target: card("Recently Added"),
      prepare: open("Activity ·"),
    },
    T11: {
      spotlight: true,
      source: template("Tools", "function UsageListCard("),
      target: card("Most Recently Used"),
      prepare: open("Activity ·"),
    },
    T12: {
      source: component("FirstToolSetup"),
      target: '[data-testid="FirstToolSetup"]',
      prepare: answering({ "/tools": [] }),
    },

    D01: {
      spotlight: true,
      source: template("ToolDetail", "flex flex-col items-start justify-between gap-3 md:flex-row"),
      path: bat,
      target: "#overview > div:first-child",
    },
    D02: { spotlight: true, source: component("StatusBadge"), path: bat, target: 'h1 + [data-testid="Badge"]' },
    D03: {
      spotlight: true,
      source: template("ToolDetail", '<nav aria-label="Tool sections"'),
      path: bat,
      target: '[aria-label="Tool sections"]',
    },
    D04: {
      spotlight: true,
      source: template("ToolDetail", "grid min-w-0 gap-3 rounded-lg border bg-card"),
      path: bat,
      target: "#overview > .grid",
    },
    D05: {
      spotlight: true,
      source: component("InstallMethodBadge"),
      path: bat,
      target: '#overview > .grid [data-testid="Badge"]',
    },
    D06: {
      spotlight: true,
      source: [
        template("ToolDetail", "{tool.config.dependencies && tool.config"),
        template("ToolDetail", "{dependentTools.length > 0 && ("),
      ],
      path: "/tools/fzf",
      target: '#overview > .grid > div:has(> span:text-is("Depends on"))',
    },
    D07: {
      spotlight: true,
      source: template("ToolDetail", "<details>"),
      path: bat,
      target: '#overview > details:has-text("Usage ·")',
      prepare: open("Usage ·"),
    },
    D08: {
      spotlight: true,
      source: component("ToolDriftCard", "export function ToolDriftCard("),
      path: bat,
      target: '[data-testid="ToolDriftCard"]',
    },
    D09: {
      spotlight: true,
      source: at("utils/driftPresentation.ts"),
      path: bat,
      target: "#drift article:first-of-type [data-testid=Badge]",
    },
    D10: {
      spotlight: true,
      source: component("ToolDriftCard", "{item.diff && ("),
      path: bat,
      target: "#drift article > div > pre",
    },
    D11: {
      spotlight: true,
      source: component("ToolDriftCard", "{(item.currentContent !== undefined ||"),
      path: bat,
      target: "#drift article details",
      prepare: open("Compare available content"),
    },
    D12: {
      spotlight: true,
      source: [component("FileTree"), component("ui/Tree")],
      path: bat,
      target: "#files",
      prepare: centre("#files"),
    },
    D13: {
      spotlight: true,
      source: component("ToolHistory"),
      path: bat,
      target: "#history",
      prepare: centreAfter("[data-testid=ToolHistory]", "#history"),
    },
    D14: {
      spotlight: true,
      source: component("ToolSourceCard"),
      path: `${bat}#source`,
      target: "#source",
      prepare: centreAfter("#source .shiki", "#source"),
    },
    D15: {
      spotlight: true,
      source: component("ReadmeCard"),
      path: `${bat}#readme`,
      target: "#readme",
      prepare: centreAfter("#readme .markdown-body", "#readme"),
    },
    D16: {
      spotlight: true,
      source: template("ToolDetail", "if (!tool) {"),
      path: "/tools/missing",
      target: '[data-testid="ToolDetail"]',
    },

    D17: {
      spotlight: true,
      source: template("ToolDetail", "{changedArtifacts > 0 && ("),
      path: bat,
      target: '#overview > a[href$="#drift"]',
    },

    A01: {
      spotlight: true,
      source: component("ToolActionButtons", "flex min-w-0 flex-wrap items-center"),
      path: bat,
      target: '[data-testid="ToolActionButtons"] > div:first-child',
    },
    A02: {
      spotlight: true,
      source: component("ToolActionButtons", "<p key={reason}"),
      target: `${row("zsh-vi-mode")} [data-testid="ToolActionButtons"] > p`,
    },
    A03: {
      spotlight: true,
      source: component("ToolActionButtons", "{isInstalled && capabilities.reinstall.enabled && ("),
      path: bat,
      target: '[data-testid="ToolActionButtons"] details',
      prepare: open("More actions"),
    },
    A04: {
      source: component("OperationStatus", "{pending && ("),
      path: "/tools/fzf",
      target: operations,
      seconds: 3,
      async prepare(page) {
        await stub(page, { "/tools/fzf/install": pending });
        await press("Install")(page);
        await page.locator(operations).waitFor();
      },
      // The spinner turns once a second. The seconds counter follows the page's own timer.
      async frame(page, t) {
        const ms = t * 3000;
        await page.clock.setFixedTime(Date.parse(now) + 12_000 + ms);
        await page.waitForFunction(
          ([selector, text]) => document.querySelector(selector)?.textContent === text,
          [`${operations} [role="timer"]`, `${12 + Math.floor(ms / 1000)}s elapsed`],
        );
        await page.evaluate((time) => {
          for (const animation of document.getAnimations()) {
            animation.pause();
            animation.currentTime = time;
          }
        }, ms);
      },
    },
    A05: {
      spotlight: true,
      source: [component("OperationStatus", "{results.length > 0 && ("), component("ToolActionBanner")],
      path: bat,
      target: operations,
      prepare: checked,
    },
    A06: {
      spotlight: true,
      source: component("ToolActionBanner"),
      path: "/tools/fzf",
      target: '[data-testid="ToolActionBanner"]',
      prepare: answering({ "/tools/fzf/install": failed("Download failed: connection timed out") }, press("Install")),
    },
    A07: {
      spotlight: true,
      source: [component("ToolActionBanner", "{command && ("), at("utils/formatError.ts")],
      path: "/tools/fzf",
      target: operations,
      prepare: answering({ "/tools/fzf/install": failed(trust) }, press("Install")),
    },

    H01: {
      spotlight: true,
      source: template("Health", "<header"),
      path: "/health",
      target: '[data-testid="Health"] > header',
    },
    H02: {
      spotlight: true,
      source: template("Health", "function HealthCheckCard("),
      path: "/health",
      target: card("Tool Installations"),
    },
    H03: {
      spotlight: true,
      source: [template("Health", "{check.findings.map((finding) => {"), at("utils/health.ts")],
      path: "/health",
      target: `${card("Tool Installations")} section`,
    },
    H04: {
      spotlight: true,
      source: template("Health", "{(check.details?.length || 0) > 0 && ("),
      path: "/health",
      target: `${card("Tool Installations")} details`,
      prepare: open("Diagnostic details"),
    },
    H05: {
      spotlight: true,
      source: template("Health", "{passing.length > 0 && ("),
      path: "/health",
      target: 'details:has(> summary:has-text("Passing checks"))',
      prepare: open("Passing checks"),
    },
    H06: {
      spotlight: true,
      source: component("ToolHealth"),
      target: `${row("ripgrep")} [data-testid="ToolHealth"]`,
    },

    H07: { spotlight: true, source: template("Settings"), path: "/settings", target: card("Project Paths") },
    M01: {
      spotlight: true,
      source: component("CopyButton"),
      path: "/settings",
      target: '[data-testid="CopyButton"]:has-text("Copy active configuration file")',
      context: { permissions: ["clipboard-read", "clipboard-write"] },
      prepare: press("Copy active configuration file"),
    },
    M02: {
      spotlight: true,
      source: component("RequestStateNotice"),
      path: "/health",
      target: notice,
      prepare: answering({ "/health": pending }),
    },
    M03: {
      spotlight: true,
      source: component("RequestStateNotice"),
      path: "/health",
      target: notice,
      prepare: answering({ "/health": failed("Checking health: permission denied") }),
    },
    M04: {
      spotlight: true,
      source: component("RequestStateNotice"),
      path: "/health",
      target: notice,
      async prepare(page) {
        await page.getByRole("button", { name: "Recheck health" }).waitFor();
        await stub(page, { "/health": failed("Checking health: permission denied") });
        await press("Recheck health")(page);
      },
    },
    M05: { source: template("NotFound"), path: "/missing", target: '[data-testid="NotFound"]' },
  },
};
