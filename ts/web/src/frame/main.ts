import { HANDSHAKE, type ToFrame } from "../custom/protocol";
import { start } from "./page";

// The frame of a project's template. It has no origin and no network: the
// built-in page hands it one end of a channel, and everything else arrives
// over that.
if (window.parent === window) {
  document.body.textContent = "This page is shown inside the dashboard.";
} else {
  const onMessage = (e: MessageEvent) => {
    if (e.source !== window.parent || e.data !== HANDSHAKE || !e.ports[0]) return;
    removeEventListener("message", onMessage);
    const port = e.ports[0];
    const receive = start(window, (m) => port.postMessage(m));
    port.onmessage = (ev: MessageEvent<ToFrame>) => void receive(ev.data);
  };
  addEventListener("message", onMessage);
}
