export interface ISection {
  text: string;
  /** Index of the section this one is nested in. */
  parent: number | undefined;
}

export interface ISectionMatch {
  /** Matching sections and the sections they are nested in. */
  shown: Set<number>;
  /** The first section that matches by itself. */
  first: number | undefined;
}

/**
 * Finds the sections to show for a filter: those whose text holds every word of the query, and the
 * sections they are nested in, so a match keeps its place in the outline.
 */
export function matchSections(sections: readonly ISection[], query: string): ISectionMatch {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = new Set<number>();
  let first: number | undefined;

  sections.forEach(({ text }, index) => {
    const haystack = text.toLowerCase();
    if (!words.every((word) => haystack.includes(word))) {
      return;
    }
    first ??= index;
    let current: number | undefined = index;
    while (current !== undefined && !shown.has(current)) {
      shown.add(current);
      current = sections[current]?.parent;
    }
  });

  return { shown, first };
}
