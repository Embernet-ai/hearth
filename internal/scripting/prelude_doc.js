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

  g.Docs = {
    active: function () {
      return {
        getTitle: function () { return call("doc.info").title; },
        getId: function () { return call("doc.info").id; },
        getText: function () { return call("doc.text"); },
        append: function (t) { call("doc.append", [String(t)]); return this; },
        replace: function (find, repl, all) { return call("doc.replace", [String(find), String(repl), all !== false]); },
      };
    },
  };
  g.DocumentApp = g.Docs;
})(globalThis);
