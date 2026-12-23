import { describe, expect, test } from "bun:test";

import { tokenizeCode } from "../tokenizeCode";

describe("tokenizeCode", () => {
  test("separates calls, strings and the text between them", () => {
    expect(tokenizeCode('  .bin("gh")')).toEqual([
      { text: "  .", kind: "plain" },
      { text: "bin", kind: "call" },
      { text: "(", kind: "plain" },
      { text: '"gh"', kind: "string" },
      { text: ")", kind: "plain" },
    ]);
  });

  test("recognises keywords and comments", () => {
    expect(tokenizeCode("export default // all")).toEqual([
      { text: "export", kind: "keyword" },
      { text: " ", kind: "plain" },
      { text: "default", kind: "keyword" },
      { text: " ", kind: "plain" },
      { text: "// all", kind: "comment" },
    ]);
  });

  test("returns nothing for an empty line", () => {
    expect(tokenizeCode("")).toEqual([]);
  });
});
