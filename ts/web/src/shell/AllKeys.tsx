import { SidePanel } from "../kit/SidePanel";
import { onLink } from "../router";
import "./allkeys.css";
import { allKeysOpen, type Key, keysNow } from "./keys";
import { afterClosed } from "./surface";

/** listed is the shortcuts a person is told of. */
const listed = () => keysNow().filter((k) => !k.unlisted);

/** pressed runs a shortcut from the list, which closes first. */
function pressed(k: Key) {
  allKeysOpen.value = false;
  afterClosed(k.run);
}

/** AllKeys lists the shortcuts of the page that is up, each a button too. */
export function AllKeys() {
  return (
    <SidePanel title="All keys" open={allKeysOpen.value} onClose={() => (allKeysOpen.value = false)}>
      <ul class="f-allkeys">
        {listed()
          .filter((k) => k.key !== "?")
          .map((k) => (
            <li key={k.key}>
              <button type="button" onClick={() => pressed(k)}>
                <kbd>{k.shown ?? k.key}</kbd>
                {k.label}
              </button>
            </li>
          ))}
        <li>
          <kbd>Esc</kbd>
          Close a panel or a list
        </li>
      </ul>
      <p class="f-muted">
        Keys work while you are not typing.
        {listed().filter((k) => k.chord).map((k) => ` ${k.shown} works while you type too.`)}
      </p>
      {/* the panel is drawn outside the frame, whose own handler asks before typed text is lost */}
      <p onClick={onLink}>
        <a href="/design">The design of these pages, part by part</a>
      </p>
    </SidePanel>
  );
}
