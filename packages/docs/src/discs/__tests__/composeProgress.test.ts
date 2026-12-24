import { describe, expect, test } from "bun:test";

import { composeProgress } from "../composeProgress";

const GRID = { columns: 10, rows: 1 };

describe("composeProgress", () => {
  test("half-turns the start of each section before the reader gets there", () => {
    expect(composeProgress(GRID, 0, [0.2, 0.7])).toEqual([0, 0, 1, 0, 0, 0, 0, 1, 0, 0]);
  });

  test("fills up to the reader and over the sections already passed", () => {
    expect(composeProgress(GRID, 0.5, [0.2, 0.7])).toEqual([2, 2, 2, 2, 2, 0, 0, 1, 0, 0]);
  });

  test("keeps a section at the very end of the page on the strip", () => {
    expect(composeProgress(GRID, 0, [1])).toEqual([0, 0, 0, 0, 0, 0, 0, 0, 0, 1]);
  });

  test("fills every row alike", () => {
    expect(composeProgress({ columns: 2, rows: 2 }, 0.5, [])).toEqual([2, 0, 2, 0]);
  });
});
