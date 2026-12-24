import { DiscBoard } from "../discs/DiscBoard";
import { findElement } from "../lib/findElement";
import { formatBytes } from "./formatBytes";
import { planRun } from "./planRun";
import type { IReleaseAsset, MachineId } from "./types";
import { MACHINES } from "./constants";

const BYTES_PER_MS = 2_600;
const MAX_LINES = 40;

type DoneCallback = () => void;

function detectMachine(): MachineId {
  return /Linux/.test(navigator.userAgent) && !/Android/.test(navigator.userAgent) ? "linux-amd64" : "darwin-arm64";
}

function writeProgress(asset: IReleaseAsset, progress: number): string {
  const done = formatBytes(asset.bytes * progress);
  return `${asset.name}  ${(progress * 100).toFixed(1)}%  (${done}/${formatBytes(asset.bytes)})`;
}

/** Runs the hero: typed commands go to the planner, and the board and the log play the result. */
export function mountConsole(root: HTMLElement): void {
  const form = findElement(root, "form", HTMLFormElement);
  const input = findElement(root, "#command", HTMLInputElement);
  const log = findElement(root, "[data-log]", HTMLElement);
  const status = findElement(root, "[data-status]", HTMLElement);
  const machineSelect = findElement(root, "#machine", HTMLSelectElement);
  const picks = [...root.querySelectorAll<HTMLButtonElement>("[data-run]")];
  const board = new DiscBoard(findElement(root, "canvas", HTMLCanvasElement), "rg", 0, true);
  const isStill = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const installed = new Set<string>();
  let run = 0;

  machineSelect.value = detectMachine();

  function print(text: string, tone: string): HTMLElement {
    const line = document.createElement("p");
    line.className = tone;
    line.textContent = text;
    log.append(line);
    while (log.childElementCount > MAX_LINES) {
      log.firstElementChild?.remove();
    }
    log.scrollTop = log.scrollHeight;
    return line;
  }

  function readMachine(): MachineId {
    return MACHINES.find(({ id }) => id === machineSelect.value)?.id ?? "darwin-arm64";
  }

  function markInstalled(): void {
    for (const pick of picks) {
      pick.toggleAttribute("data-installed", installed.has(pick.dataset["run"] ?? ""));
    }
  }

  function download(asset: IReleaseAsset, command: string, onDone: DoneCallback): void {
    const current = run;
    const line = print(writeProgress(asset, 0), "progress");
    const duration = isStill ? 0 : Math.min(2_600, Math.max(900, asset.bytes / BYTES_PER_MS));
    const start = performance.now();

    function step(now: number): void {
      if (current !== run) {
        line.textContent = `${asset.name}  cancelled`;
        return;
      }
      const progress = duration === 0 ? 1 : Math.min(1, Math.max(0, (now - start) / duration));
      line.textContent = writeProgress(asset, progress);
      board.show(command, progress);
      if (progress < 1) {
        requestAnimationFrame(step);
      } else {
        onDone();
      }
    }
    requestAnimationFrame(step);
  }

  function execute(text: string): void {
    const plan = planRun(text, readMachine(), installed);
    if (plan.kind === "empty") {
      return;
    }
    run += 1;
    if (plan.kind === "clear") {
      log.replaceChildren();
      return;
    }

    print(text.trim(), "typed");
    if (plan.kind === "unknown") {
      print(plan.output, "error");
      status.textContent = `Nothing declares ${plan.command}. Add ${plan.command}.tool.ts and run dotfiles generate.`;
      return;
    }

    const { command } = plan.tool;
    if (plan.kind === "run") {
      board.show(command, 1);
      print(plan.output, "output");
      status.textContent = `${command} was already installed, so it ran straight away.`;
      return;
    }

    board.show(command, 0);
    status.textContent = `${command} is declared but not installed. Downloading it now.`;
    download(plan.asset, command, () => {
      installed.add(command);
      markInstalled();
      print(plan.output, "output");
      status.textContent = `${command} is installed. Run it again and there is nothing to download.`;
    });
  }

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    execute(input.value);
    input.select();
  });
  for (const pick of picks) {
    pick.addEventListener("click", () => {
      input.value = `${pick.dataset["run"] ?? ""} --version`;
      execute(input.value);
    });
  }
  machineSelect.addEventListener("change", () => {
    run += 1;
    installed.clear();
    markInstalled();
    log.replaceChildren();
    board.show("rg", 0);
    status.textContent = "A fresh machine: every command is declared, none is installed.";
  });

  execute(input.value);
}
