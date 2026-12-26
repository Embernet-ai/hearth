// The comments panel, beyond threads (Docs, Comments): action items and a count of what is open with a jump to the first, an action suggested from a name in the text,
// quick replies, and a notice when somebody who is named or assigned is out of the office. Everything here reads the threads the panel already has.
import { suggestions } from './suggest.js'

// the people a text names with @, longest names first so "Ann Lee" is not read as "Ann"
export function mentionedPeople(text, people) {
  const out = []
  let t = String(text || '')
  for (const p of [...(people || [])].sort((a, b) => b.name.length - a.name.length)) {
    const i = t.toLowerCase().indexOf('@' + p.name.toLowerCase())
    if (i < 0) continue
    const after = t[i + 1 + p.name.length]
    if (after && /[\p{L}\p{N}]/u.test(after)) continue
    // the words are used up, so a shorter name inside them ("Ann" in "Ann Lee") does not match again
    t = t.slice(0, i) + ' '.repeat(1 + p.name.length) + t.slice(i + 1 + p.name.length)
    if (!out.some((o) => o.id === p.id)) out.push(p)
  }
  return out
}

// what a thread asks: the person its first words name, when nobody is assigned yet and the thread is open and the named one did not write it
export function suggestedAssignee(c, people) {
  if (!c || c.resolved_at || c.assignee_id) return null
  return mentionedPeople(c.body, people).find((p) => p.id !== c.author_id) || null
}

// the counts the panel shows: open action items (assigned, not resolved), how many are the reader's, and the open suggestions in the text
export function actionSummary(threads, me, suggestionCount) {
  const roots = (threads || []).filter((c) => !c.parent_id && c.anchor_kind === 'doc' && !c.resolved_at)
  const items = roots.filter((c) => c.assignee_id)
  return { items: items.length, mine: items.filter((c) => c.assignee_id === me).length, suggestions: suggestionCount || 0, first: items[0] ? items[0].id : null }
}

// three short replies for the last words in a thread: a question gets answers, a request gets a promise, news gets thanks
export function smartReplies(text) {
  const t = String(text || '').trim().toLowerCase()
  if (!t) return []
  if (/thank|thanks|appreciate/.test(t)) return ['You are welcome', 'Anytime', 'Glad it helped']
  if (/\?\s*$/.test(t) || /^(can|could|would|will|do|does|did|is|are|should|have|has)\b/.test(t)) return ['Yes', 'No', 'Let me check']
  if (/\b(fixed|done|updated|changed|resolved|added|removed|finished)\b/.test(t)) return ['Thanks, looks good', 'Confirmed', 'Great, thanks']
  if (/\b(please|need|needs|todo|should|must|make sure|update|fix|add|remove|check)\b/.test(t)) return ['Done', 'On it', 'I will take a look']
  return ['Thanks', 'Got it', 'Will do']
}

const day = (iso) => {
  const d = new Date(iso + 'T00:00:00Z')
  return isNaN(d) ? iso : d.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric', timeZone: 'UTC' })
}
// the notice for people who are away: "Ben is out of the office until Mon, Dec 29"
export function awayNotice(ids, people, away) {
  const lines = []
  for (const id of ids || []) {
    if (!away || !away[id]) continue
    const p = (people || []).find((x) => x.id === id)
    if (p) lines.push(p.name + ' is out of the office until ' + day(away[id]))
  }
  return lines.join('. ')
}

// The words of a document as JSON, ready for a copy. Without the notes the copy has no comment marks and no suggestions: what was suggested to add is left out and
// what was suggested to delete stays. With them every comment mark gets a new id (the copy's own threads), given back so the threads can be made.
export function copyDoc(json, withNotes, newId) {
  const marks = new Map()
  const walk = (n) => {
    if (!n || typeof n !== 'object') return n
    if (Array.isArray(n.content)) {
      const next = []
      for (const c of n.content) {
        if (c.type === 'text' && c.marks && !withNotes && c.marks.some((m) => m.type === 'suggestInsert')) continue
        const w = walk(c)
        if (w) next.push(w)
      }
      n = { ...n, content: next }
    }
    if (n.type === 'text' && n.marks) {
      const ms = []
      for (const m of n.marks) {
        if (m.type === 'comment') {
          if (!withNotes) continue
          const old = m.attrs && m.attrs.id
          if (!marks.has(old)) marks.set(old, newId())
          ms.push({ ...m, attrs: { ...m.attrs, id: marks.get(old) } })
        } else if (m.type === 'suggestDelete' && !withNotes) continue
        else ms.push(m)
      }
      n = { ...n, marks: ms.length ? ms : undefined }
      if (!n.marks) delete n.marks
    }
    return n
  }
  return { doc: walk(json), marks }
}

