import { registerCustomTheme } from "@pierre/diffs";

/** The viewer's themes, light and dark, picked by the system's scheme. */
export const viewerThemes = { light: "pierre-light", dark: "pierre-dark" };

// @pierre/theme types its JSON readonly, the shape Shiki takes as mutable
const textmate = (load: () => Promise<{ default: object }>) => async () => (await load()).default as never;

// registered by name, so they resolve without the theme catalogs unused.ts stubs
registerCustomTheme("pierre-light", textmate(() => import("@pierre/theme/pierre-light")));
registerCustomTheme("pierre-dark", textmate(() => import("@pierre/theme/pierre-dark")));
