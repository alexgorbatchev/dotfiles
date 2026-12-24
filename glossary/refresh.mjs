#!/usr/bin/env node
import { spawn } from "node:child_process";
import { existsSync, rmSync } from "node:fs";
import { mkdir, mkdtemp, readdir, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { basename, dirname, join, relative, resolve } from "node:path";
import { setTimeout as wait } from "node:timers/promises";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { describeChange, writeSheet } from "./changes.mjs";
import { checkTools, difference, listMedia, moves, probe, stopCommands } from "./media.mjs";
import { launch, photographScreen, record, renderScenes } from "./record.mjs";
import { auditSeen, auditSources, writeSeen } from "./sources.mjs";

const help = `Photograph the application again and replace the glossary media that changed.

Usage: node refresh.mjs [CODE...] [options]

  CODE         Entries to photograph, such as P01 M02. All of them by default.
  --check      Replace nothing. Report the media that no longer match the application.
  --offline    Only check that entries, captures, screens, source code and media files agree, and
               that no code changed since its picture. Needs neither the application nor a browser,
               and ffprobe only for clips.
  --accept     Take no pictures. Record that those of the given codes still match their changed code.
  --force      Replace media even when nothing visible changed.
  --reuse      Photograph the application that already runs at \`url\` instead of starting it.
  --jobs N     Captures to run at once (default 3). Live recordings always run one at a time.
  --dir PATH   Glossary directory (default: the one holding this script).

Whatever changed is shown before and after in changes/index.html, which Git ignores.
Settings and captures live in captures.mjs, entries in site/entries.js.
Exit codes: 0 up to date or refreshed, 1 out of date or a capture failed, 2 wrong usage or setup.`;

class SetupError extends Error {}

async function load(directory) {
  const read = (name) => import(pathToFileURL(join(directory, name)).href);
  const [{ default: settings }, glossary, { screens: shown }] = await Promise.all([
    read("captures.mjs"),
    read("site/entries.js"),
    read("site/screens.js"),
  ]);
  const config = { scale: 2, fps: 20, screens: {}, ...settings, root: fileURLToPath(settings.root) };
  const [media, screens] = [join(directory, "site/media"), join(directory, "site/screens")];
  return { directory, config, glossary, shown, media, screens };
}

const slugOf = (name) => name.toLowerCase().replaceAll(/[^a-z0-9]+/g, "-");

/** The codes of the parts to mark on a screen. A scene shows every part photographed from it, and those with a box. */
function codesOn({ scene, parts = {} }, { captures }) {
  if (!scene) return Array.isArray(parts) ? parts : Object.keys(parts);
  return Object.keys(captures).filter(
    (code) => (captures[code].scene === scene && captures[code].target) || Object.hasOwn(parts, code),
  );
}

/** Problems that show without opening the application. */
function audit({ config, glossary }) {
  const { entries, groups, retired = [], size } = glossary;
  const problems = [];
  const pixels = [size.width * config.scale, size.height * config.scale];
  if (pixels.some((value) => !Number.isInteger(value) || value % 4)) {
    problems.push(`size × scale must be multiples of 4, not ${pixels.join("×")}`);
  }
  const codes = new Set();
  const names = new Set();
  for (const { code, name = "", description, adjustments = [], clip } of entries) {
    const report = (message) => problems.push(`${code}: ${message}`);
    if (!/^[A-Z]\d{2}$/.test(code)) report("a code is a capital letter and two digits");
    else if (!groups[code[0]]) report(`no group is called ${code[0]}`);
    if (retired.includes(code)) report("this code is retired. Pick a new one");
    if (codes.has(code)) report("code used twice");
    if (name && names.has(name.toLowerCase())) report("name used twice");
    codes.add(code);
    names.add(name.toLowerCase());
    if (!name || !description || !adjustments.length || adjustments.some(([term, meaning]) => !term || !meaning)) {
      report("needs a name, a description and at least one adjustment");
    }
    const capture = config.captures[code];
    if (!capture) {
      report("no capture");
      continue;
    }
    if (Boolean(clip) !== Boolean(capture.seconds)) report("`clip` and `seconds` disagree");
    const { scene, produce } = capture;
    if (scene) {
      const [runner, name] = scene.split("/");
      if (!config.scenes?.[runner] || !name)
        report(`scene ${scene} doesn't start with the name of a command in \`scenes\``);
    } else if (!produce && !capture.target) {
      report("needs `target`, `scene` or `produce`");
    }
    if (capture.seconds && !produce && !scene && Boolean(capture.act) === Boolean(capture.frame)) {
      report("a clip needs either `act` or `frame`");
    }
  }
  for (const code of Object.keys(config.captures)) {
    if (!codes.has(code)) problems.push(`${code}: a capture without an entry`);
  }
  for (const [name, screen] of Object.entries(config.screens)) {
    const unknown = codesOn(screen, config).filter((code) => !config.captures[code]?.target && !screen.scene);
    if (unknown.length) problems.push(`${name}: ${unknown.join(" ")} can't be found on a page without a \`target\``);
    if (screen.scene && !Object.values(screen.parts ?? {}).every(({ x, y, width, height }) => x + y + width + height)) {
      problems.push(`${name}: on a scene, \`parts\` gives each code a box: { x, y, width, height }`);
    }
    const strange = Object.keys(screen.scene ? (screen.parts ?? {}) : {}).filter((code) => !config.captures[code]);
    if (strange.length) problems.push(`${name}: ${strange.join(" ")} is no capture`);
    if (screen.scene && !config.scenes?.[screen.scene.split("/")[0]]) {
      problems.push(`${name}: scene ${screen.scene} doesn't start with the name of a command in \`scenes\``);
    }
  }
  problems.push(...auditSources(config));
  return problems;
}

async function auditMedia({ config, glossary, media }) {
  const { entries, size } = glossary;
  const problems = [];
  const expected = new Set(entries.flatMap(({ code, clip }) => [`${code}.webp`, ...(clip ? [`${code}.webm`] : [])]));
  const files = (await listMedia(media)).map((path) => basename(path));
  for (const name of expected) if (!files.includes(name)) problems.push(`${name}: missing`);
  await Promise.all(
    files.map(async (name) => {
      if (!expected.has(name)) return problems.push(`${name}: belongs to no entry. Delete it`);
      try {
        const { width, height, frames } = await probe(join(media, name));
        if (width !== size.width * config.scale || height !== size.height * config.scale) {
          problems.push(`${name}: is ${width}×${height}`);
        }
        const { seconds } = config.captures[name.slice(0, 3)] ?? {};
        if (name.endsWith("webm") && seconds && Math.abs(frames - seconds * config.fps) > 1) {
          problems.push(`${name}: is ${frames / config.fps} seconds long`);
        }
      } catch (error) {
        problems.push(`${name}: ${error.message}`);
      }
    }),
  );
  return problems.sort();
}

async function auditScreens({ config, glossary, shown, screens }) {
  const problems = [];
  const again = "Photograph its entries again";
  for (const [name, screen] of Object.entries(config.screens)) {
    const drawn = shown.find((candidate) => candidate.name === name);
    if (!drawn || !existsSync(join(screens, drawn.file))) {
      problems.push(`${name}: this screen was never photographed`);
      continue;
    }
    const marked = drawn.parts.map(({ code }) => code);
    const missing = codesOn(screen, config).filter((code) => !marked.includes(code));
    if (missing.length) problems.push(`${name}: doesn't mark ${missing.join(" ")} yet. ${again}`);
    const gone = marked.filter((code) => !glossary.entries.some((entry) => entry.code === code));
    if (gone.length) problems.push(`${name}: still marks ${gone.join(" ")}. ${again}`);
  }
  for (const { name } of shown) if (!config.screens[name]) problems.push(`${name}: not in \`screens\` any more`);
  return problems;
}

/** Whether a clip is recorded as it happens. Whatever `produce` runs may do so too. */
const isLive = ({ act, produce, seconds }) => Boolean(act || (produce && seconds));

/** What to undo at once when somebody interrupts the script. */
const atInterrupt = new Set([stopCommands]);
for (const name of ["SIGINT", "SIGTERM"]) {
  process.once(name, () => {
    for (const undo of atInterrupt) undo();
    process.exit(130);
  });
}

const answers = (url) =>
  fetch(url, { signal: AbortSignal.timeout(2000) }).then(
    () => true,
    () => false,
  );

/** Start the application, or use the one that runs. Returns a function that stops what it started. */
async function serve({ url, serve: command, root }, reuse) {
  if (await answers(url)) {
    if (!command || reuse) return async () => {};
    const advice = "Stop it, or pass --reuse if it is the version of the application to photograph";
    throw new SetupError(`Something already answers at ${url}. ${advice}`);
  }
  if (!command) {
    throw new SetupError(`Nothing answers at ${url}. Start the application, or set \`serve\` in captures.mjs`);
  }
  // A process group of its own, so that stopping it also stops what it started.
  const child = spawn(command[0], command.slice(1), { cwd: root, detached: true, stdio: ["ignore", "ignore", "pipe"] });
  let log = "";
  let ended = false;
  child.stderr.on("data", (data) => (log = (log + data).slice(-2000)));
  child.on("error", (error) => {
    ended = true;
    log += error.message;
  });
  child.on("exit", () => (ended = true));
  const signal = (name) => {
    try {
      return process.kill(-child.pid, name);
    } catch {
      return false; // The whole group has ended.
    }
  };
  const end = () => signal("SIGTERM");
  atInterrupt.add(end);
  const stop = async () => {
    atInterrupt.delete(end);
    if (!child.pid) return;
    signal("SIGTERM");
    for (let i = 0; i < 50 && signal(0); i++) await wait(100);
    signal("SIGKILL");
  };
  for (let i = 0; i < 240 && !ended; i++) {
    if (await answers(url)) return stop;
    await wait(250);
  }
  const reason = ended ? "exited before anything answered" : "ran for a minute, but nothing answered";
  await stop();
  throw new SetupError(`\`${command.join(" ")}\` ${reason} at ${url}\n${log}`);
}

async function pool(items, jobs, work) {
  const queue = [...items];
  const worker = async () => {
    while (queue.length) await work(queue.shift());
  };
  await Promise.all(Array.from({ length: jobs }, worker));
}

const differ = "Its recordings differ from each other. Try again on a quieter machine, or draw it with `frame`";

/** Compare new media with the current ones. The change is Infinity when there are none. */
async function compare(code, { config, media }, directory) {
  const { seconds, tolerance = seconds ? 0.002 : 0.0001 } = config.captures[code];
  const live = isLive(config.captures[code]);
  const names = seconds ? [`${code}.webm`, `${code}.webp`] : [`${code}.webp`];
  if (seconds && !(await moves(join(directory, names[0])))) throw new Error("Nothing moves in this clip");
  const files = names.map((name) => ({ from: join(directory, name), to: join(media, name) }));
  const outcome = { files, live, tolerance, change: Infinity, frame: 0, isChanged: true };
  if (!files.every(({ to }) => existsSync(to))) return outcome;
  Object.assign(outcome, await difference(files[0].to, files[0].from, { live }));
  // The poster of a live recording shifts with its timing, so there the clip decides for both.
  if (seconds && !live && outcome.change <= tolerance) {
    outcome.change = (await difference(files[1].to, files[1].from)).change;
  }
  return { ...outcome, isChanged: outcome.change > tolerance };
}

/** Photograph an entry, and a live recording again until two of them agree on a change. */
async function take(code, project, job) {
  const changed = [];
  let outcome;
  for (let left = isLive(project.config.captures[code]) ? 3 : 1; left; left--) {
    try {
      const directory = await mkdtemp(join(job.directory, `${code}-`));
      await record(code, { ...job, directory });
      outcome = await compare(code, project, directory);
    } catch (error) {
      outcome = { error };
      continue;
    }
    if (!outcome.live || !outcome.isChanged || outcome.change === Infinity) return outcome;
    // On a busy machine an interaction can start late or stutter. A change that comes from the
    // application shows the same way twice.
    for (const { files } of changed) {
      const { change } = await difference(files[0].from, outcome.files[0].from, { live: true });
      if (change <= outcome.tolerance) return outcome;
    }
    changed.push(outcome);
    outcome = { error: new Error(differ) };
  }
  return outcome;
}

/** Photograph a whole screen and mark its parts. */
async function takeScreen(name, { config, shown, screens }, job) {
  const screen = config.screens[name];
  const slug = slugOf(name);
  const file = `${slug}.webp`;
  try {
    const drawn = { name, file, ...(await photographScreen(screen, slug, codesOn(screen, config), job)) };
    const outcome = { screen: drawn, files: [{ from: join(job.directory, file), to: join(screens, file) }], frame: 0 };
    const old = shown.find((candidate) => candidate.name === name);
    if (!old || !existsSync(outcome.files[0].to)) return { ...outcome, change: Infinity, isChanged: true };
    const { change } = await difference(outcome.files[0].to, outcome.files[0].from);
    const isMoved = JSON.stringify(old) !== JSON.stringify(drawn);
    return { ...outcome, change, isMoved, isChanged: isMoved || change > (screen.tolerance ?? 0.0001) };
  } catch (error) {
    return { error };
  }
}

async function capture(codes, project, { jobs, reuse, directory }) {
  const { config, glossary } = project;
  const names = Object.keys(config.screens).filter((name) =>
    codesOn(config.screens[name], config).some((code) => codes.includes(code)),
  );
  const wanted = [...codes.map((code) => config.captures[code]), ...names.map((name) => config.screens[name])];
  const usesPage = wanted.some(({ produce, scene }) => !produce && !scene);
  const scenes = await renderScenes(wanted, { config, directory }).catch((error) => {
    throw new SetupError(error.message);
  });
  const stop = usesPage ? await serve(config, reuse) : async () => {};
  const outcomes = new Map();
  let browser;
  const report = (name, outcome) => {
    outcomes.set(name, outcome);
    console.log(`${name}  ${describeChange(outcome)}`);
  };
  try {
    if (usesPage) browser = await launch(config.launch);
    const job = { browser, scenes, config, size: glossary.size, directory };
    // Other work would make live recordings stutter.
    const live = codes.filter((code) => isLive(config.captures[code]));
    const others = codes.filter((code) => !live.includes(code));
    const work = async (code) => report(code, await take(code, project, job));
    await pool(others, jobs, work);
    await pool(names, jobs, async (name) => report(name, await takeScreen(name, project, job)));
    await pool(live, 1, work);
  } finally {
    await browser?.close();
    await stop();
  }
  return outcomes;
}

/** Put new files in place, and record what the pictures and screens now show. */
async function store(outcomes, project, { force, all }) {
  const { directory, config, glossary, shown, media, screens } = project;
  await Promise.all([mkdir(media, { recursive: true }), mkdir(screens, { recursive: true })]);
  const done = [...outcomes].filter(([, { error }]) => !error);
  for (const [, { files, isChanged }] of done) {
    if (isChanged || force) for (const { from, to } of files) await rename(from, to);
  }
  const drawn = new Map(shown.map((screen) => [screen.name, screen]));
  for (const [name, { screen }] of done) if (screen) drawn.set(name, screen);
  const list = Object.keys(config.screens).flatMap((name) => drawn.get(name) ?? []);
  if (JSON.stringify(list) !== JSON.stringify(shown)) {
    const note = "// Written by refresh.mjs from `screens` in captures.mjs.\n";
    await writeFile(
      join(directory, "site/screens.js"),
      `${note}export const screens = ${JSON.stringify(list, null, 2)};\n`,
    );
  }
  project.shown = list;
  for (const file of await readdir(screens)) {
    if (!list.some((screen) => screen.file === file)) await rm(join(screens, file));
  }
  const codes = done.filter(([, { screen }]) => !screen).map(([code]) => code);
  await writeSeen(directory, codes, config, { ...glossary, all: all && done.length === outcomes.size });
}

async function refresh(codes, project, options) {
  const { directory: home, glossary } = project;
  // Moving a file into place needs the same disk, which the system's temporary directory may not be on.
  const directory = await mkdtemp(join(options.check ? tmpdir() : home, ".glossary-"));
  const clean = () => rmSync(directory, { recursive: true, force: true, maxRetries: 5 });
  atInterrupt.add(clean);
  try {
    await checkTools().catch((error) => {
      throw new SetupError(error.message);
    });
    const outcomes = await capture(codes, project, { ...options, directory });
    const sheet = await writeSheet(join(home, "changes"), outcomes, glossary);
    if (sheet) console.log(`Compare them in ${relative(process.cwd(), sheet)}`);
    const results = [...outcomes.values()];
    if (!options.check) await store(outcomes, project, options);
    const failed = codes.filter((code) => outcomes.get(code).error);
    if (failed.length) console.error(`Not replaced. Try again with: ${command(...failed)}`);
    if (results.some(({ error }) => error)) return 1;
    return options.check && results.some(({ isChanged }) => isChanged) ? 1 : 0;
  } finally {
    atInterrupt.delete(clean);
    clean();
  }
}

const command = (...args) => ["node", relative(process.cwd(), process.argv[1]), ...args].join(" ");

function parse(args) {
  try {
    return parseArgs({
      args,
      allowPositionals: true,
      options: {
        check: { type: "boolean" },
        offline: { type: "boolean" },
        accept: { type: "boolean" },
        force: { type: "boolean" },
        reuse: { type: "boolean" },
        jobs: { type: "string", default: "3" },
        dir: { type: "string", default: dirname(fileURLToPath(import.meta.url)) },
        help: { type: "boolean", short: "h" },
      },
    });
  } catch (error) {
    throw new SetupError(error.message);
  }
}

async function checkOffline(project) {
  const { directory, config, glossary } = project;
  const seen = await auditSeen(directory, config, glossary);
  const problems = [...(await auditMedia(project)), ...(await auditScreens(project)), ...seen.problems];
  if (!problems.length) {
    console.log("Entries, captures, code and media agree.");
    return 0;
  }
  console.error(problems.join("\n"));
  if (seen.refresh) console.error(`Photograph again with: ${command(...seen.stale)}`);
  return 1;
}

async function main(args) {
  const { values, positionals } = parse(args);
  if (values.help) {
    console.log(help);
    return 0;
  }
  const jobs = Number(values.jobs);
  if (!Number.isInteger(jobs) || jobs < 1) throw new SetupError("--jobs takes a whole number from 1");
  const project = await load(resolve(values.dir));
  const problems = audit(project);
  if (problems.length) {
    console.error(problems.join("\n"));
    return values.offline ? 1 : 2;
  }
  if (values.offline) return checkOffline(project);
  const available = Object.keys(project.config.captures);
  const chosen = [...new Set(positionals.map((code) => code.toUpperCase()))];
  const unknown = chosen.filter((code) => !available.includes(code));
  if (unknown.length) throw new SetupError(`Unknown code: ${unknown.join(", ")}`);
  if (values.accept) {
    if (!chosen.length) throw new SetupError("--accept needs the codes whose pictures you looked at");
    await writeSeen(project.directory, chosen, project.config, project.glossary);
    return 0;
  }
  const all = !chosen.length;
  const status = await refresh(all ? available : chosen, project, { ...values, jobs, all });
  if (chosen.length || status) return status;
  // A full run also finds the files of removed entries.
  const left = [...(await auditMedia(project)), ...(values.check ? [] : await auditScreens(project))];
  if (left.length) console.error(left.join("\n"));
  return left.length ? 1 : 0;
}

main(process.argv.slice(2)).then(
  (status) => (process.exitCode = status),
  (error) => {
    console.error(error instanceof SetupError ? error.message : (error.stack ?? error));
    process.exitCode = 2;
  },
);
