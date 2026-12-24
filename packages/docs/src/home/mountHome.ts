import { DiscBoard } from "../discs/DiscBoard";
import { findElement } from "../lib/findElement";
import { mountComposer } from "./mountComposer";
import { mountConsole } from "./mountConsole";
import { mountCopy } from "./mountCopy";
import { mountDrift } from "./mountDrift";
import { mountMethods } from "./mountMethods";

/** Starts every interactive section. The boards draw in the display face, so it loads first. */
export async function mountHome(): Promise<void> {
  mountComposer(findElement(document, "#file", HTMLElement));
  mountMethods(findElement(document, "#methods", HTMLElement));
  mountDrift(findElement(document, "#drift", HTMLElement));
  document.querySelectorAll<HTMLButtonElement>("[data-copy]").forEach(mountCopy);

  await document.fonts.load("900 40px Overpass");
  mountConsole(findElement(document, "#console", HTMLElement));
  const closing = findElement(document, "#closing-board", HTMLCanvasElement);
  new DiscBoard(closing, "~/.dotfiles", 1, false);
}
