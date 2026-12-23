import { describe, expect, test } from "bun:test";

import { mergeText } from "../mergeText";

type MergeCase = [base: string, local: string, desired: string, merged: string, conflicts: number];

/** Outputs of `drift.Merge` in pkg/drift, chosen from random edits. */
const GO_RESULTS: MergeCase[] = [
  ["c\na\na\n", "a\n", "", "<<<<<<< local\na\n=======\n>>>>>>> dotfiles\n", 1],
  ["e\nc\nb\n", "e\nc\n", "c\n", "c\n", 0],
  ["c\nf\nb\n", "b\n", "c\nf\nf\nb\n", "<<<<<<< local\n=======\nc\nf\nf\n>>>>>>> dotfiles\nb\n", 1],
  ["f\nc\na\n", "f\nc\nb\na\n", "b\n", "<<<<<<< local\nf\nc\nb\na\n=======\nb\n>>>>>>> dotfiles\n", 1],
  ["a\na\nb\n", "a\na\nb\na\n", "b\n", "b\na\n", 0],
  ["e\ne\ne\n", "e\nd\ne\ne\n", "b\n", "<<<<<<< local\ne\nd\ne\ne\n=======\nb\n>>>>>>> dotfiles\n", 1],
  ["e\ne\ne\n", "f\ne\ne\n", "e\nc\n", "f\ne\n<<<<<<< local\ne\n=======\nc\n>>>>>>> dotfiles\n", 1],
  [
    "b\nd\ne\ne\n",
    "e\na\n",
    "d\ne\n",
    "<<<<<<< local\n=======\nd\n>>>>>>> dotfiles\ne\n<<<<<<< local\na\n=======\n>>>>>>> dotfiles\n",
    2,
  ],
  ["d\nd\nd\n", "d\nb\nd\n", "f\nd\nd\n", "f\nd\nb\nd\n", 0],
  ["d\nf\nc\n", "d\nc\n", "d\nf\nc\na\n", "d\nc\na\n", 0],
  [
    "c\nf\nf\n",
    "d\nf\nd\nf\na\n",
    "f\n",
    "<<<<<<< local\nd\n=======\n>>>>>>> dotfiles\nf\n<<<<<<< local\nd\nf\na\n=======\n>>>>>>> dotfiles\n",
    2,
  ],
  ["b\nb\nb\n", "b\na\n", "b\ne\nb\nb\n", "b\n<<<<<<< local\na\n=======\ne\nb\nb\n>>>>>>> dotfiles\n", 1],
  [
    "c\nd\nd\n",
    "e\nd\n",
    "d\na\nd\nb\n",
    "<<<<<<< local\ne\n=======\n>>>>>>> dotfiles\nd\n<<<<<<< local\n=======\na\nd\nb\n>>>>>>> dotfiles\n",
    2,
  ],
  [
    "d\nb\nd\nb\n",
    "b\nd\nc\n",
    "d\nd\nf\n",
    "<<<<<<< local\nb\n=======\nd\n>>>>>>> dotfiles\nd\n<<<<<<< local\nc\n=======\nf\n>>>>>>> dotfiles\n",
    2,
  ],
];

describe("mergeText", () => {
  test.each(GO_RESULTS)("merges %j with %j and %j as the CLI does", (base, local, desired, merged, conflicts) => {
    expect(mergeText(base, local, desired)).toEqual({ merged, conflicts });
  });

  test("takes a change both sides made once", () => {
    expect(mergeText("a\nb\n", "a\nc\n", "a\nc\n")).toEqual({ merged: "a\nc\n", conflicts: 0 });
  });
});
