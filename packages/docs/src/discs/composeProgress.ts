import type { DiscState, IGridSize } from "./types";

/**
 * Sets the strip of discs that shows how far down a page the reader is. `progress` and `marks` are
 * positions on the page from 0 to 1. A mark is where a section starts, half-turned until reached.
 */
export function composeProgress({ columns, rows }: IGridSize, progress: number, marks: readonly number[]): DiscState[] {
  const filled = Math.round(columns * progress);
  const markColumns = new Set(marks.map((mark) => Math.min(columns - 1, Math.floor(columns * mark))));

  return Array.from({ length: columns * rows }, (_, index): DiscState => {
    const column = index % columns;
    if (column < filled) {
      return 2;
    }
    return markColumns.has(column) ? 1 : 0;
  });
}
