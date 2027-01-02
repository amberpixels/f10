import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CallerSchema } from "../../../gen/f10/v1/daemon_pb";
import { App } from "../app";
import { mount, settled, type, unmountAll } from "../kit/testing";
import { caller, dropped, dropToken, forgetToken, token } from "../session";
import { api } from "../store";
import { SignIn } from "./SignIn";

const phone = create(CallerSchema, { token: "phone" });
const refused = (text: string) => new ConnectError(text, Code.Unauthenticated);
const silent = () => new ConnectError("no route", Code.Unavailable);
const button = (root: Element, text: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === text);
const title = (root: Element) => root.querySelector("h1")?.textContent;

const exchange = () => vi.spyOn(api.daemon, "exchangeDashboardCode");
const hello = () => vi.spyOn(api.daemon, "hello");

/** open is the app at an address, with a stored token or none. */
async function open(address: string, stored: string | null = null) {
  history.replaceState(null, "", address);
  token.value = stored;
  const root = mount(<App />);
  await settled();
  return root;
}

beforeEach(() => {
  // the shell behind the sign-in reads its lists, which these tests are not about
  vi.stubGlobal("fetch", () => new Promise(() => {}));
});

afterEach(() => {
  unmountAll();
  forgetToken();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  history.replaceState(null, "", "/");
});

describe("a device that needs a token", () => {
  it("names the command and takes a token once the daemon accepts it", async () => {
    const asked = hello().mockResolvedValue({ caller: phone } as never);
    const root = mount(<SignIn local={false} />);
    expect(root.querySelector("pre")!.textContent).toBe("f10 remote token add <name> --scope read,answer");
    const field = root.querySelector<HTMLInputElement>("input")!;
    expect([field.type, field.getAttribute("autocomplete")]).toEqual(["password", "current-password"]);

    await type(field, " f10_new ");
    button(root, "Sign in")!.click();
    await settled();
    expect(asked.mock.calls[0][1]).toEqual({ headers: { Authorization: "Bearer f10_new" } });
    expect([token.value, caller.value?.token]).toEqual(["f10_new", "phone"]);
  });

  it("puts a refusal at the field and keeps the text", async () => {
    hello().mockRejectedValue(refused("this device token is unknown or revoked"));
    const root = mount(<SignIn local={false} />);
    const field = root.querySelector<HTMLInputElement>("input")!;
    await type(field, "f10_old");
    button(root, "Sign in")!.click();
    await settled();
    expect(root.querySelector(".f-field .note")!.textContent).toContain("This device token is unknown or revoked");
    expect(field.value).toBe("f10_old");
    expect(token.value).toBeNull();
    await type(field, "f10_other");
    expect(root.querySelector(".f-field .note")).toBeNull();
  });

  it("does not blame the token when nothing answers", async () => {
    hello().mockRejectedValue(silent());
    const root = mount(<SignIn local={false} />);
    await type(root.querySelector("input")!, "f10_new");
    button(root, "Sign in")!.click();
    await settled();
    expect(root.querySelector("[role=alert]")!.textContent).toContain("f10 did not answer: no route");
    expect(root.querySelector(".f-field .note")).toBeNull();
    expect(root.querySelector("input")!.value).toBe("f10_new");
  });
});

describe("the machine f10 runs on", () => {
  it("shows the command and no field", () => {
    const root = mount(<SignIn local />);
    expect(root.querySelector("pre")!.textContent).toBe("f10 web");
    expect(root.querySelector("input")).toBeNull();
    expect(root.textContent).toContain("ends when the daemon restarts");
    expect(root.textContent).toContain("works once");
  });
});

describe("why the sign-in is back", () => {
  it("says a token was refused, and nothing after signing out", async () => {
    token.value = "f10_old";
    dropToken();
    expect(mount(<SignIn local={false} />).textContent).toContain("no longer takes this device's token");
    expect(mount(<SignIn local />).textContent).toContain("Your session has ended");

    token.value = "f10_old";
    forgetToken();
    // a call that was under way as the person signed out
    dropToken();
    expect(dropped.value).toBe(false);
    expect(mount(<SignIn local={false} />).querySelector(".f-notice")).toBeNull();
  });
});

