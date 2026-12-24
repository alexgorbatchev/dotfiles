import { spawn } from "node:child_process";
import { readdir, readFile } from "node:fs/promises";
import { basename, join } from "node:path";
import { setTimeout as wait } from "node:timers/promises";

const clipFormat = ["-c:v", "libvpx-vp9", "-crf", "30", "-b:v", "0", "-row-mt", "1", "-pix_fmt", "yuv420p"];
// Least change of a colour channel, out of 255, that counts. Text and shapes drawn in real time
// shift slightly between recordings; anything drawn on request is the same every time.
const visible = { still: 2, clip: 4, live: 16 };

const running = new Set();

/** End every command that still runs, for an interrupted script. */
export function stopCommands() {
  for (const child of running) child.kill();
}

/** Run a command and return its output. `input` is an iterable of buffers. */
export async function run(command, args, { input, ...options } = {}) {
  const child = spawn(command, args, { ...options, stdio: [input ? "pipe" : "ignore", "pipe", "pipe"] });
  running.add(child);
  const output = [];
  let errors = "";
  child.stdout.on("data", (data) => output.push(data));
  child.stderr.on("data", (data) => (errors = (errors + data).slice(-2000)));
  const closed = new Promise((resolve, reject) => {
    child.on("error", (error) => {
      running.delete(child);
      reject(error.code === "ENOENT" ? new Error(`${command} is not installed or not on PATH`) : error);
    });
    child.on("close", (status, signal) => {
      running.delete(child);
      resolve(status ?? signal);
    });
  });
  closed.catch(() => {});
  if (input) {
    child.stdin.on("error", () => {}); // The exit code below explains a closed pipe.
    try {
      for await (const data of input) {
        if (!child.stdin.write(data)) {
          await Promise.race([new Promise((resolve) => child.stdin.once("drain", resolve)), closed]);
        }
      }
    } catch (error) {
      child.kill();
      await closed.catch(() => {});
      throw error;
    }
    child.stdin.end();
  }
  const status = await closed;
  if (status !== 0) throw new Error(`${command} failed (${status}):\n${errors.trim()}`);
  return Buffer.concat(output);
}

/**
 * Record a window or an Android device with agent-snip while `act` runs, and return `path`.
 * `target` holds agent-snip's options for what to record. `act` starts after `delay` milliseconds.
 */
export async function film(path, { target, seconds, act, delay = 1000 }) {
  let finished = false;
  const acting = wait(delay)
    .then(act)
    .then(() => (finished = true));
  const options = ["--duration", String(seconds), "-o", path];
  const recording = run("agent-snip", ["screen", "record", ...target, ...options]).then(() => finished);
  // Wait for both, so that a failure leaves nothing running beside the next recording.
  const [movie, action] = await Promise.allSettled([recording, acting]);
  for (const { status, reason } of [movie, action]) if (status === "rejected") throw reason;
  if (!movie.value) {
    throw new Error(`\`act\` was still running when the recording ended. Raise \`seconds\` or shorten it.`);
  }
  return path;
}

/** Fail early, and with a reason, when ffmpeg can't do what the glossary needs. */
export async function checkTools() {
  const picture = ["-f", "lavfi", "-i", "color=size=16x16:duration=0.1"];
  const still = ["-frames:v", "1", "-c:v", "libwebp", "-f", "null", "-"];
  const clip = ["-fps_mode", "passthrough", "-c:v", "libvpx-vp9", "-f", "null", "-"];
  await run("ffmpeg", ["-v", "error", ...picture, ...still, ...clip]).catch((error) => {
    const needs =
      "The glossary needs ffmpeg 5.1 or newer with libwebp and libvpx-vp9. Homebrew has them in `ffmpeg-full`.";
    throw new Error(`${needs}\n${error.message}`);
  });
  await run("ffprobe", ["-version"]);
}

const ffmpeg = (args, input) => run("ffmpeg", ["-v", "error", "-y", ...args], { input });

/** Crop a picture, dim everything but the spotlit part, and fit the rest into the frame. */
function filters({ pixels: { width, height }, crop, spotlight, background = "black@0" }) {
  const steps = [];
  if (crop) steps.push(`crop=${crop.width}:${crop.height}:${crop.x}:${crop.y}`);
  if (spotlight) {
    const { x, y } = spotlight;
    const [right, bottom] = [x + spotlight.width, y + spotlight.height];
    const shade = (...box) => `drawbox=${box.join(":")}:black@0.45:fill`;
    // A height or width of 0 would mean all of it, so leave those boxes out.
    if (y > 0) steps.push(shade(0, 0, "iw", y));
    steps.push(shade(0, bottom, "iw", "ih"));
    if (x > 0) steps.push(shade(0, y, x, spotlight.height));
    steps.push(shade(right, y, "iw", spotlight.height));
    steps.push(`drawbox=${x - 6}:${y - 6}:${spotlight.width + 12}:${spotlight.height + 12}:0x4da3ff:6`);
  }
  steps.push(`scale=${width}:${height}:force_original_aspect_ratio=decrease:flags=lanczos`, "format=rgba");
  steps.push(`pad=${width}:${height}:-1:-1:color=${background}`);
  return steps.join(",");
}

