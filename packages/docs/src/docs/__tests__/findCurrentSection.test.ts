import { describe, expect, test } from "bun:test";

import { findCurrentSection } from "../findCurrentSection";

describe("findCurrentSection", () => {
  test("picks the last heading above the reading line", () => {
    expect(findCurrentSection([-900, -40, 250, 700], 300, false)).toBe(2);
  });

  test("picks the first section before any heading reaches the line", () => {
    expect(findCurrentSection([400, 900], 300, false)).toBe(0);
  });

  test("picks the last section at the end of the page", () => {
    expect(findCurrentSection([-900, 100, 600], 300, true)).toBe(2);
  });
});
