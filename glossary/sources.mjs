import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { readFile, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";

/**
 * The code a `source` names: a whole file, or with `path#text` the block that starts at the one line
 * holding `text`. A block goes on while lines are indented deeper or close it.
 */
export function readSource(root, source) {
  const [, path, text] = /^([^#]+)#?(.*)$/s.exec(source);
  let content;
  try {
    content = readFileSync(resolve(root, path), "utf8").replaceAll("\r\n", "\n");
  } catch (error) {
    if (error.code === "EISDIR") throw new Error(`source ${path} is a directory. Name the file that draws the part`);
    throw new Error(`source ${path} doesn't exist`);
  }
  if (!text) return content;
  const lines = content.split("\n");
  const found = lines.flatMap((line, i) => (line.includes(text) ? [i] : []));
  if (!found.length) throw new Error(`${path} no longer contains \`${text}\``);
  if (found.length > 1) throw new Error(`${path} contains \`${text}\` ${found.length} times. Give more of the line`);
  const indent = (line) => line.search(/\S/);
  const start = found[0];
  const depth = indent(lines[start]);
  let end = start + 1;
  let closed = false;
  for (let i = end; i < lines.length; i++) {
    const at = indent(lines[i]);
    if (at < 0) continue; // A blank line belongs to the block only when more of it follows.
    const line = lines[i].trim();
    if (at < depth) break;
    if (at === depth) {
      const opens = /^(\{|where\b)/.test(line) && !closed;
      if (!opens && !/^([)\]}>]|<\/|end\b)/.test(line)) break;
      closed ||= /^[\]}]/.test(line);
    }
    end = i + 1;
  }
  return lines.slice(start, end).join("\n");
}

const list = (source) => [source ?? []].flat();
const hash = (text) => createHash("sha256").update(text).digest("hex").slice(0, 12);

/** What the code of each source looks like now, by the name `captures.mjs` gives it. */
export const fingerprint = (root, source) =>
  Object.fromEntries(list(source).map((name) => [name, hash(readSource(root, name))]));

/** Problems with where the captures say their code is. */
export function auditSources({ root, captures, shared }) {
  const problems = [];
  const users = new Map();
  for (const [code, { source }] of [...Object.entries(captures), ["shared", { source: shared }]]) {
    if (code !== "shared" && !list(source).length) problems.push(`${code}: no \`source\``);
    for (const name of list(source)) {
      try {
        readSource(root, name);
      } catch (error) {
        problems.push(`${code}: ${error.message}`);
      }
      if (code !== "shared") users.set(name, [...(users.get(name) ?? []), code]);
    }
  }
  for (const [name, codes] of users) {
    if (codes.length < 4 || name.includes("#") || !existsSync(resolve(root, name))) continue;
    if (readSource(root, name).split("\n").length <= 200) continue;
    problems.push(
      `${codes.join(" ")}: all name the whole of ${name}. Point each at its place: \`${name}#text of a line\``,
    );
  }
  return problems;
}

const file = (directory) => join(directory, "seen.json");

/** The code each entry had when its picture was last taken or checked. */
export async function readSeen(directory) {
  try {
    return JSON.parse(await readFile(file(directory), "utf8"));
  } catch (error) {
    if (error.code === "ENOENT") return {};
    throw error;
  }
}

/** Remember the present code of `codes`, and forget what was retired. */
export async function writeSeen(directory, codes, { root, captures, shared }, { retired = [], all = false }) {
  const seen = await readSeen(directory);
  for (const code of codes) seen[code] = fingerprint(root, captures[code].source);
  for (const code of retired) if (!captures[code]) delete seen[code];
  if (all && shared) seen.shared = fingerprint(root, shared);
  if (!shared) delete seen.shared;
  const names = Object.keys(seen).sort();
  await writeFile(
    file(directory),
    `${JSON.stringify(Object.fromEntries(names.map((name) => [name, seen[name]])), null, 2)}\n`,
  );
}

/** Entries whose code changed since their picture, and entries that vanished. */
export async function auditSeen(directory, { root, captures, shared }, { entries, retired = [] }) {
  const seen = await readSeen(directory);
  const problems = [];
  const changed = (name, source) => {
    const now = fingerprint(root, source);
    const names = new Set([...Object.keys(now), ...Object.keys(seen[name] ?? {})]);
    return [...names].filter((key) => now[key] !== seen[name]?.[key]);
  };
  for (const { code } of entries) {
    if (!seen[code]) problems.push(`${code}: never photographed`);
    else {
      const names = changed(code, captures[code].source);
      if (names.length) problems.push(`${code}: ${names.join(", ")} changed since its picture`);
    }
  }
  const stale = problems.map((problem) => problem.slice(0, 3));
  const common = changed("shared", shared);
  if (common.length) problems.push(`all entries: ${common.join(", ")} changed since the last full run`);
  for (const code of Object.keys(seen)) {
    if (code === "shared" || retired.includes(code) || entries.some((entry) => entry.code === code)) continue;
    problems.push(`${code}: disappeared. Add its code to \`retired\`, or bring the entry back`);
  }
  const all = common.length || stale.length === entries.length;
  return { problems, stale: all ? [] : stale, refresh: Boolean(common.length || stale.length) };
}
