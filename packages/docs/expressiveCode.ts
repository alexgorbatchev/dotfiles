import {
  type AnnotationRenderOptions,
  definePlugin,
  type ExpressiveCodePlugin,
  ExpressiveCodeAnnotation,
  type StarlightExpressiveCodeOptions,
} from "@astrojs/starlight/expressive-code";

import { findApiLinks } from "./findApiLinks";
import { stripPrompts } from "./stripPrompts";
import type { IApiLink, IHastNode } from "./types";

const TYPESCRIPT = new Set(["ts", "typescript", "js", "javascript"]);

class ApiLinkAnnotation extends ExpressiveCodeAnnotation {
  readonly #href: string;

  constructor({ start, end }: IApiLink, href: string) {
    super({ inlineRange: { columnStart: start, columnEnd: end }, renderPhase: "latest" });
    this.#href = href;
  }

  override render({ nodesToTransform }: AnnotationRenderOptions): AnnotationRenderOptions["nodesToTransform"] {
    return nodesToTransform.map((node) => ({
      type: "element",
      tagName: "a",
      properties: { className: ["api-link"], href: this.#href },
      children: node.type === "root" ? [] : [node],
    }));
  }
}

/** Links every documented call in a TypeScript example to the page that documents it. */
function linkApiCalls(base: string): ExpressiveCodePlugin {
  return definePlugin({
    name: "link-api-calls",
    hooks: {
      annotateCode: ({ codeBlock }) => {
        if (!TYPESCRIPT.has(codeBlock.language)) {
          return;
        }
        const page = codeBlock.parentDocument?.sourceFilePath?.replaceAll("\\", "/").replace(/\.md$/, "/");
        for (const line of codeBlock.getLines()) {
          for (const link of findApiLinks(line.text)) {
            // A link to the top of the page being read goes nowhere useful.
            if (page?.endsWith(`/${link.target}`) !== true) {
              line.addAnnotation(new ApiLinkAnnotation(link, `${base}${link.target}`));
            }
          }
        }
      },
    },
  });
}

/** Leaves the `$ ` prompts of a shell example out of what its button copies. */
function copyWithoutPrompts(): ExpressiveCodePlugin {
  const visit = (node: IHastNode): void => {
    const code = node.properties?.["dataCode"];
    if (node.properties !== undefined && typeof code === "string") {
      node.properties["dataCode"] = stripPrompts(code);
    }
    node.children?.forEach(visit);
  };
  return definePlugin({
    name: "copy-without-prompts",
    hooks: {
      postprocessRenderedBlock: ({ codeBlock, renderData }) => {
        if (codeBlock.language === "bash" || codeBlock.language === "zsh") {
          visit(renderData.blockAst);
        }
      },
    },
  });
}

/** The code style of the home page, the same in both color themes. */
export function expressiveCodeOptions(base: string): StarlightExpressiveCodeOptions {
  return {
    themes: [
      {
        name: "dotfiles",
        type: "dark",
        colors: { "editor.background": "#1f0c07", "editor.foreground": "#fff6ec" },
        settings: [
          { settings: { foreground: "#fff6ec" } },
          { scope: ["comment", "punctuation.definition.comment"], settings: { foreground: "#c39a8b" } },
          { scope: ["string", "punctuation.definition.string"], settings: { foreground: "#ffa48c" } },
          { scope: ["keyword", "storage"], settings: { foreground: "#d9b8ab" } },
          { scope: ["keyword.operator", "constant.numeric", "constant.language"], settings: { foreground: "#fff6ec" } },
          { scope: ["entity.name.function", "support.function"], settings: { foreground: "#c3e4f0" } },
        ],
      },
    ],
    plugins: [linkApiCalls(base), copyWithoutPrompts()],
    useStarlightDarkModeSwitch: false,
    useStarlightUiThemeColors: false,
    styleOverrides: {
      borderRadius: "14px",
      borderWidth: "0px",
      codeFontFamily: '"Overpass Mono", ui-monospace, monospace',
      codeFontSize: "14px",
      codeLineHeight: "1.7",
      codePaddingBlock: "20px",
      codePaddingInline: "22px",
      uiFontFamily: '"Overpass Mono", ui-monospace, monospace',
      frames: { shadowColor: "transparent" },
    },
  };
}
