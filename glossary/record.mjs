import { mkdtemp, readdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { setTimeout as wait } from "node:timers/promises";
import { run, writeClip, writePoster, writeStill } from "./media.mjs";

/** Open Chromium with whichever Playwright package the project has installed. */
export async function launch(options = {}) {
  for (const name of ["playwright", "@playwright/test", "playwright-core"]) {
    let found;
    try {
      found = await import(name);
    } catch (error) {
      if (error.code === "ERR_MODULE_NOT_FOUND" && error.message.includes(name)) continue;
      throw error;
    }
    return (found.chromium ?? found.default.chromium).launch(options);
  }
  throw new Error("Playwright is not installed. Add it to the project, then install its Chromium.");
}

/**
 * The part of a window to show: the usual frame centred on the target, or a larger one of the
 * same shape when the target doesn't fit. Never more than the window, which may be a phone's.
 */
export function region(box, size, viewport, padding = 16) {
  if (box.width > viewport.width || box.height > viewport.height) {
    const needed = `${Math.ceil(box.width)}×${Math.ceil(box.height)}`;
    throw new Error(`The target is ${needed}, larger than its window. Raise \`viewport\` or pick a smaller target.`);
  }
  const aspect = size.width / size.height;
  const room = Math.min(size.width, viewport.width);
  const wanted = Math.max(room, box.width + 2 * padding, (box.height + 2 * padding) * aspect);
  const width = Math.min(wanted, viewport.width);
  const height = Math.min(Math.max(width / aspect, box.height + 2 * padding), viewport.height);
  const clamp = (value, limit) => Math.min(Math.max(value, 0), limit);
  return {
    x: clamp(box.x + box.width / 2 - width / 2, viewport.width - width),
    y: clamp(box.y + box.height / 2 - height / 2, viewport.height - height),
    width,
    height,
  };
}

/** A box with some air around it, so that an outline doesn't touch what it marks. */
function loosen({ x, y, width, height }, window, gap = 8) {
  const [left, top] = [Math.max(x - gap, 0), Math.max(y - gap, 0)];
  const [right, bottom] = [Math.min(x + width + gap, window.width), Math.min(y + height + gap, window.height)];
  return { x: left, y: top, width: right - left, height: bottom - top };
}

/** A box of the window in pixels of a picture that starts at `origin`. */
function place(box, origin, scale) {
  const [x, y] = [Math.round((box.x - origin.x) * scale), Math.round((box.y - origin.y) * scale)];
  return { x, y, width: Math.round(box.width * scale), height: Math.round(box.height * scale) };
}

// Wait for fonts, images and entrance animations by comparing pictures.
async function settled(page, options) {
  let previous;
  for (let i = 0; i < 25; i++) {
    const picture = await page.screenshot(options);
    if (previous?.equals(picture)) return picture;
    previous = picture;
    await wait(100);
  }
  throw new Error("The picture never stopped changing. Freeze what moves in `prepare`, or record a clip.");
}

/** Turn pictures taken at uneven times into evenly spaced frames. */
export function resample(shots, seconds, fps) {
  let index = 0;
  return Array.from({ length: Math.round(seconds * fps) }, (_, i) => {
    while (index + 1 < shots.length && shots[index + 1].at <= i / fps) index++;
    return shots[index].picture;
  });
}

// Take pictures as fast as the browser allows while the interaction runs.
async function perform(page, target, { act, seconds }, options) {
  const shots = [{ at: 0, picture: await page.screenshot(options) }];
  const start = performance.now();
  let failure;
  let finished = false;
  const acting = act(page, target).then(
    () => (finished = true),
    (error) => (failure = error),
  );
  for (let at = 0; at < seconds && !failure; at = (performance.now() - start) / 1000) {
    shots.push({ at, picture: await page.screenshot(options) });
  }
  if (!failure && !finished) {
    throw new Error(`\`act\` was still running after ${seconds} seconds. Raise \`seconds\` or shorten it.`);
  }
  await acting;
  if (failure) throw failure;
  return shots;
}

async function* draw(page, target, { frame, seconds }, fps, options) {
  const total = Math.round(seconds * fps);
  for (let i = 0; i < total; i++) {
    await frame(page, i / total, target);
    yield await page.screenshot(options);
  }
}

async function encode({ still, crop, spotlight, ...clip }, code, { config, size, directory }) {
  const { fps, scale, captures } = config;
  const { background, seconds, poster: at = 0.75, quality = config.quality } = captures[code];
  const pixels = { width: size.width * scale, height: size.height * scale };
  const picture = { pixels, crop, spotlight, background, quality };
  const poster = join(directory, `${code}.webp`);
  if (!seconds) return writeStill(still, poster, picture);
  const movie = join(directory, `${code}.webm`);
  await writeClip(clip, movie, { ...picture, seconds, fps });
  await writePoster(movie, poster, { pixels, quality, at, seconds, fps });
}

/** Open the page a capture describes, do the work there, and close it. */
async function visit(capture, { browser, config }, work) {
  const viewport = capture.viewport ?? config.viewport ?? { width: 1280, height: 800 };
  const context = await browser.newContext({
    viewport,
    deviceScaleFactor: config.scale,
    colorScheme: "light",
    locale: "en-US",
    timezoneId: "UTC",
    reducedMotion: capture.seconds ? "no-preference" : "reduce",
    ...config.context,
    ...capture.context,
  });
  try {
    const page = await context.newPage();
    const problems = [];
    page.on("pageerror", (error) => problems.push(error.message));
    await config.setup?.(page);
    const url = new URL(capture.path ?? "/", config.url).href;
    const response = await page.goto(url);
    if (response && !response.ok()) throw new Error(`${url} answered ${response.status()}`);
    await capture.prepare?.(page);
    const result = await work(page, viewport);
    if (problems.length) throw new Error(`The page reported an error: ${problems[0]}`);
    return result;
  } finally {
    await context.close();
  }
}

/** Wait for a part of the page to show, and for the fonts and images around it. */
async function find(page, selector, { idle = 5000 }) {
  const target = page.locator(selector);
  await target.waitFor({ timeout: 10_000 }).catch((error) => {
    if (error.name !== "TimeoutError") throw error;
    throw new Error(`Nothing visible matched \`${selector}\` within 10 seconds`);
  });
  await page.evaluate(() => document.fonts.ready);
  // Late images would otherwise pop in after the picture looks settled. Pages that keep polling
  // never go quiet, so don't wait for long.
  await page.waitForLoadState("networkidle", { timeout: idle }).catch(() => {});
  return target;
}

async function photograph(code, job) {
  const { config, size, directory } = job;
  const capture = config.captures[code];
  await visit(capture, job, async (page, viewport) => {
    const target = await find(page, capture.target, config);
    await target.scrollIntoViewIfNeeded();
    const box = await target.boundingBox();
    const clip = region(box, size, viewport, capture.padding);
    const moving = { clip, animations: "allow", caret: "initial" };
    const result = { spotlight: capture.spotlight && place(loosen(box, viewport), clip, config.scale) };
    if (!capture.seconds) {
      result.still = join(directory, `${code}.png`);
      await writeFile(result.still, await settled(page, { clip, animations: "disabled" }));
    } else if (capture.frame) {
      result.frames = draw(page, target, capture, config.fps, moving);
    } else {
      result.frames = resample(await perform(page, target, capture, moving), capture.seconds, config.fps);
    }
    // Frames are drawn while they are encoded, so finish before the page closes.
    await encode(result, code, job);
  });
}

/**
 * Render the scenes of native applications, one run for each command in `config.scenes`.
 * Returns what `gpui-screenshots` reports about each picture, keyed by `runner/scene`.
 */
export async function renderScenes(captures, { config, directory }) {
  const wanted = new Map();
  for (const { scene } of captures) {
    if (!scene) continue;
    const [runner, name] = scene.split("/");
    wanted.set(runner, (wanted.get(runner) ?? new Set()).add(name));
  }
  const scenes = new Map();
  for (const [runner, names] of wanted) {
    const [command, ...args] = config.scenes[runner];
    const output = await mkdtemp(join(directory, `${runner}-`));
    const frames = join(output, "frames");
    console.error(`Rendering ${names.size} ${runner} scene(s). The first run also compiles the application.`);
    await run(command, [...args, "capture", output, ...names, "--manifest"], {
      cwd: config.root,
      env: { ...process.env, GLOSSARY_FRAMES: frames, GLOSSARY_FPS: String(config.fps) },
    });
    for (const picture of JSON.parse(await readFile(join(output, "manifest.json"), "utf8"))) {
      scenes.set(`${runner}/${picture.name}`, { ...picture, frames: join(frames, picture.name) });
    }
  }
  return scenes;
}

/** The picture of a scene, and the box in it that a capture shows. */
function rendered(name, { scenes }) {
  const picture = scenes.get(name);
  if (!picture) throw new Error(`The command rendered no scene called ${name.split("/")[1]}`);
  return picture;
}

/** A capture's box. With `target: "scene"` the application measured it in its real view. */
function boxOf(code, job) {
  const { scene, target } = job.config.captures[code];
  if (target !== "scene") return target;
  const box = rendered(scene, job).target;
  if (!box) throw new Error(`Scene ${scene} reported no box. Let it report one, or write it in captures.mjs`);
  return box;
}

async function useScene(code, job) {
  const { scene, padding, spotlight, seconds } = job.config.captures[code];
  const { path, scale, logical_width: width, logical_height: height, frames } = rendered(scene, job);
  const target = boxOf(code, job);
  const result = { still: path };
  if (target) {
    const shown = region(target, job.size, { width, height }, padding);
    result.crop = place(shown, { x: 0, y: 0 }, scale);
    result.spotlight = spotlight && place(loosen(target, { width, height }), shown, scale);
  }
  if (seconds) {
    const names = (await readdir(frames).catch(() => [])).filter((name) => name.endsWith(".png")).sort();
    if (!names.length) throw new Error(`The scene saved no pictures in $GLOSSARY_FRAMES/${scene.split("/")[1]}`);
    const shots = names.map((name, i) => ({ at: (i * seconds) / names.length, picture: join(frames, name) }));
    result.frames = (async function* () {
      for (const file of resample(shots, seconds, job.config.fps)) yield await readFile(file);
    })();
  }
  return encode(result, code, job);
}

/** Write CODE.webp, and CODE.webm for a clip, into `job.directory`. */
export async function record(code, job) {
  const { produce, scene } = job.config.captures[code];
  if (scene) return useScene(code, job);
  if (!produce) return photograph(code, job);
  const path = await produce(await mkdtemp(join(job.directory, `${code}-`)));
  return encode({ still: path, source: path }, code, job);
}

/**
 * Photograph a whole window as SLUG.webp and measure the parts on it, in the window's own pixels.
 * `codes` are the parts to look for.
 */
export async function photographScreen(screen, slug, codes, job) {
  const { config, directory } = job;
  const target = join(directory, `${slug}.webp`);
  const pixels = ({ width, height }, scale) => ({ width: width * scale, height: height * scale });
  if (screen.scene) {
    const picture = rendered(screen.scene, job);
    const size = { width: picture.logical_width, height: picture.logical_height };
    const parts = codes.map((code) => ({ code, ...(screen.parts?.[code] ?? boxOf(code, job)) }));
    await writeStill(picture.path, target, { pixels: pixels(size, picture.scale), quality: screen.quality });
    return { ...size, parts };
  }
  return visit(screen, job, async (page, size) => {
    const parts = [];
    for (const code of codes) {
      const { x, y, width, height } = await (await find(page, config.captures[code].target, config)).boundingBox();
      const [left, top] = [Math.max(x, 0), Math.max(y, 0)];
      const [right, bottom] = [Math.min(x + width, size.width), Math.min(y + height, size.height)];
      if (right - left < 1 || bottom - top < 1) throw new Error(`${code} is outside this window`);
      const box = { x: left, y: top, width: right - left, height: bottom - top };
      parts.push({
        code,
        ...Object.fromEntries(Object.entries(box).map(([name, value]) => [name, Math.round(value)])),
      });
    }
    const still = join(directory, `${slug}.png`);
    await writeFile(still, await settled(page, { animations: "disabled" }));
    await writeStill(still, target, { pixels: pixels(size, config.scale), quality: screen.quality });
    return { ...size, parts };
  });
}
