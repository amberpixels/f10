import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { mount, unmountAll } from "../kit/testing";
import { rememberTitles } from "../store";
import { known, knowing } from "../testing";
import { ExternalLink, PrLink, prNumber, TaskLink, TrackerLink } from "./links";
import { GuessNote, Mover } from "./Mover";
import { moverWord, sideOf, stepLabel, stepText } from "./progress";
import { Steps } from "./Steps";

const P = "/code/widgets";

beforeEach(() => knowing(known("widgets"), known("gadgets")));
const progress = (o: Parameters<typeof create<typeof ProgressSchema>>[1]) => create(ProgressSchema, o);
const name = (root: Element) => root.querySelector("a")!.getAttribute("aria-label");

afterEach(unmountAll);

describe("the words of a move", () => {
  it("say whose it is, whatever the colour", () => {
    const who = (o: Parameters<typeof progress>[0], mine = false) => [moverWord(progress(o), mine), sideOf(progress(o), mine)];
    expect(who({ mover: "person", who: "ana" })).toEqual(["ana", "wait"]);
    expect(who({ mover: "person", who: "Dan Poe", viewer: true })).toEqual(["You", "you"]);
    expect(who({ mover: "agent" })).toEqual(["Agent", "agent"]);
    expect(who({ mover: "blocked" })).toEqual(["Blocked", "wait"]);
    expect(who({ step: "done" })).toEqual(["", "none"]);
  });

  it("take the reader's own row for a move that names nobody, and never over a name", () => {
    expect(moverWord(progress({ mover: "person" }), true)).toBe("You");
    expect(moverWord(progress({ mover: "person" }))).toBe("Someone");
    expect(moverWord(progress({ mover: "person", who: "Mara" }), true)).toBe("Mara");
  });
});

describe("Steps", () => {
  it("fills the steps up to the one the task is in", () => {
    const root = mount(<Steps progress={progress({ step: "reviewed", round: 2, mover: "person", who: "ana" })} />);
    expect([...root.querySelectorAll("i")].map((i) => i.className)).toEqual(["past", "past", "past", "at", "ahead", "ahead"]);
    expect(root.querySelector(".name")!.textContent).toBe("Reviewed, round 2");
    expect(root.querySelector(".f-steps")!.classList.contains("f-wait")).toBe(true);
  });

  it("reads as one sentence for a screen reader, whose move it is included", () => {
    expect(stepLabel(progress({ step: "ready", mover: "person", who: "ana", viewer: true }))).toBe("Ready, stage 5 of 6, your move");
    expect(stepLabel(progress({ step: "built", mover: "agent", part: 2 }))).toBe("Built, part 2, stage 3 of 6, an agent's move");
    expect(stepLabel(progress({ step: "built", mover: "person", who: "Mara" }))).toBe("Built, stage 3 of 6, Mara's move");
    expect(stepLabel(progress({ step: "built", mover: "blocked" }))).toBe("Built, stage 3 of 6, blocked");
    expect(stepLabel(progress({ step: "done" }))).toBe("Done, stage 6 of 6");
  });

  it("marks a review it could not compare with a question mark, and says so in words", () => {
    const p = progress({ step: "reviewed", guessed: true });
    expect(stepText(p)).toBe("Reviewed?");
    expect(stepLabel(p)).toBe("Reviewed, stage 4 of 6, not compared with the request's latest commit");
    expect(mount(<GuessNote progress={p} />).textContent).toBe("Commits after the review are not counted here.");
  });

  it("names every step when wide, the current one marked, with the dates it was given", () => {
    const root = mount(<Steps progress={progress({ step: "built", part: 2 })} wide dates={{ idea: "18 Dec" }} />);
    expect([...root.querySelectorAll("b")].map((b) => b.textContent)).toEqual(["Idea", "Planned", "Built, part 2", "Review", "Ready", "Done"]);
    expect(root.querySelector('[aria-current="step"]')!.textContent).toBe("Built, part 2");
    expect([...root.querySelectorAll("small")].map((s) => s.textContent)).toEqual(["18 Dec"]);
    expect(root.querySelector("ol")!.getAttribute("aria-label")).toBe("Built, part 2, stage 3 of 6");
  });

  it("says what is true now of the step, and a step ahead by its name", () => {
    const building = progress({ step: "built", word: "Building", round: 2 });
    expect(stepText(building)).toBe("Building, round 2");
    const root = mount(<Steps progress={progress({ step: "planned", word: "Planning" })} wide />);
    expect([...root.querySelectorAll("b")].map((b) => b.textContent)).toEqual(["Idea", "Planning", "Build", "Review", "Ready", "Done"]);
  });

  it("marks a finished task on its own, and no other", () => {
    for (const wide of [false, true]) {
      const done = mount(<Steps progress={progress({ step: "done" })} wide={wide} />);
      expect(done.querySelector(".done")).not.toBeNull();
      expect(done.querySelector("svg.f-ok")).not.toBeNull();
      const ready = mount(<Steps progress={progress({ step: "ready" })} wide={wide} />);
      expect(ready.querySelector(".done, svg")).toBeNull();
    }
  });

  it("draws nothing for a step it does not know", () => {
    expect(mount(<Steps progress={progress({ step: "shipped" })} />).innerHTML).toBe("");
    expect(mount(<GuessNote />).innerHTML).toBe("");
  });
});

