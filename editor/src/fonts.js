// Format, Font: the weight of the type (Thin to Black), a search over the font list, and More fonts, a dialog that lists every family with a preview,
// groups them, and keeps the ones a person picks in their toolbar list. Docs, Format, Font, Weight, More fonts.
import { Mark } from '@tiptap/core'

const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

// the weights a family can take, named as Docs names them
export const WEIGHTS = [[100, 'Thin'], [200, 'Extra light'], [300, 'Light'], [400, 'Regular'], [500, 'Medium'], [600, 'Semi bold'], [700, 'Bold'], [800, 'Extra bold'], [900, 'Black']]
export const cleanWeight = (v) => {
  const n = Math.round(Number(v) / 100) * 100
  return n >= 100 && n <= 900 ? n : 0
}

// weight is a mark of its own, saved with the text so every export can carry it; 400 and 700 are what Bold and normal already mean
export const FontWeight = Mark.create({
  name: 'fontWeight',
  addAttributes() {
    return {
      w: {
        default: 400,
        parseHTML: (e) => cleanWeight(e.getAttribute('data-fw')) || 400,
        renderHTML: (a) => ({ 'data-fw': String(cleanWeight(a.w) || 400) }),
      },
    }
  },
  parseHTML: () => [{ tag: 'span[data-fw]' }],
  renderHTML: ({ HTMLAttributes }) => ['span', { ...HTMLAttributes, style: `font-weight:${cleanWeight(HTMLAttributes['data-fw']) || 400}` }, 0],
  addCommands() {
    return {
      setFontWeight: (w) => ({ commands }) => (cleanWeight(w) ? commands.setMark(this.name, { w: cleanWeight(w) }) : commands.unsetMark(this.name)),
      unsetFontWeight: () => ({ commands }) => commands.unsetMark(this.name),
    }
  },
})

// every family on offer in More fonts, by kind; the ones with a file in the page are the bundled ones and always draw true
export const FONT_KINDS = ['Sans serif', 'Serif', 'Monospace', 'Display', 'Handwriting']
export const MORE_FONTS = [
  ['Arial', 'Sans serif'], ['Verdana', 'Sans serif'], ['Trebuchet MS', 'Sans serif'], ['Tahoma', 'Sans serif'], ['Calibri', 'Sans serif'], ['Helvetica', 'Sans serif'],
  ['Segoe UI', 'Sans serif'], ['Inter', 'Sans serif'], ['Roboto', 'Sans serif'], ['Lato', 'Sans serif'], ['Open Sans', 'Sans serif'], ['Source Sans Pro', 'Sans serif'], ['Noto Sans', 'Sans serif'],
  ['Georgia', 'Serif'], ['Times New Roman', 'Serif'], ['Garamond', 'Serif'], ['Palatino Linotype', 'Serif'], ['Cambria', 'Serif'], ['Book Antiqua', 'Serif'], ['Merriweather', 'Serif'], ['Noto Serif', 'Serif'],
  ['Courier New', 'Monospace'], ['Consolas', 'Monospace'], ['Lucida Console', 'Monospace'], ['Menlo', 'Monospace'], ['DejaVu Sans Mono', 'Monospace'],
  ['Impact', 'Display'], ['Comic Sans MS', 'Display'], ['Copperplate', 'Display'], ['Century Gothic', 'Display'], ['Franklin Gothic Medium', 'Display'],
  ['Brush Script MT', 'Handwriting'], ['Segoe Script', 'Handwriting'], ['Lucida Handwriting', 'Handwriting'], ['Ink Free', 'Handwriting'], ['Bradley Hand', 'Handwriting'],
]
const KEY = 'hearth:myfonts'
export const DEFAULT_FONTS = ['Arial', 'Georgia', 'Times New Roman', 'Courier New', 'Verdana', 'Trebuchet MS', 'Comic Sans MS', 'Impact', 'Inter', 'Roboto', 'Lato', 'Open Sans', 'Merriweather']

// the fonts in the toolbar list: the defaults, then the ones this person added from More fonts, kept in this browser
export function myFonts(store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  let mine = []
  try {
    mine = JSON.parse((s && s.getItem(KEY)) || '[]')
  } catch (_) {
    mine = []
  }
  mine = (Array.isArray(mine) ? mine : []).filter((f) => typeof f === 'string' && MORE_FONTS.some(([n]) => n === f))
  return [...DEFAULT_FONTS, ...mine.filter((f) => !DEFAULT_FONTS.includes(f))]
}
export function saveMyFonts(list, store) {
  const s = store || (typeof localStorage !== 'undefined' ? localStorage : null)
  if (s) s.setItem(KEY, JSON.stringify(list.filter((f) => !DEFAULT_FONTS.includes(f))))
}
// the search: every word typed has to appear in the family name or its kind, in any order
export function searchFonts(q, list) {
  const words = String(q || '').toLowerCase().split(/\s+/).filter(Boolean)
  return list.filter(([n, k]) => words.every((w) => n.toLowerCase().includes(w) || k.toLowerCase().includes(w)))
}

