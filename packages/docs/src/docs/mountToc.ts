import { findCurrentSection, READING_LINE } from "./findCurrentSection";

/** Marks the section being read in the table of contents and keeps it in view. */
export function mountToc(root: HTMLElement): void {
  const links = [...root.querySelectorAll<HTMLAnchorElement>("a")];
  const headings = links.map((link) => document.getElementById(decodeURIComponent(link.hash.slice(1))));
  const scroller = root.closest<HTMLElement>(".docs-contents");
  let current: HTMLAnchorElement | undefined;
  let isQueued = false;

  const update = (): void => {
    isQueued = false;
    const page = document.documentElement;
    const isAtEnd = scrollY > 0 && scrollY + innerHeight >= page.scrollHeight - 2;
    const tops = headings.map((heading) => heading?.getBoundingClientRect().top ?? Number.POSITIVE_INFINITY);
    const link = links[findCurrentSection(tops, innerHeight * READING_LINE, isAtEnd)];
    if (link === undefined || link === current) {
      return;
    }
    current?.removeAttribute("aria-current");
    link.setAttribute("aria-current", "true");
    current = link;

    if (scroller !== null) {
      const bounds = scroller.getBoundingClientRect();
      const { top, bottom } = link.getBoundingClientRect();
      if (top < bounds.top || bottom > bounds.bottom) {
        scroller.scrollTop += top - bounds.top - bounds.height / 2;
      }
    }
  };
  const queue = (): void => {
    if (!isQueued) {
      isQueued = true;
      requestAnimationFrame(update);
    }
  };
  addEventListener("scroll", queue, { passive: true });
  addEventListener("resize", queue);
  update();
}
