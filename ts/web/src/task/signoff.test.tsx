import { create } from "@bufbuild/protobuf";
import { render } from "preact";
import { Code } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SignOffSchema } from "../../../gen/f10/v1/board_pb";
import { leave, mount, press, q, settled, type, unmountAll } from "../kit/testing";
import { api } from "../store";
import { SignOff } from "./SignOff";
import { refused } from "../refused";

const ann = (o = {}) => create(SignOffSchema, { who: "Ann", ...o });
const calls = () => ({ give: vi.fn(async () => {}), needs: vi.fn(async () => {}) });
const key = (label: string) => q<HTMLButtonElement>(`button[aria-label="${label}"]`);
const field = () => q<HTMLInputElement>("input[name=who]");

beforeEach(() => void vi.spyOn(api.runs, "getRunStatus").mockResolvedValue({ runs: [] } as never));
afterEach(() => {
  unmountAll();
  vi.restoreAllMocks();
});

/** pick opens the menu by keyboard and takes its item at, from the top. */
async function pick(at: number) {
  key("Whose OK FT-1 waits for").focus();
  await press("Enter");
  for (let i = 0; i < at; i++) await press("ArrowDown");
  await press("Enter");
  await settled();
}

describe("SignOff", () => {
  it("says who has to accept the task, and whether they did", () => {
    const text = (o?: object) => mount(<SignOff task="FT-1" signOff={o && ann(o)} />).textContent;
    expect(text({})).toBe("Waiting for Ann's OK");
    expect(text({ viewer: true })).toBe("Needs your OK");
    expect(text({ given: true })).toBe("Ann said OK");
    expect(text()).toBe("");
  });

  it("names someone else through the menu, with the focus in the field", async () => {
    const a = calls();
    mount(<SignOff task="FT-1" signOff={ann()} actions={a} />);
    await pick(0);
    expect(document.activeElement).toBe(field());

    await type(field(), "Cy");
    await leave(field());
    expect(a.needs).not.toHaveBeenCalled();

    field().form!.requestSubmit();
    await settled();
    expect(a.needs.mock.calls).toEqual([["FT-1", "Cy"]]);
    expect(field()).toBeNull();
  });

  it("gives the focus back on Escape, and records nothing", async () => {
    const a = calls();
    mount(<SignOff task="FT-1" signOff={ann()} actions={a} />);
    await pick(0);
    await type(field(), "Cy");
    await press("Escape");
    expect(field()).toBeNull();
    expect(document.activeElement).toBe(key("Whose OK FT-1 waits for"));
    expect(a.needs).not.toHaveBeenCalled();
  });

  it("asks for a name where nobody has to accept it yet", async () => {
    mount(<SignOff task="FT-1" actions={calls()} />);
    key("Wait for someone's OK: FT-1").click();
    await settled();
    expect(document.activeElement).toBe(field());
    await press("Escape");
    expect(document.activeElement).toBe(key("Wait for someone's OK: FT-1"));
  });

  it("has only its menu in a row where nobody has to accept it, and gives the focus back to it", async () => {
    const root = mount(<SignOff task="FT-1" actions={calls()} row />);
    expect([...root.querySelectorAll("button")]).toEqual([key("More for FT-1")]);
    key("More for FT-1").focus();
    await press("Enter");
    await press("Enter");
    await settled();
    expect(document.activeElement).toBe(field());
    await press("Escape");
    expect(document.activeElement).toBe(key("More for FT-1"));
    expect(mount(<SignOff task="FT-1" row />).innerHTML).toBe("");
  });

  it("lets nobody have to accept it", async () => {
    const a = calls();
    mount(<SignOff task="FT-1" signOff={ann()} actions={a} />);
    await pick(1);
    expect(a.needs.mock.calls).toEqual([["FT-1", ""]]);
  });

  it("keeps the focus when the new state is read after the call ended", async () => {
    const a = calls();
    const root = mount(<SignOff task="FT-1" actions={a} />);
    key("Wait for someone's OK: FT-1").click();
    await settled();
    await type(field(), "Ann");
    field().form!.requestSubmit();
    await settled();
    render(<SignOff task="FT-1" signOff={ann()} actions={a} />, root);
    await settled();
    expect(document.activeElement).toBe(key("Ann said OK: FT-1"));

    await pick(1);
    render(<SignOff task="FT-1" actions={a} />, root);
    await settled();
    expect(document.activeElement).toBe(key("Wait for someone's OK: FT-1"));
  });

  it("takes no second write while one is on its way", async () => {
    const a = { ...calls(), give: vi.fn(() => new Promise<void>(() => {})) };
    mount(<SignOff task="FT-1" signOff={ann()} actions={a} />);
    key("Ann said OK: FT-1").click();
    await settled();
    await pick(1);
    expect(a.give).toHaveBeenCalledTimes(1);
    expect(a.needs).not.toHaveBeenCalled();
  });

  it("does not take the focus from elsewhere", async () => {
    const root = mount(<SignOff task="FT-1" signOff={ann()} actions={calls()} />);
    render(<SignOff task="FT-1" actions={calls()} />, root);
    await settled();
    expect(document.activeElement).toBe(document.body);
  });

  it("keeps the form and says why when the name is refused", async () => {
    const a = { ...calls(), needs: vi.fn(async () => Promise.reject(refused("nobody is called Cy", "name a person", Code.InvalidArgument))) };
    mount(<SignOff task="FT-1" actions={a} />);
    key("Wait for someone's OK: FT-1").click();
    await settled();
    await type(field(), "Cy");
    field().form!.requestSubmit();
    await settled();
    expect(q("[role=alert]").textContent).toBe("nobody is called Cy name a person");
    expect(field().value).toBe("Cy");
  });
});
