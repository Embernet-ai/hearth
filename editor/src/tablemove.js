// Tables: move a row or a column to a new place, by the grip on its edge or by the buttons. A table with merged cells keeps its rows and columns where
// they are, because moving one would tear a merged cell apart. Docs, Table, Move row up, Move row down, Move column left, Move column right.
import { Plugin, PluginKey } from '@tiptap/pm/state'
import { Decoration, DecorationSet } from '@tiptap/pm/view'
import { Fragment } from '@tiptap/pm/model'
import { Extension } from '@tiptap/core'

const cellTypes = ['tableCell', 'tableHeader']
// a table is plain when every row has the same count of cells and no cell spans more than one
export function isPlain(table) {
  let width = -1
  let ok = true
  table.forEach((row) => {
    if (width < 0) width = row.childCount
    if (row.childCount !== width) ok = false
    row.forEach((c) => {
      if ((c.attrs.colspan || 1) > 1 || (c.attrs.rowspan || 1) > 1) ok = false
    })
  })
  return ok && width > 0
}
const moved = (arr, from, to) => {
  const a = arr.slice()
  const [x] = a.splice(from, 1)
  a.splice(to, 0, x)
  return a
}
// the table with row `from` moved to place `to`; the header row stays first when only the header is a header row
export function moveRowIn(table, from, to) {
  if (!isPlain(table) || from === to || from < 0 || to < 0 || from >= table.childCount || to >= table.childCount) return null
  const rows = []
  table.forEach((r) => rows.push(r))
  return table.copy(Fragment.from(moved(rows, from, to)))
}
export function moveColIn(table, from, to) {
  if (!isPlain(table)) return null
  const n = table.firstChild.childCount
  if (from === to || from < 0 || to < 0 || from >= n || to >= n) return null
  const rows = []
  table.forEach((r) => {
    const cs = []
    r.forEach((c) => cs.push(c))
    rows.push(r.copy(Fragment.from(moved(cs, from, to))))
  })
  return table.copy(Fragment.from(rows))
}
// where the caret is in a table: the table, and the row and column it sits in
export function tablePlace(state) {
  const { $from } = state.selection
  let t = null
  let row = -1
  let col = -1
  for (let d = $from.depth; d > 0; d--) {
    const n = $from.node(d)
    if (cellTypes.includes(n.type.name)) col = $from.index(d - 1)
    if (n.type.name === 'tableRow') row = $from.index(d - 1)
    if (n.type.name === 'table') {
      t = { node: n, pos: $from.before(d) }
      break
    }
  }
  return t && row >= 0 && col >= 0 ? { ...t, row, col } : null
}

// the table around a position, and the row and column that position is in; the position can be anywhere inside the table, even between its rows
export function tableAround(doc, pos) {
  const $p = doc.resolve(Math.max(0, Math.min(pos, doc.content.size)))
  for (let d = $p.depth; d > 0; d--) {
    if ($p.node(d).type.name === 'table') return { node: $p.node(d), pos: $p.before(d), row: 0, col: 0 }
  }
  return null
}

