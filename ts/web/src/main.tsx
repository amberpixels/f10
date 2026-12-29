import { render } from "preact";

import "@fontsource-variable/atkinson-hyperlegible-next/wght.css";
import "@fontsource-variable/atkinson-hyperlegible-next/wght-italic.css";
import "@fontsource-variable/atkinson-hyperlegible-mono/wght.css";
import "@fontsource-variable/atkinson-hyperlegible-mono/wght-italic.css";
import "../../../docs/design-system/tokens.css";
import "./base.css";
import "./style.css";
import { App } from "./app";
import { followScheme } from "./scheme";

followScheme();
render(<App />, document.getElementById("app")!);

// a service worker needs HTTPS; over plain HTTP the page still works
if ("serviceWorker" in navigator && isSecureContext) {
  void navigator.serviceWorker.register("/sw.js");
}