describe("Mover", () => {
  it("has a mark of its own for you, an agent and anyone else, and the word beside it", () => {
    const mark = (o: Parameters<typeof progress>[0]) => {
      const root = mount(<Mover progress={progress(o)} project={P} />);
      return [root.querySelector(".f-mark")!.className, root.textContent];
    };
    expect(mark({ mover: "person", viewer: true, move: "merge it" })).toEqual(["f-mark f-you", "You: merge it"]);
    expect(mark({ mover: "agent", move: "fixing 2 findings" })).toEqual(["f-mark f-agent", "Agent: fixing 2 findings"]);
    expect(mark({ mover: "person", who: "Mara", move: "approve it" })).toEqual(["f-mark f-wait", "Mara: approve it"]);
    expect(mark({ mover: "blocked" })).toEqual(["f-mark f-wait", "Blocked"]);
  });

  it("says since when f10 works on a task, and that it is slow", () => {
    const at = (minutes: number) => timestampFromMs(Date.now() - minutes * 60_000 - 5_000);
    const line = (o: Parameters<typeof progress>[0]) => mount(<Mover progress={progress({ mover: "daemon", ...o })} project={P} />).textContent;
    expect(line({ move: "testing before the push", since: at(2), slowAt: at(-13) })).toBe("f10: testing before the push, 2m");
    expect(line({ move: "waiting for CI", since: at(65), slowAt: at(1) })).toBe("f10: waiting for CI, 1h, slow");
    expect(sideOf(progress({ mover: "daemon" }), true)).toBe("agent");
  });

  it("shows a move nobody owes plain, and nothing with no move at all", () => {
    rememberTitles(P, [{ id: "FT-7", title: "The lead" }]);
    const root = mount(<Mover progress={progress({ step: "built", move: "ships with FT-7" })} project={P} />);
    expect(root.textContent).toBe("Ships with FT-7 The lead");
    expect(root.querySelector(".f-mark")).toBeNull();
    expect(root.querySelector("a")!.getAttribute("href")).toBe("/widgets/tasks/FT-7");
    expect(mount(<Mover progress={progress({ step: "done" })} project={P} />).innerHTML).toBe("");
  });
});

describe("a move in a row", () => {
  it("keeps every id apart from what can be cut, with the whole of it in the hint", () => {
    rememberTitles(P, [{ id: "FT-7", title: "The lead" }]);
    const line = mount(<Mover progress={progress({ mover: "blocked", move: "waiting for the open requests of FT-7, FT-8" })} project={P} />).querySelector(".f-moveline")!;
    expect(line.getAttribute("title")).toBe("Blocked: waiting for the open requests of FT-7 The lead, FT-8");
    expect(line.textContent).toBe("Blocked: waiting for the open requests of FT-7 The lead, FT-8");
    expect([...line.querySelectorAll(".f-id")].map((i) => i.textContent)).toEqual(["FT-7", "FT-8"]);
    expect([...line.querySelectorAll(".words")].map((w) => w.textContent)).toEqual(["waiting for the open requests of "]);
  });
});

describe("TaskLink", () => {
  it("is the id, then the title, with its second lines outside the link", () => {
    const root = mount(
      <TaskLink task={{ id: "FT-12", title: "Three quick repairs" }} project={P}>
        <Mover progress={progress({ mover: "blocked", move: "waiting on FT-13" })} project={P} />
      </TaskLink>,
    );
    const link = root.querySelector("a")!;
    expect(link.textContent).toBe("FT-12 Three quick repairs");
    expect(link.getAttribute("href")).toBe(`/widgets/tasks/FT-12`);
    expect(link.target).toBe("");
    expect(root.querySelectorAll("a")).toHaveLength(2);
    expect(root.querySelector("a a")).toBeNull();
  });

  it("looks a title up, and stands as the id alone while none is known", () => {
    rememberTitles(P, [{ id: "FT-70", title: "Known from the board" }]);
    expect(mount(<TaskLink task={{ id: "FT-70" }} project={P} />).textContent).toBe("FT-70 Known from the board");
    expect(mount(<TaskLink task={{ id: "FT-71" }} project={P} />).textContent).toBe("FT-71");
    // a run names a worktree's path, and an ask may write the id its own way
    expect(mount(<TaskLink task={{ id: "ft-70" }} project="/code/widgets.FT-70-x" />).textContent).toBe("ft-70 Known from the board");
    // another project's title is not borrowed
    expect(mount(<TaskLink task={{ id: "FT-70" }} project="/code/gadgets" />).textContent).toBe("FT-70");
  });
});

