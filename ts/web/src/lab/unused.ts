// Stands in for modules the lab never runs (aliased in lab.vite.config.ts):
// Pierre's Highlights backend, Shiki's WASM engine and the two full theme
// catalogs. Each is a lazy import Pierre reaches only under options the lab
// does not set, and each would otherwise be a chunk of the checked-in build.

function never(what: string): () => never {
  return () => {
    throw new Error(`${what} is not in the lab's build`);
  };
}

/** Both theme catalogs: no theme, so only the ones themes.ts registers resolve. */
export const themes = { getTheme: () => undefined };

export const codeToTokens = never("@pierre/highlights");
export const registerLanguages = never("@pierre/highlights");
export const isSupportedLanguage = () => false;

export class LiveTokenizer {
  constructor() {
    never("@pierre/highlights")();
  }
}

export default never("shiki/wasm");
