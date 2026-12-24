import { findElement } from "../lib/findElement";
import { matchSections } from "./matchSections";

/** Narrows a long table of contents while typing. Enter opens the first section that matches. */
export function mountTocFilter(root: HTMLElement): void {
  const input = findElement(root, "input", HTMLInputElement);
  const empty = findElement(root, "[data-empty]", HTMLElement);
  const items = [...root.querySelectorAll("li")];
  const sections = items.map((item) => {
    const parent = item.parentElement?.closest("li");
    return {
      text: item.querySelector("a")?.textContent.trim() ?? "",
      parent: parent === null || parent === undefined ? undefined : items.indexOf(parent),
    };
  });

  const apply = (): void => {
    const { shown } = matchSections(sections, input.value);
    items.forEach((item, index) => {
      item.hidden = !shown.has(index);
    });
    empty.hidden = shown.size > 0;
  };
  input.addEventListener("input", apply);
  input.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && input.value !== "") {
      event.preventDefault();
      input.value = "";
      apply();
    }
    if (event.key === "Enter") {
      const { first } = matchSections(sections, input.value);
      items[first ?? -1]?.querySelector("a")?.click();
    }
  });
}
