// The equation renderer for Slides: KaTeX (MIT) behind one function, so the deck draws LaTeX the same way for everyone.
import katex from 'katex'

window.hearthMath = {
  // render draws tex into el. A bad formula shows its source in red rather than throwing, so one typo never blanks a slide.
  render(tex, el, display) {
    try {
      katex.render(String(tex), el, { throwOnError: false, displayMode: !!display, output: 'html', trust: false, maxSize: 50, maxExpand: 1000, strict: 'ignore' })
      return true
    } catch (e) {
      el.textContent = String(tex)
      return false
    }
  },
}
