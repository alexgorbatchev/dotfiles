import type { ICodeToken, TokenKind } from "./types";

const TOKEN_PATTERN =
  /(?<comment>\/\/.*)|(?<string>"[^"]*"|`)|(?<keyword>\b(?:import|from|export|default)\b)|(?<call>\b[A-Za-z]+(?=\())/g;

const TOKEN_KINDS: TokenKind[] = ["comment", "string", "keyword", "call"];

/** Splits one line of a tool definition into coloured runs. Joined back together they are the line. */
export function tokenizeCode(line: string): ICodeToken[] {
  const tokens: ICodeToken[] = [];
  let end = 0;

  for (const match of line.matchAll(TOKEN_PATTERN)) {
    if (match.index > end) {
      tokens.push({ text: line.slice(end, match.index), kind: "plain" });
    }
    const kind = TOKEN_KINDS.find((candidate) => match.groups?.[candidate] !== undefined) ?? "plain";
    tokens.push({ text: match[0], kind });
    end = match.index + match[0].length;
  }

  if (end < line.length) {
    tokens.push({ text: line.slice(end), kind: "plain" });
  }

  return tokens;
}
