import { describe, expect, test } from "bun:test";

import { clampSidebarWidth, widthForKey } from "../resizeSidebar";

describe("clampSidebarWidth", () => {
  test.each([
    [300.4, 1440, 300],
    [20, 1440, 200],
    [900, 1440, 440],
    [900, 900, 360],
    [300, 400, 200],
  ])("fits %p into a %p window as %p", (width, windowWidth, expected) => {
    expect(clampSidebarWidth(width, windowWidth)).toBe(expected);
  });
});

describe("widthForKey", () => {
  test("steps with the arrows, jumps with Home and End, and ignores other keys", () => {
    expect(["ArrowLeft", "ArrowRight", "Home", "End", "a"].map((key) => widthForKey(key, 300))).toEqual([
      284,
      316,
      200,
      440,
      undefined,
    ]);
  });
});