describe("a stored token", () => {
  it("connects, says when nothing answers, and tries again in place", async () => {
    let answer: (v: unknown) => void = () => {};
    const asked = hello().mockReturnValueOnce(new Promise((r) => (answer = r)) as never);
    asked.mockRejectedValueOnce(silent());
    const root = await open("/", "f10_kept");
    expect(title(root)).toBe("Connecting");
    // no caller in the answer is no session
    answer({});
    await settled();
    expect(title(root)).toBe("f10 did not answer");

    button(root, "Try again")!.click();
    await settled();
    expect(root.querySelector("[role=alert]")!.textContent).toContain("No route");

    asked.mockReturnValueOnce(new Promise((r) => (answer = r)) as never);
    const again = button(root, "Try again")!;
    again.click();
    await settled();
    expect(root.contains(again)).toBe(true);
    expect(again.getAttribute("aria-busy")).toBe("true");
    answer({ caller: phone });
    await settled();
    expect(root.querySelector(".f-shell")).not.toBeNull();
    expect(token.value).toBe("f10_kept");
  });
});

describe("an f10 web link", () => {
  it("signs in and takes the code out of the address", async () => {
    exchange().mockResolvedValue({ token: "f10_session" } as never);
    const asked = hello().mockResolvedValue({ caller: phone } as never);
    const root = await open("/notifications?p=x#code=abc");
    expect(root.querySelector(".f-shell")).not.toBeNull();
    expect(token.value).toBe("f10_session");
    expect(asked.mock.calls[0][1]).toEqual({ headers: { Authorization: "Bearer f10_session" } });
    expect(location.hash).toBe("");

    // the code is spent, so signing out asks for a new link
    forgetToken();
    await settled();
    expect(title(root)).toBe("Sign in");
    expect(root.querySelector(".f-notice")).toBeNull();
  });

  it("says it is signing in", async () => {
    exchange().mockReturnValue(new Promise(() => {}) as never);
    expect(title(await open("/#code=abc"))).toBe("Signing in");
  });

  it("sends the code again when the exchange got no answer", async () => {
    const spent = exchange().mockRejectedValueOnce(silent());
    spent.mockResolvedValue({ token: "f10_session" } as never);
    hello().mockResolvedValue({ caller: phone } as never);
    const root = await open("/#code=abc");
    button(root, "Try again")!.click();
    await settled();
    expect(spent.mock.calls.map((c) => c[0])).toEqual([{ code: "abc" }, { code: "abc" }]);
    expect(token.value).toBe("f10_session");
  });

  it("holds the token it was given through a hello that got no answer, and spends the code once", async () => {
    const spent = exchange().mockResolvedValue({ token: "f10_session" } as never);
    hello().mockRejectedValueOnce(silent()).mockResolvedValue({ caller: phone } as never);
    const root = await open("/#code=abc");
    expect(title(root)).toBe("f10 did not answer");
    expect(token.value).toBeNull();
    button(root, "Try again")!.click();
    await settled();
    expect(spent).toHaveBeenCalledOnce();
    expect(token.value).toBe("f10_session");
  });

  it("falls back to the stored session when the code is refused", async () => {
    exchange().mockRejectedValue(refused("this link was used already"));
    hello().mockResolvedValue({ caller: phone } as never);
    const root = await open("/#code=old", "f10_kept");
    expect(root.querySelector(".f-shell")).not.toBeNull();
    expect(token.value).toBe("f10_kept");

    // the link's reason is over, so the session's end gives its own
    dropToken();
    await settled();
    expect(root.querySelector(".f-notice")!.textContent).toContain("session has ended");
  });

  it("keeps one panel, and moves the focus to its title when a retry ends in a refusal", async () => {
    exchange().mockRejectedValueOnce(silent()).mockRejectedValue(refused("this link was used already"));
    const root = await open("/#code=old");
    const panel = root.querySelector(".f-signin");
    const again = button(root, "Try again")!;
    again.focus();
    again.click();
    await settled();
    expect(title(root)).toBe("Sign in");
    expect(root.querySelector(".f-signin")).toBe(panel);
    expect(document.activeElement).toBe(root.querySelector("h1"));
  });

  it("says why a refused code did not sign in, with nothing stored", async () => {
    exchange().mockRejectedValue(refused("this link was used already"));
    const root = await open("/#code=old");
    expect(title(root)).toBe("Sign in");
    expect(root.querySelector(".f-notice")!.textContent).toContain("This link was used already.");
    expect(button(root, "Try again")).toBeUndefined();
  });

  it("says so too when the stored token is refused after it", async () => {
    exchange().mockRejectedValue(refused("this link was used already"));
    hello().mockImplementation((async () => {
      dropToken();
      throw refused("unknown");
    }) as never);
    const root = await open("/#code=old", "f10_old");
    expect(title(root)).toBe("Sign in");
    expect(root.querySelector(".f-notice")!.textContent).toContain("This link was used already.");
  });
});
