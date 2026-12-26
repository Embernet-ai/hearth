// Version history extras (Docs, File, Version history): a dot on the history button when somebody else changed the document since this person last had it open, and
// Show editors, which colors the selected words by who typed them, rebuilt from the edit log the server keeps.
import { Step } from '@tiptap/pm/transform'

const seenKey = (id) => 'hearth:docseen:' + id
export function readSeen(id, store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  const n = s ? parseInt(s.getItem(seenKey(id)) || '', 10) : NaN
  return isFinite(n) && n > 0 ? n : 0
}
export function writeSeen(id, rev, store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  if (s && rev > 0) s.setItem(seenKey(id), String(rev))
}
// the dot shows when the document has moved on since the last time this person had it open, and they have had it open before
export const unseenChange = (seen, rev) => seen > 0 && rev > seen

// who typed what: replay every logged edit's steps, keeping a list of ranges with the person who put each there. Ranges move with later edits, are cut where text is
// typed over or removed, and the text that was there when the document was first opened as a rich one has no editor.
export function attribute(ops, schema) {
  let ranges = []
  const cut = (from, to) => {
    const next = []
    for (const r of ranges) {
      if (r.to <= from || r.from >= to) next.push(r)
      else {
        if (r.from < from) next.push({ from: r.from, to: from, by: r.by })
        if (r.to > to) next.push({ from: to, to: r.to, by: r.by })
      }
    }
    ranges = next
  }
  for (const op of ops || []) {
    for (const j of (op.op && op.op.steps) || []) {
      let step
      try {
        step = Step.fromJSON(schema, j)
      } catch (_) {
        continue
      }
      const map = step.getMap()
      const added = []
      map.forEach((_a, _b, ns, ne) => ne > ns && added.push([ns, ne]))
      const moved = []
      for (const r of ranges) {
        const from = map.map(r.from, 1)
        const to = map.map(r.to, -1)
        if (to > from) moved.push({ from, to, by: r.by })
        else if (r.to - r.from > 0 && to === from) continue
      }
      ranges = moved
      for (const [ns, ne] of added) {
        cut(ns, ne)
        ranges.push({ from: ns, to: ne, by: op.by })
      }
    }
  }
  return ranges
}
// the people with words in a stretch, and how many characters each typed there
export function editorsIn(ranges, from, to) {
  const out = new Map()
  for (const r of ranges) {
    const a = Math.max(r.from, from)
    const b = Math.min(r.to, to)
    if (b > a) out.set(r.by, (out.get(r.by) || 0) + (b - a))
  }
  return [...out.entries()].map(([by, n]) => ({ by, n })).sort((x, y) => y.n - x.n)
}

export function installEditors(Session) {
  const P = Session.prototype
  const started = P.start
  P.start = async function () {
    await started.call(this)
    if (this.seenDone || !this.id) return
    this.seenDone = true
    const seen = readSeen(this.id)
    const dot = () => {
      for (const a of document.querySelectorAll('a.hc-link[href$="/history"], button[title="Version history"]')) a.classList.toggle('rd-unseen', unseenChange(seen, this.rev))
    }
    dot()
    setTimeout(dot, 1200)
    setTimeout(dot, 4000)
    const save = () => writeSeen(this.id, this.rev)
    window.addEventListener('pagehide', save)
    document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && save())
    save()
  }
  P.showEditors = async function () {
    const e = this.editor
    const { from, to, empty } = e.state.selection
    if (empty) return this.setSaved('Select the words first, then choose Show editors')
    this.setSaved('Finding who typed these words')
    try {
      const r = await fetch(`/collab/${this.id}/ops?since=0`, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((x) => x.json())
      if (!this.people || !this.people.length) await this.loadComments()
      const ranges = attribute(r.ops || [], e.schema)
      const list = editorsIn(ranges, from, to)
      const name = (id) => ((this.people || []).find((p) => p.id === id) || {}).name || 'Someone'
      const body = document.createElement('div')
      body.className = 'rd-fields'
      const total = to - from
      const known = list.reduce((n, x) => n + x.n, 0)
      if (!list.length) {
        const p = document.createElement('p')
        p.textContent = 'These words came with the document when it was first opened for editing, so no editor is recorded for them.'
        body.appendChild(p)
      } else {
        const ul = document.createElement('ul')
        ul.className = 'rd-editors'
        ul.dataset.f = 'editors-list'
        for (const x of list) {
          const li = document.createElement('li')
          li.textContent = name(x.by) + ': ' + x.n + (x.n === 1 ? ' character' : ' characters')
          ul.appendChild(li)
        }
        body.appendChild(ul)
        if (known < total) {
          const p = document.createElement('p')
          p.className = 'muted small'
          p.textContent = total - known + ' of the characters were there before editing began.'
          body.appendChild(p)
        }
      }
      this.dialog('Editors of the selected words', body, () => {}, 'Close')
      this.setSaved('')
    } catch (_) {
      this.setSaved('The edit log could not be read')
    }
  }
}
