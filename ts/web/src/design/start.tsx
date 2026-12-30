import { render } from "preact";

import "@fontsource-variable/atkinson-hyperlegible-next/wght.css";
import "@fontsource-variable/atkinson-hyperlegible-next/wght-italic.css";
import "@fontsource-variable/atkinson-hyperlegible-mono/wght.css";
import "@fontsource-variable/atkinson-hyperlegible-mono/wght-italic.css";
import "../../../../docs/design-system/tokens.css";
import "../base.css";
import "../shell/shell.css";
import { keepApart, route } from "../router";
import { viewOf } from "./address";
import { Bare, onClick, Stylebook } from "./App";
import { samples } from "./daemon";
import "./design.css";
import { find } from "./pages";
import { pinStates } from "./pinned";

const view = viewOf(route.peek());
const sample = view.bare ? find(view.page)?.samples?.find((s) => s.name === view.sample) : undefined;

samples(sample?.mood);
pinStates();
document.addEventListener("click", (e) => onClick(e, !!sample?.at), true);
// from here on the address is the sample app's own
if (sample?.at) keepApart(sample.at);
render(view.bare ? <Bare view={view} /> : <Stylebook />, document.getElementById("app")!);
