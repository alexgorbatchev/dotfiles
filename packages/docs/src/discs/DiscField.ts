import type { ComposeDiscs, DiscState, IGridSize, IPitchLimits } from "./types";

const FLIP_MS = 200;
const TOUCH_RADIUS = 2.6;
const COLUMNS_AT_REST = 104;
const GHOST_SCALE = 0.42;

interface IDisc {
  shown: DiscState;
  next: DiscState;
  flipStart: number;
  /** While in the future, the disc is held turned over by the pointer. */
  touchedUntil: number;
}

interface IFieldColors {
  ground: string;
  dark: string;
  bright: string;
}

/** A wall of flip discs drawn on a canvas. Discs turn over to reach a new pattern, and where they are touched. */
export class DiscField {
  readonly #canvas: HTMLCanvasElement;
  readonly #context: CanvasRenderingContext2D;
  readonly #colors: IFieldColors;
  readonly #isStill: boolean;
  readonly #limits: IPitchLimits;
  readonly #compose: ComposeDiscs;
  #grid: IGridSize = { columns: 0, rows: 0 };
  #pitch: number;
  #discs: IDisc[] = [];
  #targets: DiscState[] = [];
  #frame = 0;

  constructor(canvas: HTMLCanvasElement, limits: IPitchLimits, compose: ComposeDiscs) {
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
    this.#limits = limits;
    this.#pitch = limits.max;
    this.#compose = compose;

    new ResizeObserver(() => this.#resize()).observe(canvas);
    canvas.addEventListener("pointermove", (event) => this.#touch(event, TOUCH_RADIUS));
    canvas.addEventListener("pointerdown", (event) => this.#touch(event, TOUCH_RADIUS * 3));
    this.#resize();
  }

  /** Composes the pattern again and turns over the discs that changed. */
  refresh(): void {
    if (this.#discs.length === 0) {
      return;
    }
    this.#targets = this.#compose(this.#grid);
    this.#wake();
  }

  #resize(): void {
    const { clientWidth, clientHeight } = this.#canvas;
    if (clientWidth === 0 || clientHeight === 0) {
      return;
    }
    const ratio = Math.min(devicePixelRatio, 2);
    this.#pitch = Math.min(this.#limits.max, Math.max(this.#limits.min, clientWidth / COLUMNS_AT_REST));
    this.#grid = { columns: Math.ceil(clientWidth / this.#pitch), rows: Math.floor(clientHeight / this.#pitch) };
    this.#canvas.width = clientWidth * ratio;
    this.#canvas.height = clientHeight * ratio;
    this.#context.setTransform(ratio, 0, 0, ratio, 0, 0);
    this.#targets = this.#compose(this.#grid);
    this.#discs = this.#targets.map((state) => ({ shown: state, next: state, flipStart: 0, touchedUntil: 0 }));
    this.#discs.forEach((disc, index) => this.#draw(index, disc.shown, 1));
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
