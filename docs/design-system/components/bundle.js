/* @ds-bundle: {"format":4,"namespace":"F10","components":[{"name":"Button"},{"name":"IconButton"},{"name":"Segmented"},{"name":"Menu"},{"name":"Field"},{"name":"Select"},{"name":"SearchField"},{"name":"Checkbox"},{"name":"OptionGroup"},{"name":"TaskLink"},{"name":"ExternalLink"},{"name":"PrLink"},{"name":"Icon"},{"name":"Tag"},{"name":"Count"},{"name":"Mover"},{"name":"Steps"},{"name":"Table"},{"name":"Facts"},{"name":"Fold"},{"name":"Log"},{"name":"Notice"},{"name":"EmptyState"},{"name":"ProjectSwitcher"},{"name":"PageTabs"},{"name":"KeyBar"},{"name":"TabBar"},{"name":"TaskRow"},{"name":"TaskEdit"},{"name":"TaskList"},{"name":"NextTask"},{"name":"MergeRail"},{"name":"DayBlocks"},{"name":"ViewOptions"},{"name":"CandidateRow"},{"name":"TaskHeader"},{"name":"Bundle"},{"name":"SignOff"},{"name":"FinishPanel"},{"name":"Findings"},{"name":"Verdict"},{"name":"FileList"},{"name":"AgentList"},{"name":"AgentPanel"},{"name":"AskCard"},{"name":"ServerList"},{"name":"StartForm"},{"name":"StandupPick"},{"name":"ChangeList"},{"name":"Switch"},{"name":"Choices"},{"name":"SettingRow"},{"name":"SettingList"},{"name":"SectionNav"},{"name":"FlowEditor"},{"name":"ModelTable"}]} */
(function () {
var R = window.React, h = R.createElement, F = R.Fragment;
var cx = function () { return Array.prototype.filter.call(arguments, Boolean).join(' '); };
var kids = function (p) { return h.apply(null, [F, null].concat(p)); };
var P = {
  check: 'M3.5 8.5l3 3 6-7', cross: 'M4 4l8 8M12 4l-8 8', plus: 'M8 3v10M3 8h10', out: 'M5 11l6-6M6 5h5v5', down: 'M4 6.5l4 4 4-4',
  run: 'M8 3a5 5 0 1 1-4.6 3', search: 'M11 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0M10 10l3.5 3.5', copy: 'M6 6h7v7H6zM10 3H3v7', more: 'M3.5 8h.01M8 8h.01M12.5 8h.01',
  file: 'M4 2h5l3 3v9H4zM9 2v3h3', server: 'M2 3.5h12v9H2zM2 6.5h12', notion: 'M2.5 2.5h11v11h-11zM5.8 11V5l4.4 6V5', linear: 'M14 8A6 6 0 1 1 2 8a6 6 0 0 1 12 0M2.5 6.2l7.3 7.3M4.4 3.6l8 8M7.4 2.2l6.4 6.4' };
var FILL = {
  github: 'M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27s1.36.09 2 .27c1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8z',
  gitlab: 'M8 14.6L.9 9.3a1 1 0 0 1-.36-1.1L2.9 1.3a.4.4 0 0 1 .76 0l1.5 4.6h5.7l1.5-4.6a.4.4 0 0 1 .76 0l2.34 6.9a1 1 0 0 1-.36 1.1z' };
function Icon(p) {
  var s = p.size || 15, f = FILL[p.name];
  return h('svg', { className: cx('f-icon', p.className), width: s, height: s, viewBox: '0 0 16 16', 'aria-hidden': true, fill: f ? 'currentColor' : 'none', stroke: f ? 'none' : 'currentColor', strokeWidth: p.name === 'more' ? 2.4 : 1.6, strokeLinecap: 'round', strokeLinejoin: 'round' }, h('path', { d: f || P[p.name] }));
}
function Button(p) {
  return h('button', { type: p.type || 'button', className: cx('f-btn', p.kind, p.size), disabled: p.disabled || p.busy, 'aria-busy': p.busy || undefined, onClick: p.onClick },
    p.busy ? h(Icon, { name: 'run', className: 'f-spin' }) : p.icon && h(Icon, { name: p.icon }), p.busy && p.busyLabel || p.children);
}
function IconButton(p) { return h('button', { type: 'button', className: 'f-btn icon ' + (p.kind || 'quiet'), 'aria-label': p.label, title: p.label, onClick: p.onClick }, h(Icon, { name: p.icon, size: 16 })); }
function Segmented(p) { return h('div', { className: 'f-seg', role: 'group', 'aria-label': p.label }, p.options.map(function (o) { return h('button', { key: o, type: 'button', 'aria-pressed': o === p.value, onClick: function () { p.onChange && p.onChange(o); } }, o); })); }
function Menu(p) {
  var ref = R.useRef(null), close = function () { if (ref.current) ref.current.open = false; };
  return h('details', { className: 'f-menu', ref: ref, open: p.defaultOpen, onKeyDown: function (e) { if (e.key === 'Escape') { close(); ref.current.firstChild.focus(); } } },
    h('summary', { className: 'f-btn icon quiet', 'aria-label': p.label, title: p.label }, h(Icon, { name: 'more', size: 16 })),
    h('ul', null, p.items.map(function (i) { return h('li', { key: i.label }, h('button', { type: 'button', className: i.danger ? 'danger' : '', onClick: function () { close(); i.onSelect && i.onSelect(); } }, i.label)); })));
}
function Field(p) {
  var a = { value: p.value, defaultValue: p.defaultValue, placeholder: p.placeholder, rows: p.multiline ? p.rows || 3 : undefined, type: p.multiline ? undefined : p.type || 'text', disabled: p.disabled, 'aria-invalid': !!p.error || undefined, 'aria-label': p.hideLabel ? p.label : undefined, onChange: p.onChange && function (e) { p.onChange(e.target.value); } };
  return h('label', { className: cx('f-field', p.error && 'bad', p.mono && 'mono') }, !p.hideLabel && h('span', null, p.label), h(p.multiline ? 'textarea' : 'input', a), (p.error || p.hint) && h('small', null, p.error || p.hint));
}
/* the open list under a Select or a SearchField: arrows, Home, End, Enter, Escape and typing a first letter */
function useList(o) {
  var st = R.useState(!!o.defaultOpen), at = R.useState(Math.max(0, o.start || 0)), box = R.useRef(null), last = R.useRef({ t: 0, s: '' });
  R.useEffect(function () { var off = function (e) { if (box.current && !box.current.contains(e.target)) st[1](false); }; document.addEventListener('pointerdown', off); return function () { document.removeEventListener('pointerdown', off); }; }, []);
  var n = o.count, go = function (i) { at[1]((i + n) % n); };
  return { open: st[0], at: Math.min(at[0], Math.max(0, n - 1)), setOpen: st[1], setAt: at[1], box: box, onKey: function (e) {
    var k = e.key, cur = Math.min(at[0], Math.max(0, n - 1));
    if (!st[0]) { if (k === 'ArrowDown' || k === 'ArrowUp') { e.preventDefault(); st[1](true); } return; }
    if (k === 'Escape' || k === 'Tab') { st[1](false); if (k === 'Escape') { e.preventDefault(); e.stopPropagation(); } return; }
    if (!n) return;
    if (k === 'ArrowDown') { e.preventDefault(); go(cur + 1); } else if (k === 'ArrowUp') { e.preventDefault(); go(cur - 1); }
    else if (!o.typing && k === 'Home') { e.preventDefault(); go(0); } else if (!o.typing && k === 'End') { e.preventDefault(); go(n - 1); }
    else if (k === 'Enter' || (!o.typing && k === ' ')) { e.preventDefault(); o.pick(cur); }
    else if (!o.typing && k.length === 1 && o.text) { var now = Date.now(); last.current = { t: now, s: (now - last.current.t < 700 ? last.current.s : '') + k.toLowerCase() }; for (var x = 0; x < n; x++) if (o.text(x).toLowerCase().indexOf(last.current.s) === 0) { at[1](x); break; } }
  } };
}
function Select(p) {
  var id = R.useId(), all = p.options.map(function (o) { return typeof o === 'string' ? { value: o, label: o } : { value: o.value, label: o.label || o.value, hint: o.hint, group: o.group, disabled: o.disabled }; });
  var v = R.useState(p.value || all[0].value), find = R.useState(''), long = all.length > 8, q = find[0].toLowerCase();
  var shown = q ? all.filter(function (o) { return (o.label + ' ' + (o.hint || '')).toLowerCase().indexOf(q) >= 0; }) : all, cur = all.filter(function (o) { return o.value === v[0]; })[0] || all[0], btn = R.useRef(null);
  var pick = function (i) { var o = shown[i]; if (!o || o.disabled) return; v[1](o.value); find[1](''); L.setOpen(false); if (btn.current) btn.current.focus(); p.onChange && p.onChange(o.value); };
  var L = useList({ count: shown.length, start: all.indexOf(cur), defaultOpen: p.defaultOpen, pick: pick, typing: long, text: function (i) { return shown[i].label; } });
  var act = L.open && shown[L.at] ? id + '-' + L.at : undefined, group = '';
  return h('div', { className: 'f-field', ref: L.box, onKeyDown: L.onKey }, h('span', { id: id + '-l', className: p.hideLabel ? 'f-hid' : '' }, p.label),
    h('div', { className: 'f-select' },
      h('button', { type: 'button', ref: btn, role: 'combobox', disabled: p.disabled, className: 'box', 'aria-haspopup': 'listbox', 'aria-expanded': L.open, 'aria-controls': id + '-b', 'aria-labelledby': id + '-l ' + id + '-v', 'aria-activedescendant': long ? undefined : act, onClick: function () { L.setOpen(!L.open); L.setAt(Math.max(0, shown.indexOf(cur))); } }, h('span', { id: id + '-v', className: 'v' }, cur.label), h(Icon, { name: 'down', size: 16 })),
      L.open && h('div', { className: 'f-list' }, long && h('span', { className: 'f-search' }, h(Icon, { name: 'search', size: 16 }), h('input', { autoFocus: true, 'aria-label': 'Find in ' + p.label, placeholder: 'Find', value: find[0], role: 'combobox', 'aria-expanded': true, 'aria-controls': id + '-b', 'aria-activedescendant': act, onChange: function (e) { find[1](e.target.value); L.setAt(0); } })),
        h('ul', { id: id + '-b', role: 'listbox', 'aria-labelledby': id + '-l' }, shown.map(function (o, i) {
          var head = o.group && o.group !== group ? (group = o.group) : '';
          return h(F, { key: o.value }, head && h('li', { className: 'head', role: 'presentation' }, head), h('li', { id: id + '-' + i, role: 'option', 'aria-selected': o.value === v[0], 'aria-disabled': o.disabled || undefined, className: cx('opt', i === L.at && 'at'), onPointerMove: function () { L.setAt(i); }, onClick: function () { pick(i); } }, h('span', { className: 'tick' }, o.value === v[0] && h(Icon, { name: 'check' })), h('span', { className: 'f-grow' }, o.label, o.hint && h('small', null, o.hint))));
        }), !shown.length && h('li', { className: 'none' }, 'Nothing matches')))), p.hint && h('small', null, p.hint));
}
function SearchField(p) {
  var id = R.useId(), q = R.useState(p.value || ''), all = p.suggestions || [], t = q[0].trim().toLowerCase();
  var shown = t ? all.filter(function (x) { return (x.id + ' ' + x.title).toLowerCase().indexOf(t) >= 0; }) : all;
  var pick = function (i) { if (!shown[i]) return; q[1](''); L.setOpen(false); p.onPick && p.onPick(shown[i]); };
  var L = useList({ count: shown.length, defaultOpen: p.defaultOpen, pick: pick, typing: true }), on = L.open && all.length > 0;
  return h('div', { className: 'f-search', ref: L.box, onKeyDown: all.length ? L.onKey : undefined }, h(Icon, { name: 'search', size: 16 }),
    h('input', { type: 'text', autoComplete: 'off', 'aria-label': p.label, placeholder: p.placeholder || p.label, value: q[0], role: all.length ? 'combobox' : 'searchbox', 'aria-expanded': all.length ? on : undefined, 'aria-controls': all.length ? id : undefined, 'aria-activedescendant': on && shown[L.at] ? id + '-' + L.at : undefined, onChange: function (e) { q[1](e.target.value); L.setAt(0); L.setOpen(true); p.onChange && p.onChange(e.target.value); }, onClick: function () { L.setOpen(true); } }),
    on && h('div', { className: 'f-list' }, h('ul', { id: id, role: 'listbox', 'aria-label': p.label }, shown.map(function (x, i) { return h('li', { key: x.id, id: id + '-' + i, role: 'option', 'aria-selected': i === L.at, className: cx('opt task', i === L.at && 'at'), onPointerMove: function () { L.setAt(i); }, onClick: function () { pick(i); } }, h('span', { className: 'f-id' }, x.id), h('span', { className: 'f-grow' }, x.title, x.why && h('small', null, x.why))); }), !shown.length && h('li', { className: 'none' }, 'No task matches'))));
}
function Checkbox(p) { return h('label', { className: 'f-check' }, h('input', { type: 'checkbox', defaultChecked: p.checked, disabled: p.disabled, 'aria-label': p.hideLabel ? p.label : undefined, onChange: p.onChange && function (e) { p.onChange(e.target.checked); } }), !p.hideLabel && h('span', null, p.label, p.hint && h('small', null, p.hint))); }
function OptionGroup(p) {
  var n = R.useId(), s = R.useState(p.value), v = s[0];
  return h('fieldset', { className: 'f-opts', disabled: p.disabled }, h('legend', null, p.legend), p.options.map(function (o) {
    return h('label', { key: o.value, className: cx('f-opt', v === o.value && 'on') }, h('input', { type: 'radio', name: n, checked: v === o.value, onChange: function () { s[1](o.value); p.onChange && p.onChange(o.value); } }), h('span', null, h('b', null, o.value), o.hint && h('small', null, o.hint)));
  }));
}
/* links */
function TaskLink(p) {
  var t = p.task;
  return h('a', { className: 'f-task', href: p.href || '#' }, h('span', { className: 'id' }, t.id), h('span', { style: { minWidth: 0 } }, h('span', { className: 't' }, t.title || 'Untitled task'), p.children && h('span', { className: 'm' }, p.children)));
}
var SITE = { notion: 'Notion', linear: 'Linear', github: 'GitHub', gitlab: 'GitLab', server: 'Running app' };
function ExternalLink(p) {
  var name = p.label || SITE[p.site];
  return h('a', { className: 'f-ext', href: p.href || '#', target: '_blank', rel: 'noopener noreferrer', 'aria-label': name + ', opens in a new tab', title: name }, h(Icon, { name: p.site }), !p.compact && h('span', { className: 'w' }, name), h(Icon, { name: 'out', size: 12, className: 'out' }));
}
var CHECKS = { green: ['check', 'ok'], red: ['cross', 'bad'], pending: ['run', 'agent'] };
function PrLink(p) {
  var pr = p.pr, lab = /merge_requests/.test(pr.url || ''), n = (lab ? 'MR !' : 'PR #') + pr.number, st = (pr.state || 'open').toLowerCase(), word = pr.draft ? 'draft' : st !== 'open' ? st : '', c = !word && CHECKS[pr.checks];
  return h('a', { className: 'f-ext', href: pr.url || '#', target: '_blank', rel: 'noopener noreferrer', 'aria-label': n + ' on ' + (lab ? 'GitLab' : 'GitHub') + ', ' + (word || 'open' + (c ? ', checks ' + pr.checks : '')) + ', opens in a new tab' },
    h(Icon, { name: lab ? 'gitlab' : 'github' }), h('span', { className: 'w' }, n), word && h('span', { className: word === 'merged' ? 'f-merged' : 'f-muted' }, word), c && h(Icon, { name: c[0], size: 14, className: 'f-' + c[1] }), h(Icon, { name: 'out', size: 12, className: 'out' }));
}
function TrackerLink(p) { var u = p.task.url || ''; return u ? h(ExternalLink, { site: /linear/.test(u) ? 'linear' : /gitlab/.test(u) ? 'gitlab' : /github/.test(u) ? 'github' : 'notion', href: u, compact: p.compact, label: p.label }) : null; }
/* status */
function Tag(p) { return h('span', { className: cx('f-tag', p.tone ? 'f-' + p.tone : 'f-muted') }, p.icon && h(Icon, { name: p.icon, size: 14 }), p.children); }
function Count(p) { return h('span', { className: cx('f-count', p.you && 'you') }, p.children); }
var STEPS = ['idea', 'planned', 'built', 'reviewed', 'ready', 'done'], cap = function (s) { return s ? s[0].toUpperCase() + s.slice(1) : ''; };
function side(g) { return g.mover === 'person' && g.viewer ? 'you' : g.mover === 'agent' ? 'agent' : 'wait'; }
function who(g) { return g.mover === 'person' ? (g.viewer ? 'You' : g.who || 'Someone') : g.mover === 'agent' ? 'Agent' : g.mover === 'blocked' ? 'Blocked' : ''; }
function Mark(p) { return h('span', { className: cx('f-mark', 'f-' + p.side, p.next && 'next', p.big && 'big'), 'aria-hidden': !p.children || undefined }, p.children); }
function Mover(p) { var g = p.progress; return g.mover ? h('span', { className: 'f-mover f-' + side(g) }, h(Mark, { side: side(g) }), who(g) + (g.move ? ': ' + g.move : '')) : null; }
function stepText(g) { return cap(g.step) + (g.guessed ? '?' : '') + (g.round > 1 ? ', round ' + g.round : '') + (g.part > 1 ? ', part ' + g.part : ''); }
function Steps(p) {
  var g = p.progress, at = STEPS.indexOf(g.step), lab = stepText(g) + ', step ' + (at + 1) + ' of 6';
  if (p.wide) return h('ol', { className: 'f-road', 'aria-label': lab }, STEPS.map(function (s, i) { return h('li', { key: s, className: i < at ? 'past' : i === at ? 'at' : '' }, h('i', { className: i === at ? 'f-' + side(g) : '' }), h('b', null, i === at ? stepText(g) : cap(s)), p.dates && h('small', null, p.dates[i])); }));
  return h('span', { className: 'f-stepbox' }, stepText(g), h('span', { className: 'f-steps f-' + side(g), role: 'img', 'aria-label': lab }, STEPS.map(function (s, i) { return h('i', { key: s, className: i < at ? 'past' : i === at ? 'at' : '' }); })));
}
/* data */
function Table(p) { return h('div', { className: 'f-scroll' }, h('table', { className: 'f-table' }, h('thead', null, h('tr', null, p.columns.map(function (c) { return h('th', { key: c.key, scope: 'col', className: c.num ? 'num' : '' }, c.label); }))), h('tbody', null, p.rows.map(function (r, i) { return h('tr', { key: i }, p.columns.map(function (c) { return h('td', { key: c.key, className: c.num ? 'num' : '' }, r[c.key]); })); })))); }
function Facts(p) { return h('dl', { className: 'f-facts' }, p.rows.map(function (r) { return h('div', { key: r[0] }, h('dt', null, r[0]), h('dd', null, r[1])); })); }
function Fold(p) { return h('details', { className: 'f-fold', open: p.open }, h('summary', null, h(Icon, { name: 'down', size: 14 }), p.summary), p.children); }
function Log(p) { return h('pre', { className: 'f-log', tabIndex: 0, 'aria-label': p.label }, p.text || 'No output yet.'); }
function Notice(p) { return h('div', { className: 'f-notice', role: p.tone === 'bad' ? 'alert' : 'status' }, h(Icon, { name: p.tone === 'bad' ? 'cross' : p.tone === 'ok' ? 'check' : 'run', className: 'f-' + (p.tone || 'muted') }), h('p', null, p.children, p.fix && h('span', { className: 'f-muted' }, ' ' + p.fix)), p.action); }
function EmptyState(p) { return h('div', { className: 'f-empty' }, h('b', null, p.title), p.children, p.action && h('div', null, p.action)); }
/* navigation */
function ProjectSwitcher(p) {
  var ref = R.useRef(null), cur = p.projects.filter(function (x) { return x.id === p.current; })[0], asks = p.projects.some(function (x) { return x.asks && x.id !== p.current; });
  return h('details', { className: 'f-switch', ref: ref, open: p.defaultOpen, onKeyDown: function (e) { if (e.key === 'Escape') { ref.current.open = false; ref.current.firstChild.focus(); } } },
    h('summary', { 'aria-label': 'Project: ' + cur.name + '. Switch project' + (asks ? '. Another project needs you' : '') }, h('b', null, cur.name), h(Icon, { name: 'down', size: 14 }), asks && h('span', { className: 'f-mark f-you', title: 'Another project needs you' })),
    h('div', { className: 'panel' }, p.projects.length > 7 && h(SearchField, { label: 'Find a project' }), h('ul', null, p.projects.map(function (x) {
      var on = x.id === p.current;
      return h('li', { key: x.id }, h('a', { href: x.href || '#', 'aria-current': on ? 'true' : undefined }, h('span', { className: 'tick' }, on && h(Icon, { name: 'check' })), h('span', { className: 'f-grow' }, h('b', null, x.name), h('small', null, x.id)), x.asks ? h(Count, { you: true }, x.asks) : null)); })),
      h('p', { className: 'f-small f-muted' }, 'A yellow number is agents waiting for your answer.')));
}
function PageTabs(p) { return h('nav', { className: 'f-frame f-pages', 'aria-label': 'Pages' }, h('a', { href: '#', 'aria-label': 'f10, home', style: { padding: '0 14px 6px 0' } }, h('span', { className: 'f-brand' }, 'F10')), p.switcher, p.items.map(function (i) { return h('a', { key: i.label, href: i.href || '#', 'aria-current': i.label === p.active ? 'page' : undefined }, i.label, i.count != null && h(Count, { you: i.you }, i.count)); }), p.children); }
function KeyBar(p) { return h('footer', { className: 'f-frame f-keys' }, p.keys.map(function (k) { return h('button', { key: k[0], type: 'button', onClick: k[2] }, h('kbd', null, k[0]), k[1]); }), h('span', { className: 'end' }, p.status)); }
function TabBar(p) { return h('nav', { className: 'f-frame f-tabs', 'aria-label': 'Pages' }, p.items.map(function (i) { return h('a', { key: i.label, href: i.href || '#', 'aria-current': i.label === p.active ? 'page' : undefined }, i.label, i.count != null && h(Count, { you: i.you }, i.count)); })); }
/* widgets */
function moveLine(g) { return !g.mover ? h('span', { className: 'f-muted' }, cap(g.move)) : h('span', { className: 'f-' + side(g) }, side(g) === 'you' ? cap(g.move) : who(g) + ': ' + g.move); }
function TaskRow(p) {
  var t = p.task;
  return h('li', { className: 'f-row' }, h(TaskLink, { task: t.task, href: p.href }, moveLine(t.progress), (t.lines || []).map(function (l) { return h('span', { key: l.text, className: 'f-' + (l.tone || 'muted'), style: { display: 'block' } }, l.text); })), h(Steps, { progress: t.progress }), h('span', { className: 'links' }, t.pr && h(PrLink, { pr: t.pr }), h(TrackerLink, { task: t.task, compact: true })), h('span', { className: 'act' }, p.action), p.onEdit && h(IconButton, { icon: 'more', label: 'Edit ' + t.task.title, onClick: p.onEdit }), p.children);
}
function TaskEdit(p) {
  return h('form', { className: 'f-edit', 'aria-label': 'Edit ' + p.task.title, onSubmit: function (e) { e.preventDefault(); } },
    h('div', { className: 'f-flow' }, h('span', { className: 'f-small f-muted' }, 'Place ' + p.place + ' of ' + p.of), h(Button, { disabled: p.place === 1 }, 'Earlier'), h(Button, { disabled: p.place === p.of }, 'Later')),
    h('div', { className: 'f-cols' }, h(Field, { label: 'Group', defaultValue: p.group }), h(Field, { label: 'Note', defaultValue: p.note, placeholder: 'a risk, an order, a blocker' })),
    h(Fold, { summary: 'Put off', open: p.moving }, h('div', { className: 'f-form' }, h(Field, { label: 'Reason, if any', hint: 'It goes to the top of the candidates.' }), h('div', null, h(Button, { type: 'submit' }, 'Put it off')))),
    h('div', { className: 'f-flow' }, h(Button, { kind: 'quiet' }, 'Back to candidates'), h('span', { style: { flex: 1 } }), h(Button, null, 'Close')));
}
function TaskList(p) {
  var G = [['you', 'Your move'], ['agent', 'With agents'], ['wait', 'Waiting on others']];
  return h('div', { style: { display: 'grid', gap: 22 } }, G.map(function (g) { var rows = p.tasks.filter(function (t) { return side(t.progress) === g[0]; }); return rows.length ? h('section', { key: g[0], className: 'f-group' }, h('h3', null, h(Mark, { side: g[0] }), g[1], h('span', { className: 'f-muted', style: { fontWeight: 400 } }, rows.length)), h('ul', null, rows.map(function (t) { return h(TaskRow, { key: t.task.id, task: t, action: p.action && p.action(t) }); }))) : null; }));
}
function NextTask(p) {
  var t = p.task;
  return h('section', { className: 'f-tabbed', 'aria-label': 'Next' }, h('span', { className: 'tab' }, 'Next: your move'), h('div', { className: 'f-panel' }, 
    h('a', { href: '#' }, h('span', { className: 'f-id' }, t.task.id), h('h2', null, t.task.title), h('span', { className: 'f-muted' }, p.reason)), t.note && h('p', null, t.note),
    h('div', { className: 'f-flow' }, p.children, h('span', { style: { flex: 1 } }), t.size && h('span', { className: 'f-muted f-small' }, t.size), t.pr && h(PrLink, { pr: t.pr }), h(TrackerLink, { task: t.task }))));
}
var SIZES = { S: 'Small', M: 'Medium', L: 'Large', XL: 'Very large' }, PX = { S: 24, M: 34, L: 46, XL: 60 };
function sizeOf(t) { return SIZES[t.size] ? t.size : 'M'; }
function Pop(p) { var t = p.task, g = t.progress; return h('span', { className: 'f-pop', role: 'tooltip' }, h('span', { className: 'f-id' }, t.task.id), h('b', null, t.task.title), h('span', { className: 'f-muted' }, (t.size ? SIZES[t.size] : 'Size not known') + '. ' + who(g) + (g.move ? ': ' + g.move : ''))); }
/* the open tasks as a line: a key per task, sized by the task; small neighbours share a stop */
function MergeRail(p) {
  var stops = [];
  p.tasks.forEach(function (t, i) { var l = stops[stops.length - 1], x = { t: t, n: i + 1 }; if (t.size === 'S' && l && l[0].t.size === 'S') l.push(x); else stops.push([x]); });
  var brief = stops.length > 9, wide = stops.map(function (c) { var z = sizeOf(c[0].t); return c.length > 1 ? (brief ? 1.9 : 1.7) : { S: .85, M: 1.25, L: 1.5, XL: 1.7 }[z]; });
  if (p.done) wide.unshift(.8);
  return h('ol', { className: 'f-line', 'aria-label': 'Merge order', style: { gridTemplateColumns: wide.map(function (w) { return 'minmax(0,' + w + 'fr)'; }).join(' ') } },
    p.done > 0 && h('li', null, h('span', { className: 'rl' }, h('span', { className: 'f-ok', style: { background: 'var(--bg)', paddingRight: 6, zIndex: 1 } }, h(Icon, { name: 'check', size: 18 }))), h('span', { className: 'lb f-muted' }, p.done + ' merged')),
    stops.map(function (c) { return h('li', { key: c[0].t.task.id }, h('span', { className: 'rl' }, c.map(function (x) { var z = PX[sizeOf(x.t)]; return h('a', { key: x.n, href: '#', 'aria-label': x.n + '. ' + x.t.task.id + ' ' + x.t.task.title, className: cx('k f-' + side(x.t.progress), x.t.task.id === p.next && 'nx'), style: { width: z, height: z } }, x.n, h(Pop, { task: x.t })); })),
      c.map(function (x) { var name = x.t.label || x.t.task.title; return c.length > 1 ? h('span', { key: x.n, className: 'lb one' }, h('i', null, x.t.task.id), name) : h('span', { key: x.n, className: 'lb' }, h('i', null, x.t.task.id), h('b', { className: brief || x.t.size === 'S' ? 'short' : 'full' }, brief || x.t.size === 'S' ? name : x.t.task.title)); })); }));
}
/* waves splits the open tasks, in their order, wherever a task has to wait: for one of the wave before it, or because one of them ships alone */
function waves(tasks) {
  var out = [], cur = null;
  tasks.forEach(function (t, i) {
    var x = { t: t, n: i + 1 }, on = cur ? cur.rows.filter(function (r) { return (t.after || []).indexOf(r.t.task.id) >= 0; }) : [];
    if (!cur || on.length || t.alone || cur.alone) { cur = { rows: [], alone: !!t.alone, after: on.map(function (r) { return r.n; }), then: !!(cur && cur.alone) }; out.push(cur); }
    cur.rows.push(x);
  });
  return out;
}
function waveName(w) { return w.alone ? 'Ships alone' : w.after.length ? 'After ' + w.after.join(' and ') : w.rows.length > 1 ? (w.then ? 'Then, together' : 'Can go together') : w.then ? 'Then' : 'First'; }
/* the open tasks as blocks: a wave per step, its tasks stacked, each as tall as it is big */
function DayBlocks(p) {
  var pack = function (rows, tight) { var c = 0, left = 0; rows.forEach(function (x) { var z = sizeOf(x.t), u = z === 'S' ? 2 : z === 'M' ? (tight ? 2 : 3) : 7; if (u > left) { c += z === 'XL' ? 2 : 1; left = 7; } left -= u; if (z === 'XL') left = 0; }); return c; };
  var ws = waves(p.tasks), total = ws.reduce(function (n, w) { return n + pack(w.rows); }, 0), tight = total > 8;
  return h('ol', { className: 'f-waves', 'aria-label': 'Merge order in steps' }, p.done > 0 && h('li', { className: 'done' }, h('span', { className: 'wn' }, 'Merged'), h('span', { className: 'dn f-ok' }, h(Icon, { name: 'check', size: 18 }), h('b', null, p.done))),
    ws.map(function (w) { return h('li', { key: w.rows[0].n, style: { flexGrow: pack(w.rows, tight) } }, h('span', { className: 'wn' }, waveName(w)), h('div', { className: 'f-blocks' }, w.rows.map(function (x) {
      var t = x.t, z = sizeOf(t), one = z === 'S' || (tight && z === 'M'), sd = side(t.progress);
      return h('a', { key: x.n, href: '#', 'aria-label': x.n + '. ' + t.task.id + ' ' + t.task.title, className: cx('blk', sd === 'wait' && 'w', t.task.id === p.next && 'nx', x.n > p.tasks.length * .7 && 'end'), style: { gridRow: 'span ' + (one ? 2 : z === 'M' ? 3 : 7), gridColumn: z === 'XL' ? 'span 2' : undefined } }, h('span', { className: 'hd' }, h('span', { className: 'num f-' + sd }, x.n), t.task.id), h('span', { className: 'tt', style: { WebkitLineClamp: one ? 1 : z === 'M' ? 2 : 6 } }, one ? t.label || t.task.title : t.task.title), h(Pop, { task: t }));
    }))); }));
}
/* ViewOptions is one quiet key that holds every choice of how a page is drawn */
function ViewOptions(p) {
  return h('details', { className: 'f-menu f-view', open: p.defaultOpen, onKeyDown: function (e) { if (e.key === 'Escape') e.currentTarget.open = false; } }, h('summary', { className: 'f-btn' }, 'View', h(Icon, { name: 'down', size: 14 })),
    h('div', { className: 'panel' }, p.groups.map(function (g) { return h('fieldset', { key: g.name }, h('legend', null, g.name), g.options.map(function (o) { return h('label', { key: o.value }, h('input', { type: 'radio', name: 'view-' + g.name + (p.idKey || ''), defaultChecked: o.value === g.value, onChange: function () { g.onChange && g.onChange(o.value); } }), h('span', null, h('b', null, o.value), h('small', null, o.hint))); })); })));
}
function CandidateRow(p) {
  var c = p.candidate;
  return h('li', { className: 'f-row' }, h(Checkbox, { label: 'Select ' + c.task.id, hideLabel: true, checked: p.selected, onChange: p.onSelect }), h(TaskLink, { task: c.task }, c.why && h('span', { className: 'f-muted' }, c.why)), c.priority && h('span', { className: 'f-small' }, cap(c.priority)), h('span', { className: 'links' }, c.pr && h(PrLink, { pr: c.pr }), h(TrackerLink, { task: c.task, compact: true })), p.added ? h(Tag, { tone: 'ok', icon: 'check' }, 'In Now') : h(Button, { onClick: p.onAdd }, 'Add'), h(Menu, { label: 'More for ' + c.task.id, items: [{ label: 'Not a candidate' }] }));
}
function TaskHeader(p) {
  var t = p.task;
  return h('header', { style: { display: 'grid', gap: 14 } }, h('div', null, h('span', { className: 'f-flow' }, h('span', { className: 'f-id' }, t.task.id), h(IconButton, { icon: 'copy', label: 'Copy the id' })), h('h1', { className: 'title-page' }, t.task.title)),
    h('div', { className: 'f-flow' }, h(TrackerLink, { task: t.task }), t.pr && h(PrLink, { pr: t.pr }), t.server && h(ExternalLink, { site: 'server', label: t.server, href: 'http://' + t.server })), h(Steps, { progress: t.progress, wide: true, dates: t.dates }));
}
function SignOff(p) {
  var s = p.signOff;
  if (!s) return h(Button, { kind: 'quiet' }, 'Ask someone to accept it');
  return h('span', { className: 'f-flow' }, s.given ? h(Tag, { tone: 'ok', icon: 'check' }, 'Accepted by ' + s.who) : h(Tag, { tone: s.viewer ? 'you' : null }, s.viewer ? 'You have to accept it' : s.who + ' has to accept it'), h(Button, { kind: s.given ? 'quiet' : '' }, s.given ? 'Take back' : 'Mark accepted'));
}
function Bundle(p) { return h(Fold, { open: p.open, summary: p.members.length + ' tasks ship together' }, h('ul', null, p.members.map(function (m) { return h('li', { key: m.task.id, className: 'f-row' }, h(TaskLink, { task: m.task }), h(Steps, { progress: m.progress }), m.pr && h(PrLink, { pr: m.pr }), h(SignOff, { signOff: m.signOff })); }))); }
function FinishPanel(p) {
  var v = p.preview, red = v.failed && v.failed.length;
  return h('section', { className: 'f-panel' }, h('b', { style: { fontWeight: 600 } }, red ? 'This cannot merge yet' : 'Merge and finish this task?'), h('p', null, red ? 'Its checks failed. Fix them, push, then look again.' : 'Merges the pull request, closes the task, and removes its worktree and branch.'),
    h('div', { className: 'f-flow' }, h(PrLink, { pr: v.pr }), h('span', { className: 'f-id' }, 'at ' + v.head)), red ? h('ul', null, v.failed.map(function (n) { return h('li', { key: n, className: 'f-flow' }, h(Icon, { name: 'cross', className: 'f-bad' }), n); })) : null, v.handoff && h('p', null, h('a', { href: '#', style: { textDecoration: 'underline', textUnderlineOffset: 3 } }, 'Read what is left to do after it lands')),
    h('div', { className: 'f-flow' }, !red && h(Button, { kind: 'primary', size: 'large' }, 'Confirm and merge'), h(Button, { kind: 'quiet', size: 'large' }, 'Cancel')));
}
var VERD = { fix: ['Fixed', 'ok'], skip: ['Skipped', 'muted'], ask: ['Asks you', 'you'], '': ['Open', 'warn'] };
function Findings(p) { return h('ul', { className: 'f-rows' }, p.findings.map(function (f) { var v = VERD[f.verdict || '']; return h('li', { key: f.id }, h('span', { className: 'f-small f-' + v[1], style: { width: 62 } }, v[0]), h('div', { className: 'f-grow', style: { minWidth: 220 } }, h('b', { style: { fontWeight: 600 } }, f.title), h('p', { className: 'f-small f-muted' }, cap(f.severity) + (f.reason ? '. ' + f.reason : ''), f.where && h('span', { className: 'log' }, ' ' + f.where)))); })); }
var JUDGE = { proceed: ['Proceed', 'ok'], 'proceed with changes': ['Proceed with changes', 'warn'], rethink: ['Rethink', 'warn'], stop: ['Stop', 'bad'] };
function Verdict(p) { var v = p.verdict, j = JUDGE[v.verdict]; return h('div', null, h('span', { className: 'f-flow' }, h('b', { className: 'f-' + j[1], style: { fontWeight: 600 } }, j[0]), h('span', { className: 'f-small f-muted' }, 'on the ' + v.judged + (v.done ? ', ' + v.done : ''))), h('p', null, v.reason)); }
function FileList(p) { return h('ul', { className: 'f-rows' }, p.files.map(function (f) { return h('li', { key: f.name }, h(Icon, { name: 'file', size: 16, className: 'f-muted' }), h('a', { href: '#', className: 'f-grow', style: { fontWeight: 600 } }, f.name), h('span', { className: 'f-small f-muted' }, f.note)); })); }
var AG = { blocked: ['Needs you', 'you'], working: ['Working', 'agent'], done: ['Done', 'wait'], idle: ['Idle', 'wait'], unknown: ['No answer', 'wait'] };
function AgentList(p) {
  var s = R.useState(p.selected);
  return h('div', { style: { display: 'grid', gap: 18 } }, ['blocked', 'working', 'done', 'idle'].map(function (k) { var rows = p.agents.filter(function (a) { return a.status === k; }); return rows.length ? h('section', { key: k, className: 'f-group' }, h('h3', null, h(Mark, { side: AG[k][1] }), AG[k][0]), rows.map(function (a) { return h('button', { key: a.name, type: 'button', className: 'f-pick', 'aria-pressed': s[0] === a.name, onClick: function () { s[1](a.name); p.onSelect && p.onSelect(a.name); } }, h('span', { className: 'f-id', style: { minWidth: 62 } }, a.task ? a.task.id : 'main'), h('span', null, h('span', { className: 'row-title', style: { display: 'block' } }, a.task ? a.task.title : 'Main session of ' + a.project), h('span', { className: 'f-small f-muted' }, a.now))); })) : null; }));
}
function AgentPanel(p) {
  var a = p.agent, g = AG[a.status];
  return h('section', { className: 'f-panel' }, h('div', null, h('span', { className: 'f-id' }, a.task.id), h('h2', null, a.task.title), h('p', { className: 'f-' + g[1] }, g[0] + ': ' + a.now)),
    h('ol', { className: 'f-gates', 'aria-label': 'Flow' }, a.gates.map(function (t) { var c = t.state === 'running' ? g[1] : 'wait'; return h('li', { key: t.label }, h('span', { className: 'f-' + (t.state === 'done' ? 'ok' : c), style: { width: 14 } }, t.state === 'done' ? h(Icon, { name: 'check', size: 14 }) : t.state === 'running' ? h(Mark, { side: c }) : null), h('span', { className: cx('f-grow', t.state === 'upcoming' && 'f-muted') }, t.label), h('span', { className: 'f-small f-muted' }, t.note)); })),
    h('form', { className: 'f-send', onSubmit: function (e) { e.preventDefault(); } }, h(Field, { label: 'Message to the ' + a.task.id + ' agent', hideLabel: true, placeholder: 'Tell the ' + a.task.id + ' agent something' }), h(Button, { size: 'large', type: 'submit' }, 'Send')));
}
function AskCard(p) {
  var a = p.ask;
  return h('form', { className: 'f-tabbed', onSubmit: function (e) { e.preventDefault(); } }, h('span', { className: 'tab' }, 'Your answer is needed'), h('div', { className: 'f-panel' }, h('div', { className: 'f-flow' }, h('div', { className: 'f-grow', style: { flexBasis: 280 } }, h(TaskLink, { task: a.task })), h('span', { className: 'f-small f-muted' }, 'Asked ' + a.at)), a.questions.map(function (q) { return q.options ? h(OptionGroup, { key: q.text, legend: q.text, options: q.options, value: q.options[0].value }) : h(Field, { key: q.text, label: q.text, multiline: true }); }), h('div', { className: 'f-flow' }, h(Button, { kind: 'primary', size: 'large', type: 'submit' }, a.questions.length > 1 ? 'Send answers' : 'Send answer'), h('span', { className: 'f-small f-muted' }, 'The agent goes on right after.'))));
}
var SRV = { ready: ['Ready', 'ok', 'check'], starting: ['Starting', 'agent', 'run'], exited: ['Exited', 'bad', 'cross'], stopped: ['Stopped'], gone: ['Gone'], 'not started': ['Not started'] };
function ServerList(p) {
  return h('ul', { className: 'f-rows' }, p.servers.map(function (s) { var t = SRV[s.state], up = s.state === 'ready' || s.state === 'starting'; return h('li', { key: s.service + s.port, style: { alignItems: 'center' } }, h('b', { style: { fontWeight: 600, minWidth: 80 } }, s.service), s.outside ? h(Tag, null, 'Started outside f10') : h(Tag, { tone: t[1], icon: t[2] }, t[0] + (s.state === 'exited' ? ' with ' + s.exitCode : '')), h('span', { className: 'f-grow f-small f-muted' }, s.note), s.url && h(ExternalLink, { site: 'server', label: s.url.replace('http://', ''), href: s.url }),
    !s.outside && h('span', { className: 'f-flow' }, h(Button, null, up ? 'Restart' : 'Start'), up && h(Button, { kind: 'quiet' }, 'Stop'), h(Button, { kind: 'quiet' }, 'Log'))); }));
}
function StartForm(p) {
  return h('form', { className: 'f-form', onSubmit: function (e) { e.preventDefault(); } }, h(Field, { label: 'Tasks', mono: true, defaultValue: p.tasks, placeholder: 'HB-1 HB-2', hint: 'A space runs them side by side. A comma stacks the second on the first. Two hyphens make a range.' }),
    h(OptionGroup, { legend: 'How far should the agents go?', value: 'Ship', options: [{ value: 'Ship', hint: 'Plan, build and run the project\'s flow to its end' }, { value: 'Plan', hint: 'Write the plan and stop before any code' }, { value: 'Discuss', hint: 'Read the task, sum it up and wait for you' }] }),
    h(Fold, { open: p.open, summary: 'Flow, pace and how many at once' }, h('div', { className: 'f-cols' }, h(Select, { label: 'Flow', defaultOpen: p.open, options: [{ value: 'Project default', hint: 'plan, build, review, PR, finish' }, { value: 'local', hint: 'Stops before anything is pushed' }, { value: 'prose', hint: 'For docs: build, cleanup, PR' }] }), h(Select, { label: 'Pace', options: ['Default', 'careful'] }), h(Field, { label: 'At once', type: 'number' }))), h('div', null, h(Button, { kind: 'primary', size: 'large', type: 'submit' }, 'Start')));
}
function StandupPick(p) { return h('form', { className: 'f-form', onSubmit: function (e) { e.preventDefault(); } }, p.sections.map(function (s) { return h('section', { key: s.title }, h('h3', { className: 'title-section', style: { marginBottom: 6 } }, s.title), h('ul', { className: 'f-rows' }, s.tasks.map(function (t) { return h('li', { key: t.task.id }, h(Checkbox, { label: 'Pick ' + t.task.id, hideLabel: true, checked: t.ticked }), h('div', { className: 'f-grow' }, h(TaskLink, { task: t.task }, h('span', { className: 'f-muted' }, t.why)))); }))); }), h('div', null, h(Button, { kind: 'primary', size: 'large', type: 'submit' }, 'Write the report'))); }
function ChangeList(p) { return h('ul', null, p.changes.map(function (c) { return h('li', { key: c.task.id, className: 'f-row' }, h(TaskLink, { task: c.task }, h('span', { className: 'f-muted' }, c.summary)), h('span', { className: 'f-small', style: { flex: 'none', width: 76 } }, c.group), h('span', { className: 'links' }, c.pr && h(PrLink, { pr: c.pr })), h('span', { className: 'f-small f-muted', style: { flex: 'none', width: 92, textAlign: 'right' } }, c.at)); })); }
/* settings */
function Switch(p) { return h('label', { className: 'f-onoff' }, h('input', { type: 'checkbox', role: 'switch', defaultChecked: p.on, disabled: p.disabled, 'aria-label': p.label, onChange: p.onChange && function (e) { p.onChange(e.target.checked); } }), h('span', { className: 'tr', 'aria-hidden': true })); }
function Choices(p) { return h('div', { className: 'f-choices', role: 'group', 'aria-label': p.label }, p.options.map(function (o) { var v = o.value || o; return h('label', { key: v }, h('input', { type: 'checkbox', defaultChecked: p.value.indexOf(v) >= 0, 'aria-label': o.name || v }), h('span', null, v)); }), p.children); }
function SettingRow(p) {
  return h('li', { className: cx('f-set', p.stack && 'stack', p.off && 'off') }, h('div', { className: 'what' }, h('b', null, p.label), p.about && h('span', null, p.about)), h('div', { className: 'ctl' }, p.children, p.error && h('p', { className: 'f-bad f-small' }, p.error)),
    h('div', { className: 'src' }, p.saved ? h(F, null, h('span', { className: 'f-ok f-tag' }, h(Icon, { name: 'check', size: 14 }), 'Saved'), h('button', { type: 'button', className: 'f-link' }, 'Undo')) : p.changed ? h('button', { type: 'button', className: 'f-link', title: 'Back to ' + p.changed }, 'Reset') : p.yours ? h('span', { className: 'f-muted f-small' }, 'Your default') : null), p.confirm && h('div', { className: 'sure' }, p.confirm));
}
function SettingList(p) { return h('section', { className: 'f-setlist' }, p.title && h('h3', null, p.title), p.about && h('p', { className: 'f-muted' }, p.about), h('ul', null, p.children)); }
function SectionNav(p) { return h('nav', { className: 'f-secnav', 'aria-label': 'Settings' }, p.search && h(SearchField, { label: 'Find a setting', value: p.find }), p.groups.map(function (g) { return h('div', { key: g.name }, h('h2', null, g.name), g.items.map(function (i) { return h('a', { key: i.name, href: i.href || '#', 'aria-current': i.name === p.active ? 'page' : undefined }, i.name, i.problem && h('span', { className: 'f-bad', title: 'Has a problem' }, h(Icon, { name: 'cross', size: 14 }))); })); })); }
function FlowEditor(p) {
  var s = R.useState(p.picked), at = s[0], st = p.steps[at];
  return h('div', { className: 'f-flowed' }, h('ol', { className: 'chain', 'aria-label': 'Steps, in order' }, p.steps.map(function (x, i) { return h('li', { key: i }, h('button', { type: 'button', className: 'step', 'aria-pressed': i === at, onClick: function () { s[1](i); } }, h('b', null, x.name), x.note && h('small', null, x.note))); }), h('li', null, h(Button, { kind: 'quiet', icon: 'plus' }, 'Add a step'))),
    st && h('div', { className: 'f-panel' }, h('div', { className: 'f-flow' }, h('div', { className: 'f-grow', style: { flexBasis: 260 } }, h('b', { className: 'title-section' }, st.name), h('p', { className: 'f-muted' }, st.about)), h(Button, { disabled: at === 0 }, 'Earlier'), h(Button, { disabled: at === p.steps.length - 1 }, 'Later'), h(Button, { kind: 'quiet' }, 'Remove')), st.edit));
}
function ModelTable(p) {
  return h('table', { className: 'f-table f-models' }, h('thead', null, h('tr', null, h('th', { scope: 'col' }, 'Step'), h('th', { scope: 'col' }, 'Model'), h('th', { scope: 'col' }, 'Effort'), h('th', null))), h('tbody', null, p.rows.map(function (r) { return h('tr', { key: r.step }, h('th', { scope: 'row' }, h('b', null, r.step), r.about && h('small', null, r.about)), h('td', null, h(Select, { label: 'Model for ' + r.step, hideLabel: true, value: r.model, options: (r.first ? [] : ['Same']).concat(['Opus', 'Sonnet', 'Haiku', 'Fable']) })), h('td', null, h(Select, { label: 'Effort for ' + r.step, hideLabel: true, value: r.effort, options: (r.first ? [] : ['Same']).concat(['Low', 'Medium', 'High', 'Very high', 'Most']) })), h('td', null, r.changed && h('button', { type: 'button', className: 'f-link' }, 'Reset'))); })));
}
window.F10 = { Switch: Switch, Choices: Choices, SettingRow: SettingRow, SettingList: SettingList, SectionNav: SectionNav, FlowEditor: FlowEditor, ModelTable: ModelTable,  Icon: Icon, Button: Button, IconButton: IconButton, Segmented: Segmented, Menu: Menu, Field: Field, Select: Select, SearchField: SearchField, Checkbox: Checkbox, OptionGroup: OptionGroup, TaskLink: TaskLink, ExternalLink: ExternalLink, PrLink: PrLink, Tag: Tag, Count: Count, Mover: Mover, Steps: Steps, Table: Table, Facts: Facts, Fold: Fold, Log: Log, Notice: Notice, EmptyState: EmptyState, ProjectSwitcher: ProjectSwitcher, PageTabs: PageTabs, KeyBar: KeyBar, TabBar: TabBar, TaskRow: TaskRow, TaskEdit: TaskEdit, TaskList: TaskList, NextTask: NextTask, MergeRail: MergeRail, DayBlocks: DayBlocks, ViewOptions: ViewOptions, CandidateRow: CandidateRow, TaskHeader: TaskHeader, Bundle: Bundle, SignOff: SignOff, FinishPanel: FinishPanel, Findings: Findings, Verdict: Verdict, FileList: FileList, AgentList: AgentList, AgentPanel: AgentPanel, AskCard: AskCard, ServerList: ServerList, StartForm: StartForm, StandupPick: StandupPick, ChangeList: ChangeList };
})();