/** Write a picture as WebP. Without `quality` it is lossless, which keeps interface text sharp. */
export async function writeStill(source, target, { quality, ...picture }) {
  const format = quality === undefined ? ["-lossless", "1"] : ["-quality", String(quality)];
  await ffmpeg(["-i", source, "-frames:v", "1", "-vf", filters(picture), "-c:v", "libwebp", ...format, target]);
}

/** Encode PNG frames, or a finished movie at `source`, as a silent VP9 clip. */
export async function writeClip({ frames, source }, target, { fps, seconds, background = "black", ...picture }) {
  const input = source ? ["-i", source] : ["-f", "image2pipe", "-framerate", String(fps), "-c:v", "png", "-i", "-"];
  // Recorders stop a little early at times, so hold the last frame for up to a quarter of a second.
  const filter = `${filters({ ...picture, background })},tpad=stop_mode=clone:stop_duration=0.25,fps=${fps}`;
  const total = Math.round(seconds * fps);
  const plain = ["-fflags", "+bitexact", "-flags:v", "+bitexact"]; // Leave out random identifiers.
  await ffmpeg([...input, "-an", "-vf", filter, "-frames:v", String(total), ...clipFormat, ...plain, target], frames);
  const { frames: written } = await probe(target);
  if (written < total) {
    throw new Error(`The movie is only about ${(written / fps - 0.25).toFixed(1)} of the ${seconds} seconds long`);
  }
}

/** Take the picture shown before a clip plays from the clip itself. */
export async function writePoster(clip, target, { at, seconds, fps, ...options }) {
  const total = Math.round(seconds * fps);
  const frame = Math.min(Math.round(at * total), total - 1);
  const still = `${target}.png`;
  await ffmpeg(["-i", clip, "-vf", `select=eq(n\\,${frame})`, "-frames:v", "1", still]);
  await writeStill(still, target, options);
}

/** Size of a WebP picture from its first bytes, so that checking stills doesn't take ffprobe. */
async function stillSize(path) {
  const data = await readFile(path);
  const kind = data.toString("latin1", 8, 16);
  if (kind === "WEBPVP8X" && data.length >= 30) {
    return { width: 1 + data.readUIntLE(24, 3), height: 1 + data.readUIntLE(27, 3) };
  }
  if (kind === "WEBPVP8L" && data.length >= 25) {
    const bits = data.readUInt32LE(21);
    return { width: 1 + (bits & 0x3fff), height: 1 + ((bits >>> 14) & 0x3fff) };
  }
}

export async function probe(path) {
  const still = path.endsWith(".webp") && (await stillSize(path));
  if (still) return { ...still, frames: 1, fps: 0 };
  const fields = "stream=codec_name,width,height,nb_read_packets,r_frame_rate";
  const select = ["-v", "error", "-count_packets", "-select_streams", "v:0"];
  const report = await run("ffprobe", [...select, "-show_entries", fields, "-of", "json", path]);
  const stream = JSON.parse(report).streams[0];
  if (!stream?.width) throw new Error(`${basename(path)} holds no picture`);
  const [a, b] = stream.r_frame_rate.split("/").map(Number);
  return { width: stream.width, height: stream.height, frames: Number(stream.nb_read_packets), fps: a / b };
}

/** The frames of a picture or clip, with four bytes for each pixel. */
async function decode(path, { width, height }) {
  const filter = `scale=${width}:${height}:flags=area`;
  const raw = ["-fps_mode", "passthrough", "-pix_fmt", "rgba", "-f", "rawvideo", "-"];
  const data = await ffmpeg(["-i", path, "-vf", filter, ...raw]);
  const length = 4 * width * height;
  return Array.from({ length: data.length / length }, (_, i) => data.subarray(i * length, (i + 1) * length));
}

const differs = (a, b, i, limit) =>
  Math.abs(a[i] - b[i]) > limit ||
  Math.abs(a[i + 1] - b[i + 1]) > limit ||
  Math.abs(a[i + 2] - b[i + 2]) > limit ||
  Math.abs(a[i + 3] - b[i + 3]) > limit;

