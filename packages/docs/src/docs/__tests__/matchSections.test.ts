import { describe, expect, test } from "bun:test";

import { matchSections } from "../matchSections";

const SECTIONS = [
  { text: "Command Details", parent: undefined },
  { text: "dotfiles tool", parent: 0 },
  { text: "dotfiles tool update [tool...]", parent: 1 },
  { text: "Global Flags", parent: undefined },
];

describe("matchSections", () => {
  test("shows everything for an empty filter", () => {
    expect(matchSections(SECTIONS, "  ")).toEqual({ shown: new Set([0, 1, 2, 3]), first: 0 });
  });

  test("keeps the sections a match is nested in, but opens the match", () => {
    expect(matchSections(SECTIONS, "update")).toEqual({ shown: new Set([2, 1, 0]), first: 2 });
  });

  test("needs every word, in any order and case", () => {
    expect(matchSections(SECTIONS, "UPDATE tool").first).toBe(2);
    expect(matchSections(SECTIONS, "update flags")).toEqual({ shown: new Set(), first: undefined });
  });
});
