/** Asks the board of the page to spell the word in `detail`. */
export const SPELL_EVENT = "docs:spell";

/** Spells the page whose link is pointed at or focused, in the sidebar as well as on the page. */
export function spellLinks(words: ReadonlyMap<string, string>): void {
  let shown = "";

  const showFor = (event: Event): void => {
    const link = event.target instanceof Element ? event.target.closest("a") : null;
    const word = words.get(link?.pathname ?? "");
    // The last word stays up between links: going back to rest each time only makes noise.
    if (word !== undefined && word !== shown) {
      shown = word;
      document.dispatchEvent(new CustomEvent(SPELL_EVENT, { detail: word }));
    }
  };
  document.addEventListener("pointerover", showFor);
  document.addEventListener("focusin", showFor);
}
