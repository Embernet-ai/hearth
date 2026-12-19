// The spell checker for Slides: nspell (MIT) over the Hunspell US English dictionary (static/spell/, MIT and BSD, licence beside it). Loaded the first time spelling is on.
import nspell from 'nspell'

let checker = null
let loading = null

window.hearthSpell = {
  // load fetches the dictionary once and resolves to the checker: ok(word), suggest(word), add(word)
  load(base) {
    if (checker) return Promise.resolve(api(checker))
    if (!loading) {
      loading = Promise.all([fetch(base + 'spell/en_US.aff').then((r) => r.text()), fetch(base + 'spell/en_US.dic').then((r) => r.text())]).then(([aff, dic]) => {
        checker = nspell({ aff, dic })
        return api(checker)
      })
    }
    return loading
  },
}

function api(c) {
  return {
    ok: (w) => c.correct(w),
    suggest: (w) => c.suggest(w).slice(0, 5),
    add: (w) => c.add(w),
  }
}