/** Share of the pixels that differ between two frames. */
function share(a, b, limit) {
  let count = 0;
  for (let i = 0; i < a.length; i += 4) if (differs(a, b, i, limit)) count++;
  return (4 * count) / a.length;
}

// Interactions recorded in real time never land on exactly the same frames. While something
// moves, a pixel passes through the values it had just before and after, so accept any value
// within the range the other clip covers in the surrounding half second. `shift` is how many
// frames later the other clip shows the same moment.
function unmatched(from, to, fps, shift) {
  const reach = Math.ceil(fps / 4);
  const worst = { change: 0, frame: 0 };
  for (let i = 0; i < from.length; i += Math.ceil(fps / 2)) {
    const middle = Math.min(Math.max(i + shift, 0), to.length - 1);
    const around = to.slice(Math.max(0, middle - reach), middle + reach + 1);
    const nearest = Buffer.from(from[i]);
    for (let k = 0; k < nearest.length; k++) {
      let low = 255;
      let high = 0;
      for (const frame of around) {
        if (frame[k] < low) low = frame[k];
        if (frame[k] > high) high = frame[k];
      }
      nearest[k] = Math.min(Math.max(nearest[k], low), high);
    }
    const change = share(from[i], nearest, visible.live);
    if (change > worst.change) Object.assign(worst, { change, frame: i });
  }
  return worst;
}

// A busy machine also starts the whole interaction late, by up to a second, so line the two clips
// up first.
function unmatchedLive(x, y, fps) {
  const step = Math.ceil(fps / 4);
  let best;
  for (const steps of [0, -1, 1, -2, 2, -3, 3, -4, 4]) {
    const shift = steps * step;
    const worst = largest([unmatched(x, y, fps, shift), unmatched(y, x, fps, -shift)]);
    if (!best || worst.change < best.change) best = worst;
    if (!best.change) break;
  }
  return best;
}

const largest = (changes) => changes.reduce((worst, next) => (next.change > worst.change ? next : worst));

/**
 * Largest share of pixels that differ between two files, from 0 to 1, and the frame it is in.
 * A different shape or length is 1, and so is an old file that can't be read.
 * `live` ignores differences of up to a second in the timing of two recordings of the same interaction.
 */
export async function difference(before, after, { live = false } = {}) {
  const b = await probe(after);
  const a = await probe(before).catch(() => ({}));
  if (a.width !== b.width || a.height !== b.height || a.frames !== b.frames) return { change: 1, frame: 0 };
  // Half size is enough to compare clips and takes a quarter of the memory.
  const size = b.frames > 1 ? { width: b.width / 2, height: b.height / 2 } : b;
  const y = await decode(after, size);
  const x = await decode(before, size).catch(() => []);
  if (x.length !== y.length) return { change: 1, frame: 0 };
  if (live) return unmatchedLive(x, y, b.fps);
  const limit = b.frames > 1 ? visible.clip : visible.still;
  return largest(y.map((picture, frame) => ({ change: share(x[frame], picture, limit), frame })));
}

/** Draw the new picture, or one frame of a new clip, in grey, with red wherever the old one differs. */
export async function writeDifference(before, after, target, { frame = 0, live = false }) {
  const { width, height, frames } = await probe(after);
  const [x, y] = [await decode(before, { width, height }), await decode(after, { width, height })];
  const [a, b] = [x[frame], y[frame]];
  if (!a || !b) return false;
  const limit = live ? visible.live : frames > 1 ? visible.clip : visible.still;
  const picture = Buffer.alloc(3 * width * height);
  for (let i = 0, o = 0; i < b.length; i += 4, o += 3) {
    const grey = 150 + (0.299 * b[i] + 0.587 * b[i + 1] + 0.114 * b[i + 2]) * 0.35;
    picture.set(differs(a, b, i, limit) ? [226, 26, 50] : [grey, grey, grey], o);
  }
  const raw = ["-f", "rawvideo", "-pix_fmt", "rgb24", "-video_size", `${width}x${height}`, "-i", "-"];
  await ffmpeg([...raw, "-frames:v", "1", "-c:v", "libwebp", "-lossless", "1", target], [picture]);
  return true;
}

/** Whether anything visibly moves in a clip. */
export async function moves(path) {
  const { width, height, fps } = await probe(path);
  const frames = await decode(path, { width: width / 2, height: height / 2 });
  return frames.some((frame, i) => i % Math.ceil(fps / 4) === 0 && share(frames[0], frame, visible.live) > 0);
}

export async function listMedia(directory) {
  try {
    return (await readdir(directory)).filter((name) => /\.web[mp]$/.test(name)).map((name) => join(directory, name));
  } catch (error) {
    if (error.code === "ENOENT") return [];
    throw error;
  }
}
