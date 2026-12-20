// eSignature in the Documents editor: signature, initials, name, text and date fields a person places in the page, and the panel (Tools, eSignature) that
// names the signers, sends the request, and then shows who has signed, with remind and cancel. While a request waits for signatures, or after the document
// is signed, the page is locked: the server refuses edits, and the editor shows it read-only with a bar that says why.
import { Node } from '@tiptap/core'

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}
const post = (url, body) => fetch(url, { method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))
const json = (url) => fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((r) => r.json().catch(() => ({})).then((j) => ({ status: r.status, json: j })))

export const KINDS = { signature: 'Signature', initials: 'Initials', name: 'Name', text: 'Text', date: 'Date signed' }
const COLORS = ['#1a73e8', '#e37400', '#9334e6', '#188038', '#c5221f', '#00796b', '#ad1457', '#5d4037', '#455a64', '#827717']
const uid = () => 'f' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36).slice(-4)

export const SignField = Node.create({
  name: 'signField',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    const a = (name, d) => ({ default: d, parseHTML: (e) => e.getAttribute('data-' + name) ?? d, renderHTML: (at) => (at[name] != null && at[name] !== '' ? { ['data-' + name]: String(at[name]) } : {}) })
    return { id: a('id', ''), kind: a('kind', 'signature'), signer: a('signer', '1'), hint: a('hint', '') }
  },
  parseHTML: () => [{ tag: 'span[data-signfield]' }],
  renderHTML: ({ node }) => ['span', { 'data-signfield': '', class: 'rd-signfield' }, label(node.attrs)],
  renderMarkdown: (n) => '[' + label(n.attrs) + ']',
  addNodeView() {
    return ({ node, getPos }) => {
      let cur = node
      const dom = document.createElement('span')
      dom.contentEditable = 'false'
      dom.className = 'rd-signfield'
      dom.setAttribute('role', 'button')
      const draw = () => {
        dom.textContent = label(cur.attrs)
        dom.dataset.kind = cur.attrs.kind
        dom.style.setProperty('--sf', COLORS[(Number(cur.attrs.signer) - 1 + 10) % 10])
        dom.title = 'Signature field: click to change who signs it'
      }
      draw()
      dom.addEventListener('click', () => dom.dispatchEvent(new CustomEvent('signfield-edit', { bubbles: true, detail: { pos: getPos(), node: cur } })))
      return {
        dom,
        update: (n) => {
          if (n.type !== cur.type) return false
          cur = n
          draw()
          return true
        },
        stopEvent: () => false,
      }
    }
  },
  addCommands() {
    return { insertSignField: (attrs) => ({ commands }) => commands.insertContent([{ type: this.name, attrs: { id: uid(), ...attrs } }, { type: 'text', text: ' ' }]) }
  },
})

function label(a) {
  const k = KINDS[a.kind] || 'Signature'
  return (a.kind === 'text' && a.hint ? a.hint : k) + ' \u00b7 Signer ' + (a.signer || '1')
}

