import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { afterEach, expect, it, vi } from "vitest";

import {
  ArtifactSchema,
  CardFindingSchema,
  FindingsRoundSchema,
  FixPlace,
  GetFindingFixResponseSchema,
} from "../../../gen/f10/v1/artifacts_pb";
import { mount, settled as wait, unmountAll } from "../kit/testing";
import { filesOf } from "./Diff";
import { Findings, type ReadFix } from "./Findings";

afterEach(unmountAll);

type Init = Omit<MessageInitShape<typeof CardFindingSchema>, "$typeName">;

const round = (f: Init, o: Omit<MessageInitShape<typeof FindingsRoundSchema>, "$typeName"> = {}) =>
  create(FindingsRoundSchema, {
    file: create(ArtifactSchema, { name: "1" }),
    round: 1,
    verdict: "findings",
    findings: [create(CardFindingSchema, { id: "1.1", title: "The flag is read twice", ...f })],
    ...o,
  });

async function open(f: Init, readFix?: ReadFix) {
  const root = mount(<Findings rounds={[round(f)]} href={() => "/f"} readFix={readFix} />);
  const details = root.querySelector("details")!;
  details.open = true;
  await wait();
  return { root, more: () => root.querySelector(".more")?.textContent ?? "" };
}

const fix = (o: Omit<MessageInitShape<typeof GetFindingFixResponseSchema>, "$typeName">): ReadFix =>
  vi.fn(async () => create(GetFindingFixResponseSchema, o));

const OLD = "abc1234def";
const NEW = "fed4321abc";
const DIFF = "diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-two\n+one\n";

it("draws what a finding holds, and asks for its commit, only once it is opened", async () => {
  const readFix = fix({ place: FixPlace.RECORDED, commit: OLD, recorded: OLD, pushed: true, url: "https://h/c" });
  const f: Init = {
    severity: "major",
    where: "a.go:1",
    summary: "two parses",
    body: "The **body**.",
    failure: "the second wins",
    confidence: "confirmed",
    proposedFix: "one parse",
    verdict: "fix", settled: "fix",
    changed: "one parse, passed down",
    commit: OLD,
  };
  const root = mount(<Findings rounds={[round(f)]} href={() => "/f"} readFix={readFix} />);
  await wait();
  expect(root.querySelector(".more")).toBeNull();
  expect(readFix).not.toHaveBeenCalled();

  root.querySelector("details")!.open = true;
  await wait();
  expect(readFix).toHaveBeenCalledTimes(1);
  expect([...root.querySelectorAll(".more h4")].map((h) => h.textContent)).toEqual([
    "What is wrong",
    "How it fails",
    "The fix the reviewer proposed",
    "What was changed",
  ]);
  expect(root.querySelector(".more strong")!.textContent).toBe("body");
  expect(root.querySelector(".more")!.textContent).toContain("Confirmed: the reviewer traced");
  expect(root.querySelector<HTMLAnchorElement>(".more a")!.getAttribute("href")).toBe("https://h/c");
});

it("shows an older finding with what its file has", async () => {
  const { root, more } = await open({ verdict: "skip", settled: "skip", reason: "the name matches\nits neighbours" });
  expect([...root.querySelectorAll(".more h4")].map((h) => h.textContent)).toEqual(["Why it was skipped"]);
  expect(more()).toContain("its neighbours");
});

it("shows a question, and its answer once there is one", async () => {
  const asked = await open({ verdict: "ask", settled: "ask", question: "Newest first?" });
  expect(asked.more()).toBe("The questionNewest first?\n");
  unmountAll();
  const answered = await open({ verdict: "skip", settled: "skip", question: "Newest first?", answer: "no", reason: "the user keeps the order" });
  expect(answered.root.querySelector(".word")!.textContent).toBe("Skipped");
  expect([...answered.root.querySelectorAll(".more h4")].map((h) => h.textContent)).toEqual(["The question", "The answer", "Why it was skipped"]);
});

it.each([
  ["recorded", { place: FixPlace.RECORDED, commit: OLD, recorded: OLD, pushed: true }, "Fixed in abc1234."],
  ["only here", { place: FixPlace.RECORDED, commit: OLD, recorded: OLD }, "Fixed in abc1234. No branch on origin has it."],
  ["rewritten", { place: FixPlace.REWRITTEN, commit: NEW, recorded: OLD, pushed: true }, "Fixed in fed4321, which replaced abc1234 when the branch was rewritten."],
  ["landed", { place: FixPlace.LANDED, commit: NEW, recorded: OLD, pushed: true }, "Fixed in abc1234, and landed with the whole task in fed4321."],
  ["landed, none recorded", { place: FixPlace.LANDED, commit: NEW, pushed: true }, "Its own commit was not recorded. The whole task landed in fed4321."],
  ["gone", { place: FixPlace.NOT_FOUND, recorded: OLD }, "Fixed in abc1234, which no branch holds any more. No commit that replaced it was found."],
  ["none", { place: FixPlace.NOT_FOUND }, "No commit is recorded for this fix."],
])("says where the commit is: %s", async (_, o, words) => {
  const { more } = await open({ verdict: "fix", settled: "fix" }, fix(o));
  expect(more()).toBe(words);
});

