import { expect, test } from "bun:test";

import { formatBytes } from "../formatBytes";

test("formats sizes in the decimal units the CLI uses", () => {
  expect([0, 841_504, 3_720_532].map(formatBytes)).toEqual(["0.00kB", "841.50kB", "3.72MB"]);
});
