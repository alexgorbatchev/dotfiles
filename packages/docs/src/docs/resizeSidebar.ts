export const MIN_SIDEBAR_WIDTH = 200;
export const MAX_SIDEBAR_WIDTH = 440;
/** Keeps the text readable beside the widest sidebar on a small window. */
const MAX_WINDOW_SHARE = 0.4;
const KEY_STEP = 16;

/** Keeps a width inside what both the sidebar and the page beside it can use. */
export function clampSidebarWidth(width: number, windowWidth: number): number {
  const max = Math.max(MIN_SIDEBAR_WIDTH, Math.min(MAX_SIDEBAR_WIDTH, windowWidth * MAX_WINDOW_SHARE));
  return Math.round(Math.min(max, Math.max(MIN_SIDEBAR_WIDTH, width)));
}

/** Returns the width a key asks for, or nothing for a key that does not resize. */
export function widthForKey(key: string, width: number): number | undefined {
  switch (key) {
    case "ArrowLeft":
      return width - KEY_STEP;
    case "ArrowRight":
      return width + KEY_STEP;
    case "Home":
      return MIN_SIDEBAR_WIDTH;
    case "End":
      return MAX_SIDEBAR_WIDTH;
    default:
      return undefined;
  }
}
