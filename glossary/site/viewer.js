// Shows a picture or clip at its full size, and steps through the entries listed on the page.
export function viewer({ list, onOpen }) {
  const dialog = document.getElementById("viewer");
  const heading = dialog.querySelector("h2");
  const figure = dialog.querySelector("figure");
  let current;

  function show(entry) {
    current = entry;
    const { code, name, clip } = entry;
    heading.querySelector("strong").textContent = code;
    heading.querySelector("span").textContent = name;
    const media = document.createElement(clip ? "video" : "img");
    if (clip) {
      Object.assign(media, { muted: true, loop: true, autoplay: true, controls: true, playsInline: true });
      media.poster = "media/" + code + ".webp";
      media.src = "media/" + code + ".webm";
    } else {
      media.src = "media/" + code + ".webp";
      media.alt = name;
    }
    figure.replaceChildren(media);
  }

  function step(by) {
    const entries = list();
    show(entries[(entries.indexOf(current) + by + entries.length) % entries.length]);
  }

  document.getElementById("previous").onclick = () => step(-1);
  document.getElementById("next").onclick = () => step(1);
  document.getElementById("close").onclick = () => dialog.close();
  figure.onclick = (event) => {
    if (event.target === figure) dialog.close();
  };
  dialog.onkeydown = (event) => {
    // The arrow keys also seek in a focused clip.
    if (event.target.closest("video")) return;
    if (event.key === "ArrowLeft") step(-1);
    else if (event.key === "ArrowRight") step(1);
  };
  dialog.onclose = () => {
    figure.replaceChildren();
    onOpen(false);
  };

  return {
    open(entry) {
      show(entry);
      dialog.showModal();
      onOpen(true);
    },
  };
}
