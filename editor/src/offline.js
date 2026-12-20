// Documents with no signal. What a person opened is kept on this device (IndexedDB), together with the edits they made that the server has not
// taken yet, so a document opens with no connection, can be edited, and its edits go up in order when the connection comes back (the same
// prosemirror-collab rebase as when somebody else wrote meanwhile). Docs does the same under "Available offline".
// A record: { rev, body, title, steps, pinned, at }. body is the document as the server had it at rev; steps are the edits made on top of it.
const DB = 'hearth-docs-offline'
const ST = 'docs'
const KEEP = 30

function open() {
  return new Promise((res, rej) => {
    if (!window.indexedDB) return rej(new Error('no storage'))
    const q = window.indexedDB.open(DB, 1)
    q.onupgradeneeded = () => q.result.createObjectStore(ST)
    q.onsuccess = () => res(q.result)
    q.onerror = () => rej(q.error)
  })
}

function run(mode, f) {
  return open().then(
    (db) =>
      new Promise((res, rej) => {
        const tx = db.transaction(ST, mode)
        const out = f(tx.objectStore(ST))
        tx.oncomplete = () => {
          db.close()
          res(out && 'result' in out ? out.result : undefined)
        }
        tx.onerror = tx.onabort = () => {
          db.close()
          rej(tx.error)
        }
      }),
  )
}

export function load(id) {
  return run('readonly', (st) => st.get(id)).catch(() => undefined)
}

export function save(id, rec) {
  return run('readwrite', (st) => {
    st.put({ ...rec, at: Date.now() }, id)
    // the oldest unpinned copies go once more than KEEP are held
    const all = st.getAll()
    const keys = st.getAllKeys()
    all.onsuccess = () => {
      keys.onsuccess = () => {
        const rows = all.result.map((r, i) => ({ k: keys.result[i], r })).filter((x) => !x.r.pinned)
        rows.sort((a, b) => b.r.at - a.r.at)
        rows.slice(KEEP).forEach((x) => st.delete(x.k))
      }
    }
    return undefined
  }).catch(() => undefined)
}

export function drop(id) {
  return run('readwrite', (st) => st.delete(id)).catch(() => undefined)
}

// whether the browser is offline, as far as it can tell
export const offline = () => typeof navigator !== 'undefined' && navigator.onLine === false
