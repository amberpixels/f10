import behaviour from "../../../../docs/design-system/behaviour.md?raw";
import concepts from "../../../../docs/design-system/concepts.md?raw";
import principles from "../../../../docs/design-system/README.md?raw";

export { behaviour, concepts, principles };

/** byName is files by the name that pick reads off each path. */
const byName = (files: Record<string, string>, pick: (path: string) => string) => Object.fromEntries(Object.entries(files).map(([path, text]) => [pick(path), text]));

/** The design system's words on each component, by its folder. */
export const texts = byName(
  import.meta.glob<string>("../../../../docs/design-system/components/*/README.md", { query: "?raw", import: "default", eager: true }),
  (path) => path.split("/").at(-2)!,
);

/** The app's sheets as written, by their path from ts/web/src. */
export const sheets = byName(
  import.meta.glob<string>(["../**/*.css", "!../lab/**", "!../report/**", "!../design/**"], { query: "?raw", import: "default", eager: true }),
  (path) => path.replace(/^\.\.\//, ""),
);

const pages = Object.values(import.meta.glob<string>("./pages/*.tsx", { query: "?raw", import: "default", eager: true })).join("\n");

/** sourceOf is what the function name of a page's file draws, as it is written there. */
export function sourceOf(name: string): string {
  const body = new RegExp(`^export function ${name}\\(\\) \\{\\n([\\s\\S]*?)^\\}`, "m").exec(pages)?.[1] ?? "";
  const whole = /^ {2}return \(\n([\s\S]*)^ {2}\);\n$/m.exec(body);
  if (whole && body.startsWith("  return (")) return dedent(whole[1]);
  return dedent(body).replace(/^return (<[\s\S]*);\n?$/, "$1").trimEnd();
}

function dedent(text: string): string {
  const lines = text.replace(/\n$/, "").split("\n");
  const by = Math.min(...lines.filter((l) => l.trim()).map((l) => l.search(/\S/)));
  return lines.map((l) => l.slice(by)).join("\n");
}
