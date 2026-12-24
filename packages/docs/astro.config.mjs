// @ts-check
import { fileURLToPath } from "node:url";
import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import { unified } from "@astrojs/markdown-remark";
import { DOCS_SECTIONS } from "./docsNav";
import { expressiveCodeOptions } from "./expressiveCode";
import { readPageTitle } from "./readPageTitle";
import { rehypeAlerts } from "./rehypeAlerts";
import { rehypeMarkdownLinks } from "./rehypeMarkdownLinks";

const base = "/dotfiles/";
const contentDir = fileURLToPath(new URL("./src/content/docs/", import.meta.url));

/** @param {string} slug */
const titleOf = (slug) => readPageTitle(contentDir, slug);

// https://astro.build/config
export default defineConfig({
  site: "https://alexgorbatchev.github.io",
  base,
  markdown: {
    // The source markdown links pages as `foo/bar.md`, which is right for `dotfiles skill` and the
    // embedded copy; only the website needs the Starlight route, so it is rewritten here at build time.
    processor: unified({
      rehypePlugins: [rehypeAlerts, [rehypeMarkdownLinks, { base, contentDir, titleOf }]],
    }),
  },
  integrations: [
    starlight({
      title: "@dotfiles",
      // `src/pages/404.astro` replaces it, so that a wrong address still shows the sidebar.
      disable404Route: true,
      social: [{ icon: "github", label: "GitHub", href: "https://github.com/alexgorbatchev/dotfiles" }],
      customCss: ["./src/styles/fonts.css", "./src/styles/docs.css"],
      components: {
        Header: "./src/starlight/Header.astro",
        PageTitle: "./src/starlight/PageTitle.astro",
        TableOfContents: "./src/starlight/TableOfContents.astro",
        TwoColumnContent: "./src/starlight/TwoColumnContent.astro",
      },
      expressiveCode: expressiveCodeOptions(base),
      sidebar: [
        { label: "Documentation", link: "/docs/" },
        ...DOCS_SECTIONS.map(({ label, pages }) => ({ label, items: pages.map(({ slug }) => ({ slug })) })),
      ],
    }),
  ],
});
