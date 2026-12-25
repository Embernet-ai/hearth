// One way to open a context menu for every list in Hearth: a right-click with the mouse, a long press with a finger. The menu itself
// is components/ContextMenu.svelte; this is only what opens it. Use it as `use:ctxTrigger={{ open: (pt, ev) => ... }}` on the row.
export interface CtxPoint { x: number; y: number }
export interface CtxOpts {
  open: (pt: CtxPoint, ev: Event) => void;
  // A selector for what inside the row keeps its own behavior (a field you type in). Everything else opens the menu.
  skip?: string;
  // Milliseconds a finger holds before the menu opens.
  hold?: number;
}

const SKIP = 'input, textarea, select, [contenteditable="true"], video, audio';

export function ctxTrigger(node: HTMLElement, opts: CtxOpts) {
  let o = opts;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let at: CtxPoint | null = null;
  let held = false;
  const skip = () => o.skip ?? SKIP;
  const stop = () => { if (timer) { clearTimeout(timer); timer = null; } at = null; };

  function onContext(e: MouseEvent) {
    const t = e.target as HTMLElement | null;
    if (e.shiftKey || (t && t.closest(skip()))) return; // Shift + right-click keeps the browser's own menu
    e.preventDefault();
    held = false;
    o.open({ x: e.clientX, y: e.clientY }, e);
  }
  function down(e: PointerEvent) {
    if (e.pointerType === 'mouse') return;
    const t = e.target as HTMLElement | null;
    if (t && t.closest(skip())) return;
    stop();
    const pt = { x: e.clientX, y: e.clientY };
    at = pt;
    timer = setTimeout(() => { timer = null; held = true; o.open(pt, e); }, o.hold ?? 480);
  }
  function move(e: PointerEvent) { if (at && Math.hypot(e.clientX - at.x, e.clientY - at.y) > 10) stop(); }
  // The click that ends a long press must not also open the row.
  function click(e: MouseEvent) { if (held) { held = false; e.preventDefault(); e.stopPropagation(); } }

  node.addEventListener('contextmenu', onContext);
  node.addEventListener('pointerdown', down);
  node.addEventListener('pointermove', move);
  node.addEventListener('pointerup', stop);
  node.addEventListener('pointercancel', stop);
  node.addEventListener('click', click, true);
  node.style.setProperty('-webkit-touch-callout', 'none');
  return {
    update(n: CtxOpts) { o = n; },
    destroy() {
      stop();
      node.removeEventListener('contextmenu', onContext);
      node.removeEventListener('pointerdown', down);
      node.removeEventListener('pointermove', move);
      node.removeEventListener('pointerup', stop);
      node.removeEventListener('pointercancel', stop);
      node.removeEventListener('click', click, true);
    },
  };
}
