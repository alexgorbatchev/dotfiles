import { findElement } from "../lib/findElement";
import { clampSidebarWidth, MAX_SIDEBAR_WIDTH, MIN_SIDEBAR_WIDTH, widthForKey } from "./resizeSidebar";

// `Header.astro` reads both before the first paint.
const WIDTH_KEY = "dotfiles-docs-sidebar-width";
const HIDDEN_KEY = "dotfiles-docs-sidebar-hidden";

/** Brings the page being read into view when the list is scrolled past it. */
function revealCurrentPage(pane: HTMLElement): void {
  const link = pane.querySelector("[aria-current='page']");
  if (link === null) {
    return;
  }
  const bounds = pane.getBoundingClientRect();
  const { top, bottom } = link.getBoundingClientRect();
  if (top < bounds.top || bottom > bounds.bottom) {
    pane.scrollTop += top - bounds.top - bounds.height / 2;
  }
}

/** Lets the reader resize the sidebar by its edge, and hide it with Escape or the button in the header. */
export function mountSidebar(): void {
  const root = document.documentElement;
  const pane = findElement(document, "#starlight__sidebar", HTMLElement);
  const edge = findElement(document, ".docs-sidebar-edge", HTMLElement);
  const toggle = findElement(document, ".docs-sidebar-toggle", HTMLButtonElement);
  const isDesktop = matchMedia("(min-width: 50em)");

  const describe = (): void => {
    edge.ariaValueMin = String(MIN_SIDEBAR_WIDTH);
    edge.ariaValueMax = String(MAX_SIDEBAR_WIDTH);
    edge.ariaValueNow = String(Math.round(pane.clientWidth));
    toggle.ariaExpanded = String(!root.hasAttribute("data-sidebar-hidden"));
  };
  const resize = (width: number): void => {
    const clamped = clampSidebarWidth(width, innerWidth);
    root.style.setProperty("--sl-sidebar-width", `${clamped}px`);
    localStorage.setItem(WIDTH_KEY, String(clamped));
    describe();
  };
  const setHidden = (isHidden: boolean): void => {
    if (isHidden && (pane.contains(document.activeElement) || document.activeElement === edge)) {
      toggle.focus();
    }
    root.toggleAttribute("data-sidebar-hidden", isHidden);
    localStorage.setItem(HIDDEN_KEY, String(isHidden));
    describe();
  };

  edge.addEventListener("pointerdown", (event) => {
    event.preventDefault();
    edge.setPointerCapture(event.pointerId);
    edge.toggleAttribute("data-dragging", true);
  });
  edge.addEventListener("pointermove", (event) => {
    if (edge.hasPointerCapture(event.pointerId)) {
      resize(event.clientX);
    }
  });
  edge.addEventListener("lostpointercapture", () => edge.toggleAttribute("data-dragging", false));
  edge.addEventListener("keydown", (event) => {
    const width = widthForKey(event.key, pane.getBoundingClientRect().width);
    if (width !== undefined) {
      event.preventDefault();
      resize(width);
    }
  });
  toggle.addEventListener("click", () => setHidden(!root.hasAttribute("data-sidebar-hidden")));

  // Captured, to see an open search or contents list before Escape closes it: that press belongs to it.
  let isEscapeTaken = false;
  document.addEventListener(
    "keydown",
    (event) => {
      isEscapeTaken =
        event.key === "Escape" && document.querySelector("dialog[open], mobile-starlight-toc details[open]") !== null;
    },
    { capture: true },
  );
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !event.defaultPrevented && !isEscapeTaken && isDesktop.matches) {
      setHidden(true);
    }
  });

  describe();
  revealCurrentPage(pane);
}
