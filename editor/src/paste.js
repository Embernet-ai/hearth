// What a paste from Word carries that Hearth does not want: the Office markup (<o:p>), and a list that is really paragraphs
// with a typed bullet or number in front (the marker sits in a span marked mso-list:Ignore). Those paragraphs become a real
// list, so the bullet is drawn by the list and not typed into the text. Plain strings in, plain string out, so it runs
// anywhere and is tested without a browser.
const MARK = /<span[^>]*mso-list:\s*Ignore[^>]*>((?:[^<]|<span[^>]*>[^<]*<\/span>)*)<\/span>/i
const LISTP = /<p\b[^>]*(?:class="?MsoList[^">]*"?|mso-list:)[^>]*>([\s\S]*?)<\/p>/gi

export function cleanPastedHTML(html) {
  if (typeof html !== 'string' || !/mso-|<o:p|MsoNormal|MsoList/i.test(html)) return html
  let h = html.replace(/<\/?o:p[^>]*>/gi, '').replace(/<!\[if[\s\S]*?<!\[endif\]>/gi, '')
  const items = []
  h = h.replace(LISTP, (_m, inner) => {
    const mk = inner.match(MARK)
    const marker = mk ? mk[1].replace(/<[^>]*>/g, '').replace(/&nbsp;|\s/g, '') : ''
    const body = inner.replace(MARK, '')
    const ordered = /^(\d+|[a-zA-Z]|[ivxlcdmIVXLCDM]+)[.)]$/.test(marker)
    const token = `\u0000LI${items.length}\u0000`
    items.push({ ordered, body })
    return token
  })
  // consecutive items of the same kind become one list
  h = h.replace(/(?:\u0000LI(\d+)\u0000\s*)+/g, (run) => {
    const ids = [...run.matchAll(/\u0000LI(\d+)\u0000/g)].map((x) => +x[1])
    let out = ''
    let cur = null
    for (const i of ids) {
      const tag = items[i].ordered ? 'ol' : 'ul'
      if (tag !== cur) { if (cur) out += `</${cur}>`; out += `<${tag}>`; cur = tag }
      out += `<li><p>${items[i].body}</p></li>`
    }
    return out + `</${cur}>`
  })
  return h
}
