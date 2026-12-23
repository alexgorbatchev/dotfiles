import { describe, expect, test } from "bun:test";

import { planRun } from "../planRun";

const NOTHING = new Set<string>();

describe("planRun", () => {
  test("ignores a blank command", () => {
    expect(planRun("   ", "darwin-arm64", NOTHING)).toEqual({ kind: "empty" });
  });

  test("clears the log", () => {
    expect(planRun("clear", "darwin-arm64", NOTHING)).toEqual({ kind: "clear" });
  });

  test("reports a command no tool declares", () => {
    expect(planRun("vim notes.md", "darwin-arm64", NOTHING)).toEqual({
      kind: "unknown",
      command: "vim",
      output: "zsh: command not found: vim",
    });
  });

  test("installs a declared command from the asset for the machine", () => {
    expect(planRun("fd --version", "linux-arm64", NOTHING)).toMatchObject({
      kind: "install",
      asset: { name: "fd-v10.5.2-aarch64-unknown-linux-gnu.tar.gz", bytes: 1_599_113 },
      output: "fd 10.5.2",
    });
  });

  test("runs an installed command without an asset", () => {
    const plan = planRun("jq", "darwin-arm64", new Set(["jq"]));

    expect(plan).toMatchObject({ kind: "run", output: "jq-1.8.2" });
    expect(plan).not.toHaveProperty("asset");
  });

  test("says that other arguments are not replayed", () => {
    expect(planRun("rg TODO src", "darwin-arm64", new Set(["rg"]))).toMatchObject({
      kind: "run",
      output: "rg is installed. This page only replays rg --version.",
    });
  });
});
