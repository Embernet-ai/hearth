// One placement for every popover in Hearth: opens on the side of its button that has room, never cut off by the window or a
// scrolling box around it, kept inside left and right. Use it as `use:anchored={{ prefer: 'below', align: 'end' }}` on the panel.
import { placePicker, type Align } from './pickerplace';

export interface AnchoredOpts {
  prefer?: 'above' | 'below';
  align?: Align;
  anchor?: (panel: HTMLElement) => Element | null; // the button; the panel's parent when not given
  height?: number; // a panel with a set height (the emoji picker); others are as tall as their content, up to the room
  width?: number;
  sheet?: boolean; // a phone shows it as a sheet from the bottom, styled in CSS, so nothing is placed there
  off?: boolean; // an inline panel that sits in the page keeps its CSS, nothing is placed
  key?: unknown; // changes when the panel is shown again, so it is placed again
}

export function anchored(node: HTMLElement, opts: AnchoredOpts = {}) {
  let o = opts;
  function place() {
    const btn = o.anchor ? o.anchor(node) : node.parentElement;
    if (!btn) return;
    if (o.off) { node.removeAttribute('style'); return; }
    if (o.sheet && window.matchMedia('(max-width: 800px)').matches) { node.removeAttribute('style'); return; }
    node.style.cssText = 'position:fixed;top:0;left:0;right:auto;bottom:auto;max-height:none;visibility:hidden';
    if (o.width) node.style.width = o.width + 'px';
    if (o.height) node.style.height = o.height + 'px';
    const w = o.width ?? node.offsetWidth, h = o.height ?? node.offsetHeight;
    if (!w || !h) { node.removeAttribute('style'); return; } // hidden panel: placed when it is shown
    const prefer = o.prefer ?? 'above';
    const p = placePicker(btn.getBoundingClientRect(), window.innerWidth, window.innerHeight, prefer, { w, h }, o.align ?? (prefer === 'below' ? 'end' : 'start'));
    node.style.cssText = `position:fixed;right:auto;bottom:auto;top:${p.top}px;left:${p.left}px;${o.width ? `width:${p.width}px;` : ''}${o.height ? `height:${p.height}px;` : `max-height:${p.height}px;overflow-y:auto;`}`;
  }
  const again = () => place();
  const box = node.closest('details');
  box?.addEventListener('toggle', again);
  place();
  window.addEventListener('resize', again);
  document.addEventListener('scroll', again, true);
  return {
    update(n: AnchoredOpts) { o = n; place(); },
    destroy() {
      box?.removeEventListener('toggle', again); window.removeEventListener('resize', again); document.removeEventListener('scroll', again, true); },
  };
}
