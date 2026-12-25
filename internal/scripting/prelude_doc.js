"use strict";
// Sheets and Documents, built over the checked bridge. Rows and columns the script sees start at 1, as in Apps Script; the bridge counts from 0.
(function (g) {
  var call = g.__call;
  function colName(c) { var s = ""; c = c - 1; while (c >= 0) { s = String.fromCharCode(65 + (c % 26)) + s; c = Math.floor(c / 26) - 1; } return s; }
  function colIndex(s) { var n = 0; for (var i = 0; i < s.length; i++) { n = n * 26 + (s.charCodeAt(i) - 64); } return n; }
  function parseA1(a1) {
    var m = /^\$?([A-Za-z]+)\$?(\d+)(?::\$?([A-Za-z]+)\$?(\d+))?$/.exec(String(a1).replace(/^.*!/, "").trim());
    if (!m) { throw new Error("that is not a range: " + a1); }
    var c1 = colIndex(m[1].toUpperCase()), r1 = +m[2], c2 = m[3] ? colIndex(m[3].toUpperCase()) : c1, r2 = m[4] ? +m[4] : r1;
    return { r: Math.min(r1, r2), c: Math.min(c1, c2), nr: Math.abs(r2 - r1) + 1, nc: Math.abs(c2 - c1) + 1 };
  }
  var FONT_WEIGHT = { bold: true, normal: false };

  function Range(sheet, r, c, nr, nc) {
    if (r < 1 || c < 1 || nr < 1 || nc < 1) { throw new Error("a range starts at row 1, column 1 and has at least one cell"); }
    this.sheet = sheet; this.r = r; this.c = c; this.nr = nr; this.nc = nc;
  }
  var RP = Range.prototype;
  RP.__rect = function () { return [this.sheet.name, this.r - 1, this.c - 1, this.r + this.nr - 2, this.c + this.nc - 2]; };
  RP.__read = function () { return call("sheet.read", this.__rect()); };
  RP.__fmt = function (p) { call("sheet.format", this.__rect().concat([p])); return this; };
  RP.getA1Notation = function () {
    var a = colName(this.c) + this.r;
    return (this.nr === 1 && this.nc === 1) ? a : a + ":" + colName(this.c + this.nc - 1) + (this.r + this.nr - 1);
  };
  RP.getRow = function () { return this.r; };
  RP.getColumn = function () { return this.c; };
  RP.getNumRows = function () { return this.nr; };
  RP.getNumColumns = function () { return this.nc; };
  RP.getSheet = function () { return this.sheet; };
  RP.getValues = function () { return this.__read().values; };
  RP.getValue = function () { return this.__read().values[0][0]; };
  RP.getDisplayValues = function () { return this.__read().display; };
  RP.getDisplayValue = function () { return this.__read().display[0][0]; };
  RP.getFormulas = function () { return this.__read().formulas; };
  RP.getFormula = function () { return this.__read().formulas[0][0]; };
  RP.setValues = function (m) {
    if (!Array.isArray(m) || m.length !== this.nr || m.some(function (row) { return !Array.isArray(row); }) || m.some(function (row) { return row.length !== this.nc; }, this)) {
      throw new Error("the values are " + (Array.isArray(m) ? m.length : 0) + " rows but the range is " + this.nr + " rows by " + this.nc + " columns");
    }
    call("sheet.setValues", [this.sheet.name, this.r - 1, this.c - 1, m.map(function (row) { return row.map(cellOut); })]);
    return this;
  };
  RP.setValue = function (v) {
    var row = [], out = [];
    for (var j = 0; j < this.nc; j++) { row.push(v); }
    for (var i = 0; i < this.nr; i++) { out.push(row); }
    return this.setValues(out);
  };
  RP.setFormulas = function (m) { return this.setValues(m); };
  RP.setFormula = function (f) { return this.setValue(f); };
  function cellOut(v) { return v instanceof Date ? v.toISOString().slice(0, 10) : (v === undefined ? null : v); }
  RP.setNote = function (t) { call("sheet.note", [this.sheet.name, colName(this.c) + this.r, t === null ? "" : String(t)]); return this; };
  RP.clear = function () { call("sheet.clear", this.__rect().concat(["all"])); return this; };
  RP.clearContent = function () { call("sheet.clear", this.__rect().concat(["content"])); return this; };
  RP.clearFormat = function () { call("sheet.clear", this.__rect().concat(["format"])); return this; };
  RP.setBackground = function (c) { return this.__fmt({ bg: c }); };
  RP.setFontColor = function (c) { return this.__fmt({ fg: c }); };
  RP.setFontWeight = function (w) { return this.__fmt({ b: FONT_WEIGHT[w] === true }); };
  RP.setFontStyle = function (s) { return this.__fmt({ i: s === "italic" }); };
  RP.setFontLine = function (s) { return this.__fmt({ u: s === "underline", st: s === "line-through" }); };
  RP.setFontSize = function (n) { return this.__fmt({ sz: n | 0 }); };
  RP.setFontFamily = function (f) { return this.__fmt({ ff: String(f) }); };
  RP.setNumberFormat = function (f) { return this.__fmt({ fmt: String(f) }); };
  RP.setHorizontalAlignment = function (a) { return this.__fmt({ al: { left: "l", center: "c", right: "r" }[a] || "" }); };
  RP.setVerticalAlignment = function (a) { return this.__fmt({ va: { top: "t", middle: "m", bottom: "b" }[a] || "" }); };
  RP.setWrap = function (on) { return this.__fmt({ wr: on ? "wrap" : "clip" }); };
  RP.setLink = function (url) { return this.__fmt({ hr: String(url) }); };
  RP.merge = function () { call("sheet.merge", this.__rect().concat([false])); return this; };
  RP.breakApart = function () { call("sheet.merge", this.__rect().concat([true])); return this; };
  RP.sort = function (spec) {
    var specs = Array.isArray(spec) ? spec : [typeof spec === "object" ? spec : { column: spec, ascending: true }];
    var keys;
    // a column number counts from the first column of the sheet, as in Apps Script
    keys = specs.map(function (s) { return { col: (s.column | 0) - 1, desc: s.ascending === false }; });
    call("sheet.sort", this.__rect().concat([keys, false]));
    return this;
  };
  RP.offset = function (dr, dc, nr, nc) { return new Range(this.sheet, this.r + dr, this.c + dc, nr || this.nr, nc || this.nc); };
  RP.getNote = function () { return ""; };

  function Sheet(ss, name) { this.ss = ss; this.name = name; }
  var SP = Sheet.prototype;
  SP.__info = function () { var n = this.name, t = call("sheet.info").tabs.filter(function (x) { return x.name === n; })[0]; if (!t) { throw new Error("that sheet is gone"); } return t; };
  SP.getName = function () { return this.name; };
  SP.setName = function (n) { call("sheet.renameTab", [this.name, String(n)]); this.name = String(n); return this; };
  SP.getLastRow = function () { return this.__info().lastRow; };
  SP.getLastColumn = function () { return this.__info().lastCol; };
  SP.getMaxRows = function () { return this.__info().rows; };
  SP.getMaxColumns = function () { return this.__info().cols; };
  SP.getFrozenRows = function () { return this.__info().frozenRows; };
  SP.getFrozenColumns = function () { return this.__info().frozenCols; };
  SP.setFrozenRows = function (n) { call("sheet.freeze", [this.name, n | 0, this.getFrozenColumns()]); return this; };
  SP.setFrozenColumns = function (n) { call("sheet.freeze", [this.name, this.getFrozenRows(), n | 0]); return this; };
  SP.getRange = function (a, b, c, d) {
    if (typeof a === "string") { var p = parseA1(a); return new Range(this, p.r, p.c, p.nr, p.nc); }
    return new Range(this, a, b, c || 1, d || 1);
  };
  SP.getDataRange = function () { var i = this.__info(); return new Range(this, 1, 1, Math.max(i.lastRow, 1), Math.max(i.lastCol, 1)); };
  SP.appendRow = function (row) {
    var r = this.getLastRow() + 1;
    this.getRange(r, 1, 1, Math.max(row.length, 1)).setValues([row]);
    return this;
  };
  SP.insertRowsBefore = function (pos, n) { call("sheet.insert", [this.name, "r", pos - 1, n || 1]); return this; };
  SP.insertRowsAfter = function (pos, n) { call("sheet.insert", [this.name, "r", pos, n || 1]); return this; };
  SP.insertColumnsBefore = function (pos, n) { call("sheet.insert", [this.name, "c", pos - 1, n || 1]); return this; };
  SP.insertColumnsAfter = function (pos, n) { call("sheet.insert", [this.name, "c", pos, n || 1]); return this; };
  SP.deleteRows = function (pos, n) { call("sheet.delete", [this.name, "r", pos - 1, n || 1]); return this; };
  SP.deleteColumns = function (pos, n) { call("sheet.delete", [this.name, "c", pos - 1, n || 1]); return this; };
  SP.clear = function () { var i = this.__info(); call("sheet.clear", [this.name, 0, 0, Math.max(i.rows, 1) - 1, Math.max(i.cols, 1) - 1, "all"]); return this; };
  SP.clearContents = function () { var i = this.__info(); call("sheet.clear", [this.name, 0, 0, Math.max(i.rows, 1) - 1, Math.max(i.cols, 1) - 1, "content"]); return this; };

  function Spreadsheet() {}
  var XP = Spreadsheet.prototype;
  XP.getName = function () { return call("doc.info").title; };
  XP.getId = function () { return call("doc.info").id; };
  XP.getSheets = function () { var self = this; return call("sheet.info").tabs.map(function (t) { return new Sheet(self, t.name); }); };
  XP.getSheetByName = function (n) { var f = this.getSheets().filter(function (s) { return s.name.toLowerCase() === String(n).toLowerCase(); })[0]; return f || null; };
  XP.getActiveSheet = function () { return new Sheet(this, call("sheet.info").active); };
  XP.getActiveRange = function () {
    var info = call("doc.info"), s = this.getActiveSheet();
    return info.selection ? s.getRange(info.selection) : s.getRange("A1");
  };
  XP.insertSheet = function (n) { call("sheet.addTab", [n === undefined ? "" : String(n)]); return n === undefined ? this.getSheets().slice(-1)[0] : this.getSheetByName(n); };
  XP.deleteSheet = function (s) { call("sheet.deleteTab", [typeof s === "string" ? s : s.name]); return this; };
  g.Sheets = { active: function () { return new Spreadsheet(); } };
  g.SpreadsheetApp = g.Sheets;
  g.Spreadsheet = g.Sheets;

  // Fetch gets a web address on a host the person allowed. Hearth reads Hearth's own records as the person, through their own access.
  g.Fetch = {
    get: function (url) { return call("net.get", [String(url)]); },
    // post sends a body: text as it is, or an object as JSON. opts: {contentType, headers: {Authorization: "Bearer ..."}}. The answer is {body, type}.
    post: function (url, body, opts) {
      opts = opts || {};
      var ct = opts.contentType ? String(opts.contentType) : "", data = "";
      if (body !== null && body !== undefined) {
        if (typeof body === "object") { data = JSON.stringify(body); ct = ct || "application/json"; } else { data = String(body); }
      }
      return call("net.post", [String(url), data, ct, opts.headers || {}]);
    },
  };
  g.Hearth = {
    tasks: {
      list: function (o) { return call("records.list", [Object.assign({ kind: "task" }, o || {})]); },
      create: function (o) { return call("records.createTask", [o || {}]); },
    },
    documents: { list: function (o) { return call("records.list", [o || {}]); } },
    me: function () { return call("session.user"); },
  };

  // ---- Documents, shaped like Apps Script's DocumentApp so a script written for Google ports with a rename. A document is a list of blocks (paragraphs, headings, lists,
  // tables, rules). An element names its block by position, so after you insert or remove blocks above it, ask the body for it again. Offsets in a paragraph count the
  // way a string does, and an end offset is inclusive as in Google's.
  var HEAD = { NORMAL: 0, HEADING1: 1, HEADING2: 2, HEADING3: 3, HEADING4: 4, HEADING5: 5, HEADING6: 6 };
  var ENUM = {}; Object.keys(HEAD).forEach(function (k) { ENUM[k] = k; });
  function edit(op) { return call("doc.edit", [[op]])[0]; }
  function model() { return call("doc.model"); }
  function block(i) { var b = model().blocks[i]; if (!b) { throw new Error("there is no block " + i + " in the document"); } return b; }
  function levelOf(h) { var k = String(h); if (!(k in HEAD)) { throw new Error("not a paragraph heading: " + k); } return HEAD[k]; }
  function wrap(b, i) {
    if (b.type === "paragraph" || b.type === "heading") { return new Paragraph(i); }
    if (b.type === "bulletList" || b.type === "orderedList") { return new List(i); }
    if (b.type === "table") { return new Table(i); }
    return new Element(i, b.type === "horizontalRule" ? "HORIZONTAL_RULE" : "UNSUPPORTED");
  }
  function Element(i, type) { this._i = i; this._type = type; }
  Element.prototype.getType = function () { return this._type; };
  Element.prototype.getText = function () { return block(this._i).text; };
  Element.prototype.remove = function () { edit({ op: "removeBlock", at: this._i }); };
  Element.prototype.getIndex = function () { return this._i; };
  function Paragraph(i) { this._i = i; }
  Paragraph.prototype = Object.create(Element.prototype); Paragraph.prototype.constructor = Paragraph;
  var PP = Paragraph.prototype;
  PP.getType = function () { return "PARAGRAPH"; };
  PP.getHeading = function () { var l = block(this._i).level; return l ? "HEADING" + l : "NORMAL"; };
  PP.setHeading = function (h) { edit({ op: "setHeading", at: this._i, level: levelOf(h) }); return this; };
  PP.setText = function (s) { edit({ op: "setText", at: this._i, text: String(s) }); return this; };
  PP.editAsText = function () { return new Text(this._i); };
  PP.appendText = function (s) { var t = new Text(this._i); t.appendText(s); return t; };
  PP.insertText = function (off, s) { var t = new Text(this._i); t.insertText(off, s); return t; };
  ["Bold", "Italic", "Underline", "Strikethrough"].forEach(function (n) { PP["set" + n] = function (on) { return new Text(this._i)["set" + n](on), this; }; PP["is" + n] = function () { return new Text(this._i)["is" + n](); }; });
  PP.setLinkUrl = function (u) { new Text(this._i).setLinkUrl(u); return this; };
  PP.getLinkUrl = function () { return new Text(this._i).getLinkUrl(0); };
  function Text(i) { this._i = i; }
  var TP = Text.prototype;
  TP.getType = function () { return "TEXT"; };
  TP.getText = function () { return block(this._i).text; };
  TP.setText = function (s) { edit({ op: "setText", at: this._i, text: String(s) }); return this; };
  TP.appendText = function (s) { edit({ op: "insertText", at: this._i, offset: block(this._i).text.length, text: String(s) }); return this; };
  TP.insertText = function (off, s) { edit({ op: "insertText", at: this._i, offset: off | 0, text: String(s) }); return this; };
  TP.deleteText = function (a, b) { edit({ op: "deleteText", at: this._i, from: a | 0, to: (b | 0) + 1 }); return this; };
  var MARKS = { Bold: "bold", Italic: "italic", Underline: "underline", Strikethrough: "strike" };
  Object.keys(MARKS).forEach(function (n) {
    TP["set" + n] = function (a, b, c) {
      var len = block(this._i).text.length, on = arguments.length === 3 ? c : arguments.length === 1 ? a : null;
      if (on === null) { throw new Error("set" + n + " takes (bold) or (start, endInclusive, bold)"); }
      var from = arguments.length === 3 ? a : 0, to = arguments.length === 3 ? b + 1 : len;
      edit({ op: "format", at: this._i, from: from | 0, to: to | 0, mark: MARKS[n], on: !!on }); return this;
    };
    TP["is" + n] = function (off) {
      var runs = block(this._i).runs || [], pos = 0, at = off === undefined ? null : off | 0, all = true, any = false;
      runs.forEach(function (r) { var end = pos + r.text.length, has = (r.marks || []).indexOf(MARKS[n]) >= 0; if (at === null) { if (r.text.length) { all = all && has; any = true; } } else if (at >= pos && at < end) { all = has; any = true; } pos = end; });
      return any ? all : false;
    };
  });
  TP.setLinkUrl = function (a, b, c) {
    var three = arguments.length === 3, url = three ? c : a, len = block(this._i).text.length;
    edit({ op: "format", at: this._i, from: three ? a | 0 : 0, to: three ? (b | 0) + 1 : len, mark: "link", on: url !== null && url !== undefined, href: url ? String(url) : "" }); return this;
  };
  TP.getLinkUrl = function (off) {
    var runs = block(this._i).runs || [], pos = 0, out = null; runs.forEach(function (r) { var end = pos + r.text.length; if ((off | 0) >= pos && (off | 0) < end && r.href) { out = r.href; } pos = end; }); return out;
  };
  TP.findText = function (pat) { var m = new RegExp(pat).exec(block(this._i).text); return m ? new RangeElement(new Paragraph(this._i), m.index, m.index + m[0].length - 1, true) : null; };
  function List(i) { this._i = i; }
  List.prototype = Object.create(Element.prototype);
  List.prototype.getType = function () { return "LIST"; };
  List.prototype.getItems = function () { return block(this._i).items.slice(); };
  List.prototype.getNumItems = function () { return block(this._i).items.length; };
  List.prototype.isNumbered = function () { return block(this._i).type === "orderedList"; };
  function Table(i) { this._i = i; }
  Table.prototype = Object.create(Element.prototype);
  var TBP = Table.prototype;
  TBP.getType = function () { return "TABLE"; };
  TBP.getNumRows = function () { return block(this._i).rows.length; };
  TBP.getRow = function (r) { if (r < 0 || r >= this.getNumRows()) { throw new Error("there is no row " + r); } return new TableRow(this._i, r); };
  TBP.getCell = function (r, c) { return this.getRow(r).getCell(c); };
  TBP.getText = function () { return block(this._i).rows.map(function (r) { return r.join("\t"); }).join("\n"); };
  TBP.getValues = function () { return block(this._i).rows; };
  TBP.appendTableRow = function (cells) { edit({ op: "appendRow", at: this._i, cells: [(cells || []).map(String)] }); return new TableRow(this._i, this.getNumRows() - 1); };
  TBP.removeRow = function (r) { edit({ op: "removeRow", at: this._i, row: r | 0 }); return this; };
  function TableRow(t, r) { this._t = t; this._r = r; }
  TableRow.prototype.getType = function () { return "TABLE_ROW"; };
  TableRow.prototype.getNumCells = function () { return block(this._t).rows[this._r].length; };
  TableRow.prototype.getCell = function (c) { if (c < 0 || c >= this.getNumCells()) { throw new Error("there is no cell " + c); } return new TableCell(this._t, this._r, c); };
  TableRow.prototype.getText = function () { return block(this._t).rows[this._r].join("\t"); };
  TableRow.prototype.remove = function () { edit({ op: "removeRow", at: this._t, row: this._r }); };
  function TableCell(t, r, c) { this._t = t; this._r = r; this._c = c; }
  TableCell.prototype.getType = function () { return "TABLE_CELL"; };
  TableCell.prototype.getText = function () { return block(this._t).rows[this._r][this._c]; };
  TableCell.prototype.setText = function (s) { edit({ op: "setCell", at: this._t, row: this._r, col: this._c, text: String(s) }); return this; };
  function RangeElement(el, start, endIncl, partial) { this._e = el; this._s = start; this._x = endIncl; this._p = partial; }
  RangeElement.prototype.getElement = function () { return this._e; };
  RangeElement.prototype.isPartial = function () { return !!this._p; };
  RangeElement.prototype.getStartOffset = function () { return this._s; };
  RangeElement.prototype.getEndOffsetInclusive = function () { return this._x; };
  function DocRange(els) { this._els = els; }
  DocRange.prototype.getRangeElements = function () { return this._els.slice(); };
  function Position(el, off) { this._e = el; this._o = off; }
  Position.prototype.getElement = function () { return this._e; };
  Position.prototype.getOffset = function () { return this._o; };
  Position.prototype.insertText = function (s) { new Text(this._e._i).insertText(this._o, s); return new Text(this._e._i); };
  function Body() {}
  var BP = Body.prototype;
  BP.getType = function () { return "BODY_SECTION"; };
  BP.getText = function () { return model().blocks.map(function (b) { return b.text; }).join("\n"); };
  BP.getNumChildren = function () { return model().blocks.length; };
  BP.getChild = function (i) { var b = model().blocks[i]; if (!b) { throw new Error("there is no child " + i); } return wrap(b, i); };
  BP.getChildIndex = function (el) { return el.getIndex(); };
  function ofType(types) { return function () { var out = []; model().blocks.forEach(function (b, i) { if (types.indexOf(b.type) >= 0) { out.push(wrap(b, i)); } }); return out; }; }
  BP.getParagraphs = ofType(["paragraph", "heading"]);
  BP.getTables = ofType(["table"]);
  BP.getLists = ofType(["bulletList", "orderedList"]);
  BP.appendParagraph = function (x) { var s = x && x.getText ? x.getText() : String(x === undefined ? "" : x); return new Paragraph(edit({ op: "appendParagraph", text: s })); };
  BP.insertParagraph = function (i, x) { var s = x && x.getText ? x.getText() : String(x === undefined ? "" : x); return new Paragraph(edit({ op: "insertParagraph", at: i | 0, text: s })); };
  BP.appendListItem = function (s, numbered) { return new List(edit({ op: "appendListItem", text: String(s), ordered: !!numbered })); };
  BP.appendTable = function (cells) { return new Table(edit({ op: "appendTable", cells: (cells || [[""]]).map(function (r) { return r.map(String); }) })); };
  BP.insertTable = function (i, cells) { return new Table(edit({ op: "insertTable", at: i | 0, cells: (cells || [[""]]).map(function (r) { return r.map(String); }) })); };
  BP.appendHorizontalRule = function () { return new Element(edit({ op: "appendRule" }), "HORIZONTAL_RULE"); };
  BP.removeChild = function (el) { el.remove(); return this; };
  BP.clear = function () { edit({ op: "clear" }); return this; };
  BP.setText = function (s) { edit({ op: "clear" }); edit({ op: "setText", at: 0, text: String(s) }); return this; };
  BP.replaceText = function (pat, repl) { edit({ op: "replaceText", pattern: String(pat), replacement: String(repl) }); return this; };
  BP.findText = function (pat, from) {
    var re = new RegExp(pat), blocks = model().blocks, start = from ? from._e._i : 0;
    for (var i = start; i < blocks.length; i++) {
      if (blocks[i].type !== "paragraph" && blocks[i].type !== "heading") { continue; }
      var m = re.exec(blocks[i].text); if (m && !(from && i === start && m.index <= from._x)) { return new RangeElement(new Paragraph(i), m.index, m.index + m[0].length - 1, true); }
    }
    return null;
  };
  BP.editAsText = function () { return new Text(0); };
  function Document() {}
  var DP = Document.prototype;
  DP.getTitle = DP.getName = function () { return call("doc.info").title; };
  DP.getId = function () { return call("doc.info").id; };
  DP.getBody = function () { return new Body(); };
  DP.getText = function () { return call("doc.text"); };
  DP.append = function (t) { call("doc.append", [String(t)]); return this; };
  DP.replace = function (find, repl, all) { return call("doc.replace", [String(find), String(repl), all !== false]); };
  DP.saveAndClose = function () {};
  function pick(selected) {
    var m = model(), blocks = m.blocks;
    return { sel: (m.selection || []).map(function (s) { var b = blocks[s.block], el = wrap(b, s.block), text = b.type === "paragraph" || b.type === "heading"; return new RangeElement(el, text ? s.start : 0, text ? Math.max(s.end - 1, s.start) : (b.text.length ? b.text.length - 1 : 0), s.partial); }), cur: m.cursor ? new Position(wrap(blocks[m.cursor.block], m.cursor.block), m.cursor.offset) : null };
  }
  DP.getSelection = function () { var p = pick(); return p.sel.length ? new DocRange(p.sel) : null; };
  DP.getCursor = function () { return pick().cur; };
  g.Docs = { active: function () { return new Document(); }, getActiveDocument: function () { return new Document(); }, ParagraphHeading: ENUM };
  g.DocumentApp = g.Docs;
})(globalThis);
