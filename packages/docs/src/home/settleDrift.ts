import { mergeText } from "./mergeText";
import type { DriftState, IFileVersions, ISettlement } from "./types";

/** Reports which of the three versions moved, as `dotfiles state diff` does. */
function evaluateDrift({ base, current, desired }: IFileVersions): DriftState {
  if (current === desired) {
    return "in-sync";
  }
  if (current === base) {
    return "upstream-update";
  }
  return desired === base ? "local-drift" : "conflict";
}

/** Works out what `dotfiles generate` does to a template under the default `merge` policy. */
export function settleDrift(versions: IFileVersions): ISettlement {
  const state = evaluateDrift(versions);

  if (state === "in-sync") {
    return { state, result: versions.current, conflicts: 0, summary: "Nothing to do." };
  }
  if (state === "upstream-update") {
    return {
      state,
      result: versions.desired,
      conflicts: 0,
      summary: "Only the repository changed, so the new version is written.",
    };
  }
  if (state === "local-drift") {
    return {
      state,
      result: versions.current,
      conflicts: 0,
      summary: "Only the file on disk changed, so your version is kept.",
    };
  }

  const { merged, conflicts } = mergeText(versions.base, versions.current, versions.desired);
  const summary =
    conflicts === 0
      ? "That only means both files changed. These edits merge cleanly, so both are kept."
      : "Both files changed the same lines. Both versions are kept, marked for you to choose.";
  return { state, result: merged, conflicts, summary };
}
