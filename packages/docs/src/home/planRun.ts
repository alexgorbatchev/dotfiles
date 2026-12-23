import { REPLAY_TOOLS } from "./constants";
import type { MachineId, RunPlan } from "./types";

/** Decides what a typed command does, given the commands that are already installed. */
export function planRun(input: string, machine: MachineId, installed: ReadonlySet<string>): RunPlan {
  const [command = "", ...args] = input.trim().split(/\s+/);

  if (command === "") {
    return { kind: "empty" };
  }
  if (command === "clear") {
    return { kind: "clear" };
  }

  const tool = REPLAY_TOOLS.find((candidate) => candidate.command === command);

  if (tool === undefined) {
    return { kind: "unknown", command, output: `zsh: command not found: ${command}` };
  }

  const isVersion = args.length === 0 || (args.length === 1 && args[0] === "--version");
  const output = isVersion
    ? tool.versionOutput
    : `${tool.command} is installed. This page only replays ${tool.command} --version.`;

  return installed.has(command)
    ? { kind: "run", tool, output }
    : { kind: "install", tool, asset: tool.assets[machine], output };
}
