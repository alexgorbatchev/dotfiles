import type { IHastNode, TreeTransformer } from "./types";

interface IAlertStyle {
  title: string;
  /** Starlight aside variant that carries the color. */
  variant: "note" | "tip" | "caution" | "danger";
}

const ALERTS: Record<string, IAlertStyle> = {
  NOTE: { title: "Note", variant: "note" },
  TIP: { title: "Tip", variant: "tip" },
  IMPORTANT: { title: "Important", variant: "caution" },
  WARNING: { title: "Warning", variant: "danger" },
  CAUTION: { title: "Caution", variant: "danger" },
};
const MARKER_PATTERN = /^\s*\[!([A-Z]+)\][ \t]*\n?/;

function toAside(blockquote: IHastNode): void {
  const paragraph = blockquote.children?.find((child) => child.type === "element");
  const text = paragraph?.children?.[0];
  const marker = MARKER_PATTERN.exec(text?.value ?? "");
  const style = ALERTS[marker?.[1] ?? ""];
  if (paragraph?.tagName !== "p" || text === undefined || marker === null || style === undefined) {
    return;
  }

  text.value = text.value?.slice(marker[0].length);
  blockquote.tagName = "aside";
  blockquote.properties = {
    ariaLabel: style.title,
    className: ["starlight-aside", `starlight-aside--${style.variant}`],
  };
  blockquote.children = [
    {
      type: "element",
      tagName: "p",
      properties: { className: ["starlight-aside__title"], ariaHidden: "true" },
      children: [{ type: "text", value: style.title }],
    },
    {
      type: "element",
      tagName: "div",
      properties: { className: ["starlight-aside__content"] },
      children: blockquote.children ?? [],
    },
  ];
}

/**
 * Rehype plugin that turns GitHub alerts (`> [!TIP]`) into Starlight asides. The same markdown is
 * read on GitHub, which knows no other callout syntax.
 */
export function rehypeAlerts(): TreeTransformer {
  const visit = (node: IHastNode): void => {
    if (node.tagName === "blockquote") {
      toAside(node);
    }
    node.children?.forEach(visit);
  };
  return visit;
}
