// Insert, Image, Search the web: free-licensed pictures from Openverse, found by Hearth's server for the words typed (nothing else leaves the page) and put
// into the document as the person's own picture, with the maker and the license in its description so the credit travels with it.
const el = (tag, cls, text) => {
  const n = document.createElement(tag)
  if (cls) n.className = cls
  if (text !== undefined) n.textContent = text
  return n
}

// the description a picture carries: its title, and who made it under which license
export function creditFor(p) {
  const bits = [String(p.title || 'Picture').slice(0, 120)]
  const by = [p.by, p.license].filter(Boolean).join(', ')
  if (by) bits.push('Picture: ' + by + ', Openverse')
  else bits.push('Picture: Openverse')
  return bits.join('. ')
}

export function installPictureSearch(Session) {
  Session.prototype.pictureSearch = function () {
    const e = this.editor
    const q = el('input')
    q.type = 'search'
    q.placeholder = 'Search free pictures, for example conveyor belt'
    q.setAttribute('aria-label', 'Search the web for pictures')
    q.dataset.f = 'picsearch'
    const note = el('p', 'muted small', 'Pictures come from Openverse, free to use under the license shown, and the credit goes into the description of the picture. Only the words you type are sent.')
    const grid = el('div', 'rd-picgrid')
    grid.dataset.f = 'picsearch-results'
    const status = el('div', 'muted small')
    status.setAttribute('aria-live', 'polite')
    const proxy = (u) => `/documents/${this.id}/pictures/fetch?u=${encodeURIComponent(u)}`
    const go = async () => {
      const t = q.value.trim()
      if (!t) return
      grid.textContent = ''
      status.textContent = 'Searching\u2026'
      let r
      try {
        r = await fetch(`/documents/${this.id}/pictures/search.json?q=${encodeURIComponent(t)}`, { credentials: 'same-origin', headers: { Accept: 'application/json' } }).then((x) => x.json().then((j) => ({ ok: x.ok, j })))
      } catch (_) {
        status.textContent = 'The picture search could not be reached'
        return
      }
      if (!r.ok) {
        status.textContent = r.j.error || 'The picture search could not be reached'
        return
      }
      const list = r.j.pictures || []
      status.textContent = list.length ? list.length + ' pictures. Choose one to put it in the document.' : 'No pictures found. Try other words.'
      for (const p of list) {
        const b = el('button', 'rd-pic')
        b.type = 'button'
        b.title = creditFor(p)
        b.dataset.url = p.url
        const img = el('img')
        img.src = proxy(p.preview)
        img.alt = p.title
        img.loading = 'lazy'
        b.append(img, el('span', 'small', p.title))
        b.addEventListener('click', async () => {
          status.textContent = 'Getting the picture\u2026'
          try {
            const blob = await fetch(proxy(p.url), { credentials: 'same-origin' }).then((x) => (x.ok ? x.blob() : Promise.reject(new Error('no picture'))))
            const ext = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/gif': 'gif', 'image/webp': 'webp' }[blob.type] || 'jpg'
            // the picture is named for its credit, and a picture's description is its file name, so the credit travels with it
            await this.addImages([new File([blob], creditFor(p).replace(/[\/\\:*?"<>|]+/g, ' ').replace(/\s+/g, ' ').slice(0, 200) + '.' + ext, { type: blob.type })])
            b.closest('dialog').close()
          } catch (_) {
            status.textContent = 'That picture could not be fetched'
          }
        })
        grid.appendChild(b)
      }
    }
    q.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter') {
        ev.preventDefault()
        ev.stopPropagation()
        go()
      }
    })
    const search = el('button', 'primary', 'Search')
    search.type = 'button'
    search.dataset.f = 'picsearch-go'
    search.addEventListener('click', go)
    const body = el('div', 'rd-fields')
    body.append(q, search, note, status, grid)
    this.dialog('Search the web for pictures', body, () => {}, 'Close')
    setTimeout(() => q.focus(), 0)
  }
}
