// Words people use for the same thing. A search for one also finds the others.
const alike = [
  ["graph", "chart", "plot"],
  ["popup", "dialog", "modal", "popover"],
  ["dropdown", "menu", "select"],
  ["toggle", "switch", "checkbox"],
  ["tab", "segment"],
  ["toast", "notification", "snackbar", "banner"],
  ["sidebar", "drawer", "side panel"],
  ["header", "title bar", "top bar"],
  ["spinner", "loading", "progress"],
  ["badge", "pill", "tag", "chip"],
  ["picture", "image", "photo", "thumbnail"],
  ["delete", "remove"],
  ["color", "colour"],
];

const normalize = (text) => text.toLowerCase().replaceAll(/[#-]/g, " ").trim();
const singular = (word) => (word.length > 3 && /[^s]s$/.test(word) ? word.slice(0, -1) : word);

/**
 * Entries of `group` that match every word of `query`. When none does, the ones that match the most
 * words, with `closest` set.
 */
export function search(entries, groups, query, group = "") {
  const inGroup = entries.filter(({ code }) => code.startsWith(group));
  const words = normalize(query).split(/\s+/).filter(Boolean).map(singular);
  if (!words.length) return { found: inGroup, closest: false };
  const scored = inGroup.map((entry) => {
    const { code, name, description, adjustments, keywords = "" } = entry;
    const text = normalize([code, groups[code[0]], name, description, ...adjustments.flat(), keywords].join(" "));
    const matched = words.filter((word) =>
      (alike.find((set) => set.includes(word)) ?? [word]).some((other) => text.includes(other)),
    );
    return { entry, count: matched.length };
  });
  const most = Math.max(0, ...scored.map(({ count }) => count));
  const found = most ? scored.filter(({ count }) => count === most).map(({ entry }) => entry) : [];
  return { found, closest: most > 0 && most < words.length };
}
