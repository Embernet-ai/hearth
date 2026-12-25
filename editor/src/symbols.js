// The equation symbols: the groups the equation toolbar offers (Greek letters, operators, relations, math operators, arrows) with their LaTeX,
// and the names typed after a backslash in the text that turn into the symbol itself, as in Docs ("\alpha" and a space gives a Greek alpha).
import { Extension } from '@tiptap/core'
import { Plugin } from '@tiptap/pm/state'

const G = (list) => list.map(([tex, ch, name]) => ({ tex, ch, name }))

export const SYMBOL_GROUPS = [
  ['Greek letters', G([['\\alpha', 'α', 'alpha'], ['\\beta', 'β', 'beta'], ['\\gamma', 'γ', 'gamma'], ['\\delta', 'δ', 'delta'], ['\\epsilon', 'ε', 'epsilon'], ['\\zeta', 'ζ', 'zeta'], ['\\eta', 'η', 'eta'], ['\\theta', 'θ', 'theta'], ['\\iota', 'ι', 'iota'], ['\\kappa', 'κ', 'kappa'], ['\\lambda', 'λ', 'lambda'], ['\\mu', 'μ', 'mu'], ['\\nu', 'ν', 'nu'], ['\\xi', 'ξ', 'xi'], ['\\pi', 'π', 'pi'], ['\\rho', 'ρ', 'rho'], ['\\sigma', 'σ', 'sigma'], ['\\tau', 'τ', 'tau'], ['\\upsilon', 'υ', 'upsilon'], ['\\phi', 'φ', 'phi'], ['\\chi', 'χ', 'chi'], ['\\psi', 'ψ', 'psi'], ['\\omega', 'ω', 'omega'], ['\\Gamma', 'Γ', 'Gamma'], ['\\Delta', 'Δ', 'Delta'], ['\\Theta', 'Θ', 'Theta'], ['\\Lambda', 'Λ', 'Lambda'], ['\\Xi', 'Ξ', 'Xi'], ['\\Pi', 'Π', 'Pi'], ['\\Sigma', 'Σ', 'Sigma'], ['\\Phi', 'Φ', 'Phi'], ['\\Psi', 'Ψ', 'Psi'], ['\\Omega', 'Ω', 'Omega']])],
  ['Operators', G([['+', '+', 'plus'], ['-', '−', 'minus'], ['\\times', '×', 'times'], ['\\div', '÷', 'div'], ['\\pm', '±', 'pm'], ['\\mp', '∓', 'mp'], ['\\cdot', '·', 'cdot'], ['\\ast', '∗', 'ast'], ['\\star', '⋆', 'star'], ['\\circ', '∘', 'circ'], ['\\bullet', '•', 'bullet'], ['\\oplus', '⊕', 'oplus'], ['\\otimes', '⊗', 'otimes'], ['\\cup', '∪', 'cup'], ['\\cap', '∩', 'cap'], ['\\wedge', '∧', 'wedge'], ['\\vee', '∨', 'vee'], ['\\neg', '¬', 'neg']])],
  ['Relations', G([['=', '=', 'eq'], ['\\neq', '≠', 'neq'], ['\\approx', '≈', 'approx'], ['\\equiv', '≡', 'equiv'], ['\\sim', '∼', 'sim'], ['\\cong', '≅', 'cong'], ['\\propto', '∝', 'propto'], ['<', '<', 'lt'], ['>', '>', 'gt'], ['\\leq', '≤', 'leq'], ['\\geq', '≥', 'geq'], ['\\ll', '≪', 'll'], ['\\gg', '≫', 'gg'], ['\\in', '∈', 'in'], ['\\notin', '∉', 'notin'], ['\\subset', '⊂', 'subset'], ['\\supset', '⊃', 'supset'], ['\\subseteq', '⊆', 'subseteq'], ['\\supseteq', '⊇', 'supseteq'], ['\\perp', '⊥', 'perp'], ['\\parallel', '∥', 'parallel']])],
  ['Math operators', G([['\\sum', '∑', 'sum'], ['\\prod', '∏', 'prod'], ['\\int', '∫', 'int'], ['\\oint', '∮', 'oint'], ['\\partial', '∂', 'partial'], ['\\nabla', '∇', 'nabla'], ['\\infty', '∞', 'infty'], ['\\sqrt{}', '√', 'sqrt'], ['\\frac{}{}', '⁄', 'frac'], ['\\lim_{x \\to 0}', 'lim', 'lim'], ['\\log', 'log', 'log'], ['\\ln', 'ln', 'ln'], ['\\sin', 'sin', 'sin'], ['\\cos', 'cos', 'cos'], ['\\tan', 'tan', 'tan'], ['\\forall', '∀', 'forall'], ['\\exists', '∃', 'exists'], ['\\emptyset', '∅', 'emptyset'], ['^{}', 'xⁿ', 'superscript'], ['_{}', 'xₙ', 'subscript']])],
  ['Arrows', G([['\\leftarrow', '←', 'leftarrow'], ['\\rightarrow', '→', 'rightarrow'], ['\\uparrow', '↑', 'uparrow'], ['\\downarrow', '↓', 'downarrow'], ['\\leftrightarrow', '↔', 'leftrightarrow'], ['\\Leftarrow', '⇐', 'Leftarrow'], ['\\Rightarrow', '⇒', 'Rightarrow'], ['\\Leftrightarrow', '⇔', 'Leftrightarrow'], ['\\mapsto', '↦', 'mapsto'], ['\\to', '→', 'to'], ['\\nearrow', '↗', 'nearrow'], ['\\searrow', '↘', 'searrow']])],
]

// name after the backslash -> the character, for the names that are a single symbol (not "frac", "lim" and the like)
export const NAMES = {}
for (const [, list] of SYMBOL_GROUPS) for (const s of list) if ([...s.ch].length === 1 && /^\\[A-Za-z]+$/.test(s.tex)) NAMES[s.tex.slice(1)] = s.ch

// Typing a backslash name and then a space (or Enter) in the text puts the symbol in its place.
export const SymbolNames = Extension.create({
  name: 'symbolNames',
  addProseMirrorPlugins() {
    return [
      new Plugin({
        props: {
          handleTextInput(view, from, to, text) {
            if (text !== ' ' || from !== to) return false
            const $f = view.state.doc.resolve(from)
            if (!$f.parent.isTextblock || $f.parent.type.name === 'codeBlock') return false
            const before = $f.parent.textBetween(0, $f.parentOffset, undefined, '\ufffc')
            const m = /\\([A-Za-z]+)$/.exec(before)
            if (!m || !NAMES[m[1]]) return false
            view.dispatch(view.state.tr.insertText(NAMES[m[1]] + ' ', from - m[0].length, from))
            return true
          },
        },
      }),
    ]
  },
})
