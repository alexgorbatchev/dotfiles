/** 0 is a dark disc, 1 a half-turned one (declared), 2 a bright one (installed). */
export type DiscState = 0 | 1 | 2;

export interface IGridSize {
  columns: number;
  rows: number;
}

/** Sets every disc of a grid, row by row from the top left. */
export type ComposeDiscs = (grid: IGridSize) => DiscState[];

/** Distance between disc centers. It follows the width of the canvas between the two limits. */
export interface IPitchLimits {
  min: number;
  max: number;
}
