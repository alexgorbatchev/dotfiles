import { composeTool } from "./composeTool";
import { COMPOSER_PARTS, COMPOSER_SOURCES } from "./constants";
import { findElement } from "../lib/findElement";
import { tokenizeCode } from "./tokenizeCode";
import type { ComposerPartId, IComposedLine } from "./types";

function renderLine({ text, part }: IComposedLine): HTMLElement {
  const line = document.createElement("span");
  line.className = "line";
  line.dataset["part"] = part;
  for (const token of tokenizeCode(text)) {
    const run = document.createElement("span");
    run.className = token.kind;
    run.textContent = token.text;
    line.append(run);
  }
  return line;
}

/** Rewrites the tool file and the list of generated files as parts are switched on and off. */
export function mountComposer(root: HTMLElement): void {
  const code = findElement(root, "[data-code]", HTMLElement);
  const form = findElement(root, "form", HTMLFormElement);
  let known = new Set<string>(COMPOSER_PARTS.filter(({ on }) => on).map(({ id }) => id));

  function render(): void {
    const data = new FormData(form);
    const source = COMPOSER_SOURCES.find(({ id }) => id === data.get("source"))?.id ?? "github-release";
    const parts = new Set<ComposerPartId>(COMPOSER_PARTS.filter(({ id }) => data.has(id)).map(({ id }) => id));

    code.replaceChildren(
      ...composeTool(source, parts).map((line) => {
        const element = renderLine(line);
        element.toggleAttribute("data-new", line.part !== "frame" && line.part !== "source" && !known.has(line.part));
        return element;
      }),
    );
    for (const artifact of root.querySelectorAll<HTMLElement>("[data-artifact]")) {
      const id = artifact.dataset["artifact"] ?? "";
      artifact.hidden = id !== "shim" && !COMPOSER_PARTS.some((part) => part.id === id && parts.has(part.id));
    }
    known = parts;
  }

  /** Points out every line and file that belongs to the part under the pointer or focus. */
  function highlight(event: Event): void {
    const target = event.target instanceof Element ? event.target.closest("[data-part], [data-artifact]") : null;
    const id = target?.getAttribute("data-part") ?? target?.getAttribute("data-artifact");
    for (const element of root.querySelectorAll("[data-part], [data-artifact]")) {
      const own = element.getAttribute("data-part") ?? element.getAttribute("data-artifact");
      element.toggleAttribute("data-lit", id !== null && id !== undefined && id !== "frame" && own === id);
    }
  }

  form.addEventListener("change", render);
  root.addEventListener("pointerover", highlight);
  root.addEventListener("focusin", highlight);
  root.addEventListener("pointerleave", highlight);
  render();
}
