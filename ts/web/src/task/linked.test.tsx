import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { AskSchema } from "../../../gen/agents/v1/asks_pb";
import { AnsweredAsk } from "../agents/AnsweredAsk";
import { AskCard } from "../agents/AskCard";
import { mount, q, settled, unmountAll } from "../kit/testing";
import { renderMarkdown } from "../markdown";
import { rememberRequests, rememberTitles, setProject } from "../store";
import { known, knowing } from "../testing";
import { Document, LinkedText } from "./Document";

const P = "/code/widgets";
const REPO = "https://github.com/acme/widgets";
const NOTION = "https://www.notion.so/acme/Ferry-times-0123456789abcdef0123456789abcdef";

beforeEach(() => {
  knowing(known("widgets"));
  setProject(P);
});
afterEach(() => {
  unmountAll();
  setProject("");
});

const drawn = (text: string) => q<HTMLAnchorElement>("a", mount(<Document text={text} />));
/** said is a link as it is read, without what only a screen reader hears. */
const said = (a: HTMLElement) => {
  const copy = a.cloneNode(true) as HTMLElement;
  copy.querySelectorAll(".f-sr").forEach((e) => e.remove());
  return copy.textContent!.replaceAll("\u2060", "");
};

describe("a link in a text", () => {
  it.each([
    ["a request", `See ${REPO}/pull/12.`, "PR #12"],
    ["its files", `${REPO}/pull/12/files`, "PR #12"],
    ["a merge request", "https://gitlab.com/acme/widgets/-/merge_requests/3", "MR !3"],
    ["an issue of another repository", "<https://github.com/other/thing/issues/7>", "Issue #7"],
    ["a comment", "https://github.com/other/thing/issues/7#issuecomment-1", "Issue #7"],
    ["a commit", `${REPO}/commit/4ff1d34aa0`, "Commit 4ff1d34"],
    ["a repository", REPO, "acme/widgets"],
    ["a page of Notion", NOTION, "Ferry times"],
    ["an issue of Linear", "https://linear.app/acme/issue/AB-12/sort-it", "AB-12"],
    ["words that are the address", `[${REPO}/pull/12](${REPO}/pull/12)`, "PR #12"],
    ["another site", "https://example.com/a/b", "example.com/a/b"],
    ["a long address", `https://example.com/${"a/".repeat(30)}end`, "example.com/.../end"],
    ["words of its own", `[the **old** list](${REPO}/pull/12)`, "the old list"],
  ])("shows a short name for %s", (_, text, name) => {
    const a = drawn(text);
    expect(said(a)).toBe(name);
    expect(a.title).toContain("https://");
    expect(a.target).toBe("_blank");
    // the site's icon, then the arrow
    expect(a.querySelectorAll("svg").length).toBe(2);
    expect(a.textContent).toContain("opens in a new tab");
  });

  it("opens a task of this project here, with no arrow", () => {
    rememberTitles(P, [{ id: "WG-5", title: "Sort <it>", url: `${REPO}/issues/5` }, { id: "WG-6", title: "Load", url: NOTION, apiUrl: "https://www.notion.so/key6" }]);
    const to = (a: HTMLAnchorElement) => [said(a), a.getAttribute("href"), a.target, a.querySelectorAll("svg").length];
    const page = (id: string) => `/widgets/tasks/${id}`;
    expect(to(drawn(`${REPO}/issues/5`))).toEqual(["WG-5 Sort <it>", page("WG-5"), "", 0]);
    // any issue of the repository is known by the first
    expect(to(drawn(`${REPO}/issues/77`))).toEqual(["WG-77", page("WG-77"), "", 0]);
    expect(to(drawn("https://www.notion.so/key6"))).toEqual(["WG-6 Load", page("WG-6"), "", 0]);
    // f10 writes the id first, and the address may be one nobody read
    expect(to(drawn("[WG-9: Later](https://www.notion.so/x9)"))).toEqual(["WG-9: Later", page("WG-9"), "", 0]);
    expect(drawn("[WG-9 design doc](https://www.notion.so/x10)").getAttribute("href")).toBe("https://www.notion.so/x10");
    // another project's id, a place in a task, and words that only look like it
    expect(drawn("[ZZ-9: Later](https://www.notion.so/x9)").target).toBe("_blank");
    expect(drawn(`${REPO}/issues/5#issuecomment-2`).target).toBe("_blank");
    expect(drawn("[WG-9 in the log](https://example.com/log)").target).toBe("_blank");
  });

  it("keeps the tracker's address of a task whose project has no name here", () => {
    setProject("/code/stray");
    rememberTitles("/code/stray", [{ id: "WG-5", title: "Sort", url: `${REPO}/issues/5` }]);
    expect(drawn(`${REPO}/issues/5`).getAttribute("href")).toBe(`${REPO}/issues/5`);
  });

  it("says a request's state once somebody read it, and a task's page once its address is known", async () => {
    const root = mount(<Document text={`${REPO}/pull/41 and https://www.notion.so/late`} />);
    const [pr, task] = [...root.querySelectorAll("a")];
    expect(said(pr)).toBe("PR #41");
    rememberRequests([{ url: `${REPO}/pull/41`, number: 41, state: "merged", heldBy: "WG-5" }]);
    rememberTitles(P, [{ id: "WG-8", url: "https://www.notion.so/late" }]);
    await settled();
    expect([...root.querySelectorAll("a")].map(said)).toEqual(["PR #41in WG-5", "WG-8"]);
    expect(task.isConnected).toBe(false);
    // what changes nothing in the text leaves it alone, and a selection with it
    const now = root.querySelector("a");
    rememberRequests([{ url: `${REPO}/pull/999`, state: "open" }]);
    await settled();
    expect(root.querySelector("a")).toBe(now);
  });

  it("puts no markup of the text in the page, and leaves code as written", () => {
    const root = mount(<Document text={`[<b>x</b>](https://example.com/?a="b) <https://example.com/%3Cimg%3E> \`${REPO}/pull/12\``} />);
    expect(root.querySelector("b, img")).toBeNull();
    expect(q("code", root).textContent).toBe(`${REPO}/pull/12`);
  });

  it("is drawn in a line of plain words too", () => {
    const root = mount(<LinkedText text={`<i> see ${REPO}/pull/12, then *wait*`} />);
    expect(said(root)).toBe("<i> see PR #12, then *wait*");
  });

  it("is drawn in an agent's question, whose own name keeps the words", () => {
    const ask = (options: string[]) => create(AskSchema, { id: "1", labels: { task: "WG-1" }, questions: [{ n: 1, text: `Merge ${REPO}/pull/12?`, options }] });
    const picked = mount(<AskCard ask={ask(["yes", "no"])} />);
    expect(said(q("legend", picked))).toBe("Merge PR #12?");
    const typed = mount(<AskCard ask={ask([])} />);
    expect(said(q("label.name", typed))).toBe("Merge PR #12?");
    expect(said(q("h3", mount(<AnsweredAsk ask={ask(["yes"])} />)))).toBe("Merge PR #12?");
  });

  it("stays as markdown draws it for a page that does not ask, such as the eval report", () => {
    expect(renderMarkdown(`${REPO}/pull/12 [a](https://x.io)`)).toBe(
      `<p><a href="${REPO}/pull/12" target="_blank" rel="noopener noreferrer">${REPO}/pull/12</a> <a href="https://x.io" target="_blank" rel="noopener noreferrer">a</a></p>\n`,
    );
  });

  it("keeps a picture in a link as it was", () => {
    const a = drawn(`[![logo](https://x.io/a.png)](${REPO}/pull/12)`);
    expect(a.textContent).toBe("Image: logo");
  });
});
