// The spreadsheet's rules in the browser: working out formulas, and applying and rebasing edits. Each rule is the one in
// internal/sheets (grid.go and formula.go); internal/collab/testdata/sheet-vectors.json holds the answers both are tested against.
(function () {
  "use strict";
  var MAX_ROWS = 100000, MAX_COLS = 18278;

  // ---- addresses ----
  function colName(c) { var s = ""; while (c >= 0) { s = String.fromCharCode(65 + (c % 26)) + s; c = Math.floor(c / 26) - 1; } return s; }
  function colIndex(s) { if (!s) { return -1; } var n = 0; for (var i = 0; i < s.length; i++) { var k = s.charCodeAt(i); if (k < 65 || k > 90) { return -1; } n = n * 26 + (k - 64); } return n - 1; }
  var addrRE = /^([A-Z]{1,3})([0-9]{1,6})$/;
  function parseAddr(a) { var m = addrRE.exec(a); if (!m) { return null; } var r = parseInt(m[2], 10), c = colIndex(m[1]); if (r < 1 || c < 0) { return null; } return { r: r - 1, c: c }; }
  function addr(r, c) { return colName(c) + (r + 1); }

  // ---- values ----
  var E = { DIV: "#DIV/0!", VALUE: "#VALUE!", REF: "#REF!", NAME: "#NAME?", NUM: "#NUM!", CIRC: "#CIRC!", NA: "#N/A", PARSE: "#ERROR!" };
  var EMPTY = { k: "" };
  function num(n) { return { k: "n", n: n }; }
  function txt(s) { return { k: "s", s: s }; }
  function bool(b) { return { k: "b", n: b ? 1 : 0 }; }
  function err(c) { return { k: "e", s: c }; }
  var numRE = /^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$/;
  function fromTyped(s) {
    var t = s.trim();
    if (s === "") { return EMPTY; }
    if (numRE.test(t)) { var f = parseFloat(t); if (!isNaN(f)) { return num(f); } }
    if (t.toLowerCase() === "true") { return bool(true); }
    if (t.toLowerCase() === "false") { return bool(false); }
    return txt(s);
  }
  function formatNum(f) {
    if (f === 0) { return "0"; }
    var a = Math.abs(f);
    if (a >= 1e15 || a < 1e-6) { return f.toExponential().replace(/e([+-])(\d)$/, function (_, sg, d) { return "e" + sg + "0" + d; }); }
    var s = String(f);
    return s.indexOf("e") >= 0 ? f.toFixed(20).replace(/0+$/, "").replace(/\.$/, "") : s;
  }
  function text(v) {
    switch (v.k) {
      case "n": return formatNum(v.n);
      case "s": return v.s.charAt(0) === "\uE000" ? shown(v.s) : v.s;
      case "e": return v.s;
      case "b": return v.n ? "TRUE" : "FALSE";
    }
    return "";
  }
  // a SPARKLINE or IMAGE answer is text that starts with a private marker and holds the drawing as JSON
  function drawnOf(s) { if (typeof s !== "string" || s.charAt(0) !== "\uE000") { return null; } try { return JSON.parse(s.slice(1)); } catch (_) { return null; } }
  function shown(s) { var d = drawnOf(s); return d && d.t === "image" ? d.u : ""; }
  function number(v) {
    switch (v.k) {
      case "": return [0, ""];
      case "n": case "b": return [v.n, ""];
      case "e": return [0, v.s];
    }
    var t = v.s.trim();
    if (numRE.test(t)) { var f = parseFloat(t); if (!isNaN(f)) { return [f, ""]; } }
    return [0, E.VALUE];
  }
  function truth(v) {
    switch (v.k) {
      case "": return [false, ""];
      case "n": case "b": return [v.n !== 0, ""];
      case "e": return [false, v.s];
    }
    var l = v.s.toLowerCase();
    if (l === "true") { return [true, ""]; }
    if (l === "false") { return [false, ""]; }
    return [false, E.VALUE];
  }

  // ---- parsing ----
  function Parser(s) { this.s = s; this.i = 0; this.err = false; }
  Parser.prototype.ws = function () { while (this.i < this.s.length && (this.s[this.i] === " " || this.s[this.i] === "\t")) { this.i++; } };
  Parser.prototype.peek = function (t) { this.ws(); return this.s.startsWith(t, this.i); };
  Parser.prototype.eat = function (t) { if (this.peek(t)) { this.i += t.length; return true; } return false; };
  Parser.prototype.cmp = function () {
    var l = this.cat();
    for (;;) {
      var op = "", ops = ["<=", ">=", "<>", "=", "<", ">"];
      for (var k = 0; k < ops.length; k++) { if (this.peek(ops[k])) { op = ops[k]; break; } }
      if (!op) { return l; }
      this.i += op.length;
      l = { k: "o", s: op, a: l, b: this.cat() };
    }
  };
  Parser.prototype.cat = function () { var l = this.add(); while (this.eat("&")) { l = { k: "o", s: "&", a: l, b: this.add() }; } return l; };
  Parser.prototype.add = function () {
    var l = this.mul();
    for (;;) {
      if (this.eat("+")) { l = { k: "o", s: "+", a: l, b: this.mul() }; }
      else if (this.eat("-")) { l = { k: "o", s: "-", a: l, b: this.mul() }; }
      else { return l; }
    }
  };
  Parser.prototype.mul = function () {
    var l = this.pow();
    for (;;) {
      if (this.eat("*")) { l = { k: "o", s: "*", a: l, b: this.pow() }; }
      else if (this.eat("/")) { l = { k: "o", s: "/", a: l, b: this.pow() }; }
      else { return l; }
    }
  };
  Parser.prototype.pow = function () { var l = this.unary(); while (this.eat("^")) { l = { k: "o", s: "^", a: l, b: this.unary() }; } return l; };
  Parser.prototype.unary = function () {
    if (this.eat("-")) { return { k: "u", a: this.unary() }; }
    if (this.eat("+")) { return this.unary(); }
    return this.postfix();
  };
  Parser.prototype.postfix = function () { var n = this.atom(); while (this.eat("%")) { n = { k: "p", a: n }; } return n; };
  var tokRef = /^\$?[A-Za-z]{1,3}\$?[0-9]{1,6}/, tokName = /^[A-Za-z_][A-Za-z0-9_.]*/, tokNum = /^([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?/;
  function isNameChar(c) { return /[A-Za-z0-9_.]/.test(c); }
  function clean(s) { return s.replace(/\$/g, "").toUpperCase(); }
  Parser.prototype.atom = function () {
    this.ws();
    if (this.i >= this.s.length) { this.err = true; return { k: "n", n: 0 }; }
    var rest = this.s.slice(this.i), m;
    if (rest[0] === "(") {
      this.i++;
      var n = this.cmp();
      if (!this.eat(")")) { this.err = true; }
      return n;
    }
    if (rest[0] === '"') {
      var b = "", j = 1;
      while (j < rest.length) {
        if (rest[j] === '"') {
          if (rest[j + 1] === '"') { b += '"'; j += 2; continue; }
          this.i += j + 1;
          return { k: "s", s: b };
        }
        b += rest[j]; j++;
      }
      this.err = true; this.i = this.s.length;
      return { k: "s", s: "" };
    }
    if (rest.startsWith("#REF!")) { this.i += 5; return { k: "x", s: E.REF }; }
    if ((m = tokNum.exec(rest))) { this.i += m[0].length; return { k: "n", n: parseFloat(m[0]) }; }
    if ((m = tokRef.exec(rest)) && (rest.length === m[0].length || (!isNameChar(rest[m[0].length]) && rest[m[0].length] !== "("))) {
      this.i += m[0].length;
      var a = clean(m[0]);
      if (this.peek(":")) {
        var save = this.i;
        this.i++;
        var m2 = tokRef.exec(this.s.slice(this.i));
        if (m2) { this.i += m2[0].length; return { k: "g", r1: a, r2: clean(m2[0]) }; }
        this.i = save;
      }
      return { k: "r", r1: a };
    }
    if ((m = tokName.exec(rest))) {
      this.i += m[0].length;
      var up = m[0].toUpperCase();
      if (this.eat("(")) {
        var args = [];
        if (!this.eat(")")) {
          for (;;) {
            args.push(this.cmp());
            if (this.eat(",")) { continue; }
            if (!this.eat(")")) { this.err = true; }
            break;
          }
        }
        return { k: "f", s: up, args: args };
      }
      if (up === "TRUE") { return { k: "b", n: 1 }; }
      if (up === "FALSE") { return { k: "b", n: 0 }; }
      return { k: "x", s: E.NAME };
    }
    this.err = true; this.i = this.s.length;
    return { k: "x", s: E.PARSE };
  };

  // ---- evaluating ----
  function compare(a, b) {
    function rank(v) { return (v.k === "" || v.k === "n") ? 0 : v.k === "s" ? 1 : 2; }
    var ra = rank(a), rb = rank(b);
    if (ra !== rb) { return ra - rb; }
    if (ra === 1) { var x = a.s.toLowerCase(), y = b.s.toLowerCase(); return x < y ? -1 : x > y ? 1 : 0; }
    var p = a.n || 0, q = b.n || 0;
    return p < q ? -1 : p > q ? 1 : 0;
  }
  var critRE = /^(<=|>=|<>|=|<|>)(.*)$/;
  function matches(v, crit) {
    if (crit.k === "s") {
      var m = critRE.exec(crit.s);
      if (m) {
        var want = fromTyped(m[2]), c = compare(v, want), same = (v.k === "n") === (want.k === "n");
        switch (m[1]) {
          case "=": return same && c === 0;
          case "<>": return !same || c !== 0;
          case "<": return same && c < 0;
          case ">": return same && c > 0;
          case "<=": return same && c <= 0;
        }
        return same && c >= 0;
      }
    }
    return v.k === crit.k && compare(v, crit) === 0;
  }

  // The formula engine is the Go one, the same code the server runs, compiled for the browser (cmd/sheetswasm). Until it
  // has loaded, or where it cannot (an old browser), the engine below answers. The Go side keeps one sheet open: it is
  // sent whole once, then only the cells an edit changed (found by comparing the new grid with the one it last saw; a
  // grid is replaced by an edit and never changed), and the page asks it for the cells it is drawing, one at a time.
  var engine = { ready: false, loading: false, waiting: [], base: "", root: null, shape: "", spills: 0, feeds: {}, customs: [] };
  try { var me = document.currentScript; if (me && me.src) { engine.base = me.src.slice(0, me.src.lastIndexOf("/") + 1); } } catch (_) { /* a page with no current script keeps the fallback */ }
  function loadEngine(cb) {
    if (engine.ready) { if (cb) { cb(); } return; }
    if (cb) { engine.waiting.push(cb); }
    if (engine.loading || !engine.base || typeof WebAssembly === "undefined") { return; }
    engine.loading = true;
    var tag = document.createElement("script");
    tag.src = engine.base + "wasm_exec.js";
    tag.onload = function () {
      var go = new window.Go();
      var fetched = fetch(engine.base + "sheets.wasm");
      var inst = WebAssembly.instantiateStreaming ? WebAssembly.instantiateStreaming(fetched, go.importObject) : fetched.then(function (r) { return r.arrayBuffer(); }).then(function (b) { return WebAssembly.instantiate(b, go.importObject); });
      inst.then(function (r) {
        go.run(r.instance);
        engine.ready = typeof window.hearthSheetsOpen === "function";
        var w = engine.waiting; engine.waiting = [];
        if (engine.ready) { w.forEach(function (f) { f(); }); }
      }).catch(function () { engine.loading = false; });
    };
    tag.onerror = function () { engine.loading = false; };
    document.head.appendChild(tag);
  }
  var SEP_REC = "\x1e", SEP_FLD = "\x1f", escRE = /[\x1d-\x1f]/, escAll = /[\x1d-\x1f]/g;
  function escCompact(v) { return escRE.test(v) ? v.replace(escAll, function (ch) { return "\x1d" + (ch === "\x1d" ? "0" : ch === "\x1e" ? "1" : "2"); }) : v; }
  function tabList(root) { return [root].concat(root.tabs || []); }
  function shapeOf(root) {
    var t = tabList(root);
    // the rules ride with the shape: conditional formatting and validation read cells, so the engine needs them
    function ruled(x) { return { id: x.id, name: x.name, rows: x.rows, cols: x.cols, cond: x.cond, valid: x.valid, pivots: x.pivots, slicers: x.slicers }; }
    var top = ruled(root); delete top.id; top.names = root.names; top.funcs = root.funcs; top.settings = root.settings;
    if (engine.customs.length) { top.customs = engine.customs; } // the functions the sheet's script defines: the engine asks the server for their answers
    top.tabs = t.slice(1).map(ruled);
    return JSON.stringify(top);
  }
  function allCells(root) {
    var out = [];
    tabList(root).forEach(function (t, i) {
      var id = i === 0 ? "" : t.id;
      for (var k in t.cells) { var v = t.cells[k].v; if (v) { out.push(id + SEP_FLD + k + SEP_FLD + escCompact(v) + SEP_REC); } }
    });
    return out.join("");
  }
  // the cells whose text differs between the grid the engine holds and this one
  function changedCells(was, now) {
    var out = [], prev = {};
    tabList(was).forEach(function (t, i) { prev[i === 0 ? "" : t.id] = t; });
    tabList(now).forEach(function (t, i) {
      var id = i === 0 ? "" : t.id, p = prev[id] ? prev[id].cells : {}, k, v;
      for (k in t.cells) { v = t.cells[k].v || ""; if ((p[k] ? p[k].v || "" : "") !== v) { out.push(id + SEP_FLD + k + SEP_FLD + escCompact(v) + SEP_REC); } }
      for (k in p) { if (!t.cells[k] && p[k].v) { out.push(id + SEP_FLD + k + SEP_FLD + SEP_REC); } }
    });
    return out.join("");
  }
  // sync makes the Go side hold root, sending the whole sheet when its shape changed and the changed cells when not
  function sync(root) {
    if (engine.frozen && engine.root) { return true; }
    if (engine.root === root) { return true; }
    var shape = shapeOf(root), r;
    try {
      if (engine.root && engine.shape === shape) { r = window.hearthSheetsPatch(root._delta && root._delta.from === engine.root ? root._delta.text : changedCells(engine.root, root)); }
      else {
        r = window.hearthSheetsOpen(shape, allCells(root));
        var kept = Object.keys(engine.feeds).map(function (k) { return engine.feeds[k]; }); // a new session starts with no answers; hand back the ones already fetched
        if (kept.length && typeof window.hearthSheetsFeed === "function") { r = window.hearthSheetsFeed(JSON.stringify(kept)); }
      }
    } catch (_) { engine.root = null; return false; }
    if (r === "!") { engine.root = null; return false; }
    engine.root = root; engine.shape = shape; engine.spills = parseInt(r, 10) || 0;
    if (engine.thaw) { engine.thaw = false; engine.frozen = engine.manual; }
    return true;
  }
  // Manual calculation (File > Settings): the engine keeps the answers it last worked out, whatever is edited, until calcNow
  function setManual(root, on) {
    engine.manual = !!on;
    if (!on) { engine.frozen = false; return; }
    if (!engine.frozen && engine.ready) { if (sync(root)) { engine.frozen = true; } }
  }
  // setCustoms names the functions the sheet's script defines; the engine then treats a call to one as a request for the server's answer. It reports whether the list changed.
  function setCustoms(names) {
    var list = (names || []).map(function (n) { return String(n).toUpperCase(); }).sort(), same = list.join(",") === engine.customs.join(",");
    if (same) { return false; }
    engine.customs = list; engine.root = null; // the shape carries the list, so the next sync opens the sheet again
    Object.keys(engine.feeds).forEach(function (k) { if (k.indexOf("CUSTOM:") === 0) { delete engine.feeds[k]; } });
    return true;
  }
  function calcNow() { engine.frozen = false; engine.root = null; engine.thaw = true; }
  // wanted is what the formulas of root asked for from outside the sheet (IMPORT and AI), not yet answered; feed hands answers back
  function wanted(root) {
    if (!engine.ready || typeof window.hearthSheetsWanted !== "function" || !sync(root)) { return []; }
    try { return JSON.parse(window.hearthSheetsWanted()).filter(function (q) { return !engine.feeds[q.k]; }); } catch (_) { return []; }
  }
  function feed(answers) {
    if (!engine.ready || typeof window.hearthSheetsFeed !== "function") { return; }
    answers.forEach(function (a) { engine.feeds[a.k] = a; });
    var r = window.hearthSheetsFeed(JSON.stringify(answers));
    engine.spills = parseInt(r, 10) || 0;
  }
  // handle is what an Eval asks one tab of one sheet through; null where the engine is not there
  function engineValue(r) {
    if (r === "") { return null; }
    var k = r.charAt(0), rest = r.slice(1);
    if (k === "n") { var fi = rest.indexOf("\x1f"), f = parseFloat(fi < 0 ? rest : rest.slice(0, fi)), nv = isNaN(f) ? err(E.NUM) : num(f); if (fi >= 0 && nv.k === "n") { nv.fm = rest.slice(fi + 1); } return nv; }
    if (k === "s") { return txt(rest); }
    if (k === "b") { return bool(rest === "1"); }
    return err(rest);
  }
  function engineHandle(root, tab) {
    if (!engine.ready || !sync(root)) { return null; }
    return {
      // get is the worked out cell, or null for an empty one; any says whether array formulas filled cells beside their own
      get: function (a) {
        if (!sync(root)) { return undefined; }
        return engineValue(window.hearthSheetsGet(tab, a));
      },
      // many is a list of addresses worked out in one crossing; an answer is null for an empty cell
      many: function (addrs) {
        if (!sync(root)) { return null; }
        var parts = window.hearthSheetsGetMany(tab, addrs.join(" ")).split(SEP_REC), out = new Array(addrs.length);
        for (var i = 0; i < addrs.length; i++) { out[i] = engineValue(parts[i]); }
        return out;
      },
      // look is the conditional formatting look of a cell, null when no rule gives it one
      look: function (a) {
        if (!sync(root)) { return null; }
        var r = window.hearthSheetsLook(tab, a);
        return r ? JSON.parse(r) : null;
      },
      // check says whether text may go in a cell: ok, warn or no, and the rule's help text
      check: function (a, t) {
        if (!sync(root) || typeof window.hearthSheetsCheck !== "function") { return { s: "ok", help: "" }; }
        var r = window.hearthSheetsCheck(tab, a, t), i = r.indexOf("\t");
        return i < 0 ? { s: r, help: "" } : { s: r.slice(0, i), help: r.slice(i + 1) };
      },
      any: function () { return sync(root) && engine.spills > 0; }
    };
  }

  // Eval works out one tab: g is that tab's grid; root and tab say where it sits when the sheet has several, so the
  // Go engine's answers for that tab are the ones used.
  function Eval(g, root, tab) { this.g = g; this.memo = {}; this.stack = {}; this.asts = {}; this.pre = engineHandle(root || g, tab || ""); }
  // warm works out a list of cells in one go and keeps the answers, so drawing them does not cross into the engine once each
  Eval.prototype.warm = function (addrs) {
    if (!this.pre) { return; }
    var want = [], self = this;
    addrs.forEach(function (a) { var c = self.g.cells[a]; if (c && c.v && c.v[0] === "=" && !Object.prototype.hasOwnProperty.call(self.memo, a)) { want.push(a); } });
    if (!want.length) { return; }
    var got = this.pre.many(want);
    if (!got) { return; }
    for (var i = 0; i < want.length; i++) { if (got[i] !== undefined) { this.memo[want[i]] = got[i] === null ? num(0) : got[i]; } }
  };
  Eval.prototype.cell = function (a) {
    if (Object.prototype.hasOwnProperty.call(this.memo, a)) { return this.memo[a]; }
    var c = this.g.cells[a];
    if (!c || !c.v) { // an empty cell may still hold what an array formula above or beside it spilled
      if (this.pre && this.pre.any()) { var sp = this.pre.get(a); if (sp) { return sp; } }
      return EMPTY;
    }
    if (c.v[0] !== "=") { var t = fromTyped(c.v); this.memo[a] = t; return t; }
    if (this.pre) { var p = this.pre.get(a); if (p !== undefined) { var w = p === null ? num(0) : p; this.memo[a] = w; return w; } }
    if (this.stack[a]) { return err(E.CIRC); }
    this.stack[a] = true;
    var v = this.formula(c.v.slice(1));
    delete this.stack[a];
    if (v.k === "") { v = num(0); }
    this.memo[a] = v;
    return v;
  };
  Eval.prototype.formula = function (src) {
    var n = this.asts[src];
    if (!n) {
      var p = new Parser(src);
      n = p.cmp();
      p.ws();
      if (p.err || p.i < p.s.length) { n = { k: "x", s: E.PARSE }; }
      this.asts[src] = n;
    }
    return this.eval(n);
  };
  Eval.prototype.eval = function (n) {
    switch (n.k) {
      case "n": return num(n.n);
      case "s": return txt(n.s);
      case "b": return bool(n.n !== 0);
      case "x": return err(n.s);
      case "r": return this.cell(n.r1);
      case "g": return err(E.VALUE);
      case "p": { var v = this.eval(n.a), f = number(v); return f[1] ? err(f[1]) : num(f[0] / 100); }
      case "u": { var w = this.eval(n.a), h = number(w); return h[1] ? err(h[1]) : num(-h[0]); }
      case "o": return this.binary(n);
      case "f": return this.call(n);
    }
    return err(E.PARSE);
  };
  Eval.prototype.binary = function (n) {
    var a = this.eval(n.a), b = this.eval(n.b);
    if (a.k === "e") { return a; }
    if (b.k === "e") { return b; }
    if (n.s === "&") { return txt(text(a) + text(b)); }
    if (["=", "<>", "<", ">", "<=", ">="].indexOf(n.s) >= 0) {
      var c = compare(a, b);
      switch (n.s) {
        case "=": return bool(c === 0);
        case "<>": return bool(c !== 0);
        case "<": return bool(c < 0);
        case ">": return bool(c > 0);
        case "<=": return bool(c <= 0);
      }
      return bool(c >= 0);
    }
    var x = number(a); if (x[1]) { return err(x[1]); }
    var y = number(b); if (y[1]) { return err(y[1]); }
    switch (n.s) {
      case "+": return num(x[0] + y[0]);
      case "-": return num(x[0] - y[0]);
      case "*": return num(x[0] * y[0]);
      case "/": return y[0] === 0 ? err(E.DIV) : num(x[0] / y[0]);
      case "^": { var r = Math.pow(x[0], y[0]); return (isNaN(r) || !isFinite(r)) ? err(E.NUM) : num(r); }
    }
    return err(E.PARSE);
  };
  Eval.prototype.range = function (n) {
    var p = parseAddr(n.r1), q = parseAddr(n.r2);
    if (!p || !q) { return { v: [err(E.REF)], rows: 1, cols: 1 }; }
    var r1 = Math.min(p.r, q.r), r2 = Math.max(p.r, q.r), c1 = Math.min(p.c, q.c), c2 = Math.max(p.c, q.c);
    if ((r2 - r1 + 1) * (c2 - c1 + 1) > 250000) { return { v: [err(E.VALUE)], rows: 1, cols: 1 }; }
    var out = [];
    for (var r = r1; r <= r2; r++) { for (var c = c1; c <= c2; c++) { out.push(this.cell(addr(r, c))); } }
    return { v: out, rows: r2 - r1 + 1, cols: c2 - c1 + 1 };
  };
  Eval.prototype.flat = function (args, nums) {
    var out = [];
    for (var k = 0; k < args.length; k++) {
      var a = args[k];
      if (a.k === "g") {
        var vs = this.range(a).v;
        for (var j = 0; j < vs.length; j++) {
          var v = vs[j];
          if (v.k === "e") { return { err: v.s }; }
          if (nums && v.k !== "n") { continue; }
          if (!nums && v.k === "") { continue; }
          out.push(v);
        }
        continue;
      }
      var w = this.eval(a);
      if (w.k === "e") { return { err: w.s }; }
      if (nums) {
        if (w.k === "") { continue; }
        var f = number(w);
        if (f[1]) { return { err: f[1] }; }
        w = num(f[0]);
      }
      out.push(w);
    }
    return { v: out };
  };
  Eval.prototype.call = function (n) {
    var self = this, args = n.args;
    function arg(i) { return i < args.length ? args[i] : null; }
    function numArg(a) { return number(self.eval(a)); }
    switch (n.s) {
      case "SUM": case "AVERAGE": case "MIN": case "MAX": case "PRODUCT": case "MEDIAN": case "COUNT": case "COUNTA": {
        var fl = this.flat(args, n.s !== "COUNTA");
        if (fl.err) { return err(fl.err); }
        var vs = fl.v;
        if (n.s === "COUNT" || n.s === "COUNTA") { return num(vs.length); }
        if (vs.length === 0) { return (n.s === "SUM" || n.s === "PRODUCT") ? num(0) : err(E.DIV); }
        var t, i;
        switch (n.s) {
          case "SUM": case "AVERAGE": t = 0; for (i = 0; i < vs.length; i++) { t += vs[i].n; } return num(n.s === "AVERAGE" ? t / vs.length : t);
          case "PRODUCT": t = 1; for (i = 0; i < vs.length; i++) { t *= vs[i].n; } return num(t);
          case "MIN": t = vs[0].n; for (i = 0; i < vs.length; i++) { t = Math.min(t, vs[i].n); } return num(t);
          case "MAX": t = vs[0].n; for (i = 0; i < vs.length; i++) { t = Math.max(t, vs[i].n); } return num(t);
        }
        var f = vs.map(function (v) { return v.n; }).sort(function (a, b) { return a - b; });
        return num(f.length % 2 === 1 ? f[(f.length - 1) / 2] : (f[f.length / 2 - 1] + f[f.length / 2]) / 2);
      }
      case "IF": {
        if (!arg(0)) { return err(E.VALUE); }
        var c = truth(this.eval(arg(0)));
        if (c[1]) { return err(c[1]); }
        if (c[0]) { return arg(1) ? this.eval(arg(1)) : bool(true); }
        return arg(2) ? this.eval(arg(2)) : bool(false);
      }
      case "IFERROR": {
        if (!arg(0) || !arg(1)) { return err(E.VALUE); }
        var v0 = this.eval(arg(0));
        return v0.k === "e" ? this.eval(arg(1)) : v0;
      }
      case "AND": case "OR": {
        var acc = n.s === "AND";
        for (var k = 0; k < args.length; k++) {
          var list = args[k].k === "g" ? this.range(args[k]).v : [this.eval(args[k])];
          for (var j = 0; j < list.length; j++) {
            if (list[j].k === "") { continue; }
            var b = truth(list[j]);
            if (b[1]) { return err(b[1]); }
            acc = n.s === "AND" ? (acc && b[0]) : (acc || b[0]);
          }
        }
        return bool(acc);
      }
      case "NOT": { if (!arg(0)) { return err(E.VALUE); } var nb = truth(this.eval(arg(0))); return nb[1] ? err(nb[1]) : bool(!nb[0]); }
      case "ABS": case "SQRT": case "INT": case "ROUND": case "POWER": case "MOD": {
        if (!arg(0)) { return err(E.VALUE); }
        var x = numArg(arg(0)); if (x[1]) { return err(x[1]); }
        var y = [0, ""];
        if (arg(1)) { y = numArg(arg(1)); if (y[1]) { return err(y[1]); } }
        switch (n.s) {
          case "ABS": return num(Math.abs(x[0]));
          case "SQRT": return x[0] < 0 ? err(E.NUM) : num(Math.sqrt(x[0]));
          case "INT": return num(Math.floor(x[0]));
          case "ROUND": { var p = Math.pow(10, y[0]); return num(Math.sign(x[0]) * Math.round(Math.abs(x[0]) * p) / p); }
          case "POWER": { var r = Math.pow(x[0], y[0]); return (isNaN(r) || !isFinite(r)) ? err(E.NUM) : num(r); }
        }
        return y[0] === 0 ? err(E.DIV) : num(x[0] - y[0] * Math.floor(x[0] / y[0]));
      }
      case "CONCAT": case "CONCATENATE": {
        var s = "";
        for (var q = 0; q < args.length; q++) {
          var items = args[q].k === "g" ? this.range(args[q]).v : [this.eval(args[q])];
          for (var z = 0; z < items.length; z++) { if (items[z].k === "e") { return items[z]; } s += text(items[z]); }
        }
        return txt(s);
      }
      case "LEN": case "UPPER": case "LOWER": case "TRIM": case "LEFT": case "RIGHT": case "MID": {
        if (!arg(0)) { return err(E.VALUE); }
        var tv = this.eval(arg(0));
        if (tv.k === "e") { return tv; }
        var str = text(tv), r = Array.from(str);
        var cnt = function (i, def) {
          if (!arg(i)) { return [def, ""]; }
          var f2 = numArg(arg(i));
          return (f2[1] || f2[0] < 0) ? [0, E.VALUE] : [Math.trunc(f2[0]), ""];
        };
        switch (n.s) {
          case "LEN": return num(r.length);
          case "UPPER": return txt(str.toUpperCase());
          case "LOWER": return txt(str.toLowerCase());
          case "TRIM": return txt(str.split(/\s+/).filter(Boolean).join(" "));
          case "LEFT": case "RIGHT": {
            var kk = cnt(1, 1); if (kk[1]) { return err(kk[1]); }
            var m = Math.min(kk[0], r.length);
            return txt(n.s === "LEFT" ? r.slice(0, m).join("") : r.slice(r.length - m).join(""));
          }
        }
        var st = cnt(1, 1); if (st[1] || st[0] < 1) { return err(E.VALUE); }
        var ln = cnt(2, 0); if (ln[1]) { return err(ln[1]); }
        var s0 = st[0] - 1;
        return s0 >= r.length ? txt("") : txt(r.slice(s0, Math.min(r.length, s0 + ln[0])).join(""));
      }
      case "ISBLANK": case "ISNUMBER": case "ISTEXT": {
        if (!arg(0)) { return err(E.VALUE); }
        var iv;
        if (arg(0).k === "r") { var cc = this.g.cells[arg(0).r1]; iv = (!cc || !cc.v) ? EMPTY : this.cell(arg(0).r1); } else { iv = this.eval(arg(0)); }
        if (n.s === "ISBLANK") { return bool(iv.k === ""); }
        if (n.s === "ISNUMBER") { return bool(iv.k === "n"); }
        return bool(iv.k === "s");
      }
      case "SUMIF": case "COUNTIF": {
        if (!arg(0) || !arg(1) || arg(0).k !== "g") { return err(E.VALUE); }
        var rng = this.range(arg(0)).v, crit = this.eval(arg(1));
        if (crit.k === "e") { return crit; }
        var sums = rng;
        if (n.s === "SUMIF" && arg(2) && arg(2).k === "g") { sums = this.range(arg(2)).v; }
        var tot = 0, cn = 0;
        for (var u = 0; u < rng.length; u++) { if (matches(rng[u], crit)) { cn++; if (u < sums.length && sums[u].k === "n") { tot += sums[u].n; } } }
        return num(n.s === "COUNTIF" ? cn : tot);
      }
      case "VLOOKUP": {
        if (args.length < 3 || args[1].k !== "g") { return err(E.VALUE); }
        var key = this.eval(args[0]);
        if (key.k === "e") { return key; }
        var tb = this.range(args[1]), ci = numArg(args[2]);
        if (ci[1] || Math.trunc(ci[0]) < 1 || Math.trunc(ci[0]) > tb.cols) { return err(E.REF); }
        var exact = false;
        if (args.length > 3) { var eb = truth(this.eval(args[3])); if (eb[1]) { return err(eb[1]); } exact = !eb[0]; }
        var hit = -1;
        for (var rr = 0; rr < tb.rows; rr++) {
          var cv = tb.v[rr * tb.cols];
          if (exact) { if (compare(cv, key) === 0 && cv.k === key.k) { hit = rr; break; } }
          else if (cv.k === key.k && compare(cv, key) <= 0) { hit = rr; }
        }
        return hit < 0 ? err(E.NA) : tb.v[hit * tb.cols + Math.trunc(ci[0]) - 1];
      }
    }
    return err(E.NAME);
  };

  // ---- how a value shows ----
  function group(x, dec, thousands, pre, post) {
    var neg = x < 0, p = Math.pow(10, dec);
    var r = Math.round(Math.abs(x) * p) / p;
    var s = r.toFixed(dec);
    if (thousands) {
      var parts = s.split("."), ip = parts[0], b = "";
      for (var i = 0; i < ip.length; i++) { if (i > 0 && (ip.length - i) % 3 === 0) { b += ","; } b += ip[i]; }
      s = b + (dec > 0 ? "." + parts[1] : "");
    }
    return (neg && r !== 0 ? "-" : "") + pre + s + post;
  }
  // formatted is how a value shows under the cell's number format, and the color the format asks for. The Go engine
  // writes it, so the page and the server show the same text for every format code; the few plain codes below answer
  // until the engine has loaded.
  function formatted(v, f) {
    var r = formattedRaw(v, f);
    if (r.w) { return { t: r.t, c: r.c }; } // the engine already wrote it in the sheet's locale
    if (locale !== "en-US" && v && v.k === "n" && !(f && /[ydhs]/i.test(String(f.fmt || "").replace(/\[[^\]]*\]/g, "")))) { r = { t: localize(r.t), c: r.c }; }
    return r;
  }
  var locale = "en-US";
  var englishFn = false;
  function setLocale(l, en) { locale = l || "en-US"; englishFn = !!en; }
  // a formula as the sheet's locale types it, and typed text read back into the stored English formula (internal/sheets/fnames.go)
  function formulaLocal(f, toLocal) {
    if (typeof f !== "string" || f.charAt(0) !== "=" || locale === "en-US" || !engine.ready || typeof window.hearthSheetsFormulaLocal !== "function") { return f; }
    return window.hearthSheetsFormulaLocal(f, locale, englishFn, !!toLocal);
  }
  // typed 1,5 or 1.234,5 in a comma decimal locale is the number 1.5 or 1234.5
  function typedNumber(t) {
    if (locale === "en-US" || typeof t !== "string") { return t; }
    var d = localize("1.5").charAt(1);
    if (d !== ",") { return t; }
    if (/^-?\d+,\d+$/.test(t)) { return t.replace(",", "."); }
    if (/^-?\d{1,3}(\.\d{3})+(,\d+)?$/.test(t)) { return t.replace(/\./g, "").replace(",", "."); }
    return t;
  }
  // the decimal and thousands marks of a locale, as internal/sheets/settings.go writes them
  var marksCache = {};
  function marks() {
    if (marksCache[locale]) { return marksCache[locale]; }
    var dec = ".", th = ",", base = locale.split("-")[0];
    if (engine.ready && typeof window.hearthSheetsFormat === "function") {
      var r = window.hearthSheetsFormat("#,##0.00", "n", 1234.5, "", locale), i = r.indexOf("\x1f"), t = r.slice(0, i);
      dec = t.charAt(t.length - 3); th = t.charAt(1);
      return (marksCache[locale] = [dec, th]);
    }
    if (["de", "es", "it", "pt", "nl", "tr", "pl", "ru", "sv", "fr", "da", "nb", "fi", "cs", "sk", "hu", "id", "et", "sl", "uk"].indexOf(base) >= 0) { dec = ","; th = "."; if (locale === "es-MX" || locale === "es-419") { dec = "."; th = ","; } else if (["fr-FR", "fr-CA", "sv-SE", "ru-RU", "pl-PL", "fi-FI", "cs-CZ", "sk-SK", "nb-NO", "et-EE", "uk-UA"].indexOf(locale) >= 0) { th = "\u202f"; } }
    return [dec, th];
  }
  function localize(t) {
    var m = marks(), dec = m[0], th = m[1];
    if (dec === ".") { return t; }
    return t.replace(/[.,]/g, function (ch) { return ch === "." ? dec : th; });
  }
  function formattedRaw(v, f) {
    if ((!f || !f.fmt) && v && v.k === "n" && v.fm) { f = { fmt: v.fm }; } // a number QUERY's format clause gave its own pattern
    if (!f || !f.fmt || (v.k !== "n" && v.k !== "s")) { return { t: text(v), c: "" }; }
    if (engine.ready && typeof window.hearthSheetsFormat === "function") {
      var r = window.hearthSheetsFormat(f.fmt, v.k, v.n || 0, v.s || "", locale), i = r.indexOf("\x1f");
      return { t: r.slice(0, i), c: r.slice(i + 1), w: true };
    }
    if (v.k !== "n") { return { t: text(v), c: "" }; }
    switch (f.fmt) {
      case "0": return { t: group(v.n, 0, false, "", ""), c: "" };
      case "0.00": return { t: group(v.n, 2, false, "", ""), c: "" };
      case "#,##0": return { t: group(v.n, 0, true, "", ""), c: "" };
      case "#,##0.00": return { t: group(v.n, 2, true, "", ""), c: "" };
      case "0%": return { t: group(v.n * 100, 0, false, "", "%"), c: "" };
      case "0.00%": return { t: group(v.n * 100, 2, false, "", "%"), c: "" };
      case "$#,##0.00": return { t: group(v.n, 2, true, "$", ""), c: "" };
    }
    return { t: text(v), c: "" };
  }
  function display(v, f) { return formatted(v, f).t; }

  // ---- rows and columns moving under formulas ----
  var refRE = /(\$?)([A-Z]{1,3})(\$?)([0-9]{1,6})(?::(\$?)([A-Z]{1,3})(\$?)([0-9]{1,6}))?/gi;
  function identChar(c) { return c !== undefined && /[A-Za-z0-9_.]/.test(c); }
  function moveRef(m, row, del, at, n) {
    function rd(ca, c, ra, r) { return { ca: ca, ra: ra, col: c.toUpperCase(), row: parseInt(r, 10) - 1 }; }
    function idx(p) { return row ? p.row : colIndex(p.col); }
    function set(p, v) { var q = { ca: p.ca, ra: p.ra, col: p.col, row: p.row }; if (row) { q.row = v; } else { q.col = colName(v); } return q; }
    function wr(p) { return p.ca + p.col + p.ra + (p.row + 1); }
    var a = rd(m[1], m[2], m[3], m[4]);
    if (m[6] === undefined) {
      var v = idx(a);
      if (v < at) { /* unchanged */ } else if (!del) { v += n; } else if (v < at + n) { return "#REF!"; } else { v -= n; }
      return wr(set(a, v));
    }
    var b = rd(m[5], m[6], m[7], m[8]);
    var lo = idx(a), hi = idx(b);
    if (lo > hi) { var t = lo; lo = hi; hi = t; t = a; a = b; b = t; }
    if (!del) {
      if (lo >= at) { lo += n; }
      if (hi >= at) { hi += n; }
    } else {
      if (lo >= at && hi < at + n) { return "#REF!"; }
      var shift = function (x, isHi) { if (x < at) { return x; } if (x < at + n) { return isHi ? at - 1 : at; } return x - n; };
      lo = shift(lo, false); hi = shift(hi, true);
    }
    return wr(set(a, lo)) + ":" + wr(set(b, hi));
  }
  // the tab name written just before a reference, "" when there is none
  function qualifierBefore(f, s) {
    if (s < 2 || f[s - 1] !== "!") { return ""; }
    var j;
    if (f[s - 2] === "'") {
      j = s - 3;
      while (j >= 0) { if (f[j] === "'") { if (j > 0 && f[j - 1] === "'") { j -= 2; continue; } break; } j--; }
      return j < 0 ? "" : f.slice(j + 1, s - 2).replace(/''/g, "'");
    }
    j = s - 2;
    while (j >= 0 && identChar(f[j])) { j--; }
    return f.slice(j + 1, s - 1);
  }
  function rewriteRefs(f, row, del, at, n, selfIsTarget, target) {
    if (selfIsTarget === undefined) { selfIsTarget = true; }
    var out = "", i = 0;
    while (i < f.length) {
      if (f[i] === '"') {
        var j = i + 1;
        while (j < f.length) { if (f[j] === '"') { if (f[j + 1] === '"') { j += 2; continue; } break; } j++; }
        if (j >= f.length) { j = f.length - 1; }
        out += f.slice(i, j + 1); i = j + 1; continue;
      }
      refRE.lastIndex = 0;
      var m = refRE.exec(f.slice(i));
      if (!m) { out += f.slice(i); break; }
      var q = f.slice(i).indexOf('"');
      if (q >= 0 && q < m.index) { out += f.slice(i, i + q); i += q; continue; }
      var s = i + m.index, e = s + m[0].length;
      var ok = (s === 0 || !identChar(f[s - 1])) && (e >= f.length || (!identChar(f[e]) && f[e] !== "("));
      if (!ok) { out += f.slice(i, e); i = e; continue; }
      var qn = qualifierBefore(f, s);
      if ((qn === "" && selfIsTarget) || (qn !== "" && target && qn.toLowerCase() === target.toLowerCase())) { out += f.slice(i, s) + moveRef(m, row, del, at, n); } else { out += f.slice(i, e); }
      i = e;
    }
    return out;
  }

  // ---- edits ----
  function emptyGrid() { return { rows: 100, cols: 26, cells: {} }; }
  function parse(body) {
    if (!body || !body.trim()) { return emptyGrid(); }
    var g = JSON.parse(body);
    g.cells = g.cells || {};
    if (!(g.rows >= 1)) { g.rows = 100; }
    if (!(g.cols >= 1)) { g.cols = 26; }
    return g;
  }
  function clone(g) { return JSON.parse(JSON.stringify(g)); }
  function sameFormat(f) { for (var k in f) { if (f[k]) { return false; } } return true; }
  var MAX_TABS = 50;
  function tabName(g) { return g.name || "Sheet1"; }
  function allTabs(root) { return [root].concat(root.tabs || []); }
  function tabOf(root, id) {
    if (!id) { return root; }
    var t = (root.tabs || []).filter(function (x) { return x.id === id; });
    return t.length ? t[0] : null;
  }
  function byName(root, name) {
    var f = allTabs(root).filter(function (x) { return tabName(x).toLowerCase() === String(name).toLowerCase(); });
    return f.length ? f[0] : null;
  }
  var qualRE = /(?:'((?:[^']|'')+)'|([A-Za-z_][A-Za-z0-9_.]*))!(\$?[A-Za-z]{1,3}\$?[0-9]{1,6}(?::\$?[A-Za-z]{1,3}\$?[0-9]{1,6})?)/g;
  function quoteTab(name) { return /^[A-Za-z_][A-Za-z0-9_.]*$/.test(name) && !/^[A-Za-z]{1,3}[0-9]{1,6}$/.test(name) ? name : "'" + name.replace(/'/g, "''") + "'"; }
  // rewrite the Tab!A1 references of a formula, leaving string literals alone
  function mapQualified(f, fn) {
    var out = "", i = 0;
    while (i < f.length) {
      if (f[i] === '"') {
        var j = i + 1;
        while (j < f.length) { if (f[j] === '"') { if (f[j + 1] === '"') { j += 2; continue; } break; } j++; }
        if (j >= f.length) { j = f.length - 1; }
        out += f.slice(i, j + 1); i = j + 1; continue;
      }
      var nx = f.indexOf('"', i), seg = nx >= 0 ? f.slice(i, nx) : f.slice(i);
      out += seg.replace(qualRE, function (m, q1, q2, ref) { var r = fn(q1 !== undefined ? q1.replace(/''/g, "'") : q2, ref); return r === null ? m : r; });
      i += seg.length;
    }
    return out;
  }
  function eachFormula(root, fn) {
    allTabs(root).forEach(function (t) { var k; for (k in t.cells) { var c = t.cells[k]; if (c.v && c.v[0] === "=") { c.v = fn(c.v); } } });
  }
  function checkName(root, name, self) {
    if (typeof name !== "string" || !name.trim() || name.length > 100) { throw new Error("bad name"); }
    allTabs(root).forEach(function (o) { if (o !== self && tabName(o).toLowerCase() === name.toLowerCase()) { throw new Error("name taken"); } });
  }
  function tabOp(root, op) {
    var t, i, k;
    switch (op.t) {
      case "addtab": case "duptab": {
        if ((root.tabs || []).length + 1 >= MAX_TABS || !op.id || tabOf(root, op.id) || op.id.length > 40) { throw new Error("bad tab"); }
        var name = op.name;
        if (!name) { for (i = (root.tabs || []).length + 2; ; i++) { name = "Sheet" + i; if (!byName(root, name)) { break; } } }
        checkName(root, name, null);
        var nt;
        if (op.t === "duptab") {
          var src = tabOf(root, op.tab);
          if (!src) { throw new Error("no such tab"); }
          nt = clone(src); delete nt.tabs;
          nt.cells = nt.cells || {};
        } else { nt = emptyGrid(); }
        nt.id = op.id; nt.name = name;
        root.tabs = (root.tabs || []).concat([nt]);
        return true;
      }
      case "rntab": {
        t = tabOf(root, op.tab);
        if (!t) { return true; }
        checkName(root, op.name, t);
        var old = tabName(t);
        t.name = op.name;
        eachFormula(root, function (f) { return mapQualified(f, function (q, ref) { return q.toLowerCase() === old.toLowerCase() ? quoteTab(op.name) + "!" + ref : null; }); });
        (root.names || []).forEach(function (x) { x.range = mapQualified(x.range, function (q, ref) { return q.toLowerCase() === old.toLowerCase() ? quoteTab(op.name) + "!" + ref : null; }); });
        return true;
      }
      case "deltab": {
        if (!(root.tabs || []).length) { throw new Error("last tab"); }
        t = tabOf(root, op.tab);
        if (!t) { return true; }
        var gone = tabName(t);
        if (!op.tab) {
          var next = root.tabs[0], rest = root.tabs.slice(1);
          var keptNames = root.names;
          for (k in root) { delete root[k]; }
          if (keptNames) { root.names = keptNames; }
          root.rows = next.rows; root.cols = next.cols; root.cells = next.cells;
          if (next.w) { root.w = next.w; }
          if (next.charts) { root.charts = next.charts; }
          if (next.name) { root.name = next.name; }
          if (rest.length) { root.tabs = rest; }
        } else {
          root.tabs = root.tabs.filter(function (x) { return x.id !== op.tab; });
          if (!root.tabs.length) { delete root.tabs; }
        }
        eachFormula(root, function (f) { return mapQualified(f, function (q) { return q.toLowerCase() === gone.toLowerCase() ? "#REF!" : null; }); });
        setList(root, "names", (root.names || []).filter(function (x) { return String(x.range).split("!")[0].replace(/^'|'$/g, "").toLowerCase() !== gone.toLowerCase(); }));
        return true;
      }
      case "mvtab": {
        var list = root.tabs || [];
        for (i = 0; i < list.length; i++) {
          if (list[i].id === op.tab) {
            var mv = list.splice(i, 1)[0], to = Math.min(Math.max(op.at || 0, 0), list.length);
            list.splice(to, 0, mv);
            return true;
          }
        }
        return true;
      }
      case "name": setNamed(root, op); return true;
      case "func": setFunc(root, op); return true;
      case "settings":
        if (op.settings) { if (!validSettings(op.settings)) { throw new Error("bad edit"); } root.settings = clone(op.settings); } else { delete root.settings; }
        return true;
      case "noop": return true;
    }
    return false;
  }
  function structure(g, op, selfName) {
    var row = op.axis === "r", limit = row ? MAX_ROWS : MAX_COLS, size = row ? g.rows : g.cols;
    if (op.t === "ins" && size + op.n > limit) { throw new Error("too big"); }
    var moved = {}, k;
    for (k in g.cells) {
      var p = parseAddr(k), ix = row ? p.r : p.c, r = p.r, c = p.c;
      if (ix < op.at) { /* stays */ } else if (op.t === "ins") { ix += op.n; } else if (ix < op.at + op.n) { continue; } else { ix -= op.n; }
      if (row) { r = ix; } else { c = ix; }
      moved[addr(r, c)] = g.cells[k];
    }
    g.cells = moved;
    size = op.t === "ins" ? size + op.n : Math.max(size - op.n, 1);
    if (row) { g.rows = size; } else { g.cols = size; }
    if (!row && g.w) {
      var w = {};
      for (k in g.w) {
        var i = colIndex(k);
        if (i < op.at) { /* stays */ } else if (op.t === "ins") { i += op.n; } else if (i < op.at + op.n) { continue; } else { i -= op.n; }
        w[colName(i)] = g.w[k];
      }
      g.w = w;
    }
    for (k in g.cells) { var cell = g.cells[k]; if (cell.v && cell.v[0] === "=") { cell.v = rewriteRefs(cell.v, row, op.t === "del", op.at, op.n, true, selfName); } }
    (g.charts || []).forEach(function (ch) { ch.range = rewriteRefs(ch.range, row, op.t === "del", op.at, op.n); });
    moveMerges(g, row, op);
    moveRules(g, row, op);
    moveLayout(g, row, op);
    moveProt(g, row, op);
    moveTables(g, row, op);
    moveNotes(g, row, op);
    moveSlicers(g, row, op);
    moveNotify(g, row, op);
    moveTimelines(g, row, op);
    movePivots(g, row, op.t === "del", op.at, op.n, true, selfName);
  }
  // apply returns a new grid; the one it is given is left as it was.
  function norm(op) { return { t: op.t, cells: op.cells, axis: op.axis, at: op.at || 0, n: op.n || 0, col: op.col, px: op.px || 0, chart: op.chart, id: op.id, tab: op.tab || "", name: op.name, merge: op.merge, un: op.un, cond: op.cond, rule: op.rule, keys: op.keys, header: op.header, rows: op.rows || 0, cols: op.cols || 0, filter: op.filter, pivot: op.pivot, named: op.named, prot: op.prot, table: op.table, note: op.note, ps: op.ps, color: op.color, func: op.func, settings: op.settings, dir: op.dir, slicer: op.slicer, notify: op.notify, tview: op.tview }; }
  // ---- merged blocks and the frozen edge ----
  // shiftSpan moves the span lo..hi for a row or column insert or delete; null when a delete takes all of it
  function shiftSpan(lo, hi, del, at, n) {
    if (!del) { return [lo >= at ? lo + n : lo, hi >= at ? hi + n : hi]; }
    if (lo >= at && hi < at + n) { return null; }
    function sh(x, isHi) { if (x < at) { return x; } if (x < at + n) { return isHi ? at - 1 : at; } return x - n; }
    return [sh(lo, false), sh(hi, true)];
  }
  function moveMerges(g, row, op) {
    var kept = [];
    (g.merges || []).forEach(function (m) {
      var q = { r1: m.r1, c1: m.c1, r2: m.r2, c2: m.c2 }, sp;
      if (row) { sp = shiftSpan(m.r1, m.r2, op.t === "del", op.at, op.n); if (!sp) { return; } q.r1 = sp[0]; q.r2 = sp[1]; }
      else { sp = shiftSpan(m.c1, m.c2, op.t === "del", op.at, op.n); if (!sp) { return; } q.c1 = sp[0]; q.c2 = sp[1]; }
      if (q.r1 === q.r2 && q.c1 === q.c2) { return; }
      kept.push(q);
    });
    if (kept.length) { g.merges = kept; } else { delete g.merges; }
    var key = row ? "fr" : "fc", f = g[key] || 0;
    if (f > 0) {
      if (op.t === "ins" && op.at < f) { f += op.n; } else if (op.t === "del" && op.at < f) { f -= Math.min(op.n, f - op.at); }
      if (f > 0) { g[key] = f; } else { delete g[key]; }
    }
  }
  // shiftRanges moves each range of a rule for a row or column insert or delete; "" when nothing is left
  function shiftRanges(s, row, del, at, n) {
    return s.split(",").map(function (p) { return rewriteRefs(p.trim(), row, del, at, n); }).filter(function (q) { return q && q.indexOf("#REF!") < 0; }).join(",");
  }
  function moveRules(g, row, op) {
    ["cond", "valid"].forEach(function (k) {
      if (!g[k]) { return; }
      var out = [];
      g[k].forEach(function (r) { var rg = shiftRanges(r.range, row, op.t === "del", op.at, op.n); if (rg) { r.range = rg; out.push(r); } });
      if (out.length) { g[k] = out; } else { delete g[k]; }
    });
  }

  // ---- hidden runs, groups, the filter and filter views (the rules of internal/sheets/filter.go) ----
  var MAX_HIDE = 2000, MAX_GROUPS = 500, MAX_DEPTH = 8, MAX_VIEWS = 50, MAX_LIST = 20000;
  function spanOf(op) {
    if ((op.axis !== "r" && op.axis !== "c") || !(op.at >= 0) || !(op.n >= 1)) { throw new Error("bad edit"); }
    if (op.at + op.n > (op.axis === "r" ? MAX_ROWS : MAX_COLS)) { throw new Error("bad edit"); }
    return { ax: op.axis, a: op.at, b: op.at + op.n - 1 };
  }
  function normSpans(list) {
    var s = list.map(function (x) { return { ax: x.ax, a: x.a, b: x.b }; });
    s.sort(function (x, y) { return x.ax < y.ax ? -1 : x.ax > y.ax ? 1 : x.a - y.a; });
    var out = [];
    s.forEach(function (x) { var l = out[out.length - 1]; if (l && l.ax === x.ax && x.a <= l.b + 1) { l.b = Math.max(l.b, x.b); } else { out.push(x); } });
    return out;
  }
  function setList(g, key, list) { if (list.length) { g[key] = list; } else { delete g[key]; } }
  function hideSpan(g, op) {
    var sp = spanOf(op), out = [];
    if (!op.un) { out = (g.hide || []).concat([sp]); }
    else {
      (g.hide || []).forEach(function (x) {
        if (x.ax !== sp.ax || x.b < sp.a || x.a > sp.b) { out.push(x); return; }
        if (x.a < sp.a) { out.push({ ax: x.ax, a: x.a, b: sp.a - 1 }); }
        if (x.b > sp.b) { out.push({ ax: x.ax, a: sp.b + 1, b: x.b }); }
      });
    }
    out = normSpans(out);
    if (out.length > MAX_HIDE) { throw new Error("bad edit"); }
    setList(g, "hide", out);
  }
  function groupsAt(g, ax, a, b) { var n = 0; (g.groups || []).forEach(function (x) { if (x.ax === ax && x.a <= a && x.b >= b) { n++; } }); return n; }
  function deepest(g, ax, a, b) {
    var best = 0, pts = [a];
    (g.groups || []).forEach(function (x) { if (x.ax === ax && x.a > a && x.a <= b) { pts.push(x.a); } });
    pts.forEach(function (p) { best = Math.max(best, groupsAt(g, ax, p, p)); });
    return best;
  }
  function sortGroups(list) { list.sort(function (x, y) { return x.ax !== y.ax ? (x.ax < y.ax ? -1 : 1) : x.a !== y.a ? x.a - y.a : y.b - x.b; }); return list; }
  function groupSpan(g, op) {
    var sp = spanOf(op), list = (g.groups || []).slice(), i;
    if (!op.un) {
      for (i = 0; i < list.length; i++) { if (list[i].ax === sp.ax && list[i].a === sp.a && list[i].b === sp.b) { return; } }
      if (deepest(g, sp.ax, sp.a, sp.b) >= MAX_DEPTH || list.length >= MAX_GROUPS) { return; }
      list.push({ ax: sp.ax, a: sp.a, b: sp.b });
      setList(g, "groups", sortGroups(list));
      return;
    }
    var best = -1;
    for (i = 0; i < list.length; i++) {
      var x = list[i];
      if (x.ax !== sp.ax || x.a > sp.a || x.b < sp.b) { continue; }
      if (x.a === sp.a && x.b === sp.b) { best = i; break; }
      if (best < 0 || x.b - x.a < list[best].b - list[best].a) { best = i; }
    }
    var out = [];
    if (best >= 0) { out = list.slice(0, best).concat(list.slice(best + 1)); }
    else { list.forEach(function (x2) { if (!(x2.ax === sp.ax && x2.a >= sp.a && x2.b <= sp.b)) { out.push(x2); } }); }
    setList(g, "groups", out);
  }
  function foldGroup(g, op) {
    var sp = spanOf(op);
    (g.groups || []).forEach(function (x) { if (x.ax === sp.ax && x.a === sp.a && x.b === sp.b) { if (op.un) { delete x.fold; } else { x.fold = true; } } });
  }
  function filterOk(f) {
    if (!f || !(f.r1 >= 0) || !(f.c1 >= 0) || !(f.r2 >= f.r1) || !(f.c2 >= f.c1) || f.r2 >= MAX_ROWS || f.c2 >= MAX_COLS || (f.cols || []).length > MAX_COLS) { return false; }
    return (f.cols || []).every(function (c) { return c.c >= f.c1 && c.c <= f.c2 && (c.hide || []).length <= MAX_LIST; });
  }
  function tidyFilter(f) { ["cols"].forEach(function (k) { if (f[k] && !f[k].length) { delete f[k]; } }); (f.cols || []).forEach(function (c) { if (c.hide && !c.hide.length) { delete c.hide; } }); return f; }
  function setFilter(g, op) {
    if (!op.filter) { delete g.filter; return; }
    if (!filterOk(op.filter)) { throw new Error("bad edit"); }
    var f = clone(op.filter); delete f.id; delete f.name; g.filter = tidyFilter(f);
  }
  function setView(g, op) {
    var id = op.id || (op.filter && op.filter.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    if (op.filter && (!filterOk(op.filter) || (op.filter.name || "").length > 100)) { throw new Error("bad edit"); }
    var out = [], replaced = false;
    (g.views || []).forEach(function (v) {
      if (v.id !== id) { out.push(v); return; }
      replaced = true;
      if (op.filter) { var nv = clone(op.filter); nv.id = id; out.push(tidyFilter(nv)); }
    });
    if (!replaced && op.filter) {
      if (out.length >= MAX_VIEWS) { throw new Error("bad edit"); }
      var nv2 = clone(op.filter); nv2.id = id; out.push(tidyFilter(nv2));
    }
    setList(g, "views", out);
  }
  // shiftFilter moves a filter for a row or column insert or delete; null when a delete takes all of it
  function shiftFilter(f0, row, del, at, n) {
    var f = clone(f0), sp;
    if (row) { sp = shiftSpan(f.r1, f.r2, del, at, n); if (!sp) { return null; } f.r1 = sp[0]; f.r2 = sp[1]; return f; }
    sp = shiftSpan(f.c1, f.c2, del, at, n);
    if (!sp) { return null; }
    var cols = [];
    (f.cols || []).forEach(function (c) {
      if (del && c.c >= at && c.c < at + n) { return; }
      if (c.c >= at) { c.c += del ? -n : n; }
      cols.push(c);
    });
    f.c1 = sp[0]; f.c2 = sp[1];
    if (cols.length) { f.cols = cols; } else { delete f.cols; }
    return f;
  }
  function moveLayout(g, row, op) {
    var ax = row ? "r" : "c", del = op.t === "del", sp;
    var hide = [];
    (g.hide || []).forEach(function (s) {
      var x = { ax: s.ax, a: s.a, b: s.b };
      if (x.ax === ax) { sp = shiftSpan(x.a, x.b, del, op.at, op.n); if (!sp) { return; } x.a = sp[0]; x.b = sp[1]; }
      hide.push(x);
    });
    setList(g, "hide", normSpans(hide));
    var groups = [];
    (g.groups || []).forEach(function (x) {
      if (x.ax === ax) { sp = shiftSpan(x.a, x.b, del, op.at, op.n); if (!sp) { return; } x.a = sp[0]; x.b = sp[1]; }
      groups.push(x);
    });
    setList(g, "groups", sortGroups(groups));
    if (g.filter) { var nf = shiftFilter(g.filter, row, del, op.at, op.n); if (nf) { g.filter = nf; } else { delete g.filter; } }
    var views = [];
    (g.views || []).forEach(function (v) { var nv = shiftFilter(v, row, del, op.at, op.n); if (nv) { views.push(nv); } });
    setList(g, "views", views);
  }
  // hiddenAxis lists the rows ("r") or columns ("c") a hidden run or a folded group keeps out of sight
  function hiddenAxis(g, ax) {
    var out = {};
    (g.hide || []).forEach(function (s) { if (s.ax === ax) { for (var i = s.a; i <= s.b; i++) { out[i] = true; } } });
    (g.groups || []).forEach(function (x) { if (x.ax === ax && x.fold) { for (var i = x.a; i <= x.b; i++) { out[i] = true; } } });
    return out;
  }
  function dateSerial(t) {
    var m = isoRE.exec(t), y, mo, d;
    if (m) { y = +m[1]; mo = +m[2]; d = +m[3]; }
    else { m = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(t); if (!m) { return null; } mo = +m[1]; d = +m[2]; y = +m[3]; }
    return Date.UTC(y, mo - 1, d) / 86400000 + 25569;
  }
  function numOf(s) {
    var t = String(s).trim();
    if (numRE.test(t)) { var f = parseFloat(t); return isNaN(f) ? null : f; }
    return dateSerial(t);
  }
  function condMatch(e, k, v1, v2, r, c, v, top) {
    var tx = text(v), n1 = numOf(v1), n2 = numOf(v2), isNum = v.k === "n", lo = tx.toLowerCase(), l1 = String(v1 || "").toLowerCase();
    switch (k) {
      case "empty": return v.k === "" || tx === "";
      case "nempty": return !(v.k === "" || tx === "");
      case "gt": return isNum && n1 !== null && v.n > n1;
      case "gte": return isNum && n1 !== null && v.n >= n1;
      case "lt": return isNum && n1 !== null && v.n < n1;
      case "lte": return isNum && n1 !== null && v.n <= n1;
      case "eq": case "is": return n1 !== null && isNum ? v.n === n1 : lo === l1;
      case "ne": return n1 !== null && isNum ? v.n !== n1 : lo !== l1;
      case "between": return isNum && n1 !== null && n2 !== null && v.n >= Math.min(n1, n2) && v.n <= Math.max(n1, n2);
      case "nbetween": return isNum && n1 !== null && n2 !== null && (v.n < Math.min(n1, n2) || v.n > Math.max(n1, n2));
      case "contains": return l1 !== "" && lo.indexOf(l1) >= 0;
      case "ncontains": return lo.indexOf(l1) < 0;
      case "begins": return lo.indexOf(l1) === 0;
      case "ends": return lo.length >= l1.length && lo.slice(lo.length - l1.length) === l1;
      case "formula": { var f = String(v1 || "").trim().replace(/^=/, ""), t = truth(e.formula(shiftFormula(f, r - top, 0))); return t[0] && !t[1]; }
      case "dateis": case "datebefore": case "dateafter": {
        var day = isNum ? Math.floor(v.n) : dateSerial(tx.trim());
        if (day === null) { return false; }
        var w = dateWindow(v1, v2, new Date());
        if (!w) { return false; }
        return k === "dateis" ? day >= w[0] && day <= w[1] : k === "datebefore" ? day < w[0] : day > w[1];
      }
    }
    return false;
  }
  // dateWindow is the run of days a date rule names (today, tomorrow, yesterday, in the past week, month or year, or one exact date), first and last day numbers
  function dateWindow(when, exact, now) {
    var ser = function (d) { return Math.floor(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()) / 86400000) + 25569; }, t = ser(now);
    switch (when || "today") {
      case "today": return [t, t];
      case "tomorrow": return [t + 1, t + 1];
      case "yesterday": return [t - 1, t - 1];
      case "week": return [t - 7, t];
      case "month": return [ser(new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 1, now.getUTCDate()))), t];
      case "year": return [ser(new Date(Date.UTC(now.getUTCFullYear() - 1, now.getUTCMonth(), now.getUTCDate()))), t];
      case "exact": { var d = dateSerial(String(exact || "").trim()); return d === null ? null : [d, d]; }
    }
    return null;
  }
  // filterHidden is the rows a filter turns away, from what the cells show; the header row always shows
  function filterHidden(g, f, e) {
    var out = {};
    if (!f || !(f.cols || []).length) { return out; }
    for (var r = f.r1 + 1; r <= f.r2; r++) {
      for (var i = 0; i < f.cols.length; i++) {
        var c = f.cols[i], a = addr(r, c.c), cell = g.cells[a], fm = cell && cell.f, v = e.cell(a), shown = v.k === "" ? "" : formatted(v, fm).t, ok = true;
        if ((c.hide || []).indexOf(shown) >= 0) { ok = false; }
        if (ok && c.bg && String((fm && fm.bg) || "none").toLowerCase() !== c.bg.toLowerCase()) { ok = false; }
        if (ok && c.fg && String((fm && fm.fg) || "none").toLowerCase() !== c.fg.toLowerCase()) { ok = false; }
        if (ok && c.kind && !condMatch(e, c.kind, c.v1, c.v2, r, c.c, v, f.r1 + 1)) { ok = false; }
        if (!ok) { out[r] = true; break; }
      }
    }
    return out;
  }
  // ---- pivot tables: the definitions (internal/sheets/pivot.go works the tables out) ----
  var PIVOT_FNS = { SUM: 1, COUNT: 1, COUNTA: 1, COUNTUNIQUE: 1, AVERAGE: 1, MAX: 1, MIN: 1, MEDIAN: 1, PRODUCT: 1, STDEV: 1, STDEVP: 1, VAR: 1, VARP: 1 };
  function pivotOk(p) {
    if (!p || !p.id || p.id.length > 40 || !p.src || p.src.length > 200 || (p.rows || []).length > 8 || (p.cols || []).length > 8 || (p.vals || []).length > 20 || (p.filters || []).length > 50) { return false; }
    return (p.vals || []).every(function (v) { return (!v.fn || PIVOT_FNS[v.fn.toUpperCase()]) && (!v.show || v.show === "row" || v.show === "col" || v.show === "all"); });
  }
  function setPivot(g, op) {
    var id = op.id || (op.pivot && op.pivot.id) || "";
    if (!id || id.length > 40 || (op.pivot && !pivotOk(op.pivot))) { throw new Error("bad edit"); }
    var out = [], replaced = false;
    (g.pivots || []).forEach(function (p) {
      if (p.id !== id) { out.push(p); return; }
      replaced = true;
      if (op.pivot) { var np = clone(op.pivot); np.id = id; out.push(np); }
    });
    if (!replaced && op.pivot) { if (out.length >= 50) { throw new Error("bad edit"); } var np2 = clone(op.pivot); np2.id = id; out.push(np2); }
    setList(g, "pivots", out);
  }
  function movePivots(g, row, del, at, n, selfIsTarget, target) {
    (g.pivots || []).forEach(function (p) { p.src = rewriteRefs(p.src, row, del, at, n, selfIsTarget, target); });
  }
  // ---- named ranges ----
  function validName(s) {
    if (!s || s.length > 250 || !/^[A-Za-z_][A-Za-z0-9_.]*$/.test(s) || /^\$?[A-Za-z]{1,3}\$?[0-9]{1,6}$/.test(s)) { return false; }
    var u = s.toUpperCase(); return u !== "TRUE" && u !== "FALSE";
  }
  function setNamed(root, op) {
    var id = op.id || (op.named && op.named.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    if (op.named) {
      var rg = String(op.named.range || ""); rg = rg.slice(rg.lastIndexOf("!") + 1);
      if (!validName(op.named.name) || rangesOf(rg).length !== 1) { throw new Error("bad edit"); }
      (root.names || []).forEach(function (x) { if (x.id !== id && x.name.toLowerCase() === op.named.name.toLowerCase()) { throw new Error("bad edit"); } });
    }
    var out = [], replaced = false;
    (root.names || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (op.named) { var nn = clone(op.named); nn.id = id; out.push(nn); } });
    if (!replaced && op.named) { if (out.length >= 500) { throw new Error("bad edit"); } var n2 = clone(op.named); n2.id = id; out.push(n2); }
    setList(root, "names", out);
  }
  // ---- named functions (internal/sheets/namedfuncs.go) and settings (settings.go) ----
  var LOCALES = ["en-US", "en-GB", "en-CA", "en-AU", "de-DE", "fr-FR", "fr-CA", "es-ES", "es-MX", "es-419", "it-IT", "pt-BR", "pt-PT", "nl-NL", "sv-SE", "da-DK", "nb-NO", "fi-FI", "cs-CZ", "sk-SK", "hu-HU", "pl-PL", "ru-RU", "tr-TR", "id-ID", "ja-JP", "zh-CN", "ko-KR", "he-IL", "ar-SA", "et-EE", "ms-MY", "sl-SI", "uk-UA"];
  function validSettings(s) {
    if (s.locale && LOCALES.indexOf(s.locale) < 0) { return false; }
    if (s.calc && s.calc !== "auto" && s.calc !== "manual") { return false; }
    if (s.zone) { if (s.zone.length > 60) { return false; } try { new Intl.DateTimeFormat("en", { timeZone: s.zone }); } catch (_) { return false; } }
    var t = s.theme;
    if (t) {
      if ((t.name || "").length > 60 || (t.font || "").length > 80 || /[{};<>"']/.test(t.font || "") || (t.colors || []).length > 8) { return false; }
      for (var i = 0; i < (t.colors || []).length; i++) { if (!/^#[0-9a-fA-F]{6}$/.test(t.colors[i])) { return false; } }
    }
    return true;
  }
  function setFunc(root, op) {
    var id = op.id || (op.func && op.func.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var f = op.func;
    if (f) {
      if (!validName(f.name) || !f.body || f.body.length > 5000 || (f.desc || "").length > 300 || (f.args || []).length > 20) { throw new Error("bad edit"); }
      var seen = {};
      (f.args || []).forEach(function (a) { if (!validName(a) || seen[a.toUpperCase()]) { throw new Error("bad edit"); } seen[a.toUpperCase()] = 1; });
      (root.funcs || []).forEach(function (x) { if (x.id !== id && x.name.toLowerCase() === f.name.toLowerCase()) { throw new Error("bad edit"); } });
    }
    var out = [], replaced = false;
    (root.funcs || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (f) { var n = clone(f); n.id = id; out.push(n); } });
    if (!replaced && f) { if (out.length >= 200) { throw new Error("bad edit"); } var n2 = clone(f); n2.id = id; out.push(n2); }
    setList(root, "funcs", out);
  }
  function moveNames(root, row, del, at, n, tab) {
    var out = [];
    (root.names || []).forEach(function (x) { x.range = rewriteRefs(x.range, row, del, at, n, false, tab); if (x.range.indexOf("#REF!") < 0) { out.push(x); } });
    setList(root, "names", out);
  }
  // ---- protection rules (internal/sheets/protect.go); who may edit is the server's to enforce ----
  function setProtect(g, op) {
    var id = op.id || (op.prot && op.prot.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    if (op.prot && ((op.prot.desc || "").length > 200 || (op.prot.editors || []).length > 200 || ((op.prot.range || "").trim() !== "" && !rangesOf(op.prot.range).length))) { throw new Error("bad edit"); }
    var out = [], replaced = false;
    (g.prot || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (op.prot) { var n = clone(op.prot); n.id = id; out.push(n); } });
    if (!replaced && op.prot) { if (out.length >= 100) { throw new Error("bad edit"); } var n2 = clone(op.prot); n2.id = id; out.push(n2); }
    setList(g, "prot", out);
  }
  // ---- tables (internal/sheets/tables.go): a named block, header row first, banded, its filter buttons the tab's filter ----
  function tableBlock(t) { var rs = rangesOf(t.range); if (rs.length !== 1 || /,/.test(t.range || "") || rs[0].r2 < rs[0].r1 || rs[0].c2 < rs[0].c1) { return null; } return rs[0]; }
  function setTable(g, op) {
    var id = op.id || (op.table && op.table.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var nt = null;
    if (op.table) {
      nt = clone(op.table); nt.id = id; nt.name = String(nt.name || "").trim();
      var b = tableBlock(nt);
      if (!b || !nt.name || nt.name.length > 100 || (nt.color && !/^#[0-9a-fA-F]{6}$/.test(nt.color)) || b.r2 >= 1048576 || b.c2 >= 18278) { throw new Error("bad edit"); }
      (g.tables || []).forEach(function (x) {
        if (x.id === id) { return; }
        var xb = tableBlock(x);
        if (x.name.toLowerCase() === nt.name.toLowerCase() || (xb && xb.r1 <= b.r2 && xb.r2 >= b.r1 && xb.c1 <= b.c2 && xb.c2 >= b.c1)) { throw new Error("bad edit"); }
      });
    }
    var out = [], replaced = false;
    (g.tables || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (nt) { out.push(nt); } });
    if (!replaced && nt) { if (out.length >= 50) { throw new Error("bad edit"); } out.push(nt); }
    setList(g, "tables", out);
  }
  // ---- timeline views (internal/sheets/timelines.go): cards drawn from the rows of a block, never a copy of them ----
  function tlBlock(t) { var rs = rangesOf(t.range); if (rs.length !== 1 || /,/.test(t.range || "") || rs[0].r2 <= rs[0].r1 || rs[0].c2 < rs[0].c1) { return null; } return rs[0]; }
  function tlOk(t) {
    var b = tlBlock(t);
    if (!b || !String(t.name || "").trim() || t.name.length > 100 || b.r2 >= MAX_ROWS || b.c2 >= MAX_COLS) { return false; }
    function inside(l, need) { if (!l) { return !need; } var i = colIndex(String(l).toUpperCase()); return i >= b.c1 && i <= b.c2 && colName(i) === String(l).toUpperCase(); }
    if (!inside(t.title, true) || !inside(t.start, true) || !inside(t.end, false) || !inside(t.dur, false) || !inside(t.color, false) || !inside(t.detail, false) || !inside(t.group, false)) { return false; }
    if (!t.end && !t.dur) { return false; }
    if (t.iv && ["days", "weeks", "months", "quarters", "years", "multiyear"].indexOf(t.iv) < 0) { return false; }
    if (t.mode && ["comfortable", "condensed", "collapsed"].indexOf(t.mode) < 0) { return false; }
    return !t.zoom || (t.zoom >= 25 && t.zoom <= 400);
  }
  function setTimeline(g, op) {
    var id = op.id || (op.tview && op.tview.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var nt = null;
    if (op.tview) { nt = clone(op.tview); nt.id = id; nt.name = String(nt.name || "").trim(); if (!tlOk(nt)) { throw new Error("bad edit"); } }
    var out = [], replaced = false;
    (g.timelines || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (nt) { out.push(nt); } });
    if (!replaced && nt) { if (out.length >= 20) { throw new Error("bad edit"); } out.push(nt); }
    setList(g, "timelines", out);
  }
  function shiftTimelineOf(t, row, del, at, n) {
    t = clone(t); t.range = shiftRanges(t.range, row, del, at, n); if (!t.range) { return null; }
    if (!row) {
      var keys = [["title", true], ["start", true], ["end", false], ["dur", false], ["color", false], ["detail", false], ["group", false]], i;
      for (i = 0; i < keys.length; i++) {
        var k = keys[i][0]; if (!t[k]) { continue; }
        var a = rewriteRefs(t[k] + "1", false, del, at, n);
        if (!a || a.indexOf("#REF!") >= 0) { if (keys[i][1]) { return null; } delete t[k]; continue; }
        t[k] = colName(parseAddr(a).c);
      }
    }
    return tlOk(t) ? t : null;
  }
  function moveTimelines(g, row, op) {
    var out = [];
    (g.timelines || []).forEach(function (t) { var n = shiftTimelineOf(t, row, op.t === "del", op.at, op.n); if (n) { out.push(n); } });
    setList(g, "timelines", out);
  }
  // ---- conditional notifications (internal/sheets/notifyrules.go): the server mails when a watched value changes ----
  var EMAIL_RE = /^[A-Za-z0-9._%+\-']+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$/;
  function notifyOk(r) {
    var t = rangesOf(r.range);
    if (t.length !== 1 || /,/.test(r.range || "") || !String(r.name || "").trim() || r.name.length > 100 || (r.to || []).length > 50 || (r.conds || []).length > 10) { return false; }
    t = t[0];
    if (!(r.to || []).length && !String(r.torange || "").trim()) { return false; }
    if ((r.to || []).some(function (a) { return !EMAIL_RE.test(a) || a.length > 200; })) { return false; }
    function sized(rg) { var q = rangesOf(rg); if (q.length !== 1 || /,/.test(rg)) { return false; } q = q[0]; var w = q.c2 - q.c1; return q.r2 - q.r1 === t.r2 - t.r1 && (w === 0 || w === t.c2 - t.c1); }
    if (r.torange && !sized(r.torange)) { return false; }
    return (r.conds || []).every(function (c) { return sized(c.range) && c.kind && String(c.v1 || "").length <= 500 && String(c.v2 || "").length <= 500; });
  }
  function setNotify(g, op) {
    var id = op.id || (op.notify && op.notify.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var nr = null;
    if (op.notify) { nr = clone(op.notify); nr.id = id; if (!notifyOk(nr)) { throw new Error("bad edit"); } }
    var out = [], replaced = false;
    (g.notify || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (nr) { out.push(nr); } });
    if (!replaced && nr) { if (out.length >= 50) { throw new Error("bad edit"); } out.push(nr); }
    setList(g, "notify", out);
  }
  function moveNotify(g, row, op) {
    var out = [];
    (g.notify || []).forEach(function (r) {
      var d = op.t === "del";
      r.range = shiftRanges(r.range, row, d, op.at, op.n); if (!r.range) { return; }
      if (r.torange) { r.torange = shiftRanges(r.torange, row, d, op.at, op.n); }
      r.conds = (r.conds || []).map(function (c) { c.range = shiftRanges(c.range, row, d, op.at, op.n); return c.range ? c : null; }).filter(Boolean);
      if (!r.conds.length) { delete r.conds; }
      if (notifyOk(r)) { out.push(r); }
    });
    setList(g, "notify", out);
  }
  // ---- slicers (internal/sheets/slicers.go): a column of a block of data, filtering the charts and pivot tables made from it ----
  function slicerBlock(s) { var rs = rangesOf(s.range); if (rs.length !== 1 || /,/.test(s.range || "") || rs[0].r2 <= rs[0].r1 || rs[0].c2 < rs[0].c1) { return null; } return rs[0]; }
  function critOk(c) { return c && c.c >= 0 && c.c < MAX_COLS && (c.hide || []).length <= 20000 && String(c.v1 || "").length <= 500 && String(c.v2 || "").length <= 500; }
  function setSlicer(g, op) {
    var id = op.id || (op.slicer && op.slicer.id) || "";
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var ns = null;
    if (op.slicer) {
      ns = clone(op.slicer); ns.id = id;
      var b = slicerBlock(ns);
      if (!b || (ns.title || "").length > 100 || b.r2 >= MAX_ROWS || b.c2 >= MAX_COLS || !critOk(ns.crit) || ns.crit.c < b.c1 || ns.crit.c > b.c2 || (ns.apply || []).length > 100) { throw new Error("bad edit"); }
      if (ns.def && (!critOk(ns.def) || ns.def.c !== ns.crit.c)) { throw new Error("bad edit"); }
    }
    var out = [], replaced = false;
    (g.slicers || []).forEach(function (x) { if (x.id !== id) { out.push(x); return; } replaced = true; if (ns) { out.push(ns); } });
    if (!replaced && ns) { if (out.length >= 50) { throw new Error("bad edit"); } out.push(ns); }
    setList(g, "slicers", out);
  }
  function moveSlicers(g, row, op) {
    var out = [];
    (g.slicers || []).forEach(function (s) {
      s.range = shiftRanges(s.range, row, op.t === "del", op.at, op.n);
      if (!s.range) { return; }
      if (!row) {
        var col = rewriteRefs(addr(0, s.crit.c), false, op.t === "del", op.at, op.n);
        if (!col || col.indexOf("#REF!") >= 0) { return; }
        s.crit.c = parseAddr(col).c; if (s.def) { s.def.c = s.crit.c; }
      }
      out.push(s);
    });
    setList(g, "slicers", out);
  }
  // slicerHidden is the rows of the data block (r1..r2, c1..c2) that this tab's slicers turn away from the chart or pivot table with the id
  function slicerHidden(g, id, data, e) {
    var out = {};
    (g.slicers || []).forEach(function (s) {
      var b = slicerBlock(s); if (!b || (!(s.crit.hide || []).length && !s.crit.kind)) { return; }
      var hit = (s.apply || []).length ? s.apply.indexOf(id) >= 0 : (b.r1 <= data.r2 && data.r1 <= b.r2 && b.c1 <= data.c2 && data.c1 <= b.c2);
      if (!hit) { return; }
      var h = filterHidden(g, { r1: b.r1, c1: b.c1, r2: b.r2, c2: b.c2, cols: [s.crit] }, e), r;
      for (r in h) { out[r] = true; }
    });
    return out;
  }
  function moveTables(g, row, op) {
    var out = [];
    (g.tables || []).forEach(function (t) { t.range = shiftRanges(t.range, row, op.t === "del", op.at, op.n); if (t.range) { out.push(t); } });
    setList(g, "tables", out);
  }
  // ---- notes pinned to cells (internal/sheets/notes.go); they move with the cell and go when it does ----
  function setNote(g, op) {
    var cell = String(op.id || "").trim().toUpperCase(), p = parseAddr(cell), text = op.note || "";
    if (!p || p.r >= 1048576 || text.length > 2000) { throw new Error("bad edit"); }
    var out = (g.notes || []).filter(function (n) { return n.c !== cell; });
    if (text.trim() !== "") { if (out.length >= 5000) { throw new Error("bad edit"); } out.push({ c: cell, t: text }); }
    setList(g, "notes", out);
  }
  function moveNotes(g, row, op) {
    var out = [];
    (g.notes || []).forEach(function (n) { var c = rewriteRefs(n.c, row, op.t === "del", op.at, op.n); if (c && c.indexOf("#REF!") < 0) { n.c = c; out.push(n); } });
    setList(g, "notes", out);
  }
  function moveProt(g, row, op) {
    var out = [];
    (g.prot || []).forEach(function (p) {
      if ((p.range || "").trim() !== "") { p.range = shiftRanges(p.range, row, op.t === "del", op.at, op.n); if (!p.range) { return; } }
      out.push(p);
    });
    setList(g, "prot", out);
  }
  // setRule sets, replaces or (with no rule) removes the conditional formatting or validation rule with an ID
  function setRule(g, key, id, rule) {
    id = rule ? rule.id : id;
    if (!id || id.length > 40) { throw new Error("bad edit"); }
    var out = [], replaced = false;
    (g[key] || []).forEach(function (r) { if (r.id !== id) { out.push(r); return; } replaced = true; if (rule) { out.push(clone(rule)); } });
    if (!replaced && rule) {
      if (out.length >= 200 || !rule.range || !/^[A-Za-z]/.test(rule.range)) { throw new Error("bad edit"); }
      out.push(clone(rule));
    }
    if (out.length) { g[key] = out; } else { delete g[key]; }
  }
  // shiftFormula moves every relative reference of a formula by dr rows and dc columns, as when it is copied; $ holds one
  function shiftFormula(f, dr, dc) {
    return f.replace(refRE, function (m, ca, col, ra, row, ca2, col2, ra2, row2) {
      function mv(ca, col, ra, row) {
        var r = parseInt(row, 10), ci = colIndex(col.toUpperCase());
        if (!ca) { ci += dc; } if (!ra) { r += dr; }
        if (ci < 0 || r < 1) { return "#REF!"; }
        return ca + colName(ci) + ra + r;
      }
      var out = mv(ca, col, ra, row);
      if (col2) { out += ":" + mv(ca2, col2, ra2, row2); }
      return out;
    });
  }
  // sortBlock sorts the rows of a block by its keys: numbers before text, empty cells last, equal rows in their order
  function sortBlock(root, g, op) {
    var m = op.merge;
    if (!m || !op.keys || !op.keys.length || op.keys.length > 8) { throw new Error("bad edit"); }
    var b = { r1: Math.min(m.r1, m.r2), c1: Math.min(m.c1, m.c2), r2: Math.max(m.r1, m.r2), c2: Math.max(m.c1, m.c2) };
    if (b.r1 < 0 || b.c1 < 0 || b.r2 >= MAX_ROWS || b.c2 >= MAX_COLS || b.r2 - b.r1 > 20000) { throw new Error("bad edit"); }
    op.keys.forEach(function (k) { if (k.col < b.c1 || k.col > b.c2) { throw new Error("bad edit"); } });
    (g.merges || []).forEach(function (x) { if (x.r1 <= b.r2 && x.r2 >= b.r1 && x.c1 <= b.c2 && x.c2 >= b.c1) { throw new Error("bad edit"); } });
    var first = op.header ? b.r1 + 1 : b.r1;
    if (first >= b.r2) { return; }
    var e = new Eval(g, root, op.tab || ""), rows = [], r, c, i;
    function blank(v) { return v.k === "" || (v.k === "s" && v.s === ""); }
    for (r = first; r <= b.r2; r++) { rows.push({ from: r, keys: op.keys.map(function (k) { return e.cell(addr(r, k.col)); }) }); }
    // a stable sort: the position breaks a tie
    rows.forEach(function (x, ix) { x.ix = ix; });
    rows.sort(function (x, y) {
      for (var n = 0; n < op.keys.length; n++) {
        var vx = x.keys[n], vy = y.keys[n], bx = blank(vx), by = blank(vy);
        if (bx || by) { if (bx && by) { continue; } return bx ? 1 : -1; }
        var cmp = compare(vx, vy);
        if (cmp === 0) { continue; }
        return op.keys[n].desc ? -cmp : cmp;
      }
      return x.ix - y.ix;
    });
    var old = {};
    for (r = first; r <= b.r2; r++) { for (c = b.c1; c <= b.c2; c++) { var a = addr(r, c); if (g.cells[a]) { old[a] = g.cells[a]; delete g.cells[a]; } } }
    rows.forEach(function (rw, k) {
      var to = first + k;
      for (c = b.c1; c <= b.c2; c++) {
        var cell = old[addr(rw.from, c)];
        if (!cell) { continue; }
        if (cell.v && cell.v[0] === "=" && to !== rw.from) { cell.v = "=" + shiftFormula(cell.v.slice(1), to - rw.from, 0); }
        g.cells[addr(to, c)] = cell;
      }
    });
  }
  // mergeBlock merges a block, keeping the top left cell's content, or unmerges every block it touches
  function mergeBlock(g, op) {
    var m = op.merge;
    if (!m) { throw new Error("bad edit"); }
    var b = { r1: Math.min(m.r1, m.r2), c1: Math.min(m.c1, m.c2), r2: Math.max(m.r1, m.r2), c2: Math.max(m.c1, m.c2) };
    if (b.r1 < 0 || b.c1 < 0 || b.r2 >= MAX_ROWS || b.c2 >= MAX_COLS) { throw new Error("bad edit"); }
    var kept = (g.merges || []).filter(function (x) { return !(x.r1 <= b.r2 && x.r2 >= b.r1 && x.c1 <= b.c2 && x.c2 >= b.c1); });
    if (!op.un && (b.r1 !== b.r2 || b.c1 !== b.c2)) {
      for (var r = b.r1; r <= b.r2; r++) {
        for (var c = b.c1; c <= b.c2; c++) {
          if (r === b.r1 && c === b.c1) { continue; }
          var a = addr(r, c), cell = g.cells[a];
          if (cell) { delete cell.v; if (!cell.f) { delete g.cells[a]; } }
        }
      }
      kept.push(b);
      if (b.r2 >= g.rows) { g.rows = b.r2 + 1; }
      if (b.c2 >= g.cols) { g.cols = b.c2 + 1; }
    }
    if (kept.length) { g.merges = kept; } else { delete g.merges; }
  }
  // apply is the edit; a plain cell edit also notes which cells it changed, on the grid it returns where JSON does not
  // carry it, so the formula engine is sent those cells and nothing else.
  function apply(g0, op0) {
    var out = applyOp(g0, op0);
    if (op0.t === "set" && out !== g0 && tabOf(out, op0.tab || "")) {
      var id = op0.tab || "", d = [];
      (op0.cells || []).forEach(function (c) { if (c.v !== undefined && c.v !== null) { d.push(id + SEP_FLD + c.c + SEP_FLD + escCompact(String(c.v)) + SEP_REC); } });
      Object.defineProperty(out, "_delta", { value: { from: g0, text: d.join("") }, enumerable: false });
    }
    return out;
  }
  function applyOp(g0, op0) {
    var root = clone(g0), op = norm(op0);
    if (tabOp(root, op)) { return root; }
    var g = tabOf(root, op.tab);
    if (!g) { return root; } // an edit for a tab that has since gone is dropped
    switch (op.t) {
      case "set":
        (op.cells || []).forEach(function (s) {
          var p = parseAddr(s.c);
          if (!p || p.r >= MAX_ROWS || p.c >= MAX_COLS) { throw new Error("bad cell"); }
          var cell = g.cells[s.c] || {};
          if (s.v !== undefined && s.v !== null) { cell.v = s.v; }
          if (s.f !== undefined) { var cf = {}, kk; if (s.f) { for (kk in s.f) { if (s.f[kk]) { cf[kk] = s.f[kk]; } } } if (sameFormat(cf)) { delete cell.f; } else { cell.f = cf; } }
          if (!cell.v && !cell.f) { delete g.cells[s.c]; } else { g.cells[s.c] = cell; }
          if (p.r >= g.rows) { g.rows = p.r + 1; }
          if (p.c >= g.cols) { g.cols = p.c + 1; }
        });
        break;
      case "freeze":
        if (!(op.rows >= 0) || !(op.cols >= 0) || op.rows > g.rows || op.cols > g.cols || op.rows > 500 || op.cols > 26) { throw new Error("bad edit"); }
        if (op.rows) { g.fr = op.rows; } else { delete g.fr; }
        if (op.cols) { g.fc = op.cols; } else { delete g.fc; }
        break;
      case "merge": mergeBlock(g, op); break;
      case "sort": sortBlock(root, g, op); break;
      case "cf": setRule(g, "cond", op.id, op.cond); break;
      case "dv": setRule(g, "valid", op.id, op.rule); break;
      case "hide": hideSpan(g, op); break;
      case "group": groupSpan(g, op); break;
      case "fold": foldGroup(g, op); break;
      case "filter": setFilter(g, op); break;
      case "fview": setView(g, op); break;
      case "pivot": setPivot(g, op); break;
      case "protect": setProtect(g, op); break;
      case "table": setTable(g, op); break;
      case "print":
        if (op.ps) { var okp = { o: ["l", "p"], p: ["a4", "letter", "legal", "a3"], fit: ["width"], m: ["narrow", "normal", "wide"] }, kk2; for (kk2 in okp) { if (op.ps[kk2] && okp[kk2].indexOf(op.ps[kk2]) < 0) { throw new Error("bad edit"); } } if (op.ps.pct && (op.ps.pct < 25 || op.ps.pct > 200)) { throw new Error("bad edit"); } root.print = clone(op.ps); } else { delete root.print; }
        break;
      case "note": setNote(g, op); break;
      case "slicer": setSlicer(g, op); break;
      case "notify": setNotify(g, op); break;
      case "tview": setTimeline(g, op); break;
      case "dir":
        if (op.dir && op.dir !== "rtl") { throw new Error("bad edit"); }
        if (op.dir) { g.dir = op.dir; } else { delete g.dir; }
        break;
      case "tabcolor":
        if (op.color && !/^#[0-9a-fA-F]{6}$/.test(op.color)) { throw new Error("bad edit"); }
        if (op.color) { g.tc = op.color; } else { delete g.tc; }
        break;
      case "ins": case "del":
        if (!(op.n >= 1) || !(op.at >= 0) || (op.axis !== "r" && op.axis !== "c")) { throw new Error("bad edit"); }
        structure(g, op, tabName(g));
        moveNames(root, op.axis === "r", op.t === "del", op.at, op.n, tabName(g));
        allTabs(root).forEach(function (o) {
          if (o === g) { return; }
          var k2;
          movePivots(o, op.axis === "r", op.t === "del", op.at, op.n, false, tabName(g));
          for (k2 in o.cells) { var c2 = o.cells[k2]; if (c2.v && c2.v[0] === "=") { c2.v = rewriteRefs(c2.v, op.axis === "r", op.t === "del", op.at, op.n, false, tabName(g)); } }
        });
        break;
      case "w":
        if (colIndex(op.col) < 0 || op.px < 0 || op.px > 2000) { throw new Error("bad edit"); }
        if (!op.px) { if (g.w) { delete g.w[op.col]; } } else { g.w = g.w || {}; g.w[op.col] = op.px; }
        break;
      case "chart": {
        var out = [], replaced = false;
        (g.charts || []).forEach(function (c) {
          if (c.id === op.id) { replaced = true; if (op.chart) { var nc = clone(op.chart); nc.id = op.id; out.push(nc); } return; }
          out.push(c);
        });
        if (!replaced && op.chart) { var nc2 = clone(op.chart); nc2.id = op.id; out.push(nc2); }
        if (out.length) { g.charts = out; } else { delete g.charts; }
        break;
      }
      default: throw new Error("bad edit");
    }
    return root;
  }
  function transformStructure(a, b) {
    if (a.t === "ins" && b.t === "ins") { if (b.at <= a.at) { a.at += b.n; } }
    else if (a.t === "ins" && b.t === "del") {
      if (b.at + b.n <= a.at) { a.at -= b.n; } else if (b.at < a.at) { a.n = 0; }
    } else if (a.t === "del" && b.t === "ins") {
      if (b.at <= a.at) { a.at += b.n; } else if (b.at < a.at + a.n) { a.n += b.n; }
    } else if (a.t === "del" && b.t === "del") {
      var s = a.at, e = a.at + a.n, bs = b.at, be = b.at + b.n;
      var ov = Math.max(0, Math.min(e, be) - Math.max(s, bs));
      a.n -= ov;
      if (a.n === 0) { /* nothing left */ } else if (e <= bs) { /* before */ } else if (s >= be) { a.at -= b.n; } else { a.at = Math.min(s, bs); }
    }
    if ((a.t === "ins" || a.t === "del") && a.n < 1) { return { t: "set" }; }
    return a;
  }
  function transform(a0, b0) {
    var a = norm(clone(a0)), b = norm(b0);
    if (b.t === "deltab") { return (a.tab === b.tab && a.t !== "addtab" && a.t !== "duptab") ? { t: "noop" } : a; }
    if (a.tab !== b.tab || (b.t !== "ins" && b.t !== "del")) { return a; }
    if (a.t === "set") {
      var kept = [];
      (a.cells || []).forEach(function (s) {
        var p = parseAddr(s.c);
        if (!p) { return; }
        var ix = b.axis === "r" ? p.r : p.c;
        if (ix < b.at) { /* stays */ } else if (b.t === "ins") { ix += b.n; } else if (ix < b.at + b.n) { return; } else { ix -= b.n; }
        s.c = b.axis === "r" ? addr(ix, p.c) : addr(p.r, ix);
        if (typeof s.v === "string" && s.v[0] === "=") { s.v = rewriteRefs(s.v, b.axis === "r", b.t === "del", b.at, b.n); }
        kept.push(s);
      });
      a.cells = kept;
      return a;
    }
    if (a.t === "w") {
      if (b.axis === "c") {
        var i = colIndex(a.col);
        if (i < b.at) { /* stays */ } else if (b.t === "ins") { i += b.n; } else if (i < b.at + b.n) { return { t: "set" }; } else { i -= b.n; }
        a.col = colName(i);
      }
      return a;
    }
    if (a.t === "sort") { return { t: "noop" }; }
    if ((a.t === "cf" && a.cond) || (a.t === "dv" && a.rule)) {
      var rl = clone(a.cond || a.rule), rg = shiftRanges(rl.range, b.axis === "r", b.t === "del", b.at, b.n);
      if (!rg) { return { t: "noop" }; }
      rl.range = rg;
      if (a.cond) { a.cond = rl; } else { a.rule = rl; }
      return a;
    }
    if ((a.t === "hide" || a.t === "group" || a.t === "fold") && a.axis === b.axis) {
      var hs = shiftSpan(a.at, a.at + a.n - 1, b.t === "del", b.at, b.n);
      if (!hs) { return { t: "noop" }; }
      a.at = hs[0]; a.n = hs[1] - hs[0] + 1;
      return a;
    }
    if (a.t === "note") {
      var nc = rewriteRefs(String(a.id || ""), b.axis === "r", b.t === "del", b.at, b.n);
      if (!nc || nc.indexOf("#REF!") >= 0) { return { t: "noop" }; }
      a.id = nc;
      return a;
    }
    if (a.t === "protect" && a.prot) {
      if ((a.prot.range || "").trim() !== "") { var pr = clone(a.prot); pr.range = shiftRanges(pr.range, b.axis === "r", b.t === "del", b.at, b.n); if (!pr.range) { return { t: "noop" }; } a.prot = pr; }
      return a;
    }
    if (a.t === "tview" && a.tview) {
      var tv = shiftTimelineOf(a.tview, b.axis === "r", b.t === "del", b.at, b.n); if (!tv) { return { t: "noop" }; }
      a.tview = tv;
      return a;
    }
    if (a.t === "notify" && a.notify) {
      var nr2 = clone(a.notify), dl = b.t === "del", rw = b.axis === "r";
      nr2.range = shiftRanges(nr2.range, rw, dl, b.at, b.n); if (!nr2.range) { return { t: "noop" }; }
      if (nr2.torange) { nr2.torange = shiftRanges(nr2.torange, rw, dl, b.at, b.n); }
      nr2.conds = (nr2.conds || []).map(function (c) { c.range = shiftRanges(c.range, rw, dl, b.at, b.n); return c.range ? c : null; }).filter(Boolean);
      if (!nr2.conds.length) { delete nr2.conds; }
      a.notify = nr2;
      return a;
    }
    if (a.t === "slicer" && a.slicer) {
      var sl = clone(a.slicer); sl.range = shiftRanges(sl.range, b.axis === "r", b.t === "del", b.at, b.n); if (!sl.range) { return { t: "noop" }; }
      if (b.axis === "c") { var sc = rewriteRefs(addr(0, sl.crit.c), false, b.t === "del", b.at, b.n); if (!sc || sc.indexOf("#REF!") >= 0) { return { t: "noop" }; } sl.crit.c = parseAddr(sc).c; if (sl.def) { sl.def.c = sl.crit.c; } }
      a.slicer = sl;
      return a;
    }
    if (a.t === "table" && a.table) {
      var tr = clone(a.table); tr.range = shiftRanges(tr.range, b.axis === "r", b.t === "del", b.at, b.n); if (!tr.range) { return { t: "noop" }; } a.table = tr;
      return a;
    }
    if (a.t === "pivot" && a.pivot) { a.pivot.src = rewriteRefs(a.pivot.src, b.axis === "r", b.t === "del", b.at, b.n); return a; }
    if ((a.t === "filter" || a.t === "fview") && a.filter) {
      var nf2 = shiftFilter(a.filter, b.axis === "r", b.t === "del", b.at, b.n);
      if (!nf2) { return { t: "noop" }; }
      a.filter = nf2;
      return a;
    }
    if (a.t === "merge" && a.merge) {
      var m = { r1: a.merge.r1, c1: a.merge.c1, r2: a.merge.r2, c2: a.merge.c2 }, sp;
      if (b.axis === "r") { sp = shiftSpan(m.r1, m.r2, b.t === "del", b.at, b.n); if (!sp) { return { t: "noop" }; } m.r1 = sp[0]; m.r2 = sp[1]; }
      else { sp = shiftSpan(m.c1, m.c2, b.t === "del", b.at, b.n); if (!sp) { return { t: "noop" }; } m.c1 = sp[0]; m.c2 = sp[1]; }
      a.merge = m;
      return a;
    }
    if ((a.t === "ins" || a.t === "del") && a.axis === b.axis) { return transformStructure(a, b); }
    return a;
  }
  // the blocks a rule's range names, as {r1,c1,r2,c2} zero based
  function rangesOf(s) {
    var out = [];
    String(s || "").split(",").forEach(function (p) {
      var m = /^\$?([A-Za-z]{1,3})\$?([0-9]{1,6})(?::\$?([A-Za-z]{1,3})\$?([0-9]{1,6}))?$/.exec(p.trim());
      if (!m) { return; }
      var a = { r: +m[2] - 1, c: colIndex(m[1].toUpperCase()) }, b = m[3] ? { r: +m[4] - 1, c: colIndex(m[3].toUpperCase()) } : a;
      out.push({ r1: Math.min(a.r, b.r), c1: Math.min(a.c, b.c), r2: Math.max(a.r, b.r), c2: Math.max(a.c, b.c) });
    });
    return out;
  }
  function ruleAt(g, r, c) {
    var v = g.valid || [];
    for (var i = 0; i < v.length; i++) { if (rangesOf(v[i].range).some(function (x) { return r >= x.r1 && r <= x.r2 && c >= x.c1 && c <= x.c2; })) { return v[i]; } }
    return null;
  }
  // ---- autofill: what a run of cells carries on with ----
  var DAYS = ["sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"];
  var MONTHS = ["january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"];
  function listOf(v) {
    var l = v.toLowerCase(), names = [[DAYS, 3], [MONTHS, 3]], k;
    for (k = 0; k < names.length; k++) {
      var full = names[k][0].indexOf(l), abbr = names[k][0].map(function (x) { return x.slice(0, names[k][1]); }).indexOf(l);
      if (full >= 0) { return { list: names[k][0], at: full, abbr: false }; }
      if (abbr >= 0) { return { list: names[k][0], at: abbr, abbr: true }; }
    }
    return null;
  }
  function matchCase(from, to) { return from === from.toUpperCase() && from.length > 1 ? to.toUpperCase() : from[0] === from[0].toUpperCase() ? to[0].toUpperCase() + to.slice(1) : to; }
  var isoRE = /^(\d{4})-(\d{2})-(\d{2})$/, tailNumRE = /^(.*?)(-?\d+)$/;
  function isoOf(ms) { var d = new Date(ms); return d.getUTCFullYear() + "-" + ("0" + (d.getUTCMonth() + 1)).slice(-2) + "-" + ("0" + d.getUTCDate()).slice(-2); }
  // fillSeries gives the n values that continue src, a list of what was typed: a number series by its step, dates by
  // their day step, day and month names around their list, text ending in a number by counting, anything else by repeating
  function fillSeries(src, n, back) {
    var out = [], i, d = back ? -1 : 1;
    if (back && src.length > 1) { src = src.slice().reverse(); d = 1; }
    var nums = src.map(function (s) { return /^\s*-?\d+(\.\d+)?\s*$/.test(s) ? parseFloat(s) : NaN; });
    if (src.length >= 2 && nums.every(function (x) { return !isNaN(x); })) {
      var step = nums[1] - nums[0], ok = true;
      for (i = 2; i < nums.length; i++) { if (Math.abs(nums[i] - nums[i - 1] - step) > 1e-9) { ok = false; } }
      if (ok) { for (i = 1; i <= n; i++) { out.push(String(Math.round((nums[nums.length - 1] + step * i) * 1e9) / 1e9)); } return out; }
    }
    var dates = src.map(function (s) { var m = isoRE.exec(s); return m ? Date.UTC(+m[1], +m[2] - 1, +m[3]) : NaN; });
    if (src.length >= 2 && dates.every(function (x) { return !isNaN(x); })) {
      var ds = dates[1] - dates[0];
      for (i = 1; i <= n; i++) { out.push(isoOf(dates[dates.length - 1] + ds * i)); }
      return out;
    }
    if (src.length === 1) {
      var li = listOf(src[0]);
      if (li) { for (i = 1; i <= n; i++) { var w = li.list[(((li.at + d * i) % li.list.length) + li.list.length) % li.list.length]; out.push(matchCase(src[0], li.abbr ? w.slice(0, 3) : w)); } return out; }
      var t = tailNumRE.exec(src[0]);
      if (t && t[1] !== "" && src[0][0] !== "=") { for (i = 1; i <= n; i++) { out.push(t[1] + (parseInt(t[2], 10) + d * i)); } return out; }
      var d1 = isoRE.exec(src[0]);
      if (d1) { for (i = 1; i <= n; i++) { out.push(isoOf(Date.UTC(+d1[1], +d1[2] - 1, +d1[3]) + 86400000 * d * i)); } return out; }
    }
    for (i = 0; i < n; i++) { out.push(src[i % src.length]); }
    return out;
  }
  // ---- smart fill: a pattern worked out from the examples a person typed ----
  // An answer is built from pieces of the cells beside it: a word counted from either end, the text before or after a
  // character, the first or last few letters, each as it is or in capitals, lower case or with a capital first, with
  // the separators between them written out. The cheapest build that gives every example is used for the rest.
  function words(s) { return s.split(/[^\p{L}\p{N}]+/u).filter(Boolean); }
  function cased(v, how) {
    if (how === "U") { return v.toUpperCase(); }
    if (how === "L") { return v.toLowerCase(); }
    if (how === "P") { return v.charAt(0).toUpperCase() + v.slice(1).toLowerCase(); }
    if (how === "C") { return v.charAt(0).toUpperCase(); }
    return v;
  }
  function pieceOf(p, ins) {
    var s = ins[p.col];
    if (s === undefined) { return null; }
    var v = null, w, k;
    switch (p.k) {
      case "all": v = s; break;
      case "w": w = words(s); v = w[p.i]; break;
      case "wl": w = words(s); v = w[w.length - 1 - p.i]; break;
      case "bf": k = s.indexOf(p.d); v = k < 0 ? null : s.slice(0, k); break;
      case "af": k = s.indexOf(p.d); v = k < 0 ? null : s.slice(k + 1); break;
      case "bl": k = s.lastIndexOf(p.d); v = k < 0 ? null : s.slice(0, k); break;
      case "al": k = s.lastIndexOf(p.d); v = k < 0 ? null : s.slice(k + 1); break;
      case "first": v = s.length >= p.n ? s.slice(0, p.n) : null; break;
      case "last": v = s.length >= p.n ? s.slice(s.length - p.n) : null; break;
    }
    if (v === undefined || v === null || v === "") { return null; }
    return cased(v, p.how);
  }
  function pieceCost(p) { return p.k === "w" || p.k === "wl" ? (p.how === "C" ? 2 : 1) : p.k === "all" ? 1 : p.k === "first" || p.k === "last" ? 4 : 3; }
  function smartPieces(ins, nCols) {
    var out = [], col, how, hows = ["", "U", "L", "P", "C"], i;
    for (col = 0; col < nCols; col++) {
      var s = ins[col] || "", seps = {};
      for (i = 0; i < s.length; i++) { if (!/[\p{L}\p{N}]/u.test(s[i])) { seps[s[i]] = true; } }
      for (var hi = 0; hi < hows.length; hi++) {
        how = hows[hi];
        out.push({ col: col, k: "all", how: how });
        for (i = 0; i < 6; i++) { out.push({ col: col, k: "w", i: i, how: how }); out.push({ col: col, k: "wl", i: i, how: how }); }
        Object.keys(seps).forEach(function (d) { ["bf", "af", "bl", "al"].forEach(function (k) { out.push({ col: col, k: k, d: d, how: how }); }); });
        for (i = 1; i <= 8; i++) { out.push({ col: col, k: "first", n: i, how: how }); out.push({ col: col, k: "last", n: i, how: how }); }
      }
    }
    return out;
  }
  // smartFill takes, per row, the texts of the columns beside the answer and the answer typed so far ("" when none); it
  // gives the answers for the rows that have none, or null when no pattern fits every example
  function smartFill(ins, outs) {
    var ex = [], i;
    for (i = 0; i < outs.length; i++) { if (outs[i] !== "") { ex.push(i); } }
    if (!ex.length || ex.length === outs.length) { return null; }
    var nCols = ins[ex[0]].length, first = ex[0], target = outs[first], cand = smartPieces(ins[first], nCols);
    var vals = cand.map(function (p) { return pieceOf(p, ins[first]); });
    var best = null, bestCost = 1e9, tries = 0;
    function run(prog, ins2) { var o = ""; for (var j = 0; j < prog.length; j++) { var x = prog[j]; if (x.lit !== undefined) { o += x.lit; } else { var v = pieceOf(x, ins2); if (v === null) { return null; } o += v; } } return o; }
    function dfs(pos, prog, cost) {
      if (cost >= bestCost || ++tries > 60000) { return; }
      if (pos === target.length) {
        for (var e = 1; e < ex.length; e++) { if (run(prog, ins[ex[e]]) !== outs[ex[e]]) { return; } }
        best = prog.map(function (x) { return x.lit !== undefined ? { lit: x.lit } : x; }); bestCost = cost; return;
      }
      for (var k = 0; k < cand.length; k++) {
        var v = vals[k];
        if (v !== null && target.startsWith(v, pos)) { prog.push(cand[k]); dfs(pos + v.length, prog, cost + pieceCost(cand[k])); prog.pop(); }
      }
      var ch = target[pos], sep = !/[\p{L}\p{N}]/u.test(ch);
      var last = prog[prog.length - 1];
      if (last && last.lit !== undefined) { last.lit += ch; dfs(pos + 1, prog, cost + (sep ? 0.5 : 6)); last.lit = last.lit.slice(0, -1); }
      else { prog.push({ lit: ch }); dfs(pos + 1, prog, cost + (sep ? 1 : 6)); prog.pop(); }
    }
    dfs(0, [], 0);
    if (!best) { return null; }
    var res = [];
    for (i = 0; i < outs.length; i++) { res.push(outs[i] !== "" ? outs[i] : run(best, ins[i])); }
    return res;
  }
  // Data cleanup, the way Google's Data menu does it (https://support.google.com/docs/answer/6325535).
  // Trim whitespace: leading and trailing spaces go and runs of spaces inside become one; non-breaking spaces stay.
  function trimText(t) { return String(t).replace(/^ +| +$/g, "").replace(/ {2,}/g, " "); }
  // Split text to columns: "auto" picks the separator that turns up most (comma, semicolon, tab, period, space); a named one or a custom text splits on itself.
  var SEPS = { comma: ",", semicolon: ";", period: ".", space: " ", tab: "\t" };
  function detectSeparator(texts) {
    var order = [",", ";", "\t", " ", "."], best = "", most = 0;
    order.forEach(function (sp) { var n = 0; texts.forEach(function (t) { n += String(t).split(sp).length - 1; }); if (n > most) { most = n; best = sp; } });
    return best;
  }
  function splitText(t, sep) {
    if (!sep) { return [String(t)]; }
    var parts = String(t).split(sep);
    if (sep === " ") { parts = parts.filter(function (x, i) { return x !== "" || i === 0 && parts.length === 1; }); }
    return parts;
  }
  // Remove duplicates: rows are equal on the chosen columns when their shown text matches, letters of any case counting as the same; the first of each stays.
  // rows is an array of arrays of shown text; returns the indexes to keep.
  function uniqueRows(rows, cols, header) {
    var seen = {}, keep = [];
    rows.forEach(function (r, i) {
      if (header && i === 0) { keep.push(i); return; }
      var k = JSON.stringify(cols.map(function (c) { return String(r[c] === undefined ? "" : r[c]).toLowerCase(); }));
      if (!seen[k]) { seen[k] = true; keep.push(i); }
    });
    return keep;
  }

  // Goal seek: finds the number to put in one cell so that a formula cell reaches a wanted value. f(x) gives the formula's number for a trial x (or NaN
  // when it is not a number); start is the cell's present number. It walks outward from the start to bracket the answer, then narrows by bisection and
  // secant steps. Returns { ok, x, y, steps, why }.
  function goalSeek(f, target, start) {
    var steps = 0, tol = 1e-9 * Math.max(1, Math.abs(target));
    function g(x) { steps++; var y = f(x); return isNaN(y) || !isFinite(y) ? NaN : y - target; }
    var x0 = isFinite(start) ? start : 0, y0 = g(x0);
    if (isNaN(y0)) { return { ok: false, x: x0, y: NaN, steps: steps, why: "The cell to set does not give a number." }; }
    if (Math.abs(y0) <= tol) { return { ok: true, x: x0, y: y0 + target, steps: steps, why: "" }; }
    var a = x0, ya = y0, b = null, yb = null, w = Math.max(1, Math.abs(x0)) * 0.1, i, sign;
    for (i = 0; i < 60 && b === null; i++) {
      for (sign = 1; sign >= -1; sign -= 2) {
        var x = x0 + sign * w, y = g(x);
        if (isNaN(y)) { continue; }
        if (Math.abs(y) <= tol) { return { ok: true, x: x, y: y + target, steps: steps, why: "" }; }
        if (y0 * y < 0) { a = x0; ya = y0; b = x; yb = y; break; }
      }
      w *= 2;
    }
    if (b === null) { return { ok: false, x: x0, y: y0 + target, steps: steps, why: "No solution found: the cell to set never reaches that value near " + x0 + "." }; }
    var lo = a, flo = ya, hi = b, fhi = yb, m, fm, k;
    for (k = 0; k < 200; k++) {
      m = hi !== lo && Math.abs(fhi - flo) > 0 && k % 2 === 0 ? lo - flo * (hi - lo) / (fhi - flo) : (lo + hi) / 2; // a secant step, then a halving
      if (!(m > Math.min(lo, hi) && m < Math.max(lo, hi))) { m = (lo + hi) / 2; }
      fm = g(m);
      if (isNaN(fm)) { return { ok: false, x: m, y: NaN, steps: steps, why: "No solution found: the cell to set stopped giving a number." }; }
      if (Math.abs(fm) <= tol) { return { ok: true, x: m, y: fm + target, steps: steps, why: "" }; }
      if (flo * fm < 0) { hi = m; fhi = fm; } else { lo = m; flo = fm; }
      if (Math.abs(hi - lo) <= 1e-14 * Math.max(1, Math.abs(m))) { break; }
    }
    return { ok: Math.abs(fm) <= tol * 1e3, x: m, y: fm + target, steps: steps, why: Math.abs(fm) <= tol * 1e3 ? "" : "No solution found: closest was " + (fm + target) + "." };
  }

  function isStructure(op) { return op.t === "ins" || op.t === "del"; }

  window.HearthSheets = {
    colName: colName, colIndex: colIndex, parseAddr: parseAddr, addr: addr,
    Eval: Eval, loadEngine: loadEngine, setCustoms: setCustoms, wanted: wanted, feed: feed, fromTyped: fromTyped, text: text, display: display, formatted: formatted, drawnOf: drawnOf, rangesOf: rangesOf, ruleAt: ruleAt, shiftFormula: shiftFormula, fillSeries: fillSeries, smartFill: smartFill,
    rewriteRefs: rewriteRefs, hiddenAxis: hiddenAxis, validName: validName, setManual: setManual, dateSerial: dateSerial, slicerHidden: slicerHidden, slicerBlock: slicerBlock, filterHiddenOf: filterHidden, setLocale: setLocale, formulaLocal: formulaLocal, typedNumber: typedNumber, calcNow: calcNow, filterHidden: filterHidden, tabOf: tabOf, allTabs: allTabs, tabName: tabName, parse: parse, apply: apply, transform: transform, isStructure: isStructure, trimText: trimText, SEPS: SEPS, detectSeparator: detectSeparator, splitText: splitText, uniqueRows: uniqueRows, goalSeek: goalSeek, emptyGrid: emptyGrid,
    MAX_ROWS: MAX_ROWS, MAX_COLS: MAX_COLS
  };
})();
