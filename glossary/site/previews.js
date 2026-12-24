// Play only the clips on screen, and remember which ones were paused by hand.
export function previews(onChange) {
  const items = new Map();
  let hidden = false;

  function update(item) {
    const { video, toggle, name } = item;
    const play = item.enabled && item.visible && !hidden;
    toggle.classList.toggle("playing", play);
    toggle.setAttribute("aria-label", (play ? "Pause " : "Play ") + name);
    toggle.querySelector("use").setAttribute("href", play ? "#pause" : "#play");
    if (play) {
      if (video.error) video.load();
      if (!video.src) video.src = item.source;
      video.play().catch((error) => {
        // Pausing or scrolling away interrupts play(). Anything else is a refusal or a broken file.
        if (error.name === "AbortError") return;
        item.enabled = false;
        update(item);
        changed();
      });
      return;
    }
    video.pause();
    if (!item.visible && video.src) {
      // Browsers limit how many clips can be decoded at once.
      video.removeAttribute("src");
      video.load();
    }
  }

  function changed() {
    onChange([...items.values()].some((item) => item.enabled));
  }

  return {
    add(card, source, name, enabled) {
      const toggle = card.querySelector(".toggle");
      const item = { name, source, toggle, video: card.querySelector("video"), enabled, visible: false };
      items.set(card, item);
      toggle.onclick = () => {
        item.enabled = !item.enabled;
        update(item);
        changed();
      };
      update(item);
    },
    visible(card, visible) {
      const item = items.get(card);
      item.visible = visible;
      update(item);
    },
    hide(value) {
      hidden = value;
      for (const item of items.values()) if (item.visible) update(item);
    },
    all(enabled) {
      for (const item of items.values()) {
        item.enabled = enabled;
        update(item);
      }
      changed();
    },
  };
}
