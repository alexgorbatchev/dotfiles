import { findElement } from "../lib/findElement";

const RESET_MS = 1_800;

/** Copies the command beside a button, and says so on the button. */
export function mountCopy(button: HTMLButtonElement): void {
  const label = findElement(button, "span", HTMLSpanElement);
  const resting = label.textContent;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function report(text: string): void {
    label.textContent = text;
    clearTimeout(timer);
    timer = setTimeout(() => {
      label.textContent = resting;
    }, RESET_MS);
  }

  button.addEventListener("click", () => {
    navigator.clipboard.writeText(button.dataset["copy"] ?? "").then(
      () => report("Copied"),
      () => report("Copy failed"),
    );
  });
}
