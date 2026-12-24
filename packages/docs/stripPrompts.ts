/** Separates the lines of a code block in the attribute its copy button reads. */
const COPY_LINE_BREAK = "\u007f";

/** Removes the `$ ` in front of each command, so the copied text runs when it is pasted. */
export function stripPrompts(code: string): string {
  return code
    .split(COPY_LINE_BREAK)
    .map((line) => line.replace(/^\$ /, ""))
    .join(COPY_LINE_BREAK);
}