export function installFonts(Session) {
  const P = Session.prototype
  // Format, Font, Weight: the weight of the selected words
  P.setWeight = function (w) {
    const c = this.editor.chain().focus()
    if (w === 400 || !w) c.unsetFontWeight().run()
    else c.setFontWeight(w).run()
  }
  // refresh the toolbar list after a person adds or removes a font
  P.refreshFontList = function () {
    const sel = this.host.querySelector('[data-font]')
    if (!sel) return
    const keep = sel.value
    const all = myFonts()
    const first = sel.options[0]
    sel.textContent = ''
    sel.appendChild(first)
    for (const f of all) sel.appendChild(Object.assign(el('option'), { value: f, textContent: f }))
    sel.value = keep
  }
  // Alt+/ in the font box and Format, Font, Search fonts: type to narrow the list, Enter sets the first match
  P.fontSearch = function () {
    const e = this.editor
    const q = el('input')
    q.type = 'search'
    q.setAttribute('aria-label', 'Search fonts')
    q.placeholder = 'Search fonts'
    q.dataset.f = 'fontsearch'
    const list = el('div', 'rd-fontlist')
    list.setAttribute('role', 'listbox')
    const draw = () => {
      list.textContent = ''
      for (const [n, k] of searchFonts(q.value, MORE_FONTS).slice(0, 12)) {
        const b = el('button', 'rd-fontrow', n)
        b.type = 'button'
        b.style.fontFamily = `"${n}"`
        b.title = k
        b.dataset.font = n
        b.setAttribute('role', 'option')
        b.addEventListener('click', () => {
          e.chain().focus().setFontFamily(n).run()
          b.closest('dialog').close()
        })
        list.appendChild(b)
      }
      if (!list.children.length) list.appendChild(el('p', 'rd-note', 'No font matches'))
    }
    q.addEventListener('input', draw)
    draw()
    const body = el('div', 'rd-fields')
    body.append(q, list)
    this.dialog('Search fonts', body, () => {
      const f = list.querySelector('[data-font]')
      if (f) e.chain().focus().setFontFamily(f.dataset.font).run()
    }, 'Use first match')
    setTimeout(() => q.focus(), 0)
  }
  // Format, Font, More fonts: every family with its kind and a preview, a star puts it in the toolbar list
  P.moreFonts = function () {
    const e = this.editor
    const mine = new Set(myFonts())
    const q = el('input')
    q.type = 'search'
    q.setAttribute('aria-label', 'Search more fonts')
    q.placeholder = 'Search more fonts'
    q.dataset.f = 'morefonts'
    const kind = el('select')
    kind.setAttribute('aria-label', 'Show')
    for (const k of ['All', ...FONT_KINDS]) kind.appendChild(Object.assign(el('option'), { value: k, textContent: k }))
    const list = el('div', 'rd-fontlist rd-fontmore')
    const draw = () => {
      list.textContent = ''
      for (const [n, k] of searchFonts(q.value, MORE_FONTS)) {
        if (kind.value !== 'All' && k !== kind.value) continue
        const row = el('div', 'rd-fontmorerow')
        const use = el('button', 'rd-fontrow', n)
        use.type = 'button'
        use.style.fontFamily = `"${n}"`
        use.dataset.font = n
        use.addEventListener('click', () => {
          e.chain().focus().setFontFamily(n).run()
          use.closest('dialog').close()
        })
        const tag = el('span', 'rd-note', k)
        const star = el('button', 'ghost', DEFAULT_FONTS.includes(n) ? 'In list' : mine.has(n) ? 'Remove from my fonts' : 'Add to my fonts')
        star.type = 'button'
        star.disabled = DEFAULT_FONTS.includes(n)
        star.dataset.add = n
        star.addEventListener('click', () => {
          if (mine.has(n)) mine.delete(n)
          else mine.add(n)
          saveMyFonts([...mine])
          this.refreshFontList()
          draw()
        })
        row.append(use, tag, star)
        list.appendChild(row)
      }
      if (!list.children.length) list.appendChild(el('p', 'rd-note', 'No font matches'))
    }
    q.addEventListener('input', draw)
    kind.addEventListener('change', draw)
    draw()
    const body = el('div', 'rd-fields')
    body.append(q, kind, list)
    this.dialog('More fonts', body, () => {}, 'Done')
    setTimeout(() => q.focus(), 0)
  }
}
