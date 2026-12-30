import { inert } from "./inert";

inert();
// not a static import: the bundler may run the app's modules before this one
void import("./start");
