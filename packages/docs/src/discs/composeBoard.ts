import type { DiscState, IGridSize } from "./types";

/** Reports whether the disc at `column`, `row` is part of the lettering. */
export type LetterMask = (column: number, row: number) => boolean;

export interface ILetterExtent {
  /** First column holding a letter disc. */
  start: number;
  /** Column after the last letter disc. */
  end: number;
}

/**
 * Sets every disc for a command that is `progress` (0 to 1) installed. The letters fill from left to
 * right, so they are the progress bar: half-turned discs are declared, bright ones are installed.
 */
export function composeBoard(
  { columns, rows }: IGridSize,
  isLetter: LetterMask,
  { start, end }: ILetterExtent,
  progress: number,
): DiscState[] {
  const filledTo = start + (end - start) * progress;

  return Array.from({ length: columns * rows }, (_, index): DiscState => {
    const column = index % columns;
    if (!isLetter(column, Math.floor(index / columns))) {
      return 0;
    }
    return column < filledTo ? 2 : 1;
  });
}
