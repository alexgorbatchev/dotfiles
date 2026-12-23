import { composeBoard } from "./composeBoard";
import type { DiscState, IGridSize } from "./types";

const FLIP_MS = 200;
const TOUCH_RADIUS = 2.6;
const DEFAULT_MIN_PITCH = 8;
const MAX_PITCH = 14;
const COLUMNS_AT_REST = 104;
const GHOST_SCALE = 0.42;
const FILL = 0.76;
/** Height of the percentage in discs, and the columns "100%" needs at that height. */
const PERCENT_ROWS = 9;
const PERCENT_COLUMNS = 36;
const CAP_HEIGHT = 0.7;
const FONT = "Overpass, sans-serif";

interface IDisc {
  shown: DiscState;
  next: DiscState;
  flipStart: number;
  /** While in the future, the disc is held turned over by the pointer. */
  touchedUntil: number;
}

interface IBoardColors {
  ground: string;
  dark: string;
  bright: string;
}

/** A wall of flip discs drawn on a canvas. It spells one word and turns over where it is touched. */
export class DiscBoard {
  readonly #canvas: HTMLCanvasElement;
  readonly #context: CanvasRenderingContext2D;
  readonly #colors: IBoardColors;
  readonly #isStill: boolean;
  /** Smallest distance between discs, so a long word can ask for a finer board on a phone. */
  readonly #minPitch: number;
  #grid: IGridSize = { columns: 0, rows: 0 };
  #pitch = MAX_PITCH;
  #discs: IDisc[] = [];
  #targets: DiscState[] = [];
  #word: string;
  #progress: number;
  #showsPercent: boolean;
  #frame = 0;

  constructor(canvas: HTMLCanvasElement, word: string, progress: number, showsPercent: boolean) {
    const context = canvas.getContext("2d");
    if (context === null) {
      throw new Error("Canvas 2D is unavailable");
    }
    const styles = getComputedStyle(canvas);
    this.#canvas = canvas;
    this.#context = context;
    this.#colors = {
      ground: styles.getPropertyValue("--ground"),
      dark: styles.getPropertyValue("--disc-dark"),
      bright: styles.getPropertyValue("--disc-bright"),
    };
    this.#isStill = matchMedia("(prefers-reduced-motion: reduce)").matches;
    this.#minPitch = Number(styles.getPropertyValue("--min-pitch")) || DEFAULT_MIN_PITCH;
    this.#word = word;
    this.#progress = progress;
    this.#showsPercent = showsPercent;

    new ResizeObserver(() => this.#resize()).observe(canvas);
    canvas.addEventListener("pointermove", (event) => this.#touch(event, TOUCH_RADIUS));
    canvas.addEventListener("pointerdown", (event) => this.#touch(event, TOUCH_RADIUS * 3));
    this.#resize();
  }

  show(word: string, progress: number): void {
    this.#word = word;
    this.#progress = progress;
    this.#retarget();
  }

  #resize(): void {
    const { clientWidth, clientHeight } = this.#canvas;
    if (clientWidth === 0 || clientHeight === 0) {
      return;
    }
    const ratio = Math.min(devicePixelRatio, 2);
    this.#pitch = Math.min(MAX_PITCH, Math.max(this.#minPitch, clientWidth / COLUMNS_AT_REST));
    this.#grid = { columns: Math.ceil(clientWidth / this.#pitch), rows: Math.floor(clientHeight / this.#pitch) };
    this.#canvas.width = clientWidth * ratio;
    this.#canvas.height = clientHeight * ratio;
    this.#context.setTransform(ratio, 0, 0, ratio, 0, 0);
    this.#targets = this.#compose();
    this.#discs = this.#targets.map((state) => ({ shown: state, next: state, flipStart: 0, touchedUntil: 0 }));
    this.#discs.forEach((disc, index) => this.#draw(index, disc.shown, 1));
  }

  /** Rasterises the word at one pixel per disc, so any word fits any board. */
  #compose(): DiscState[] {
    const { columns, rows } = this.#grid;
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
    const states = composeBoard(
      this.#grid,
      (column, row) => alphaAt(word, column, row) > 120,
      { start: gutter, end },
      this.#progress,
    );
    return states.map((state, index) =>
      alphaAt(figures, index % columns, Math.floor(index / columns)) > 120 ? 2 : state,
    );
  }

  #retarget(): void {
    this.#targets = this.#compose();
    this.#wake();
  }

  #touch(event: PointerEvent, radius: number): void {
    if (this.#isStill) {
      return;
    }
    const centerColumn = event.offsetX / this.#pitch;
    const centerRow = event.offsetY / this.#pitch;
    const now = performance.now();

    this.#discs.forEach((disc, index) => {
      const column = index % this.#grid.columns;
      const row = Math.floor(index / this.#grid.columns);
      if (Math.hypot(column + 0.5 - centerColumn, row + 0.5 - centerRow) < radius) {
        disc.touchedUntil = now + 350 + Math.random() * 650;
      }
    });
    this.#wake();
  }

  #wake(): void {
    if (this.#isStill) {
      this.#discs.forEach((disc, index) => {
        disc.shown = this.#targets[index] ?? 0;
        this.#draw(index, disc.shown, 1);
      });
      return;
    }
    if (this.#frame === 0) {
      this.#frame = requestAnimationFrame((now) => this.#tick(now));
    }
  }

  #tick(now: number): void {
    let isBusy = false;

    this.#discs.forEach((disc, index) => {
      const target = this.#targets[index] ?? 0;
      const isTouched = disc.touchedUntil > now;
      const wanted: DiscState = isTouched ? (target === 2 ? 0 : 2) : target;

      if (disc.flipStart === 0 && disc.shown !== wanted) {
        disc.next = wanted;
        disc.flipStart = now;
      }
      if (disc.flipStart !== 0) {
        const turn = Math.min(1, (now - disc.flipStart) / FLIP_MS);
        this.#draw(index, turn < 0.5 ? disc.shown : disc.next, Math.abs(1 - turn * 2));
        if (turn === 1) {
          disc.shown = disc.next;
          disc.flipStart = 0;
        }
      }
      isBusy ||= isTouched || disc.flipStart !== 0 || disc.shown !== wanted;
    });

    this.#frame = isBusy ? requestAnimationFrame((next) => this.#tick(next)) : 0;
  }

  #draw(index: number, state: DiscState, openness: number): void {
    const context = this.#context;
    const pitch = this.#pitch;
    const left = (index % this.#grid.columns) * pitch;
    const top = Math.floor(index / this.#grid.columns) * pitch;
    const radius = pitch * 0.42;

    context.fillStyle = this.#colors.ground;
    context.fillRect(left, top, pitch, pitch);
    this.#fillDisc(left, top, radius, openness, state === 2 ? this.#colors.bright : this.#colors.dark);
    if (state === 1) {
      this.#fillDisc(left, top, radius * GHOST_SCALE, openness, this.#colors.bright);
    }
  }

  #fillDisc(left: number, top: number, radius: number, openness: number, color: string): void {
    const center = this.#pitch / 2;
    this.#context.fillStyle = color;
    this.#context.beginPath();
    this.#context.ellipse(left + center, top + center, radius, radius * openness, 0, 0, Math.PI * 2);
    this.#context.fill();
  }
}
