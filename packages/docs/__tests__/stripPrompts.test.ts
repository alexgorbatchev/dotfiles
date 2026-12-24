import { expect, test } from "bun:test";

import { stripPrompts } from "../stripPrompts";

test("stripPrompts removes the prompt from each command and nothing else", () => {
  expect(stripPrompts("$ dotfiles generate\u007f$ rg $HOME\u007fsource ~/.zshrc")).toBe(
    "dotfiles generate\u007frg $HOME\u007fsource ~/.zshrc",
  );
});
