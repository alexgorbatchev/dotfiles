import { composeProgress } from "../discs/composeProgress";
import { DiscField } from "../discs/DiscField";
import { READING_LINE } from "./findCurrentSection";

const PITCH = 8;

/** How far a point of the document is along the distance the page can scroll. */
function toProgress(top: number, distance: number): number {
  return Math.min(1, Math.max(0, top / distance));
}

/** Turns the strip under the header into a map of the page: it fills on scroll, and a click goes there. */
export function mountProgress(canvas: HTMLCanvasElement): void {
  const headings = [...document.querySelectorAll<HTMLElement>(".sl-markdown-content h2[id]")];
  const field = new DiscField(canvas, { min: PITCH, max: PITCH }, (grid) => {
    const distance = document.documentElement.scrollHeight - innerHeight;
    // A page that fits the window has no progress to show.
    if (distance <= 0) {
      return composeProgress(grid, 0, []);
    }
    // The strip reaches a mark when the contents list moves to that section.
    const line = innerHeight * READING_LINE;
    return composeProgress(
      grid,
      toProgress(scrollY, distance),
      headings.map((heading) => toProgress(heading.getBoundingClientRect().top + scrollY - line, distance)),
    );
  });
  let isQueued = false;

  const refresh = (): void => {
    if (isQueued) {
      return;
    }
    isQueued = true;
    requestAnimationFrame(() => {
      isQueued = false;
      field.refresh();
    });
  };
  addEventListener("scroll", refresh, { passive: true });
  // Images, fonts and opened details change where the sections are.
  new ResizeObserver(refresh).observe(document.body);

  canvas.addEventListener("click", (event) => {
    const distance = document.documentElement.scrollHeight - innerHeight;
    scrollTo({ top: (event.offsetX / canvas.clientWidth) * distance });
  });
}