export function installCommentX(Session) {
  const P = Session.prototype
  const drawn = P.drawComments
  P.drawComments = function () {
    drawn.call(this)
    try {
      this.decorateComments()
    } catch (e) {
      /* the plain panel stays */
    }
  }
  P.decorateComments = function () {
    const el = this.host.querySelector('.rd-comments')
    if (!el) return
    const mk = (tag, cls, text) => {
      const n = document.createElement(tag)
      if (cls) n.className = cls
      if (text !== undefined) n.textContent = text
      return n
    }
    const small = (label, fn) => {
      const b = mk('button', 'ghost small', label)
      b.type = 'button'
      b.addEventListener('click', fn)
      return b
    }
    const people = this.people || []
    const away = this.away || {}
    // the count, with a jump to the first of each
    const sug = suggestions(this.editor.state.doc)
    const sum = actionSummary(this.threads, this.me, sug.length)
    if (sum.items || sum.suggestions) {
      const bar = mk('div', 'rd-csummary small')
      bar.dataset.f = 'comment-summary'
      bar.appendChild(mk('span', '', sum.items + (sum.items === 1 ? ' open action item' : ' open action items') + (sum.mine ? ' (' + sum.mine + ' yours)' : '') + ', ' + sum.suggestions + (sum.suggestions === 1 ? ' open suggestion' : ' open suggestions') + ' '))
      if (sum.first) {
        bar.appendChild(small('Go to the first action item', () => {
          const t = el.querySelector(`.rd-thread[data-thread="${sum.first}"]`)
          if (t) { t.classList.remove('rd-thread-min'); t.scrollIntoView({ block: 'center', behavior: 'smooth' }); t.focus() }
          const c = this.threads.find((x) => x.id === sum.first)
          const m = c && c.anchor && this.host.querySelector(`.rd-comment[data-comment="${c.anchor.mark}"]`)
          if (m) m.scrollIntoView({ block: 'center', behavior: 'smooth' })
        }))
      }
      if (sug.length) {
        bar.appendChild(small('Go to the first suggestion', () => {
          const r = sug[0].ranges[0]
          this.editor.chain().focus().setTextSelection({ from: r.from, to: r.to }).scrollIntoView().run()
        }))
      }
      const title = el.querySelector('.rd-outline-title')
      if (title && title.nextSibling) el.insertBefore(bar, title.nextSibling)
      else el.appendChild(bar)
    }
    // inside each thread: a suggested action, quick replies, and who is away
    for (const t of el.querySelectorAll('.rd-thread[data-thread]')) {
      const c = (this.threads || []).find((x) => x.id === t.dataset.thread)
      if (!c) continue
      const all = [c, ...this.threads.filter((x) => x.parent_id === c.id)]
      const last = all[all.length - 1]
      const reply = t.querySelector('input[aria-label="Reply"]')
      const sa = this.canEdit ? suggestedAssignee(c, people) : null
      if (sa && reply) {
        const row = mk('div', 'rd-suggested small')
        row.dataset.f = 'suggested-action'
        row.appendChild(mk('span', '', 'Suggested action item: '))
        row.appendChild(small('Assign to ' + sa.name, () => this.actOn(c.id, { do: 'assign', assignee_id: sa.id })))
        t.insertBefore(row, reply)
      }
      const named = [c.assignee_id, ...all.flatMap((x) => mentionedPeople(x.body, people).map((p) => p.id))].filter(Boolean)
      const note = awayNotice([...new Set(named)], people, away)
      if (note) {
        const n = mk('div', 'rd-away small', note)
        n.dataset.f = 'away-notice'
        n.setAttribute('role', 'status')
        t.insertBefore(n, t.querySelector('.rd-msg') ? t.querySelector('.rd-msg').nextSibling : t.firstChild)
      }
      if (reply) {
        const chips = smartReplies(last.body)
        if (chips.length) {
          const row = mk('div', 'rd-quick small')
          row.dataset.f = 'quick-replies'
          for (const text of chips) {
            row.appendChild(small(text, () => {
              fetch(`/comments/${this.id}`, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify({ parent_id: c.id, body: text }) }).then(() => this.loadComments())
            }))
          }
          t.insertBefore(row, reply)
        }
      }
    }
    // typing a name of somebody who is away, in a reply or a new comment, says so under the box; so does choosing them to assign
    const watch = (box) => {
      if (!box || box.dataset.awayWatch) return
      box.dataset.awayWatch = '1'
      const n = mk('div', 'rd-away small')
      n.hidden = true
      n.setAttribute('role', 'status')
      box.after(n)
      const upd = () => {
        const msg = awayNotice(mentionedPeople(box.value, people).map((p) => p.id), people, away)
        n.hidden = !msg
        n.textContent = msg
      }
      box.addEventListener('input', upd)
      upd()
    }
    for (const b of el.querySelectorAll('input[aria-label="Reply"], textarea[aria-label="Comment"]')) watch(b)
    for (const s of el.querySelectorAll('select[aria-label="Assign to"]')) {
      s.addEventListener('change', () => {
        const msg = awayNotice([s.value], people, away)
        if (msg) this.setSaved(msg)
      })
    }
  }

  // File, Make a copy: when the document has comments or suggestions the person chooses whether they come along
  P.makeCopy = function () {
    const has = (this.threads || []).some((c) => !c.parent_id) || suggestions(this.editor.state.doc).length > 0
    if (!has) return this.copyDocument(false)
    const body = document.createElement('div')
    body.className = 'rd-fields'
    const l = document.createElement('label')
    l.className = 'rd-field'
    const box = document.createElement('input')
    box.type = 'checkbox'
    box.dataset.f = 'copy-notes'
    const t = document.createElement('span')
    t.textContent = 'Copy comments and suggestions'
    l.append(box, t)
    const note = document.createElement('p')
    note.className = 'muted small'
    note.textContent = 'Comments keep their words, replies, assignments and whether they are resolved, under your name with the writer named in the text. Suggestions stay open in the copy.'
    body.append(l, note)
    this.dialog('Make a copy', body, () => this.copyDocument(box.checked), 'Make a copy')
  }
  P.copyDocument = async function (withNotes) {
    this.setSaved('Making a copy')
    const json = (url, data) => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(data) }).then(async (r) => ({ status: r.status, json: await r.json().catch(() => ({})) }))
    try {
      const made = copyDoc(this.editor.state.doc.toJSON(), withNotes, () => (crypto.randomUUID && crypto.randomUUID()) || 'c' + Date.now().toString(36) + Math.random().toString(36).slice(2))
      const r = await fetch('/documents', { method: 'POST', credentials: 'same-origin', body: new URLSearchParams({ kind: 'doc', title: 'Copy of ' + (this.title || 'Untitled'), body: 'x' }) })
      const nid = (/\/(?:documents|write)\/([0-9a-f-]{36})/.exec(r.url) || [])[1]
      if (!nid) throw new Error('no copy')
      const o = await fetch(`/collab/${nid}/open`, { credentials: 'same-origin' }).then((x) => x.json())
      const c = await json(`/collab/${nid}/convert`, { body: made.doc, version: o.version })
      if (c.status !== 200) throw new Error('not saved')
      if (withNotes) {
        for (const root of (this.threads || []).filter((x) => !x.parent_id && x.anchor_kind === 'doc')) {
          const mark = made.marks.get(root.anchor && root.anchor.mark)
          if (!mark) continue
          const by = (x) => (x.author_name ? x.author_name + ': ' : '') + x.body
          const nr = await json(`/comments/${nid}`, { anchor_kind: 'doc', anchor: { mark, quote: (root.anchor && root.anchor.quote) || '' }, body: by(root), assignee_id: root.assignee_id || '' })
          if (nr.status !== 200) continue
          for (const rep of (this.threads || []).filter((x) => x.parent_id === root.id)) await json(`/comments/${nid}`, { parent_id: nr.json.id, body: by(rep) })
          if (root.resolved_at) await json(`/comments/${nid}/${nr.json.id}`, { do: 'resolve' })
        }
      }
      window.location.href = '/write/' + nid
    } catch (e) {
      this.setSaved('The copy could not be made')
    }
  }
}
