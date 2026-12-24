import { describe, expect, test } from "bun:test";

import { dropSpurs } from "../dropSpurs";

/** Lit discs are `#`, one string per row. */
function parse(rows: string[]): boolean[] {
  return [...rows.join("")].map((disc) => disc === "#");
}

describe("dropSpurs", () => {
  test("removes a disc sticking out of the side of a stroke", () => {
    expect(dropSpurs({ columns: 4, rows: 3 }, parse([".##.", "###.", ".##."]))).toEqual(
      parse([".##.", ".##.", ".##."]),
    );
  });

  test("keeps the ends of a stroke that is one disc wide", () => {
    expect(dropSpurs({ columns: 4, rows: 3 }, parse(["....", "####", "...."]))).toEqual(
      parse(["....", "####", "...."]),
    );
  });

  test("keeps corners and a disc on its own", () => {
    expect(dropSpurs({ columns: 4, rows: 2 }, parse(["##..", "##.#"]))).toEqual(parse(["##..", "##.#"]));
  });
});
