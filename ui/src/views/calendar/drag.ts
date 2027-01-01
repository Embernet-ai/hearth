// @ts-nocheck
// Drag to move or stretch an event, and the same with the keyboard. The page draws every event as a button that carries what the change form
// needs (data-title, data-from and the rest); a drag only works out new times and posts the same form the Change box does, so the rules are
// the server's, repeating events included: this event, this and the following ones, or all of them, asked before anything is sent.
//
// Where the person may not change an event it has no data-drag and no handle, so there is nothing to grab. Shift and the arrow keys move a
// focused event a quarter hour or a day, and Alt, Shift and the up and down arrows move its end; what moved is read out for a screen reader.

import { HOUR_PX } from './lib';

const SNAP = 15; // minutes
const DAY = 1440;

// Times are wall clock text in the page's own zone (2026-12-08T10:30). Arithmetic is done on that text through UTC, so a browser in another zone
// or a clock change never moves what the server would not.
const parse = (s: string) => { const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(s); return Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]) / 60000; };
const z = (n: number) => String(n).padStart(2, '0');
const fmt = (min: number) => { const d = new Date(min * 60000); return d.getUTCFullYear() + '-' + z(d.getUTCMonth() + 1) + '-' + z(d.getUTCDate()) + 'T' + z(d.getUTCHours()) + ':' + z(d.getUTCMinutes()); };
const dayOf = (s: string) => s.slice(0, 10);
const say = (t: string) => { let a = document.getElementById('calsr'); if (!a) { a = document.createElement('div'); a.id = 'calsr'; a.className = 'calsr'; a.setAttribute('role', 'status'); a.setAttribute('aria-live', 'polite'); document.body.append(a); } a.textContent = ''; setTimeout(() => (a.textContent = t), 30); };

function askScope(title: string): Promise<string | null> {
  return new Promise((resolve) => {
    const d = document.createElement('dialog');
    d.className = 'dialogpop';
    // the page's own styles for its dialogs belong to the page, so this one carries what it needs
    d.style.cssText = 'width:min(24rem,92vw);padding:1rem 1.2rem;background:var(--panel);color:var(--fg);border:1px solid var(--line-strong);border-radius:12px;box-shadow:0 12px 36px rgba(0,0,0,.4)';
    d.innerHTML = '<h3></h3><fieldset style="border:1px solid var(--line-strong);border-radius:8px;padding:0.5rem 0.8rem;margin-top:0.6rem"><label><input type="radio" name="sc" value="this" checked> This event</label><br><label><input type="radio" name="sc" value="following"> This and following events</label><br><label><input type="radio" name="sc" value="all"> All events</label></fieldset><div style="display:flex;justify-content:flex-end;gap:0.5rem;margin-top:0.8rem"><button type="button" class="ghost" data-no>Cancel</button><button type="button" data-ok>Move</button></div>';
    d.querySelector('h3').textContent = title;
    document.body.append(d);
    const done = (v: string | null) => { d.close(); d.remove(); resolve(v); };
    d.querySelector('[data-no]').addEventListener('click', () => done(null));
    d.querySelector('[data-ok]').addEventListener('click', () => done((d.querySelector('input[name=sc]:checked') as HTMLInputElement).value));
    d.addEventListener('cancel', () => done(null));
    d.showModal();
  });
}

async function send(chip: HTMLElement, from: string, to: string, here: string, scope: string) {
  const body = new URLSearchParams({ title: chip.dataset.t || '', location: chip.dataset.p || '', notes: chip.dataset.n || '', starts: from, ends: to, scope, back: here });
  if (chip.dataset.all) { body.set('all_day', '1'); body.set('starts', from.slice(0, 10)); body.set('ends', to.slice(0, 10)); }
  const r = await fetch('/calendar/' + encodeURIComponent(chip.dataset.drag) + '/edit', { method: 'POST', body, credentials: 'same-origin', redirect: 'follow' });
  if (!r.ok) throw new Error('that is not yours to change');
}

