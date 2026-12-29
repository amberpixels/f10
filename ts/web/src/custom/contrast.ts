/** channels is a hex colour's red, green and blue, 0 to 255, undefined for any other form. */
function channels(value: string): number[] | undefined {
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(value.trim());
  if (!m) return undefined;
  const hex = m[1].length < 6 ? m[1].replace(/./g, "$&$&") : m[1];
  return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
}

/** luminance is a hex colour's relative luminance, undefined for any other form. */
function luminance(value: string): number | undefined {
  const rgb = channels(value);
  if (!rgb) return undefined;
  const [r, g, b] = rgb.map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** contrast is how far two hex colours stand apart, 1 to 21. It is undefined when either is not hex. */
export function contrast(a: string, b: string): number | undefined {
  const x = luminance(a);
  const y = luminance(b);
  if (x === undefined || y === undefined) return undefined;
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** mix is share percent of a in b, as CSS mixes in srgb. It is undefined when either is not hex. */
export function mix(a: string, b: string, share: number): string | undefined {
  const x = channels(a);
  const y = channels(b);
  if (!x || !y) return undefined;
  return `#${x.map((v, i) => Math.round((v * share + y[i] * (100 - share)) / 100).toString(16).padStart(2, "0")).join("")}`;
}