export function installEsign(Session) {
  const P = Session.prototype

  P.insertSignField = function (kind) {
    if (!this.canEdit || this.esignLocked) return this.setSaved(this.esignLocked ? 'The document is locked for signatures' : 'You cannot edit this document')
    const attrs = { kind, signer: String(this.esignWho || 1) }
    if (kind === 'text') {
      const h = window.prompt('What should the signer fill in? (for example, Job title)', 'Text')
      if (h === null) return
      attrs.hint = h.slice(0, 60)
    }
    this.editor.chain().focus().insertSignField(attrs).run()
  }

  // click a field to change what it is or who signs it
  P.signFieldDialog = function (pos, node) {
    const kind = el('select')
    for (const [k, t] of Object.entries(KINDS)) kind.add(new Option(t, k, false, k === node.attrs.kind))
    const who = el('select')
    for (let i = 1; i <= 10; i++) who.add(new Option('Signer ' + i, String(i), false, String(i) === String(node.attrs.signer)))
    const hint = el('input')
    hint.type = 'text'
    hint.value = node.attrs.hint || ''
    hint.placeholder = 'What to fill in, for a text field'
    hint.setAttribute('aria-label', 'What to fill in')
    const body = el('div', 'rd-fields')
    for (const [t, i] of [['Field', kind], ['Assigned to', who], ['Description (text fields)', hint]]) {
      const l = el('label', 'rd-field')
      l.append(el('span', '', t), i)
      body.appendChild(l)
    }
    const del = el('button', 'ghost small', 'Delete this field')
    del.type = 'button'
    body.appendChild(del)
    del.addEventListener('click', () => {
      this.editor.chain().focus().deleteRange({ from: pos, to: pos + 1 }).run()
      document.querySelector('dialog.rd-dialog[open]')?.close()
    })
    this.dialog('Signature field', body, () => {
      const tr = this.editor.state.tr.setNodeMarkup(pos, undefined, { ...node.attrs, kind: kind.value, signer: who.value, hint: kind.value === 'text' ? hint.value.slice(0, 60) : '' })
      this.editor.view.dispatch(tr)
    })
  }

  P.esignStart = async function () {
    this.host.addEventListener('signfield-edit', (ev) => {
      if (this.canEdit && !this.esignLocked) this.signFieldDialog(ev.detail.pos, ev.detail.node)
    })
    await this.esignRefresh()
  }

  // read the state; lock the page and say why while a request is out or the document is signed
  P.esignRefresh = async function () {
    const r = await json(`/documents/${this.id}/esign.json`)
    this.esignState = r.status === 200 ? r.json : null
    const st = this.esignState
    const req = st && st.request
    const locked = !!(req && (req.status === 'pending' || req.status === 'completed'))
    this.esignLocked = locked
    let bar = this.host.querySelector('.rd-esignbar')
    if (!bar) {
      bar = el('div', 'rd-esignbar')
      bar.setAttribute('role', 'status')
      const body = this.host.querySelector('.rd-body')
      body.parentNode.insertBefore(bar, body)
    }
    bar.textContent = ''
    bar.hidden = true
    if (st && st.mine) {
      bar.hidden = false
      bar.dataset.tone = 'ask'
      bar.append(el('span', '', `${st.mine.requester || 'Someone'} asked you to sign "${st.mine.title}". `))
      const a = el('a', 'button', 'Review and sign')
      a.href = st.mine.link
      bar.appendChild(a)
    } else if (locked) {
      bar.hidden = false
      bar.dataset.tone = req.status === 'completed' ? 'done' : 'wait'
      const waiting = req.signers.filter((g) => g.status !== 'signed').length
      bar.append(el('span', '', req.status === 'completed' ? 'This document is signed and locked.' : `Waiting for ${waiting} of ${req.signers.length} signature${req.signers.length === 1 ? '' : 's'}. The document is locked until everyone has signed or the request is cancelled.`))
      if (st.canRequest) {
        const b = el('button', 'ghost small', req.status === 'completed' ? 'View the signed document' : 'View request')
        b.type = 'button'
        b.addEventListener('click', () => this.esignPanel(true))
        bar.appendChild(b)
      }
    }
    if (this.editor && this.canEdit) this.editor.setEditable(!locked && this.mode !== 'view')
    this.host.dataset.esign = locked ? req.status : ''
    return st
  }

  const fieldsOf = (editor) => {
    const out = []
    editor.state.doc.descendants((n) => {
      if (n.type.name === 'signField') out.push(n.attrs)
    })
    return out
  }

  P.esignPanel = function (forceOpen) {
    const s = this
    const open = () =>
      this.sidePanel('esign', 'eSignature', async (a) => {
        const st = await this.esignRefresh()
        if (!st) return a.appendChild(el('div', 'muted small', 'eSignature is not available on this document.'))
        if (!st.ready) return a.appendChild(el('div', 'muted small', 'eSignature needs this install to have its encryption key set. An admin sets HEARTH_ENCRYPTION_KEY.'))
        const req = st.request
        if (req && req.status === 'pending') return s.esignStatus(a, st)
        if (req && req.status === 'completed') return s.esignStatus(a, st)
        if (req) a.appendChild(el('div', 'muted small', `Last request: ${req.status}.`))
        s.esignForm(a, st)
      })
    const body = this.host.querySelector('.rd-body')
    const a = body && body.querySelector('.rd-side[data-side="esign"]')
    // sidePanel toggles: when asked to show, close first if it is already open
    if (forceOpen && a && !a.hidden) return this.esignRefresh().then(() => this.esignRedraw(a))
    open()
  }

  P.esignRedraw = function (a) {
    const keep = a.firstChild
    a.textContent = ''
    a.appendChild(keep)
    const st = this.esignState
    if (st && st.request && ['pending', 'completed'].includes(st.request.status)) this.esignStatus(a, st)
    else this.esignForm(a, st)
  }

  P.esignForm = function (a, st) {
    const s = this
    if (!st.canRequest) return a.appendChild(el('div', 'muted small', 'Only someone who can edit this document asks for signatures.'))
    const counts = fieldsOf(this.editor)
    const signers = [{ name: '', email: '' }]
    const wrap = el('div', 'rd-esign')
    a.appendChild(wrap)
    wrap.appendChild(el('div', 'muted small', 'Add signers (up to 10), put each one\u2019s fields in the page with Insert, then send. Each signer gets a one-time link; outside signers need no account.'))
    const list = el('div', 'rd-esign-signers')
    const title = el('input')
    title.type = 'text'
    title.setAttribute('aria-label', 'Title of the signed PDF')
    title.dataset.f = 'esign-title'
    const msg = el('textarea')
    msg.rows = 3
    msg.placeholder = 'A message for the signers (optional)'
    msg.setAttribute('aria-label', 'Message')
    msg.dataset.f = 'esign-message'
    const ord = el('input')
    ord.type = 'checkbox'
    ord.dataset.f = 'esign-ordered'
    const rem = el('input')
    rem.type = 'checkbox'
    rem.checked = true
    rem.dataset.f = 'esign-remind'
    const err = el('div', 'rd-esign-err')
    err.setAttribute('role', 'alert')
    const draw = () => {
      list.textContent = ''
      signers.forEach((g, i) => {
        const row = el('div', 'rd-esign-row')
        const dot = el('span', 'rd-esign-dot')
        dot.style.background = COLORS[i]
        dot.title = 'Signer ' + (i + 1)
        const n = el('input')
        n.type = 'text'
        n.placeholder = 'Name'
        n.value = g.name
        n.setAttribute('aria-label', `Signer ${i + 1} name`)
        n.dataset.f = 'esign-name-' + (i + 1)
        n.addEventListener('input', () => (g.name = n.value))
        const e = el('input')
        e.type = 'email'
        e.placeholder = 'email@company.com'
        e.value = g.email
        e.setAttribute('aria-label', `Signer ${i + 1} email`)
        e.dataset.f = 'esign-email-' + (i + 1)
        e.addEventListener('input', () => (g.email = e.value))
        const mine = counts.filter((c) => String(c.signer) === String(i + 1)).length
        const info = el('span', 'muted small', mine ? `${mine} field${mine === 1 ? '' : 's'}` : 'no fields yet')
        const pick = el('button', s.esignWho === i + 1 ? 'small' : 'ghost small', s.esignWho === i + 1 ? 'Placing fields' : 'Place fields')
        pick.type = 'button'
        pick.title = 'The Insert menu puts signature fields for this signer'
        pick.addEventListener('click', () => {
          s.esignWho = i + 1
          draw()
        })
        const x = el('button', 'ghost small', 'Remove')
        x.type = 'button'
        x.disabled = signers.length === 1
        x.addEventListener('click', () => {
          signers.splice(i, 1)
          // the fields of the signers after this one shift down with them
          s.editor.state.doc.descendants((nd, pos) => {
            if (nd.type.name === 'signField') {
              const w = Number(nd.attrs.signer)
              if (w === i + 1) s.editor.view.dispatch(s.editor.state.tr.delete(pos, pos + 1))
            }
          })
          draw()
        })
        const col = el('div', 'rd-esign-col')
        const meta = el('div', 'rd-esign-meta')
        meta.append(info, pick, x)
        col.append(n, e, meta)
        row.append(dot, col)
        list.appendChild(row)
      })
      if (signers.length < 10) {
        const add = el('button', 'ghost small', 'Add a signer')
        add.type = 'button'
        add.addEventListener('click', () => {
          signers.push({ name: '', email: '' })
          draw()
        })
        list.appendChild(add)
      }
      const fb = el('div', 'row rd-esign-fields')
      for (const [k, t] of Object.entries(KINDS)) {
        const b = el('button', 'ghost small', t)
        b.type = 'button'
        b.title = `Insert a ${t.toLowerCase()} field for signer ${s.esignWho || 1} at the cursor`
        b.dataset.kind = k
        b.addEventListener('click', () => {
          s.insertSignField(k)
          draw()
        })
        fb.appendChild(b)
      }
      list.appendChild(el('div', 'muted small', `Insert at the cursor for signer ${s.esignWho || 1}:`))
      list.appendChild(fb)
    }
    s.editor.on('update', () => {
      if (!wrap.isConnected) return
      counts.length = 0
      counts.push(...fieldsOf(s.editor))
    })
    draw()
    const l = (t, i) => {
      const x = el('label', 'rd-field')
      x.append(el('span', '', t), i)
      return x
    }
    const co = el('label', 'rd-field-inline')
    co.append(ord, el('span', '', ' Signers sign in the order listed'))
    const cr = el('label', 'rd-field-inline')
    cr.append(rem, el('span', '', ' Remind signers who have not signed (after 3 days, then every 3 days, up to 9)'))
    const go = el('button', '', 'Request signature')
    go.type = 'button'
    go.dataset.f = 'esign-send'
    go.addEventListener('click', async () => {
      err.textContent = ''
      go.disabled = true
      const r = await post(`/documents/${s.id}/esign`, { title: title.value, message: msg.value, ordered: ord.checked, autoRemind: rem.checked, signers })
      go.disabled = false
      if (r.status !== 200) return (err.textContent = r.json.error || 'The request was not sent')
      s.setSaved('Signature request sent')
      await s.esignRefresh()
      s.esignRedraw(a)
    })
    wrap.append(l('Title of the signed PDF', title), list, l('Message', msg), co, cr, err, go)
  }

  P.esignStatus = function (a, st) {
    const s = this
    const req = st.request
    const wrap = el('div', 'rd-esign')
    a.appendChild(wrap)
    wrap.appendChild(el('b', '', req.title))
    wrap.appendChild(el('div', 'muted small', `${req.status === 'completed' ? 'Signed by everyone' : 'Waiting for signatures'} \u00b7 requested by ${req.requester}${req.ordered ? ' \u00b7 in order' : ''}`))
    const tbl = el('div', 'rd-esign-list')
    for (const g of req.signers) {
      const row = el('div', 'rd-esign-row2')
      row.dataset.status = g.status
      const dot = el('span', 'rd-esign-dot')
      dot.style.background = COLORS[g.pos - 1]
      const col = el('div', 'rd-esign-col')
      row.append(dot, col)
      col.append(el('span', 'rd-esign-who', `${g.name} (${g.email})`), el('span', 'muted small', (g.inside ? 'inside' : 'outside') + ' \u00b7 ' + ({ waiting: 'waiting for their turn', sent: g.viewedAt ? 'opened, not signed' : 'sent', signed: 'signed ' + new Date(g.signedAt).toLocaleString(), declined: 'declined' }[g.status] || g.status)))
      tbl.appendChild(row)
    }
    wrap.appendChild(tbl)
    const row = el('div', 'row')
    if (req.status === 'pending' && st.canRequest) {
      const rm = el('button', 'ghost small', 'Send a reminder')
      rm.type = 'button'
      rm.dataset.f = 'esign-remind-now'
      rm.addEventListener('click', async () => {
        const r = await post(`/documents/${s.id}/esign/${req.id}/remind`, {})
        s.setSaved(r.status === 200 ? (r.json.reminded ? `Reminder sent to ${r.json.reminded}` : 'Reminded a moment ago') : r.json.error || 'Not sent')
        await s.esignRefresh()
        s.esignRedraw(a)
      })
      const cn = el('button', 'ghost small', 'Cancel the request')
      cn.type = 'button'
      cn.dataset.f = 'esign-cancel'
      cn.addEventListener('click', async () => {
        if (!window.confirm('Cancel this request? The signers\u2019 links stop working and the document can be edited again.')) return
        const r = await post(`/documents/${s.id}/esign/${req.id}/cancel`, {})
        s.setSaved(r.status === 200 ? 'Request cancelled' : r.json.error || 'Not cancelled')
        await s.esignRefresh()
        s.esignRedraw(a)
      })
      row.append(rm, cn)
    }
    if (req.status === 'completed') {
      const d = el('a', 'button small', 'Download the signed PDF')
      d.href = st.pdf
      d.dataset.f = 'esign-pdf'
      const v = el('a', 'button ghost small', 'Verify the seal')
      v.href = st.verify
      v.target = '_blank'
      v.rel = 'noopener'
      row.append(d, v)
      wrap.appendChild(el('div', 'muted small', `Sealed with ${req.sealAlg} (post-quantum), key ${req.sealKeyId}. The PDF ends with an audit page: who, when, from where, and the document hash.`))
    }
    wrap.appendChild(row)
    wrap.appendChild(el('b', 'rd-outline-title', 'Audit trail'))
    const log = el('div', 'rd-esign-log')
    for (const e of st.events || []) log.appendChild(el('div', 'small', `${new Date(e.at).toLocaleString()} \u00b7 ${e.kind} \u00b7 ${e.who}${e.ip ? ' \u00b7 ' + e.ip : ''}`))
    wrap.appendChild(log)
  }
}