it("shows the change, and says what it is cut to", async () => {
  const { root } = await open(
    { verdict: "fix", settled: "fix" },
    fix({ place: FixPlace.LANDED, commit: NEW, pushed: true, diff: { commit: NEW, text: DIFF, others: ["b.go"], truncated: true } }),
  );
  const fold = root.querySelector(".more details")!;
  expect(fold.querySelector("h4")!.textContent).toBe("a.go");
  expect([...fold.querySelectorAll("pre span")].map((l) => l.className)).toEqual(["note", "del", "add"]);
  expect(fold.textContent).toContain("everything the task changed");
  expect(fold.textContent).toContain("also changed b.go");
  expect(fold.textContent).toContain("cut at its end");
});

it("says a commit was not read, and looks again", async () => {
  const readFix = vi.fn<ReadFix>().mockRejectedValueOnce(new Error("no git")).mockResolvedValue(create(GetFindingFixResponseSchema, { place: FixPlace.NOT_FOUND }));
  const { root, more } = await open({ verdict: "fix", settled: "fix" }, readFix);
  expect(more()).toContain("Its commit was not read: no git");
  root.querySelector<HTMLButtonElement>(".more button")!.click();
  await wait();
  expect(more()).toBe("No commit is recorded for this fix.");
});

it("shows the recorded commit where the page may not ask", async () => {
  expect((await open({ verdict: "fix", settled: "fix", commit: OLD })).more()).toBe("Fixed in abc1234.");
});

it("keeps a finding open when the card is read again", async () => {
  const { root } = await open({ verdict: "skip", settled: "skip", reason: "no" });
  const { render } = await import("preact");
  render(<Findings rounds={[round({ verdict: "skip", settled: "skip", reason: "still no" })]} href={() => "/f"} />, root);
  await wait();
  expect(root.querySelector("details")!.open).toBe(true);
  expect(root.querySelector(".more")!.textContent).toContain("Still no");
});

it("reads a finding a later round closed as settled", () => {
  const words = (status: string, settled: string, verdict = "") =>
    mount(<Findings rounds={[round({ prior: true, status, settled, verdict })]} href={() => "/f"} />).querySelector(".word")!.textContent;
  expect(words("fixed", "fix")).toBe("Fixed");
  expect(words("explanation accepted", "skip")).toBe("Skipped");
  expect(words("still open", "open")).toBe("Open");
  expect(words("still open", "ask", "ask +reply")).toBe("Asks you");
});

it("folds the task's rules and the other sections", () => {
  const r = round(
    {},
    {
      rules: [
        { text: "one flag", state: "held", note: "a run" },
        { text: "no crash", state: "broken", note: "1.1, https://github.com/acme/widgets/pull/12" },
        { text: "a line in no shape" },
      ],
      sections: [{ title: "Categories", text: "- tests and docs: 1" }],
    },
  );
  const root = mount(<Findings rounds={[r]} href={() => "/f"} />);
  const folds = [...root.querySelectorAll(".f-fold")];
  expect(folds.map((f) => f.querySelector("summary")!.textContent)).toEqual(["The task's rules: 1 held, 1 broken", "Categories"]);
  expect([...folds[0].querySelectorAll(".word")].map((w) => w.textContent)).toEqual(["Held", "Broken"]);
  expect(folds[0].querySelector("a .w")!.textContent).toBe("PR #12");
  expect(folds[1].querySelector("li")!.textContent).toBe("tests and docs: 1");
});

it("splits a diff by file, and takes no changed line for a header", () => {
  const text = DIFF + "diff --git a/x y.md b/x y.md\ndeleted file mode 100644\n--- a/x y.md\n+++ /dev/null\n@@ -1,2 +0,0 @@\n--- a rule\n-gone";
  expect(filesOf(text)).toEqual([
    { name: "a.go", lines: ["@@ -1 +1 @@", "-two", "+one"] },
    { name: "x y.md", lines: ["deleted file mode 100644", "@@ -1,2 +0,0 @@", "--- a rule", "-gone"] },
  ]);
});