describe("PrLink", () => {
  const hub = "https://github.com/acme/widgets/pull/34";
  const lab = "https://gitlab.com/acme/widgets/-/merge_requests/92";

  it("names the request as its host does, with its checks", () => {
    expect(name(mount(<PrLink pr={{ number: 34, url: hub, state: "open", checks: "green" }} />))).toBe("PR #34 on GitHub, open, checks green, opens in a new tab");
    expect(name(mount(<PrLink pr={{ url: lab, state: "open", checks: "red" }} />))).toBe("MR !92 on GitLab, open, checks red, opens in a new tab");
    const icons = ["green", "red", "pending"].map((checks) => mount(<PrLink pr={{ url: hub, state: "open", checks }} />).querySelectorAll("path")[1].getAttribute("d"));
    expect(new Set(icons).size).toBe(3);
  });

  it("gives the word in place of the checks once it is merged, closed or a draft", () => {
    const text = (o: object) => mount(<PrLink pr={{ url: hub, checks: "green", ...o }} />);
    expect(text({ state: "merged" }).textContent).toBe("PR #34merged");
    expect(text({ state: "closed", draft: true }).textContent).toBe("PR #34closed");
    expect(name(text({ state: "open", draft: true }))).toBe("PR #34 on GitHub, draft, opens in a new tab");
  });

  it("says merged for one that was delivered, and what holds one that was not", () => {
    const pr = (o: object) => mount(<PrLink pr={{ number: 34, url: hub, state: "merged", ...o }} />);
    const said = (root: Element) => [root.textContent, root.querySelector("a")!.title, name(root), root.querySelector(".state")!.className];
    expect(said(pr({ landedOn: "main" }))).toEqual(["PR #34merged", "Merged to main", "PR #34 on GitHub, merged to main, opens in a new tab", "state f-merged"]);
    expect(said(pr({ heldBy: "FT-12" }))).toEqual([
      "PR #34in FT-12",
      "Merged into FT-12, which has not landed",
      "PR #34 on GitHub, merged into FT-12, which has not landed, opens in a new tab",
      "state f-muted",
    ]);
    // nobody knows where it went, so it does not look delivered
    const unknown = pr({});
    expect(unknown.querySelector(".state")!.className).toBe("state f-muted");
    expect(unknown.querySelector(".state svg")).toBeNull();
    const icon = (o: object) => pr(o).querySelector(".state path")!.getAttribute("d");
    expect(icon({ landedOn: "main" })).not.toBe(icon({ heldBy: "FT-12" }));
  });

  it("does not call a request open that nobody read, and is no link with no address", () => {
    expect(name(mount(<PrLink pr={{ url: hub }} />))).toBe("PR #34 on GitHub, opens in a new tab");
    const plain = mount(<PrLink pr={{ number: 34 }} />);
    expect(plain.querySelector("a")).toBeNull();
    expect(plain.textContent).toBe("PR #34");
    expect(prNumber({ url: lab })).toBe(92);
  });
});

describe("a link that leaves f10", () => {
  const tracker = (url: string, compact = false) => mount(<TrackerLink task={{ id: "FT-9", url }} compact={compact} />);

  it("has the tracker's name, in a row for a screen reader alone", () => {
    expect(tracker("https://www.notion.so/acme/x").textContent).toBe("Notion");
    expect(tracker("https://linear.app/acme/issue/FT-9").textContent).toBe("Linear");
    expect(name(tracker("https://github.com/acme/widgets/issues/42"))).toBe("Issue #42 on GitHub, opens in a new tab");
    expect(tracker("https://git.acme.dev/a/b/-/issues/4").textContent).toBe("Issue #4");
    const row = tracker("https://www.notion.so/acme/x", true);
    expect(row.textContent).toBe("");
    expect(name(row)).toBe("FT-9 in Notion, opens in a new tab");
  });

  it("goes by its host where f10 does not know the site", () => {
    expect(tracker("https://tasks.acme.dev/9").textContent).toBe("tasks.acme.dev");
  });

  it("opens web addresses alone", () => {
    expect(tracker("tasks/FT-9.md").innerHTML).toBe("");
    expect(mount(<ExternalLink href="javascript:alert(1)" icon="server" name="app" />).innerHTML).toBe("");
    const app = mount(<ExternalLink href="http://localhost:3221" icon="server" name="localhost:3221" />).querySelector("a")!;
    expect([app.target, app.rel]).toEqual(["_blank", "noopener noreferrer"]);
  });
});
