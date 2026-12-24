import createOxfmtConfig from "@alexgorbatchev/typescript-ai-policy/oxfmt-config";

export default createOxfmtConfig(() => ({
  ignorePatterns: [
    "**/.dist/**",
    "**/.generated/**",
    "**/.tmp/**",
    "**/node_modules/**",
    "**/tmp/**",
    "test-project/**/*.{json,jsonc,md}",
    // Files of the glossary tool, listed in glossary/tool.json. An update stops at edited ones.
    "glossary/changes.mjs",
    "glossary/media.mjs",
    "glossary/record.mjs",
    "glossary/refresh.mjs",
    "glossary/site/glossary.css",
    "glossary/site/glossary.js",
    "glossary/site/index.html",
    "glossary/site/labels.js",
    "glossary/site/previews.js",
    "glossary/site/search.js",
    "glossary/site/theme.js",
    "glossary/site/viewer.js",
    "glossary/sources.mjs",
    "glossary/tool.json",
    "glossary/seen.json",
    "glossary/site/screens.js",
  ],
}));
