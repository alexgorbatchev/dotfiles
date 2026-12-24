import { composeBoard } from "./composeBoard";
import { DiscField } from "./DiscField";
import { dropSpurs } from "./dropSpurs";
import type { DiscState, IGridSize } from "./types";

const DEFAULT_MIN_PITCH = 8;
const MAX_PITCH = 14;
const FILL = 0.76;
/** Height of the percentage in discs, and the columns "100%" needs at that height. */
const PERCENT_ROWS = 9;
const PERCENT_COLUMNS = 36;
const CAP_HEIGHT = 0.7;
const FONT = "Overpass, sans-serif";

/** A disc field that spells one word. */
export class DiscBoard {
  readonly #field: DiscField;
  #word: string;
  #progress: number;
  readonly #showsPercent: boolean;

  constructor(canvas: HTMLCanvasElement, word: string, progress: number, showsPercent: boolean) {
    this.#word = word;
    this.#progress = progress;
    this.#showsPercent = showsPercent;
    // A long word can ask for a finer board on a phone.
    const min = Number(getComputedStyle(canvas).getPropertyValue("--min-pitch")) || DEFAULT_MIN_PITCH;
    this.#field = new DiscField(canvas, { min, max: MAX_PITCH }, (grid) => this.#compose(grid));
  }

  show(word: string, progress: number): void {
    this.#word = word;
    this.#progress = progress;
    this.#field.refresh();
  }

  /** Rasterises the word at one pixel per disc, so any word fits any board. */
  #compose(grid: IGridSize): DiscState[] {
    const { columns, rows } = grid;
    const letters = new OffscreenCanvas(columns, rows).getContext("2d", { willReadFrequently: true });
    if (letters === null) {
      return Array.from({ length: columns * rows }, (): DiscState => 0);
    }

    const gutter = Math.max(2, Math.round(columns * 0.045));
    // Tens only: discs need longer to turn over than a single percent lasts.
    const percent = `${Math.floor(this.#progress * 10) * 10}%`;
    const hasRoom = this.#showsPercent && columns > 80;
    letters.textBaseline = "alphabetic";

    // The word is scaled by the ink it has, so "rg" fills the board as well as "fzf" does.
    letters.font = `900 100px ${FONT}`;
    const ink = letters.measureText(this.#word);
    const inkHeight = ink.actualBoundingBoxAscent + ink.actualBoundingBoxDescent;
    const room = columns - gutter * 2 - (hasRoom ? PERCENT_COLUMNS : 0);
    const scale = Math.min((rows * FILL) / inkHeight, room / ink.width);
    letters.font = `900 ${100 * scale}px ${FONT}`;
    const baseline = Math.round((rows - inkHeight * scale) / 2 + ink.actualBoundingBoxAscent * scale);
    const end = gutter + ink.width * scale;
    letters.fillText(this.#word, gutter, baseline);
    const word = letters.getImageData(0, 0, columns, rows).data;

    letters.clearRect(0, 0, columns, rows);
    if (hasRoom) {
      letters.font = `800 ${PERCENT_ROWS / CAP_HEIGHT}px ${FONT}`;
      letters.textAlign = "right";
      letters.fillText(percent, columns - gutter, Math.round((rows + PERCENT_ROWS) / 2));
    }
    const figures = letters.getImageData(0, 0, columns, rows).data;

    const alphaAt = (pixels: Uint8ClampedArray, column: number, row: number): number =>
      pixels[(row * columns + column) * 4 + 3] ?? 0;
    const isInked = Array.from(
      { length: columns * rows },
      (_, index) => alphaAt(word, index % columns, Math.floor(index / columns)) > 120,
    );
    const letterDiscs = dropSpurs(grid, isInked);
    const states = composeBoard(
      grid,
      (column, row) => letterDiscs[row * columns + column] === true,
      { start: gutter, end },
      this.#progress,
    );
    return states.map((state, index) =>
      alphaAt(figures, index % columns, Math.floor(index / columns)) > 120 ? 2 : state,
    );
  }
}
