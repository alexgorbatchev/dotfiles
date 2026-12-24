// A classic script in the head, so a saved choice applies before the first paint.
{
  const key = "glossary-theme";
  const root = document.documentElement;

  function apply(saved) {
    const theme = saved === "light" || saved === "dark" ? saved : "system";
    if (theme === "system") delete root.dataset.theme;
    else root.dataset.theme = theme;
    const select = document.getElementById("theme");
    if (!select) return;
    select.value = theme;
    paint();
  }

  // Give the browser's own bars the color of the page.
  function paint() {
    document.querySelector("meta[name=theme-color]").content = getComputedStyle(root).backgroundColor;
  }

  function read() {
    // Browsers that block site data throw here. The choice then lasts until the page closes.
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }

  let current = read();
  apply(current);
  document.addEventListener("DOMContentLoaded", () => {
    apply(current);
    if (location.protocol === "file:") document.getElementById("unserved").hidden = false;
    document.getElementById("theme").onchange = (event) => {
      current = event.target.value;
      apply(current);
      try {
        if (current === "system") localStorage.removeItem(key);
        else localStorage.setItem(key, current);
      } catch {
        /* see read() */
      }
    };
  });
  addEventListener("load", paint);
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", paint);
  addEventListener("storage", (event) => {
    if (event.key === key || event.key === null) apply((current = read()));
  });
}
