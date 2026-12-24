/** Where the eye rests, as a share of the window height. A heading above it is the one being read. */
export const READING_LINE = 0.33;

/**
 * Finds the section being read: the last one that starts above the reading line. `tops` are the
 * positions of the headings in the window, in document order. The end of the page belongs to the
 * last section, which may be too short to reach the line.
 */
export function findCurrentSection(tops: readonly number[], readingLine: number, isAtEnd: boolean): number {
  if (isAtEnd) {
    return tops.length - 1;
  }
  return Math.max(
    0,
    tops.findLastIndex((top) => top <= readingLine),
  );
}
