/** Shows the example of whichever installation method is chosen. */
export function mountMethods(root: HTMLElement): void {
  const panels = [...root.querySelectorAll<HTMLElement>("[data-method]")];

  root.addEventListener("change", (event) => {
    if (!(event.target instanceof HTMLInputElement)) {
      return;
    }
    for (const panel of panels) {
      panel.hidden = panel.dataset["method"] !== event.target.value;
    }
  });
}
