import type { IGridSize } from "./types";

const NEIGHBORS = [
  [-1, 0],
  [1, 0],
  [0, -1],
  [0, 1],
] as const;

/**
 * Removes single discs that stick out of a letter. Drawing a round letter this small can leave one at
 * the widest point of a curve. The end of a one-disc stroke stays: what it is attached to is as thin.
 */
export function dropSpurs({ columns, rows }: IGridSize, letters: readonly boolean[]): boolean[] {
  const isLit = (column: number, row: number): boolean =>
    column >= 0 && column < columns && row >= 0 && row < rows && letters[row * columns + column] === true;
  const litNeighbors = (column: number, row: number): number[][] =>
    NEIGHBORS.map(([x, y]) => [column + x, row + y]).filter(([x = -1, y = -1]) => isLit(x, y));

  return letters.map((lit, index) => {
    if (!lit) {
      return false;
    }
    const [neighbor, ...others] = litNeighbors(index % columns, Math.floor(index / columns));
    return neighbor === undefined || others.length > 0 || litNeighbors(neighbor[0] ?? 0, neighbor[1] ?? 0).length < 3;
  });
}
