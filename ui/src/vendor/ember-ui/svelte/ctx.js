// Svelte action for the one context menu. The menu itself is EnContext in ui-wc.js (import that file once in the app); this only wires a row.
//   <tr use:ctx={{ items: () => [{ id: 'open', label: 'Open' }], onpick: (id, node, path) => {}, title: 'Ticket 42' }}>
// It opens on right-click and on press and hold, flips to the side with room, and is a sheet from the bottom on a phone.
export function ctx(node, opts) {
  let o = opts;
  const off = window.EnContext.attach(node, {
    selector: (t) => (t && node.contains(t) ? node : null),
    items: () => o.items(node),
    onpick: (id, row, path) => o.onpick(id, node, path),
    title: () => (typeof o.title === 'function' ? o.title(node) : o.title || ''),
    skip: o.skip,
    hold: o.hold,
  });
  return { update(n) { o = n; }, destroy: off };
}