export function installDrag(opts: { here: string }) {
  let drag: any = null, justDragged = false;
  const commit = async (chip: HTMLElement, from: string, to: string) => {
    if (from === chip.dataset.from && to === chip.dataset.to) return;
    let scope = 'this';
    if (chip.dataset.rep) { scope = await askScope('Move "' + (chip.dataset.t || '') + '"'); if (!scope) { location.reload(); return; } }
    try {
      await send(chip, from, to, opts.here, scope);
      // one undo for what can be put back exactly: a single event, or this one of a repeating event
      if (scope === 'this') sessionStorage.setItem('hearth.cal.undo', JSON.stringify({ id: chip.dataset.drag, t: chip.dataset.t, p: chip.dataset.p, n: chip.dataset.n, all: chip.dataset.all || '', from: chip.dataset.from, to: chip.dataset.to, scope }));
      say('Moved ' + (chip.dataset.t || 'the event') + ' to ' + from.replace('T', ', '));
    } catch (e) { say(String(e.message || e)); }
    location.reload();
  };

  const down = (e: PointerEvent) => {
    if (e.button !== 0) return;
    const rz = (e.target as HTMLElement).closest?.('[data-resize]') as HTMLElement | null;
    const chip = (rz ? rz.closest('.tev')?.querySelector('[data-drag]') : (e.target as HTMLElement).closest?.('[data-drag]')) as HTMLElement | null;
    if (!chip) return;
    const start = () => {
      drag = { chip, mode: rz ? 'resize' : 'move', x0: e.clientX, y0: e.clientY, moved: false, pid: e.pointerId, dm: 0, dd: 0,
        cols: Array.from(document.querySelectorAll('.tcol')).map((c: any) => ({ el: c, r: c.getBoundingClientRect(), day: c.dataset.day })),
        cells: Array.from(document.querySelectorAll('td[data-day]')).map((c: any) => ({ el: c, r: c.getBoundingClientRect(), day: c.dataset.day })) };
    };
    if (e.pointerType === 'touch') {
      const tm = setTimeout(start, 400);
      const cancel = () => { clearTimeout(tm); document.removeEventListener('pointerup', cancel); document.removeEventListener('pointermove', mv); };
      const mv = (ev: PointerEvent) => { if (Math.hypot(ev.clientX - e.clientX, ev.clientY - e.clientY) > 8) cancel(); };
      document.addEventListener('pointerup', cancel); document.addEventListener('pointermove', mv);
      return;
    }
    start();
  };
  const move = (e: PointerEvent) => {
    if (!drag || e.pointerId !== drag.pid) return;
    const dx = e.clientX - drag.x0, dy = e.clientY - drag.y0;
    if (!drag.moved && Math.hypot(dx, dy) < 4) return;
    if (!drag.moved) { drag.moved = true; drag.chip.closest('.tev')?.classList.add('dragging'); document.body.style.userSelect = 'none'; }
    const timed = !!document.querySelector('.tgrid') && !drag.chip.dataset.all && dayOf(drag.chip.dataset.from) === dayOf(drag.chip.dataset.to);
    if (timed) {
      drag.dm = Math.round(((dy / HOUR_PX) * 60) / SNAP) * SNAP;
      const col = drag.cols.find((c: any) => e.clientX >= c.r.left && e.clientX < c.r.right), from = drag.cols.find((c: any) => c.day === dayOf(drag.chip.dataset.from));
      drag.dd = drag.mode === 'move' && col ? Math.round((parse(col.day + 'T00:00') - parse(dayOf(drag.chip.dataset.from) + 'T00:00')) / DAY) : 0;
      const box = drag.chip.closest('.tev') as HTMLElement;
      if (box && drag.mode === 'move') box.style.transform = 'translate(' + (col && from ? col.r.left - from.r.left : 0) + 'px,' + (drag.dm / 60) * HOUR_PX + 'px)';
      if (box && drag.mode === 'resize') box.style.height = Math.max(HOUR_PX / 4, ((parse(drag.chip.dataset.to) - parse(drag.chip.dataset.from)) / 60) * HOUR_PX + (drag.dm / 60) * HOUR_PX) + 'px';
    } else {
      const cell = drag.cells.find((c: any) => e.clientX >= c.r.left && e.clientX < c.r.right && e.clientY >= c.r.top && e.clientY < c.r.bottom);
      drag.dd = cell ? Math.round((parse(cell.day + 'T00:00') - parse(dayOf(drag.chip.dataset.from) + 'T00:00')) / DAY) : 0;
      drag.dm = 0;
      document.querySelectorAll('.drop').forEach((x) => x.classList.remove('drop'));
      cell?.el.classList.add('drop');
    }
  };
  const up = (e: PointerEvent) => {
    if (!drag || e.pointerId !== drag.pid) return;
    const d = drag; drag = null;
    document.body.style.userSelect = '';
    document.querySelectorAll('.drop, .dragging').forEach((x) => x.classList.remove('drop', 'dragging'));
    if (!d.moved) return;
    justDragged = true; setTimeout(() => (justDragged = false), 60);
    const box = d.chip.closest('.tev') as HTMLElement; if (box) box.style.transform = '';
    let a = parse(d.chip.dataset.from), b = parse(d.chip.dataset.to);
    if (d.mode === 'resize') { b += d.dm; if (b <= a) b = a + SNAP; }
    else { a += d.dd * DAY + d.dm; b += d.dd * DAY + d.dm; }
    commit(d.chip, fmt(a), fmt(b));
  };
  // a drag must not open the event's box
  const click = (e: MouseEvent) => { if (justDragged) { e.preventDefault(); e.stopPropagation(); } };
  const key = (e: KeyboardEvent) => {
    if (!e.shiftKey || e.ctrlKey || e.metaKey) return;
    const chip = (e.target as HTMLElement).closest?.('[data-drag]') as HTMLElement | null;
    if (!chip) return;
    let a = parse(chip.dataset.from), b = parse(chip.dataset.to);
    const k = e.key, all = !!chip.dataset.all;
    if (e.altKey && (k === 'ArrowUp' || k === 'ArrowDown') && !all) { b += (k === 'ArrowDown' ? 1 : -1) * SNAP; if (b <= a) return; }
    else if (!e.altKey && (k === 'ArrowUp' || k === 'ArrowDown') && !all) { const d = (k === 'ArrowDown' ? 1 : -1) * SNAP; a += d; b += d; }
    else if (!e.altKey && (k === 'ArrowLeft' || k === 'ArrowRight')) { const d = (k === 'ArrowRight' ? 1 : -1) * DAY; a += d; b += d; }
    else return;
    e.preventDefault();
    commit(chip, fmt(a), fmt(b));
  };

  // after a move, one line says what happened and offers to put it back
  const undo = sessionStorage.getItem('hearth.cal.undo');
  if (undo) {
    sessionStorage.removeItem('hearth.cal.undo');
    try {
      const u = JSON.parse(undo);
      const bar = document.createElement('div');
      bar.setAttribute('role', 'status');
      bar.style.cssText = 'position:fixed;left:50%;bottom:1.2rem;transform:translateX(-50%);z-index:60;background:var(--panel);color:var(--fg);border:1px solid var(--line-strong);border-radius:10px;padding:0.6rem 1rem;box-shadow:0 8px 24px rgba(0,0,0,.35);display:flex;gap:1rem;align-items:center';
      bar.innerHTML = '<span></span><button type="button">Undo</button>';
      bar.querySelector('span').textContent = 'Moved "' + u.t + '"';
      bar.querySelector('button').addEventListener('click', async () => {
        const chip = document.createElement('button');
        Object.assign(chip.dataset, { drag: u.id, t: u.t || '', p: u.p || '', n: u.n || '' });
        if (u.all) chip.dataset.all = '1';
        try { await send(chip, u.from, u.to, opts.here, u.scope); } catch (e) { /* the next load shows what is there */ }
        location.reload();
      });
      document.body.append(bar);
      setTimeout(() => bar.remove(), 12000);
    } catch (e) { /* a note that cannot be read is dropped */ }
  }

  document.addEventListener('pointerdown', down, true);
  document.addEventListener('pointermove', move, true);
  document.addEventListener('pointerup', up, true);
  document.addEventListener('click', click, true);
  document.addEventListener('keydown', key, true);
  return () => {
    document.removeEventListener('pointerdown', down, true);
    document.removeEventListener('pointermove', move, true);
    document.removeEventListener('pointerup', up, true);
    document.removeEventListener('click', click, true);
    document.removeEventListener('keydown', key, true);
  };
}
