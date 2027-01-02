import { Count } from "../kit/Count";
import { Icon } from "../kit/Icon";
import { Tooltip } from "../kit/Tooltip";
import { countOf } from "./counts";
import { useMedia } from "./full";
import { pageHref, placeNow, type Row, rowOf, rows } from "./pages";
import "./sidebar.css";

/** PageLink is one page of the project, with its number. Where there is no room for its name, a hint has it. */
export function PageLink({ row, bare, hint = false }: { row: Row; bare?: boolean; hint?: boolean }) {
  const count = bare ? undefined : countOf(row.page);
  return (
    <Tooltip text={row.label} placement="right" off={!hint} repeatsLabel>
      {(tip) => (
        <a {...tip} href={pageHref(row.page)} aria-current={rowOf(placeNow()) === row.page ? "page" : undefined}>
          <Icon name={row.icon} size={18} />
          <span class="name">{row.label}</span>
          {count && <Count {...count} />}
        </a>
      )}
    </Tooltip>
  );
}

/** Sidebar is the project's pages, beside every page. In a narrow window it has icons alone, and on a phone TabBar stands in for it. */
export function Sidebar() {
  const hint = useMedia("(max-width: 1231px)");
  const { main, more, foot } = rows();
  const links = (of: Row[]) => of.map((r) => <PageLink key={r.page} row={r} hint={hint} />);
  return (
    <nav class="f-frame f-side" aria-label="Pages">
      {links(main)}
      {main.length > 0 && more.length > 0 && <hr />}
      {links(more)}
      {foot.length > 0 && <div class="foot">{links(foot)}</div>}
    </nav>
  );
}
