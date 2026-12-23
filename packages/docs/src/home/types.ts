export type MachineId = "darwin-arm64" | "linux-amd64" | "linux-arm64";

export interface IMachine {
  id: MachineId;
  label: string;
}

export interface IReleaseAsset {
  name: string;
  bytes: number;
}

/** A command the home page can replay, with what the real CLI printed for it. */
export interface IReplayTool {
  command: string;
  repo: string;
  versionOutput: string;
  assets: Record<MachineId, IReleaseAsset>;
}

export type RunPlan =
  | { kind: "empty" }
  | { kind: "clear" }
  | { kind: "unknown"; command: string; output: string }
  | { kind: "run"; tool: IReplayTool; output: string }
  | { kind: "install"; tool: IReplayTool; asset: IReleaseAsset; output: string };

export type ComposerPartId = "symlink" | "block" | "env" | "alias" | "secret" | "completions";

export interface IComposerPart {
  id: ComposerPartId;
  label: string;
  /** Whether the page starts with this part chosen. */
  on: boolean;
  /** Whether `artifact` is the generated text itself rather than a description of it. */
  isLiteral: boolean;
  where: string;
  artifact: string;
}

export type ComposerSourceId = "github-release" | "brew" | "dnf" | "pacman";

export interface IComposerSource {
  id: ComposerSourceId;
  label: string;
}

/** One line of the composed file, tagged with the part that put it there. */
export interface IComposedLine {
  text: string;
  part: ComposerPartId | "source" | "frame";
}

export type TokenKind = "plain" | "string" | "comment" | "keyword" | "call";

export interface ICodeToken {
  text: string;
  kind: TokenKind;
}

export interface IMergeResult {
  merged: string;
  conflicts: number;
}

export interface IFileVersions {
  /** What dotfiles last wrote. */
  base: string;
  /** What is on disk now. */
  current: string;
  /** What the repository would write now. */
  desired: string;
}

export type DriftState = "in-sync" | "upstream-update" | "local-drift" | "conflict";

export interface ISettlement {
  state: DriftState;
  /** What the file on disk holds after `dotfiles generate`. */
  result: string;
  conflicts: number;
  summary: string;
}

export interface IInstallMethod {
  id: string;
  scope: string;
  use: string;
  example: string;
}

/** 0 is a dark disc, 1 a half-turned one (declared), 2 a bright one (installed). */
export type DiscState = 0 | 1 | 2;

export interface IGridSize {
  columns: number;
  rows: number;
}
