# Slides

Hearth has its own presentation maker. Open **Slides** in the rail, make a presentation or bring in a PowerPoint file, and build it. Several
people can work on the same deck at once; each sees the others' changes and which slide and item they have selected.

## What you can do

* **Slides.** Add, duplicate, delete and reorder; a background colour for each; speaker notes under the stage.
* **Text boxes, rectangles, ellipses and pictures.** Drag to move, drag a corner to resize, double click text to type, arrow keys to nudge
  (hold Shift for ten), Delete to remove, Front and Back to stack. Text size, bold, italic, underline, alignment, text, fill and line colours.
  Pictures are sized down to fit before they are kept in the deck.
* **Diagrams, word art and equations.** Insert > Diagram puts a process, cycle, hierarchy, timeline, grid or relationship (Venn) diagram on the slide as a
  group of ordinary shapes, lines and text, so it moves, recolours, exports and prints like everything else. Insert > Word art sets a text box in an
  outline, shadow, glow, gradient, neon or retro look (a file format with no such look keeps the plain words). Insert > Equation takes LaTeX with a live
  preview and quick buttons for fractions, roots, sums, integrals, Greek letters and matrices; double click an equation to change it. Equations are drawn
  with KaTeX (MIT, `editor/src/math.js`, loaded the first time a deck holds one) and go into pptx and odp files as their LaTeX text.
  Insert > Special characters adds arrows, math signs, Greek letters, marks and emoji.
* **Templates.** File > Templates opens a gallery of our own decks (pitch, project status, training, quarterly report, team intro). A new, empty deck becomes
  the template; any other deck gets the template's slides after its last slide.
* **Present.** Full screen, arrow keys, space or a click to move, Esc to end.
* **Text.** Space before and after each paragraph, left indent, first line and hanging indents, superscript and subscript (Ctrl+. and Ctrl+,), all kept
  in pptx files.
* **Connectors.** Insert > Elbow connector or Curved connector. With two shapes selected it joins them, and its ends follow the shapes when they move; drag a
  connector by hand and it lets go.
* **Backgrounds.** Format > Background takes a color, a gradient between two colors (left to right, top to bottom, diagonal, radial) and a picture from the
  computer or from Hearth files; All slides copies it to every slide.
* **Pictures.** Insert > From Hearth files lists the pictures attached to documents you can open. Recolor gives a picture sepia, invert, blue, red, green,
  purple, warm or cool.
* **Animation by paragraph.** Turn on By paragraph for an animated text box and each paragraph arrives on its own click.
* **Layouts.** View > Edit layouts makes a layout from the slide you are on or copies a built-in one; edit it on the stage like the master, rename it, delete
  it, and start new slides from it.
* **Files.** Import `.pptx` (text, shapes, groups, pictures, backgrounds, tables, charts, connectors, speaker notes, and the positions that come from the slide
  layout). Download as PowerPoint with speaker notes, or as a PDF the server draws with real text.
* **History, folders and archive** are the ones every document has.

## How it works

A deck is a document of kind `deck` (migration 00115) whose body is the JSON of its slides. Every edit names a slide and an item by id, so edits made at
the same time never move each other; two people changing the same item at once end with the later change. The rules are in
`internal/slides/deck.go` and `internal/web/static/deck.js`, held to the answers in `internal/collab/testdata/deck-vectors.json`.
The PowerPoint writer in `internal/slides/pptx.go` was opened and drawn by LibreOffice to check it.
