// The spreadsheet page: a grid you type in, a formula bar, formatting, charts, and the other people editing it with you.
// The rules (formulas, edits) are sheets.js; keeping every copy in step is collab.js.
(function () {
  "use strict";
  var S = window.HearthSheets, C = window.HearthCollab;
  var ROW_H = 24, HEAD_W = 46, COL_W = 96;

  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (text !== undefined) { e.textContent = text; } return e; }

  function init(root) {
    if (!root || root.hearthSheet) { return; }
    root.hearthSheet = true;
    var docId = root.dataset.sheet, canEdit = root.dataset.edit === "1";
    var state = { sel: { r: 0, c: 0, r2: 0, c2: 0 }, peers: [], me: "", editing: null, scrollTop: 0, dragging: false, ev: null, status: "", view: "", fill: null };
    var doc = S.emptyGrid(), grid = doc, active = ""; // the whole sheet, the tab on show, and its ID (empty for the first)
    var session;

    // ---- layout ----
    var bar = el("div", "sheet-bar");
    var cellBox = el("input", "sheet-addr"); cellBox.readOnly = true; cellBox.setAttribute("aria-label", "Cell");
    var fx = el("input", "sheet-fx"); fx.setAttribute("aria-label", "Formula"); fx.placeholder = "Type a value, or = for a formula";
    var tools = el("div", "sheet-tools");
    var statusEl = el("span", "muted small sheet-status");
    var scroller = el("div", "sheet-scroll"); scroller.tabIndex = 0;
    var spacer = el("div", "sheet-spacer");
    var table = el("table", "sheet-grid");
    scroller.appendChild(spacer); scroller.appendChild(table);
    var charts = el("div", "sheet-charts");
    var tabsEl = el("div", "sheet-tabs"); tabsEl.setAttribute("role", "tablist"); tabsEl.setAttribute("aria-label", "Sheets");
    bar.appendChild(cellBox); bar.appendChild(el("span", "sheet-fxl", "fx")); bar.appendChild(fx);
    root.textContent = "";
    root.appendChild(tools); root.appendChild(bar); root.appendChild(scroller); root.appendChild(tabsEl); root.appendChild(charts); root.appendChild(statusEl);
    if (!canEdit) { fx.readOnly = true; }

    function btn(label, title, fn, cls) {
      var b = el("button", "ghost small " + (cls || ""), label); b.type = "button"; b.title = title; b.setAttribute("aria-label", title);
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("click", function () { if (canEdit || fn.readonly) { fn(); } });
      cur.appendChild(b); return b;
    }
    // A captioned group of controls in the toolbar: the caption says what the buttons act on.
    var cur = tools;
    function group(caption) {
      var g = el("div", "sheet-group"), row = el("div", "sheet-group-row");
      g.appendChild(row); g.appendChild(el("span", "sheet-cap", caption));
      tools.appendChild(g); cur = row;
    }

    // ---- reading the sheet ----
    var ev = null;
    function evaluator() { if (!ev) { ev = new S.Eval(grid, doc, active); } return ev; }
    function show(m) { doc = m; grid = S.tabOf(doc, active) || (active = "", doc); }
    function cellOf(a) { return grid.cells[a] || {}; }
    function rowsN() { return grid.rows; }
    function colsN() { return grid.cols; }
    function colW(c) { return (grid.w && grid.w[S.colName(c)]) || COL_W; }
    function norm(sel) { return { r1: Math.min(sel.r, sel.r2), r2: Math.max(sel.r, sel.r2), c1: Math.min(sel.c, sel.c2), c2: Math.max(sel.c, sel.c2) }; }

    // ---- what is on show: hidden runs, folded groups, and the filter ----
    var lay = { g: null, view: null };
    function activeFilter() {
      if (state.view) { var v = (grid.views || []).filter(function (x) { return x.id === state.view; })[0]; if (v) { return v; } }
      return grid.filter || null;
    }
    // layout says which rows and columns are shown; it is worked out again only when the sheet or the chosen view changes
    function layout() {
      if (lay.g === grid && lay.view === state.view) { return lay; }
      var fl = activeFilter(), hr = S.hiddenAxis(grid, "r"), hc = S.hiddenAxis(grid, "c"), fh = {}, k, hid = {}, n = 0, r, c;
      if (fl && (fl.cols || []).length) {
        var e = evaluator(), want = [];
        fl.cols.forEach(function (cr) { for (var rr = fl.r1 + 1; rr <= fl.r2; rr++) { want.push(S.addr(rr, cr.c)); } });
        e.warm(want);
        fh = S.filterHidden(grid, fl, e);
      }
      for (k in hr) { hid[k] = true; }
      for (k in fh) { hid[k] = true; }
      for (k in hid) { n++; }
      var vis = null, pos = null;
      if (n) { vis = []; pos = new Int32Array(rowsN()); for (r = 0; r < rowsN(); r++) { pos[r] = vis.length; if (!hid[r]) { vis.push(r); } } }
      var cols = [];
      for (c = 0; c < colsN(); c++) { if (!hc[c]) { cols.push(c); } }
      lay = { g: grid, view: state.view, fl: fl, hr: hr, hc: hc, fh: fh, hid: hid, vis: vis, pos: pos, cols: cols, filtered: 0 };
      for (k in fh) { if (!hr[k]) { lay.filtered++; } }
      return lay;
    }
    function rowShown(r) { return !layout().hid[r]; }
    function colShown(c) { return !layout().hc[c]; }
    // the next shown row or column from one, going dir (1 or -1); the same one when there is none
    function stepRow(r, dir) { var q = r + dir; while (q >= 0 && q < rowsN() && !rowShown(q)) { q += dir; } return q >= 0 && q < rowsN() ? q : r; }
    function stepCol(c, dir) { var q = c + dir; while (q >= 0 && q < colsN() && !colShown(q)) { q += dir; } return q >= 0 && q < colsN() ? q : c; }
    function topOf(r) { var L = layout(); return (L.pos ? L.pos[r] : r) * ROW_H; }

    // ---- drawing ----
    var pending = false;
    function draw() { if (pending) { return; } pending = true; requestAnimationFrame(function () { pending = false; paint(); }); }
    var BORDER_PX = { thin: "1px solid", medium: "2px solid", thick: "3px solid", dashed: "1px dashed", dotted: "1px dotted", double: "3px double" };
    function borderCss(v) { if (!v) { return ""; } var i = v.indexOf(" "), st = i < 0 ? v : v.slice(0, i), col = i < 0 ? "#000000" : v.slice(i + 1); return (BORDER_PX[st] || BORDER_PX.thin) + " " + col; }
    // style puts a cell's look on its td
    function style(td, f, color) {
      if (f.b) { td.style.fontWeight = "700"; }
      if (f.i) { td.style.fontStyle = "italic"; }
      var deco = []; if (f.u) { deco.push("underline"); } if (f.st) { deco.push("line-through"); }
      if (deco.length) { td.style.textDecoration = deco.join(" "); }
      if (f.bg) { td.style.background = f.bg; }
      if (color) { td.style.color = color; } else if (f.fg) { td.style.color = f.fg; }
      if (f.al) { td.style.textAlign = f.al === "c" ? "center" : f.al === "r" ? "right" : "left"; }
      if (f.wr === "wrap") { td.style.whiteSpace = "normal"; td.style.overflowWrap = "anywhere"; td.style.height = "auto"; td.style.minHeight = ROW_H + "px"; td.classList.add("wrap"); }
      else if (f.wr === "clip") { td.style.textOverflow = "clip"; }
      if (f.va) { td.style.verticalAlign = f.va === "t" ? "top" : f.va === "b" ? "bottom" : "middle"; }
      if (f.sz) { td.style.fontSize = f.sz + "pt"; }
      if (f.ff) { td.style.fontFamily = f.ff; }
      if (f.ind) { td.style.paddingLeft = (0.3 + f.ind * 1) + "rem"; }
      if (f.rot) { td.style.writingMode = f.rot > 0 ? "sideways-lr" : "vertical-rl"; }
      if (f.bt) { td.style.borderTop = borderCss(f.bt); }
      if (f.br) { td.style.borderRight = borderCss(f.br); }
      if (f.bb) { td.style.borderBottom = borderCss(f.bb); }
      if (f.bl) { td.style.borderLeft = borderCss(f.bl); }
    }
    // a SPARKLINE or an IMAGE drawn in its cell
    function drawCell(d, h) {
      var NS = "http://www.w3.org/2000/svg";
      if (d.t === "image") {
        var im = el("img", "sheet-img"); im.alt = d.alt || ""; im.loading = "lazy"; im.referrerPolicy = "no-referrer";
        im.src = /^data:image\//.test(d.u) ? d.u : "/sheets/" + docId + "/image?u=" + encodeURIComponent(d.u); // fetched by the server, never straight from the other site
        if (d.m === 4 && d.h) { im.style.height = d.h + "px"; if (d.x) { im.style.width = d.x + "px"; } } else if (d.m === 2) { im.style.width = "100%"; im.style.height = "100%"; } else if (d.m !== 3) { im.style.maxWidth = "100%"; im.style.maxHeight = (h - 2) + "px"; }
        return im;
      }
      var W = 100, H = h - 4, svg = document.createElementNS(NS, "svg"); svg.setAttribute("viewBox", "0 0 " + W + " " + H); svg.setAttribute("width", "100%"); svg.setAttribute("height", H); svg.setAttribute("preserveAspectRatio", "none"); svg.setAttribute("role", "img"); svg.setAttribute("aria-label", "Sparkline");
      var v = d.v || [], lo = d.lo !== undefined ? d.lo : Math.min.apply(null, v.concat([0])), hi = d.hi !== undefined ? d.hi : Math.max.apply(null, v.concat([0]));
      if (d.t === "line") { lo = d.lo !== undefined ? d.lo : Math.min.apply(null, v); hi = d.hi !== undefined ? d.hi : Math.max.apply(null, v); }
      if (hi === lo) { hi = lo + 1; }
      function y(x) { return H - 2 - (x - lo) / (hi - lo) * (H - 4); }
      function add(tag, attrs) { var n = document.createElementNS(NS, tag); for (var k in attrs) { n.setAttribute(k, attrs[k]); } svg.appendChild(n); return n; }
      if (!v.length) { return svg; }
      var step = W / v.length;
      if (d.t === "line") {
        add("polyline", { points: v.map(function (x, i) { return (step * (i + .5)) + "," + y(x); }).join(" "), fill: "none", stroke: d.c || "#1c7ed6", "stroke-width": d.w || 1, "vector-effect": "non-scaling-stroke" });
      } else {
        v.forEach(function (x, i) {
          var col = x < 0 ? (d.n || "#d9480f") : (d.c || "#1c7ed6");
          if (d.t === "winloss") { if (x !== 0) { add("rect", { x: step * i + step * .1, y: x > 0 ? 1 : H / 2, width: step * .8, height: H / 2 - 1, fill: col }); } }
          else { var zero = y(Math.max(lo, Math.min(0, hi))); add("rect", { x: step * i + step * .1, y: Math.min(y(x), zero), width: step * .8, height: Math.max(1, Math.abs(y(x) - zero)), fill: col }); }
        });
      }
      return svg;
    }
    // a cell under a validation rule: a checkbox, a dropdown arrow, or a mark when what it holds breaks the rule
    function decorate(td, rule, a, cell, shown) {
      var val = (cell && cell.v) || "";
      if (rule.kind === "checkbox") {
        var on = rule.on || "TRUE", off = rule.off || "FALSE", box = el("input"); box.type = "checkbox"; box.checked = val.toLowerCase() === on.toLowerCase(); box.disabled = !canEdit;
        box.setAttribute("aria-label", "Checkbox " + a);
        box.addEventListener("mousedown", function (e) { e.stopPropagation(); });
        box.addEventListener("click", function (e) { e.stopPropagation(); });
        box.addEventListener("change", function () { setCells([{ c: a, v: box.checked ? on : off }]); });
        td.textContent = ""; td.appendChild(box); td.classList.add("checkbox"); td.style.textAlign = "center";
        return;
      }
      if ((rule.kind === "list" || rule.kind === "listrange") && !rule.nodrop && canEdit) {
        var caret = el("span", "sheet-drop", "\u25BE"); caret.setAttribute("role", "button"); caret.setAttribute("aria-label", "Choose a value for " + a);
        caret.addEventListener("mousedown", function (e) { e.preventDefault(); e.stopPropagation(); openDrop(td, rule, a); });
        td.appendChild(caret); td.classList.add("has-drop");
      }
      if (val && val[0] !== "=" && evaluator().pre) {
        var ck = evaluator().pre.check(a, val);
        if (ck.s !== "ok") { td.classList.add("invalid"); td.title = ck.help || "This value is not allowed here."; }
      }
    }
    function dropItems(rule) {
      if (rule.kind === "list") { return rule.items || []; }
      var out = [], e = evaluator();
      S.rangesOf(rule.v1).forEach(function (x) { for (var r = x.r1; r <= x.r2; r++) { for (var c = x.c1; c <= x.c2; c++) { var t = S.text(e.cell(S.addr(r, c))); if (t) { out.push(t); } } } });
      return out;
    }
    var dropEl = null;
    function closeDrop() { if (dropEl) { dropEl.remove(); dropEl = null; } }
    function openDrop(td, rule, a) {
      closeDrop();
      var box = el("div", "sheet-dropdown"); box.setAttribute("role", "listbox");
      dropItems(rule).forEach(function (it) {
        var o = el("div", "sheet-dropdown-item", it); o.setAttribute("role", "option");
        o.addEventListener("mousedown", function (e) { e.preventDefault(); setCells([{ c: a, v: it }]); closeDrop(); scroller.focus(); });
        box.appendChild(o);
      });
      var rect = td.getBoundingClientRect(), host = scroller.getBoundingClientRect();
      box.style.left = (rect.left - host.left + scroller.scrollLeft) + "px"; box.style.top = (rect.bottom - host.top + scroller.scrollTop) + "px"; box.style.minWidth = rect.width + "px";
      scroller.appendChild(box); dropEl = box;
    }
    document.addEventListener("mousedown", function (e) { if (dropEl && !dropEl.contains(e.target)) { closeDrop(); } });
    function depthBars(list, vertical) {
      if (!list.length) { return ""; }
      var stops = [], k, x = 0;
      for (k = 0; k < list.length; k++) { stops.push("#868e96 " + x + "px " + (x + 2) + "px", "transparent " + (x + 2) + "px " + (x + 4) + "px"); x += 4; }
      return "linear-gradient(" + (vertical ? "to bottom" : "to right") + ", " + stops.join(", ") + ")";
    }
    function groupsOver(ax, i) { return (grid.groups || []).filter(function (x) { return x.ax === ax && i >= x.a && i <= x.b; }); }
    function paint() {
      ev = null;
      drawTabs();
      var L = layout(), vis = L.vis, nVis = vis ? vis.length : rowsN();
      var h = scroller.clientHeight || 480;
      var fr = Math.min(grid.fr || 0, rowsN()), fc = Math.min(grid.fc || 0, colsN());
      var frozenRows = [];
      for (var q = 0; q < fr; q++) { if (!L.hid[q]) { frozenRows.push(q); } }
      var frN = frozenRows.length;
      var first = Math.max(frN, Math.floor(state.scrollTop / ROW_H) - 6 + frN), last = Math.min(nVis - 1, first + Math.ceil(h / ROW_H) + 12);
      spacer.style.height = (nVis * ROW_H + ROW_H) + "px";
      table.style.transform = "translateY(" + (Math.max(0, first - frN) * ROW_H) + "px)";
      var s = norm(state.sel);
      var peerCells = {};
      state.peers.forEach(function (p) { if (p.id !== state.me && p.cell) { peerCells[p.cell] = p; } });
      var colList = L.cols, fl = L.fl;
      // columns frozen on the left stick at their running offset
      var leftAt = {}, run = HEAD_W, li;
      for (li = 0; li < colList.length; li++) { leftAt[colList[li]] = run; run += colW(colList[li]); }
      var head = el("tr", "sheet-head");
      var corner = el("th", "sheet-corner"); head.appendChild(corner);
      colList.forEach(function (c) {
        var th = el("th", "sheet-col" + (c >= s.c1 && c <= s.c2 ? " on" : "") + (c < fc ? " frozen" : ""), S.colName(c));
        th.style.minWidth = th.style.width = colW(c) + "px"; th.dataset.c = c;
        if (c < fc) { th.style.left = leftAt[c] + "px"; th.style.zIndex = 3; }
        var gs = groupsOver("c", c);
        if (gs.length) { th.style.backgroundImage = depthBars(gs, true); th.style.paddingTop = (gs.length * 4) + "px"; }
        // a hidden run just before this column leaves a mark that shows it again
        var runStart = c - 1; while (runStart >= 0 && L.hc[runStart]) { runStart--; }
        if (runStart < c - 1) { th.classList.add("gap-l"); if (canEdit && (grid.hide || []).some(function (x) { return x.ax === "c" && x.a <= c - 1 && x.b >= runStart + 1; })) { var ub = el("span", "sheet-unhide", "\u25C0"); ub.title = "Show the hidden columns"; ub.dataset.un = "c:" + (runStart + 1) + ":" + (c - runStart - 1); th.appendChild(ub); } }
        (grid.groups || []).forEach(function (x) { if (x.ax === "c" && x.b + 1 === c) { var tg = el("span", "sheet-fold", x.fold ? "+" : "\u2212"); tg.title = x.fold ? "Expand the group" : "Collapse the group"; tg.dataset.fold = "c:" + x.a + ":" + (x.b - x.a + 1) + ":" + (x.fold ? 1 : 0); th.appendChild(tg); } });
        var grip = el("span", "sheet-grip"); grip.dataset.grip = c; th.appendChild(grip);
        head.appendChild(th);
      });
      var thead = el("thead"); thead.appendChild(head);
      var tbody = el("tbody");
      var rowList = frozenRows.slice(), rr;
      for (rr = first; rr <= last; rr++) { rowList.push(vis ? vis[rr] : rr); }
      var wa = [];
      rowList.forEach(function (wr) { colList.forEach(function (wc) { wa.push(S.addr(wr, wc)); }); });
      evaluator().warm(wa); // the Go engine works out the drawn cells in one go
      // merged blocks: a covered cell is not drawn, and the first drawn cell of the block spans what is on show
      var merges = grid.merges || [];
      function mergeOf(r, c) { for (var i = 0; i < merges.length; i++) { var m = merges[i]; if (r >= m.r1 && r <= m.r2 && c >= m.c1 && c <= m.c2) { return m; } } return null; }
      function ownerRow(m) { for (var i = 0; i < rowList.length; i++) { if (rowList[i] >= m.r1 && rowList[i] <= m.r2) { return rowList[i]; } } return -1; }
      function ownerCol(m) { for (var i = 0; i < colList.length; i++) { if (colList[i] >= m.c1 && colList[i] <= m.c2) { return colList[i]; } } return -1; }
      function spanRows(m) { var n = 0; rowList.forEach(function (x) { if (x >= m.r1 && x <= m.r2) { n++; } }); return n; }
      function spanCols(m) { var n = 0; colList.forEach(function (x) { if (x >= m.c1 && x <= m.c2) { n++; } }); return n; }
      var pv = state.fill && state.fill.to ? state.fill.to : null;
      rowList.forEach(function (r, ri) {
        var tr = el("tr"); tr.style.height = ROW_H + "px";
        var rh = el("th", "sheet-row" + (r >= s.r1 && r <= s.r2 ? " on" : "") + (fl && (fl.cols || []).length && r > fl.r1 && r <= fl.r2 ? " filtered" : ""), String(r + 1)); rh.dataset.r = r; tr.appendChild(rh);
        var gsr = groupsOver("r", r);
        if (gsr.length) { rh.style.backgroundImage = depthBars(gsr, false); rh.style.paddingLeft = (gsr.length * 4 + 2) + "px"; }
        var gap = r + 1 < rowsN() && L.hid[r + 1] ? r + 1 : -1;
        if (gap >= 0) {
          rh.classList.add("gap-b");
          var gend = gap; while (gend < rowsN() && L.hid[gend]) { gend++; }
          if (canEdit && (grid.hide || []).some(function (x) { return x.ax === "r" && x.a <= gap && x.b >= gap; })) { var ub = el("span", "sheet-unhide", "\u25B2"); ub.title = "Show the hidden rows"; ub.dataset.un = "r:" + gap + ":" + (gend - gap); rh.appendChild(ub); }
        }
        (grid.groups || []).forEach(function (x) { if (x.ax === "r" && x.b + 1 === r) { var tg = el("span", "sheet-fold", x.fold ? "+" : "\u2212"); tg.title = x.fold ? "Expand the group" : "Collapse the group"; tg.dataset.fold = "r:" + x.a + ":" + (x.b - x.a + 1) + ":" + (x.fold ? 1 : 0); rh.appendChild(tg); } });
        var frozenRow = r < fr, fIndex = frozenRow ? frozenRows.indexOf(r) : -1;
        if (frozenRow) { tr.classList.add("frozen"); rh.style.top = (ROW_H + fIndex * ROW_H) + "px"; rh.style.zIndex = 4; if (fIndex === frN - 1) { rh.classList.add("edge-b"); } }
        for (var ci = 0; ci < colList.length; ci++) {
          var cc = colList[ci];
          var mg = mergeOf(r, cc), ar = r, ac = cc;
          if (mg) {
            if (!(cc === ownerCol(mg) && r === ownerRow(mg))) { continue; }
            ar = mg.r1; ac = mg.c1;
          }
          var a = S.addr(ar, ac), cell = grid.cells[a], td = el("td", "sheet-cell");
          td.dataset.r = ar; td.dataset.c = ac;
          if (mg) { td.colSpan = spanCols(mg); td.rowSpan = spanRows(mg); td.classList.add("merged"); }
          var f = cell && cell.f;
          var sv = null; // a cell an array formula filled
          var shown = null, color = "";
          if (!(cell && cell.v) && evaluator().pre && evaluator().pre.any() && evaluator().pre.get(a)) { sv = evaluator().cell(a); }
          if ((cell && cell.v) || sv) {
            var v = sv || evaluator().cell(a);
            var fm = S.formatted(v, f);
            shown = fm.t; color = fm.c;
            td.textContent = shown;
            var dr = v.k === "s" ? S.drawnOf(v.s) : null;
            if (dr) { td.textContent = ""; td.appendChild(drawCell(dr, ROW_H)); td.classList.add("drawn"); }
            if (v.k === "n") { td.classList.add("num"); }
            if (v.k === "e") { td.classList.add("err"); }
          }
          var look = (grid.cond && grid.cond.length && evaluator().pre) ? evaluator().pre.look(a) : null;
          if (f) { style(td, f, color); }
          if (look) { style(td, look, color); }
          var rule = (grid.valid && grid.valid.length) ? S.ruleAt(grid, ar, ac) : null;
          if (rule) { decorate(td, rule, a, cell, shown); }
          var wide = 0;
          if (mg) { for (var wcI = mg.c1; wcI <= mg.c2; wcI++) { if (!L.hc[wcI]) { wide += colW(wcI); } } }
          if (frozenRow || cc < fc) { td.classList.add("frozen"); td.style.zIndex = frozenRow && cc < fc ? 3 : 2; }
          if (frozenRow && fIndex === frN - 1) { td.classList.add("edge-b"); }
          if (cc === fc - 1 && fc) { td.classList.add("edge-r"); }
          if (cc < fc) { td.style.left = leftAt[cc] + "px"; }
          if (frozenRow) { td.style.top = (ROW_H + fIndex * ROW_H) + "px"; }
          var inSel = ar >= s.r1 && ar <= s.r2 && ac >= s.c1 && ac <= s.c2;
          if (inSel) { td.classList.add("in"); if (ar === state.sel.r && ac === state.sel.c) { td.classList.add("cur"); } if (ar === s.r2 && ac === s.c2 && canEdit && state.editing === null) { td.classList.add("fillh"); } }
          if (pv && ar >= pv.r1 && ar <= pv.r2 && ac >= pv.c1 && ac <= pv.c2) { td.classList.add("fillpv"); }
          if (fl && ac >= fl.c1 && ac <= fl.c2 && ar >= fl.r1 && ar <= fl.r2) {
            td.classList.add("in-filter");
            if (ar === fl.r1) {
              var crit = (fl.cols || []).filter(function (x) { return x.c === ac; })[0], fb = el("span", "sheet-fbtn" + (crit ? " on" : ""), "\u25BE");
              fb.title = crit ? "Filter on (change)" : "Filter"; fb.dataset.fcol = ac; fb.setAttribute("role", "button"); fb.setAttribute("aria-label", "Filter column " + S.colName(ac));
              td.appendChild(fb); td.classList.add("has-fbtn");
            }
          }
          var pc = peerCells[a];
          if (pc) { td.style.outline = "2px solid " + pc.color; td.title = pc.name; }
          td.style.minWidth = td.style.width = (wide || colW(cc)) + "px";
          tr.appendChild(td);
        }
        tbody.appendChild(tr);
      });
      table.textContent = "";
      table.appendChild(thead); table.appendChild(tbody);
      var cur = cellOf(S.addr(state.sel.r, state.sel.c));
      cellBox.value = S.addr(state.sel.r, state.sel.c);
      if (!state.editing) { fx.value = cur.v || ""; }
      var shownRows = fl ? Math.max(0, fl.r2 - fl.r1 - L.filtered) : 0;
      statusEl.textContent = state.status || (fl && (fl.cols || []).length ? (state.view ? "Filter view " + (fl.name || "") + ": " : "Filter: ") + shownRows + " of " + (fl.r2 - fl.r1) + " rows shown" : "");
      drawView();
      drawCharts();
    }

    // ---- charts: drawn from a range, the first row and column are labels ----
    function drawCharts() {
      charts.textContent = "";
      (grid.charts || []).forEach(function (ch) {
        var box = el("figure", "sheet-chart card");
        var cap = el("figcaption", "small", ch.title || ch.range);
        if (canEdit) { var x = el("button", "ghost small", "Remove"); x.type = "button"; x.addEventListener("click", function () { send({ t: "chart", id: ch.id }); }); cap.appendChild(document.createTextNode(" ")); cap.appendChild(x); }
        box.appendChild(cap);
        box.appendChild(chartSVG(ch));
        charts.appendChild(box);
      });
    }
    function chartSVG(ch) {
      var m = /^([A-Z]+)([0-9]+):([A-Z]+)([0-9]+)$/.exec(ch.range || "");
      var NS = "http://www.w3.org/2000/svg", svg = document.createElementNS(NS, "svg");
      svg.setAttribute("viewBox", "0 0 420 220"); svg.setAttribute("class", "chart"); svg.setAttribute("role", "img"); svg.setAttribute("aria-label", ch.title || ch.range);
      if (!m) { return svg; }
      var c1 = S.colIndex(m[1]), r1 = +m[2] - 1, c2 = S.colIndex(m[3]), r2 = +m[4] - 1, e = evaluator();
      var labels = [], series = [], i, j;
      for (j = c1 + 1; j <= c2; j++) { series.push({ name: S.text(e.cell(S.addr(r1, j))), v: [] }); }
      for (i = r1 + 1; i <= r2; i++) {
        labels.push(S.text(e.cell(S.addr(i, c1))));
        for (j = c1 + 1; j <= c2; j++) { var v = e.cell(S.addr(i, j)); series[j - c1 - 1].v.push(v.k === "n" ? v.n : 0); }
      }
      var colors = ["#1c7ed6", "#d9480f", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285"];
      function add(tag, attrs, txt) { var n = document.createElementNS(NS, tag); for (var k in attrs) { n.setAttribute(k, attrs[k]); } if (txt) { n.textContent = txt; } svg.appendChild(n); return n; }
      if (!labels.length || !series.length) { return svg; }
      if (ch.type === "pie") {
        var vals = series[0].v.map(function (x) { return Math.max(0, x); }), tot = vals.reduce(function (a, b) { return a + b; }, 0) || 1, ang = -Math.PI / 2;
        vals.forEach(function (x, k) {
          var a2 = ang + (x / tot) * 2 * Math.PI, large = (a2 - ang) > Math.PI ? 1 : 0;
          var p = "M110 110 L" + (110 + 90 * Math.cos(ang)) + " " + (110 + 90 * Math.sin(ang)) + " A90 90 0 " + large + " 1 " + (110 + 90 * Math.cos(a2)) + " " + (110 + 90 * Math.sin(a2)) + " Z";
          if (vals.length === 1) { add("circle", { cx: 110, cy: 110, r: 90, fill: colors[0] }); } else { add("path", { d: p, fill: colors[k % colors.length] }); }
          add("text", { x: 220, y: 24 + k * 16, "font-size": 11, fill: "currentColor" }, labels[k] + " (" + Math.round(x / tot * 100) + "%)");
          add("rect", { x: 206, y: 14 + k * 16, width: 9, height: 9, fill: colors[k % colors.length] });
          ang = a2;
        });
        return svg;
      }
      var max = 0, min = 0;
      series.forEach(function (s) { s.v.forEach(function (x) { max = Math.max(max, x); min = Math.min(min, x); }); });
      if (max === min) { max = min + 1; }
      var X0 = 40, X1 = 410, Y0 = 10, Y1 = 180;
      function y(v) { return Y1 - (v - min) / (max - min) * (Y1 - Y0); }
      add("line", { x1: X0, y1: Y1, x2: X1, y2: Y1, stroke: "currentColor", "stroke-opacity": .4 });
      add("line", { x1: X0, y1: Y0, x2: X0, y2: Y1, stroke: "currentColor", "stroke-opacity": .4 });
      add("text", { x: 4, y: Y0 + 8, "font-size": 10, fill: "currentColor" }, S.text({ k: "n", n: max }));
      add("text", { x: 4, y: Y1, "font-size": 10, fill: "currentColor" }, S.text({ k: "n", n: min }));
      var step = (X1 - X0) / labels.length;
      labels.forEach(function (l, k) { add("text", { x: X0 + step * (k + .5), y: 196, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, l.slice(0, 10)); });
      series.forEach(function (s, si) {
        if (ch.type === "line") {
          add("polyline", { points: s.v.map(function (v, k) { return (X0 + step * (k + .5)) + "," + y(v); }).join(" "), fill: "none", stroke: colors[si % colors.length], "stroke-width": 2 });
        } else {
          var bw = step * .8 / series.length;
          s.v.forEach(function (v, k) { add("rect", { x: X0 + step * k + step * .1 + bw * si, y: Math.min(y(v), y(0)), width: bw, height: Math.abs(y(v) - y(0)), fill: colors[si % colors.length] }); });
        }
      });
      series.forEach(function (s, si) {
        add("rect", { x: X0 + si * 90, y: 206, width: 9, height: 9, fill: colors[si % colors.length] });
        add("text", { x: X0 + si * 90 + 13, y: 214, "font-size": 10, fill: "currentColor" }, s.name.slice(0, 12));
      });
      return svg;
    }

    // ---- the tabs along the bottom ----
    function tabId() { return "t" + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36); }
    function switchTo(id) {
      if (id === active) { return; }
      active = id; show(doc); ev = null;
      state.sel = { r: 0, c: 0, r2: 0, c2: 0 }; state.editing = null; scroller.scrollTop = 0; scroller.scrollLeft = 0; state.scrollTop = 0;
      draw();
    }
    function ask(label, def) { var v = window.prompt(label, def || ""); return v === null ? null : v.trim(); }
    function drawTabs() {
      tabsEl.textContent = "";
      S.allTabs(doc).forEach(function (t) {
        var id = t.id || "", on = id === active;
        var b = el("button", "sheet-tab" + (on ? " on" : ""), S.tabName(t)); b.type = "button"; b.setAttribute("role", "tab"); b.setAttribute("aria-selected", on ? "true" : "false");
        b.addEventListener("click", function () { switchTo(id); });
        if (canEdit) { b.addEventListener("dblclick", function () { var n = ask("Rename the sheet", S.tabName(t)); if (n) { send({ t: "rntab", tab: id, name: n }); } }); }
        tabsEl.appendChild(b);
      });
      if (!canEdit) { return; }
      var add = el("button", "ghost small sheet-tab-add", "+"); add.type = "button"; add.title = "Add a sheet"; add.setAttribute("aria-label", "Add a sheet");
      add.addEventListener("click", function () { var id = tabId(); active = id; send({ t: "addtab", id: id }); });
      tabsEl.appendChild(add);
      var more = el("span", "sheet-tab-tools");
      function mini(label, title, fn) { var x = el("button", "ghost small", label); x.type = "button"; x.title = title; x.setAttribute("aria-label", title); x.addEventListener("click", fn); more.appendChild(x); }
      mini("Rename", "Rename this sheet", function () { var n = ask("Rename the sheet", S.tabName(grid)); if (n) { send({ t: "rntab", tab: active, name: n }); } });
      mini("Duplicate", "Duplicate this sheet", function () { var id = tabId(), src = active; active = id; send({ t: "duptab", tab: src, id: id }); });
      if (doc.tabs && doc.tabs.length) {
        mini("Move left", "Move this sheet left", function () { var i = (doc.tabs || []).findIndex(function (x) { return x.id === active; }); if (i > 0) { send({ t: "mvtab", tab: active, at: i - 1 }); } });
        mini("Move right", "Move this sheet right", function () { var i = (doc.tabs || []).findIndex(function (x) { return x.id === active; }); if (i >= 0) { send({ t: "mvtab", tab: active, at: i + 1 }); } });
        mini("Delete", "Delete this sheet", function () {
          if (!window.confirm("Delete the sheet " + S.tabName(grid) + "?")) { return; }
          var gone = active; active = ""; send({ t: "deltab", tab: gone });
        });
      }
      tabsEl.appendChild(more);
    }

    // ---- sending edits ----
    function send(op) { if (!canEdit || !session) { return; } if (active && !op.tab && !/tab$/.test(op.t)) { op.tab = active; } session.edit(op); }
    function setCells(list) { if (list.length) { send({ t: "set", cells: list }); } }
    function structure(op) {
      if (!canEdit || !session) { return; }
      state.status = "Saving the change..."; draw();
      if (active && !op.tab) { op.tab = active; }
      session.editSync(op).then(function () { state.status = ""; draw(); });
    }
    function selCells() { var s = norm(state.sel), out = []; for (var r = s.r1; r <= s.r2; r++) { for (var c = s.c1; c <= s.c2; c++) { out.push(S.addr(r, c)); } } return out; }
    function formatSel(patch) {
      var cells = selCells(), first = cellOf(cells[0]).f || {};
      // a toggle follows the first cell: if it is bold, the whole selection goes plain
      setCells(cells.map(function (a) {
        var f = {}, old = cellOf(a).f || {}, q;
        for (q in old) { f[q] = old[q]; }
        for (q in patch) { f[q] = patch[q] === "toggle" ? !first[q] : patch[q]; }
        return { c: a, f: f };
      }));
    }

    // ---- editing a cell ----
    function beginEdit(text, replace) {
      if (!canEdit) { return; }
      var a = S.addr(state.sel.r, state.sel.c);
      state.editing = a;
      fx.value = replace ? text : (cellOf(a).v || "");
      fx.focus();
      if (!replace) { fx.select(); }
    }
    function commit(move) {
      if (state.editing === null) { return; }
      var a = state.editing; state.editing = null;
      var v = fx.value;
      if ((cellOf(a).v || "") !== v) {
        var ck = evaluator().pre ? evaluator().pre.check(a, v) : { s: "ok" };
        if (ck.s === "no") { state.status = ck.help || "That value is not allowed in " + a + "."; scroller.focus(); draw(); return; }
        if (ck.s === "warn") { state.status = ck.help || "That value does not fit the rule for " + a + "."; }
        setCells([{ c: a, v: v }]);
      }
      scroller.focus();
      if (move) { go(move.r, move.c); } else { draw(); }
    }
    function cancel() { state.editing = null; scroller.focus(); draw(); }
    fx.addEventListener("input", function () { if (state.editing === null && canEdit) { state.editing = S.addr(state.sel.r, state.sel.c); } });
    fx.addEventListener("keydown", function (e) {
      if (e.key === "Enter") { e.preventDefault(); commit({ r: 1, c: 0 }); }
      else if (e.key === "Tab") { e.preventDefault(); commit({ r: 0, c: e.shiftKey ? -1 : 1 }); }
      else if (e.key === "Escape") { e.preventDefault(); cancel(); }
    });
    fx.addEventListener("blur", function () { if (state.editing !== null) { commit(null); } });

    function go(dr, dc, extend) {
      var r0 = extend ? state.sel.r2 : state.sel.r, c0 = extend ? state.sel.c2 : state.sel.c;
      var r = Math.max(0, Math.min(rowsN() - 1, r0 + dr));
      var c = Math.max(0, Math.min(colsN() - 1, c0 + dc));
      if (dr && !rowShown(r)) { r = stepRow(r, dr < 0 ? -1 : 1); if (!rowShown(r)) { r = r0; } }
      if (dc && !colShown(c)) { c = stepCol(c, dc < 0 ? -1 : 1); if (!colShown(c)) { c = c0; } }
      if (extend) { state.sel.r2 = r; state.sel.c2 = c; } else { state.sel = { r: r, c: c, r2: r, c2: c }; }
      var top = topOf(r), h = scroller.clientHeight - ROW_H * 2;
      if (top < scroller.scrollTop) { scroller.scrollTop = top; } else if (top > scroller.scrollTop + h) { scroller.scrollTop = top - h; }
      ping(); draw();
    }

    // ---- mouse ----
    function cellAt(t) { var td = t.closest && t.closest("td.sheet-cell"); return td ? { r: +td.dataset.r, c: +td.dataset.c } : null; }
    function onHandle(e) {
      var td = e.target.closest && e.target.closest("td.fillh");
      if (!td) { return false; }
      var b = td.getBoundingClientRect();
      return e.clientX > b.right - 11 && e.clientY > b.bottom - 11;
    }
    table.addEventListener("mousedown", function (e) {
      var t = e.target;
      var ub = t.closest && t.closest(".sheet-unhide");
      if (ub) { e.preventDefault(); e.stopPropagation(); var u = ub.dataset.un.split(":"); send({ t: "hide", un: true, axis: u[0], at: +u[1], n: +u[2] }); return; }
      var fo = t.closest && t.closest(".sheet-fold");
      if (fo) { e.preventDefault(); e.stopPropagation(); var q = fo.dataset.fold.split(":"); send({ t: "fold", axis: q[0], at: +q[1], n: +q[2], un: q[3] === "1" }); return; }
      var fb = t.closest && t.closest(".sheet-fbtn");
      if (fb) { e.preventDefault(); e.stopPropagation(); openFilterMenu(+fb.dataset.fcol, fb.closest("td")); return; }
      if (onHandle(e)) { startFill(e); return; }
      var grip = e.target.closest && e.target.closest(".sheet-grip");
      if (grip) { resizeCol(+grip.dataset.grip, e); return; }
      var th = e.target.closest && e.target.closest("th.sheet-col");
      if (th) { state.sel = { r: 0, c: +th.dataset.c, r2: rowsN() - 1, c2: +th.dataset.c }; scroller.focus(); ping(); draw(); return; }
      var rh = e.target.closest && e.target.closest("th.sheet-row");
      if (rh) { state.sel = { r: +rh.dataset.r, c: 0, r2: +rh.dataset.r, c2: colsN() - 1 }; scroller.focus(); ping(); draw(); return; }
      var p = cellAt(e.target);
      if (!p) { return; }
      if (state.editing !== null) { commit(null); }
      if (e.shiftKey) { state.sel.r2 = p.r; state.sel.c2 = p.c; } else { state.sel = { r: p.r, c: p.c, r2: p.r, c2: p.c }; }
      state.dragging = true; scroller.focus(); e.preventDefault(); ping(); draw();
    });
    table.addEventListener("mouseover", function (e) {
      if (!state.dragging) { return; }
      var p = cellAt(e.target);
      if (p && (p.r !== state.sel.r2 || p.c !== state.sel.c2)) { state.sel.r2 = p.r; state.sel.c2 = p.c; draw(); }
    });
    document.addEventListener("mouseup", function () { state.dragging = false; });
    table.addEventListener("dblclick", function (e) {
      if (onHandle(e)) { fillToNeighbour(); return; }
      if (e.target.closest && e.target.closest(".sheet-fbtn, .sheet-fold, .sheet-unhide")) { return; }
      if (cellAt(e.target)) { beginEdit("", false); }
    });
    function resizeCol(c, e) {
      e.preventDefault(); e.stopPropagation();
      var x0 = e.clientX, w0 = colW(c);
      function move(ev2) { var w = Math.max(30, w0 + ev2.clientX - x0); grid.w = grid.w || {}; grid.w[S.colName(c)] = w; draw(); }
      function up(ev2) {
        document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up);
        send({ t: "w", col: S.colName(c), px: Math.max(30, Math.round(w0 + ev2.clientX - x0)) });
      }
      document.addEventListener("mousemove", move); document.addEventListener("mouseup", up);
    }
    scroller.addEventListener("scroll", function () { state.scrollTop = scroller.scrollTop; draw(); });

    // ---- keyboard ----
    scroller.addEventListener("keydown", function (e) {
      if (state.editing !== null) { return; }
      var mod = e.ctrlKey || e.metaKey;
      switch (e.key) {
        case "ArrowDown": e.preventDefault(); go(1, 0, e.shiftKey); return;
        case "ArrowUp": e.preventDefault(); go(-1, 0, e.shiftKey); return;
        case "ArrowLeft": e.preventDefault(); go(0, -1, e.shiftKey); return;
        case "ArrowRight": e.preventDefault(); go(0, 1, e.shiftKey); return;
        case "Tab": e.preventDefault(); go(0, e.shiftKey ? -1 : 1); return;
        case "Enter": e.preventDefault(); if (canEdit) { beginEdit("", false); } else { go(1, 0); } return;
        case "F2": e.preventDefault(); beginEdit("", false); return;
        case "d": case "D": if (mod) { e.preventDefault(); fill("down"); return; } break;
        case "r": case "R": if (mod) { e.preventDefault(); fill("right"); return; } break;
        case "e": case "E": if (mod) { e.preventDefault(); smartFillSel(); return; } break;
        case "h": case "H": case "f": case "F": if (mod) { e.preventDefault(); openFind(); return; } break;
        case "Delete": case "Backspace": e.preventDefault(); setCells(selCells().filter(function (a) { return cellOf(a).v; }).map(function (a) { return { c: a, v: "" }; })); return;
        case "Home": e.preventDefault(); go(0, -state.sel.c); return;
      }
      if (mod && (e.key === "b" || e.key === "i" || e.key === "u")) { e.preventDefault(); formatSel(e.key === "b" ? { b: "toggle" } : e.key === "i" ? { i: "toggle" } : { u: "toggle" }); return; }
      if (!mod && !e.altKey && e.key.length === 1 && canEdit) { e.preventDefault(); beginEdit(e.key, true); }
    });
    scroller.addEventListener("copy", function (e) {
      var s = norm(state.sel), lines = [];
      for (var r = s.r1; r <= s.r2; r++) { if (!rowShown(r)) { continue; } var row = []; for (var c = s.c1; c <= s.c2; c++) { if (!colShown(c)) { continue; } row.push(S.display(evaluator().cell(S.addr(r, c)), cellOf(S.addr(r, c)).f)); } lines.push(row.join("\t")); }
      e.clipboardData.setData("text/plain", lines.join("\n")); e.preventDefault();
    });
    scroller.addEventListener("cut", function (e) { if (!canEdit) { return; } scroller.dispatchEvent(new ClipboardEvent("copy", { clipboardData: e.clipboardData })); e.preventDefault(); setCells(selCells().filter(function (a) { return cellOf(a).v; }).map(function (a) { return { c: a, v: "" }; })); });
    scroller.addEventListener("paste", function (e) {
      if (!canEdit) { return; }
      var t = e.clipboardData.getData("text/plain");
      if (!t) { return; }
      e.preventDefault();
      var rows = t.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n"), out = [], r0 = Math.min(state.sel.r, state.sel.r2), c0 = Math.min(state.sel.c, state.sel.c2);
      rows.forEach(function (line, i) { line.split("\t").forEach(function (v, j) { if (r0 + i < S.MAX_ROWS && c0 + j < S.MAX_COLS) { out.push({ c: S.addr(r0 + i, c0 + j), v: v }); } }); });
      setCells(out);
    });

    // ---- toolbar ----
    group("Text");
    btn("B", "Bold (Ctrl+B)", function () { formatSel({ b: "toggle" }); }, "tb-b");
    btn("I", "Italic (Ctrl+I)", function () { formatSel({ i: "toggle" }); }, "tb-i");
    btn("U", "Underline (Ctrl+U)", function () { formatSel({ u: "toggle" }); }, "tb-u");
    btn("S", "Strikethrough", function () { formatSel({ st: "toggle" }); }, "tb-s");
    function pick(label, options, fn) {
      var sel = el("select", "small"); sel.setAttribute("aria-label", label);
      options.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; sel.appendChild(op); });
      sel.addEventListener("change", function () { if (canEdit) { fn(sel.value); } sel.selectedIndex = 0; scroller.focus(); });
      cur.appendChild(sel); return sel;
    }
    pick("Font", [["", "Font"], ["Arial", "Arial"], ["Georgia", "Georgia"], ["Courier New", "Courier New"], ["Times New Roman", "Times New Roman"], ["Verdana", "Verdana"], ["Trebuchet MS", "Trebuchet MS"], ["Comic Sans MS", "Comic Sans MS"], ["Impact", "Impact"], ["system-ui", "Default"]], function (v) { formatSel({ ff: v === "system-ui" ? "" : v }); });
    pick("Font size", [["", "Size"], ["8", "8"], ["9", "9"], ["10", "10"], ["11", "11"], ["12", "12"], ["14", "14"], ["18", "18"], ["24", "24"], ["36", "36"], ["0", "Default"]], function (v) { formatSel({ sz: +v }); });
    group("Align");
    btn("Left", "Align left", function () { formatSel({ al: "l" }); });
    btn("Center", "Center", function () { formatSel({ al: "c" }); });
    btn("Right", "Align right", function () { formatSel({ al: "r" }); });
    pick("Vertical alignment", [["", "Vertical"], ["t", "Top"], ["m", "Middle"], ["b", "Bottom"]], function (v) { formatSel({ va: v }); });
    pick("Text wrapping", [["", "Wrapping"], ["", "Overflow"], ["wrap", "Wrap"], ["clip", "Clip"]], function (v) { formatSel({ wr: v }); });
    btn("Indent +", "Increase indent", function () { var f = cellOf(S.addr(state.sel.r, state.sel.c)).f || {}; formatSel({ ind: Math.min(8, (f.ind || 0) + 1) }); });
    btn("Indent -", "Decrease indent", function () { var f = cellOf(S.addr(state.sel.r, state.sel.c)).f || {}; formatSel({ ind: Math.max(0, (f.ind || 0) - 1) }); });
    pick("Text rotation", [["", "Rotation"], ["0", "None"], ["-90", "Down"], ["90", "Up"]], function (v) { formatSel({ rot: +v }); });
    group("Borders");
    var bStyle = el("select", "small"); bStyle.setAttribute("aria-label", "Border style");
    [["thin", "Thin"], ["medium", "Medium"], ["thick", "Thick"], ["dashed", "Dashed"], ["dotted", "Dotted"], ["double", "Double"]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; bStyle.appendChild(op); });
    cur.appendChild(bStyle);
    var bColor = el("input"); bColor.type = "color"; bColor.value = "#000000"; bColor.setAttribute("aria-label", "Border color"); cur.appendChild(bColor);
    function borders(where) {
      var s = norm(state.sel), v = bStyle.value + " " + bColor.value, none = where === "none";
      var list = [];
      for (var r = s.r1; r <= s.r2; r++) {
        for (var c = s.c1; c <= s.c2; c++) {
          var f = {}, old = cellOf(S.addr(r, c)).f || {}, q;
          for (q in old) { f[q] = old[q]; }
          var edge = { t: r === s.r1, b: r === s.r2, l: c === s.c1, r: c === s.c2 };
          if (none) { f.bt = ""; f.bb = ""; f.bl = ""; f.br = ""; }
          else if (where === "all") { f.bt = f.bb = f.bl = f.br = v; }
          else if (where === "outer") { if (edge.t) { f.bt = v; } if (edge.b) { f.bb = v; } if (edge.l) { f.bl = v; } if (edge.r) { f.br = v; } }
          else if (where === "inner") { if (!edge.t) { f.bt = v; } if (!edge.b) { f.bb = v; } if (!edge.l) { f.bl = v; } if (!edge.r) { f.br = v; } }
          else if (where === "top") { if (edge.t) { f.bt = v; } } else if (where === "bottom") { if (edge.b) { f.bb = v; } }
          else if (where === "left") { if (edge.l) { f.bl = v; } } else if (where === "right") { if (edge.r) { f.br = v; } }
          list.push({ c: S.addr(r, c), f: f });
        }
      }
      setCells(list);
    }
    pick("Borders", [["", "Borders"], ["all", "All"], ["outer", "Outer"], ["inner", "Inner"], ["top", "Top"], ["bottom", "Bottom"], ["left", "Left"], ["right", "Right"], ["none", "Clear"]], borders);
    group("Cells");
    btn("Merge", "Merge the selected cells into one", function () { var s = norm(state.sel); if (s.r1 === s.r2 && s.c1 === s.c2) { return; } send({ t: "merge", merge: { r1: s.r1, c1: s.c1, r2: s.r2, c2: s.c2 } }); });
    btn("Unmerge", "Split the merged cells in the selection", function () { var s = norm(state.sel); send({ t: "merge", un: true, merge: { r1: s.r1, c1: s.c1, r2: s.r2, c2: s.c2 } }); });
    pick("Freeze", [["", "Freeze"], ["none", "No rows or columns"], ["r1", "1 row"], ["r2", "2 rows"], ["rsel", "Rows up to here"], ["c1", "1 column"], ["c2", "2 columns"], ["csel", "Columns up to here"]], function (v) {
      var rows = grid.fr || 0, cols = grid.fc || 0;
      if (v === "none") { rows = 0; cols = 0; } else if (v === "r1") { rows = 1; } else if (v === "r2") { rows = 2; } else if (v === "rsel") { rows = norm(state.sel).r2 + 1; }
      else if (v === "c1") { cols = 1; } else if (v === "c2") { cols = 2; } else if (v === "csel") { cols = norm(state.sel).c2 + 1; }
      send({ t: "freeze", rows: rows, cols: cols });
    });
    group("Number");
    var fmtSel = el("select", "small"); fmtSel.setAttribute("aria-label", "Number format");
    // the same formats Format > Number lists in Sheets, each a code the Go engine writes; Custom takes any code
    [["", "Automatic"], ["@", "Plain text"], ["#,##0.00", "Number"], ["0.00%", "Percent"], ["0.00E+00", "Scientific"],
      ['_($* #,##0.00_);_($* (#,##0.00);_($* "-"??_);_(@_)', "Accounting"], ["#,##0.00;(#,##0.00)", "Financial"], ["$#,##0.00", "Currency"], ["$#,##0", "Currency rounded"],
      ["m/d/yyyy", "Date"], ["h:mm:ss AM/PM", "Time"], ["m/d/yyyy h:mm:ss", "Date time"], ["[h]:mm:ss", "Duration"], ["0", "1235"], ["#,##0", "1,235"], ["0.00", "1234.50"], ["0%", "12%"], ["yyyy-mm-dd", "2023-03-15"], ["custom", "Custom..."]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; fmtSel.appendChild(op); });
    fmtSel.addEventListener("change", function () {
      var v = fmtSel.value;
      if (v === "custom") { var f0 = cellOf(S.addr(state.sel.r, state.sel.c)).f || {}; v = window.prompt("Number format code, like #,##0.00;[Red](#,##0.00) or dd mmm yyyy", f0.fmt || ""); if (v === null) { fmtSel.selectedIndex = 0; return; } }
      formatSel({ fmt: v }); scroller.focus();
    });
    cur.appendChild(fmtSel);
    function colorPick(label, key) {
      var l = el("label", "small sheet-color", label), i = el("input"); i.type = "color"; i.value = key === "bg" ? "#fff3bf" : "#c92a2a";
      i.addEventListener("change", function () { var o = {}; o[key] = i.value; formatSel(o); });
      l.appendChild(i); cur.appendChild(l);
    }
    group("Color");
    colorPick("Fill", "bg"); colorPick("Text", "fg");
    group("Rules");
    var panel = el("div", "sheet-panel card"); panel.hidden = true; root.insertBefore(panel, bar);
    function ruleId() { return "r" + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36); }
    function selRange() { var s = norm(state.sel), a = S.addr(s.r1, s.c1), b = S.addr(s.r2, s.c2); return a === b ? a : a + ":" + b; }
    function field(label, node) { var l = el("label", "small sheet-field", label + " "); l.appendChild(node); return l; }
    function input(val, ph) { var i = el("input"); i.type = "text"; i.value = val || ""; if (ph) { i.placeholder = ph; } return i; }
    function choose(options, val) { var s = el("select", "small"); options.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; s.appendChild(op); }); s.value = val; return s; }
    function colorIn(val) { var i = el("input"); i.type = "color"; i.value = val; return i; }
    var COND_KINDS = [["gt", "Greater than"], ["gte", "Greater than or equal to"], ["lt", "Less than"], ["lte", "Less than or equal to"], ["eq", "Is equal to"], ["ne", "Is not equal to"], ["between", "Is between"], ["nbetween", "Is not between"],
      ["contains", "Text contains"], ["ncontains", "Text does not contain"], ["begins", "Text starts with"], ["ends", "Text ends with"], ["empty", "Is empty"], ["nempty", "Is not empty"], ["formula", "Custom formula is"], ["scale", "Color scale"]];
    function openCondPanel() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Conditional formatting"));
      var rng = input(selRange()), kind = choose(COND_KINDS, "gt"), v1 = input("", "value or formula"), v2 = input("", "and"), bg = colorIn("#ffc9c9"), fg = colorIn("#c92a2a"), bold = el("input");
      bold.type = "checkbox"; var lo = colorIn("#ffffff"), mid = colorIn("#ffd43b"), hi = colorIn("#2f9e44"), useMid = el("input"); useMid.type = "checkbox";
      var row = el("div", "sheet-panel-row");
      [field("Apply to", rng), field("Format cells if", kind), field("", v1), field("", v2), field("Fill", bg), field("Text", fg), field("Bold", bold), field("Low", lo), field("Middle", mid), field("", useMid), field("High", hi)].forEach(function (n) { row.appendChild(n); });
      panel.appendChild(row);
      function sync() { var sc = kind.value === "scale", one = ["empty", "nempty", "scale"].indexOf(kind.value) >= 0; v1.hidden = one; v2.hidden = kind.value !== "between" && kind.value !== "nbetween"; [bg, fg, bold].forEach(function (n) { n.parentNode.hidden = sc; }); [lo, mid, useMid, hi].forEach(function (n) { n.parentNode.hidden = !sc; }); }
      kind.addEventListener("change", sync); sync();
      var add = el("button", "ghost small primary", "Done"); add.type = "button";
      add.addEventListener("click", function () {
        var r = { id: ruleId(), range: rng.value.trim().toUpperCase(), kind: kind.value };
        if (!S.rangesOf(r.range).length) { state.status = "Write the range like A1:B9."; draw(); return; }
        if (r.kind === "scale") { r.scale = [{ k: "min", c: lo.value }].concat(useMid.checked ? [{ k: "percentile", v: "50", c: mid.value }] : [], [{ k: "max", c: hi.value }]); }
        else { r.v1 = v1.value; r.v2 = v2.value; r.look = { bg: bg.value, fg: fg.value, b: bold.checked || undefined }; if (!r.look.b) { delete r.look.b; } }
        send({ t: "cf", cond: r }); panel.hidden = true;
      });
      panel.appendChild(add);
      (grid.cond || []).forEach(function (c) {
        var line = el("div", "small sheet-rule", c.range + "  " + (COND_KINDS.filter(function (k) { return k[0] === c.kind; })[0] || ["", c.kind])[1] + (c.v1 ? " " + c.v1 : "") + "  ");
        var x = el("button", "ghost small", "Remove"); x.type = "button"; x.addEventListener("click", function () { send({ t: "cf", id: c.id }); panel.hidden = true; });
        line.appendChild(x); panel.appendChild(line);
      });
    }
    var DV_KINDS = [["list", "Dropdown"], ["listrange", "Dropdown from a range"], ["number", "Number"], ["text", "Text"], ["date", "Date"], ["email", "Email address"], ["url", "Link"], ["checkbox", "Checkbox"], ["custom", "Custom formula"]];
    function openValidPanel() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Data validation"));
      var rng = input(selRange()), kind = choose(DV_KINDS, "list"), op = choose([["gt", "greater than"], ["gte", "greater than or equal to"], ["lt", "less than"], ["lte", "less than or equal to"], ["eq", "equal to"], ["ne", "not equal to"], ["between", "between"], ["nbetween", "not between"], ["contains", "contains"], ["ncontains", "does not contain"]], "between");
      var items = input("", "Open, Closed, On hold"), v1 = input("", "value, range or formula"), v2 = input("", "and"), strict = el("input"), help = input("", "Help text"), on = input("", "TRUE"), off = input("", "FALSE");
      strict.type = "checkbox"; strict.checked = true;
      var row = el("div", "sheet-panel-row");
      [field("Apply to", rng), field("Criteria", kind), field("", op), field("Items", items), field("", v1), field("", v2), field("Checked", on), field("Unchecked", off), field("Refuse bad input", strict), field("Help", help)].forEach(function (n) { row.appendChild(n); });
      panel.appendChild(row);
      function sync() {
        var k = kind.value, cmp = k === "number" || k === "date" || k === "text";
        items.parentNode.hidden = k !== "list"; op.hidden = !cmp; v1.hidden = !(cmp || k === "listrange" || k === "custom"); v2.hidden = !(cmp && /between/.test(op.value));
        on.parentNode.hidden = off.parentNode.hidden = k !== "checkbox";
        if (k === "text") { Array.prototype.forEach.call(op.options, function (o) { o.hidden = ["contains", "ncontains", "eq"].indexOf(o.value) < 0; }); if (["contains", "ncontains", "eq"].indexOf(op.value) < 0) { op.value = "contains"; } }
        else { Array.prototype.forEach.call(op.options, function (o) { o.hidden = o.value === "contains" || o.value === "ncontains"; }); if (op.value === "contains" || op.value === "ncontains") { op.value = "between"; } }
      }
      kind.addEventListener("change", sync); op.addEventListener("change", sync); sync();
      var add = el("button", "ghost small primary", "Done"); add.type = "button";
      add.addEventListener("click", function () {
        var r = { id: ruleId(), range: rng.value.trim().toUpperCase(), kind: kind.value };
        if (!S.rangesOf(r.range).length) { state.status = "Write the range like A1:B9."; draw(); return; }
        if (r.kind === "list") { r.items = items.value.split(",").map(function (x) { return x.trim(); }).filter(Boolean); }
        else if (r.kind === "checkbox") { if (on.value) { r.on = on.value; } if (off.value) { r.off = off.value; } }
        else { r.v1 = v1.value; if (!v2.hidden) { r.v2 = v2.value; } if (!op.hidden) { r.op = op.value; } }
        if (strict.checked) { r.strict = true; }
        if (help.value) { r.help = help.value; }
        send({ t: "dv", rule: r }); panel.hidden = true;
      });
      panel.appendChild(add);
      (grid.valid || []).forEach(function (c) {
        var line = el("div", "small sheet-rule", c.range + "  " + (DV_KINDS.filter(function (k) { return k[0] === c.kind; })[0] || ["", c.kind])[1] + "  ");
        var x = el("button", "ghost small", "Remove"); x.type = "button"; x.addEventListener("click", function () { send({ t: "dv", id: c.id }); panel.hidden = true; });
        line.appendChild(x); panel.appendChild(line);
      });
    }
    btn("Format rules", "Conditional formatting rules for the selected cells", openCondPanel);
    btn("Validation", "Data validation: dropdowns, checkboxes and limits on what a cell takes", openValidPanel);
    btn("Close panel", "Close the rules panel", function () { panel.hidden = true; });
    group("Data");
    function usedBlock() {
      var r2 = 0, c2 = 0, k, p;
      for (k in grid.cells) { if (grid.cells[k].v) { p = S.parseAddr(k); if (p) { r2 = Math.max(r2, p.r); c2 = Math.max(c2, p.c); } } }
      return { r1: 0, c1: 0, r2: r2, c2: c2 };
    }
    function sortBy(desc, header) {
      var s = norm(state.sel), b = (s.r1 === s.r2 && s.c1 === s.c2) ? usedBlock() : s, col = state.sel.c;
      if (col < b.c1 || col > b.c2) { col = b.c1; }
      send({ t: "sort", merge: { r1: b.r1, c1: b.c1, r2: b.r2, c2: b.c2 }, keys: [{ col: col, desc: desc || undefined }], header: header || undefined });
    }
    pick("Sort", [["", "Sort"], ["az", "A to Z"], ["azh", "A to Z, first row is a header"], ["za", "Z to A"], ["zah", "Z to A, first row is a header"]], function (v) { sortBy(v[0] === "z" && v[1] === "a", /h$/.test(v)); });
    btn("Fill down", "Fill the selection down from its first row (Ctrl+D)", function () { fill("down"); });
    btn("Fill right", "Fill the selection right from its first column (Ctrl+R)", function () { fill("right"); });
    btn("Find", "Find and replace (Ctrl+H)", function () { openFind(); });
    // fillCells carries the block src on over count more rows or columns in one direction (down, up, right or left)
    function fillCells(src, dir, count) {
      var out = [], vert = dir === "down" || dir === "up", back = dir === "up" || dir === "left";
      var lines = vert ? src.c2 - src.c1 + 1 : src.r2 - src.r1 + 1, len = vert ? src.r2 - src.r1 + 1 : src.c2 - src.c1 + 1;
      for (var ln = 0; ln < lines; ln++) {
        var ids = [], vals = [], i, k;
        for (i = 0; i < len; i++) { var ad = vert ? S.addr(src.r1 + i, src.c1 + ln) : S.addr(src.r1 + ln, src.c1 + i); ids.push(ad); vals.push(cellOf(ad).v || ""); }
        var plain = vals.every(function (v) { return v[0] !== "="; }), series = plain ? S.fillSeries(vals, count, back) : null;
        for (k = 0; k < count; k++) {
          var idx = back ? len - 1 - (k % len) : k % len, toR, toC, dr = 0, dc = 0;
          if (vert) { toR = back ? src.r1 - 1 - k : src.r2 + 1 + k; toC = src.c1 + ln; dr = toR - (src.r1 + idx); }
          else { toC = back ? src.c1 - 1 - k : src.c2 + 1 + k; toR = src.r1 + ln; dc = toC - (src.c1 + idx); }
          if (toR < 0 || toC < 0 || toR >= S.MAX_ROWS || toC >= S.MAX_COLS) { continue; }
          var item = { c: S.addr(toR, toC) }, srcCell = cellOf(ids[idx]);
          item.v = plain ? series[k] : (vals[idx][0] === "=" ? "=" + S.shiftFormula(vals[idx].slice(1), dr, dc) : vals[idx]);
          if (srcCell.f) { item.f = srcCell.f; }
          out.push(item);
        }
      }
      setCells(out);
    }
    // fill carries the first row (or column) of a selection over the rest of it, formulas moving the way a copy does
    function fill(dir) {
      var s = norm(state.sel);
      if (dir === "down") { if (s.r2 === s.r1) { return; } var first = { r1: s.r1, r2: s.r1, c1: s.c1, c2: s.c2 }; fillCells(first, "down", s.r2 - s.r1); }
      else { if (s.c2 === s.c1) { return; } fillCells({ r1: s.r1, r2: s.r2, c1: s.c1, c2: s.c1 }, "right", s.c2 - s.c1); }
    }
    // ---- the fill handle: drag the corner of the selection to carry it on ----
    function fillTarget(p) {
      var src = state.fill.src, dr = p.r < src.r1 ? p.r - src.r1 : p.r > src.r2 ? p.r - src.r2 : 0, dc = p.c < src.c1 ? p.c - src.c1 : p.c > src.c2 ? p.c - src.c2 : 0, f = state.fill;
      if (!dr && !dc) { f.to = null; f.count = 0; return; }
      if (Math.abs(dr) >= Math.abs(dc)) { f.dir = dr > 0 ? "down" : "up"; f.count = Math.abs(dr); f.to = dr > 0 ? { r1: src.r2 + 1, r2: src.r2 + dr, c1: src.c1, c2: src.c2 } : { r1: src.r1 + dr, r2: src.r1 - 1, c1: src.c1, c2: src.c2 }; }
      else { f.dir = dc > 0 ? "right" : "left"; f.count = Math.abs(dc); f.to = dc > 0 ? { r1: src.r1, r2: src.r2, c1: src.c2 + 1, c2: src.c2 + dc } : { r1: src.r1, r2: src.r2, c1: src.c1 + dc, c2: src.c1 - 1 }; }
    }
    function startFill(e) {
      e.preventDefault(); e.stopPropagation();
      state.fill = { src: norm(state.sel), to: null, dir: "", count: 0 };
      function move(ev2) {
        var host = scroller.getBoundingClientRect();
        if (ev2.clientY > host.bottom - 24) { scroller.scrollTop += 24; } else if (ev2.clientY < host.top + 48) { scroller.scrollTop -= 24; }
        var el2 = document.elementFromPoint(ev2.clientX, ev2.clientY), p = el2 && cellAt(el2);
        if (p) { fillTarget(p); draw(); }
      }
      function up() {
        document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up);
        var f = state.fill; state.fill = null;
        if (f && f.to && f.count > 0) {
          fillCells(f.src, f.dir, f.count);
          state.sel = { r: Math.min(f.src.r1, f.to.r1), c: Math.min(f.src.c1, f.to.c1), r2: Math.max(f.src.r2, f.to.r2), c2: Math.max(f.src.c2, f.to.c2) };
        }
        draw();
      }
      document.addEventListener("mousemove", move); document.addEventListener("mouseup", up);
    }
    // a double click on the handle fills down as far as the column beside the selection goes
    function fillToNeighbour() {
      var s = norm(state.sel), col = s.c1 > 0 ? s.c1 - 1 : s.c2 + 1, r = s.r2;
      function has(rr) { var c = grid.cells[S.addr(rr, col)]; return !!(c && c.v); }
      if (!has(r + 1) && !(s.c1 > 0 && s.c2 + 1 < colsN() && (col = s.c2 + 1) && has(r + 1))) { return; }
      var end = r; while (end + 1 < rowsN() && has(end + 1)) { end++; }
      if (end > r) { fillCells(s, "down", end - r); state.sel = { r: s.r1, c: s.c1, r2: end, c2: s.c2 }; draw(); }
    }
    // smart fill: the column of the active cell is filled from the examples already typed in it, by the pattern they share with the cells beside it
    function smartFillSel() {
      if (!canEdit) { return; }
      var col = state.sel.c, r = state.sel.r, side = [], c;
      for (c = col - 1; c >= 0 && side.length < 4; c--) { side.push(c); }
      if (!side.length) { for (c = col + 1; c < colsN() && side.length < 4; c++) { side.push(c); } }
      function txt(rr, cc) { var cell = grid.cells[S.addr(rr, cc)]; return cell && cell.v ? S.text(evaluator().cell(S.addr(rr, cc))) : ""; }
      function rowHas(rr) { return side.some(function (cc) { return txt(rr, cc) !== ""; }); }
      var top = r, bot = r;
      while (top > 0 && (rowHas(top - 1) || cellOf(S.addr(top - 1, col)).v)) { top--; }
      while (bot + 1 < rowsN() && (rowHas(bot + 1) || cellOf(S.addr(bot + 1, col)).v)) { bot++; }
      var ins = [], outs = [], rows = [];
      for (var rr = top; rr <= bot; rr++) { rows.push(rr); ins.push(side.map(function (cc) { return txt(rr, cc); })); var own = cellOf(S.addr(rr, col)).v || ""; outs.push(own[0] === "=" ? "" : own); }
      var res = S.smartFill(ins, outs);
      if (!res) { state.status = "Smart fill needs one or two examples typed in this column first, beside the cells they come from."; draw(); return; }
      var list = [], n = 0;
      rows.forEach(function (rw, i) { if (outs[i] === "" && res[i] !== null && res[i] !== "") { list.push({ c: S.addr(rw, col), v: res[i] }); n++; } });
      setCells(list);
      state.status = "Smart fill filled " + n + " cell" + (n === 1 ? "" : "s") + ".";
      draw();
    }

    // ---- the filter: a header row with a button on each column, and filter views saved by name ----
    function clone(x) { return JSON.parse(JSON.stringify(x)); }
    function currentRegion(r, c) {
      function filled(rr, cc) { if (rr < 0 || cc < 0 || rr >= rowsN() || cc >= colsN()) { return false; } var x = grid.cells[S.addr(rr, cc)]; return !!(x && x.v); }
      var r1 = r, r2 = r, c1 = c, c2 = c, ch = true, i;
      if (!filled(r, c)) { var u = usedBlock(); return u; }
      while (ch) {
        ch = false;
        for (i = c1 - 1; i <= c2 + 1 && !ch; i++) { if (filled(r1 - 1, i)) { r1--; ch = true; } }
        for (i = c1 - 1; i <= c2 + 1 && !ch; i++) { if (filled(r2 + 1, i)) { r2++; ch = true; } }
        for (i = r1 - 1; i <= r2 + 1 && !ch; i++) { if (filled(i, c1 - 1)) { c1--; ch = true; } }
        for (i = r1 - 1; i <= r2 + 1 && !ch; i++) { if (filled(i, c2 + 1)) { c2++; ch = true; } }
      }
      return { r1: r1, c1: c1, r2: r2, c2: c2 };
    }
    function blockToFilter() {
      var s = norm(state.sel), b = (s.r1 === s.r2 && s.c1 === s.c2) ? currentRegion(s.r1, s.c1) : s;
      return { r1: b.r1, c1: b.c1, r2: Math.max(b.r2, b.r1 + 1), c2: b.c2 };
    }
    function toggleFilter() {
      if (state.view) { state.view = ""; draw(); return; }
      if (grid.filter) { send({ t: "filter" }); return; }
      send({ t: "filter", filter: blockToFilter() });
    }
    function sendFilter(f) {
      if (state.view) { f.id = state.view; send({ t: "fview", id: state.view, filter: f }); } else { delete f.id; delete f.name; send({ t: "filter", filter: f }); }
    }
    var fmenu = null;
    function closeFmenu() { if (fmenu) { fmenu.remove(); fmenu = null; } }
    document.addEventListener("mousedown", function (e) { if (fmenu && !fmenu.contains(e.target) && !(e.target.closest && e.target.closest(".sheet-fbtn"))) { closeFmenu(); } });
    var CRIT_KINDS = [["", "None"], ["empty", "Is empty"], ["nempty", "Is not empty"], ["contains", "Text contains"], ["ncontains", "Text does not contain"], ["begins", "Text starts with"], ["ends", "Text ends with"], ["eq", "Is equal to"], ["ne", "Is not equal to"], ["gt", "Greater than"], ["gte", "Greater than or equal to"], ["lt", "Less than"], ["lte", "Less than or equal to"], ["between", "Is between"], ["nbetween", "Is not between"], ["formula", "Custom formula is"]];
    function openFilterMenu(col, td) {
      closeFmenu(); closeDrop();
      var fl = activeFilter(); if (!fl) { return; }
      var crit = clone((fl.cols || []).filter(function (x) { return x.c === col; })[0] || { c: col });
      // every value the column shows, with how many rows hold it
      var e = evaluator(), counts = {}, fills = {}, texts = {}, rr, want = [];
      for (rr = fl.r1 + 1; rr <= fl.r2; rr++) { want.push(S.addr(rr, col)); }
      e.warm(want);
      want.forEach(function (a) {
        var cell = grid.cells[a], v = e.cell(a), t = v.k === "" ? "" : S.formatted(v, cell && cell.f).t;
        counts[t] = (counts[t] || 0) + 1;
        var f = cell && cell.f; if (f && f.bg) { fills[f.bg.toLowerCase()] = true; } if (f && f.fg) { texts[f.fg.toLowerCase()] = true; }
      });
      var vals = Object.keys(counts).sort(function (x, y) { if (x === "") { return 1; } if (y === "") { return -1; } return x.localeCompare(y, undefined, { numeric: true }); });
      var off = {}; (crit.hide || []).forEach(function (h) { off[h] = true; });
      var box = el("div", "sheet-fmenu card"); box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Filter column " + S.colName(col));
      function sec(title) { var d = el("div", "sheet-fsec"); d.appendChild(el("strong", "small", title)); box.appendChild(d); return d; }
      var sortRow = el("div", "sheet-fsort");
      [["Sort A to Z", false], ["Sort Z to A", true]].forEach(function (o) {
        var b = el("button", "ghost small", o[0]); b.type = "button"; b.disabled = !canEdit;
        b.addEventListener("click", function () { send({ t: "sort", merge: { r1: fl.r1, c1: fl.c1, r2: fl.r2, c2: fl.c2 }, keys: [{ col: col, desc: o[1] || undefined }], header: true }); closeFmenu(); });
        sortRow.appendChild(b);
      });
      box.appendChild(sortRow);
      var cs = sec("Filter by color");
      function colorSel(label, set, cur) {
        var sl = el("select", "small"); sl.setAttribute("aria-label", label);
        [["", label + ": any"], ["none", label + ": none"]].concat(Object.keys(set).map(function (c) { return [c, label + " " + c]; })).forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; sl.appendChild(op); });
        sl.value = cur || ""; cs.appendChild(sl); return sl;
      }
      var bgSel = colorSel("Fill", fills, crit.bg), fgSel = colorSel("Text", texts, crit.fg);
      var cd = sec("Filter by condition");
      var kind = choose(CRIT_KINDS, crit.kind || ""), v1 = input(crit.v1 || "", "value or formula"), v2 = input(crit.v2 || "", "and");
      cd.appendChild(kind); cd.appendChild(v1); cd.appendChild(v2);
      function syncK() { var one = ["", "empty", "nempty"].indexOf(kind.value) >= 0; v1.hidden = one; v2.hidden = kind.value !== "between" && kind.value !== "nbetween"; }
      kind.addEventListener("change", syncK); syncK();
      var vs = sec("Filter by values");
      var search = input("", "Search"); vs.appendChild(search);
      var links = el("div", "small"), all = el("button", "ghost small", "Select all"), none = el("button", "ghost small", "Clear");
      all.type = none.type = "button"; links.appendChild(all); links.appendChild(none); vs.appendChild(links);
      var list = el("div", "sheet-flist"); vs.appendChild(list);
      var shownVals = vals.slice(0, 500), boxes = [];
      shownVals.forEach(function (t) {
        var row = el("label", "sheet-fitem"), cb = el("input"); cb.type = "checkbox"; cb.checked = !off[t];
        row.appendChild(cb); row.appendChild(document.createTextNode(" " + (t === "" ? "(Blanks)" : t) + " ")); row.appendChild(el("span", "muted small", "(" + counts[t] + ")"));
        row.dataset.t = t.toLowerCase(); list.appendChild(row); boxes.push({ t: t, cb: cb, row: row });
      });
      if (vals.length > shownVals.length) { list.appendChild(el("div", "muted small", "and " + (vals.length - shownVals.length) + " more values, shown by the search or the condition")); }
      search.addEventListener("input", function () { var q = search.value.toLowerCase(); boxes.forEach(function (b) { b.row.hidden = q !== "" && b.row.dataset.t.indexOf(q) < 0; }); });
      all.addEventListener("click", function () { boxes.forEach(function (b) { if (!b.row.hidden) { b.cb.checked = true; } }); });
      none.addEventListener("click", function () { boxes.forEach(function (b) { if (!b.row.hidden) { b.cb.checked = false; } }); });
      var act = el("div", "sheet-fact"), ok = el("button", "ghost small primary", "OK"), cancel2 = el("button", "ghost small", "Cancel"), clear = el("button", "ghost small", "Clear this column");
      [ok, cancel2, clear].forEach(function (b) { b.type = "button"; act.appendChild(b); });
      box.appendChild(act);
      function commitCrit(nc) {
        var nf = clone(fl);
        nf.cols = (nf.cols || []).filter(function (x) { return x.c !== col; });
        if (nc) { nf.cols.push(nc); nf.cols.sort(function (x, y) { return x.c - y.c; }); }
        if (!nf.cols.length) { delete nf.cols; }
        sendFilter(nf); closeFmenu();
      }
      ok.addEventListener("click", function () {
        var nc = { c: col }, listed = {}, hide = [];
        boxes.forEach(function (b) { listed[b.t] = true; if (!b.cb.checked) { hide.push(b.t); } });
        (crit.hide || []).forEach(function (h) { if (!listed[h] && counts[h] === undefined) { hide.push(h); } });
        if (hide.length) { nc.hide = hide; }
        if (kind.value) { nc.kind = kind.value; nc.v1 = v1.value; if (!v2.hidden) { nc.v2 = v2.value; } }
        if (bgSel.value) { nc.bg = bgSel.value; }
        if (fgSel.value) { nc.fg = fgSel.value; }
        commitCrit(Object.keys(nc).length > 1 ? nc : null);
      });
      cancel2.addEventListener("click", closeFmenu);
      clear.addEventListener("click", function () { commitCrit(null); });
      var rect = td.getBoundingClientRect(), host = scroller.getBoundingClientRect();
      box.style.left = Math.max(0, Math.min(rect.left - host.left + scroller.scrollLeft, scroller.scrollLeft + host.width - 290)) + "px"; box.style.top = (rect.bottom - host.top + scroller.scrollTop) + "px";
      scroller.appendChild(box); fmenu = box;
    }
    // filter views: saved filters each person turns on for themselves, which change nothing on anyone else's screen
    var viewBar = el("div", "sheet-viewbar small"); viewBar.hidden = true; root.insertBefore(viewBar, bar);
    function drawView() {
      var vw = state.view ? (grid.views || []).filter(function (x) { return x.id === state.view; })[0] : null;
      viewBar.hidden = !vw; if (!vw) { return; }
      viewBar.textContent = "";
      viewBar.appendChild(el("strong", "", "Filter view: " + (vw.name || "Untitled") + "  "));
      function vb(label, fn) { var b = el("button", "ghost small", label); b.type = "button"; b.addEventListener("click", fn); viewBar.appendChild(b); }
      if (canEdit) {
        vb("Rename", function () { var n = ask("Name this filter view", vw.name || ""); if (n) { var nf = clone(vw); nf.name = n; send({ t: "fview", id: vw.id, filter: nf }); } });
        vb("Duplicate", function () { var nf = clone(vw), id = ruleId(); nf.id = id; nf.name = (vw.name || "View") + " copy"; send({ t: "fview", id: id, filter: nf }); state.view = id; draw(); });
        vb("Delete", function () { var id = vw.id; state.view = ""; send({ t: "fview", id: id }); draw(); });
      }
      vb("Close", function () { state.view = ""; draw(); });
    }
    function openViews() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Filter views"));
      panel.appendChild(el("div", "small muted", "A filter view hides rows on your screen only. Everyone else keeps seeing the sheet as it is."));
      (grid.views || []).forEach(function (vw) {
        var line = el("div", "small sheet-rule", (vw.name || "Untitled") + "  (" + S.colName(vw.c1) + (vw.r1 + 1) + ":" + S.colName(vw.c2) + (vw.r2 + 1) + ")  ");
        var b = el("button", "ghost small", "Open"); b.type = "button"; b.addEventListener("click", function () { state.view = vw.id; panel.hidden = true; draw(); });
        line.appendChild(b); panel.appendChild(line);
      });
      if (canEdit) {
        var mk = el("button", "ghost small primary", "Create a new filter view"); mk.type = "button";
        mk.addEventListener("click", function () {
          var n = ask("Name this filter view", "Filter view " + ((grid.views || []).length + 1)); if (!n) { return; }
          var f = grid.filter ? clone(grid.filter) : blockToFilter(), id = ruleId(); f.id = id; f.name = n;
          send({ t: "fview", id: id, filter: f }); state.view = id; panel.hidden = true; draw();
        });
        panel.appendChild(mk);
      }
    }

    // ---- pivot tables: a definition per table, drawn by a PIVOTTABLE formula in its first cell; every change is saved as you make it ----
    var PIVOT_FNS = [["SUM", "Sum"], ["COUNT", "Count (numbers)"], ["COUNTA", "Count (not empty)"], ["COUNTUNIQUE", "Count unique"], ["AVERAGE", "Average"], ["MAX", "Max"], ["MIN", "Min"], ["MEDIAN", "Median"], ["PRODUCT", "Product"], ["STDEV", "Standard deviation"], ["STDEVP", "Standard deviation (population)"], ["VAR", "Variance"], ["VARP", "Variance (population)"]];
    function quoteTabName(nm) { return /^[A-Za-z_][A-Za-z0-9_.]*$/.test(nm) && !/^[A-Za-z]{1,3}[0-9]{1,5}$/.test(nm) ? nm : "'" + nm.replace(/'/g, "''") + "'"; }
    function pivotRef(b) { return quoteTabName(S.tabName(grid)) + "!" + S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2); }
    // the grid and evaluator a pivot's source range reads from
    function pivotSource(src) {
      var m = /^(?:'((?:[^']|'')+)'|([A-Za-z_][A-Za-z0-9_.]*)!)?\$?([A-Za-z]{1,3})\$?([0-9]+):\$?([A-Za-z]{1,3})\$?([0-9]+)$/.exec(src || "");
      if (!m) { return null; }
      var name = m[1] !== undefined ? m[1].replace(/''/g, "'") : m[2], tab = name ? S.allTabs(doc).filter(function (t) { return S.tabName(t).toLowerCase() === name.toLowerCase(); })[0] : grid;
      if (!tab) { return null; }
      return { tab: tab, id: tab.id || "", c1: S.colIndex(m[3].toUpperCase()), r1: +m[4] - 1, c2: S.colIndex(m[5].toUpperCase()), r2: +m[6] - 1 };
    }
    function openPivot() {
      panel.textContent = ""; panel.hidden = false;
      var found = [];
      S.allTabs(doc).forEach(function (t) { (t.pivots || []).forEach(function (p) { found.push({ tab: t.id || "", def: p }); }); });
      var model = null;
      var host = el("div", "sheet-pivot");
      panel.appendChild(el("strong", "", "Pivot table")); panel.appendChild(host);
      function begin(existing) {
        if (existing) { model = { tab: existing.tab, def: clone(existing.def), isNew: false }; }
        else {
          var s0 = norm(state.sel), b = (s0.r1 === s0.r2 && s0.c1 === s0.c2) ? currentRegion(s0.r1, s0.c1) : s0;
          model = { tab: "", def: { id: ruleId(), src: pivotRef(b), rows: [], cols: [], vals: [], filters: [] }, isNew: true };
        }
        render();
      }
      function change() {
        if (!model.isNew) { send({ t: "pivot", tab: model.tab, id: model.def.id, pivot: clone(model.def) }); }
        render();
      }
      function headers() {
        var so = pivotSource(model.def.src); if (!so) { return []; }
        var e = so.tab === grid ? evaluator() : new S.Eval(so.tab, doc, so.id), out = [];
        for (var c = so.c1; c <= so.c2; c++) { out.push(S.text(e.cell(S.addr(so.r1, c))) || ("Column " + S.colName(c))); }
        return out;
      }
      function itemsOf(ci) {
        var so = pivotSource(model.def.src); if (!so) { return []; }
        var e = so.tab === grid ? evaluator() : new S.Eval(so.tab, doc, so.id), seen = {}, out = [];
        for (var r = so.r1 + 1; r <= so.r2 && out.length < 300; r++) { var t = S.text(e.cell(S.addr(r, so.c1 + ci))); if (!seen[t]) { seen[t] = true; out.push(t); } }
        return out.sort(function (a, b) { return a.localeCompare(b, undefined, { numeric: true }); });
      }
      function render() {
        host.textContent = "";
        if (!model) {
          if (found.length) {
            host.appendChild(el("div", "small muted", "Pivot tables in this file:"));
            found.forEach(function (f) { var b = el("button", "ghost small", S.tabName(S.tabOf(doc, f.tab)) + ": " + f.def.src); b.type = "button"; b.addEventListener("click", function () { if (f.tab !== active) { switchTo(f.tab); } begin(f); }); host.appendChild(b); });
          }
          if (canEdit) { var nb = el("button", "ghost small primary", "Create a pivot table from the selection"); nb.type = "button"; nb.addEventListener("click", function () { begin(null); }); host.appendChild(nb); }
          return;
        }
        var d = model.def, hs = headers();
        var top = el("div", "sheet-panel-row");
        var rng = input(d.src); rng.style.width = "16rem";
        rng.addEventListener("change", function () { d.src = rng.value.trim(); change(); });
        top.appendChild(field("Data range", rng)); host.appendChild(top);
        if (!hs.length) { host.appendChild(el("div", "small", "Write the data range like Sheet1!A1:D99, with the column names in its first row.")); }
        function fieldSel(cur, fn) { var sl = el("select", "small"); hs.forEach(function (h, i) { var o = el("option", "", h); o.value = String(i); sl.appendChild(o); }); sl.value = String(cur); sl.addEventListener("change", function () { fn(+sl.value); }); return sl; }
        function area(title, key, make) {
          var box = el("div", "sheet-pivot-area"); box.appendChild(el("strong", "small", title));
          d[key].forEach(function (x, i) {
            var row = el("div", "sheet-panel-row"); row.appendChild(fieldSel(x.c, function (v) { x.c = v; change(); }));
            make(row, x, i);
            var rm = el("button", "ghost small", "Remove"); rm.type = "button"; rm.addEventListener("click", function () { d[key].splice(i, 1); change(); }); row.appendChild(rm);
            box.appendChild(row);
          });
          var add = el("select", "small"); add.setAttribute("aria-label", "Add " + title);
          var o0 = el("option", "", "Add"); o0.value = ""; add.appendChild(o0);
          hs.forEach(function (h, i) { var o = el("option", "", h); o.value = String(i); add.appendChild(o); });
          add.addEventListener("change", function () { if (add.value !== "") { var nx = { c: +add.value }; if (key === "vals") { nx.fn = "SUM"; } d[key].push(nx); change(); } });
          box.appendChild(add); host.appendChild(box);
        }
        function order(row, x) { var sl = choose([["", "A to Z"], ["desc", "Z to A"]], x.desc ? "desc" : ""); sl.addEventListener("change", function () { if (sl.value) { x.desc = true; } else { delete x.desc; } change(); }); row.appendChild(sl); }
        area("Rows", "rows", order); area("Columns", "cols", order);
        area("Values", "vals", function (row, x) {
          var fn = choose(PIVOT_FNS, (x.fn || "SUM").toUpperCase()); fn.addEventListener("change", function () { x.fn = fn.value; change(); }); row.appendChild(fn);
          var sh = choose([["", "Show as value"], ["row", "% of row total"], ["col", "% of column total"], ["all", "% of grand total"]], x.show || ""); sh.addEventListener("change", function () { if (sh.value) { x.show = sh.value; } else { delete x.show; } change(); }); row.appendChild(sh);
        });
        d.filters = d.filters || [];
        area("Filters", "filters", function (row, x) {
          var items = itemsOf(x.c), hide = x.hide || [];
          var sum = el("button", "ghost small", (items.length - hide.length) + " of " + items.length + " items shown"); sum.type = "button";
          sum.addEventListener("click", function () {
            var list = el("div", "sheet-flist");
            items.forEach(function (it) { var l = el("label", "sheet-fitem"), cb = el("input"); cb.type = "checkbox"; cb.checked = hide.indexOf(it) < 0; cb.addEventListener("change", function () { var h = (x.hide || []).filter(function (y) { return y !== it; }); if (!cb.checked) { h.push(it); } if (h.length) { x.hide = h; } else { delete x.hide; } change(); }); l.appendChild(cb); l.appendChild(document.createTextNode(" " + (it === "" ? "(Blanks)" : it))); list.appendChild(l); });
            row.parentNode.insertBefore(list, row.nextSibling); sum.disabled = true;
          });
          row.appendChild(sum);
        });
        var opts = el("div", "sheet-panel-row");
        [["norowto", "Hide the grand total column"], ["nocolto", "Hide the grand total row"], ["nosub", "Hide subtotals"], ["valrows", "Show several values down the rows"]].forEach(function (o) {
          var cb = el("input"); cb.type = "checkbox"; cb.checked = !!d[o[0]]; cb.addEventListener("change", function () { if (cb.checked) { d[o[0]] = true; } else { delete d[o[0]]; } change(); });
          opts.appendChild(field(o[1], cb));
        });
        host.appendChild(opts);
        var act = el("div", "sheet-panel-row");
        if (model.isNew) {
          var mk = el("button", "ghost small primary", "Create on a new sheet"); mk.type = "button";
          mk.addEventListener("click", function () {
            var id = tabId(); model.tab = id; model.isNew = false;
            send({ t: "addtab", id: id, name: "Pivot table " + (found.length + 1) });
            active = id;
            send({ t: "pivot", tab: id, id: d.id, pivot: clone(d) });
            send({ t: "set", tab: id, cells: [{ c: "A1", v: '=PIVOTTABLE("' + d.id + '")' }] });
            found.push({ tab: id, def: d }); render();
          });
          act.appendChild(mk);
        } else {
          var rmv = el("button", "ghost small", "Delete this pivot table"); rmv.type = "button";
          rmv.addEventListener("click", function () { send({ t: "pivot", tab: model.tab, id: d.id }); send({ t: "set", tab: model.tab, cells: [{ c: "A1", v: "" }] }); model = null; panel.hidden = true; });
          act.appendChild(rmv);
        }
        host.appendChild(act);
      }
      render();
    }
    // ---- find and replace ----
    var findBox = null;
    function openFind() {
      panel.textContent = ""; panel.hidden = false;
      var q = input("", "Find"), rep = input("", "Replace with"), cs = el("input"), whole = el("input"), formulas = el("input"), allTabs = el("input"), info = el("span", "small muted");
      [cs, whole, formulas, allTabs].forEach(function (c) { c.type = "checkbox"; });
      var row = el("div", "sheet-panel-row");
      [field("Find", q), field("Replace with", rep), field("Match case", cs), field("Match whole cell", whole), field("Search formulas", formulas), field("All sheets", allTabs)].forEach(function (n) { row.appendChild(n); });
      panel.appendChild(el("strong", "", "Find and replace")); panel.appendChild(row);
      function hits() {
        var out = [], needle = cs.checked ? q.value : q.value.toLowerCase();
        if (!needle) { return out; }
        (allTabs.checked ? S.allTabs(doc) : [grid]).forEach(function (t) {
          var id = t.id || "", e = (t === grid) ? evaluator() : new S.Eval(t, doc, id), keys = Object.keys(t.cells);
          keys.sort(function (x, y) { var p = S.parseAddr(x), z = S.parseAddr(y); return p.r - z.r || p.c - z.c; });
          keys.forEach(function (k) {
            var raw = t.cells[k].v || "", text = formulas.checked || raw[0] !== "=" ? raw : S.text(e.cell(k)), hay = cs.checked ? text : text.toLowerCase();
            if (whole.checked ? hay === needle : hay.indexOf(needle) >= 0) { out.push({ tab: id, a: k, raw: raw, text: text }); }
          });
        });
        return out;
      }
      var at = -1;
      function show() { var h = hits(); info.textContent = h.length + " found"; return h; }
      function go1(step) {
        var h = show(); if (!h.length) { return; }
        at = (at + step + h.length) % h.length; var x = h[at];
        if (x.tab !== active) { switchTo(x.tab); }
        var p = S.parseAddr(x.a); state.sel = { r: p.r, c: p.c, r2: p.r, c2: p.c }; scroller.scrollTop = Math.max(0, topOf(p.r) - 100); state.scrollTop = scroller.scrollTop; draw();
      }
      function replaceIn(x) {
        var raw = x.raw, re = new RegExp(q.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), cs.checked ? "g" : "gi");
        return whole.checked ? rep.value : raw.replace(re, function () { return rep.value; });
      }
      var b1 = el("button", "ghost small", "Next"), b2 = el("button", "ghost small", "Previous"), b3 = el("button", "ghost small", "Replace"), b4 = el("button", "ghost small", "Replace all");
      [b1, b2, b3, b4].forEach(function (b) { b.type = "button"; });
      b1.addEventListener("click", function () { go1(1); }); b2.addEventListener("click", function () { go1(-1); });
      b3.addEventListener("click", function () {
        var h = show(), cur = h.filter(function (x) { return x.tab === active && x.a === S.addr(state.sel.r, state.sel.c); })[0];
        if (!cur) { go1(1); return; }
        if (canEdit) { send({ t: "set", tab: cur.tab, cells: [{ c: cur.a, v: replaceIn(cur) }] }); }
        setTimeout(function () { go1(0); }, 150);
      });
      b4.addEventListener("click", function () {
        if (!canEdit) { return; }
        var h = hits(), by = {};
        h.forEach(function (x) { (by[x.tab] = by[x.tab] || []).push({ c: x.a, v: replaceIn(x) }); });
        Object.keys(by).forEach(function (t) { send({ t: "set", tab: t, cells: by[t] }); });
        info.textContent = h.length + " replaced";
      });
      q.addEventListener("input", show); q.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); go1(e.shiftKey ? -1 : 1); } });
      var bar2 = el("div", "sheet-panel-row"); [b1, b2, b3, b4, info].forEach(function (n) { bar2.appendChild(n); }); panel.appendChild(bar2);
      q.focus(); findBox = q;
    }
    btn("Smart fill", "Fill the column from the examples you typed (Ctrl+E)", function () { smartFillSel(); });
    group("Filter");
    btn("Filter", "Turn the filter on or off for the selected block", toggleFilter);
    btn("Pivot table", "Summarize the data in a pivot table", openPivot);
    btn("Filter views", "Saved filters that change only your own screen", openViews, "");
    group("Hide and group");
    function rowsSel() { var q = norm(state.sel); return { at: q.r1, n: q.r2 - q.r1 + 1 }; }
    function colsSel() { var q = norm(state.sel); return { at: q.c1, n: q.c2 - q.c1 + 1 }; }
    btn("Hide rows", "Hide the selected rows", function () { var q = rowsSel(); send({ t: "hide", axis: "r", at: q.at, n: q.n }); });
    btn("Show rows", "Show the hidden rows in and around the selection", function () { var q = rowsSel(), at = Math.max(0, q.at - 1); send({ t: "hide", un: true, axis: "r", at: at, n: q.at + q.n + 1 - at }); });
    btn("Hide columns", "Hide the selected columns", function () { var q = colsSel(); send({ t: "hide", axis: "c", at: q.at, n: q.n }); });
    btn("Show columns", "Show the hidden columns in and around the selection", function () { var q = colsSel(), at = Math.max(0, q.at - 1); send({ t: "hide", un: true, axis: "c", at: at, n: q.at + q.n + 1 - at }); });
    btn("Group rows", "Group the selected rows so they can be folded", function () { var q = rowsSel(); send({ t: "group", axis: "r", at: q.at, n: q.n }); });
    btn("Ungroup rows", "Remove the group of the selected rows", function () { var q = rowsSel(); send({ t: "group", un: true, axis: "r", at: q.at, n: q.n }); });
    btn("Group columns", "Group the selected columns so they can be folded", function () { var q = colsSel(); send({ t: "group", axis: "c", at: q.at, n: q.n }); });
    btn("Ungroup columns", "Remove the group of the selected columns", function () { var q = colsSel(); send({ t: "group", un: true, axis: "c", at: q.at, n: q.n }); });
    pick("Groups", [["", "Groups"], ["fold", "Collapse all groups"], ["open", "Expand all groups"]], function (v) {
      (grid.groups || []).forEach(function (x) { if (!!x.fold === (v === "open")) { send({ t: "fold", axis: x.ax, at: x.a, n: x.b - x.a + 1, un: v === "open" }); } });
    });
    group("Rows");
    btn("Insert above", "Insert a row above", function () { structure({ t: "ins", axis: "r", at: norm(state.sel).r1, n: 1 }); });
    btn("Insert below", "Insert a row below", function () { structure({ t: "ins", axis: "r", at: norm(state.sel).r2 + 1, n: 1 }); });
    btn("Delete", "Delete the selected rows", function () { var s = norm(state.sel); structure({ t: "del", axis: "r", at: s.r1, n: s.r2 - s.r1 + 1 }); });
    group("Columns");
    btn("Insert left", "Insert a column to the left", function () { structure({ t: "ins", axis: "c", at: norm(state.sel).c1, n: 1 }); });
    btn("Insert right", "Insert a column to the right", function () { structure({ t: "ins", axis: "c", at: norm(state.sel).c2 + 1, n: 1 }); });
    btn("Delete", "Delete the selected columns", function () { var s = norm(state.sel); structure({ t: "del", axis: "c", at: s.c1, n: s.c2 - s.c1 + 1 }); });
    group("Chart the selection");
    ["bar", "line", "pie"].forEach(function (t) {
      btn(t.charAt(0).toUpperCase() + t.slice(1), "Chart the selected cells as a " + t + " chart (first row and column are labels)", function () {
        var s = norm(state.sel);
        if (s.r1 === s.r2 || s.c1 === s.c2) { state.status = "Select a block with labels in the first row and column."; draw(); return; }
        send({ t: "chart", id: "c" + Date.now().toString(36), chart: { id: "", type: t, title: "", range: S.addr(s.r1, s.c1) + ":" + S.addr(s.r2, s.c2) } });
      });
    });

    // ---- the other people ----
    var lastPing = 0;
    function ping() { var n = Date.now(); if (n - lastPing > 700 && session) { lastPing = n; session.ping(); } }
    var peersEl = el("span", "sheet-peers");
    tools.appendChild(peersEl);

    // ---- the session ----
    S.loadEngine(draw); // the Go formula engine, in the page; the sheet answers with the built in one until it arrives
    var adapter = {
      replay: true,
      parse: S.parse, apply: S.apply, transform: S.transform, empty: function () { return false; }, diff: function () { return {}; }
    };
    session = new C.Session(docId, adapter, {
      opened: function (m) { show(m); draw(); },
      remote: function (m) { show(m); draw(); },
      peers: function (peers, me) {
        state.peers = peers; state.me = me; peersEl.textContent = "";
        peers.filter(function (p) { return p.id !== me; }).forEach(function (p) { var c = el("span", "collab-chip", p.name); c.style.borderColor = p.color; peersEl.appendChild(c); });
        draw();
      },
      presence: function () { return { cell: S.addr(state.sel.r, state.sel.c) }; },
      error: function (m) { state.status = m || "That edit was not accepted."; draw(); },
      lost: function () { window.location.reload(); }
    });
    session.start().then(function () { draw(); scroller.focus(); }).catch(function (e) { state.status = "Could not open the sheet: " + e.message; draw(); });
    draw();
  }

  function scan() { var root = document.querySelector("[data-sheet]"); if (root) { init(root); } }
  document.addEventListener("hearth:load", scan);
  window.addEventListener("load", scan);
  scan();
})();
