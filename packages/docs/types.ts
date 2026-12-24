/**
 * Structural view of a hast node as produced by Astro's unified pipeline. `hast` is a transitive
 * dependency of Astro and is not resolvable from this package, so the plugin declares only the
 * shape it reads: every hast node type (root, element, text, comment, doctype) is assignable here.
 */
export interface IHastNode {
  type: string;
  tagName?: string;
  /** Content of a text node. */
  value?: string;
  properties?: Record<string, unknown>;
  children?: IHastNode[];
}

/** The subset of the unified `VFile` a transformer receives that the plugin depends on. */
export interface IMarkdownFile {
  path?: string;
}

export interface IRehypeMarkdownLinksOptions {
  /** Astro `base`, for example `/dotfiles/`. */
  base: string;
  /** Absolute path of the Starlight docs collection directory (`src/content/docs`). */
  contentDir: string;
  /** Finds the title of a page from its path under the base, without slashes around it. */
  titleOf: (slug: string) => string | undefined;
}

/** A rehype transformer that needs only the tree. */
export type TreeTransformer = (tree: IHastNode) => void;

export type MarkdownLinkTransformer = (tree: IHastNode, file: IMarkdownFile) => void;

/** Receives every anchor element in a tree. */
export type AnchorVisitor = (anchor: IHastNode) => void;

/** A call in a code example, as columns of its line, and the page that documents it. */
export interface IApiLink {
  start: number;
  end: number;
  /** Path under the site base, with an anchor where the page covers more than this call. */
  target: string;
}
