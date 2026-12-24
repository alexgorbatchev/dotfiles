type ElementClass<T extends Element> = new () => T;

/** Finds an element the page cannot work without, checked against the class it has to be. */
export function findElement<T extends Element>(root: ParentNode, selector: string, type: ElementClass<T>): T {
  const element = root.querySelector(selector);
  if (!(element instanceof type)) {
    throw new Error(`The page is missing ${selector}`);
  }
  return element;
}
