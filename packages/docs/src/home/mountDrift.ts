import { DRIFT_BASE } from "./constants";
import { findElement } from "../lib/findElement";
import { settleDrift } from "./settleDrift";

type EditCallback = () => void;

/** Runs the drift demo: both files are editable, and `generate` settles them as the CLI would. */
export function mountDrift(root: HTMLElement): void {
  const repo = findElement(root, "#repo-file", HTMLTextAreaElement);
  const disk = findElement(root, "#disk-file", HTMLTextAreaElement);
  const state = findElement(root, "[data-state]", HTMLElement);
  const summary = findElement(root, "[data-summary]", HTMLElement);
  const generate = findElement(root, "[data-generate]", HTMLButtonElement);
  let base = DRIFT_BASE;

  function render(): void {
    const settlement = settleDrift({ base, current: disk.value, desired: repo.value });
    state.textContent = settlement.state;
    state.dataset["state"] = settlement.state;
    summary.textContent = settlement.summary;
    generate.disabled = settlement.result === disk.value;
  }

  function reset(): void {
    base = DRIFT_BASE;
    repo.value = DRIFT_BASE;
    disk.value = DRIFT_BASE;
    render();
  }

  const edits: Record<string, EditCallback> = {
    disk: () => {
      reset();
      disk.value = DRIFT_BASE.replace("name = Sam", "name = Sam Lee");
    },
    repo: () => {
      reset();
      repo.value = DRIFT_BASE.replace("editor = vim", "editor = hx");
    },
    both: () => {
      reset();
      disk.value = DRIFT_BASE.replace("name = Sam", "name = Sam Lee");
      repo.value = DRIFT_BASE.replace("editor = vim", "editor = hx");
    },
    clash: () => {
      reset();
      disk.value = DRIFT_BASE.replace("editor = vim", "editor = nano");
      repo.value = DRIFT_BASE.replace("editor = vim", "editor = hx");
    },
    reset,
  };

  for (const button of root.querySelectorAll<HTMLButtonElement>("[data-edit]")) {
    button.addEventListener("click", () => {
      edits[button.dataset["edit"] ?? "reset"]?.();
      render();
    });
  }
  generate.addEventListener("click", () => {
    const { result, conflicts } = settleDrift({ base, current: disk.value, desired: repo.value });
    disk.value = result;
    base = repo.value;
    render();
    summary.textContent =
      conflicts === 0
        ? "Done. The file on disk now holds the result."
        : "Done. Pick a side between the markers in the file on disk.";
  });
  repo.addEventListener("input", render);
  disk.addEventListener("input", render);
  edits["both"]?.();
  render();
}
