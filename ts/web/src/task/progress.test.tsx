import { create } from "@bufbuild/protobuf";
import { afterEach, describe, expect, it } from "vitest";

import { PartSchema, ProgressSchema } from "../../../gen/f10/v1/board_pb";
import { mount, unmountAll } from "../kit/testing";
import { rememberTitles } from "../store";
import { ExternalLink, PrLink, prNumber, TaskLink, TrackerLink } from "./links";
import { Mover } from "./Mover";
import { moverWord, sideOf, stepLabel, stepText } from "./progress";
import { Steps } from "./Steps";
import { TaskProgress } from "./TaskProgress";

const P = "github.com/acme/widgets";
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
    expect(stepLabel(progress({ step: "ready", mover: "person", who: "ana", viewer: true }))).toBe("Ready, step 5 of 6, your move");
    expect(stepLabel(progress({ step: "built", mover: "agent", part: 2 }))).toBe("Built, part 2, step 3 of 6, an agent's move");
    expect(stepLabel(progress({ step: "built", mover: "person", who: "Mara" }))).toBe("Built, step 3 of 6, Mara's move");
    expect(stepLabel(progress({ step: "built", mover: "blocked" }))).toBe("Built, step 3 of 6, blocked");
    expect(stepLabel(progress({ step: "done" }))).toBe("Done, step 6 of 6");
  });

  it("marks a review it could not compare with a question mark, and says so in words", () => {
    const p = progress({ step: "reviewed", guessed: true });
    expect(stepText(p)).toBe("Reviewed?");
    expect(stepLabel(p)).toBe("Reviewed, step 4 of 6, not compared with the request's latest commit");
    expect(mount(<TaskProgress progress={p} project={P} />).textContent).toContain("Commits after the review are not counted here.");
  });

  it("names every step when wide, the current one marked, with the dates it was given", () => {
    const root = mount(<Steps progress={progress({ step: "built", part: 2 })} wide dates={{ idea: "18 Dec" }} />);
    expect([...root.querySelectorAll("b")].map((b) => b.textContent)).toEqual(["Idea", "Planned", "Built, part 2", "Reviewed", "Ready", "Done"]);
    expect(root.querySelector('[aria-current="step"]')!.textContent).toBe("Built, part 2");
    expect([...root.querySelectorAll("small")].map((s) => s.textContent)).toEqual(["18 Dec"]);
    expect(root.querySelector("ol")!.getAttribute("aria-label")).toBe("Built, part 2, step 3 of 6");
  });

  it("draws nothing for a step it does not know", () => {
    expect(mount(<Steps progress={progress({ step: "shipped" })} />).innerHTML).toBe("");
    expect(mount(<TaskProgress project={P} />).innerHTML).toBe("");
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

  it("shows a move nobody owes plain, and nothing with no move at all", () => {
    rememberTitles(P, [{ id: "FT-7", title: "The lead" }], []);
    const root = mount(<Mover progress={progress({ step: "built", move: "ships with FT-7" })} project={P} />);
    expect(root.textContent).toBe("Ships with FT-7 The lead");
    expect(root.querySelector(".f-mark")).toBeNull();
    expect(root.querySelector("a")!.getAttribute("href")).toContain("t=FT-7");
    expect(mount(<Mover progress={progress({ step: "done" })} project={P} />).innerHTML).toBe("");
  });
});

describe("TaskProgress", () => {
  it("names what a blocked task waits on", () => {
    const root = mount(<TaskProgress progress={progress({ step: "built", mover: "blocked", move: "waiting on FT-12" })} project={P} />);
    expect(root.querySelector(".f-progress")!.getAttribute("data-mover")).toBe("blocked");
    expect(root.querySelector('.f-mover [data-ref="task"]')).not.toBeNull();
  });

  it("lists the merged parts where it is asked to", () => {
    const p = progress({ step: "built", part: 2, mover: "agent", parts: [create(PartSchema, { number: 10, url: "https://example.com/pull/10" })] });
    const at = 'a[href="https://example.com/pull/10"]';
    expect(mount(<TaskProgress progress={p} project={P} parts />).querySelector(at)).not.toBeNull();
    expect(mount(<TaskProgress progress={p} project={P} />).querySelector(at)).toBeNull();
  });

  it("shows what a declared part leaves, once", () => {
    const left = (move: string) =>
      mount(<TaskProgress progress={progress({ step: "idea", part: 2, mover: "person", move, left: "the CLI half" })} project={P} parts />).textContent!;
    expect(left("the CLI half").split("the CLI half")).toHaveLength(2);
    expect(left("start it")).toContain("Left: the CLI half");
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
    expect(link.getAttribute("href")).toBe(`/task?p=${encodeURIComponent(P)}&t=FT-12`);
    expect(link.target).toBe("");
    expect(root.querySelectorAll("a")).toHaveLength(2);
    expect(root.querySelector("a a")).toBeNull();
  });

  it("looks a title up, and stands as the id alone while none is known", () => {
    rememberTitles(P, [{ id: "FT-70", title: "Known from the board" }], []);
    expect(mount(<TaskLink task={{ id: "FT-70" }} project={P} />).textContent).toBe("FT-70 Known from the board");
    expect(mount(<TaskLink task={{ id: "FT-71" }} project={P} />).textContent).toBe("FT-71");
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
