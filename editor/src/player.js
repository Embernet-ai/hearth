// Tools, Audio, the player: a small box that floats over the page while the document is read aloud. It can be dragged anywhere (or moved with the arrow keys),
// keeps its place for next time, and stays on screen when the window is resized. Docs, Listen to this tab, the movable player.
const KEY = 'hearth:player'

// keep the box wholly inside the window
export function clampPos(x, y, w, h, vw, vh) {
  return { x: Math.max(0, Math.min(Math.round(x), Math.max(0, vw - w))), y: Math.max(0, Math.min(Math.round(y), Math.max(0, vh - h))) }
}
export function savedPos(store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  try {
    const v = JSON.parse((s && s.getItem(KEY)) || 'null')
    return v && isFinite(v.x) && isFinite(v.y) ? { x: v.x, y: v.y } : null
  } catch (_) {
    return null
  }
}
export function savePos(p, store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  if (s) s.setItem(KEY, JSON.stringify({ x: p.x, y: p.y }))
}

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

export function installPlayer(Session) {
  // a floating player for a reader: Play or Resume, Pause, Stop, and what it is doing now
  Session.prototype.floatPlayer = function (reader, play) {
    // one player at a time: a new reading replaces the old box
    const old = document.querySelector('.rd-player')
    if (old) old.remove()
    const box = el('div', 'rd-player')
    box.dataset.f = 'listen-player'
    box.setAttribute('role', 'group')
    box.setAttribute('aria-label', 'Audio player')
    const grip = el('button', 'rd-player-grip', 'Move')
    grip.type = 'button'
    grip.title = 'Drag to move the player, or use the arrow keys'
    grip.dataset.f = 'player-grip'
    const status = el('span', 'rd-player-status small', '')
    status.setAttribute('aria-live', 'polite')
    const btn = (label, fn) => {
      const b = el('button', 'ghost small', label)
      b.type = 'button'
      b.addEventListener('click', fn)
      return b
    }
    const close = btn('Close', () => {
      reader.stop()
      box.hidden = true
    })
    box.append(grip, btn('Play', play), btn('Pause', () => reader.pause()), btn('Stop', () => reader.stop()), status, close)
    document.body.appendChild(box)
    const place = (x, y) => {
      const r = box.getBoundingClientRect()
      const p = clampPos(x, y, r.width, r.height, window.innerWidth, window.innerHeight)
      box.style.left = p.x + 'px'
      box.style.top = p.y + 'px'
      box.style.right = 'auto'
      box.style.bottom = 'auto'
      return p
    }
    const start = savedPos()
    const home = () => (start ? place(start.x, start.y) : place(window.innerWidth - 480, window.innerHeight - 150))
    home()
    requestAnimationFrame(home) // once it has its real size
    let drag = null
    grip.addEventListener('pointerdown', (ev) => {
      const r = box.getBoundingClientRect()
      drag = { dx: ev.clientX - r.left, dy: ev.clientY - r.top }
      grip.setPointerCapture && grip.setPointerCapture(ev.pointerId)
      ev.preventDefault()
    })
    grip.addEventListener('pointermove', (ev) => {
      if (drag) place(ev.clientX - drag.dx, ev.clientY - drag.dy)
    })
    const drop = () => {
      if (!drag) return
      drag = null
      const r = box.getBoundingClientRect()
      savePos({ x: r.left, y: r.top })
    }
    grip.addEventListener('pointerup', drop)
    grip.addEventListener('pointercancel', drop)
    grip.addEventListener('keydown', (ev) => {
      const step = ev.shiftKey ? 40 : 10
      const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[ev.key]
      if (!d) return
      ev.preventDefault()
      const r = box.getBoundingClientRect()
      const p = place(r.left + d[0], r.top + d[1])
      savePos(p)
    })
    window.addEventListener('resize', () => {
      const r = box.getBoundingClientRect()
      place(r.left, r.top)
    })
    box.api = {
      show: () => (box.hidden = false),
      state: (s, text) => {
        status.textContent = text || ''
        box.dataset.state = s
      },
    }
    return box.api
  }
}