const key = new PluginKey('hearthTableGrips')
export const TableMove = Extension.create({
  name: 'tableMove',
  addCommands() {
    const put = (state, tr, t, next, caret) => {
      tr.replaceWith(t.pos, t.pos + t.node.nodeSize, next)
      // the caret goes with what moved: into the first cell of the moved row, or the moved column's cell in the same row
      let pos = t.pos + 1
      let r = 0
      next.forEach((row, off) => {
        if (r === caret.row) {
          let c = 0
          row.forEach((cell, o2) => {
            if (c === caret.col) pos = t.pos + 1 + off + 1 + o2 + 2
            c++
          })
        }
        r++
      })
      try {
        tr.setSelection(state.selection.constructor.near(tr.doc.resolve(Math.min(pos, tr.doc.content.size))))
      } catch (_) {
        /* the selection stays mapped */
      }
    }
    return {
      // to is a row number, or "up" and "down" for one place; from defaults to the row the caret is in
      // inside is a position in the table to move in (a grip names it); without it the table is the one the caret is in
      moveRow: (to, from, inside) => ({ state, tr, dispatch }) => {
        const t = inside === undefined ? tablePlace(state) : { ...tableAround(state.doc, inside), col: 0 }
        if (!t || !t.node) return false
        const f = from === undefined ? t.row : from
        const dest = to === 'up' ? f - 1 : to === 'down' ? f + 1 : to
        const next = moveRowIn(t.node, f, dest)
        if (!next) return false
        if (dispatch) put(state, tr, t, next, { row: dest, col: t.col })
        return true
      },
      moveColumn: (to, from, inside) => ({ state, tr, dispatch }) => {
        const t = inside === undefined ? tablePlace(state) : { ...tableAround(state.doc, inside), row: 0 }
        if (!t || !t.node) return false
        const f = from === undefined ? t.col : from
        const dest = to === 'left' ? f - 1 : to === 'right' ? f + 1 : to
        const next = moveColIn(t.node, f, dest)
        if (!next) return false
        if (dispatch) put(state, tr, t, next, { row: t.row, col: dest })
        return true
      },
    }
  },
  addProseMirrorPlugins() {
    const ed = this.editor
    return [
      new Plugin({
        key,
        props: {
          decorations(state) {
            if (!ed.isEditable) return null
            const ds = []
            state.doc.descendants((n, pos) => {
              if (n.type.name !== 'table') return true
              if (!isPlain(n)) return false
              n.forEach((row, off, ri) => {
                row.forEach((cell, o2, ci) => {
                  const inside = pos + 1 + off + 1 + o2 + 1
                  if (ci === 0) ds.push(Decoration.widget(inside, () => grip('row', ri), { side: -1, ignoreSelection: true, key: 'rg' + ri + ':' + pos }))
                  if (ri === 0) ds.push(Decoration.widget(inside, () => grip('col', ci), { side: -1, ignoreSelection: true, key: 'cg' + ci + ':' + pos }))
                })
              })
              return false
            })
            return DecorationSet.create(state.doc, ds)
          },
          handleDOMEvents: {
            mousedown(view, ev) {
              const g = ev.target && ev.target.closest && ev.target.closest('.rd-grip')
              if (!g || !view.editable) return false
              ev.preventDefault()
              const kind = g.dataset.kind
              const from = +g.dataset.i
              const table = g.closest('table')
              if (!table) return true
              const units = kind === 'row' ? [...table.rows] : [...table.rows[0].cells]
              const at = (ev2) => {
                const v = kind === 'row' ? ev2.clientY : ev2.clientX
                for (let i = 0; i < units.length; i++) {
                  const r = units[i].getBoundingClientRect()
                  const lo = kind === 'row' ? r.top : r.left
                  const hi = kind === 'row' ? r.bottom : r.right
                  if (v >= lo && v < hi) return i
                }
                const first = units[0].getBoundingClientRect()
                return v < (kind === 'row' ? first.top : first.left) ? 0 : units.length - 1
              }
              const mark = (i) => units.forEach((u, j) => u.classList.toggle('rd-drop', i === j && i !== from))
              const move = (ev2) => mark(at(ev2))
              const up = (ev2) => {
                document.removeEventListener('mousemove', move)
                document.removeEventListener('mouseup', up)
                const dest = at(ev2)
                units.forEach((u) => u.classList.remove('rd-drop'))
                if (dest === from) return
                // the command is told which table, from a position inside it, and which row or column to move
                const inside = view.posAtDOM(table, 0)
                if (kind === 'row') ed.chain().focus().moveRow(dest, from, inside).run()
                else ed.chain().focus().moveColumn(dest, from, inside).run()
              }
              document.addEventListener('mousemove', move)
              document.addEventListener('mouseup', up)
              return true
            },
          },
        },
      }),
    ]
  },
})

function grip(kind, i) {
  const s = document.createElement('span')
  s.className = 'rd-grip rd-grip-' + kind
  s.dataset.kind = kind
  s.dataset.i = String(i)
  s.contentEditable = 'false'
  s.title = kind === 'row' ? 'Drag to move this row' : 'Drag to move this column'
  s.setAttribute('aria-label', s.title)
  s.setAttribute('role', 'button')
  return s
}
