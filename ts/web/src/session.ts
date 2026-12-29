import { signal } from "@preact/signals";

import type { Caller } from "../../gen/f10/v1/daemon_pb";

const KEY = "f10.token";

// Storage can throw in a private window; the page still works for this visit.
function read(): string | null {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null;
  }
}

function write(value: string | null) {
  try {
    if (value === null) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, value);
  } catch {
    // kept in memory only
  }
}

export const token = signal<string | null>(read());
export const caller = signal<Caller | null>(null);

/** Set while nobody is signed in because the daemon refused the token this page held. */
export const dropped = signal(false);

export function keepToken(t: string, c: Caller) {
  dropped.value = false;
  write(t);
  token.value = t;
  caller.value = c;
}

export function forgetToken() {
  dropped.value = false;
  write(null);
  token.value = null;
  caller.value = null;
}

/** dropToken forgets a token the daemon refused. A call that was under way when the person signed out says nothing. */
export function dropToken() {
  if (!token.value) return;
  forgetToken();
  dropped.value = true;
}

/**
 * can says whether the caller may call procedure. It hides controls only:
 * the server still decides, and its refusal is shown when it comes.
 */
export function can(c: Caller | null, procedure: string): boolean {
  return !!c && (c.local || c.procedures.includes(procedure));
}

/** loopback says the page was served by the daemon's local listener, where
 * f10 dashboard signs the browser in and no device token exists to paste. */
export function loopback(host = location.hostname): boolean {
  return host === "127.0.0.1" || host === "localhost" || host === "[::1]";
}

/**
 * takeCode reads the one-time code f10 dashboard put in the address's
 * fragment and removes it from the address at once. So a reload, a
 * bookmark or the history holds no code. It returns "" for none.
 */
export function takeCode(loc: { hash: string; pathname: string; search: string } = location): string {
  const code = new URLSearchParams(loc.hash.replace(/^#/, "")).get("code") ?? "";
  if (code) history.replaceState(null, "", loc.pathname + loc.search);
  return code;
}
