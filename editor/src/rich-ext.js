import StarterKit from '@tiptap/starter-kit'
import { TaskList, TaskItem, OrderedList } from '@tiptap/extension-list'
import { Table, TableRow, TableHeader, TableCell } from '@tiptap/extension-table'
import Image from '@tiptap/extension-image'
import { TextStyle, Color, FontFamily, FontSize } from '@tiptap/extension-text-style'
import Highlight from '@tiptap/extension-highlight'
import TextAlign from '@tiptap/extension-text-align'
import Subscript from '@tiptap/extension-subscript'
import Superscript from '@tiptap/extension-superscript'
import { CharacterCount, Placeholder } from '@tiptap/extensions'
import { Find, TableOfContents, CommentMark } from './features.js'
import { SuggestInsert, SuggestDelete } from './suggest.js'
import { RichDocument, PageBreak, ColumnBreak, Columns, Footnote } from './layout-nodes.js'
import { ParaFormat } from './indent.js'
import { ListStyle, Bookmark, DocTab, Tabs, AutoCorrect } from './extras.js'
import { HearthUnderline, HearthStrike, HearthLink, TextSize } from './hearth-md.js'

// The rich document (internal/collab Rich): everything the Markdown box makes, with the headings down to level 6, and what Markdown
// cannot hold: tables, pictures, fonts, sizes in points, colors, alignment. A Markdown document converts into this with nothing lost
// (test/convert.mjs), and Markdown export reads it back out. The mark names of the Markdown set are unchanged so that is true.
// A picture that can be sized and placed: width as a share of the page, and left, center or right.
const HearthImage = Image.extend({
  addAttributes() {
    return {
      ...this.parent?.(),
      width: {
        default: null,
        parseHTML: (el) => el.style.width || null,
        renderHTML: (a) => (a.width ? { style: `width:${a.width}` } : {}),
      },
      align: {
        default: null,
        parseHTML: (el) => el.getAttribute('data-align'),
        renderHTML: (a) => (a.align ? { 'data-align': a.align } : {}),
      },
    }
  },
})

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
    TextAlign.configure({ types: ['heading', 'paragraph'] }),
    ParaFormat,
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
    ColumnBreak,
    Columns,
    Footnote,
    ListStyle,
    Bookmark,
    DocTab,
    Tabs,
    AutoCorrect,
    Placeholder.configure({ placeholder: opts.placeholder || 'Start writing' }),
  ]
}

