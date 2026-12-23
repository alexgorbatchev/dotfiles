/** Formats a byte count the way the CLI's download bar does: decimal units, two places. */
export function formatBytes(bytes: number): string {
  return bytes < 1_000_000 ? `${(bytes / 1_000).toFixed(2)}kB` : `${(bytes / 1_000_000).toFixed(2)}MB`;
}
