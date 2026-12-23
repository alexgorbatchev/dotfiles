import { describe, expect, test } from "bun:test";

import { composeBoard } from "../composeBoard";

const GRID = { columns: 6, rows: 2 };
const EXTENT = { start: 1, end: 5 };

function isLetter(column: number, row: number): boolean {
  return row === 0 && column >= 1 && column < 5;
}

describe("composeBoard", () => {
  test("half-turns the letters of a command that is not installed", () => {
    expect(composeBoard(GRID, isLetter, EXTENT, 0)).toEqual([0, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0]);
  });

  test("fills the letters from the left as the download advances", () => {
    expect(composeBoard(GRID, isLetter, EXTENT, 0.5)).toEqual([0, 2, 2, 1, 1, 0, 0, 0, 0, 0, 0, 0]);
  });

  test("fills every letter once installed", () => {
    expect(composeBoard(GRID, isLetter, EXTENT, 1)).toEqual([0, 2, 2, 2, 2, 0, 0, 0, 0, 0, 0, 0]);
  });
});
