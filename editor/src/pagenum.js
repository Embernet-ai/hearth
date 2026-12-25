// Insert, Page numbers and Page count: where the number goes (header or footer, left, center or right), whether the first page shows it, and
// whether it reads "3" or "Page 3 of 12". The words already in a header or footer stay; only the number moves. Docs, Insert, Page numbers.
const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}
const field = (label, input) => {
  const l = el('label', 'rd-field')
  l.append(el('span', '', label), input)
  return l
}
const sel = (opts, v, f) => {
  const x = el('select')
  for (const [k, t] of opts) x.appendChild(Object.assign(el('option'), { value: k, textContent: t }))
  x.value = v
  x.dataset.f = f
  return x
}
const box = (on, f) => {
  const x = Object.assign(el('input'), { type: 'checkbox', checked: !!on })
  x.dataset.f = f
  return x
}

// a header or footer line without its page number or count
export const withoutNumber = (t) => String(t || '').replace(/Page\s*\{page\}\s*of\s*\{pages\}|\{page\}|\{pages\}/gi, '').replace(/\s{2,}/g, ' ').trim()
const hasNumber = (t) => /\{page\}|\{pages\}/i.test(t || '')

export function installPageNumbers(Session) {
  const P = Session.prototype

  P.pageNumbersDialog = function () {
    const p = this.page()
    const at = hasNumber(p.footer.text) ? 'footer' : hasNumber(p.header.text) ? 'header' : 'footer'
    const cur = p[at]
    const pos = sel([['header', 'Header'], ['footer', 'Footer']], at, 'position')
    const al = sel([['left', 'Left'], ['center', 'Center'], ['right', 'Right']], hasNumber(cur.text) ? cur.align : at === 'header' ? 'right' : 'center', 'align')
    const first = box(!cur.diffFirst || hasNumber(cur.first), 'first')
    const count = box(/Page\s*\{page\}\s*of\s*\{pages\}/i.test(cur.text), 'count')
    const body = el('div', 'rd-fields')
    body.append(field('Position', pos), field('Alignment', al), field('Show on the first page', first), field('Show the page count, as Page 2 of 12', count))
    this.dialog('Page numbers', body, () => this.setPageNumber({ kind: pos.value, align: al.value, first: first.checked, count: count.checked }))
  }

  // put the number where it was asked for, and take it away from the other bar
  P.setPageNumber = function ({ kind, align, first, count }) {
    const p = this.page()
    const other = kind === 'header' ? 'footer' : 'header'
    const word = count ? 'Page {page} of {pages}' : '{page}'
    const join = (t) => (t ? t + '  ' : '') + word
    const base = withoutNumber(p[kind].text)
    const out = { [kind]: { text: join(base), align, off: false, diffFirst: p[kind].diffFirst, first: p[kind].first }, [other]: { text: withoutNumber(p[other].text), first: withoutNumber(p[other].first), even: withoutNumber(p[other].even) } }
    if (!first) {
      out[kind].diffFirst = true
      out[kind].first = withoutNumber(p[kind].first || base)
    } else if (p[kind].diffFirst && !hasNumber(p[kind].first)) {
      out[kind].first = join(withoutNumber(p[kind].first))
    }
    if (p[kind].oddEven) out[kind].even = join(withoutNumber(p[kind].even))
    this.setPage(out)
  }

  P.removePageNumbers = function () {
    const p = this.page()
    const out = {}
    for (const k of ['header', 'footer']) out[k] = { text: withoutNumber(p[k].text), first: withoutNumber(p[k].first), even: withoutNumber(p[k].even) }
    this.setPage(out)
  }

  // Insert, Page count: the number of pages, as a word in the footer, ahead of whatever is there
  P.insertPageCount = function () {
    const p = this.page()
    const b = p.footer
    if (/\{pages\}/i.test(b.text)) return
    this.setPage({ footer: { text: (b.text ? b.text + '  ' : '') + '{pages} pages', off: false } })
  }

  // Format, Headers and footers: remove one, and Insert brings it back
  P.setBarShown = function (kind, shown) {
    this.setPage({ [kind]: { off: !shown } })
  }
}
