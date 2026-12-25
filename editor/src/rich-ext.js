import StarterKit from '@tiptap/starter-kit'
import { TaskList, TaskItem, OrderedList } from '@tiptap/extension-list'
import { Table, TableRow, TableHeader, TableCell } from '@tiptap/extension-table'
import { TextStyle, Color, FontFamily, FontSize } from '@tiptap/extension-text-style'
import Highlight from '@tiptap/extension-highlight'
import { Mark } from '@tiptap/core'

// Small caps (Format > Text, no shortcut: Ctrl+Shift+K is input tools, as in Google Docs): lower case letters drawn as smaller capitals, saved as a mark so every export can carry it.
export const SmallCaps = Mark.create({
  name: 'smallCaps',
  parseHTML: () => [{ tag: 'span[data-small-caps]' }, { style: 'font-variant-caps', getAttrs: (v) => (v === 'small-caps' ? {} : false) }, { style: 'font-variant', getAttrs: (v) => (v === 'small-caps' ? {} : false) }],
  renderHTML: () => ['span', { 'data-small-caps': '', style: 'font-variant-caps:small-caps' }, 0],
  addCommands() {
    return { toggleSmallCaps: () => ({ commands }) => commands.toggleMark(this.name) }
  },
})
// Letter spacing in points, from -3 to 20, saved as a mark so every export can carry it (Docs, Format, Text, Letter spacing).
export const LetterSpacing = Mark.create({
  name: 'letterSpacing',
  addAttributes() {
    return {
      pt: {
        default: 0,
        parseHTML: (el) => cleanSpacing(parseFloat(el.getAttribute('data-ls'))),
        renderHTML: (a) => ({ 'data-ls': String(cleanSpacing(a.pt)) }),
      },
    }
  },
  parseHTML: () => [{ tag: 'span[data-ls]' }],
  renderHTML: ({ HTMLAttributes }) => ['span', { ...HTMLAttributes, style: `letter-spacing:${cleanSpacing(parseFloat(HTMLAttributes['data-ls']))}pt` }, 0],
  addCommands() {
    return {
      setLetterSpacing: (pt) => ({ commands }) => (cleanSpacing(pt) ? commands.setMark(this.name, { pt: cleanSpacing(pt) }) : commands.unsetMark(this.name)),
      unsetLetterSpacing: () => ({ commands }) => commands.unsetMark(this.name),
    }
  },
})
export const cleanSpacing = (v) => (typeof v === 'number' && isFinite(v) ? Math.max(-3, Math.min(20, Math.round(v * 10) / 10)) : 0)
import TextAlign from '@tiptap/extension-text-align'
import Subscript from '@tiptap/extension-subscript'
import Superscript from '@tiptap/extension-superscript'
import { CharacterCount, Placeholder } from '@tiptap/extensions'
import { Find, TableOfContents, CommentMark } from './features.js'
import { SuggestInsert, SuggestDelete } from './suggest.js'
import { RichDocument, PageBreak, SectionBreak, ColumnBreak, Columns, Footnote } from './layout-nodes.js'
import { ParaFormat } from './indent.js'
import { HearthImage, TableExtras, FoldHeadings } from './extras2.js'
import { SignField } from './esign.js'
import { SymbolNames } from './symbols.js'
import { Cover } from './cover.js'
import { FontWeight } from './fonts.js'
import { TableMove } from './tablemove.js'
import { Chip, Equation, Captions, Bibliography, Drawing, Video, Linked } from './extras3.js'
import { Listen } from './listen.js'
import { ListStyle, Bookmark, DocTab, Tabs, AutoCorrect } from './extras.js'
import { HearthUnderline, HearthStrike, HearthLink, TextSize } from './hearth-md.js'

// The rich document (internal/collab Rich): everything the Markdown box makes, with the headings down to level 6, and what Markdown
// cannot hold: tables, pictures, fonts, sizes in points, colors, alignment. A Markdown document converts into this with nothing lost
// (test/convert.mjs), and Markdown export reads it back out. The mark names of the Markdown set are unchanged so that is true.
// A link written [address](address) stays written that way: Hearth draws a bare address alone on a line as a player or a card, and a bracketed
// one as a link, and the two must not swap places when a document is converted.
const RichLink = HearthLink.extend({
  addAttributes() {
    return { ...this.parent?.(), bracket: { default: false, rendered: false } }
  },
  parseMarkdown(token, helpers) {
    const mark = this.parent?.(token, helpers)
    const bracket = typeof token.raw === 'string' && token.raw.startsWith('[')
    if (bracket && mark && mark.mark === 'link') mark.attrs = { ...mark.attrs, bracket: true }
    return mark
  },
  renderMarkdown(node, h, ctx) {
    const href = (node.attrs && node.attrs.href) || ''
    // an address with brackets or spaces in it cannot sit bare inside (), so it is written percent-encoded the way a browser reads it
    const safe = href.replace(/[() ]/g, (c) => ({ '(': '%28', ')': '%29', ' ': '%20' })[c])
    if (safe !== href || (node.attrs && node.attrs.bracket)) return `[${h.renderChildren(node)}](${safe})`
    return this.parent?.(node, h, ctx)
  },
})

export function richExtensions(opts = {}) {
  return [
    StarterKit.configure({ document: false, strike: false, underline: false, link: false, orderedList: false, heading: { levels: [1, 2, 3, 4, 5, 6] } }),
    // Tiptap also reads "a.", "i." and "Lic." or "vs." at the start of a line as list markers; Hearth's renderer reads digits only, so only
    // digits start a list here too, and a line that begins with an abbreviation stays a line.
    OrderedList.extend({
      markdownTokenizer: {
        ...OrderedList.config.markdownTokenizer,
        // Tiptap's own reader, but only where the list starts with a number
        tokenize(src, tokens, lexer) {
          return /^\s*\d+[.)]\s/.test(src) ? OrderedList.config.markdownTokenizer.tokenize(src, tokens, lexer) : undefined
        },
      },
    }),
    HearthUnderline,
    HearthStrike,
    TextSize,
    RichLink.configure({
      openOnClick: false,
      autolink: true,
      linkOnPaste: true,
      defaultProtocol: 'https',
      isAllowedUri: (url) => /^(https?:\/\/|mailto:|#|\/(?!\/))/i.test(url),
    }),
    TaskList,
    TaskItem.configure({ nested: true }),
    TextStyle,
    Color,
    FontFamily,
    FontSize,
    Highlight.configure({ multicolor: true }),
    SmallCaps,
    LetterSpacing,
    FontWeight,
    TextAlign.configure({ types: ['heading', 'paragraph'] }),
    ParaFormat,
    FoldHeadings,
    Subscript,
    Superscript,
    Table.configure({ resizable: true }),
    TableRow,
    TableHeader,
    TableCell,
    HearthImage.configure({ inline: true, allowBase64: false }),
    CharacterCount,
    Find,
    TableOfContents,
    CommentMark,
    SuggestInsert,
    SuggestDelete,
    RichDocument,
    PageBreak,
    SectionBreak,
    ColumnBreak,
    Columns,
    Footnote,
    TableExtras,
    TableMove,
    Chip,
    Equation,
    SymbolNames,
    Cover,
    SignField,
    Captions,
    Bibliography,
    Drawing,
    Video,
    Listen,
    Linked,
    ListStyle,
    Bookmark,
    DocTab,
    Tabs,
    AutoCorrect,
    Placeholder.configure({ placeholder: opts.placeholder || 'Start writing' }),
  ]
}

