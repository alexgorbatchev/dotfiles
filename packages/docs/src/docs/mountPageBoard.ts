import { DiscBoard } from "../discs/DiscBoard";
import { SPELL_EVENT } from "./spellLinks";

const LAST_WORD_KEY = "dotfiles-docs-word";

/**
 * Spells the word of the page on its board. The board starts with the word of the page the reader
 * came from and turns over to the new one, so going from page to page reads as one wall of discs.
 */
export async function mountPageBoard(canvas: HTMLCanvasElement): Promise<void> {
  const word = canvas.dataset["word"] ?? "";
  const lastWord = sessionStorage.getItem(LAST_WORD_KEY) ?? word;
  sessionStorage.setItem(LAST_WORD_KEY, word);

  await document.fonts.load("900 40px Overpass");
  const board = new DiscBoard(canvas, lastWord, 1, false);
  board.show(word, 1);

  document.addEventListener(SPELL_EVENT, (event) => {
    if (event instanceof CustomEvent && typeof event.detail === "string") {
      board.show(event.detail, 1);
    }
  });
}
