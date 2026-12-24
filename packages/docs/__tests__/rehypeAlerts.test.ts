import { describe, expect, test } from "bun:test";

import { rehypeAlerts } from "../rehypeAlerts";
import type { IHastNode } from "../types";

function quote(text: string): IHastNode {
  return {
    type: "root",
    children: [
      {
        type: "element",
        tagName: "blockquote",
        properties: {},
        children: [
          { type: "text", value: "\n" },
          { type: "element", tagName: "p", properties: {}, children: [{ type: "text", value: text }] },
        ],
      },
    ],
  };
}

describe("rehypeAlerts", () => {
  test("turns a GitHub alert into an aside and drops its marker", () => {
    const tree = quote("[!IMPORTANT]\nConfigure bash too.");
    rehypeAlerts()(tree);

    expect(tree.children?.[0]).toEqual({
      type: "element",
      tagName: "aside",
      properties: { ariaLabel: "Important", className: ["starlight-aside", "starlight-aside--caution"] },
      children: [
        {
          type: "element",
          tagName: "p",
          properties: { className: ["starlight-aside__title"], ariaHidden: "true" },
          children: [{ type: "text", value: "Important" }],
        },
        {
          type: "element",
          tagName: "div",
          properties: { className: ["starlight-aside__content"] },
          children: [
            { type: "text", value: "\n" },
            {
              type: "element",
              tagName: "p",
              properties: {},
              children: [{ type: "text", value: "Configure bash too." }],
            },
          ],
        },
      ],
    });
  });

  test.each(["An ordinary quote.", "[!UNKNOWN]\nText", "See [!TIP] here"])("leaves %p alone", (text) => {
    const tree = quote(text);
    rehypeAlerts()(tree);

    expect(tree).toEqual(quote(text));
  });
});
