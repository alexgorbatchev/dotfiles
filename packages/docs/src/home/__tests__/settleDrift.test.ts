import { describe, expect, test } from "bun:test";

import { settleDrift } from "../settleDrift";

const BASE = "name\neditor\n";
const DISK = "name edited\neditor\n";
const REPO = "name\neditor updated\n";

describe("settleDrift", () => {
  test("leaves matching files alone", () => {
    expect(settleDrift({ base: BASE, current: REPO, desired: REPO })).toMatchObject({ state: "in-sync", result: REPO });
  });

  test("writes a repository change over an untouched file", () => {
    expect(settleDrift({ base: BASE, current: BASE, desired: REPO })).toMatchObject({
      state: "upstream-update",
      result: REPO,
    });
  });

  test("keeps a file only the user changed", () => {
    expect(settleDrift({ base: BASE, current: DISK, desired: BASE })).toMatchObject({
      state: "local-drift",
      result: DISK,
    });
  });

  test("marks changes to neighbouring lines", () => {
    expect(settleDrift({ base: BASE, current: DISK, desired: REPO })).toMatchObject({
      state: "conflict",
      conflicts: 1,
      summary: "Both files changed the same lines. Both versions are kept, marked for you to choose.",
    });
  });

  test("combines changes to separate lines", () => {
    expect(settleDrift({ base: "a\nb\nc\n", current: "x\nb\nc\n", desired: "a\nb\ny\n" })).toEqual({
      state: "conflict",
      result: "x\nb\ny\n",
      conflicts: 0,
      summary: "That only means both files changed. These edits merge cleanly, so both are kept.",
    });
  });
});
