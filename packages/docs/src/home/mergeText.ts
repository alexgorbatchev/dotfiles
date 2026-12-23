import type { IMergeResult } from "./types";

type Side = "local" | "desired";

/** Lines `start` up to `end` of the base were replaced by lines `sideStart` up to `sideEnd` of one side. */
interface IChange {
  start: number;
  end: number;
  sideStart: number;
  sideEnd: number;
  side: Side;
}

interface ICandidate {
  baseIndex: number;
  sideIndex: number;
  previous: ICandidate | undefined;
}

/**
 * Longest common subsequence by Hunt and McIlroy. Several can be equally long, and which one is
 * found decides where a conflict starts, so this follows the CLI's diff3 library step for step.
 */
function findCommonLines(base: string[], side: string[]): ICandidate | undefined {
  const positions = new Map<string, number[]>();
  side.forEach((line, index) => positions.set(line, [...(positions.get(line) ?? []), index]));

  const root: ICandidate = { baseIndex: -1, sideIndex: -1, previous: undefined };
  const candidates = [root];

  base.forEach((line, baseIndex) => {
    let rank = 0;
    let pending = candidates[0] ?? root;

    for (const sideIndex of positions.get(line) ?? []) {
      const found = candidates.findIndex((candidate, index) => {
        const next = candidates[index + 1];
        return index >= rank && candidate.sideIndex < sideIndex && (next === undefined || next.sideIndex > sideIndex);
      });
      if (found === -1) {
        continue;
      }
      const extended: ICandidate = { baseIndex, sideIndex, previous: candidates[found] };
      candidates[rank] = pending;
      rank = found + 1;
      pending = extended;
      if (rank === candidates.length) {
        break;
      }
    }

    candidates[rank] = pending;
  });

  return candidates.at(-1);
}

function findChanges(base: string[], lines: string[], side: Side): IChange[] {
  const changes: IChange[] = [];
  let end = base.length;
  let sideEnd = lines.length;

  for (let match = findCommonLines(base, lines); match !== undefined; match = match.previous) {
    const start = match.baseIndex + 1;
    const sideStart = match.sideIndex + 1;
    if (start !== end || sideStart !== sideEnd) {
      changes.unshift({ start, end, sideStart, sideEnd, side });
    }
    end = match.baseIndex;
    sideEnd = match.sideIndex;
  }

  return changes;
}

/** Collects the lines one side has for the base region `start` to `end`. */
function readRegion(lines: string[], changes: IChange[], start: number, end: number): string[] {
  const first = changes[0];
  const last = changes.at(-1);
  if (first === undefined || last === undefined) {
    return [];
  }
  return lines.slice(first.sideStart - (first.start - start), last.sideEnd + (end - last.end));
}

/**
 * Three-way line merge with the results and conflict markers of the CLI's `drift.Merge`: the change
 * made on disk is combined with the change made in the repository, against what was last written.
 */
export function mergeText(base: string, local: string, desired: string): IMergeResult {
  const baseLines = base.split("\n");
  const sides: Record<Side, string[]> = { local: local.split("\n"), desired: desired.split("\n") };
  const changes = [
    ...findChanges(baseLines, sides.local, "local"),
    ...findChanges(baseLines, sides.desired, "desired"),
  ].sort((left, right) => left.start - right.start);

  const merged: string[] = [];
  let conflicts = 0;
  let copied = 0;

  while (changes.length > 0) {
    const region = changes.splice(0, 1);
    const start = region[0]?.start ?? 0;
    let end = region[0]?.end ?? 0;
    while (changes[0] !== undefined && changes[0].start <= end) {
      end = Math.max(end, changes[0].end);
      region.push(...changes.splice(0, 1));
    }

    merged.push(...baseLines.slice(copied, start));
    copied = end;

    const [localLines, desiredLines] = (["local", "desired"] as const).map((side) =>
      readRegion(
        sides[side],
        region.filter((change) => change.side === side),
        start,
        end,
      ),
    );

    if (region.length === 1) {
      merged.push(...(localLines ?? []), ...(desiredLines ?? []));
    } else if (localLines?.join("\n") === desiredLines?.join("\n") && localLines?.length === desiredLines?.length) {
      merged.push(...(localLines ?? []));
    } else {
      conflicts += 1;
      merged.push("<<<<<<< local", ...(localLines ?? []), "=======", ...(desiredLines ?? []), ">>>>>>> dotfiles");
    }
  }

  merged.push(...baseLines.slice(copied));
  return { merged: merged.join("\n"), conflicts };
}
