// Puts the label of each outlined part where it hides least: on the calmest spot along its outline.
const overlap = (a, b) =>
  Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x)) *
  Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));

/** How much there is to see in a rectangle of the picture: its share of pixels that differ from a neighbor. */
function detail(image, width, height) {
  const canvas = Object.assign(document.createElement("canvas"), { width, height });
  const context = canvas.getContext("2d", { willReadFrequently: true });
  context.drawImage(image, 0, 0, width, height);
  const { data } = context.getImageData(0, 0, width, height);
  const differs = (a, b) =>
    Math.abs(data[a] - data[b]) + Math.abs(data[a + 1] - data[b + 1]) + Math.abs(data[a + 2] - data[b + 2]) > 60;
  return (spot) => {
    let busy = 0;
    const [left, top] = [Math.floor(spot.x), Math.floor(spot.y)];
    const [right, bottom] = [Math.min(width - 1, left + spot.width), Math.min(height - 1, top + spot.height)];
    for (let y = top; y < bottom; y++)
      for (let x = left; x < right; x++) {
        const at = 4 * (y * width + x);
        if (differs(at, at + 4) || differs(at, at + 4 * width)) busy++;
      }
    return busy / (spot.width * spot.height);
  };
}

const around = ({ x, y, width, height }) => ({ x: x - 8, y: y - 8, width: width + 16, height: height + 16 });

/** Spots inside and outside the four sides of a box, from its top left corner on. */
function* spots(box, { width, height }) {
  const right = box.x + box.width;
  const bottom = box.y + box.height;
  for (let x = box.x; x <= Math.max(box.x, right - width); x += 6)
    for (const y of [box.y, box.y - height, bottom - height, bottom]) yield { x, y, width, height };
  for (let y = box.y; y <= Math.max(box.y, bottom - height); y += 6)
    for (const x of [box.x, box.x - width, right - width, right]) yield { x, y, width, height };
}

export function placeLabels(map) {
  const image = map.querySelector("img");
  const { clientWidth: width, clientHeight: height } = map;
  if (!width || !image.naturalWidth) return;
  const busy = detail(image, width, height);
  const parts = [...map.querySelectorAll(".part")].map((part) => ({
    label: part.querySelector("strong"),
    box: { x: part.offsetLeft, y: part.offsetTop, width: part.offsetWidth, height: part.offsetHeight },
  }));
  const placed = [];
  // The smallest parts have the least choice, so they go first.
  for (const { label, box } of parts.toSorted((a, b) => a.box.width * a.box.height - b.box.width * b.box.height)) {
    const size = { width: label.offsetWidth, height: label.offsetHeight };
    const area = size.width * size.height;
    let best;
    for (const spot of spots(box, size)) {
      if (spot.x < 0 || spot.y < 0 || spot.x + spot.width > width || spot.y + spot.height > height) continue;
      const others = parts.filter((other) => other.box !== box);
      const cost =
        8 * busy(spot) +
        placed.reduce((sum, other) => sum + (10 * overlap(spot, other)) / area, 0) +
        // Within, across or against another part's outline, a label seems to name that part.
        others.reduce((sum, other) => {
          const holdsBoth = overlap(other.box, box) >= box.width * box.height && overlap(other.box, spot) >= area;
          return sum + (holdsBoth ? 0 : (2 * overlap(spot, around(other.box))) / area);
        }, 0) +
        (0.3 * (spot.x - box.x + Math.abs(spot.y - box.y))) / (box.width + box.height);
      if (!best || cost < best.cost) best = { ...spot, cost };
    }
    if (!best) continue;
    placed.push(best);
    label.style.left = best.x - box.x + "px";
    label.style.top = best.y - box.y + "px";
  }
}
