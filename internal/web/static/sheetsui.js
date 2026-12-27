// The spreadsheet page: a grid you type in, a formula bar, formatting, charts, and the other people editing it with you.
// The rules (formulas, edits) are sheets.js; keeping every copy in step is collab.js.
(function () {
  "use strict";
  var S = window.HearthSheets, C = window.HearthCollab;
  var ROW_H = 24, HEAD_W = 46, COL_W = 96, ZOOM = 1;
  var BASE = ""; try { var me0 = document.currentScript; if (me0 && me0.src) { BASE = me0.src.slice(0, me0.src.lastIndexOf("/") + 1); } } catch (_) { /* the geo chart needs the base */ }

  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (text !== undefined) { e.textContent = text; } return e; }

  function init(root) {
    if (!root || root.hearthSheet) { return; }
    root.hearthSheet = true;
    var docId = root.dataset.sheet, canEdit = root.dataset.edit === "1", scripts = null;
    var state = { sel: { r: 0, c: 0, r2: 0, c2: 0 }, peers: [], me: "", editing: null, scrollTop: 0, scrollLeft: 0, dragging: false, ev: null, status: "", view: "", fill: null };
    var doc = S.emptyGrid(), grid = doc, active = ""; // the whole sheet, the tab on show, and its ID (empty for the first)
    var session;

    // ---- layout ----
    var bar = el("div", "sheet-bar");
    var cellBox = el("input", "sheet-addr"); cellBox.readOnly = true; cellBox.setAttribute("aria-label", "Cell");
    var fx = el("textarea", "sheet-fx"); fx.rows = 1; fx.spellcheck = false; fx.setAttribute("aria-label", "Formula"); fx.placeholder = "Type a value, or = for a formula";
    var tools = el("div", "sheet-tools");
    var statusEl = el("span", "muted small sheet-status");
    var scroller = el("div", "sheet-scroll"); scroller.tabIndex = 0;
    var spacer = el("div", "sheet-spacer");
    var table = el("table", "sheet-grid");
    var picsEl = el("div", "sheet-pics");
    scroller.appendChild(spacer); scroller.appendChild(picsEl); scroller.appendChild(table);
    var charts = el("div", "sheet-charts");
    var tabsEl = el("div", "sheet-tabs"); tabsEl.setAttribute("role", "tablist"); tabsEl.setAttribute("aria-label", "Sheets");
    bar.appendChild(cellBox); bar.appendChild(el("span", "sheet-fxl", "fx")); bar.appendChild(fx);
    root.textContent = "";
    root.appendChild(tools); root.appendChild(bar); root.appendChild(scroller); root.appendChild(tabsEl); root.appendChild(charts); root.appendChild(statusEl);
    table.setAttribute("role", "grid"); table.setAttribute("aria-label", "Spreadsheet"); table.setAttribute("aria-multiselectable", "true");
    scroller.setAttribute("aria-label", "Spreadsheet. Use the arrow keys to move between cells, type to edit, Ctrl+/ for the shortcuts.");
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
      var g = el("div", "sheet-group"), row = el("div", "sheet-group-row"); row.dataset.cap = caption;
      g.appendChild(row); g.appendChild(el("span", "sheet-cap", caption));
      tools.appendChild(g); cur = row;
    }

    // ---- reading the sheet ----
    var ev = null;
    function evaluator() { if (!ev) { ev = new S.Eval(grid, doc, active); } return ev; }
    // Someone who can only read a sheet still filters it with its slicers: their choice is theirs alone, kept in this browser, and never sent
    var baseDoc = null, viewCrit = {};
    try { viewCrit = JSON.parse(window.localStorage.getItem("hearth.sheet.slicers." + docId) || "{}") || {}; } catch (_) { viewCrit = {}; }
    function saveViewCrit() { try { window.localStorage.setItem("hearth.sheet.slicers." + docId, JSON.stringify(viewCrit)); } catch (_) { /* a browser that keeps nothing keeps the choice for this visit */ } }
    function withViewSlicers(m) {
      if (canEdit || !Object.keys(viewCrit).length) { return m; }
      function over(t) {
        if (!(t.slicers || []).some(function (x) { return viewCrit[x.id]; })) { return t; }
        var c = {}, k; for (k in t) { c[k] = t[k]; }
        c.slicers = t.slicers.map(function (x) { if (!viewCrit[x.id]) { return x; } var y = clone(x); y.crit = clone(viewCrit[x.id]); return y; });
        return c;
      }
      var top = over(m);
      if (m.tabs && m.tabs.length) { if (top === m) { top = {}; for (var k in m) { top[k] = m[k]; } } top.tabs = m.tabs.map(over); }
      return top;
    }
    function show(m) { baseDoc = m; doc = withViewSlicers(m); grid = S.tabOf(doc, active) || (active = "", doc); }
    function cellOf(a) { return grid.cells[a] || {}; }
    function rowsN() { return grid.rows; }
    function colsN() { return grid.cols; }
    // a font an Excel file names that this computer lacks falls back to the same kind of face, never the browser's default serif: Rockwell is a slab serif
    function fontStack(ff) {
      if (/rockwell/i.test(ff)) { return ff + ', Rockwell, "Rockwell Nova", "Roboto Slab", "Rockwell Extra Bold", serif'; }
      return ff;
    }
    function colW(c) { return Math.round(((grid.w && grid.w[S.colName(c)]) || COL_W) * ZOOM); }
    function norm(sel) { return { r1: Math.min(sel.r, sel.r2), r2: Math.max(sel.r, sel.r2), c1: Math.min(sel.c, sel.c2), c2: Math.max(sel.c, sel.c2) }; }

    // ---- what is on show: hidden runs, folded groups, and the filter ----
    var lay = { g: null, view: null };
    function activeFilter() {
      if (state.view) { var v = (grid.views || []).filter(function (x) { return x.id === state.view; })[0]; if (v) { return v; } }
      return grid.filter || null;
    }
    // layout says which rows and columns are shown; it is worked out again only when the sheet or the chosen view changes
    function layout() {
      if (lay.g === grid && lay.view === state.view && (!lay.off || lay.hSig === JSON.stringify(grid.h))) { return lay; }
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
      lay = { g: grid, view: state.view, fl: fl, hr: hr, hc: hc, fh: fh, hid: hid, vis: vis, pos: pos, cols: cols, filtered: 0, off: null };
      if (grid.h && Object.keys(grid.h).length) {
        var cnt = vis ? vis.length : rowsN(), off = new Float64Array(cnt + 1);
        for (var oi = 0; oi < cnt; oi++) { off[oi + 1] = off[oi] + rowPx(vis ? vis[oi] : oi); }
        lay.off = off; lay.hSig = JSON.stringify(grid.h);
      }
      for (k in fh) { if (!hr[k]) { lay.filtered++; } }
      return lay;
    }
    function rowShown(r) { return !layout().hid[r]; }
    function colShown(c) { return !layout().hc[c]; }
    // the next shown row or column from one, going dir (1 or -1); the same one when there is none
    function stepRow(r, dir) { var q = r + dir; while (q >= 0 && q < rowsN() && !rowShown(q)) { q += dir; } return q >= 0 && q < rowsN() ? q : r; }
    function stepCol(c, dir) { var q = c + dir; while (q >= 0 && q < colsN() && !colShown(q)) { q += dir; } return q >= 0 && q < colsN() ? q : c; }
    // rows an Excel file gave a height by hand (grid.h, in points) keep it; every other row is ROW_H
    function rowPx(r) { var h = grid.h && grid.h[r]; return h ? Math.max(2, Math.round(h * 4 / 3 * ZOOM)) : ROW_H; }
    // offOf is how far down the shown row number i (counting only shown rows) starts, and visAt the shown row at a distance down
    function offOf(L, i) { return L.off ? L.off[Math.max(0, Math.min(i, L.off.length - 1))] : i * ROW_H; }
    function visAt(L, y) {
      if (!L.off) { return Math.floor(y / ROW_H); }
      var lo = 0, hi = L.off.length - 1;
      while (lo < hi) { var mid = (lo + hi + 1) >> 1; if (L.off[mid] <= y) { lo = mid; } else { hi = mid - 1; } }
      return lo;
    }
    function topOf(r) { var L = layout(); return offOf(L, L.pos ? L.pos[r] : r); }

    // ---- links, smart chips, screen reader announcements, the sum of a selection ----
    var LINKRE = /^(https?:\/\/|mailto:|#|\/)/i;
    function chipIcon(kind, text) { return kind === "person" ? (String(text || "?").trim().charAt(0) || "?").toUpperCase() : kind === "date" ? "\u25A6" : "\u25A4"; }
    function richCell(td, f) {
      var kids = Array.prototype.slice.call(td.childNodes), ok = f.hr && LINKRE.test(f.hr), box = ok ? el("a", "sheet-a") : el("span", "sheet-a-plain");
      if (ok) { box.href = f.hr; if (f.hr.charAt(0) !== "#") { box.target = "_blank"; box.rel = "noopener noreferrer"; } box.tabIndex = -1; box.title = f.hr; }
      if (f.chip) { box.classList.add("sheet-chip", "chip-" + f.chip); var lead = el("span", "sheet-chip-ico", chipIcon(f.chip, td.textContent)); lead.setAttribute("aria-hidden", "true"); box.appendChild(lead); }
      kids.forEach(function (k) { box.appendChild(k); });
      td.insertBefore(box, td.firstChild);
    }
    var live = el("div", "sheet-live"); live.setAttribute("aria-live", "polite"); live.setAttribute("role", "status");
    var lastSaid = "";
    function describeCell(r, c) {
      var a = S.addr(r, c), o = cellOf(a), v = evaluator().cell(a), t = S.text(v), f = o.f || {}, bits = [a, t ? t : "empty"];
      if (o.v && o.v[0] === "=") { bits.push("formula " + o.v); }
      if (f.hr) { bits.push("link to " + f.hr); }
      if (f.chip) { bits.push(f.chip + " chip"); }
      if (f.b) { bits.push("bold"); }
      return bits.join(", ");
    }
    function announceCell() {
      if (state.editing !== null || Date.now() < holdSay) { return; }
      var s = norm(state.sel), qs = quickSum(), t = s.r1 === s.r2 && s.c1 === s.c2 ? describeCell(s.r1, s.c1) : S.addr(s.r1, s.c1) + " to " + S.addr(s.r2, s.c2) + " selected" + (qs ? ", " + qs : "");
      if (t !== lastSaid) { lastSaid = t; live.textContent = t; }
    }
    var holdSay = 0;
    function say(t) { holdSay = Date.now() + 1200; live.textContent = ""; setTimeout(function () { live.textContent = t; }, 30); }
    function readLine(axis) {
      var s = norm(state.sel), out = [], i;
      if (axis === "c") { for (i = 0; i < Math.min(rowsN(), 200); i++) { var tx = S.text(evaluator().cell(S.addr(i, s.c1))); if (tx) { out.push(tx); } } say("Column " + S.colName(s.c1) + ": " + (out.join(", ") || "empty")); }
      else { for (i = 0; i < colsN(); i++) { var ty = S.text(evaluator().cell(S.addr(s.r1, i))); if (ty) { out.push(ty); } } say("Row " + (s.r1 + 1) + ": " + (out.join(", ") || "empty")); }
    }
    // Sum, average and count of the numbers in a selection of two or more cells, drawn in the status line like Google does
    function quickSum() {
      var s = norm(state.sel); if (s.r1 === s.r2 && s.c1 === s.c2) { return ""; }
      if ((s.r2 - s.r1 + 1) * (s.c2 - s.c1 + 1) > 40000) { return ""; }
      var n = 0, sum = 0, mn = Infinity, mx = -Infinity, cnt = 0, r, c;
      for (r = s.r1; r <= s.r2; r++) { for (c = s.c1; c <= s.c2; c++) { var a = S.addr(r, c); if (!(grid.cells[a] && grid.cells[a].v)) { continue; } cnt++; var v = evaluator().cell(a); if (v.k === "n") { n++; sum += v.n; mn = Math.min(mn, v.n); mx = Math.max(mx, v.n); } } }
      if (!cnt) { return ""; }
      var f = function (x) { return String(Math.round(x * 1e6) / 1e6); };
      return n ? "Sum " + f(sum) + "   Average " + f(sum / n) + "   Min " + f(mn) + "   Max " + f(mx) + "   Count " + cnt : "Count " + cnt;
    }
    function normUrl(u) {
      u = String(u || "").trim(); if (!u) { return ""; }
      if (/^(javascript|data|vbscript|file):/i.test(u)) { return null; }
      if (/^(https?:\/\/|mailto:|#|\/)/i.test(u)) { return u; }
      if (u.indexOf("@") > 0 && u.indexOf("/") < 0 && u.indexOf(" ") < 0) { return "mailto:" + u; }
      return /^[a-z][a-z0-9+.-]*:/i.test(u) ? null : "https://" + u;
    }
    function gotoLink(h) {
      var name = decodeURIComponent(String(h).slice(1)), hit = null;
      S.allTabs(doc).forEach(function (t) { if (S.tabName(t).toLowerCase() === name.toLowerCase()) { hit = t; } });
      if (hit) { switchTo(hit.id || ""); return; }
      var q = S.rangesOf(name)[0]; if (q) { state.sel = { r: q.r1, c: q.c1, r2: q.r2, c2: q.c2 }; scroller.scrollTop = topOf(q.r1); draw(); }
    }
    function openLinkOf(f) { if (!f || !f.hr || !LINKRE.test(f.hr)) { return; } if (f.hr.charAt(0) === "#") { gotoLink(f.hr); } else { window.open(f.hr, "_blank", "noopener,noreferrer"); } }
    // the card that shows under a linked cell, like Google's: where it goes, change it, take it off
    var linkCard = el("div", "sheet-linkcard card"); linkCard.hidden = true; linkCard.setAttribute("role", "dialog"); linkCard.setAttribute("aria-label", "Link"); var cardKey = "";
    function updateLinkCard() {
      var q = norm(state.sel), f = q.r1 === q.r2 && q.c1 === q.c2 ? cellOf(S.addr(q.r1, q.c1)).f : null;
      var td = f && f.hr && LINKRE.test(f.hr) && state.editing === null && panel.hidden ? table.querySelector('td[data-r="' + q.r1 + '"][data-c="' + q.c1 + '"]') : null;
      if (!td) { linkCard.hidden = true; cardKey = ""; return; }
      var key = S.addr(q.r1, q.c1) + f.hr + canEdit;
      if (key !== cardKey) {
        cardKey = key; linkCard.textContent = "";
        var open = el("a", "sheet-a", f.hr.length > 46 ? f.hr.slice(0, 45) + "\u2026" : f.hr); open.href = f.hr; if (f.hr.charAt(0) !== "#") { open.target = "_blank"; open.rel = "noopener noreferrer"; }
        open.addEventListener("click", function (e) { if (f.hr.charAt(0) === "#") { e.preventDefault(); gotoLink(f.hr); } });
        linkCard.appendChild(open);
        if (canEdit) {
          var ed = el("button", "ghost small", "Edit"); ed.type = "button"; ed.addEventListener("click", insertLink);
          var rm = el("button", "ghost small", "Remove link"); rm.type = "button"; rm.addEventListener("click", removeLink);
          linkCard.appendChild(ed); linkCard.appendChild(rm);
        }
      }
      var b = td.getBoundingClientRect(), sb = scroller.getBoundingClientRect();
      if (b.bottom < sb.top + 4 || b.top > sb.bottom - 4) { linkCard.hidden = true; return; }
      linkCard.hidden = false; linkCard.style.position = "fixed"; linkCard.style.left = Math.max(4, Math.min(b.left, window.innerWidth - 330)) + "px"; linkCard.style.top = Math.min(b.bottom + 2, window.innerHeight - 60) + "px";
    }
    function removeLink() {
      var a = S.addr(state.sel.r, state.sel.c), f = copyF(cellOf(a).f); delete f.hr; delete f.chip; setCells([{ c: a, f: f }]); scroller.focus();
    }

    // ---- drawing ----
    var pending = false;
    function draw() { if (pending) { return; } pending = true; requestAnimationFrame(function () { pending = false; paint(); syncTools(); updateLinkCard(); fetchImports(); }); }
    // IMPORT and AI formulas ask for something from outside the sheet; the server fetches it, and the cells fill in when it arrives
    var importsOut = {};
    function fetchImports() {
      var want = S.wanted(doc).filter(function (q) { return !importsOut[q.k]; }).slice(0, 40);
      if (!want.length) { return; }
      want.forEach(function (q) { importsOut[q.k] = true; });
      fetch("/sheets/" + docId + "/imports", { method: "POST", credentials: "same-origin", headers: { "Accept": "application/json", "Content-Type": "application/json" }, body: JSON.stringify({ reqs: want }) })
        .then(function (r) { return r.ok ? r.json() : { answers: [] }; })
        .then(function (j) {
          var got = (j.answers || []);
          got.forEach(function (a) { importsOut[a.k] = false; });
          want.forEach(function (q) { if (!got.some(function (a) { return a.k === q.k; })) { importsOut[q.k] = false; got.push({ k: q.k, err: "#N/A" }); } });
          S.feed(got); ev = null; draw();
        })
        .catch(function () { want.forEach(function (q) { S.feed([{ k: q.k, err: "#N/A" }]); importsOut[q.k] = false; }); ev = null; draw(); });
    }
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
      if (f.ff) { td.style.fontFamily = fontStack(f.ff); }
      if (f.ind) { td.style.paddingLeft = (0.3 + f.ind * 1) + "rem"; }
      if (f.rot === 90 || f.rot === -90) { td.style.writingMode = f.rot > 0 ? "sideways-lr" : "vertical-rl"; }
      else if (f.rot) { td.classList.add("angled"); td.style.setProperty("--rot", (-Math.max(-90, Math.min(90, f.rot))) + "deg"); td.dataset.up = f.rot > 0 ? "1" : "0"; }
      if (f.bt) { td.style.borderTop = borderCss(f.bt); }
      if (f.br) { td.style.borderRight = borderCss(f.br); }
      if (f.bb) { td.style.borderBottom = borderCss(f.bb); }
      if (f.bl) { td.style.borderLeft = borderCss(f.bl); }
    }
    // a Windows metafile (EMF or WMF) is kept in the file untouched but a page cannot draw it: a labelled box stands in for it
    function metafilePlaceholder(u) {
      var kind = /^data:image\/x-(emf|wmf);/.exec(u || "");
      if (!kind) { return ""; }
      return "data:image/svg+xml;charset=utf-8," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="160" height="100" viewBox="0 0 160 100"><rect x=".5" y=".5" width="159" height="99" fill="#f1f3f4" stroke="#9aa0a6"/><text x="80" y="54" font-family="sans-serif" font-size="13" fill="#5f6368" text-anchor="middle">' + kind[1].toUpperCase() + ' picture</text></svg>');
    }
    // a SPARKLINE or an IMAGE drawn in its cell
    function drawCell(d, h) {
      var NS = "http://www.w3.org/2000/svg";
      if (d.t === "image") {
        var im = el("img", "sheet-img"); im.alt = d.alt || ""; im.loading = "lazy"; im.referrerPolicy = "no-referrer";
        im.src = metafilePlaceholder(d.u) || (/^data:image\//.test(d.u) ? d.u : "/sheets/" + docId + "/image?u=" + encodeURIComponent(d.u)); // fetched by the server, never straight from the other site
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
    // a row grows to hold angled text, the way Google's does: the text runs up (or down) from the cell by its length times the sine of the angle plus its height times the cosine
    function growAngled() {
      Array.prototype.forEach.call(table.querySelectorAll("td.angled"), function (td) {
        var t = td.querySelector(".angled-text"); if (!t) { return; }
        var rot = Math.abs(parseFloat(td.style.getPropertyValue("--rot"))) * Math.PI / 180, need = Math.ceil(t.offsetWidth * Math.sin(rot) + t.offsetHeight * Math.cos(rot)) + 4;
        if (need > ROW_H) { td.style.height = Math.min(need, 600) + "px"; td.parentNode.style.height = td.style.height; td.style.verticalAlign = td.dataset.up === "1" ? "bottom" : "top"; }
      });
    }
    // pictures that float over the sheet, each at the cell, offset and size the file gave it (EMU, 9525 to a pixel)
    function drawPics(L) {
      var ps = grid.pics || [];
      if (picsEl._src !== ps) {
        picsEl.textContent = "";
        picsEl._imgs = ps.map(function (p) {
          var im = el("img"); im.alt = p.alt || ""; im.draggable = false; im.referrerPolicy = "no-referrer";
          if (/^data:image\/(png|jpeg|gif|svg\+xml);base64,[A-Za-z0-9+\/=]+$/.test(p.u || "")) { im.src = p.u; } else if (/^data:image\/x-(emf|wmf);base64,[A-Za-z0-9+\/=]+$/.test(p.u || "")) { im.src = metafilePlaceholder(p.u); }
          picsEl.appendChild(im); return im;
        });
        picsEl._src = ps;
      }
      if (!ps.length) { return; }
      var maxC = 0; ps.forEach(function (p) { maxC = Math.max(maxC, p.c); });
      var xs = [HEAD_W], c;
      for (c = 0; c <= maxC; c++) { xs.push(xs[c] + (L.hc && L.hc[c] ? 0 : colW(c))); }
      ps.forEach(function (p, i) {
        var im = picsEl._imgs[i], vi = L.pos ? L.pos[p.r] : p.r;
        if (vi === undefined) { vi = p.r; }
        im.style.left = (xs[p.c] + Math.round((p.x || 0) / 9525 * ZOOM)) + "px";
        // a row on screen is measured, because a row that grew to fit its text is taller than the sums say; one off screen is counted
        var rh = table.querySelector('th.sheet-row[data-r="' + p.r + '"]'), top = rh && rh.parentNode ? table.offsetTop + rh.parentNode.offsetTop : ROW_H + offOf(L, vi);
        im.style.top = (top + Math.round((p.y || 0) / 9525 * ZOOM)) + "px";
        im.style.width = Math.round(p.cx / 9525 * ZOOM) + "px"; im.style.height = Math.round(p.cy / 9525 * ZOOM) + "px";
      });
    }
    function paint() {
      ev = null;
      applyDoc();
      drawTabs();
      var L = layout(), vis = L.vis, nVis = vis ? vis.length : rowsN();
      var h = scroller.clientHeight || 480;
      var fr = Math.min(grid.fr || 0, rowsN()), fc = Math.min(grid.fc || 0, colsN());
      var frozenRows = [];
      for (var q = 0; q < fr; q++) { if (!L.hid[q]) { frozenRows.push(q); } }
      var frN = frozenRows.length;
      var first = Math.max(frN, visAt(L, state.scrollTop) - 6 + frN), last = Math.min(nVis - 1, L.off ? visAt(L, state.scrollTop + h) + frN + 12 : first + Math.ceil(h / ROW_H) + 12);
      spacer.style.height = (offOf(L, nVis) + ROW_H) + "px";
      table.style.top = offOf(L, Math.max(0, first - frN)) + "px"; // a layout offset, not a transform: sticky headers and frozen rows are measured from the laid-out position, and a transform would shift them a second time
      var s = norm(state.sel);
      var peerCells = {};
      state.peers.forEach(function (p) { if (p.id !== state.me && p.cell) { peerCells[p.cell] = p; } });
      var fl = L.fl;
      // only the columns on show are drawn (a sheet reaches column ZZZ, 18,278 of them); the table sits at the width the skipped ones take
      var colList = [], skipW = 0, totW = HEAD_W, sl = state.scrollLeft || 0, vw = scroller.clientWidth || 1200, xx = HEAD_W, ci, cw0, cc0, edgeL = sl - 240, edgeR = sl + vw + 240;
      for (ci = 0; ci < L.cols.length; ci++) {
        cc0 = L.cols[ci]; cw0 = colW(cc0);
        if (cc0 < fc || (xx + cw0 > edgeL && xx < edgeR)) { colList.push(cc0); } else if (xx + cw0 <= edgeL) { skipW += cw0; }
        xx += cw0;
      }
      totW = xx;
      spacer.style.width = totW + "px"; table.style.left = skipW + "px";
      // columns frozen on the left stick at their running offset
      var leftAt = {}, run = HEAD_W, li;
      for (li = 0; li < colList.length; li++) { leftAt[colList[li]] = run; run += colW(colList[li]); }
      var head = el("tr", "sheet-head");
      var corner = el("th", "sheet-corner"); head.appendChild(corner);
      colList.forEach(function (c) {
        var th = el("th", "sheet-col" + (c >= s.c1 && c <= s.c2 ? " on" : "") + (c < fc ? " frozen" : ""), S.colName(c));
        th.style.minWidth = th.style.width = colW(c) + "px"; th.dataset.c = c; th.setAttribute("role", "columnheader");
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
      var protRects = (grid.prot || []).length ? (grid.prot || []).map(function (x) { return (x.range || "").trim() ? S.rangesOf(x.range) : [{ r1: 0, c1: 0, r2: 1e9, c2: 1e9 }]; }) : null;
      var noteMap = null;
      (grid.notes || []).forEach(function (n) { noteMap = noteMap || {}; noteMap[n.c] = n.t; });
      function protAt(r, c) { return protRects.some(function (list) { return list.some(function (b) { return r >= b.r1 && r <= b.r2 && c >= b.c1 && c <= b.c2; }); }); }
      rowList.forEach(function (r, ri) {
        var tr = el("tr"), rpx = rowPx(r); tr.style.height = rpx + "px";
        if (rpx !== ROW_H) { tr.classList.add("fixed-h"); if (rpx < 20) { tr.classList.add("short-h"); } tr.style.setProperty("--zrow", rpx + "px"); }
        var rh = el("th", "sheet-row" + (r >= s.r1 && r <= s.r2 ? " on" : "") + (fl && (fl.cols || []).length && r > fl.r1 && r <= fl.r2 ? " filtered" : ""), String(r + 1)); rh.dataset.r = r; rh.setAttribute("role", "rowheader"); tr.appendChild(rh);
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
            if (state.showF && cell && cell.v && cell.v[0] === "=") { shown = cell.v; }
            td.textContent = shown;
            var dr = v.k === "s" ? S.drawnOf(v.s) : null;
            if (dr) { td.textContent = ""; td.appendChild(drawCell(dr, rpx)); td.classList.add("drawn"); }
            if (v.k === "n") { td.classList.add("num"); }
            if (v.k === "e") { td.classList.add("err"); }
          }
          var look = (grid.cond && grid.cond.length && evaluator().pre) ? evaluator().pre.look(a) : null;
          var tb = tableCell(ar, ac);
          if (tb) { td.classList.add(tb.head ? "tbl-h" : "tbl-d"); if (tb.alt) { td.classList.add("tbl-alt"); } td.style.setProperty("--tbl", tb.color); }
          if (f) { style(td, f, color); }
          td.dir = f && f.dir ? f.dir : "auto"; // a cell of right to left text runs that way by itself, as in Sheets
          if (look) { style(td, look, color); }
          if (td.classList.contains("angled") && td.firstChild && td.firstChild.nodeType === 3) { var sp = el("span", "angled-text", td.textContent); td.textContent = ""; td.appendChild(sp); }
          if (f && (f.hr || f.chip) && !td.classList.contains("drawn")) { richCell(td, f); }
          td.setAttribute("role", "gridcell"); td.setAttribute("aria-rowindex", String(ar + 1)); td.setAttribute("aria-colindex", String(ac + 1));
          var rule = (grid.valid && grid.valid.length) ? S.ruleAt(grid, ar, ac) : null;
          if (rule) { decorate(td, rule, a, cell, shown); }
          var wide = 0;
          if (mg) { for (var wcI = mg.c1; wcI <= mg.c2; wcI++) { if (!L.hc[wcI]) { wide += colW(wcI); } } }
          if (frozenRow || cc < fc) { td.classList.add("frozen"); td.style.zIndex = frozenRow && cc < fc ? 3 : 2; }
          if (frozenRow && fIndex === frN - 1) { td.classList.add("edge-b"); }
          if (cc === fc - 1 && fc) { td.classList.add("edge-r"); }
          if (cc < fc) { td.style.left = leftAt[cc] + "px"; }
          if (frozenRow) { td.style.top = (ROW_H + fIndex * ROW_H) + "px"; }
          if (protRects && protAt(ar, ac)) { td.classList.add("locked"); }
          if (noteMap && noteMap[a] !== undefined) { td.classList.add("has-note"); td.title = (td.title ? td.title + "\n" : "") + noteMap[a]; }
          if (cmMarkOf(a)) { td.classList.add("has-comment"); td.title = (td.title ? td.title + "\n" : "") + cmMarkOf(a) + " open comment" + (cmMarkOf(a) > 1 ? "s" : ""); }
          var inSel = ar >= s.r1 && ar <= s.r2 && ac >= s.c1 && ac <= s.c2;
          td.setAttribute("aria-selected", inSel ? "true" : "false");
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
          // a row Excel gave a height by hand keeps exactly that height: wrapped text is cut off at the row's edge, the way Excel shows it, and never makes the row taller
          if (tr.classList.contains("fixed-h") && td.classList.contains("wrap") && !mg && td.childNodes.length === 1 && td.firstChild.nodeType === 3) {
            var clip = el("div", "sheet-clip", td.firstChild.nodeValue); clip.style.maxHeight = Math.max(rpx - 2, 1) + "px";
            td.textContent = ""; td.appendChild(clip); td.style.height = rpx + "px"; td.style.minHeight = "0";
          }
          tr.appendChild(td);
        }
        tbody.appendChild(tr);
      });
      table.textContent = "";
      table.appendChild(thead); table.appendChild(tbody);
      drawPics(L);
      growAngled();
      table.setAttribute("aria-rowcount", String(rowsN())); table.setAttribute("aria-colcount", String(colsN()));
      var curTd = table.querySelector("td.cur");
      if (curTd) { curTd.id = "sheet-cur-" + docId; scroller.setAttribute("aria-activedescendant", curTd.id); } else { scroller.removeAttribute("aria-activedescendant"); }
      announceCell();
      var cur = cellOf(S.addr(state.sel.r, state.sel.c));
      cellBox.value = S.addr(state.sel.r, state.sel.c);
      if (!state.editing) { fx.value = S.formulaLocal(cur.v || "", true); }
      var shownRows = fl ? Math.max(0, fl.r2 - fl.r1 - L.filtered) : 0;
      statusEl.textContent = state.status || quickSum() || (fl && (fl.cols || []).length ? (state.view ? "Filter view " + (fl.name || "") + ": " : "Filter: ") + shownRows + " of " + (fl.r2 - fl.r1) + " rows shown" : "");
      drawView();
      drawCharts();
    }

    // ---- charts: drawn from a range, the first row and column are labels ----
    function drawCharts() {
      charts.textContent = "";
      drawSlicers();
      drawTimelines();
      (grid.charts || []).forEach(function (ch) {
        var box = el("figure", "sheet-chart card");
        var cap = el("figcaption", "small", ch.title || ch.range);
        if (canEdit) {
          var ty = el("select", "small"); ty.setAttribute("aria-label", "Chart type");
          CHART_TYPES.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; ty.appendChild(op); });
          ty.value = ch.type; ty.addEventListener("change", function () { var nc = JSON.parse(JSON.stringify(ch)); nc.type = ty.value; send({ t: "chart", id: ch.id, chart: nc }); });
          var edc = el("button", "ghost small", "Edit chart"); edc.type = "button"; edc.addEventListener("click", function () { openChartEditor(ch); }); cap.appendChild(document.createTextNode(" ")); cap.appendChild(edc);
          var x = el("button", "ghost small", "Remove"); x.type = "button"; x.addEventListener("click", function () { send({ t: "chart", id: ch.id }); }); cap.appendChild(document.createTextNode(" ")); cap.appendChild(ty); cap.appendChild(document.createTextNode(" ")); cap.appendChild(x);
        }
        // paste it into a Documents page and it stays tied to this range: the figure carries the sheet, the tab and the range
        var cp = el("button", "ghost small", "Copy chart for Documents"); cp.type = "button";
        cp.addEventListener("click", function () {
          var rg = String(ch.range || ""), bang = rg.lastIndexOf("!"), tabName = bang > 0 ? rg.slice(0, bang).replace(/^'|'$/g, "").replace(/''/g, "'") : S.tabName(grid), cells = bang > 0 ? rg.slice(bang + 1) : rg;
          var esc = function (t) { return String(t).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;"); };
          var html = '<figure data-linked="" data-kind="sheet" data-id="' + esc(docId) + '" data-tab="' + esc(tabName) + '" data-range="' + esc(cells.toUpperCase()) + '" data-n="1" data-view="chart" data-title="' + esc(ch.title || cells) + '">' + esc(ch.title || "Linked chart") + "</figure>";
          var done = function () { state.status = "Chart copied: paste it into a Documents page and it keeps reading this range."; draw(); };
          if (navigator.clipboard && window.ClipboardItem) { navigator.clipboard.write([new window.ClipboardItem({ "text/html": new Blob([html], { type: "text/html" }), "text/plain": new Blob([ch.title || cells], { type: "text/plain" }) })]).then(done, function () { state.status = "The browser did not allow the copy."; draw(); }); }
        });
        cap.appendChild(document.createTextNode(" ")); cap.appendChild(cp);
        box.appendChild(cap);
        box.appendChild(chartSVG(ch));
        charts.appendChild(box);
      });
    }
    // The kinds of chart, as Google Sheets lists them. "bar" is the column chart the first version drew and keeps its name.
    var CHART_TYPES = [
      ["bar", "Column chart"], ["stackcol", "Stacked column chart"], ["stackcol100", "100% stacked column chart"], ["hbar", "Bar chart"], ["stackhbar", "Stacked bar chart"],
      ["line", "Line chart"], ["smooth", "Smooth line chart"], ["area", "Area chart"], ["stackarea", "Stacked area chart"], ["stepped", "Stepped area chart"], ["combo", "Combo chart"],
      ["pie", "Pie chart"], ["donut", "Donut chart"], ["scatter", "Scatter chart"], ["bubble", "Bubble chart"], ["hist", "Histogram"], ["candle", "Candlestick chart"],
      ["radar", "Radar chart"], ["waterfall", "Waterfall chart"], ["tree", "Tree map chart"], ["gauge", "Gauge chart"], ["score", "Scorecard chart"], ["org", "Org chart"], ["timeline", "Timeline chart"], ["table", "Table chart"], ["geo", "Geo chart"]
    ];
    // the map of a geo chart loads the first time one is drawn
    var geoLoading = false;
    function loadGeo() {
      if (window.HearthGeo || geoLoading || !BASE) { return; }
      geoLoading = true;
      var tag = document.createElement("script"); tag.src = BASE + "geo-world.js";
      tag.onload = function () { geoLoading = false; draw(); }; tag.onerror = function () { geoLoading = false; };
      document.head.appendChild(tag);
    }
    var GEO_VIEW = { world: "0 8 360 140", northamerica: "10 6 120 80", southamerica: "96 76 52 72", europe: "150 14 80 46", africa: "158 50 76 78", asia: "200 10 160 92", oceania: "288 88 72 52" };
    var GEO_ALIAS = { "usa": "us", "u.s.": "us", "united states of america": "us", "uk": "gb", "great britain": "gb", "united kingdom": "gb", "russia": "ru", "south korea": "kr", "korea": "kr", "north korea": "kp", "czechia": "cz", "uae": "ae", "vietnam": "vn", "ivory coast": "ci", "burma": "mm", "laos": "la", "syria": "sy", "iran": "ir", "bolivia": "bo", "venezuela": "ve", "tanzania": "tz", "moldova": "md", "macedonia": "mk", "taiwan": "tw" };
    var CHART_COLORS = ["#1c7ed6", "#d9480f", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285", "#c2255c", "#5c940d"];
    function chartSVG(ch) {
      var m = /^([A-Z]+)([0-9]+):([A-Z]+)([0-9]+)$/.exec(ch.range || "");
      var NS = "http://www.w3.org/2000/svg", svg = document.createElementNS(NS, "svg");
      var vbX = ch.yt ? -16 : 0, vbH = ch.xt ? 236 : 220;
      svg.setAttribute("viewBox", vbX + " 0 " + (420 - vbX) + " " + vbH); svg.setAttribute("class", "chart"); svg.setAttribute("role", "img"); svg.setAttribute("aria-label", ch.title || ch.range);
      if (!m) { return svg; }
      var c1 = S.colIndex(m[1]), r1 = +m[2] - 1, c2 = S.colIndex(m[3]), r2 = +m[4] - 1, e = evaluator(), T = ch.type || "bar", sliced = S.slicerHidden(grid, ch.id, { r1: r1, c1: c1, r2: r2, c2: c2 }, e); // the rows the sheet's slicers turn away
      function add(tag, attrs, txt, parent) { var n = document.createElementNS(NS, tag); for (var k in attrs) { n.setAttribute(k, attrs[k]); } if (txt !== undefined && txt !== null) { n.textContent = txt; } (parent || svg).appendChild(n); return n; }
      function cellV(r, c) { return e.cell(S.addr(r, c)); }
      function numAt(r, c) { var v = cellV(r, c); return v.k === "n" ? v.n : (v.k === "s" && v.s !== "" && !isNaN(parseFloat(v.s)) ? parseFloat(v.s) : null); }
      function txtAt(r, c) { return S.text(cellV(r, c)); }
      function fmt(x) { return S.text({ k: "n", n: Math.round(x * 100) / 100 }); }
      var colors = themeColors().map(function (c0, ci) { return (ch.colors && ch.colors[ci]) || c0; }), i, j, k;
      if (ch.colors && ch.colors.length > colors.length) { colors = colors.concat(ch.colors.slice(colors.length)); }
      // the labels down the first column and the series along the rest, the first row naming them
      var labels = [], series = [];
      for (j = c1 + 1; j <= c2; j++) { series.push({ name: txtAt(r1, j), v: [] }); }
      for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; }
        labels.push(txtAt(i, c1));
        for (j = c1 + 1; j <= c2; j++) { var nv = numAt(i, j); series[j - c1 - 1].v.push(nv === null ? 0 : nv); }
      }
      function legend(names) { names.forEach(function (nm, si) { add("rect", { x: 40 + si * 90, y: 206, width: 9, height: 9, fill: colors[si % colors.length] }); add("text", { x: 53 + si * 90, y: 214, "font-size": 10, fill: "currentColor" }, String(nm).slice(0, 12)); }); }
      function axes(lo, hi, X0, X1, Y0, Y1, horizontal) {
        add("line", { x1: X0, y1: Y1, x2: X1, y2: Y1, stroke: "currentColor", "stroke-opacity": .4 }); add("line", { x1: X0, y1: Y0, x2: X0, y2: Y1, stroke: "currentColor", "stroke-opacity": .4 });
        if (horizontal) { add("text", { x: X0, y: Y1 + 10, "font-size": 10, fill: "currentColor" }, fmt(lo)); add("text", { x: X1, y: Y1 + 10, "font-size": 10, "text-anchor": "end", fill: "currentColor" }, fmt(hi)); }
        else { add("text", { x: 4, y: Y0 + 8, "font-size": 10, fill: "currentColor" }, fmt(hi)); add("text", { x: 4, y: Y1, "font-size": 10, fill: "currentColor" }, fmt(lo)); }
      }
      var empty = !labels.length || !series.length;
      // ---- charts with no labels and series ----
      if (T === "geo") {
        loadGeo();
        if (!window.HearthGeo) { add("text", { x: 210, y: 110, "font-size": 12, "text-anchor": "middle", fill: "currentColor", "fill-opacity": .6 }, "Loading the map"); return svg; }
        var geoVal = {}, glo = Infinity, ghi = -Infinity, gi;
        for (gi = r1 + 1; gi <= r2; gi++) { if (sliced[gi]) { continue; }
          var gk = txtAt(gi, c1).trim().toLowerCase(), gv2 = numAt(gi, c1 + 1); if (!gk || gv2 === null) { continue; }
          geoVal[GEO_ALIAS[gk] || gk] = gv2; glo = Math.min(glo, gv2); ghi = Math.max(ghi, gv2);
        }
        if (glo === Infinity) { return svg; } if (ghi === glo) { ghi = glo + 1; }
        var region = ch.region || "world", gbox = GEO_VIEW[region] || GEO_VIEW.world, gp = gbox.split(" ").map(Number);
        svg.setAttribute("viewBox", gp[0] + " " + gp[1] + " " + gp[2] + " " + (gp[3] + gp[3] * 0.12));
        var gcol = colors[0], gscale = Math.max(gp[2] / 360, .25);
        window.HearthGeo.forEach(function (cn) {
          if (cn[4] === "antarctica") { return; }
          if (region !== "world" && cn[4] !== region) { return; }
          var key = [cn[0], cn[1], cn[2], cn[3]].map(function (x) { return String(x).toLowerCase(); }).filter(function (x) { return geoVal[x] !== undefined; })[0];
          var has = key !== undefined, f4 = has ? (geoVal[key] - glo) / (ghi - glo) : 0;
          var pth = add("path", { d: cn[5], fill: has ? gcol : "currentColor", "fill-opacity": has ? .15 + .85 * f4 : .08, stroke: "currentColor", "stroke-opacity": .35, "stroke-width": .25 * gscale });
          add("title", {}, cn[2] + (has ? ": " + fmt(geoVal[key]) : ""), pth);
        });
        var by = gp[1] + gp[3] + gp[3] * 0.03, bw0 = gp[2] * .3, bx = gp[0] + gp[2] * .35, grad = add("linearGradient", { id: "geo-" + ch.id }, null), bh = gp[3] * .04;
        add("stop", { offset: "0", "stop-color": gcol, "stop-opacity": .15 }, null, grad); add("stop", { offset: "1", "stop-color": gcol, "stop-opacity": 1 }, null, grad);
        add("rect", { x: bx, y: by, width: bw0, height: bh, fill: "url(#geo-" + ch.id + ")" });
        add("text", { x: bx - 2, y: by + bh, "font-size": bh * 1.6, "text-anchor": "end", fill: "currentColor" }, fmt(glo));
        add("text", { x: bx + bw0 + 2, y: by + bh, "font-size": bh * 1.6, fill: "currentColor" }, fmt(ghi));
        return svg;
      }
      if (T === "table") {
        var fo = add("foreignObject", { x: 0, y: 0, width: 420, height: 220 }), tb = document.createElement("table"); tb.className = "sheet-chart-table";
        for (i = r1; i <= r2 && i < r1 + 12; i++) { if (i > r1 && sliced[i]) { continue; } var tr = document.createElement("tr"); for (j = c1; j <= c2; j++) { var td = document.createElement(i === r1 ? "th" : "td"); td.textContent = txtAt(i, j); tr.appendChild(td); } tb.appendChild(tr); }
        fo.appendChild(tb); return svg;
      }
      if (T === "score") {
        var val = numAt(r2, c2), base = r2 > r1 ? numAt(r2 - 1, c2) : null, cap = txtAt(r1, c2) || txtAt(r1, c1);
        add("text", { x: 210, y: 118, "font-size": 56, "text-anchor": "middle", "font-weight": 700, fill: "currentColor" }, val === null ? txtAt(r2, c2) : S.text({ k: "n", n: val }));
        add("text", { x: 210, y: 150, "font-size": 14, "text-anchor": "middle", fill: "currentColor", "fill-opacity": .7 }, cap);
        if (val !== null && base !== null && base !== 0) { var d = (val - base) / Math.abs(base) * 100; add("text", { x: 210, y: 180, "font-size": 16, "text-anchor": "middle", fill: d >= 0 ? "#2f9e44" : "#c92a2a" }, (d >= 0 ? "\u25B2 " : "\u25BC ") + fmt(Math.abs(d)) + "%"); }
        return svg;
      }
      if (T === "gauge") {
        var gv = numAt(r2, c2), gl = txtAt(r2, c1), mn = 0, mx = ch.max !== undefined ? +ch.max : (gv > 100 ? Math.pow(10, Math.ceil(Math.log10(gv))) : 100);
        if (gv === null) { return svg; }
        function pt(f, rad) { var a = Math.PI * (1 - f); return [210 + rad * Math.cos(a), 170 - rad * Math.sin(a)]; }
        var f = Math.max(0, Math.min(1, (gv - mn) / (mx - mn))), p0 = pt(0, 90), p1 = pt(1, 90), pm = pt(f, 90), q0 = pt(0, 62), q1 = pt(1, 62), qm = pt(f, 62);
        var ptm = pt(.5, 90), qtm = pt(.5, 62);
        add("path", { d: "M" + p0 + " A90 90 0 0 1 " + ptm + " A90 90 0 0 1 " + p1 + " L" + q1 + " A62 62 0 0 0 " + qtm + " A62 62 0 0 0 " + q0 + " Z", fill: "currentColor", "fill-opacity": .12 });
        add("path", { d: "M" + p0 + " A90 90 0 0 1 " + pm + " L" + qm + " A62 62 0 0 0 " + q0 + " Z", fill: f > .8 ? "#c92a2a" : f > .6 ? "#e67700" : "#2f9e44" });
        add("text", { x: 210, y: 166, "font-size": 30, "text-anchor": "middle", "font-weight": 700, fill: "currentColor" }, fmt(gv));
        add("text", { x: 210, y: 190, "font-size": 12, "text-anchor": "middle", fill: "currentColor", "fill-opacity": .7 }, gl);
        add("text", { x: 114, y: 186, "font-size": 10, fill: "currentColor" }, String(mn)); add("text", { x: 306, y: 186, "font-size": 10, "text-anchor": "end", fill: "currentColor" }, String(mx));
        return svg;
      }
      if (T === "org") {
        // name, boss
        var nodes = {}, kids = {}, roots = [];
        for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; } var nm = txtAt(i, c1), bs = c2 > c1 ? txtAt(i, c1 + 1) : ""; if (!nm) { continue; } nodes[nm] = bs; }
        Object.keys(nodes).forEach(function (n) { var b = nodes[n]; if (b && nodes[b] !== undefined && b !== n) { (kids[b] = kids[b] || []).push(n); } else { roots.push(n); } });
        var lv = [], widthOf = {};
        function w(n, seen) { if (seen[n]) { return 1; } seen[n] = true; var ks = kids[n] || []; widthOf[n] = ks.length ? ks.reduce(function (a2, k2) { return a2 + w(k2, seen); }, 0) : 1; return widthOf[n]; }
        var seenAll = {}, total = roots.reduce(function (a2, rt) { return a2 + w(rt, seenAll); }, 0) || 1, unit = Math.min(110, 400 / total);
        function place(n, x0, depth) { var ww = widthOf[n] * unit, cx = x0 + ww / 2, cy = 22 + depth * 52; lv.push({ n: n, x: cx, y: cy, p: nodes[n] }); var off = x0; (kids[n] || []).forEach(function (k2) { place(k2, off, depth + 1); off += widthOf[k2] * unit; }); }
        var xo = 10; roots.forEach(function (rt) { place(rt, xo, 0); xo += widthOf[rt] * unit; });
        var pos = {}; lv.forEach(function (q) { pos[q.n] = q; });
        lv.forEach(function (q) { var pp = pos[q.p]; if (pp) { add("path", { d: "M" + q.x + " " + (q.y - 12) + " V" + (q.y - 22) + " H" + pp.x + " V" + (pp.y + 12), fill: "none", stroke: "currentColor", "stroke-opacity": .4 }); } });
        lv.forEach(function (q) { var bw = Math.min(unit - 6, 96); add("rect", { x: q.x - bw / 2, y: q.y - 12, width: bw, height: 24, rx: 4, fill: "#1c7ed622", stroke: "#1c7ed6" }); add("text", { x: q.x, y: q.y + 4, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, q.n.slice(0, Math.max(4, Math.floor(bw / 6)))); });
        return svg;
      }
      if (T === "timeline") {
        // label, start, end (dates like 2026-01-31, or numbers)
        function tv(r, c) { var v = cellV(r, c); if (v.k === "n") { return v.n; } var t = Date.parse(S.text(v)); return isNaN(t) ? null : t; }
        var items = [], lo2 = Infinity, hi2 = -Infinity;
        for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; } var a3 = tv(i, c1 + 1), b3 = tv(i, c1 + 2); if (a3 === null || b3 === null) { continue; } items.push({ n: txtAt(i, c1), a: a3, b: Math.max(a3, b3) }); lo2 = Math.min(lo2, a3); hi2 = Math.max(hi2, b3); }
        if (!items.length) { return svg; } if (hi2 === lo2) { hi2 = lo2 + 1; }
        var rowH = Math.min(26, 190 / items.length);
        items.forEach(function (it, ix) { var x = 90 + (it.a - lo2) / (hi2 - lo2) * 320, ww2 = Math.max(3, (it.b - it.a) / (hi2 - lo2) * 320); add("text", { x: 4, y: 18 + ix * rowH + rowH / 2, "font-size": 10, fill: "currentColor" }, it.n.slice(0, 13)); add("rect", { x: x - (x + ww2 > 410 ? Math.max(0, x + ww2 - 410) : 0), y: 12 + ix * rowH, width: ww2, height: rowH - 4, rx: 3, fill: colors[ix % colors.length] }); });
        return svg;
      }
      if (empty && T !== "hist" && T !== "tree" && T !== "scatter" && T !== "bubble" && T !== "candle") { return svg; }
      // ---- pie and donut ----
      if (T === "pie" || T === "donut") {
        var vals = series[0].v.map(function (x) { return Math.max(0, x); }), tot = vals.reduce(function (a2, b2) { return a2 + b2; }, 0) || 1, ang = -Math.PI / 2;
        vals.forEach(function (x, kk) {
          var a2 = ang + (x / tot) * 2 * Math.PI, large = (a2 - ang) > Math.PI ? 1 : 0, col = colors[kk % colors.length];
          if (vals.length === 1) { add("circle", { cx: 110, cy: 110, r: 90, fill: col }); }
          else { add("path", { d: "M110 110 L" + (110 + 90 * Math.cos(ang)) + " " + (110 + 90 * Math.sin(ang)) + " A90 90 0 " + large + " 1 " + (110 + 90 * Math.cos(a2)) + " " + (110 + 90 * Math.sin(a2)) + " Z", fill: col }); }
          add("text", { x: 220, y: 24 + kk * 16, "font-size": 11, fill: "currentColor" }, labels[kk] + " (" + Math.round(x / tot * 100) + "%)");
          add("rect", { x: 206, y: 14 + kk * 16, width: 9, height: 9, fill: col });
          ang = a2;
        });
        if (T === "donut") { add("circle", { cx: 110, cy: 110, r: 50, fill: "var(--panel, #fff)" }); }
        return svg;
      }
      // ---- scatter and bubble: x in the first column, y in the next, and for bubbles a size after it ----
      if (T === "scatter" || T === "bubble") {
        var pts = [], xs0 = Infinity, xs1 = -Infinity, ys0 = Infinity, ys1 = -Infinity, sz1 = 0;
        var yc = T === "bubble" ? c1 + 2 : c1 + 1, lc = T === "bubble" ? c1 : -1, xc = T === "bubble" ? c1 + 1 : c1, szc = c1 + 3;
        for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; }
          var px = numAt(i, xc), py = numAt(i, yc); if (px === null || py === null) { continue; }
          var sz = T === "bubble" ? (numAt(i, szc) || 1) : 0; pts.push({ x: px, y: py, s: sz, l: lc >= 0 ? txtAt(i, lc) : "" });
          xs0 = Math.min(xs0, px); xs1 = Math.max(xs1, px); ys0 = Math.min(ys0, py); ys1 = Math.max(ys1, py); sz1 = Math.max(sz1, sz);
        }
        if (!pts.length) { return svg; } if (xs1 === xs0) { xs1 = xs0 + 1; } if (ys1 === ys0) { ys1 = ys0 + 1; }
        var SX0 = 44, SX1 = 408, SY0 = 12, SY1 = 186, PADB = T === "bubble" ? 26 : 0;
        axes(ys0, ys1, SX0, SX1, SY0, SY1, false); add("text", { x: SX0, y: SY1 + 11, "font-size": 10, fill: "currentColor" }, fmt(xs0)); add("text", { x: SX1, y: SY1 + 11, "font-size": 10, "text-anchor": "end", fill: "currentColor" }, fmt(xs1));
        pts.forEach(function (q, ix) { var rad = T === "bubble" ? 4 + 20 * Math.sqrt(q.s / (sz1 || 1)) : 3.5; add("circle", { cx: SX0 + PADB + (q.x - xs0) / (xs1 - xs0) * (SX1 - SX0 - 2 * PADB), cy: SY1 - PADB - (q.y - ys0) / (ys1 - ys0) * (SY1 - SY0 - 2 * PADB), r: rad, fill: colors[T === "bubble" ? ix % colors.length : 0], "fill-opacity": T === "bubble" ? .6 : .85 }); });
        return svg;
      }
      // ---- histogram: the first column of numbers, in equal bins ----
      if (T === "hist") {
        var hv = []; for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; } var hn = numAt(i, c1); if (hn !== null) { hv.push(hn); } }
        if (!hv.length) { return svg; }
        var hmin = Math.min.apply(null, hv), hmax = Math.max.apply(null, hv), nb = Math.max(1, Math.ceil(Math.log2(hv.length) + 1)); if (hmax === hmin) { hmax = hmin + 1; }
        var bw2 = (hmax - hmin) / nb, bins = []; for (i = 0; i < nb; i++) { bins.push(0); }
        hv.forEach(function (x) { bins[Math.min(nb - 1, Math.floor((x - hmin) / bw2))]++; });
        var bm = Math.max.apply(null, bins), HX0 = 40, HX1 = 410, HY0 = 10, HY1 = 180, hw = (HX1 - HX0) / nb;
        axes(0, bm, HX0, HX1, HY0, HY1, false);
        bins.forEach(function (c, ix) { add("rect", { x: HX0 + ix * hw + 1, y: HY1 - c / bm * (HY1 - HY0), width: hw - 2, height: c / bm * (HY1 - HY0), fill: colors[0] }); });
        add("text", { x: HX0, y: 196, "font-size": 10, fill: "currentColor" }, fmt(hmin)); add("text", { x: HX1, y: 196, "font-size": 10, "text-anchor": "end", fill: "currentColor" }, fmt(hmax));
        return svg;
      }
      // ---- candlestick: label, low, open, close, high ----
      if (T === "candle") {
        var cs = [], clo = Infinity, chi = -Infinity;
        for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; } var lw = numAt(i, c1 + 1), op = numAt(i, c1 + 2), cl = numAt(i, c1 + 3), hg = numAt(i, c1 + 4); if ([lw, op, cl, hg].some(function (x) { return x === null; })) { continue; } cs.push({ l: txtAt(i, c1), lw: lw, op: op, cl: cl, hg: hg }); clo = Math.min(clo, lw); chi = Math.max(chi, hg); }
        if (!cs.length) { return svg; } if (chi === clo) { chi = clo + 1; }
        var CX0 = 44, CX1 = 410, CY0 = 10, CY1 = 180, cw = (CX1 - CX0) / cs.length;
        function cy(v) { return CY1 - (v - clo) / (chi - clo) * (CY1 - CY0); }
        axes(clo, chi, CX0, CX1, CY0, CY1, false);
        cs.forEach(function (q, ix) { var x = CX0 + cw * (ix + .5), up = q.cl >= q.op, col = up ? "#2f9e44" : "#c92a2a"; add("line", { x1: x, x2: x, y1: cy(q.hg), y2: cy(q.lw), stroke: col }); add("rect", { x: x - cw * .3, y: Math.min(cy(q.op), cy(q.cl)), width: cw * .6, height: Math.max(1, Math.abs(cy(q.op) - cy(q.cl))), fill: up ? col : col, "fill-opacity": up ? .35 : 1, stroke: col }); add("text", { x: x, y: 196, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, q.l.slice(0, 8)); });
        return svg;
      }
      // ---- tree map: label, size (a parent column in between groups them) ----
      if (T === "tree") {
        var tn = []; for (i = r1 + 1; i <= r2; i++) { if (sliced[i]) { continue; } var sv = numAt(i, c2); if (sv !== null && sv > 0) { tn.push({ l: txtAt(i, c1), v: sv, g: c2 - c1 >= 2 ? txtAt(i, c1 + 1) : "" }); } }
        if (!tn.length) { return svg; }
        tn.sort(function (a2, b2) { return b2.v - a2.v; });
        var groups = {}, gorder = []; tn.forEach(function (q) { if (!groups[q.g]) { groups[q.g] = []; gorder.push(q.g); } groups[q.g].push(q); });
        function slice(list, x, y, wd, ht, depth, color) {
          var sum = list.reduce(function (a2, q) { return a2 + q.v; }, 0), horiz = wd >= ht, off = 0;
          list.forEach(function (q) { var f2 = q.v / sum, rx = horiz ? x + off : x, ry = horiz ? y : y + off, rw = horiz ? wd * f2 : wd, rh = horiz ? ht : ht * f2; off += horiz ? rw : rh; add("rect", { x: rx + .5, y: ry + .5, width: Math.max(0, rw - 1), height: Math.max(0, rh - 1), fill: color(q), "fill-opacity": .8 }); if (rw > 34 && rh > 14) { add("text", { x: rx + 4, y: ry + 13, "font-size": 10, fill: "#fff" }, q.l.slice(0, Math.floor(rw / 6))); } });
        }
        var gsum = gorder.map(function (g2) { return groups[g2].reduce(function (a2, q) { return a2 + q.v; }, 0); }), gtot = gsum.reduce(function (a2, b2) { return a2 + b2; }, 0), gx = 6;
        gorder.forEach(function (g2, gi) { var gw = 408 * gsum[gi] / gtot; slice(groups[g2], gx, 6, gw, 208, 0, function () { return colors[gi % colors.length]; }); gx += gw; });
        return svg;
      }
      // ---- the charts that read labels and series ----
      if (T === "radar") {
        var rmax = 0; series.forEach(function (sr) { sr.v.forEach(function (x) { rmax = Math.max(rmax, x); }); }); if (!rmax) { rmax = 1; }
        var nn = labels.length, RC = [160, 100], RR = 78;
        for (k = 1; k <= 4; k++) { add("polygon", { points: labels.map(function (_, ix) { var a2 = -Math.PI / 2 + ix * 2 * Math.PI / nn; return (RC[0] + RR * k / 4 * Math.cos(a2)) + "," + (RC[1] + RR * k / 4 * Math.sin(a2)); }).join(" "), fill: "none", stroke: "currentColor", "stroke-opacity": .2 }); }
        labels.forEach(function (l2, ix) { var a2 = -Math.PI / 2 + ix * 2 * Math.PI / nn; add("line", { x1: RC[0], y1: RC[1], x2: RC[0] + RR * Math.cos(a2), y2: RC[1] + RR * Math.sin(a2), stroke: "currentColor", "stroke-opacity": .2 }); add("text", { x: RC[0] + (RR + 10) * Math.cos(a2), y: RC[1] + (RR + 10) * Math.sin(a2) + 3, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, l2.slice(0, 9)); });
        series.forEach(function (sr, si) { var pp = sr.v.map(function (x, ix) { var a2 = -Math.PI / 2 + ix * 2 * Math.PI / nn; return (RC[0] + RR * x / rmax * Math.cos(a2)) + "," + (RC[1] + RR * x / rmax * Math.sin(a2)); }).join(" "); add("polygon", { points: pp, fill: colors[si % colors.length], "fill-opacity": .2, stroke: colors[si % colors.length], "stroke-width": 2 }); });
        legend(series.map(function (sr) { return sr.name; })); return svg;
      }
      if (T === "waterfall") {
        var wv = series[0].v, run = 0, steps = wv.map(function (x, ix) { var from = run; run += x; return { l: labels[ix], from: from, to: run, x: x }; });
        var wlo = Math.min.apply(null, steps.map(function (q) { return Math.min(q.from, q.to); }).concat([0])), whi = Math.max.apply(null, steps.map(function (q) { return Math.max(q.from, q.to); }).concat([0])); if (whi === wlo) { whi = wlo + 1; }
        var WX0 = 40, WX1 = 410, WY0 = 10, WY1 = 180, ww3 = (WX1 - WX0) / (steps.length + 1);
        function wy(v) { return WY1 - (v - wlo) / (whi - wlo) * (WY1 - WY0); }
        axes(wlo, whi, WX0, WX1, WY0, WY1, false);
        steps.forEach(function (q, ix) { var x = WX0 + ww3 * ix + ww3 * .1; add("rect", { x: x, y: Math.min(wy(q.from), wy(q.to)), width: ww3 * .8, height: Math.max(1, Math.abs(wy(q.from) - wy(q.to))), fill: q.x >= 0 ? "#2f9e44" : "#c92a2a" }); add("text", { x: x + ww3 * .4, y: 196, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, q.l.slice(0, 8)); });
        var xt = WX0 + ww3 * steps.length + ww3 * .1; add("rect", { x: xt, y: Math.min(wy(0), wy(run)), width: ww3 * .8, height: Math.max(1, Math.abs(wy(0) - wy(run))), fill: colors[0] }); add("text", { x: xt + ww3 * .4, y: 196, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, "Total");
        return svg;
      }
      // cartesian charts: columns, bars, lines, areas, combo
      var stacked = /^stack/.test(T), pct = T === "stackcol100", horiz = T === "hbar" || T === "stackhbar", areaLike = T === "area" || T === "stackarea" || T === "stepped";
      var lo = 0, hi = 0, nCat = labels.length;
      var stackTop = []; // running totals per category for stacked charts
      for (i = 0; i < nCat; i++) { var tp = 0, tn2 = 0; series.forEach(function (sr) { if (sr.v[i] >= 0) { tp += sr.v[i]; } else { tn2 += sr.v[i]; } }); stackTop.push([tn2, tp]); }
      if (pct) { lo = 0; hi = 1; }
      else if (stacked || T === "stackarea") { stackTop.forEach(function (q) { lo = Math.min(lo, q[0]); hi = Math.max(hi, q[1]); }); }
      else { series.forEach(function (sr) { sr.v.forEach(function (x) { hi = Math.max(hi, x); lo = Math.min(lo, x); }); }); }
      if (hi === lo) { hi = lo + 1; }
      var X0 = 40, X1 = 410, Y0 = 10, Y1 = 180;
      function ly(v) { return Y1 - (v - lo) / (hi - lo) * (Y1 - Y0); }
      function lx(v) { return X0 + (v - lo) / (hi - lo) * (X1 - X0); }
      axes(pct ? 0 : lo, pct ? 1 : hi, horiz ? X0 : X0, X1, Y0, Y1, horiz);
      if (pct) { add("text", { x: 4, y: Y0 + 8, "font-size": 10, fill: "currentColor" }, "100%"); }
      var step = ((horiz ? Y1 - Y0 : X1 - X0)) / nCat;
      labels.forEach(function (l, kk) { if (horiz) { add("text", { x: X0 - 3, y: Y0 + step * (kk + .5) + 3, "font-size": 10, "text-anchor": "end", fill: "currentColor" }, l.slice(0, 6)); } else { add("text", { x: X0 + step * (kk + .5), y: 196, "font-size": 10, "text-anchor": "middle", fill: "currentColor" }, l.slice(0, 10)); } });
      var posAcc = [], negAcc = []; for (i = 0; i < nCat; i++) { posAcc.push(0); negAcc.push(0); }
      series.forEach(function (sr, si) {
        var col = colors[si % colors.length], asLine = T === "line" || T === "smooth" || (T === "combo" && si === series.length - 1 && series.length > 1);
        var vv = sr.v.map(function (x, ix) { return pct ? (stackTop[ix][1] - stackTop[ix][0] ? x / (stackTop[ix][1] - stackTop[ix][0]) : 0) : x; });
        if (asLine || areaLike) {
          var base = stacked ? vv.map(function (_, ix) { return posAcc[ix]; }) : vv.map(function () { return 0; }), top = vv.map(function (x, ix) { return (stacked ? posAcc[ix] : 0) + x; });
          var pts2 = top.map(function (v, ix) { return [X0 + step * (ix + .5), ly(v)]; }), d2 = "";
          if (T === "stepped") { pts2.forEach(function (q, ix) { d2 += (ix ? "H" + q[0] + "V" + q[1] : "M" + q[0] + " " + q[1]); }); }
          else if (T === "smooth") { pts2.forEach(function (q, ix) { if (!ix) { d2 = "M" + q[0] + " " + q[1]; } else { var pq = pts2[ix - 1], mx = (pq[0] + q[0]) / 2; d2 += "C" + mx + " " + pq[1] + " " + mx + " " + q[1] + " " + q[0] + " " + q[1]; } }); }
          else { d2 = pts2.map(function (q, ix) { return (ix ? "L" : "M") + q[0] + " " + q[1]; }).join(""); }
          if (areaLike) {
            var back = pts2.slice().reverse().map(function (q, ix) { var jx = pts2.length - 1 - ix; return "L" + q[0] + " " + ly(base[jx]); }).join("");
            add("path", { d: d2 + back + "Z", fill: col, "fill-opacity": .35 });
          }
          add("path", { d: d2, fill: "none", stroke: col, "stroke-width": 2 });
          if (stacked) { vv.forEach(function (x, ix) { posAcc[ix] += x; }); }
          return;
        }
        vv.forEach(function (x, ix) {
          var from, to;
          if (stacked) { if (x >= 0) { from = posAcc[ix]; posAcc[ix] += x; to = posAcc[ix]; } else { from = negAcc[ix]; negAcc[ix] += x; to = negAcc[ix]; } } else { from = 0; to = x; }
          if (horiz) {
            var bwh = stacked ? step * .7 : step * .8 / series.length, byy = Y0 + step * ix + (stacked ? step * .15 : step * .1 + bwh * si);
            add("rect", { x: Math.min(lx(from), lx(to)), y: byy, width: Math.abs(lx(to) - lx(from)), height: bwh, fill: col });
          } else {
            var bw3 = stacked ? step * .7 : step * .8 / series.length, bx = X0 + step * ix + (stacked ? step * .15 : step * .1 + bw3 * si);
            add("rect", { x: bx, y: Math.min(ly(from), ly(to)), width: bw3, height: Math.abs(ly(to) - ly(from)), fill: col });
          }
        });
      });
      legend(series.map(function (sr) { return sr.name; }));
      if (ch.trend && !pct && !stacked) {
        series.forEach(function (sr, si) {
          var tl = trendline(sr.v, ch.trend); if (!tl) { return; }
          var d3 = tl.map(function (v, ix) { var px = horiz ? lx(v) : X0 + step * (ix + .5), py = horiz ? Y0 + step * (ix + .5) : ly(v); return (ix ? "L" : "M") + px + " " + py; }).join("");
          add("path", { d: d3, fill: "none", stroke: colors[si % colors.length], "stroke-width": 1.5, "stroke-dasharray": "5 3", "data-trend": ch.trend });
        });
      }
      if (ch.xt) { add("text", { x: (X0 + X1) / 2, y: 232, "font-size": 11, "text-anchor": "middle", fill: "currentColor" }, ch.xt); }
      if (ch.yt) { add("text", { x: 0, y: 0, "font-size": 11, "text-anchor": "middle", fill: "currentColor", transform: "translate(-6 " + ((Y0 + Y1) / 2) + ") rotate(-90)" }, ch.yt); }
      return svg;
    }
    // trendline gives the fitted value at each category 1..n (least squares), or null when the data cannot be fitted
    function trendline(ys, kind) {
      var n = ys.length; if (n < 2) { return null; }
      var xs = ys.map(function (_, i) { return i + 1; });
      function fit(tx, ty, deg) { // polynomial least squares through the normal equations, Gaussian elimination
        var m = deg + 1, A = [], b = [], r, c, k2, p2;
        for (r = 0; r < m; r++) { A.push([]); for (c = 0; c < m; c++) { var sm = 0; for (k2 = 0; k2 < tx.length; k2++) { sm += Math.pow(tx[k2], r + c); } A[r].push(sm); } var sb = 0; for (k2 = 0; k2 < tx.length; k2++) { sb += ty[k2] * Math.pow(tx[k2], r); } b.push(sb); }
        for (c = 0; c < m; c++) {
          p2 = c; for (r = c + 1; r < m; r++) { if (Math.abs(A[r][c]) > Math.abs(A[p2][c])) { p2 = r; } }
          if (Math.abs(A[p2][c]) < 1e-12) { return null; }
          var t1 = A[c]; A[c] = A[p2]; A[p2] = t1; var t2 = b[c]; b[c] = b[p2]; b[p2] = t2;
          for (r = c + 1; r < m; r++) { var f3 = A[r][c] / A[c][c]; for (k2 = c; k2 < m; k2++) { A[r][k2] -= f3 * A[c][k2]; } b[r] -= f3 * b[c]; }
        }
        var co = new Array(m); for (r = m - 1; r >= 0; r--) { var acc = b[r]; for (k2 = r + 1; k2 < m; k2++) { acc -= A[r][k2] * co[k2]; } co[r] = acc / A[r][r]; }
        return co;
      }
      function poly(co, x) { var v = 0, k3; for (k3 = co.length - 1; k3 >= 0; k3--) { v = v * x + co[k3]; } return v; }
      var co;
      if (kind === "linear") { co = fit(xs, ys, 1); return co && xs.map(function (x) { return poly(co, x); }); }
      if (kind === "poly") { co = fit(xs, ys, Math.min(2, n - 1)); return co && xs.map(function (x) { return poly(co, x); }); }
      if (kind === "log") { co = fit(xs.map(Math.log), ys, 1); return co && xs.map(function (x) { return poly(co, Math.log(x)); }); }
      if (ys.some(function (y) { return !(y > 0); })) { return null; }
      var ly2 = ys.map(Math.log);
      if (kind === "exp") { co = fit(xs, ly2, 1); return co && xs.map(function (x) { return Math.exp(poly(co, x)); }); }
      if (kind === "power") { co = fit(xs.map(Math.log), ly2, 1); return co && xs.map(function (x) { return Math.exp(poly(co, Math.log(x))); }); }
      return null;
    }
    // the chart editor: title, type, series colors, axis titles and a trendline, saved as one chart edit
    function openChartEditor(ch) {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Edit chart"));
      var nc = JSON.parse(JSON.stringify(ch)), row = el("div", "sheet-panel-row");
      var ti = input(nc.title || "", "Chart title"), xt = input(nc.xt || "", "Horizontal axis title"), yt = input(nc.yt || "", "Vertical axis title");
      var ty = el("select", "small"); CHART_TYPES.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; ty.appendChild(op); }); ty.value = nc.type;
      var tr = el("select", "small"); [["", "None"], ["linear", "Linear"], ["exp", "Exponential"], ["poly", "Polynomial"], ["log", "Logarithmic"], ["power", "Power series"]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; tr.appendChild(op); }); tr.value = nc.trend || "";
      var rg = el("select", "small"); [["world", "World"], ["northamerica", "North America"], ["southamerica", "South America"], ["europe", "Europe"], ["africa", "Africa"], ["asia", "Asia"], ["oceania", "Oceania"]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; rg.appendChild(op); }); rg.value = nc.region || "world";
      [field("Title", ti), field("Type", ty), field("Map region (geo chart)", rg), field("Horizontal axis title", xt), field("Vertical axis title", yt), field("Trendline", tr)].forEach(function (n) { row.appendChild(n); });
      panel.appendChild(row);
      var m = /^([A-Z]+)([0-9]+):([A-Z]+)([0-9]+)$/.exec(ch.range || ""), cols = [];
      if (m) {
        var e = evaluator(), c1 = S.colIndex(m[1]), c2 = S.colIndex(m[3]), r1 = +m[2] - 1, j2;
        panel.appendChild(el("div", "small muted", "Series colors"));
        var crow = el("div", "sheet-panel-row");
        for (j2 = c1 + 1; j2 <= c2; j2++) {
          (function (idx, name) {
            var ci = el("input"); ci.type = "color"; ci.value = (nc.colors && nc.colors[idx]) || CHART_COLORS[idx % CHART_COLORS.length]; ci.setAttribute("aria-label", "Color of " + name);
            cols[idx] = ci; crow.appendChild(field(name || "Series " + (idx + 1), ci));
          })(j2 - c1 - 1, S.text(e.cell(S.addr(r1, j2))));
        }
        panel.appendChild(crow);
      }
      var ok = el("button", "ghost small primary", "Save chart"); ok.type = "button";
      ok.addEventListener("click", function () {
        nc.title = ti.value.trim(); nc.type = ty.value;
        if (xt.value.trim()) { nc.xt = xt.value.trim(); } else { delete nc.xt; }
        if (yt.value.trim()) { nc.yt = yt.value.trim(); } else { delete nc.yt; }
        if (tr.value) { nc.trend = tr.value; } else { delete nc.trend; }
        if (ty.value === "geo" && rg.value !== "world") { nc.region = rg.value; } else { delete nc.region; }
        var picked = cols.map(function (ci, idx) { return ci.value.toLowerCase() === CHART_COLORS[idx % CHART_COLORS.length] && !(ch.colors && ch.colors[idx]) ? "" : ci.value; });
        if (picked.some(function (x) { return x; })) { nc.colors = picked.map(function (x, idx) { return x || CHART_COLORS[idx % CHART_COLORS.length]; }); } else { delete nc.colors; }
        if (!nc.title) { delete nc.title; }
        send({ t: "chart", id: ch.id, chart: nc }); panel.hidden = true;
      });
      panel.appendChild(ok);
    }

    // ---- the tabs along the bottom ----
    function tabId() { return "t" + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36); }
    function switchTo(id) {
      if (id === active) { return; }
      active = id; show(doc); ev = null;
      state.sel = { r: 0, c: 0, r2: 0, c2: 0 }; state.editing = null; scroller.scrollTop = 0; scroller.scrollLeft = 0; state.scrollTop = 0; state.scrollLeft = 0;
      draw();
    }
    function ask(label, def) { var v = window.prompt(label, def || ""); return v === null ? null : v.trim(); }
    var TAB_COLORS = ["#e03131", "#f08c00", "#fcc419", "#2f9e44", "#0ca678", "#1098ad", "#1c7ed6", "#4263eb", "#7048e8", "#ae3ec9", "#d6336c", "#868e96"];
    function tabColorPanel(id) {
      if (!canEdit) { return; }
      var t = tabById(id); if (!t) { return; }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Tab color of " + S.tabName(t)));
      var sw = el("div", "sheet-swatches"); sw.setAttribute("role", "group"); sw.setAttribute("aria-label", "Tab colors");
      function pickColor(c) { send({ t: "tabcolor", tab: id, color: c }); panel.hidden = true; scroller.focus(); }
      TAB_COLORS.forEach(function (c) { var b = el("button", "sheet-swatch"); b.type = "button"; b.style.background = c; b.title = c; b.setAttribute("aria-label", "Color " + c); if (t.tc === c) { b.classList.add("on"); } b.addEventListener("click", function () { pickColor(c); }); sw.appendChild(b); });
      panel.appendChild(sw);
      var rw = el("div", "sheet-panel-row"), cu = el("input"); cu.type = "color"; cu.value = t.tc || "#1c7ed6"; cu.setAttribute("aria-label", "Custom tab color");
      var ok = el("button", "ghost small", "Use this color"), none = el("button", "ghost small", "No color"); ok.type = none.type = "button";
      ok.addEventListener("click", function () { pickColor(cu.value); }); none.addEventListener("click", function () { pickColor(""); });
      rw.appendChild(field("Custom", cu)); rw.appendChild(ok); rw.appendChild(none); panel.appendChild(rw);
    }
    function openTabMenu(e, id) {
      showCtx(e, function (p, pth) {
        row(p, "Change color", "", function () { tabColorPanel(id); }, false, pth);
        row(p, "Rename", "Alt+1", function () { var t = tabById(id), n = ask("Rename the sheet", t ? S.tabName(t) : ""); if (n) { send({ t: "rntab", tab: id, name: n }); } scroller.focus(); }, false, pth);
        row(p, "Duplicate", "", function () { var nid = tabId(); active = nid; send({ t: "duptab", tab: id, id: nid }); }, false, pth);
        if (doc.tabs && doc.tabs.length) {
          var i = (doc.tabs || []).map(function (x) { return x.id; }).indexOf(id);
          if (i > 0) { row(p, "Move left", "", function () { send({ t: "mvtab", tab: id, at: i - 1 }); }, false, pth); }
          if (i >= 0 && i < doc.tabs.length - 1) { row(p, "Move right", "", function () { send({ t: "mvtab", tab: id, at: i + 1 }); }, false, pth); }
          sep(p);
          row(p, "Delete", "", function () { var t = tabById(id); if (window.confirm("Delete the sheet " + (t ? S.tabName(t) : "") + "?")) { if (active === id) { active = ""; } send({ t: "deltab", tab: id }); } scroller.focus(); }, false, pth);
        }
      });
    }
    function drawTabs() {
      tabsEl.textContent = "";
      S.allTabs(doc).forEach(function (t) {
        var id = t.id || "", on = id === active;
        var b = el("button", "sheet-tab" + (on ? " on" : "") + (t.tc ? " colored" : ""), S.tabName(t)); b.type = "button"; b.setAttribute("role", "tab"); b.setAttribute("aria-selected", on ? "true" : "false");
        if (t.tc) { b.style.setProperty("--tabc", t.tc); }
        b.addEventListener("contextmenu", function (e) { openTabMenu(e, id); });
        b.addEventListener("click", function () { switchTo(id); });
        if (canEdit) { b.addEventListener("dblclick", function () { var n = ask("Rename the sheet", S.tabName(t)); if (n) { send({ t: "rntab", tab: id, name: n }); } }); }
        tabsEl.appendChild(b);
      });
      if (!canEdit) { return; }
      var add = HC.btn({ icon: "plus", tip: "Add a sheet", key: "Shift+F11", cls: "sheet-tab-add", run: function () { var id = tabId(); active = id; send({ t: "addtab", id: id }); } });
      tabsEl.appendChild(add);
      // Color, Rename, Duplicate, Move and Delete are in the sheet's right-click menu; this arrow opens the same menu for a touch screen
      var mb = HC.btn({ icon: "chev", size: 14, tip: "Sheet options: color, rename, duplicate, move, delete", cls: "sheet-tab-menu", run: function () { var r = mb.getBoundingClientRect(); openTabMenu({ preventDefault: function () {}, clientX: r.left, clientY: r.bottom + 4 }, active); } });
      tabsEl.appendChild(mb);
    }

    // ---- sending edits ----
    function send(op) { if (!canEdit || !session) { return; } remember(op); if (active && !op.tab && !/tab$/.test(op.t)) { op.tab = active; } session.edit(op); if (scripts && op.t === "set") { scripts.edited(op); } }
    function setCells(list) { if (list.length) { send({ t: "set", cells: list }); } }
    function structure(op) {
      if (!canEdit || !session) { return; }
      remember(op);
      if (scripts) { scripts.changed(op); }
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
      fx.value = replace ? text : S.formulaLocal(cellOf(a).v || "", true);
      fx.focus();
      if (!replace) { fx.select(); }
    }
    function commit(move) {
      if (state.editing === null) { return; }
      var a = state.editing; state.editing = null;
      var v = S.typedNumber(S.formulaLocal(fx.value, false));
      if ((cellOf(a).v || "") !== v) {
        var ck = evaluator().pre ? evaluator().pre.check(a, v) : { s: "ok" };
        if (ck.s === "no") { state.status = ck.help || "That value is not allowed in " + a + "."; scroller.focus(); draw(); return; }
        if (ck.s === "warn") { state.status = ck.help || "That value does not fit the rule for " + a + "."; }
        setCells([{ c: a, v: v }]);
        if (v !== "") { growTable(a); }
      }
      scroller.focus();
      if (move) { go(move.r, move.c); } else { draw(); }
    }
    function cancel() { state.editing = null; scroller.focus(); draw(); }
    fx.addEventListener("input", function () { if (state.editing === null && canEdit) { state.editing = S.addr(state.sel.r, state.sel.c); } });
    function cycleRef() {
      var v = fx.value, at = fx.selectionStart || 0, re = /\$?[A-Za-z]{1,3}\$?\d+/g, m, hit = null;
      while ((m = re.exec(v))) { if (at >= m.index && at <= m.index + m[0].length) { hit = m; break; } }
      if (!hit) { return; }
      var q = /^(\$?)([A-Za-z]+)(\$?)(\d+)$/.exec(hit[0]); if (!q) { return; }
      var next = q[1] && q[3] ? q[2] + "$" + q[4] : !q[1] && q[3] ? "$" + q[2] + q[4] : q[1] && !q[3] ? q[2] + q[4] : "$" + q[2] + "$" + q[4];
      fx.value = v.slice(0, hit.index) + next + v.slice(hit.index + hit[0].length); fx.setSelectionRange(hit.index + next.length, hit.index + next.length);
    }
    if (window.HearthInput) { window.HearthInput.attach(fx, function (n) { return n.value.charAt(0) === "="; }); }
    // ---- function names while typing a formula: the engine's own functions, the sheet's named functions, and the script's functions that carry @customfunction ----
    var customDocs = [], builtin = null, acBox = null, acList = [], acSel = 0, acFrom = 0;
    function builtinNames() {
      if (builtin) { return builtin; }
      if (typeof window.hearthSheetsFunctions !== "function") { return []; }
      try { builtin = JSON.parse(window.hearthSheetsFunctions()); } catch (e) { builtin = []; }
      return builtin;
    }
    function acClose() { if (acBox) { acBox.remove(); acBox = null; } acList = []; }
    // the word being typed as a function name: after =, an operator, a bracket, a comma or a space, and not inside quotes
    function acWord() {
      var v = fx.value, at = fx.selectionStart || 0, before = v.slice(0, at);
      if (v.charAt(0) !== "=" || fx.selectionEnd !== at) { return null; }
      var m = /(?:^=|[^A-Za-z0-9_.$'"!:])([A-Za-z_][A-Za-z0-9_.]*)$/.exec(before);
      if (!m || (before.match(/"/g) || []).length % 2) { return null; }
      return m[1];
    }
    function acOpen() {
      var w = acWord();
      if (!w || w.length < 1) { acClose(); return; }
      var up = w.toUpperCase(), seen = {}, items = [];
      function add(name, sig, desc, kind) { if (!seen[name] && name.indexOf(up) === 0 && name !== up) { seen[name] = true; items.push({ n: name, sig: sig, desc: desc, kind: kind }); } }
      customDocs.forEach(function (c) { add(c.name, c.sig, c.doc, "custom"); });
      (doc.funcs || []).forEach(function (f) { add(String(f.name).toUpperCase(), String(f.name).toUpperCase() + "(" + (f.args || []).join(", ") + ")", f.desc || "Named function", "named"); });
      builtinNames().forEach(function (n) { add(n, n, "", "builtin"); });
      items.sort(function (a, b) { var o = { custom: 0, named: 1, builtin: 2 }; return (o[a.kind] - o[b.kind]) || (a.n < b.n ? -1 : 1); });
      if (!items.length) { acClose(); return; }
      acList = items.slice(0, 8); acSel = 0; acFrom = w.length; acDraw();
    }
    function acDraw() {
      if (!acBox) { acBox = el("div", "hs-suggest hs-fxsug"); acBox.setAttribute("role", "listbox"); document.body.appendChild(acBox); }
      acBox.textContent = "";
      var r = fx.getBoundingClientRect(); acBox.style.left = Math.round(r.left + 8) + "px"; acBox.style.top = Math.round(r.bottom + 2) + "px";
      acList.forEach(function (it, i) {
        var row = el("div", "hs-sug" + (i === acSel ? " on" : "")); row.setAttribute("role", "option");
        row.appendChild(el("span", "hs-sug-n", it.sig)); if (it.desc) { row.appendChild(el("span", "hs-sug-d", it.desc)); }
        row.addEventListener("mousedown", function (ev) { ev.preventDefault(); acSel = i; acTake(); });
        acBox.appendChild(row);
      });
    }
    function acTake() {
      if (!acList.length) { return; }
      var it = acList[acSel], end = fx.selectionStart, start = end - acFrom;
      fx.value = fx.value.slice(0, start) + it.n + "(" + fx.value.slice(end); fx.setSelectionRange(start + it.n.length + 1, start + it.n.length + 1);
      acClose(); fx.focus();
    }
    fx.addEventListener("input", function () { if (state.editing !== null) { acOpen(); } else { acClose(); } });
    fx.addEventListener("blur", function () { setTimeout(acClose, 120); });
    fx.addEventListener("keydown", function (e) {
      if (!acList.length) { return; }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); e.stopImmediatePropagation(); acSel = (acSel + (e.key === "ArrowDown" ? 1 : acList.length - 1)) % acList.length; acDraw(); }
      else if (e.key === "Tab" || e.key === "Enter") { e.preventDefault(); e.stopImmediatePropagation(); acTake(); }
      else if (e.key === "Escape") { e.preventDefault(); e.stopImmediatePropagation(); acClose(); }
    });
    fx.addEventListener("keydown", function (e) {
      if (e.key === "F4") { e.preventDefault(); cycleRef(); return; }
      // Ctrl+Down opens the formula bar to several lines, Ctrl+Up folds it back to one (Google Sheets does the same)
      if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) { e.preventDefault(); var open = e.key === "ArrowDown"; fx.classList.toggle("sheet-fx-open", open); fx.setAttribute("aria-expanded", open ? "true" : "false"); return; }
      // Alt+Enter puts a new line in the cell
      if (e.key === "Enter" && e.altKey && !e.ctrlKey && !e.metaKey) { e.preventDefault(); var a0 = fx.selectionStart, a1 = fx.selectionEnd; fx.value = fx.value.slice(0, a0) + "\n" + fx.value.slice(a1); fx.setSelectionRange(a0 + 1, a0 + 1); fx.dispatchEvent(new Event("input")); return; }
      if (e.key === "Enter" && e.shiftKey && (e.ctrlKey || e.metaKey)) { e.preventDefault(); var t = fx.value.trim(); if (t.charAt(0) === "=" && !/^=ARRAYFORMULA\(/i.test(t)) { fx.value = "=ARRAYFORMULA(" + t.slice(1) + ")"; } commit({ r: 1, c: 0 }); return; }
      if (e.key === "Enter") { e.preventDefault(); commit({ r: 1, c: 0 }); }
      else if (e.key === "Tab") { e.preventDefault(); commit({ r: 0, c: e.shiftKey ? -1 : 1 }); }
      else if (e.key === "Escape") { e.preventDefault(); cancel(); }
    });
    fx.addEventListener("blur", function () { if (state.editing !== null) { commit(null); } });

    // bring a column into view sideways, past the frozen ones
    function showCol(c) {
      var L = layout(), fc = Math.min(grid.fc || 0, colsN()), x = HEAD_W, fw = 0, i, left = 0, w = 0;
      if (c < fc) { return; }
      for (i = 0; i < L.cols.length; i++) { var q = L.cols[i], qw = colW(q); if (q < fc) { fw += qw; } if (q === c) { left = x; w = qw; break; } x += qw; }
      if (left < scroller.scrollLeft + HEAD_W + fw) { scroller.scrollLeft = Math.max(0, left - HEAD_W - fw); } else if (left + w > scroller.scrollLeft + scroller.clientWidth) { scroller.scrollLeft = left + w - scroller.clientWidth + 4; }
      state.scrollLeft = scroller.scrollLeft;
    }
    function go(dr, dc, extend) {
      var r0 = extend ? state.sel.r2 : state.sel.r, c0 = extend ? state.sel.c2 : state.sel.c;
      var r = Math.max(0, Math.min(rowsN() - 1, r0 + dr));
      var c = Math.max(0, Math.min(colsN() - 1, c0 + dc));
      if (dr && !rowShown(r)) { r = stepRow(r, dr < 0 ? -1 : 1); if (!rowShown(r)) { r = r0; } }
      if (dc && !colShown(c)) { c = stepCol(c, dc < 0 ? -1 : 1); if (!colShown(c)) { c = c0; } }
      if (extend) { state.sel.r2 = r; state.sel.c2 = c; } else { state.sel = { r: r, c: c, r2: r, c2: c }; }
      var top = topOf(r), h = scroller.clientHeight - ROW_H * 2;
      if (top < scroller.scrollTop) { scroller.scrollTop = top; } else if (top > scroller.scrollTop + h) { scroller.scrollTop = top - h; }
      showCol(c);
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
      var x0 = e.clientX, w0 = colW(c) / ZOOM, was = grid.w && grid.w[S.colName(c)];
      function move(ev2) { var w = Math.max(30, w0 + (ev2.clientX - x0) / ZOOM); grid.w = grid.w || {}; grid.w[S.colName(c)] = w; draw(); }
      function up(ev2) {
        document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up);
        grid.w = grid.w || {}; if (was) { grid.w[S.colName(c)] = was; } else { delete grid.w[S.colName(c)]; } // the sheet as it was, so undo can put it back
        send({ t: "w", col: S.colName(c), px: Math.max(30, Math.round(w0 + (ev2.clientX - x0) / ZOOM)) });
      }
      document.addEventListener("mousemove", move); document.addEventListener("mouseup", up);
    }
    scroller.addEventListener("scroll", function () { state.scrollTop = scroller.scrollTop; state.scrollLeft = scroller.scrollLeft; draw(); });

    // ---- keyboard: the shortcuts Google Sheets has ----
    var pasteNext = "";
    function wholeRows(q) { return q.c1 === 0 && q.c2 === colsN() - 1; }
    function wholeCols(q) { return q.r1 === 0 && q.r2 === rowsN() - 1; }
    scroller.addEventListener("keydown", function (e) {
      if (state.editing !== null) { return; }
      var mod = e.ctrlKey || e.metaKey, k = e.key.length === 1 ? e.key.toLowerCase() : e.key, q = norm(state.sel), cd = e.code;
      if (mod && e.altKey && e.shiftKey && !e.metaKey) {
        if (cd === "Semicolon") { e.preventDefault(); insertStamp("both"); return; }
        if (cd === "KeyH") { e.preventDefault(); P("Filter/History"); return; }
        if (cd === "KeyC") { e.preventDefault(); readLine("c"); return; }
        if (cd === "KeyR") { e.preventDefault(); readLine("r"); return; }
        if (cd === "KeyA") { e.preventDefault(); if (cmPanel.hidden) { cmToggle(); } return; }
      }
      if (mod && e.altKey && !e.shiftKey && !e.metaKey) {
        if (cd === "KeyR") { var fcur = table.querySelector("td.cur"); if (fcur && activeFilter()) { e.preventDefault(); openFilterMenu(state.sel.c, fcur); } return; }
        if (cd === "Period" || cd === "Comma") { e.preventDefault(); var tbb = root.querySelector(".hc-menubtn, .hc-btn"); if (tbb) { tbb.focus(); } return; }
      }
      if (e.altKey && !mod && e.shiftKey && cd === "KeyS") { var stb = tabsEl.querySelector(".sheet-tab.on") || tabsEl.querySelector(".sheet-tab"); if (stb) { e.preventDefault(); var sr = stb.getBoundingClientRect(); stb.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: sr.left + 8, clientY: sr.bottom - 4 })); return; } }
      if (mod && e.altKey && !e.shiftKey && cd === "KeyZ") { e.preventDefault(); say("Screen reader announcements are always on in Hearth Sheets. The grid says each cell as you move."); return; }
      if (e.altKey && !mod) {
        if (e.shiftKey && cd === "Digit5") { e.preventDefault(); formatSel({ st: "toggle" }); return; }
        if (e.shiftKey && /^Digit[1-4]$/.test(cd)) { e.preventDefault(); borders(["top", "right", "bottom", "left"][+cd.slice(5) - 1]); return; }
        if (e.shiftKey && cd === "Digit6") { e.preventDefault(); borders("none"); return; }
        if (e.shiftKey && cd === "Digit7") { e.preventDefault(); borders("outer"); return; }
        if (e.shiftKey && cd === "KeyQ") { e.preventDefault(); say(quickSum() || "Select two or more cells to see their sum."); return; }
        if (e.shiftKey && cd === "KeyK") { e.preventDefault(); var tb = tabsEl.querySelector(".sheet-tab.on") || tabsEl.querySelector(".sheet-tab"); if (tb) { tb.focus(); } return; }
        if (!e.shiftKey && cd === "Digit1") { e.preventDefault(); var tt = tabById(active); var nm = ask("Rename the sheet", tt ? S.tabName(tt) : ""); if (nm && canEdit) { send({ t: "rntab", tab: active, name: nm }); } return; }
        if (!e.shiftKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
          e.preventDefault(); var all = S.allTabs(doc), ix = 0; all.forEach(function (t, i) { if ((t.id || "") === active) { ix = i; } });
          var nx = all[(ix + (e.key === "ArrowDown" ? 1 : all.length - 1)) % all.length]; if (nx) { switchTo(nx.id || ""); } return;
        }
        if (!e.shiftKey && e.key === "Enter") { e.preventDefault(); openLinkOf(cellOf(S.addr(state.sel.r, state.sel.c)).f); return; }
        if (e.shiftKey && /^Arrow/.test(e.key)) {
          e.preventDefault(); var ax = wholeCols(q) ? "c" : "r", at = ax === "r" ? q.r1 : q.c1, n = ax === "r" ? q.r2 - q.r1 + 1 : q.c2 - q.c1 + 1;
          if (e.key === "ArrowRight") { send({ t: "group", axis: ax, at: at, n: n }); } else if (e.key === "ArrowLeft") { send({ t: "group", un: true, axis: ax, at: at, n: n }); }
          else { (grid.groups || []).forEach(function (x) { if (x.ax === ax && x.a <= at + n - 1 && x.b >= at) { send({ t: "fold", axis: x.ax, at: x.a, n: x.b - x.a + 1, un: e.key === "ArrowDown" }); } }); }
          return;
        }
      }
      if (mod && !e.altKey) {
        if (e.key === "`" || e.key === "~") { e.preventDefault(); toggleFormulas(); return; }
        if (k === "s") { e.preventDefault(); state.status = "Saved. Hearth saves every change the moment you make it."; draw(); say("Saved"); setTimeout(function () { if (state.status.indexOf("Saved.") === 0) { state.status = ""; draw(); } }, 2500); return; }
        if (k === "o") { e.preventDefault(); window.location.href = "/sheets"; return; }
        if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); fillRangeWithActive(); return; }
        if (e.key === "Backspace") { e.preventDefault(); scroller.scrollTop = Math.max(0, topOf(state.sel.r) - ROW_H * 2); draw(); return; }
        if (e.shiftKey && cd === "Digit7") { e.preventDefault(); borders("outer"); return; }
        if (e.shiftKey && k === "f") { e.preventDefault(); compactControls(); return; }
        if (e.shiftKey && e.key === "|") { e.preventDefault(); var ctd = table.querySelector("td.cur"); if (ctd) { var cb = ctd.getBoundingClientRect(); ctd.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: cb.left + 8, clientY: cb.bottom })); } return; }
        if (k === "z") { e.preventDefault(); if (e.shiftKey) { doRedo(); } else { doUndo(); } return; }
        if (k === "y") { e.preventDefault(); doRedo(); return; }
        if (k === "a") { e.preventDefault(); selectAll(); return; }
        if (k === " " || e.key === " ") { e.preventDefault(); if (e.shiftKey) { selectAll(); } else { state.sel = { r: 0, c: q.c1, r2: rowsN() - 1, c2: q.c2 }; draw(); } return; }
        if (k === "k") { e.preventDefault(); insertLink(); return; }
        if (e.key === "\\") { e.preventDefault(); clearFormats(); return; }
        if (e.key === ";" ) { e.preventDefault(); insertStamp("date"); return; }
        if (e.key === ":" ) { e.preventDefault(); insertStamp("time"); return; }
        if (k === "p") { e.preventDefault(); printPdf(); return; }
        if (e.key === "/") { e.preventDefault(); openShortcuts(); return; }
        if (e.shiftKey && k === "v") { pasteNext = "values"; return; }
        if (e.shiftKey && (k === "l" || k === "e" || k === "r")) { e.preventDefault(); formatSel({ al: k === "l" ? "l" : k === "e" ? "c" : "r" }); return; }
        if (e.shiftKey && /^Digit[1-6]$/.test(cd)) {
          e.preventDefault(); formatSel({ fmt: ["#,##0.00", "h:mm:ss AM/PM", "m/d/yyyy", "$#,##0.00", "0.00%", "0.00E+00"][+cd.slice(5) - 1] }); return;
        }
        if (e.shiftKey && cd === "Digit9") { e.preventDefault(); P("Hide and group/Show rows"); return; }
        if (e.shiftKey && cd === "Digit0") { e.preventDefault(); P("Hide and group/Show columns"); return; }
        if (e.key === "ArrowDown") { e.preventDefault(); jumpEdge(1, 0, e.shiftKey); return; }
        if (e.key === "ArrowUp") { e.preventDefault(); jumpEdge(-1, 0, e.shiftKey); return; }
        if (e.key === "ArrowLeft") { e.preventDefault(); jumpEdge(0, -1, e.shiftKey); return; }
        if (e.key === "ArrowRight") { e.preventDefault(); jumpEdge(0, 1, e.shiftKey); return; }
        if (e.key === "Home") { e.preventDefault(); state.sel = { r: 0, c: 0, r2: 0, c2: 0 }; scroller.scrollTop = 0; draw(); return; }
        if (e.key === "End") { e.preventDefault(); var ub = usedBlock(); state.sel = { r: ub.r2, c: ub.c2, r2: ub.r2, c2: ub.c2 }; scroller.scrollTop = topOf(ub.r2); draw(); return; }
      }
      if (mod && e.altKey) {
        if (cd === "Digit9") { e.preventDefault(); P("Hide and group/Hide rows"); return; }
        if (cd === "Digit0") { e.preventDefault(); P("Hide and group/Hide columns"); return; }
        if (cd === "Equal" || cd === "Minus") {
          e.preventDefault(); var ins = cd === "Equal";
          if (wholeCols(q) && !wholeRows(q)) { P(ins ? "Columns/Insert left" : "Columns/Delete"); } else if (wholeRows(q) && !wholeCols(q)) { P(ins ? "Rows/Insert above" : "Rows/Delete"); }
          else { state.status = "Select whole rows or whole columns first (click a row number or a column letter)."; draw(); }
          return;
        }
      }
      if (e.shiftKey && !mod && e.key === " ") { e.preventDefault(); state.sel = { r: q.r1, c: 0, r2: q.r2, c2: colsN() - 1 }; draw(); return; }
      if (e.key === "F10" && e.shiftKey) { e.preventDefault(); var ctd2 = table.querySelector("td.cur"); if (ctd2) { var cb2 = ctd2.getBoundingClientRect(); ctd2.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: cb2.left + 8, clientY: cb2.bottom })); } return; }
      if (e.key === "PageDown" || e.key === "PageUp") { e.preventDefault(); go((e.key === "PageDown" ? 1 : -1) * Math.max(1, Math.floor(scroller.clientHeight / ROW_H) - 2), 0, e.shiftKey); return; }
      if (e.key === "F2" && e.shiftKey) { e.preventDefault(); openNote(); return; }
      if (e.key === "F11" && e.shiftKey) { e.preventDefault(); addSheetTab(); return; }
      if (e.key === "F4") { e.preventDefault(); doRedo(); return; }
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
        case "Delete": case "Backspace": e.preventDefault(); clearValues(); return;
        case "Home": e.preventDefault(); go(0, -state.sel.c); return;
      }
      if (mod && (e.key === "b" || e.key === "i" || e.key === "u")) { e.preventDefault(); formatSel(e.key === "b" ? { b: "toggle" } : e.key === "i" ? { i: "toggle" } : { u: "toggle" }); return; }
      if (!mod && !e.altKey && e.key.length === 1 && canEdit) {
        e.preventDefault();
        // with input tools on, a letter that starts a word is read in the chosen script from the first key
        if (window.HearthInput && window.HearthInput.active() && window.HearthInput.wordKey(window.HearthInput.state().lang, e.key, false) && !/^=/.test(e.key)) { beginEdit("", true); window.HearthInput.feed(fx, e.key); } else { beginEdit(e.key, true); }
      }
    });
    scroller.addEventListener("copy", function (e) { e.clipboardData.setData("text/plain", copyOut(false)); e.preventDefault(); });
    scroller.addEventListener("cut", function (e) { if (!canEdit) { return; } e.clipboardData.setData("text/plain", copyOut(true)); e.preventDefault(); state.status = "Cut: select where it goes and paste."; draw(); });
    scroller.addEventListener("paste", function (e) {
      if (!canEdit) { return; }
      var t = e.clipboardData.getData("text/plain");
      if (!t) { return; }
      e.preventDefault();
      var mode = pasteNext || "all"; pasteNext = "";
      if (clip && t === clip.t) { pasteMode(mode); return; }
      pastePlain(t);
    });

    // ---- toolbar ----
    openFind.readonly = openPrint.readonly = openHistory.readonly = true;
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
    pick("Text rotation", [["", "Rotation"], ["0", "None"], ["-90", "Down"], ["-45", "Tilt down"], ["45", "Tilt up"], ["90", "Up"], ["custom", "Custom angle"]], function (v) {
      if (v !== "custom") { formatSel({ rot: +v }); return; }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Text angle"));
      var deg = input("0", "-90 to 90"); deg.type = "number"; deg.min = "-90"; deg.max = "90"; deg.step = "1"; deg.setAttribute("aria-label", "Angle in degrees");
      var row = el("div", "sheet-panel-row"), ok = el("button", "ghost small primary", "Apply"); ok.type = "button";
      ok.addEventListener("click", function () { var d = Math.round(+deg.value); if (!isFinite(d) || d < -90 || d > 90) { state.status = "Use an angle from -90 to 90."; draw(); return; } formatSel({ rot: d }); panel.hidden = true; });
      row.appendChild(field("Degrees, up is positive", deg)); row.appendChild(ok); panel.appendChild(row); deg.focus();
    });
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
      var l = el("label", "small sheet-color"), i = el("input"); l.title = label; l.appendChild(el("span", "sheet-cico", label)); i.setAttribute("aria-label", label + " color"); i.type = "color"; i.value = key === "bg" ? "#fff3bf" : "#c92a2a";
      i.addEventListener("change", function () { var o = {}; o[key] = i.value; formatSel(o); });
      l.appendChild(i); cur.appendChild(l);
    }
    group("Color");
    colorPick("Fill", "bg"); colorPick("Text", "fg");
    group("Rules");
    var panel = el("div", "sheet-panel card"), panelX = el("button", "ghost small sheet-panel-x", "\u00d7"); panel.hidden = true; panelX.type = "button"; panelX.title = "Close this panel (Esc)"; panelX.setAttribute("aria-label", "Close this panel"); panelX.addEventListener("click", function () { panel.hidden = true; scroller.focus(); });
    var panelWrap = el("div", "sheet-panel-wrap"); panelWrap.appendChild(panel); panelWrap.appendChild(panelX); root.insertBefore(panelWrap, bar);
    function ruleId() { return "r" + Date.now().toString(36) + Math.floor(Math.random() * 1296).toString(36); }
    function selRange() { var s = norm(state.sel), a = S.addr(s.r1, s.c1), b = S.addr(s.r2, s.c2); return a === b ? a : a + ":" + b; }
    function field(label, node) { var l = el("label", "small sheet-field", label + " "); l.appendChild(node); return l; }
    function input(val, ph) { var i = el("input"); i.type = "text"; i.value = val || ""; if (ph) { i.placeholder = ph; } return i; }
    function choose(options, val) { var s = el("select", "small"); options.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; s.appendChild(op); }); s.value = val; return s; }
    function colorIn(val) { var i = el("input"); i.type = "color"; i.value = val; return i; }
    var COND_KINDS = [["gt", "Greater than"], ["gte", "Greater than or equal to"], ["lt", "Less than"], ["lte", "Less than or equal to"], ["eq", "Is equal to"], ["ne", "Is not equal to"], ["between", "Is between"], ["nbetween", "Is not between"],
      ["contains", "Text contains"], ["ncontains", "Text does not contain"], ["begins", "Text starts with"], ["ends", "Text ends with"], ["empty", "Is empty"], ["nempty", "Is not empty"], ["dateis", "Date is"], ["datebefore", "Date is before"], ["dateafter", "Date is after"], ["formula", "Custom formula is"], ["scale", "Color scale"]];
    var DATE_WHEN = [["today", "today"], ["tomorrow", "tomorrow"], ["yesterday", "yesterday"], ["week", "in the past week"], ["month", "in the past month"], ["year", "in the past year"], ["exact", "exact date"]];
    function openCondPanel() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Conditional formatting"));
      var rng = input(selRange()), kind = choose(COND_KINDS, "gt"), v1 = input("", "value or formula"), v2 = input("", "and"), bg = colorIn("#ffc9c9"), fg = colorIn("#c92a2a"), bold = el("input"), when = choose(DATE_WHEN, "today");
      bold.type = "checkbox"; var lo = colorIn("#ffffff"), mid = colorIn("#ffd43b"), hi = colorIn("#2f9e44"), useMid = el("input"); useMid.type = "checkbox";
      var row = el("div", "sheet-panel-row");
      [field("Apply to", rng), field("Format cells if", kind), field("", when), field("", v1), field("", v2), field("Fill", bg), field("Text", fg), field("Bold", bold), field("Low", lo), field("Middle", mid), field("", useMid), field("High", hi)].forEach(function (n) { row.appendChild(n); });
      panel.appendChild(row);
      function sync() { var sc = kind.value === "scale", dt = kind.value.indexOf("date") === 0, one = ["empty", "nempty", "scale"].indexOf(kind.value) >= 0 || dt; when.parentNode.hidden = !dt; v1.hidden = one; v2.hidden = dt ? when.value !== "exact" : kind.value !== "between" && kind.value !== "nbetween"; v2.placeholder = dt ? "date, like 2026-12-31" : "and"; [bg, fg, bold].forEach(function (n) { n.parentNode.hidden = sc; }); [lo, mid, useMid, hi].forEach(function (n) { n.parentNode.hidden = !sc; }); }
      kind.addEventListener("change", sync); when.addEventListener("change", sync); sync();
      var add = el("button", "ghost small primary", "Done"); add.type = "button";
      add.addEventListener("click", function () {
        var r = { id: ruleId(), range: rng.value.trim().toUpperCase(), kind: kind.value };
        if (!S.rangesOf(r.range).length) { state.status = "Write the range like A1:B9."; draw(); return; }
        if (r.kind === "scale") { r.scale = [{ k: "min", c: lo.value }].concat(useMid.checked ? [{ k: "percentile", v: "50", c: mid.value }] : [], [{ k: "max", c: hi.value }]); }
        else { r.v1 = kind.value.indexOf("date") === 0 ? when.value : v1.value; r.v2 = v2.value; r.look = { bg: bg.value, fg: fg.value, b: bold.checked || undefined }; if (!r.look.b) { delete r.look.b; } }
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
    // ---- tables: Convert to table (Ctrl+Alt+T) names a block, bands its rows and puts the filter buttons on its header ----
    // sendTogether sends edits that are one act to the person, so one undo takes all of them back
    function sendTogether(list) {
      var n0 = undoS.length; list.forEach(send);
      if (undoS.length >= n0 + 2) { var merged = []; undoS.splice(n0).reverse().forEach(function (x) { merged = merged.concat(x); }); undoS.push(merged); }
    }
    function tableBlocks() { return (grid.tables || []).map(function (t) { return { t: t, b: S.rangesOf(t.range)[0] }; }).filter(function (x) { return x.b; }); }
    function tableCell(r, c) {
      var list = grid.tables; if (!list || !list.length) { return null; }
      for (var i = 0; i < list.length; i++) {
        var b = S.rangesOf(list[i].range)[0];
        if (b && r >= b.r1 && r <= b.r2 && c >= b.c1 && c <= b.c2) { return { head: r === b.r1, alt: !list[i].noband && r > b.r1 && (r - b.r1) % 2 === 0, color: list[i].color || "#1c7ed6" }; }
      }
      return null;
    }
    function tableAtSel() { var q = norm(state.sel), l = tableBlocks(), i; for (i = 0; i < l.length; i++) { if (q.r1 >= l[i].b.r1 && q.r2 <= l[i].b.r2 && q.c1 >= l[i].b.c1 && q.c2 <= l[i].b.c2) { return l[i]; } } return null; }
    function nextTableName() { var n = 1, names = (grid.tables || []).map(function (t) { return t.name.toLowerCase(); }); while (names.indexOf("table" + n) >= 0) { n++; } return "Table" + n; }
    function convertToTable() {
      if (!canEdit) { return; }
      if (tableAtSel()) { state.status = "That block is already a table."; draw(); return; }
      var b = blockToFilter(), rng = S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2), hit = tableBlocks().some(function (x) { return x.b.r1 <= b.r2 && x.b.r2 >= b.r1 && x.b.c1 <= b.c2 && x.b.c2 >= b.c1; });
      if (hit) { state.status = "That block runs into another table."; draw(); return; }
      var id = "t" + Date.now().toString(36);
      var ops = [{ t: "table", id: id, table: { id: id, name: nextTableName(), range: rng } }];
      if (!grid.filter) { ops.push({ t: "filter", filter: { r1: b.r1, c1: b.c1, r2: b.r2, c2: b.c2 } }); }
      sendTogether(ops);
      state.status = "Made a table over " + rng + "."; draw();
    }
    function removeTable() { var x = tableAtSel(); if (!x) { state.status = "Select a cell in a table first."; draw(); return; } var ops = [{ t: "table", id: x.t.id }]; if (grid.filter && grid.filter.r1 === x.b.r1 && grid.filter.c1 === x.b.c1 && grid.filter.r2 === x.b.r2 && grid.filter.c2 === x.b.c2) { ops.push({ t: "filter" }); } sendTogether(ops); state.status = "Removed the table " + x.t.name + "; its cells stay."; draw(); }
    function renameTable() {
      var x = tableAtSel(); if (!x) { state.status = "Select a cell in a table first."; draw(); return; }
      var nm = window.prompt("Table name", x.t.name); if (nm === null) { return; }
      nm = nm.trim(); if (!nm) { return; }
      var nt = clone(x.t); nt.name = nm; send({ t: "table", id: x.t.id, table: nt });
    }
    function bandTable() { var x = tableAtSel(); if (!x) { state.status = "Select a cell in a table first."; draw(); return; } var nt = clone(x.t); if (nt.noband) { delete nt.noband; } else { nt.noband = true; } send({ t: "table", id: x.t.id, table: nt }); }
    // a value typed straight under a table makes the table one row longer, and its filter with it
    function growTable(a) {
      var p = S.parseAddr(a); if (!p) { return; }
      tableBlocks().forEach(function (x) {
        if (p.r !== x.b.r2 + 1 || p.c < x.b.c1 || p.c > x.b.c2) { return; }
        var nt = clone(x.t); nt.range = S.addr(x.b.r1, x.b.c1) + ":" + S.addr(p.r, x.b.c2);
        var f = grid.filter, ops = [{ t: "table", id: x.t.id, table: nt }];
        if (f && f.r1 === x.b.r1 && f.c1 === x.b.c1 && f.r2 === x.b.r2 && f.c2 === x.b.c2) { var nf = clone(f); nf.r2 = p.r; ops.push({ t: "filter", filter: nf }); }
        sendTogether(ops);
      });
    }
    document.addEventListener("keydown", function (e) { if ((e.ctrlKey || e.metaKey) && e.altKey && !e.shiftKey && (e.key === "t" || e.key === "T") && root.isConnected && state.editing === null) { e.preventDefault(); convertToTable(); } });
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
    function quoteTabName(nm) { return /^[A-Za-z_][A-Za-z0-9_.]*$/.test(nm) && !/^[A-Za-z]{1,3}[0-9]{1,6}$/.test(nm) ? nm : "'" + nm.replace(/'/g, "''") + "'"; }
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
    // ---- named ranges: a name for a block, usable in any formula on any sheet ----
    function openNames() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Named ranges"));
      var list = doc.names || [];
      list.forEach(function (x) {
        var line = el("div", "small sheet-rule", x.name + "  " + x.range + "  ");
        var go2 = el("button", "ghost small", "Go to"); go2.type = "button";
        go2.addEventListener("click", function () {
          var tabn = x.range.indexOf("!") >= 0 ? x.range.slice(0, x.range.lastIndexOf("!")).replace(/^'|'$/g, "").replace(/''/g, "'") : "", t = S.allTabs(doc).filter(function (y) { return S.tabName(y).toLowerCase() === tabn.toLowerCase(); })[0];
          if (t && (t.id || "") !== active) { switchTo(t.id || ""); }
          var b = S.rangesOf(x.range.slice(x.range.lastIndexOf("!") + 1))[0]; if (!b) { return; }
          state.sel = { r: b.r1, c: b.c1, r2: b.r2, c2: b.c2 }; scroller.scrollTop = Math.max(0, topOf(b.r1) - 60); state.scrollTop = scroller.scrollTop; draw();
        });
        line.appendChild(go2);
        if (canEdit) { var rm = el("button", "ghost small", "Remove"); rm.type = "button"; rm.addEventListener("click", function () { send({ t: "name", id: x.id }); panel.hidden = true; }); line.appendChild(rm); }
        panel.appendChild(line);
      });
      if (canEdit) {
        var nm = input("", "Name, like Sales"), rg = input((/^[A-Za-z_][A-Za-z0-9_.]*$/.test(S.tabName(grid)) ? S.tabName(grid) : "'" + S.tabName(grid).replace(/'/g, "''") + "'") + "!" + selRange(), "Sheet1!A1:B9");
        var row = el("div", "sheet-panel-row"); row.appendChild(field("Name", nm)); row.appendChild(field("Range", rg));
        var ok = el("button", "ghost small primary", "Save"); ok.type = "button";
        ok.addEventListener("click", function () {
          if (!S.validName(nm.value)) { state.status = "A name uses letters, digits, underscores and dots, starts with a letter, and is not a cell address."; draw(); return; }
          var id = ruleId();
          (doc.names || []).forEach(function (x) { if (x.name.toLowerCase() === nm.value.toLowerCase()) { id = x.id; } });
          send({ t: "name", tab: "", id: id, named: { id: id, name: nm.value, range: rg.value.trim() } }); panel.hidden = true;
        });
        row.appendChild(ok); panel.appendChild(row);
      }
    }
    // ---- protected ranges and sheets: the server refuses edits by anyone not on a rule's list; a warning rule only asks ----
    function personName(id) { var n = id; cm.people.forEach(function (p) { if (p.id === id) { n = p.name; } }); return n; }
    // a picker that finds people by name and keeps the chosen ones as chips; list is the array it edits
    function peoplePicker(list, onChange) {
      var box = el("div", "sheet-picker"), chips = el("div", "sheet-picker-chips"), q = input("", "Find a person"), res = el("div", "sheet-picker-list");
      q.setAttribute("aria-label", "Find a person to let edit");
      function draw2() {
        chips.textContent = "";
        list.forEach(function (id, i) {
          var c = el("span", "sheet-picker-chip", personName(id)), x = el("button", "ghost small", "x"); x.type = "button"; x.setAttribute("aria-label", "Remove " + personName(id));
          x.addEventListener("click", function () { list.splice(i, 1); draw2(); onChange(); });
          c.appendChild(x); chips.appendChild(c);
        });
        res.textContent = ""; var term = q.value.trim().toLowerCase(), shown = 0;
        cm.people.forEach(function (p) {
          if (list.indexOf(p.id) >= 0 || shown >= 20 || (term && p.name.toLowerCase().indexOf(term) < 0)) { return; }
          shown++; var b2 = el("button", "ghost small", p.name); b2.type = "button";
          b2.addEventListener("click", function () { list.push(p.id); q.value = ""; draw2(); onChange(); });
          res.appendChild(b2);
        });
        res.hidden = !shown;
      }
      q.addEventListener("input", draw2); draw2();
      box.appendChild(chips); box.appendChild(q); box.appendChild(res);
      return box;
    }
    function openProtect(edit) {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Protected sheets and ranges"));
      (grid.prot || []).forEach(function (x) {
        var who = (x.editors || []).map(personName).join(", ");
        var line = el("div", "small sheet-rule", (x.range || "Whole sheet") + (x.desc ? "  " + x.desc : "") + (x.warn ? "  (warning only)" : "  (only " + (who || "editors") + ")") + "  ");
        if (canEdit) {
          var ed = el("button", "ghost small", "Edit"); ed.type = "button"; ed.addEventListener("click", function () { openProtect(x); }); line.appendChild(ed);
          var rm = el("button", "ghost small", "Remove"); rm.type = "button"; rm.addEventListener("click", function () { send({ t: "protect", id: x.id }); panel.hidden = true; }); line.appendChild(rm);
        }
        panel.appendChild(line);
      });
      if (!canEdit) { return; }
      var cur2 = edit || {}, editors = (cur2.editors || []).slice();
      var rng = input(cur2.id ? (cur2.range || "") : selRange()), desc = input(cur2.desc || "", "What it is for"), warn = el("input"); warn.type = "checkbox"; warn.checked = !!cur2.warn;
      var whole = el("input"); whole.type = "checkbox"; whole.checked = !!cur2.id && !cur2.range;
      var row = el("div", "sheet-panel-row");
      [field("Range", rng), field("Whole sheet", whole), field("Description", desc), field("Show a warning instead of refusing", warn)].forEach(function (n) { row.appendChild(n); });
      row.appendChild(el("div", "small muted", "Who can edit (you always can)"));
      row.appendChild(peoplePicker(editors, function () {}));
      var ok = el("button", "ghost small primary", cur2.id ? "Save rule" : "Protect"); ok.type = "button";
      ok.addEventListener("click", function () {
        var id = cur2.id || ruleId(), r = whole.checked ? "" : rng.value.trim().toUpperCase();
        if (r && !S.rangesOf(r).length) { state.status = "Write the range like A1:B9."; draw(); return; }
        var rule = { id: id, desc: desc.value }; if (r) { rule.range = r; } if (warn.checked) { rule.warn = true; }
        if (cm.me && editors.indexOf(cm.me) < 0) { editors.unshift(cm.me); }
        if (editors.length) { rule.editors = editors; }
        send({ t: "protect", id: id, prot: rule }); panel.hidden = true;
      });
      row.appendChild(ok); panel.appendChild(row);
      panel.appendChild(el("div", "small muted", "You can always edit what you protect. Other people cannot, unless they are named here or the rule only warns."));
    }
    // ---- print setup: how the sheet prints and what its PDF looks like (internal/sheets/printsetup.go) ----
    function openPrint() {
      var cur2 = doc.print || {}, ps = JSON.parse(JSON.stringify(cur2));
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Print setup"));
      function sel(label, key, opts, def) {
        var s2 = el("select", "small"); opts.forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; s2.appendChild(op); }); s2.value = ps[key] || def; s2.disabled = !canEdit;
        s2.addEventListener("change", function () { if (s2.value === def) { delete ps[key]; } else { ps[key] = s2.value; } });
        return field(label, s2);
      }
      function chk(label, key) { var c = el("input"); c.type = "checkbox"; c.checked = !!ps[key]; c.disabled = !canEdit; c.addEventListener("change", function () { if (c.checked) { ps[key] = true; } else { delete ps[key]; } }); return field(label, c); }
      var row = el("div", "sheet-panel-row");
      row.appendChild(sel("Direction", "o", [["l", "Landscape"], ["p", "Portrait"]], "l"));
      row.appendChild(sel("Paper", "p", [["a4", "A4"], ["letter", "Letter"], ["legal", "Legal"], ["a3", "A3"]], "a4"));
      var scale = el("select", "small"); scale.disabled = !canEdit;
      [["fit", "Fit to width"], ["200", "200%"], ["150", "150%"], ["125", "125%"], ["100", "100%"], ["90", "90%"], ["75", "75%"], ["50", "50%"], ["25", "25%"]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; scale.appendChild(op); });
      scale.value = ps.fit ? "fit" : String(ps.pct || 100);
      scale.addEventListener("change", function () { delete ps.fit; delete ps.pct; if (scale.value === "fit") { ps.fit = "width"; } else if (scale.value !== "100") { ps.pct = +scale.value; } });
      row.appendChild(field("Scale", scale));
      row.appendChild(sel("Margins", "m", [["normal", "Normal"], ["narrow", "Narrow"], ["wide", "Wide"]], "normal"));
      panel.appendChild(row);
      var row2 = el("div", "sheet-panel-row");
      row2.appendChild(chk("Hide gridlines", "ng")); row2.appendChild(chk("Repeat frozen rows on every page", "rf")); row2.appendChild(chk("Page numbers", "pn"));
      var hd = input(ps.h || "", "{title} - {tab}"), ft = input(ps.f || "", "Page {page} of {pages}"); hd.disabled = ft.disabled = !canEdit;
      hd.addEventListener("input", function () { if (hd.value) { ps.h = hd.value; } else { delete ps.h; } }); ft.addEventListener("input", function () { if (ft.value) { ps.f = ft.value; } else { delete ps.f; } });
      row2.appendChild(field("Header", hd)); row2.appendChild(field("Footer", ft));
      panel.appendChild(row2);
      var row3 = el("div", "sheet-panel-row");
      if (canEdit) { var ok = el("button", "ghost small primary", "Save print setup"); ok.type = "button"; ok.addEventListener("click", function () { send({ t: "print", ps: Object.keys(ps).length ? ps : undefined }); state.status = "Print setup saved."; panel.hidden = true; draw(); }); row3.appendChild(ok); }
      var dl = el("a", "button ghost small", "Download PDF"); dl.href = "/sheets/" + docId + "/export/pdf"; dl.setAttribute("download", ""); row3.appendChild(dl);
      panel.appendChild(row3);
      panel.appendChild(el("div", "small muted", "The PDF uses the saved setup. {title}, {tab}, {page} and {pages} work in the header and footer."));
    }
    openPrint.readonly = true;
    // ---- history of a range: who changed it and what it held, from the saved versions (GET /sheets/{id}/history) ----
    function openHistory() {
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "History of a range"));
      var rng = input(selRange()), list = el("div", "sheet-hist"), row = el("div", "sheet-panel-row"), go = el("button", "ghost small primary", "Show history"); go.type = "button";
      row.appendChild(field("Range", rng)); row.appendChild(go); panel.appendChild(row); panel.appendChild(list);
      function setCells(map, label) {
        var cells = Object.keys(map).map(function (k) { return { c: k, v: map[k] }; });
        if (!cells.length) { return; }
        send({ t: "set", cells: cells }); state.status = label; panel.hidden = true; draw();
      }
      function load() {
        var r = rng.value.trim().toUpperCase();
        if (!r || !S.rangesOf(r).length) { list.textContent = "Write the range like A1:B9."; return; }
        list.textContent = "Reading the saved versions";
        fetch("/sheets/" + docId + "/history?tab=" + encodeURIComponent(active) + "&range=" + encodeURIComponent(r), { credentials: "same-origin", headers: { "Accept": "application/json" } })
          .then(function (x) { return x.json().then(function (j) { return { status: x.status, json: j }; }); })
          .then(function (x) {
            list.textContent = "";
            if (x.status !== 200) { list.textContent = x.json.error || "No history."; return; }
            var es = x.json.entries || [];
            if (!es.length) { list.appendChild(el("p", "muted small", "Nothing in " + r + " has changed in the " + x.json.kept + " saved versions.")); return; }
            es.forEach(function (e) {
              var box = el("div", "sheet-cm-thread"), head = el("div", "small");
              head.appendChild(el("b", "", e.by || "Someone")); head.appendChild(el("span", "muted", "  " + new Date(e.at).toLocaleString("en-GB", { timeZone: "America/New_York", hourCycle: "h23" }) + (e.name ? "  " + e.name : "")));
              box.appendChild(head);
              e.changes.slice(0, 8).forEach(function (c) { box.appendChild(el("div", "small sheet-hist-line", c.c + ":  " + (c.from || "(empty)") + "  to  " + (c.to || "(empty)"))); });
              if (e.changes.length > 8) { box.appendChild(el("div", "small muted", "and " + (e.changes.length - 8) + " more cells")); }
              if (canEdit) {
                var br = el("div", "sheet-panel-row"), undo = el("button", "ghost small", "Undo this change"); undo.type = "button";
                undo.addEventListener("click", function () { var m = {}; e.changes.forEach(function (c) { m[c.c] = c.from; }); setCells(m, "Put " + e.changes.length + " cell" + (e.changes.length > 1 ? "s" : "") + " back."); });
                br.appendChild(undo);
                if (e.cells) { var rs = el("button", "ghost small", "Restore this version"); rs.type = "button"; rs.addEventListener("click", function () { setCells(e.cells, "Restored " + r + " to how " + (e.by || "someone") + " left it."); }); br.appendChild(rs); }
                box.appendChild(br);
              }
              list.appendChild(box);
            });
          }).catch(function () { list.textContent = "The history could not be read."; });
      }
      go.addEventListener("click", load); load();
    }
    openHistory.readonly = true;
    // ---- notes on cells: plain text in the sheet itself, moved with the cell (internal/sheets/notes.go) ----
    function openNote() {
      var cell = S.addr(state.sel.r, state.sel.c), cur = "";
      (grid.notes || []).forEach(function (n) { if (n.c === cell) { cur = n.t; } });
      panel.textContent = ""; panel.hidden = false;
      panel.appendChild(el("strong", "", "Note on " + cell));
      var ta = el("textarea"); ta.rows = 4; ta.value = cur; ta.maxLength = 2000; ta.readOnly = !canEdit; ta.setAttribute("aria-label", "Note"); panel.appendChild(ta);
      if (!canEdit) { return; }
      var row = el("div", "sheet-panel-row"), ok = el("button", "ghost small primary", "Save note"), rm = el("button", "ghost small", "Remove note");
      ok.type = "button"; rm.type = "button";
      ok.addEventListener("click", function () { send({ t: "note", id: cell, note: ta.value }); panel.hidden = true; });
      rm.addEventListener("click", function () { send({ t: "note", id: cell, note: "" }); panel.hidden = true; });
      row.appendChild(ok); if (cur) { row.appendChild(rm); } panel.appendChild(row);
      ta.focus();
    }
    // ---- comments on cells: the shared document_comments table, anchor {"cell": "B3", "tab": id} ----
    var cmPanel = el("div", "sheet-panel card sheet-cm-panel"); cmPanel.hidden = true; cmPanel.setAttribute("aria-label", "Comments"); root.insertBefore(cmPanel, bar);
    var cm = { threads: [], people: [], pending: null, me: "" };
    function cmJSON(url, body) {
      var opt = { credentials: "same-origin", headers: { "Accept": "application/json" } };
      if (body !== undefined) { opt.method = "POST"; opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
      return fetch(url, opt).then(function (r) { return r.json().then(function (j) { return { status: r.status, json: j }; }); });
    }
    function loadComments() {
      return cmJSON("/comments/" + docId).then(function (r) {
        if (r.status !== 200) { return; }
        cm.threads = r.json.comments || []; cm.people = r.json.people || []; cm.me = r.json.me || ""; cmMarks = null; drawComments(); draw();
      }).catch(function () {});
    }
    var cmMarks = null;
    function cmRoots() { return cm.threads.filter(function (c) { return !c.parent_id && c.anchor_kind === "sheet"; }); }
    // the open threads by "tab|cell", for the mark in a cell's corner
    function cmMarkOf(a) {
      if (!cmMarks) { cmMarks = {}; cmRoots().forEach(function (c) { if (!c.resolved_at && c.anchor && c.anchor.cell) { cmMarks[(c.anchor.tab || "") + "|" + c.anchor.cell] = (cmMarks[(c.anchor.tab || "") + "|" + c.anchor.cell] || 0) + 1; } }); }
      return cmMarks[active + "|" + a] || 0;
    }
    function startComment() {
      cm.pending = { cell: S.addr(state.sel.r, state.sel.c), tab: active };
      cmPanel.hidden = false; drawComments();
      var t = cmPanel.querySelector("textarea"); if (t) { t.focus(); }
    }
    function cmAct(cid, body) { return cmJSON("/comments/" + docId + "/" + cid, body).then(function (r) { if (r.status !== 200) { state.status = r.json.error || "Not saved"; draw(); } return loadComments(); }); }
    function drawComments() {
      cmPanel.textContent = "";
      cmPanel.appendChild(el("strong", "", "Comments"));
      if (cm.pending) {
        var f = el("div", "sheet-cm-new"); f.appendChild(el("div", "muted small", "On cell " + cm.pending.cell));
        var ta = el("textarea"); ta.rows = 3; ta.placeholder = "Comment"; ta.setAttribute("aria-label", "Comment"); f.appendChild(ta);
        var row = el("div", "sheet-panel-row"), ok = el("button", "ghost small primary", "Comment"), no = el("button", "ghost small", "Cancel"); ok.type = "button"; no.type = "button";
        ok.addEventListener("click", function () {
          var p = cm.pending; if (!p || !ta.value.trim()) { return; }
          cmJSON("/comments/" + docId, { anchor_kind: "sheet", anchor: { cell: p.cell, tab: p.tab }, body: ta.value }).then(function (r) {
            if (r.status !== 200) { state.status = r.json.error || "The comment was not saved"; draw(); return; }
            cm.pending = null; loadComments();
          });
        });
        no.addEventListener("click", function () { cm.pending = null; drawComments(); });
        row.appendChild(ok); row.appendChild(no); f.appendChild(row); cmPanel.appendChild(f);
      }
      var roots = cmRoots();
      if (!roots.length && !cm.pending) { cmPanel.appendChild(el("p", "muted small", "Select a cell and press Comment.")); }
      function thread(c, done) {
        var t = el("div", "sheet-cm-thread" + (done ? " done" : "")); t.dataset.thread = c.id;
        var head = el("button", "ghost small" + (c.anchor && c.anchor.cell ? "" : " sheet-cm-gone"), c.anchor && c.anchor.cell ? "Cell " + c.anchor.cell : "Its cell was deleted (was " + ((c.anchor && c.anchor.gone) || "") + ")"); head.type = "button";
        head.addEventListener("click", function () {
          var a = c.anchor || {}, p = S.parseAddr(a.cell || ""); if (!p) { return; }
          if ((a.tab || "") !== active && S.tabOf(doc, a.tab || "")) { switchTo(a.tab || ""); }
          state.sel = { r: p.r, c: p.c, r2: p.r, c2: p.c }; scroller.scrollTop = Math.max(0, topOf(p.r) - 60); state.scrollTop = scroller.scrollTop; draw();
        });
        t.appendChild(head);
        [c].concat(cm.threads.filter(function (x) { return x.parent_id === c.id; })).forEach(function (x) {
          var m = el("div", "sheet-cm-msg"); m.appendChild(el("b", "", x.author_name || "Someone")); m.appendChild(el("span", "muted small", " " + new Date(x.created_at).toLocaleString("en-GB", { timeZone: "America/New_York", hourCycle: "h23" }))); m.appendChild(el("div", "", x.body)); t.appendChild(m);
        });
        if (c.assignee_name) { t.appendChild(el("div", "small sheet-cm-assigned", "Assigned to " + c.assignee_name)); }
        var rep = el("input"); rep.type = "text"; rep.placeholder = "Reply"; rep.setAttribute("aria-label", "Reply");
        rep.addEventListener("keydown", function (e) { if (e.key === "Enter" && rep.value.trim()) { cmJSON("/comments/" + docId, { parent_id: c.id, body: rep.value }).then(loadComments); } });
        t.appendChild(rep);
        var row = el("div", "sheet-panel-row"), rs = el("button", "ghost small", done ? "Reopen" : "Resolve"); rs.type = "button";
        rs.addEventListener("click", function () { cmAct(c.id, { "do": done ? "reopen" : "resolve" }); });
        var sel = el("select", "small"); sel.setAttribute("aria-label", "Assign to"); sel.appendChild(new Option("Assign to", ""));
        cm.people.forEach(function (p) { var o = new Option(p.name, p.id); if (p.id === c.assignee_id) { o.selected = true; } sel.appendChild(o); });
        sel.addEventListener("change", function () { cmAct(c.id, { "do": "assign", assignee_id: sel.value }); });
        var del = el("button", "ghost small", "Delete"); del.type = "button"; del.addEventListener("click", function () { cmAct(c.id, { "do": "delete" }); });
        row.appendChild(rs); row.appendChild(sel); row.appendChild(del); t.appendChild(row);
        return t;
      }
      roots.filter(function (c) { return !c.resolved_at; }).forEach(function (c) { cmPanel.appendChild(thread(c, false)); });
      var closed = roots.filter(function (c) { return c.resolved_at; });
      if (closed.length) { cmPanel.appendChild(el("strong", "", "Resolved")); closed.forEach(function (c) { cmPanel.appendChild(thread(c, true)); }); }
    }
    window.addEventListener("hearth:collab", function (ev) { var d = ev.detail || {}; if (d.name === "collab" && d.comments) { loadComments(); } });
    document.addEventListener("keydown", function (e) { if ((e.ctrlKey || e.metaKey) && e.altKey && (e.key === "m" || e.key === "M") && root.isConnected) { e.preventDefault(); startComment(); } });
    loadComments();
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
    btn("Named ranges", "Name a block of cells so formulas can use the name", openNames);
    btn("Protect", "Protect a range or the whole sheet from other people's edits", function () { openProtect(); });
    var cmStart = function () { startComment(); }, cmToggle = function () { cmPanel.hidden = !cmPanel.hidden; if (!cmPanel.hidden) { loadComments(); } };
    cmStart.readonly = cmToggle.readonly = true;
    btn("Print setup", "Paper, direction, scale, margins, gridlines, header and footer for the PDF", openPrint);
    btn("History", "Who changed the selected cells, and what they held (range history)", openHistory);
    openNote.readonly = true;
    btn("Note", "Add or edit a note on the selected cell", openNote);
    btn("Comment", "Comment on the selected cell (Ctrl+Alt+M)", cmStart);
    btn("Comments", "Show or hide the comments", cmToggle);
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
    pick("More charts", [["", "More charts"]].concat(CHART_TYPES.filter(function (t) { return ["bar", "line", "pie"].indexOf(t[0]) < 0; })), function (t) {
      var q = norm(state.sel);
      if (q.r1 === q.r2 && q.c1 === q.c2) { state.status = "Select the cells to chart first."; draw(); return; }
      send({ t: "chart", id: "c" + Date.now().toString(36), chart: { id: "", type: t, title: "", range: S.addr(q.r1, q.c1) + ":" + S.addr(q.r2, q.c2) } });
    });
    ["bar", "line", "pie"].forEach(function (t) {
      btn(t.charAt(0).toUpperCase() + t.slice(1), "Chart the selected cells as a " + t + " chart (first row and column are labels)", function () {
        var s = norm(state.sel);
        if (s.r1 === s.r2 || s.c1 === s.c2) { state.status = "Select a block with labels in the first row and column."; draw(); return; }
        send({ t: "chart", id: "c" + Date.now().toString(36), chart: { id: "", type: t, title: "", range: S.addr(s.r1, s.c1) + ":" + S.addr(s.r2, s.c2) } });
      });
    });

    var peersEl = el("span", "sheet-peers");
    // ---- undo and redo: what you did to cell values, formats, rows and columns, kept for this visit ----
    var undoS = [], redoS = [], inUndo = false;
    function copyF(f) { var o = {}, q; for (q in (f || {})) { o[q] = f[q]; } return o; }
    // invert says how to put things back, worked out from the sheet as it is now (before the change goes in)
    function tabById(id) { var f = null; S.allTabs(doc).forEach(function (t) { if ((t.id || "") === (id || "")) { f = t; } }); return f; }
    function listFind(list, id, key) { var f = null; (list || []).forEach(function (x) { if (x[key || "id"] === id) { f = x; } }); return f; }
    function dupe(x) { return x === undefined || x === null ? x : JSON.parse(JSON.stringify(x)); }
    var TABOPS = { addtab: 1, duptab: 1, deltab: 1, rntab: 1, mvtab: 1, tabcolor: 1 };
    // the lists an edit keeps by id: the op, the tab list it lives in, and the field that carries the item
    var BYID = { tview: ["timelines", "tview"], notify: ["notify", "notify"], slicer: ["slicers", "slicer"], cf: ["cond", "cond"], dv: ["valid", "rule"], chart: ["charts", "chart"], pivot: ["pivots", "pivot"], protect: ["prot", "prot"], table: ["tables", "table"], fview: ["views", "filter"] };
    // invert says how to put things back, worked out from the sheet as it is now (before the change goes in)
    function invert(ops) {
      var out = [];
      ops.forEach(function (op) {
        if (op.tab && op.tab !== active && !TABOPS[op.t]) { return; }
        var t = TABOPS[op.t] ? tabById(op.tab) : grid, o, k, key;
        if (op.t === "set" && op.cells) { out.unshift({ t: "set", cells: op.cells.map(function (c) { var o = cellOf(c.c); return { c: c.c, v: o.v || "", f: copyF(o.f) }; }) }); }
        else if (op.t === "ins") { out.unshift({ t: "del", axis: op.axis, at: op.at, n: op.n }); }
        else if (op.t === "del") {
          var keep = [], k, p;
          for (k in grid.cells) { p = S.parseAddr(k); if (p && (op.axis === "r" ? p.r : p.c) >= op.at && (op.axis === "r" ? p.r : p.c) < op.at + op.n) { keep.push({ c: k, v: grid.cells[k].v || "", f: copyF(grid.cells[k].f) }); } }
          out.unshift([{ t: "ins", axis: op.axis, at: op.at, n: op.n }].concat(keep.length ? [{ t: "set", cells: keep }] : []));
        }
        else if (op.t === "freeze") { out.unshift({ t: "freeze", rows: grid.fr || 0, cols: grid.fc || 0 }); }
        else if ((op.t === "merge" || op.t === "hide" || op.t === "group" || op.t === "fold") && !op.un) { var u = {}; for (var q in op) { u[q] = op[q]; } u.un = true; out.unshift(u); }
        else if ((op.t === "hide" || op.t === "group" || op.t === "fold") && op.un) { var u2 = {}; for (var q2 in op) { u2[q2] = op[q2]; } delete u2.un; out.unshift(u2); }
        else if (op.t === "w") { out.unshift({ t: "w", col: op.col, px: (grid.w && grid.w[op.col]) || 0 }); }
        else if (op.t === "tabcolor" && t) { out.unshift({ t: "tabcolor", tab: op.tab || "", color: t.tc || "" }); }
        else if (op.t === "rntab" && t) { out.unshift({ t: "rntab", tab: op.tab || "", name: S.tabName(t) }); }
        else if (op.t === "mvtab") { var ix = (doc.tabs || []).map(function (x) { return x.id; }).indexOf(op.tab); if (ix >= 0) { out.unshift({ t: "mvtab", tab: op.tab, at: ix }); } }
        else if (op.t === "addtab" || op.t === "duptab") { out.unshift({ t: "deltab", tab: op.id }); }
        else if (op.t === "deltab" && t) {
          var snap = [], ck;
          for (ck in t.cells) { snap.push({ c: ck, v: t.cells[ck].v || "", f: copyF(t.cells[ck].f) }); }
          var back = [{ t: "addtab", id: op.tab, name: S.tabName(t) }];
          if (snap.length) { back.push({ t: "set", tab: op.tab, cells: snap }); }
          if (t.tc) { back.push({ t: "tabcolor", tab: op.tab, color: t.tc }); }
          Object.keys(t.w || {}).forEach(function (cn) { back.push({ t: "w", tab: op.tab, col: cn, px: t.w[cn] }); });
          out.unshift(back);
        }
        else if (op.t === "sort" && op.merge) {
          var m = op.merge, snap2 = [], rr, cc;
          for (rr = m.r1; rr <= m.r2; rr++) { for (cc = m.c1; cc <= m.c2; cc++) { var o2 = cellOf(S.addr(rr, cc)); snap2.push({ c: S.addr(rr, cc), v: o2.v || "", f: copyF(o2.f) }); } }
          out.unshift({ t: "set", cells: snap2 });
        }
        else if (BYID[op.t]) {
          var spec = BYID[op.t], id = op.id || (op[spec[1]] && op[spec[1]].id), was = listFind(grid[spec[0]], id), inv = { t: op.t, id: id };
          if (was) { inv[spec[1]] = dupe(was); }
          out.unshift(inv);
        }
        else if (op.t === "name") { var id3 = op.id || (op.named && op.named.id), w3 = listFind(doc.names, id3), inv3 = { t: "name", id: id3, tab: "" }; if (w3) { inv3.named = dupe(w3); } out.unshift(inv3); }
        else if (op.t === "settings") { var inv6 = { t: "settings", tab: "" }; if (doc.settings) { inv6.settings = dupe(doc.settings); } out.unshift(inv6); }
        else if (op.t === "func") { var id7 = op.id || (op.func && op.func.id), w7 = listFind(doc.funcs, id7), inv7 = { t: "func", id: id7, tab: "" }; if (w7) { inv7.func = dupe(w7); } out.unshift(inv7); }
        else if (op.t === "dir") { out.unshift({ t: "dir", dir: grid.dir || "" }); }
        else if (op.t === "note") { var ad = String(op.id || "").toUpperCase(), n0 = listFind(grid.notes, ad, "c"); out.unshift({ t: "note", id: ad, note: n0 ? n0.t : "" }); }
        else if (op.t === "filter") { var inv4 = { t: "filter" }; if (grid.filter) { inv4.filter = dupe(grid.filter); } out.unshift(inv4); }
        else if (op.t === "print") { var inv5 = { t: "print" }; if (doc.print) { inv5.ps = dupe(doc.print); } out.unshift(inv5); }
      });
      var flat = []; out.forEach(function (x) { flat = flat.concat(x); });
      return flat;
    }
    function remember(op) {
      if (inUndo) { return; }
      var inv = invert([op]);
      if (inv.length) { undoS.push(inv); if (undoS.length > 100) { undoS.shift(); } redoS.length = 0; }
    }
    function runOps(ops, done) {
      var i = 0;
      (function next() {
        if (i >= ops.length) { inUndo = false; if (done) { done(); } return; }
        var op = ops[i++], x = {}, q; for (q in op) { x[q] = op[q]; }
        if (x.t === "set") { send(x); next(); }
        else {
          if (TABOPS[x.t]) { if (x.t === "addtab") { active = x.id; } else if (x.t === "deltab" && x.tab === active) { active = ""; } }
          else if (active && !x.tab) { x.tab = active; }
          session.editSync(x).then(next);
        }
      })();
    }
    function undo(from, to, label) {
      if (!canEdit || !session) { return; }
      var ops = from.pop();
      if (!ops) { state.status = "Nothing to " + label + "."; draw(); return; }
      to.push(invert(ops)); inUndo = true;
      runOps(ops, function () { state.status = ""; draw(); });
    }
    function doUndo() { undo(undoS, redoS, "undo"); }
    function doRedo() { undo(redoS, undoS, "redo"); }

    // ---- copy, cut and paste that keep formulas and formats, and paste special ----
    var clip = null;
    function visRows(s) { var a = []; for (var r = s.r1; r <= s.r2; r++) { if (rowShown(r)) { a.push(r); } } return a; }
    function visCols(s) { var a = []; for (var c = s.c1; c <= s.c2; c++) { if (colShown(c)) { a.push(c); } } return a; }
    function copyOut(cutting) {
      var s = norm(state.sel), rs = visRows(s), cs = visCols(s), lines = [], cells = [];
      rs.forEach(function (r) {
        var row = [], cr = [];
        cs.forEach(function (c) { var a = S.addr(r, c), o = cellOf(a); row.push(S.display(evaluator().cell(a), o.f)); cr.push({ v: o.v || "", f: copyF(o.f), val: S.text(evaluator().cell(a)), r: r, c: c }); });
        lines.push(row.join("\t")); cells.push(cr);
      });
      clip = { t: lines.join("\n"), cells: cells, rows: rs.length, cols: cs.length, r1: s.r1, c1: s.c1, cut: !!cutting, tab: active,
        cw: cs.map(function (c) { return (grid.w && grid.w[S.colName(c)]) || 0; }), r2: s.r2, c2: s.c2, valid: rulesIn(grid.valid, s), cond: rulesIn(grid.cond, s) };
      return clip.t;
    }
    // the rules whose every range lies inside the copied block, kept with their ranges as offsets from its corner
    function rulesIn(list, b) {
      var out = [];
      (list || []).forEach(function (rule) {
        var parts = String(rule.range || "").split(","), ok = parts.length > 0, rel = [];
        parts.forEach(function (x) {
          var q = S.rangesOf(x.trim())[0];
          if (!q || q.r1 < b.r1 || q.r2 > b.r2 || q.c1 < b.c1 || q.c2 > b.c2) { ok = false; return; }
          rel.push([q.r1 - b.r1, q.c1 - b.c1, q.r2 - b.r1, q.c2 - b.c1]);
        });
        if (ok) { out.push({ rule: dupe(rule), rel: rel }); }
      });
      return out;
    }
    function pasteRules(kind) {
      var s = norm(state.sel), list = kind === "valid" ? clip.valid : clip.cond;
      (list || []).forEach(function (it) {
        var nr = dupe(it.rule); nr.id = ruleId();
        nr.range = it.rel.map(function (q) { var a = S.addr(s.r1 + q[0], s.c1 + q[1]), b = S.addr(s.r1 + q[2], s.c1 + q[3]); return a === b ? a : a + ":" + b; }).join(",");
        if (kind === "valid") { send({ t: "dv", rule: nr }); } else { send({ t: "cf", cond: nr }); }
      });
      if (!(list || []).length) { state.status = "The copied cells have no " + (kind === "valid" ? "data validation" : "conditional formatting") + " to paste."; draw(); }
    }
    function pasteMode(mode) {
      if (!canEdit || !clip) { return false; }
      if (mode === "widths") {
        var sw = norm(state.sel);
        for (var wi = 0; wi < clip.cols; wi++) { if (sw.c1 + wi < S.MAX_COLS) { send({ t: "w", col: S.colName(sw.c1 + wi), px: clip.cw[wi] || 0 }); } }
        return true;
      }
      if (mode === "valid" || mode === "cond") { pasteRules(mode); return true; }
      var s = norm(state.sel), r0 = s.r1, c0 = s.c1, h = clip.rows, w = clip.cols, tr = mode === "transposed", out = [], i, j;
      if (tr) { var t = h; h = w; w = t; }
      var tileR = 1, tileC = 1;
      if (clip.rows === 1 && clip.cols === 1) { tileR = s.r2 - s.r1 + 1; tileC = s.c2 - s.c1 + 1; }
      for (var a = 0; a < tileR; a++) {
        for (var b = 0; b < tileC; b++) {
          for (i = 0; i < h; i++) {
            for (j = 0; j < w; j++) {
              var src = tr ? clip.cells[j][i] : clip.cells[i][j], R = r0 + a * h + i, C = c0 + b * w + j;
              if (R >= S.MAX_ROWS || C >= S.MAX_COLS) { continue; }
              var dr = R - src.r, dc = C - src.c, v = src.v[0] === "=" ? "=" + S.shiftFormula(src.v.slice(1), dr, dc) : src.v, it = { c: S.addr(R, C) };
              if (mode === "values") { it.v = src.val; }
              else if (mode === "format") { it.f = copyF(src.f); }
              else if (mode === "formulas") { it.v = v; }
              else if (mode === "noborders") { it.v = v; var nf = copyF(src.f); delete nf.bt; delete nf.bb; delete nf.bl; delete nf.br; it.f = nf; }
              else { it.v = v; it.f = copyF(src.f); }
              out.push(it);
            }
          }
        }
      }
      setCells(out);
      if (clip.cut && mode === "all" && clip.tab === active) {
        var gone = {}; out.forEach(function (x) { gone[x.c] = 1; });
        var clr = []; clip.cells.forEach(function (row) { row.forEach(function (x) { var ad = S.addr(x.r, x.c); if (!gone[ad]) { clr.push({ c: ad, v: "", f: {} }); } }); });
        setCells(clr); clip = null;
      }
      return true;
    }
    function pasteMore(sp, q) {
      row(sp, "Column widths only", "", function () { pasteFromSystem("widths"); }, false, q);
      row(sp, "Data validation only", "", function () { pasteFromSystem("valid"); }, false, q);
      row(sp, "Conditional formatting only", "", function () { pasteFromSystem("cond"); }, false, q);
    }
    function pasteFromSystem(mode) {
      if (!canEdit) { return; }
      if (navigator.clipboard && navigator.clipboard.readText) {
        navigator.clipboard.readText().then(function (t) {
          if (clip && t === clip.t) { pasteMode(mode); } else if (t) { pastePlain(t); }
        }).catch(function () { if (clip) { pasteMode(mode); } else { state.status = "Press Ctrl+V to paste: the browser asks before a page may read the clipboard."; draw(); } });
      } else if (clip) { pasteMode(mode); }
    }
    function pastePlain(t) {
      var rows = t.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n"), out = [], r0 = Math.min(state.sel.r, state.sel.r2), c0 = Math.min(state.sel.c, state.sel.c2);
      rows.forEach(function (line, i) { line.split("\t").forEach(function (v, j) { if (r0 + i < S.MAX_ROWS && c0 + j < S.MAX_COLS) { out.push({ c: S.addr(r0 + i, c0 + j), v: v }); } }); });
      setCells(out);
    }
    function clearFormats() { setCells(selCells().filter(function (a) { return cellOf(a).f && Object.keys(cellOf(a).f).length; }).map(function (a) { return { c: a, f: {} }; })); }
    function clearValues() { setCells(selCells().filter(function (a) { return cellOf(a).v; }).map(function (a) { return { c: a, v: "" }; })); }
    // ---- Data cleanup and Split text to columns, as in Google's Data menu ----
    // One cell chosen means the block of data around it; a range means exactly that range.
    function cleanBlock() {
      var s = norm(state.sel);
      if (s.r1 !== s.r2 || s.c1 !== s.c2) { return s; }
      var r1 = s.r1, r2 = s.r1, c1 = s.c1, c2 = s.c1, grew = true;
      function filled(r, c) { return r >= 0 && c >= 0 && !!(grid.cells[S.addr(r, c)] && grid.cells[S.addr(r, c)].v); }
      function rowHas(r, a, b) { for (var c = a; c <= b; c++) { if (filled(r, c)) { return true; } } return false; }
      function colHas(c, a, b) { for (var r = a; r <= b; r++) { if (filled(r, c)) { return true; } } return false; }
      while (grew) {
        grew = false;
        if (r1 > 0 && rowHas(r1 - 1, Math.max(c1 - 1, 0), c2 + 1)) { r1--; grew = true; }
        if (rowHas(r2 + 1, Math.max(c1 - 1, 0), c2 + 1)) { r2++; grew = true; }
        if (c1 > 0 && colHas(c1 - 1, r1, r2)) { c1--; grew = true; }
        if (colHas(c2 + 1, r1, r2)) { c2++; grew = true; }
      }
      return { r1: r1, r2: r2, c1: c1, c2: c2 };
    }
    function checkRow(text, cb) { var l = el("label"); l.style.cssText = "display:flex;flex-direction:row;justify-content:flex-start;align-items:center;gap:.5rem;margin:.2rem 0;width:auto;font-size:.85rem"; cb.style.cssText = "flex:none;width:auto;margin:0"; var t = el("span", "", text); t.style.cssText = "flex:0 1 auto;text-align:left;min-width:0"; l.appendChild(cb); l.appendChild(t); return l; }
    function say2(t) { state.status = t; draw(); }
    function trimWhitespace() {
      var b = cleanBlock(), out = [], r, c;
      for (r = b.r1; r <= b.r2; r++) { for (c = b.c1; c <= b.c2; c++) { var a = S.addr(r, c), v = cellOf(a).v; if (v && v[0] !== "=") { var t = S.trimText(v); if (t !== v) { out.push({ c: a, v: t }); } } } }
      setCells(out); say2(out.length ? "Trimmed the spaces in " + out.length + (out.length === 1 ? " cell." : " cells.") : "No extra spaces found.");
    }
    function removeDuplicatesPanel() {
      if (!canEdit) { return; }
      var b = cleanBlock(), width = b.c2 - b.c1 + 1;
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Remove duplicates from " + S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2)));
      var hdr = el("input"); hdr.type = "checkbox"; hdr.checked = true; panel.appendChild(checkRow("Data has header row", hdr));
      var all = el("input"); all.type = "checkbox"; all.checked = true; panel.appendChild(checkRow("Select all", all));
      var boxes = [], i;
      function label(i) { var h = hdr.checked ? S.text(evaluator().cell(S.addr(b.r1, b.c1 + i))) : ""; return "Column " + S.colName(b.c1 + i) + (h ? " - " + h : ""); }
      var list = el("div"); panel.appendChild(list);
      for (i = 0; i < width; i++) { var cb = el("input"); cb.type = "checkbox"; cb.checked = true; boxes.push(cb); list.appendChild(checkRow(label(i), cb)); }
      all.addEventListener("change", function () { boxes.forEach(function (x) { x.checked = all.checked; }); });
      var go = el("button", "ghost small", "Remove duplicates"); go.type = "button";
      go.addEventListener("click", function () {
        var cols = [], rows = [], r, c;
        boxes.forEach(function (x, j) { if (x.checked) { cols.push(j); } });
        if (!cols.length) { return; }
        for (r = b.r1; r <= b.r2; r++) { var line = []; for (c = b.c1; c <= b.c2; c++) { line.push(S.text(evaluator().cell(S.addr(r, c)))); } rows.push(line); }
        var keep = S.uniqueRows(rows, cols, hdr.checked), removed = rows.length - keep.length, out = [];
        if (removed) {
          for (var k = 0; k < rows.length; k++) {
            for (c = b.c1; c <= b.c2; c++) {
              var tgt = S.addr(b.r1 + k, c);
              if (k < keep.length) { var src = cellOf(S.addr(b.r1 + keep[k], c)); if (keep[k] !== k) { var item = { c: tgt, v: src.v || "" }; if (src.f) { item.f = src.f; } out.push(item); } }
              else if (cellOf(tgt).v || cellOf(tgt).f) { out.push({ c: tgt, v: "", f: {} }); }
            }
          }
          setCells(out);
        }
        panel.hidden = true; scroller.focus();
        say2(removed + " duplicate " + (removed === 1 ? "row" : "rows") + " found and removed. " + (rows.length - removed - (hdr.checked ? 1 : 0)) + " unique " + (rows.length - removed - (hdr.checked ? 1 : 0) === 1 ? "row remains." : "rows remain."));
      });
      panel.appendChild(go);
    }
    function splitTextPanel() {
      if (!canEdit) { return; }
      var b = cleanBlock();
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Split text to columns, " + S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2)));
      var sel = el("select", "small"), custom = el("input", "small"); custom.setAttribute("aria-label", "Custom separator"); custom.placeholder = "Custom separator"; custom.hidden = true;
      [["auto", "Detect automatically"], ["comma", "Comma"], ["semicolon", "Semicolon"], ["period", "Period"], ["space", "Space"], ["custom", "Custom"]].forEach(function (o) { var x = el("option", "", o[1]); x.value = o[0]; sel.appendChild(x); });
      sel.addEventListener("change", function () { custom.hidden = sel.value !== "custom"; });
      panel.appendChild(field("Separator", sel)); panel.appendChild(custom);
      var go = el("button", "ghost small", "Split"); go.type = "button";
      go.addEventListener("click", function () {
        var texts = [], r, c, out = [], sep;
        for (r = b.r1; r <= b.r2; r++) { for (c = b.c1; c <= b.c2; c++) { var v = cellOf(S.addr(r, c)).v; if (v && v[0] !== "=") { texts.push(v); } } }
        sep = sel.value === "auto" ? S.detectSeparator(texts) : sel.value === "custom" ? custom.value : S.SEPS[sel.value];
        if (!sep) { panel.hidden = true; say2("Nothing to split on."); return; }
        for (r = b.r1; r <= b.r2; r++) { for (c = b.c1; c <= b.c2; c++) {
          var v2 = cellOf(S.addr(r, c)).v; if (!v2 || v2[0] === "=") { continue; }
          var parts = S.splitText(v2, sep); if (parts.length < 2) { continue; }
          parts.forEach(function (pt, j) { if (c + j < S.MAX_COLS) { out.push({ c: S.addr(r, c + j), v: pt }); } });
        } }
        setCells(out); panel.hidden = true; scroller.focus(); say2(out.length ? "Split into columns." : "Nothing to split.");
      });
      panel.appendChild(go);
    }
    // ---- Format > Alternating colors: banding that follows the rows, made of conditional rules (a header rule, then odd and even rows) ----
    function altRules(b, head, foot, hc, c1, c2, fc) {
      var rules = [], top = b.r1 + (head ? 1 : 0), bot = b.r2 - (foot ? 1 : 0), id = "alt-" + ruleId();
      function rng(r1, r2) { return S.addr(r1, b.c1) + ":" + S.addr(r2, b.c2); }
      if (head) { rules.push({ id: id + "h", range: rng(b.r1, b.r1), kind: "formula", v1: "=TRUE", v2: "", look: { bg: hc, b: true } }); }
      if (foot) { rules.push({ id: id + "f", range: rng(b.r2, b.r2), kind: "formula", v1: "=TRUE", v2: "", look: { bg: fc } }); }
      if (top <= bot) {
        var first = S.addr(top, b.c1);
        rules.push({ id: id + "a", range: rng(top, bot), kind: "formula", v1: "=ISEVEN(ROW(" + first + ")-" + (top + 1) + ")", v2: "", look: { bg: c1 } });
        rules.push({ id: id + "b", range: rng(top, bot), kind: "formula", v1: "=ISODD(ROW(" + first + ")-" + (top + 1) + ")", v2: "", look: { bg: c2 } });
      }
      return rules;
    }
    function alternatingPanel() {
      if (!canEdit) { return; }
      var b = cleanBlock();
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Alternating colors"));
      var rng = input(S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2)), head = el("input"), foot = el("input"), hc = colorIn("#1c7ed6"), c1 = colorIn("#ffffff"), c2 = colorIn("#e7f1fb"), fc = colorIn("#c5d9ee");
      head.type = foot.type = "checkbox"; head.checked = true;
      panel.appendChild(field("Range", rng)); panel.appendChild(checkRow("Header", head)); panel.appendChild(checkRow("Footer", foot));
      var row2 = el("div", "sheet-panel-row"); [field("Header color", hc), field("Color 1", c1), field("Color 2", c2), field("Footer color", fc)].forEach(function (n) { row2.appendChild(n); }); panel.appendChild(row2);
      var go = el("button", "ghost small primary", "Done"), off = el("button", "ghost small", "Remove alternating colors"); go.type = off.type = "button";
      function drop() { (grid.cond || []).forEach(function (r) { if (/^alt-/.test(r.id)) { send({ t: "cf", id: r.id }); } }); }
      go.addEventListener("click", function () {
        var rs = S.rangesOf(rng.value.trim().toUpperCase());
        if (!rs.length) { state.status = "Write the range like A1:D20."; draw(); return; }
        drop(); altRules(rs[0], head.checked, foot.checked, hc.value, c1.value, c2.value, fc.value).forEach(function (r) { send({ t: "cf", cond: r }); }); panel.hidden = true; scroller.focus();
      });
      off.addEventListener("click", function () { drop(); panel.hidden = true; scroller.focus(); });
      panel.appendChild(go); panel.appendChild(off);
    }
    // Data > Randomize range: the rows of the selection come back in a random order, each row keeping its cells together.
    function randomizeRange() {
      var s = norm(state.sel);
      if (s.r1 === s.r2) { say2("Select two or more rows to randomize."); return; }
      var rows = [], order = [], i, j, c, out = [];
      for (i = s.r1; i <= s.r2; i++) { order.push(i); }
      for (i = order.length - 1; i > 0; i--) { j = Math.floor(Math.random() * (i + 1)); var t = order[i]; order[i] = order[j]; order[j] = t; }
      order.forEach(function (from, k) {
        for (c = s.c1; c <= s.c2; c++) {
          var src = cellOf(S.addr(from, c)), item = { c: S.addr(s.r1 + k, c), v: src.v || "" };
          if (from !== s.r1 + k) { if (src.f) { item.f = src.f; } else if (cellOf(item.c).f) { item.f = {}; } out.push(item); }
        }
      });
      setCells(out);
    }
    // ---- Data > Goal seek: the number to put in one cell so that a formula cell reaches the value you want (Google's help 9506732, here built in) ----
    function goalSeekPanel() {
      if (!canEdit) { return; }
      var s = norm(state.sel), here = S.addr(s.r1, s.c1);
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Goal seek"));
      var setc = el("input", "small"); setc.value = cellOf(here).v && cellOf(here).v[0] === "=" ? here : ""; setc.placeholder = "B10"; setc.setAttribute("aria-label", "Set cell");
      var want = el("input", "small"); want.placeholder = "1000"; want.setAttribute("aria-label", "To value");
      var chg = el("input", "small"); chg.placeholder = "B2"; chg.setAttribute("aria-label", "By changing cell");
      var out = el("div", "small sheet-goal-out"); out.setAttribute("role", "status"); out.setAttribute("aria-live", "polite");
      var row = el("div", "sheet-field-row"); [field("Set cell", setc), field("To value", want), field("By changing cell", chg)].forEach(function (n) { row.appendChild(n); }); panel.appendChild(row);
      var solve = el("button", "ghost small primary", "Solve"), apply = el("button", "ghost small", "Apply solution"), cancel = el("button", "ghost small", "Cancel"), found = null, target = "";
      apply.hidden = true; solve.type = apply.type = cancel.type = "button";
      function cellAddr(t) { var p = S.parseAddr(String(t).trim().replace(/\$/g, "").toUpperCase()); return p ? S.addr(p.r, p.c) : ""; }
      solve.addEventListener("click", function () {
        var sa = cellAddr(setc.value), ca = cellAddr(chg.value), goal = Number(String(want.value).trim().replace(/,/g, ""));
        apply.hidden = true; found = null;
        if (!sa || !ca) { out.textContent = "Give the cell to set and the cell to change, such as B10 and B2."; return; }
        if (sa === ca) { out.textContent = "The cell to set and the cell to change must be different cells."; return; }
        if (want.value.trim() === "" || isNaN(goal)) { out.textContent = "Give the value you want as a number."; return; }
        if (cellOf(ca).v && cellOf(ca).v[0] === "=") { out.textContent = "The cell to change holds a formula; it must hold a number."; return; }
        var start = Number(cellOf(ca).v); if (isNaN(start)) { start = 0; }
        function trial(x) {
          function swap(g) { var c = {}, k; for (k in g) { c[k] = g[k]; } c.cells = {}; for (k in g.cells) { c.cells[k] = g.cells[k]; } c.cells[ca] = { v: String(x) }; return c; }
          var root;
          if (active) { root = {}; for (var k in doc) { root[k] = doc[k]; } root.tabs = doc.tabs.map(function (t) { return t.id === active ? swap(t) : t; }); }
          else { root = swap(doc); }
          var g2 = active ? S.tabOf(root, active) : root, v = new S.Eval(g2, root, active).cell(sa);
          return v && v.k === "n" ? v.n : NaN;
        }
        var res = S.goalSeek(trial, goal, start);
        ev = null; // the page's own engine goes back to the sheet as it is
        if (!res.ok) { out.textContent = res.why; return; }
        found = Number(res.x.toPrecision(12)); target = ca;
        out.textContent = "Solution found: " + ca + " = " + found + ", which makes " + sa + " = " + Number(res.y.toPrecision(10)) + ".";
        apply.hidden = false;
      });
      apply.addEventListener("click", function () { if (found !== null) { setCells([{ c: target, v: String(found) }]); } panel.hidden = true; scroller.focus(); });
      cancel.addEventListener("click", function () { panel.hidden = true; scroller.focus(); });
      panel.appendChild(solve); panel.appendChild(apply); panel.appendChild(cancel); panel.appendChild(out);
    }
    // ---- File > Settings, Calculate, Direction, Named functions, Column stats and Theme (Google's help 58515, 65166 and the Data and Format menus) ----
    var settingsOf = function () { return doc.settings || {}; };
    function setSettings(patch) { var n = clone(settingsOf()), k; for (k in patch) { if (patch[k] === "" || patch[k] === false || patch[k] === null) { delete n[k]; } else { n[k] = patch[k]; } } send({ t: "settings", tab: "", settings: n }); }
    var THEMES = [
      { name: "Simple", font: "", colors: ["#1c7ed6", "#d9480f", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285", "#c2255c", "#5c940d"] },
      { name: "Ocean", font: "Georgia, serif", colors: ["#0b7285", "#1098ad", "#3bc9db", "#1864ab", "#4263eb", "#364fc7", "#15aabf", "#66d9e8"] },
      { name: "Sunrise", font: "Verdana, sans-serif", colors: ["#e8590c", "#f76707", "#fd7e14", "#f59f00", "#e03131", "#c2255c", "#ffa94d", "#ffd43b"] },
      { name: "Forest", font: "Trebuchet MS, sans-serif", colors: ["#2b8a3e", "#40c057", "#5c940d", "#82c91e", "#087f5b", "#0ca678", "#66a80f", "#a9e34b"] },
      { name: "Night", font: "Courier New, monospace", colors: ["#7048e8", "#ae3ec9", "#d6336c", "#4263eb", "#1c7ed6", "#9775fa", "#da77f2", "#74c0fc"] }
    ];
    function themeColors() { var t = settingsOf().theme; return t && t.colors && t.colors.length ? t.colors : CHART_COLORS; }
    var calcBtn = el("button", "ghost small primary sheet-calc", "Calculate"); calcBtn.type = "button"; calcBtn.title = "Recalculate the sheet (manual calculation is on)"; calcBtn.hidden = true;
    calcBtn.addEventListener("click", function () { S.calcNow(); ev = null; draw(); state.status = "Recalculated."; });
    function applyDoc() {
      S.setManual(doc, settingsOf().calc === "manual"); S.setLocale(settingsOf().locale || "en-US", !!settingsOf().enfn);
      calcBtn.hidden = settingsOf().calc !== "manual";
      scroller.classList.toggle("sheet-rtl", grid.dir === "rtl");
      var th = settingsOf().theme; scroller.style.fontFamily = (th && th.font) || "";
      if (dirBtn) { dirBtn.hidden = cdirBtn.hidden = !dirControls(); HC.setOn(dirBtn, grid.dir === "rtl"); }
    }
    var dirBtn = null, cdirBtn = null;
    function openSettings() {
      var cur = settingsOf(), zones = [];
      try { zones = Intl.supportedValuesOf("timeZone"); } catch (_) { zones = ["UTC", "America/New_York", "America/Chicago", "America/Denver", "America/Los_Angeles", "Europe/London", "Europe/Berlin", "Asia/Tokyo", "Australia/Sydney"]; }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Settings"));
      var loc = el("select"), zone = el("select"), calc = el("select"), rtlc = el("input"), enfn = el("input");
      [["en-US", "United States"], ["en-GB", "United Kingdom"], ["en-CA", "Canada (English)"], ["en-AU", "Australia"], ["de-DE", "Germany"], ["fr-FR", "France"], ["fr-CA", "Canada (French)"], ["es-ES", "Spain"], ["es-MX", "Mexico"], ["es-419", "Latin America (Spanish)"], ["it-IT", "Italy"], ["pt-BR", "Brazil"], ["pt-PT", "Portugal"], ["nl-NL", "Netherlands"], ["sv-SE", "Sweden"], ["da-DK", "Denmark"], ["nb-NO", "Norway"], ["fi-FI", "Finland"], ["cs-CZ", "Czechia"], ["sk-SK", "Slovakia"], ["hu-HU", "Hungary"], ["pl-PL", "Poland"], ["ru-RU", "Russia"], ["tr-TR", "Turkey"], ["id-ID", "Indonesia"], ["ja-JP", "Japan"], ["zh-CN", "China"], ["ko-KR", "Korea"], ["he-IL", "Israel"], ["ar-SA", "Saudi Arabia"], ["et-EE", "Estonia"], ["ms-MY", "Malaysia"], ["sl-SI", "Slovenia"], ["uk-UA", "Ukraine"]].forEach(function (l) { var o = el("option", "", l[1]); o.value = l[0]; loc.appendChild(o); });
      loc.value = cur.locale || "en-US";
      var zo = el("option", "", "UTC"); zo.value = ""; zone.appendChild(zo); zones.forEach(function (z) { if (z !== "UTC") { var o = el("option", "", z); o.value = z; zone.appendChild(o); } }); zone.value = cur.zone || "";
      [["auto", "Automatic: changes apply as soon as you make them"], ["manual", "Manual: recalculate only when you press Calculate"]].forEach(function (m) { var o = el("option", "", m[1]); o.value = m[0]; calc.appendChild(o); }); calc.value = cur.calc || "auto";
      rtlc.type = "checkbox"; rtlc.checked = !!cur.rtlc; enfn.type = "checkbox"; enfn.checked = !!cur.enfn;
      panel.appendChild(field("Locale (number, date and currency format)", loc)); panel.appendChild(field("Time zone", zone)); panel.appendChild(field("Calculation", calc)); panel.appendChild(checkRow("Always use English function names", enfn)); panel.appendChild(checkRow("Always show right-to-left controls", rtlc));
      var ok = el("button", "ghost small primary", "Save settings"); ok.type = "button";
      ok.addEventListener("click", function () { setSettings({ locale: loc.value === "en-US" ? "" : loc.value, zone: zone.value, calc: calc.value === "auto" ? "" : calc.value, rtlc: rtlc.checked, enfn: enfn.checked }); panel.hidden = true; scroller.focus(); });
      panel.appendChild(ok);
    }
    // Direction flips the sheet's columns; Cell direction sets which way the text of the selected cells runs
    function toggleSheetDir() { send({ t: "dir", dir: grid.dir === "rtl" ? "" : "rtl" }); }
    function cellDir(d) { formatSel({ dir: d }); }
    function hasRtlText() { for (var k in grid.cells) { if (/[\u0590-\u08FF\uFB1D-\uFDFF\uFE70-\uFEFF]/.test(grid.cells[k].v || "")) { return true; } } return false; }
    function dirControls() { return !!settingsOf().rtlc || grid.dir === "rtl" || hasRtlText(); }
    // ---- Data > Named functions ----
    function openFuncs(edit) {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Named functions"));
      (doc.funcs || []).forEach(function (f) {
        var line = el("div", "small sheet-rule", f.name + "(" + (f.args || []).join(", ") + ") = " + f.body + "  "), ed = el("button", "ghost small", "Edit"), rm = el("button", "ghost small", "Remove"); ed.type = rm.type = "button";
        ed.addEventListener("click", function () { openFuncs(f); }); rm.addEventListener("click", function () { send({ t: "func", tab: "", id: f.id }); panel.hidden = true; });
        line.appendChild(ed); if (canEdit) { line.appendChild(rm); } panel.appendChild(line);
      });
      if (!canEdit) { return; }
      var nm = input(edit ? edit.name : "", "Name, like MARKUP"), ds = input(edit ? edit.desc || "" : "", "What it does"), ar = input(edit ? (edit.args || []).join(", ") : "", "Arguments, like price, pct"), bd = input(edit ? edit.body : "", "Formula, like price*(1+pct)");
      panel.appendChild(field("Function name", nm)); panel.appendChild(field("Description", ds)); panel.appendChild(field("Argument names", ar)); panel.appendChild(field("Function definition", bd));
      var ok = el("button", "ghost small primary", edit ? "Save changes" : "Add function"); ok.type = "button";
      ok.addEventListener("click", function () {
        var args = ar.value.split(",").map(function (x) { return x.trim(); }).filter(Boolean), id = edit ? edit.id : ruleId(), body = bd.value.trim().replace(/^=/, "");
        if (!S.validName(nm.value) || !body) { say2("Give the function a name of letters, digits and underscores, and a formula."); return; }
        var f = { id: id, name: nm.value.trim(), args: args, body: body }; if (ds.value.trim()) { f.desc = ds.value.trim(); }
        send({ t: "func", tab: "", id: id, func: f }); panel.hidden = true; scroller.focus();
      });
      panel.appendChild(ok);
    }
    // ---- Data > Column stats: what is in each column of the selection, at a glance ----
    function columnStats() {
      var s = norm(state.sel); panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Column stats"));
      var box = el("div", "sheet-stats"); panel.appendChild(box); var e2 = evaluator();
      for (var c = s.c1; c <= Math.min(s.c2, s.c1 + 11); c++) {
        var r0 = s.r1, head = "", vals = [], blanks = 0, r;
        var first = cellOf(S.addr(r0, c)); if (first.v && S.fromTyped && S.fromTyped(first.v).k === "s" && s.r2 > s.r1) { head = String(first.v); r0++; }
        var counts = {}, nums = [];
        for (r = r0; r <= Math.min(s.r2, r0 + 49999); r++) {
          var a = S.addr(r, c), cv = cellOf(a); if (!cv.v) { blanks++; continue; }
          var v = e2.cell(a), shown = S.display(v, cv.f); vals.push(v); counts[shown] = (counts[shown] || 0) + 1; if (v.k === "n") { nums.push(v.n); }
        }
        var card = el("div", "sheet-stat"), distinct = Object.keys(counts).length;
        card.appendChild(el("strong", "small", (head || "Column " + S.colName(c))));
        var rows = [["Filled", vals.length], ["Empty", blanks], ["Distinct", distinct]];
        if (nums.length) {
          nums.sort(function (x, y) { return x - y; });
          var sum = nums.reduce(function (x, y) { return x + y; }, 0), mid = nums.length % 2 ? nums[(nums.length - 1) / 2] : (nums[nums.length / 2 - 1] + nums[nums.length / 2]) / 2;
          rows = rows.concat([["Min", nums[0]], ["Max", nums[nums.length - 1]], ["Sum", sum], ["Average", Math.round(sum / nums.length * 1e6) / 1e6], ["Median", mid]]);
        }
        rows.forEach(function (x) { card.appendChild(el("div", "small", x[0] + ": " + x[1])); });
        var top = Object.keys(counts).sort(function (x, y) { return counts[y] - counts[x] || (x < y ? -1 : 1); }).slice(0, 6), mx = top.length ? counts[top[0]] : 1;
        top.forEach(function (k) { var bar = el("div", "sheet-stat-bar small"), fill = el("span", "sheet-stat-fill"); fill.style.width = Math.max(4, Math.round(counts[k] / mx * 100)) + "%"; bar.appendChild(fill); bar.appendChild(el("span", "sheet-stat-lab", (k === "" ? "(blank)" : k) + "  " + counts[k])); card.appendChild(bar); });
        box.appendChild(card);
      }
    }
    // ---- Format > Theme ----
    function openTheme() {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Theme"));
      var cur = settingsOf().theme || {}, host = el("div", "sheet-themes"); panel.appendChild(host);
      THEMES.forEach(function (t) {
        var b = el("button", "ghost small sheet-theme" + (cur.name === t.name || (!cur.name && t.name === "Simple") ? " on" : ""), t.name); b.type = "button"; b.style.fontFamily = t.font || "inherit";
        var sw = el("span", "sheet-theme-sw"); t.colors.slice(0, 5).forEach(function (c) { var d = el("i"); d.style.background = c; sw.appendChild(d); }); b.appendChild(sw);
        b.addEventListener("click", function () { setSettings({ theme: t.name === "Simple" ? null : { name: t.name, font: t.font, colors: t.colors } }); panel.hidden = true; scroller.focus(); });
        host.appendChild(b);
      });
    }
    // ---- slicers: a column of a block of data, filtering every chart and pivot table made from it (internal/sheets/slicers.go; Google's help 9245556) ----
    var slicerBar = el("div", "sheet-slicers");
    function slicerData(sl) {
      var b = S.slicerBlock(sl), e = evaluator(), counts = {}, want = [], r;
      if (!b) { return null; }
      for (r = b.r1 + 1; r <= b.r2; r++) { want.push(S.addr(r, sl.crit.c)); }
      e.warm(want);
      want.forEach(function (a) { var cell = grid.cells[a], v = e.cell(a), t = v.k === "" ? "" : S.formatted(v, cell && cell.f).t; counts[t] = (counts[t] || 0) + 1; });
      var vals = Object.keys(counts).sort(function (x, y) { if (x === "") { return 1; } if (y === "") { return -1; } return x.localeCompare(y, undefined, { numeric: true }); });
      return { b: b, counts: counts, vals: vals, head: S.text(e.cell(S.addr(b.r1, sl.crit.c))) };
    }
    function slicerEdit(sl, patch) {
      var n = clone(sl), k; for (k in patch) { n[k] = patch[k]; }
      if (!canEdit) {
        // a reader's filter stays in their own view; resetting puts back the sheet's default
        var base = null; (S.allTabs ? S.allTabs(baseDoc || doc) : [baseDoc || doc]).forEach(function (t) { (t.slicers || []).forEach(function (x) { if (x.id === sl.id) { base = x; } }); });
        var nc = patch.crit || n.crit, bc = base ? (base.def || { c: base.crit.c }) : null;
        if (!patch.crit || (bc && JSON.stringify(nc) === JSON.stringify(bc))) { delete viewCrit[sl.id]; } else { viewCrit[sl.id] = nc; }
        saveViewCrit(); ev = null; show(baseDoc || doc); state.status = "Only you see this filter."; draw(); return;
      }
      send({ t: "slicer", id: sl.id, slicer: n });
    }
    function slicerSummary(sl, d) {
      var off = (sl.crit.hide || []).length;
      if (sl.crit.kind) { return (COND_KINDS.filter(function (k) { return k[0] === sl.crit.kind; })[0] || ["", sl.crit.kind])[1] + (sl.crit.v1 ? " " + sl.crit.v1 : ""); }
      return off ? (d.vals.length - off) + " of " + d.vals.length + " selected" : "All";
    }
    function drawSlicers() {
      slicerBar.textContent = "";
      var list = grid.slicers || [];
      if (!list.length) { return; }
      list.forEach(function (sl) {
        var d = slicerData(sl); if (!d) { return; }
        var card = el("div", "sheet-slicer card"); card.dataset.id = sl.id; card.setAttribute("role", "group"); card.setAttribute("aria-label", "Slicer " + (sl.title || d.head));
        card.appendChild(el("strong", "sheet-slicer-title", sl.title || d.head));
        card.appendChild(el("div", "small muted sheet-slicer-sum", slicerSummary(sl, d)));
        var row = el("div", "sheet-slicer-act"), fb = el("button", "ghost small", "Filter"), eb = el("button", "ghost small", "Edit"), rb = el("button", "ghost small", "Remove");
        [fb, eb, rb].forEach(function (b) { b.type = "button"; });
        fb.addEventListener("click", function () { slicerFilter(sl); });
        row.appendChild(fb);
        if (canEdit) { eb.addEventListener("click", function () { slicerSetup(sl); }); rb.addEventListener("click", function () { send({ t: "slicer", id: sl.id }); }); row.appendChild(eb); row.appendChild(rb); }
        card.appendChild(row); slicerBar.appendChild(card);
      });
      charts.appendChild(slicerBar);
    }
    // the filter panel of a slicer: tick the values to keep or give a condition; anyone who can see the sheet can use a slicer
    function slicerFilter(sl) {
      var d = slicerData(sl); if (!d) { return; }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Slicer: " + (sl.title || d.head)));
      var off = {}; (sl.crit.hide || []).forEach(function (h) { off[h] = true; });
      var kind = choose(CRIT_KINDS, sl.crit.kind || ""), v1 = input(sl.crit.v1 || "", "value or formula"), v2 = input(sl.crit.v2 || "", "and");
      panel.appendChild(field("Filter by condition", kind)); panel.appendChild(v1); panel.appendChild(v2);
      function syncK() { var one = ["", "empty", "nempty"].indexOf(kind.value) >= 0; v1.hidden = one; v2.hidden = kind.value !== "between" && kind.value !== "nbetween"; }
      kind.addEventListener("change", syncK); syncK();
      var all = el("button", "ghost small", "Select all"), none = el("button", "ghost small", "Clear"), links = el("div", "small"); all.type = none.type = "button"; links.appendChild(all); links.appendChild(none); panel.appendChild(links);
      var listEl = el("div", "sheet-flist"), boxes = []; panel.appendChild(listEl);
      d.vals.slice(0, 500).forEach(function (t) { var rw = el("label", "sheet-fitem"), cb = el("input"); cb.type = "checkbox"; cb.checked = !off[t]; rw.appendChild(cb); rw.appendChild(document.createTextNode(" " + (t === "" ? "(Blanks)" : t) + " ")); rw.appendChild(el("span", "muted small", "(" + d.counts[t] + ")")); listEl.appendChild(rw); boxes.push({ t: t, cb: cb }); });
      all.addEventListener("click", function () { boxes.forEach(function (b) { b.cb.checked = true; }); }); none.addEventListener("click", function () { boxes.forEach(function (b) { b.cb.checked = false; }); });
      var ok = el("button", "ghost small primary", "Apply"), rs = el("button", "ghost small", "Reset to default"), df = el("button", "ghost small", "Set current filters as default");
      [ok, rs, df].forEach(function (b) { b.type = "button"; if (b === df && !canEdit) { return; } panel.appendChild(b); });
      if (!canEdit) { panel.appendChild(el("p", "small muted", "You can read this sheet, so this filter is yours alone. Other people keep seeing the sheet's own.")); }
      function current() {
        var nc = { c: sl.crit.c }, hide = [], listed = {};
        boxes.forEach(function (b) { listed[b.t] = true; if (!b.cb.checked) { hide.push(b.t); } });
        (sl.crit.hide || []).forEach(function (h) { if (!listed[h] && d.counts[h] === undefined) { hide.push(h); } });
        if (hide.length) { nc.hide = hide; }
        if (kind.value) { nc.kind = kind.value; nc.v1 = v1.value; if (!v2.hidden) { nc.v2 = v2.value; } }
        return nc;
      }
      ok.addEventListener("click", function () { slicerEdit(sl, { crit: current() }); panel.hidden = true; scroller.focus(); });
      df.addEventListener("click", function () { slicerEdit(sl, { crit: current(), def: current() }); panel.hidden = true; scroller.focus(); });
      rs.addEventListener("click", function () { slicerEdit(sl, { crit: sl.def ? clone(sl.def) : { c: sl.crit.c } }); panel.hidden = true; scroller.focus(); });
    }
    // Data > Add a slicer, and a slicer's own settings: its data range, the column, the title, and which charts and pivot tables it drives
    function slicerSetup(sl) {
      var isNew = !sl, b = cleanBlock();
      if (isNew) { sl = { id: ruleId(), title: "", range: S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2), crit: { c: Math.min(Math.max(state.sel.c, b.c1), b.c2) } }; }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", isNew ? "Add a slicer" : "Slicer settings"));
      var rng = input(sl.range), ti = input(sl.title || "", "Title"), colSel = el("select", "small");
      function fillCols() {
        colSel.textContent = ""; var bl = S.rangesOf(rng.value.trim().toUpperCase())[0]; if (!bl) { return; }
        for (var c = bl.c1; c <= bl.c2; c++) { var h = S.text(evaluator().cell(S.addr(bl.r1, c))), o = el("option", "", S.colName(c) + (h ? ": " + h : "")); o.value = String(c); colSel.appendChild(o); }
        colSel.value = String(sl.crit.c); if (colSel.selectedIndex < 0) { colSel.selectedIndex = 0; }
      }
      rng.addEventListener("change", fillCols); fillCols();
      panel.appendChild(field("Data range", rng)); panel.appendChild(field("Column", colSel)); panel.appendChild(field("Title", ti));
      var targets = [], tbox = el("div", "sheet-fset"), applied = {}; (sl.apply || []).forEach(function (a) { applied[a] = true; });
      (grid.charts || []).forEach(function (ch) { targets.push([ch.id, "Chart: " + (ch.title || ch.range)]); }); (grid.pivots || []).forEach(function (p) { targets.push([p.id, "Pivot table: " + p.src]); });
      var every = el("input"); every.type = "checkbox"; every.checked = !(sl.apply || []).length; tbox.appendChild(checkRow("Every chart and pivot table on this data", every));
      var tcs = targets.map(function (t) { var cb = el("input"); cb.type = "checkbox"; cb.checked = !!applied[t[0]]; tbox.appendChild(checkRow(t[1], cb)); return { id: t[0], cb: cb }; });
      panel.appendChild(el("div", "small muted", "Apply to")); panel.appendChild(tbox);
      var ok = el("button", "ghost small primary", isNew ? "Add slicer" : "Save"); ok.type = "button";
      ok.addEventListener("click", function () {
        var bl = S.rangesOf(rng.value.trim().toUpperCase())[0], col = parseInt(colSel.value, 10);
        if (!bl || bl.r2 <= bl.r1 || isNaN(col)) { state.status = "Give a block of data with a header row and a column in it."; draw(); return; }
        var n = clone(sl); n.range = S.addr(bl.r1, bl.c1) + ":" + S.addr(bl.r2, bl.c2); n.title = ti.value.trim(); if (col !== n.crit.c) { n.crit = { c: col }; delete n.def; }
        var ap = every.checked ? [] : tcs.filter(function (t) { return t.cb.checked; }).map(function (t) { return t.id; }); if (ap.length) { n.apply = ap; } else { delete n.apply; }
        if (!n.title) { delete n.title; }
        send({ t: "slicer", id: n.id, slicer: n }); panel.hidden = true; scroller.focus();
      });
      panel.appendChild(ok);
    }
    // ---- Tools > Conditional notifications: mail people when a value in a range changes (internal/sheets/notifyrules.go; Google's help 14099459) ----
    function notifyPanel(edit) {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Conditional notifications"));
      (grid.notify || []).forEach(function (r) {
        var line = el("div", "small sheet-rule", r.name + "  watches " + r.range + (r.conds && r.conds.length ? " when " + r.conds.map(function (c) { return (COND_KINDS.filter(function (k) { return k[0] === c.kind; })[0] || ["", c.kind])[1] + (c.v1 ? " " + c.v1 : ""); }).join(" and ") : "") + "  to " + ((r.to || []).concat(r.torange ? ["the addresses in " + r.torange] : [])).join(", ") + "  "), eb = el("button", "ghost small", "Edit"), rb = el("button", "ghost small", "Remove"); eb.type = rb.type = "button";
        eb.addEventListener("click", function () { notifyPanel(r); }); rb.addEventListener("click", function () { send({ t: "notify", id: r.id }); panel.hidden = true; });
        if (canEdit) { line.appendChild(eb); line.appendChild(rb); } panel.appendChild(line);
      });
      var hist = el("button", "ghost small", "View trigger history"); hist.type = "button"; hist.addEventListener("click", notifyHistory); panel.appendChild(hist);
      if (!canEdit) { return; }
      var nm = input(edit ? edit.name : "", "Rule name"), tr = input(edit ? edit.range : selRange(), "Column or range to watch, like C2:C99");
      var cond = choose([["", "No extra condition"]].concat(CRIT_KINDS.filter(function (k) { return k[0]; })), edit && edit.conds && edit.conds[0] ? edit.conds[0].kind : ""), cr = input(edit && edit.conds && edit.conds[0] ? edit.conds[0].range : "", "Cell range the condition reads, like C2:C99"), cv = input(edit && edit.conds && edit.conds[0] ? edit.conds[0].v1 || "" : "", "value"), cv2 = input(edit && edit.conds && edit.conds[0] ? edit.conds[0].v2 || "" : "", "and");
      var to = input(edit ? (edit.to || []).join(", ") : "", "Email addresses, separated by commas"), tor = input(edit ? edit.torange || "" : "", "Or a range of cells holding addresses");
      panel.appendChild(field("Rule name", nm)); panel.appendChild(field("Notify when a value changes in", tr)); panel.appendChild(field("Only if", cond)); panel.appendChild(cr); panel.appendChild(cv); panel.appendChild(cv2);
      panel.appendChild(field("Send to", to)); panel.appendChild(tor);
      function syncC() { var on = !!cond.value, one = ["empty", "nempty"].indexOf(cond.value) >= 0; cr.hidden = !on; cv.hidden = !on || one; cv2.hidden = cond.value !== "between" && cond.value !== "nbetween"; }
      cond.addEventListener("change", syncC); syncC();
      var ok = el("button", "ghost small primary", edit ? "Save rule" : "Add rule"); ok.type = "button";
      ok.addEventListener("click", function () {
        var id = edit ? edit.id : ruleId(), r = { id: id, name: nm.value.trim(), range: tr.value.trim().toUpperCase() };
        var addrs = to.value.split(/[,;\s]+/).filter(Boolean); if (addrs.length) { r.to = addrs; } if (tor.value.trim()) { r.torange = tor.value.trim().toUpperCase(); }
        if (cond.value) { var c = { range: cr.value.trim().toUpperCase(), kind: cond.value }; if (!cv.hidden && cv.value !== "") { c.v1 = cv.value; } if (!cv2.hidden && cv2.value !== "") { c.v2 = cv2.value; } r.conds = [c]; }
        if (!r.name) { say2("Name the rule."); return; }
        if (!notifyOk2(r)) { say2("Check the rule: it needs a range to watch, valid email addresses or a range of them, and condition ranges as tall as the watched range."); return; }
        send({ t: "notify", id: id, notify: r }); panel.hidden = true; scroller.focus();
      });
      panel.appendChild(ok);
    }
    function notifyOk2(r) { try { S.apply(doc, { t: "notify", id: r.id, notify: r, tab: active }); return true; } catch (_) { return false; } }
    function notifyHistory() {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Trigger history, last 30 days"));
      var rule = input("", "Filter by rule name"), st = choose([["", "Any status"], ["successful", "Successful"], ["failed", "Failed"], ["partial", "Partial"]], ""), host = el("div", "sheet-nhist");
      var row = el("div", "sheet-panel-row"); row.appendChild(rule); row.appendChild(st); panel.appendChild(row); panel.appendChild(host);
      function load() {
        host.textContent = "";
        fetch("/sheets/" + docId + "/notifications/history?rule=" + encodeURIComponent(rule.value) + "&status=" + encodeURIComponent(st.value), { credentials: "same-origin" }).then(function (r) { return r.json(); }).then(function (d) {
          if (!(d.runs || []).length) { host.appendChild(el("div", "small muted", "No notifications in the last 30 days.")); return; }
          d.runs.forEach(function (x) { host.appendChild(el("div", "small sheet-rule", new Date(x.at).toLocaleString() + "  " + x.rule + "  " + x.status + "  cells " + x.cells + "  to " + (x.recipients || []).join(", ") + (x.detail ? "  (" + x.detail + ")" : ""))); });
        }).catch(function () { host.appendChild(el("div", "small muted", "The history could not be read.")); });
      }
      rule.addEventListener("input", load); st.addEventListener("change", load); load();
    }
    // ---- timeline views: cards drawn from the rows of a block of data (internal/sheets/timelines.go; Google's help 12935277 and 12934572) ----
    var tlHost = el("div", "sheet-timelines");
    var TL_PPD = { days: 44, weeks: 16, months: 4.2, quarters: 1.4, years: 0.36, multiyear: 0.08 }, DAY_MS = 86400000, MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    function serialDate(n) { return new Date(Math.round((n - 25569) * DAY_MS)); }
    function dayOf(n) { return serialDate(n).getUTCDay(); }
    function tlDateAt(a) { var v = evaluator().cell(a); if (v.k === "n") { return Math.floor(v.n); } if (v.k === "s") { var d = S.dateSerial(v.s.trim()); return d === null ? null : Math.floor(d); } return null; }
    function tlDays(a) {
      var v = evaluator().cell(a); if (v.k === "n") { return v.n; }
      if (v.k === "s") { var m = /^(\d+):(\d{1,2}):(\d{1,2})$/.exec(v.s.trim()); if (m) { return (+m[1] * 3600 + +m[2] * 60 + +m[3]) / 86400; } var f = parseFloat(v.s); return isNaN(f) ? null : f; }
      return null;
    }
    function addWorkdays(start, n) { var d = start, left = Math.max(0, Math.ceil(n) - 1); while (left > 0) { d++; if (dayOf(d) !== 0 && dayOf(d) !== 6) { left--; } } return d; }
    function tlCards(tl) {
      var b = S.rangesOf(tl.range)[0], out = [], r, ci = function (l) { return l ? S.colIndex(l) : -1; }, cT = ci(tl.title), cS = ci(tl.start), cE = ci(tl.end), cD = ci(tl.dur), cC = ci(tl.color), cX = ci(tl.detail), cG = ci(tl.group);
      if (!b) { return out; }
      for (r = b.r1 + 1; r <= b.r2; r++) {
        var st = tlDateAt(S.addr(r, cS)); if (st === null) { continue; }
        var en = st;
        if (cE >= 0) { var e2 = tlDateAt(S.addr(r, cE)); en = e2 === null || e2 < st ? st : e2; }
        else if (cD >= 0) { var dd = tlDays(S.addr(r, cD)); if (dd !== null && dd > 0) { en = tl.nowe ? addWorkdays(st, dd) : st + Math.ceil(dd) - 1; } }
        var ca = cC >= 0 ? S.addr(r, cC) : "", cf = ca ? (grid.cells[ca] && grid.cells[ca].f) || {} : {};
        out.push({ r: r, title: S.text(evaluator().cell(S.addr(r, cT))), start: st, end: en, detail: cX >= 0 ? S.text(evaluator().cell(S.addr(r, cX))) : "", group: cG >= 0 ? S.text(evaluator().cell(S.addr(r, cG))) : "", cval: cC >= 0 ? S.text(evaluator().cell(ca)) : "", fill: cf.bg || "", ca: ca });
      }
      return out;
    }
    function tickLabel(iv, d) {
      var y = d.getUTCFullYear(), m = d.getUTCMonth();
      if (iv === "days") { return ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][d.getUTCDay()] + " " + d.getUTCDate(); }
      if (iv === "weeks") { return MONTHS[m] + " " + d.getUTCDate(); }
      if (iv === "months") { return MONTHS[m] + " " + y; }
      if (iv === "quarters") { return "Q" + (Math.floor(m / 3) + 1) + " " + y; }
      if (iv === "years") { return String(y); }
      return y + "-" + (y + 4);
    }
    function tlTicks(iv, lo, hi) {
      var out = [], d = serialDate(lo), y = d.getUTCFullYear(), m = d.getUTCMonth(), t;
      function ser(yy, mm, dd) { return Math.floor(Date.UTC(yy, mm, dd) / DAY_MS) + 25569; }
      if (iv === "days") { for (t = lo; t <= hi; t++) { out.push(t); } }
      else if (iv === "weeks") { t = lo - ((dayOf(lo) + 6) % 7); for (; t <= hi; t += 7) { out.push(t); } }
      else if (iv === "months") { for (t = ser(y, m, 1); t <= hi; m++, t = ser(y, m, 1)) { out.push(t); } }
      else if (iv === "quarters") { m = Math.floor(m / 3) * 3; for (t = ser(y, m, 1); t <= hi; m += 3, t = ser(y, m, 1)) { out.push(t); } }
      else if (iv === "years") { for (t = ser(y, 0, 1); t <= hi; y++, t = ser(y, 0, 1)) { out.push(t); } }
      else { y = Math.floor(y / 5) * 5; for (t = ser(y, 0, 1); t <= hi; y += 5, t = ser(y, 0, 1)) { out.push(t); } }
      return out;
    }
    function drawTimelines() {
      tlHost.textContent = "";
      var list = grid.timelines || [];
      if (!list.length) { return; }
      list.forEach(function (tl) {
        var box = el("figure", "sheet-timeline card"); box.dataset.id = tl.id;
        var cap = el("figcaption", "small sheet-tl-bar"), iv = tl.iv || "weeks", mode = tl.mode || "comfortable", zoom = tl.zoom || 100;
        cap.appendChild(el("strong", "", tl.name + " "));
        function edit(patch) { var n = clone(tl), k; for (k in patch) { if (patch[k] === "" || patch[k] === false || patch[k] === 0) { delete n[k]; } else { n[k] = patch[k]; } } send({ t: "tview", id: tl.id, tview: n }); }
        var ivSel = choose([["days", "Days"], ["weeks", "Weeks"], ["months", "Months"], ["quarters", "Quarters"], ["years", "Years"], ["multiyear", "Multiyear"]], iv), mdSel = choose([["comfortable", "Comfortable"], ["condensed", "Condensed"], ["collapsed", "Show cards in collapsed view"]], mode), zmSel = choose([25, 50, 75, 100, 150, 200, 300, 400].map(function (z) { return [String(z), z + "%"]; }), String(zoom));
        ivSel.setAttribute("aria-label", "Timeline interval"); mdSel.setAttribute("aria-label", "View mode"); zmSel.setAttribute("aria-label", "Zoom");
        ivSel.addEventListener("change", function () { edit({ iv: ivSel.value }); }); mdSel.addEventListener("change", function () { edit({ mode: mdSel.value }); }); zmSel.addEventListener("change", function () { edit({ zoom: +zmSel.value === 100 ? 0 : +zmSel.value }); });
        [ivSel, mdSel, zmSel].forEach(function (n) { n.disabled = !canEdit; cap.appendChild(n); cap.appendChild(document.createTextNode(" ")); });
        var today = el("button", "ghost small", "Today"), clip = el("button", "ghost small", tl.clip ? "Text overflow" : "Text clip"), st = el("button", "ghost small", "Settings"), rm = el("button", "ghost small", "Remove");
        [today, clip, st, rm].forEach(function (b) { b.type = "button"; });
        cap.appendChild(today); if (canEdit) { cap.appendChild(clip); cap.appendChild(st); cap.appendChild(rm); }
        var tdl = "/sheets/" + docId + "/timelines/" + tl.id;
        [["Download picture", "svg", "Download this timeline as a picture"], ["Download PDF", "pdf", "Download this timeline as a PDF"]].forEach(function (d) { var a = el("a", "button ghost small", d[0]); a.href = tdl + "/export/" + d[1]; a.setAttribute("download", ""); a.title = d[2]; cap.appendChild(a); });
        var pr = el("button", "ghost small", "Print"), pb = el("button", "ghost small", "Publish"); pr.type = pb.type = "button"; pr.title = "Print this timeline"; pb.title = "Share a read only link to this timeline";
        pr.addEventListener("click", function () { var f = document.createElement("iframe"); f.style.cssText = "position:fixed;width:0;height:0;border:0;right:0;bottom:0"; f.src = tdl + "/export/html"; document.body.appendChild(f); setTimeout(function () { f.remove(); }, 60000); });
        pb.addEventListener("click", function () { timelinePublish(tl, tdl); });
        cap.appendChild(pr); cap.appendChild(pb);
        clip.addEventListener("click", function () { edit({ clip: !tl.clip }); }); st.addEventListener("click", function () { timelineSetup(tl); }); rm.addEventListener("click", function () { send({ t: "tview", id: tl.id }); });
        box.appendChild(cap);
        var cards = tlCards(tl), scroll = el("div", "sheet-tl-scroll"), ppd = TL_PPD[iv] * zoom / 100;
        if (!cards.length) { scroll.appendChild(el("div", "small muted sheet-tl-empty", "No card has a start date yet. Put dates in the start column.")); box.appendChild(scroll); tlHost.appendChild(box); return; }
        var lo = Math.min.apply(null, cards.map(function (c) { return c.start; })), hi = Math.max.apply(null, cards.map(function (c) { return c.end; })), nowD = Math.floor(Date.now() / DAY_MS) + 25569;
        lo = Math.min(lo, nowD) - 3; hi = Math.max(hi, nowD) + 7;
        var width = Math.max(300, Math.round((hi - lo + 1) * ppd)), inner = el("div", "sheet-tl-inner"); inner.style.width = width + "px";
        var axis = el("div", "sheet-tl-axis");
        tlTicks(iv, lo, hi).forEach(function (t) { var tk = el("span", "sheet-tl-tick", tickLabel(iv, serialDate(t))); tk.style.left = Math.round((t - lo) * ppd) + "px"; axis.appendChild(tk); });
        inner.appendChild(axis);
        var lh = mode === "condensed" ? 24 : 34, lanes = {}, laneN = 0, pal = {}, palN = 0, colors = themeColors();
        cards.forEach(function (c) {
          var key = mode === "collapsed" ? (tl.group ? c.group : "") : (tl.group ? "g:" + c.group : "r:" + c.r);
          if (lanes[key] === undefined) { lanes[key] = laneN++; }
          c.lane = lanes[key];
          if (!c.fill) { var ck = tl.color ? c.cval : ""; if (pal[ck] === undefined) { pal[ck] = colors[palN++ % colors.length]; } c.fill = pal[ck]; }
        });
        inner.style.height = (30 + laneN * lh) + "px";
        var tdx = el("div", "sheet-tl-today"); tdx.style.left = Math.round((nowD - lo + .5) * ppd) + "px"; tdx.title = "Today"; inner.appendChild(tdx);
        cards.forEach(function (c) {
          var cd = el("button", "sheet-tl-card" + (tl.clip ? " clip" : ""), c.title || "(untitled)"); cd.type = "button";
          cd.style.left = Math.round((c.start - lo) * ppd) + "px"; cd.style.width = Math.max(10, Math.round((c.end - c.start + 1) * ppd)) + "px"; cd.style.top = (30 + c.lane * lh) + "px"; cd.style.height = (lh - 4) + "px"; cd.style.background = c.fill;
          cd.title = c.title + " (" + serialDate(c.start).toISOString().slice(0, 10) + " to " + serialDate(c.end).toISOString().slice(0, 10) + ")";
          cd.addEventListener("click", function () { if (cd.dataset.dragged) { delete cd.dataset.dragged; return; } timelineCard(tl, c); });
          if (canEdit) { cardDrag(cd, tl, c, ppd); }
          inner.appendChild(cd);
        });
        scroll.appendChild(inner); box.appendChild(scroll); tlHost.appendChild(box);
        today.addEventListener("click", function () { scroll.scrollLeft = Math.max(0, (nowD - lo) * ppd - scroll.clientWidth / 2); });
        scroll.scrollLeft = Math.max(0, (nowD - lo) * ppd - scroll.clientWidth / 2);
      });
      charts.appendChild(tlHost);
    }
    // dragging a card along the axis moves its dates by whole days, and the dates are written back into the rows
    function dateText(cell, serialN) {
      var raw = String(cell.v || "").trim(), d = serialDate(serialN), y = d.getUTCFullYear(), m = d.getUTCMonth() + 1, dd = d.getUTCDate(), p2 = function (n) { return (n < 10 ? "0" : "") + n; };
      if (/^\d{4}-\d{2}-\d{2}$/.test(raw)) { return y + "-" + p2(m) + "-" + p2(dd); }
      if (/^\d{1,2}\/\d{1,2}\/\d{4}$/.test(raw)) { return m + "/" + dd + "/" + y; }
      return String(serialN);
    }
    function cardDrag(cd, tl, c, ppd) {
      cd.addEventListener("pointerdown", function (e) {
        if (e.button !== 0) { return; }
        var x0 = e.clientX, moved = 0;
        function mv(ev) { var dx = ev.clientX - x0; moved = Math.round(dx / ppd); if (Math.abs(dx) > 4) { cd.dataset.dragged = "1"; } cd.style.transform = "translateX(" + Math.round(moved * ppd) + "px)"; }
        function up() {
          document.removeEventListener("pointermove", mv); document.removeEventListener("pointerup", up);
          cd.style.transform = "";
          if (!moved) { return; }
          var cells = [], sa = S.addr(c.r, S.colIndex(tl.start)), ea = tl.end ? S.addr(c.r, S.colIndex(tl.end)) : "";
          var sc = cellOf(sa), ec = ea ? cellOf(ea) : null;
          if (/^=/.test(sc.v || "") || (ec && /^=/.test(ec.v || ""))) { state.status = "This card's dates come from formulas, so it cannot be dragged."; draw(); return; }
          cells.push({ c: sa, v: dateText(sc, c.start + moved) });
          if (ec) { cells.push({ c: ea, v: dateText(ec, c.end + moved) }); }
          setCells(cells);
        }
        document.addEventListener("pointermove", mv); document.addEventListener("pointerup", up);
      });
    }
    function timelinePublish(tl, tdl) {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Publish " + tl.name));
      var body = el("div"); panel.appendChild(body);
      var close = el("button", "ghost small", "Close"); close.type = "button"; close.addEventListener("click", function () { panel.hidden = true; scroller.focus(); });
      function call(act, post) { return fetch(tdl + "/" + act, { method: post ? "POST" : "GET", credentials: "same-origin", headers: { Accept: "application/json" } }).then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || "failed"); } return j; }); }); }
      function show(j) {
        body.textContent = "";
        if (!j.published) {
          body.appendChild(el("p", "small", "Anyone with the link can read this timeline, with no sign in. They cannot change anything. You can stop at any time and the link stops working."));
          var go = el("button", "primary small", "Publish"); go.type = "button"; go.disabled = !j.canManage;
          go.addEventListener("click", function () { call("publish", true).then(show).catch(function (x) { body.appendChild(el("p", "small", x.message)); }); }); body.appendChild(go);
          if (!j.canManage) { body.appendChild(el("p", "small", "Only someone who can edit the sheet publishes it.")); }
          return;
        }
        var url = window.location.origin + j.path;
        body.appendChild(el("p", "small", "This timeline is published. Anyone with this link can read it."));
        var link = el("input"); link.readOnly = true; link.value = url; link.setAttribute("aria-label", "Public link"); link.style.width = "100%"; body.appendChild(link);
        var cp = el("button", "ghost small", "Copy link"); cp.type = "button"; cp.addEventListener("click", function () { link.select(); if (navigator.clipboard) { navigator.clipboard.writeText(url).catch(function () {}); } cp.textContent = "Copied"; }); body.appendChild(cp);
        var open = el("a", "button small", "Open"); open.href = url; open.target = "_blank"; open.rel = "noopener"; body.appendChild(open);
        var code = el("textarea"); code.readOnly = true; code.rows = 3; code.style.width = "100%"; code.setAttribute("aria-label", "Embed code"); code.value = '<iframe src="' + url + '" width="960" height="420" frameborder="0"></iframe>'; body.appendChild(code);
        if (j.canManage) { var stop = el("button", "ghost small", "Stop publishing"); stop.type = "button"; stop.addEventListener("click", function () { call("unpublish", true).then(show).catch(function () {}); }); body.appendChild(stop); }
      }
      call("publish", false).then(show).catch(function (x) { body.textContent = x.message; });
      panel.appendChild(close);
    }
    // a card's details: its row, with the source row to edit and a color that is written back to the sheet
    function timelineCard(tl, c) {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", c.title || "(untitled)"));
      panel.appendChild(el("div", "small", "Start " + serialDate(c.start).toISOString().slice(0, 10) + "   End " + serialDate(c.end).toISOString().slice(0, 10)));
      if (c.detail) { panel.appendChild(el("div", "small", c.detail)); }
      if (c.group) { panel.appendChild(el("div", "small muted", "Group: " + c.group)); }
      var ed = el("button", "ghost small", "Edit data"); ed.type = "button";
      ed.addEventListener("click", function () { state.sel = { r: c.r, c: S.colIndex(tl.start), r2: c.r, c2: S.colIndex(tl.start) }; scroller.scrollTop = Math.max(0, topOf(c.r) - 60); state.scrollTop = scroller.scrollTop; panel.hidden = true; draw(); scroller.focus(); });
      panel.appendChild(ed);
      if (canEdit && c.ca) {
        var look = (grid.cond && grid.cond.length && evaluator().pre) ? evaluator().pre.look(c.ca) : null;
        if (look && look.bg) { panel.appendChild(el("div", "small muted", "A conditional format sets this card's color, so it cannot be changed here.")); }
        else {
          var ci = colorIn(/^#[0-9a-f]{6}$/i.test(c.fill) ? c.fill : "#1c7ed6"); panel.appendChild(field("Card color", ci));
          ci.addEventListener("change", function () { var old = (cellOf(c.ca).f) || {}, f = {}, q; for (q in old) { f[q] = old[q]; } f.bg = ci.value; setCells([{ c: c.ca, f: f }]); });
        }
      }
    }
    function timelineSetup(tl) {
      var isNew = !tl, b = cleanBlock();
      if (isNew) {
        tl = { id: ruleId(), name: "Timeline", range: S.addr(b.r1, b.c1) + ":" + S.addr(b.r2, b.c2) };
        var heads = [], c, dateCols = [], textCol = -1;
        for (c = b.c1; c <= b.c2; c++) { heads.push(c); var first = tlDateAt(S.addr(b.r1 + 1, c)); if (first !== null) { dateCols.push(c); } else if (textCol < 0) { textCol = c; } }
        tl.title = S.colName(textCol >= 0 ? textCol : b.c1); if (dateCols.length) { tl.start = S.colName(dateCols[0]); if (dateCols.length > 1) { tl.end = S.colName(dateCols[1]); } }
      }
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", isNew ? "Insert a timeline" : "Timeline settings"));
      var rng = input(tl.range), nm = input(tl.name), sels = {}, nowe = el("input"); nowe.type = "checkbox"; nowe.checked = !tl.nowe;
      function cols() { var bl = S.rangesOf(rng.value.trim().toUpperCase())[0], o = [["", "None"]]; if (!bl) { return o; } for (var c = bl.c1; c <= bl.c2; c++) { var h = S.text(evaluator().cell(S.addr(bl.r1, c))); o.push([S.colName(c), S.colName(c) + (h ? ": " + h : "")]); } return o; }
      var wrap = el("div", "sheet-fset");
      function build() {
        wrap.textContent = ""; var o = cols();
        [["title", "Card title"], ["start", "Start date"], ["end", "End date"], ["dur", "Duration (days or hh:mm:ss, used with no end date)"], ["color", "Card color"], ["detail", "Card detail"], ["group", "Card group"]].forEach(function (f) {
          var sl = choose(o, tl[f[0]] || ""); sl.value = tl[f[0]] || ""; if (sl.selectedIndex < 0) { sl.selectedIndex = 0; } sels[f[0]] = sl; wrap.appendChild(field(f[1], sl));
        });
      }
      rng.addEventListener("change", function () { Object.keys(sels).forEach(function (k) { tl[k] = sels[k].value; }); build(); });
      build();
      panel.appendChild(field("Data range", rng)); panel.appendChild(field("Name", nm)); panel.appendChild(wrap); panel.appendChild(checkRow("Include weekends when you use a duration", nowe));
      var ok = el("button", "ghost small primary", isNew ? "OK" : "Save"); ok.type = "button";
      ok.addEventListener("click", function () {
        var bl = S.rangesOf(rng.value.trim().toUpperCase())[0], n = clone(tl), k;
        if (!bl) { state.status = "Give the block of data, header row first."; draw(); return; }
        n.range = S.addr(bl.r1, bl.c1) + ":" + S.addr(bl.r2, bl.c2); n.name = nm.value.trim() || "Timeline";
        for (k in sels) { if (sels[k].value) { n[k] = sels[k].value; } else { delete n[k]; } }
        if (!nowe.checked) { n.nowe = true; } else { delete n.nowe; }
        if (!n.start || !n.title || (!n.end && !n.dur)) { state.status = "A timeline needs a card title, a start date, and an end date or a duration."; draw(); return; }
        send({ t: "tview", id: n.id, tview: n }); panel.hidden = true; scroller.focus();
      });
      panel.appendChild(ok);
    }
    function selectAll() { state.sel = { r: 0, c: 0, r2: rowsN() - 1, c2: colsN() - 1 }; draw(); }

    // ---- small commands the toolbar and menus share ----
    function setZoom(z) {
      ZOOM = z; ROW_H = Math.round(24 * z); HEAD_W = Math.round(46 * z); lay = { g: null, view: null };
      root.style.setProperty("--zrow", ROW_H + "px"); root.style.setProperty("--zhead", HEAD_W + "px"); root.style.setProperty("--zfont", (0.85 * z) + "rem");
      draw();
    }
    function decimals(delta) {
      var a = S.addr(state.sel.r, state.sel.c), o = cellOf(a), code = (o.f && o.f.fmt) || "", n;
      if (!code) { var raw = o.v || ""; if (!/^-?\d+(\.\d+)?$/.test(raw)) { return; } n = (raw.split(".")[1] || "").length; code = n ? "0." + new Array(n + 1).join("0") : "0"; }
      var m = /0(\.(0+))?/.exec(code); if (!m) { return; }
      n = m[2] ? m[2].length : 0; n = Math.max(0, Math.min(10, n + delta));
      formatSel({ fmt: code.replace(/0(\.0+)?/, "0" + (n ? "." + new Array(n + 1).join("0") : "")) });
    }
    function insertFunction(name) {
      var s = norm(state.sel);
      if (s.r1 === s.r2 && s.c1 === s.c2) { beginEdit("=" + name + "(", true); return; }
      var rng = S.addr(s.r1, s.c1) + ":" + S.addr(s.r2, s.c2), to = S.addr(Math.min(s.r2 + 1, S.MAX_ROWS - 1), s.c1);
      setCells([{ c: to, v: "=" + name + "(" + rng + ")" }]); state.sel = { r: Math.min(s.r2 + 1, S.MAX_ROWS - 1), c: s.c1, r2: Math.min(s.r2 + 1, S.MAX_ROWS - 1), c2: s.c1 }; draw();
    }
    function insertLink() {
      if (!canEdit) { return; }
      var a = S.addr(state.sel.r, state.sel.c), o = cellOf(a), f = copyF(o.f), m = /^=HYPERLINK\("([^"]*)"(?:,\s*"([^"]*)")?\)$/i.exec(o.v || "");
      var isFormula = !!(o.v && o.v[0] === "=" && !m), url = f.hr || (m ? m[1] : "");
      var text = m ? (m[2] || m[1]) : isFormula ? "" : (o.v || "");
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Link"));
      var tIn = input(text, "Text to show"), uIn = input(url, "Paste a link, an email address, or #Sheet2"); tIn.setAttribute("aria-label", "Text to show"); uIn.setAttribute("aria-label", "Link");
      var rw = el("div", "sheet-panel-row"), ok = el("button", "ghost small primary", "Apply"), rm = el("button", "ghost small", "Remove link"), no = el("button", "ghost small", "Cancel");
      [ok, rm, no].forEach(function (b) { b.type = "button"; });
      if (!isFormula) { rw.appendChild(field("Text", tIn)); }
      rw.appendChild(field("Link", uIn)); rw.appendChild(ok); if (url) { rw.appendChild(rm); } rw.appendChild(no); panel.appendChild(rw);
      ok.addEventListener("click", function () {
        var u = normUrl(uIn.value);
        if (u === null) { state.status = "Links start with http, https or mailto, or point inside the sheet with #."; draw(); return; }
        if (!u) { removeLink(); panel.hidden = true; return; }
        state.status = ""; f.hr = u; var cell = { c: a, f: f };
        if (!isFormula) { cell.v = tIn.value || u.replace(/^mailto:/, ""); }
        setCells([cell]); panel.hidden = true; scroller.focus();
      });
      rm.addEventListener("click", function () { var v = m ? { c: a, v: m[2] || "" } : null; removeLink(); if (v) { setCells([v]); } panel.hidden = true; scroller.focus(); });
      no.addEventListener("click", function () { panel.hidden = true; scroller.focus(); });
      uIn.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); ok.click(); } });
      (isFormula ? uIn : tIn).focus();
    }
    // smart chips: a person, a date, a Hearth file; each is a cell that shows a pill and, where it can, leads somewhere
    function insertChip(kind) {
      if (!canEdit) { return; }
      var a = S.addr(state.sel.r, state.sel.c), f = copyF(cellOf(a).f);
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", kind === "person" ? "Person chip" : kind === "date" ? "Date chip" : "File chip"));
      function place(text, href, extra) { f.chip = kind; if (href) { f.hr = href; } else { delete f.hr; } var k; for (k in (extra || {})) { f[k] = extra[k]; } setCells([{ c: a, v: text, f: f }]); panel.hidden = true; scroller.focus(); }
      if (kind === "date") {
        var d = el("input"); d.type = "date"; d.setAttribute("aria-label", "Date"); d.valueAsDate = new Date();
        var go1 = el("button", "ghost small primary", "Insert"); go1.type = "button";
        go1.addEventListener("click", function () { var p = String(d.value).split("-"); if (p.length === 3) { place(+p[1] + "/" + +p[2] + "/" + p[0], "", { fmt: "mmm d, yyyy" }); } });
        var r1 = el("div", "sheet-panel-row"); r1.appendChild(field("Date", d)); r1.appendChild(go1); panel.appendChild(r1); d.focus(); return;
      }
      var q = input("", kind === "person" ? "Find a person" : "Find a file"), res = el("div", "sheet-picker-list");
      q.setAttribute("aria-label", q.placeholder); panel.appendChild(q); panel.appendChild(res); q.focus();
      function offer(title, hint, run) { var b = el("button", "ghost small", title + (hint ? "  " + hint : "")); b.type = "button"; b.addEventListener("click", run); res.appendChild(b); }
      var seq = 0;
      function look() {
        var term = q.value.trim(), my = ++seq; res.textContent = "";
        if (kind === "person") {
          if (!(cm.people || []).length && !cm.asked) { cm.asked = true; loadComments().then(look); }
          var shown = 0; (cm.people || []).forEach(function (pp) { if (shown < 20 && (!term || pp.name.toLowerCase().indexOf(term.toLowerCase()) >= 0)) { shown++; offer(pp.name, pp.email || "", function () { place(pp.name, pp.email ? "mailto:" + pp.email : "", {}); }); } });
          if (!shown && term) { offer("Use \u201C" + term + "\u201D as typed", "", function () { place(term, "", {}); }); }
          return;
        }
        if (!term) { return; }
        fetch("/search/unified?source=docs&q=" + encodeURIComponent(term), { credentials: "same-origin", headers: { "Accept": "application/json" } }).then(function (r) { return r.ok ? r.json() : { events: [] }; }).then(function (j) {
          if (my !== seq) { return; }
          var seen = 0; (j.events || []).forEach(function (ev) { (ev.groups || []).forEach(function (g) { (g.items || []).forEach(function (it) {
            if (seen >= 15 || !it.href || it.external) { return; } seen++;
            var tmp = document.createElement("div"); tmp.innerHTML = it.title; var title = tmp.textContent || it.href;
            offer(title, it.meta || "", function () { place(title, it.href, {}); });
          }); }); });
          if (!seen) { res.appendChild(el("div", "small muted", "No file found.")); }
        }).catch(function () {});
      }
      q.addEventListener("input", look); look();
    }
    function insertImage() {
      if (!canEdit) { return; }
      var url = window.prompt("Picture address (https://...)", ""); if (!url || !url.trim()) { return; }
      setCells([{ c: S.addr(state.sel.r, state.sel.c), v: '=IMAGE("' + url.trim().replace(/"/g, "%22") + '")' }]);
    }
    function insertCheckbox() { var s = selRange(); send({ t: "dv", rule: { id: ruleId(), range: s, kind: "checkbox" } }); }
    // Ctrl+Enter: what is in the active cell goes into every cell of the selection, formulas moved like a copy
    function fillRangeWithActive() {
      if (!canEdit) { return; }
      var s0 = norm(state.sel), ar = state.sel.r, ac = state.sel.c, src = cellOf(S.addr(ar, ac)), out = [];
      for (var r = s0.r1; r <= s0.r2; r++) { for (var c = s0.c1; c <= s0.c2; c++) { if (r === ar && c === ac) { continue; } var v = src.v || ""; if (v[0] === "=") { v = "=" + S.shiftFormula(v.slice(1), r - ar, c - ac); } out.push({ c: S.addr(r, c), v: v, f: copyF(src.f) }); } }
      setCells(out);
    }
    function insertStamp(kind) {
      var d = new Date(), p = function (n) { return (n < 10 ? "0" : "") + n; }, v = kind === "date" ? (d.getMonth() + 1) + "/" + d.getDate() + "/" + d.getFullYear() : kind === "both" ? (d.getMonth() + 1) + "/" + d.getDate() + "/" + d.getFullYear() + " " + d.getHours() + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds()) : d.getHours() + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
      setCells([{ c: S.addr(state.sel.r, state.sel.c), v: v }]);
    }
    function addSheetTab() { if (!canEdit) { return; } var id = tabId(); active = id; send({ t: "addtab", id: id }); }
    function toggleFormulas() { state.showF = !state.showF; state.status = state.showF ? "Showing every formula. Press Ctrl+` to show the values again." : ""; draw(); }
    function compactControls() { menubar.hidden = !menubar.hidden; ctxbar.hidden = menubar.hidden; scroller.focus(); }
    function fullScreen() { if (document.fullscreenElement) { document.exitFullscreen(); } else if (root.requestFullscreen) { root.requestFullscreen(); } }
    function jumpEdge(dr, dc, extend) {
      var r = extend ? state.sel.r2 : state.sel.r, c = extend ? state.sel.c2 : state.sel.c;
      function has(rr, cc) { return !!(cellOf(S.addr(rr, cc)).v); }
      var nr = r + dr, nc = c + dc;
      if (nr < 0 || nc < 0 || nr >= rowsN() || nc >= colsN()) { return; }
      if (has(r, c) && has(nr, nc)) { while (nr + dr >= 0 && nc + dc >= 0 && nr + dr < rowsN() && nc + dc < colsN() && has(nr + dr, nc + dc)) { nr += dr; nc += dc; } }
      else { while (nr + dr >= 0 && nc + dc >= 0 && nr + dr < rowsN() && nc + dc < colsN() && !has(nr, nc)) { nr += dr; nc += dc; } }
      go(nr - r, nc - c, extend);
    }

    // ---- the menu bar, the one icon toolbar, and the right-click menus ----
    // Every control the old button rows made is kept as a node in `pool` and reached by name; the menus and the toolbar only decide where it sits.
    var pool = {}, TIPS = {};
    function keyOf(n) {
      if (n.tagName === "BUTTON") { return n.textContent; }
      if (n.tagName === "SELECT" || n.tagName === "INPUT") { return n.getAttribute("aria-label") || ""; }
      if (n.tagName === "LABEL") { return "L:" + n.title; }
      return "";
    }
    Array.prototype.forEach.call(tools.querySelectorAll(".sheet-group-row"), function (row) {
      Array.prototype.slice.call(row.children).forEach(function (n) { var k = row.dataset.cap + "/" + keyOf(n); if (k && !pool[k]) { pool[k] = n; } });
    });
    function P(k) { var n = pool[k]; if (n && n.tagName === "BUTTON") { n.click(); } }
    function PS(k, v) { var n = pool[k]; if (n && n.tagName === "SELECT") { n.value = v; n.dispatchEvent(new Event("change")); } }
    var HC = window.HearthChrome, menubar = el("div", "hc-menubar"), ctxbar = HC.toolbar("Formatting"), finder = [];
    var kit = HC.menus({ canEdit: function () { return canEdit; } }); finder = kit.finder;
    var closeMenus = kit.close, closeCtx = kit.closeCtx, row = kit.row, sep = kit.sep, submenu = kit.sub;
    var RO = { "Data/Find": 1, "Filter/Comments": 1, "Filter/Comment": 1, "Filter/Note": 1, "Filter/History": 1, "Filter/Print setup": 1 };
    // a menu that lists what a select offers; choosing one sets the select and lets it act
    function selSub(parent, label, k, path) {
      var n = pool[k]; if (!n) { return; } MAP[k] = path + " > " + label;
      kit.selSub(parent, label, n, path, /^(Font|Size|Vertical|Wrapping|Rotation|Borders|Freeze|Sort|Groups|More charts)$/.test(n.options[0] ? n.options[0].textContent : ""));
    }
    var MAP = {};
    function K(parent, k, label, key, path) { var n = pool[k]; if (!n) { return; } MAP[k] = (MAP[k] ? MAP[k] + " | " : "") + path + " > " + (label || n.textContent) + (key ? " (" + key + ")" : ""); row(parent, label || n.textContent, key, function () { n.click(); }, RO[k], path); }
    function colorRow(parent, k, label, path) { var n = pool[k]; if (!n) { return; } MAP[k] = path + " > " + label; if (n._hcInput) { return kit.colorSub(parent, label, n._hcInput, path); } row(parent, label, "", function () { n.querySelector("input").click(); }, false, path); }
    // a control that has to stay a live control inside the menu (a color well, a list that keeps its choice)
    function ctl(parent, k, label) {
      var n = pool[k]; if (!n) { return; } MAP[k] = "Format > " + label;
      if (n.tagName === "SELECT") { kit.selSub(parent, label, n, "Format", /^(Border|Style)/i.test(n.options[0] ? n.options[0].textContent : "")); return; }
      var r = el("div", "hc-mi"), b = el("button", "", ""); b.type = "button"; b.setAttribute("role", "menuitem"); b.appendChild(el("span", "hc-mi-lead")); b.appendChild(el("span", "hc-mi-label", label));
      n.className = "hc-wellin"; b.addEventListener("mousedown", function (e) { e.preventDefault(); }); b.addEventListener("click", function () { closeMenus(); n.click(); }); r.appendChild(b); r.appendChild(n); parent.appendChild(r);
    }
    function link(parent, label, href, path) { row(parent, label, "", function () { var a = document.createElement("a"); a.href = href; document.body.appendChild(a); a.click(); a.remove(); }, true, path); }
    var head = root.parentNode && root.parentNode.querySelector(".sheet-head"), dl = [], histHref = "", archive = null, titleForm = null;
    if (head) {
      Array.prototype.forEach.call(head.querySelectorAll("a.chip"), function (a) { var t = a.textContent.trim(); if (/^Download/.test(t)) { dl.push([t.replace(/^Download /, ""), a.getAttribute("href")]); } else if (t === "History") { histHref = a.getAttribute("href"); } });
      archive = head.querySelector('form[action$="/delete"]'); titleForm = head.querySelector("form.row");
    }
    var titleIn = titleForm && titleForm.querySelector("input[name=title]");
    function fileName(label) { return label; }
    var MENUS = [
      ["File", function (p, pth) {
        link(p, "All sheets and import", "/files?kind=sheet", pth);
        if (titleIn) { row(p, "Rename", "", function () { titleIn.focus(); titleIn.select(); }, false, pth); }
        sep(p);
        submenu(p, "Download", function (sp, q) { dl.forEach(function (d) { link(sp, d[0], d[1], q); }); }, pth);
        row(p, "Print (PDF)", "Ctrl+P", printPdf, true, pth);
        K(p, "Filter/Print setup", "Print setup", "", pth);
        row(p, "Settings", "", openSettings, true, pth);
        sep(p);
        if (histHref) { link(p, "Version history", histHref, pth); }
        row(p, "Move to archive", "", function () { if (archive && window.confirm("Archive this sheet? It can be restored from the archive.")) { archive.requestSubmit(); } }, false, pth);
      }],
      ["Edit", function (p, pth) {
        row(p, "Undo", "Ctrl+Z", doUndo, false, pth); row(p, "Redo", "Ctrl+Y", doRedo, false, pth); sep(p);
        row(p, "Cut", "Ctrl+X", function () { scroller.focus(); document.execCommand("cut"); }, false, pth);
        row(p, "Copy", "Ctrl+C", function () { scroller.focus(); document.execCommand("copy"); }, true, pth);
        row(p, "Paste", "Ctrl+V", function () { pasteFromSystem("all"); }, false, pth);
        submenu(p, "Paste special", function (sp, q) {
          row(sp, "Values only", "Ctrl+Shift+V", function () { pasteFromSystem("values"); }, false, q); row(sp, "Format only", "", function () { pasteFromSystem("format"); }, false, q);
          row(sp, "Formulas only", "", function () { pasteFromSystem("formulas"); }, false, q); row(sp, "Everything except borders", "", function () { pasteFromSystem("noborders"); }, false, q);
          row(sp, "Transposed", "", function () { pasteFromSystem("transposed"); }, false, q);
          pasteMore(sp, q);
        }, pth);
        sep(p);
        row(p, "Select all", "Ctrl+A", selectAll, true, pth);
        row(p, "Delete values", "Delete", clearValues, false, pth);
        K(p, "Rows/Delete", "Delete row", "", pth); K(p, "Columns/Delete", "Delete column", "", pth); sep(p);
        K(p, "Data/Find", "Find and replace", "Ctrl+H", pth); K(p, "Data/Fill down", "Fill down", "Ctrl+D", pth); K(p, "Data/Fill right", "Fill right", "Ctrl+R", pth); K(p, "Data/Smart fill", "Smart fill", "Ctrl+E", pth);
      }],
      ["View", function (p, pth) {
        selSub(p, "Freeze", "Cells/Freeze", pth); sep(p);
        K(p, "Hide and group/Hide rows", "Hide rows", "Ctrl+Alt+9", pth); K(p, "Hide and group/Show rows", "Show rows", "Ctrl+Shift+9", pth);
        K(p, "Hide and group/Hide columns", "Hide columns", "Ctrl+Alt+0", pth); K(p, "Hide and group/Show columns", "Show columns", "Ctrl+Shift+0", pth); sep(p);
        K(p, "Hide and group/Group rows", "Group rows", "", pth); K(p, "Hide and group/Ungroup rows", "Ungroup rows", "", pth);
        K(p, "Hide and group/Group columns", "Group columns", "", pth); K(p, "Hide and group/Ungroup columns", "Ungroup columns", "", pth);
        selSub(p, "Groups", "Hide and group/Groups", pth); sep(p);
        row(p, "Gridlines", "", function () { root.classList.toggle("no-grid"); }, true, pth);
        row(p, "Formula bar", "", function () { bar.hidden = !bar.hidden; }, true, pth);
        row(p, "Show all formulas", "Ctrl+`", toggleFormulas, true, pth);
        row(p, "Compact controls", "Ctrl+Shift+F", compactControls, true, pth);
        K(p, "Filter/Comments", "Comments", "", pth); sep(p);
        submenu(p, "Zoom", function (sp, q) { [50, 75, 90, 100, 125, 150, 200].forEach(function (z) { row(sp, z + "%", "", function () { setZoom(z / 100); zoomSel.value = String(z); }, true, q); }); }, pth);
        row(p, "Full screen", "", fullScreen, true, pth);
      }],
      ["Insert", function (p, pth) {
        K(p, "Rows/Insert above", "Row above", "", pth); K(p, "Rows/Insert below", "Row below", "", pth);
        K(p, "Columns/Insert left", "Column left", "", pth); K(p, "Columns/Insert right", "Column right", "", pth);
        row(p, "Sheet", "Shift+F11", addSheetTab, false, pth); sep(p);
        submenu(p, "Chart", function (sp, q) { K(sp, "Chart the selection/Bar", "Bar chart", "", q); K(sp, "Chart the selection/Line", "Line chart", "", q); K(sp, "Chart the selection/Pie", "Pie chart", "", q); selSub(sp, "More charts", "Chart the selection/More charts", q); }, pth);
        K(p, "Filter/Pivot table", "Pivot table", "", pth);
        row(p, "Timeline", "", function () { timelineSetup(null); }, false, pth);
        submenu(p, "Function", function (sp, q) { ["SUM", "AVERAGE", "COUNT", "MAX", "MIN"].forEach(function (f) { row(sp, f, "", function () { insertFunction(f); }, false, q); }); row(sp, "More: type = in a cell", "", function () { beginEdit("=", true); }, false, q); }, pth);
        row(p, "Link", "Ctrl+K", insertLink, false, pth); row(p, "Picture in cell", "", insertImage, false, pth);
        submenu(p, "Smart chips", function (sp, q) { row(sp, "Person", "", function () { insertChip("person"); }, false, q); row(sp, "Date", "", function () { insertChip("date"); }, false, q); row(sp, "File", "", function () { insertChip("file"); }, false, q); K(sp, "Rules/Validation", "Dropdown", "", q); }, pth);
        row(p, "Checkbox", "", insertCheckbox, false, pth); K(p, "Rules/Validation", "Dropdown and other rules", "", pth); sep(p);
        K(p, "Filter/Comment", "Comment", "Ctrl+Alt+M", pth); K(p, "Filter/Note", "Note", "Shift+F2", pth); sep(p);
        row(p, "Date", "Ctrl+;", function () { insertStamp("date"); }, false, pth); row(p, "Time", "Ctrl+Shift+;", function () { insertStamp("time"); }, false, pth);
      }],
      ["Format", function (p, pth) {
        selSub(p, "Number", "Number/Number format", pth); selSub(p, "Font", "Text/Font", pth); selSub(p, "Font size", "Text/Font size", pth); sep(p);
        K(p, "Text/B", "Bold", "Ctrl+B", pth); K(p, "Text/I", "Italic", "Ctrl+I", pth); K(p, "Text/U", "Underline", "Ctrl+U", pth); K(p, "Text/S", "Strikethrough", "Alt+Shift+5", pth); sep(p);
        colorRow(p, "Color/L:Text", "Text color", pth); colorRow(p, "Color/L:Fill", "Fill color", pth); sep(p);
        submenu(p, "Align", function (sp, q) { K(sp, "Align/Left", "Left", "Ctrl+Shift+L", q); K(sp, "Align/Center", "Center", "Ctrl+Shift+E", q); K(sp, "Align/Right", "Right", "Ctrl+Shift+R", q); }, pth);
        selSub(p, "Vertical align", "Align/Vertical alignment", pth); selSub(p, "Wrapping", "Align/Text wrapping", pth); selSub(p, "Rotation", "Align/Text rotation", pth);
        K(p, "Align/Indent +", "Increase indent", "", pth); K(p, "Align/Indent -", "Decrease indent", "", pth); sep(p);
        K(p, "Cells/Merge", "Merge cells", "", pth); K(p, "Cells/Unmerge", "Unmerge cells", "", pth); sep(p);
        row(p, "Convert to table", "Ctrl+Alt+T", convertToTable, false, pth);
        submenu(p, "Table", function (sp, q) { row(sp, "Rename the table", "", renameTable, false, q); row(sp, "Banded rows on or off", "", bandTable, false, q); row(sp, "Remove the table", "", removeTable, false, q); }, pth); sep(p);
        selSub(p, "Borders", "Borders/Borders", pth); ctl(p, "Borders/Border style", "Border style"); ctl(p, "Borders/Border color", "Border color"); sep(p);
        K(p, "Rules/Format rules", "Conditional formatting", "", pth); sep(p);
        row(p, "Alternating colors", "", alternatingPanel, false, pth);
        row(p, "Theme", "", openTheme, false, pth);
        submenu(p, "Right to left", function (sp, q) { row(sp, "Sheet direction: right to left", "", toggleSheetDir, false, q); row(sp, "Cell direction: right to left", "", function () { cellDir("rtl"); }, false, q); row(sp, "Cell direction: left to right", "", function () { cellDir("ltr"); }, false, q); }, pth);
        row(p, "Tab color", "", function () { tabColorPanel(active); }, false, pth);
        row(p, "Clear formatting", "Ctrl+\\", clearFormats, false, pth);
      }],
      ["Data", function (p, pth) {
        selSub(p, "Sort range", "Data/Sort", pth); row(p, "Randomize range", "", randomizeRange, false, pth); sep(p);
        K(p, "Filter/Filter", "Create a filter", "", pth); K(p, "Filter/Filter views", "Filter views", "", pth); sep(p);
        K(p, "Filter/Pivot table", "Pivot table", "", pth); K(p, "Filter/Named ranges", "Named ranges", "", pth); K(p, "Filter/Protect", "Protect sheets and ranges", "", pth); sep(p);
        K(p, "Rules/Validation", "Data validation", "", pth); sep(p);
        submenu(p, "Data cleanup", function (sp, q) { row(sp, "Remove duplicates", "", removeDuplicatesPanel, false, q); row(sp, "Trim whitespace", "", trimWhitespace, false, q); }, pth);
        row(p, "Split text to columns", "", splitTextPanel, false, pth);
        sep(p);
        row(p, "Add a slicer", "", function () { slicerSetup(null); }, false, pth);
        row(p, "Column stats", "", columnStats, true, pth);
        row(p, "Goal seek", "", goalSeekPanel, true, pth);
        row(p, "Named functions", "", function () { openFuncs(null); }, true, pth);
      }],
      ["Tools", function (p, pth) {
        row(p, "Conditional notifications", "", function () { notifyPanel(null); }, true, pth);
        K(p, "Filter/Comment", "Comment", "Ctrl+Alt+M", pth); K(p, "Filter/Note", "Note", "Shift+F2", pth); K(p, "Filter/Comments", "Show or hide the comments", "", pth);
        K(p, "Filter/History", "History of the selected cells", "", pth); sep(p);
        row(p, "Input tools", "Ctrl+Shift+K", function () { if (window.HearthInput) { window.HearthInput.openPanel(null); } }, true, pth);
        row(p, "Close the open panel", "Esc", function () { panel.hidden = true; scroller.focus(); }, true, pth);
      }],
      ["Extensions", function (p, pth) {
        if (window.HearthScripts) {
          scripts = window.HearthScripts.attach({ docId: docId, kind: "sheet", canEdit: canEdit, getTab: function () { var t = tabById(active); return S.tabName(t || doc); }, getSelection: selRange, onFunctions: function (names, docs) { customDocs = docs || []; if (S.setCustoms(names)) { ev = null; draw(); } } });
          scripts.buildMenu(kit, p, pth); kit.sep(p);
        }
        row(p, "Ask Hearth's assistant (=AI formula)", "", function () { beginEdit('=AI("', true); }, false, pth);
        row(p, "Refresh imported data", "", function () { importsOut = {}; ev = null; draw(); }, true, pth);
      }],
      ["Help", function (p, pth) {
        row(p, "Keyboard shortcuts", "Ctrl+/", openShortcuts, true, pth);
        row(p, "Search the menus", "Alt+/", openFinder, true, pth);
      }]
    ];
    var MENUKEYS = { f: 0, e: 1, v: 2, i: 3, o: 4, d: 5, t: 6, n: 7, h: 8 };
    kit.mount(menubar, MENUS, MENUKEYS);
    var menuBtns = kit.btns, openFinder = function () { kit.openFinder(kit.findBtn); };
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && !kit.btns.some(function (x) { return x.classList.contains("on"); }) && !panel.hidden && root.isConnected && state.editing === null) { panel.hidden = true; scroller.focus(); }
    });

    // ---- the icon toolbar: flat icons, a tooltip with the shortcut, styled dropdowns (chrome.js) ----
    var tbn = {};
    function tbBtn(icon, title, run, ro, id) {
      var k = HC.split(title), b = HC.btn({ icon: icon, tip: k[0], key: k[1], run: function () { if (canEdit || ro) { run(); } } });
      if (id) { tbn[id] = b; } ctxbar.appendChild(b); return b;
    }
    function tbTxt(html, title, run) { var k = HC.split(title), b = HC.btn({ html: html, tip: k[0], key: k[1], cls: "hc-btn-txt", run: function () { if (canEdit) { run(); } } }); ctxbar.appendChild(b); return b; }
    function tsep() { ctxbar.appendChild(HC.sep()); }
    // a dropdown of actions, shown as one icon
    function actDD(icon, title, acts) {
      var dd = HC.dropdown({ icon: icon, tip: title, options: acts.map(function (a, i) { return a === "|" ? "|" : { v: i, t: a[0] }; }), onpick: function (i) { if (canEdit || acts[i][2]) { acts[i][1](); } } });
      ctxbar.appendChild(dd.el); return dd;
    }
    function selDD(icon, title, sel) { if (!sel) { return; } ctxbar.appendChild(sel); var dd = HC.adopt(sel, { icon: icon, tip: title, skipFirst: true }); sel.classList.remove("dk-compact"); return dd; }
    var zoomSel = el("select"); zoomSel.setAttribute("aria-label", "Zoom");
    [50, 75, 90, 100, 125, 150, 200].forEach(function (z) { var o = el("option", "", z + "%"); o.value = String(z); zoomSel.appendChild(o); }); zoomSel.value = "100";
    zoomSel.addEventListener("change", function () { setZoom(+zoomSel.value / 100); scroller.focus(); });
    // Ctrl+wheel and a pinch zoom the grid, not the browser's page, one menu level at a time, and the cell under the pointer stays under it
    var wheelAcc = 0;
    var ZOOM_LEVELS = [50, 75, 90, 100, 125, 150, 200];
    // zoomGridTo moves the grid to a menu level and keeps the cell under the pointer under it
    function zoomGridTo(nx, clientX, clientY) {
      var cur = Math.round(ZOOM * 100);
      if (nx === cur) { return; }
      var sr = scroller.getBoundingClientRect(), px = clientX - sr.left, py = clientY - sr.top, k = nx / cur;
      setZoom(nx / 100); zoomSel.value = String(nx); paint();
      scroller.scrollTop = Math.max(0, (scroller.scrollTop + py) * k - py); scroller.scrollLeft = Math.max(0, (scroller.scrollLeft + px) * k - px);
      state.scrollTop = scroller.scrollTop; state.scrollLeft = scroller.scrollLeft; draw();
    }
    scroller.addEventListener("wheel", function (e) {
      if (!e.ctrlKey && !e.metaKey) { return; }
      e.preventDefault();
      wheelAcc += e.deltaMode !== 0 ? e.deltaY * 50 : e.deltaY;
      if (Math.abs(wheelAcc) < 40) { return; }
      var dir = wheelAcc < 0 ? 1 : -1; wheelAcc = 0;
      var cur = Math.round(ZOOM * 100), i = ZOOM_LEVELS.indexOf(cur);
      zoomGridTo(ZOOM_LEVELS[Math.max(0, Math.min(ZOOM_LEVELS.length - 1, i + dir))], e.clientX, e.clientY);
    }, { passive: false });
    // Safari reports a trackpad pinch as gesture events (scale runs from 1 at the start of the pinch) and sends no wheel events: the grid follows the pinch one menu level at a time
    // The pinch is followed on the document once it starts on the grid, because the grid redraws its cells while it zooms and a pinch aimed at a cell that has been redrawn would otherwise stop
    var gestureBase = 1, gestureOn = false;
    scroller.addEventListener("gesturestart", function (e) { e.preventDefault(); gestureOn = true; gestureBase = ZOOM; }, { passive: false });
    document.addEventListener("gesturechange", function (e) {
      if (!gestureOn) { return; }
      e.preventDefault();
      var want = gestureBase * e.scale * 100, best = ZOOM_LEVELS[0];
      ZOOM_LEVELS.forEach(function (l) { if (Math.abs(l - want) < Math.abs(best - want)) { best = l; } });
      zoomGridTo(best, e.clientX, e.clientY);
    }, { passive: false });
    document.addEventListener("gestureend", function (e) { if (!gestureOn) { return; } gestureOn = false; e.preventDefault(); }, { passive: false });
    tbBtn("undo", "Undo (Ctrl+Z)", doUndo); tbBtn("redo", "Redo (Ctrl+Y)", doRedo); tbBtn("print", "Print (Ctrl+P)", printPdf, true);
    tbBtn("paint", "Paint format (copy the look of the selected cell, then click where it goes)", paintFormat);
    tsep(); ctxbar.appendChild(zoomSel); HC.adopt(zoomSel, { tip: "Zoom", width: "4.4rem" }); tsep();
    tbBtn("cur", "Format as currency", function () { formatSel({ fmt: "$#,##0.00" }); }); tbBtn("pct", "Format as percent", function () { formatSel({ fmt: "0.00%" }); });
    tbTxt(".0&larr;", "Decrease decimal places", function () { decimals(-1); }); tbTxt(".00&rarr;", "Increase decimal places", function () { decimals(1); });
    var fmtN = pool["Number/Number format"]; if (fmtN) { ctxbar.appendChild(fmtN); HC.adopt(fmtN, { tip: "More formats", text: function () { return "123"; }, cls: "hc-dd-fmt", skipFirst: false }); }
    tsep();
    var fontN = pool["Text/Font"], sizeN = pool["Text/Font size"];
    if (fontN) { ctxbar.appendChild(fontN); HC.adopt(fontN, { tip: "Font", width: "7.5rem", fontFace: true }); }
    if (sizeN) { ctxbar.appendChild(sizeN); ctxbar.appendChild(HC.stepper(sizeN, { tip: "Font size", start: 10 }).el); }
    tsep();
    tbBtn("bold", "Bold (Ctrl+B)", function () { formatSel({ b: "toggle" }); }, false, "b"); tbBtn("italic", "Italic (Ctrl+I)", function () { formatSel({ i: "toggle" }); }, false, "i");
    tbBtn("strike", "Strikethrough (Alt+Shift+5)", function () { formatSel({ st: "toggle" }); }, false, "st"); tbBtn("underline", "Underline (Ctrl+U)", function () { formatSel({ u: "toggle" }); }, false, "u");
    ["L:Text", "L:Fill"].forEach(function (k) {
      var l = pool["Color/" + k]; if (!l) { return; }
      var inp = l.querySelector("input"), isFill = k === "L:Fill", cw = HC.color(inp, { icon: isFill ? "fill" : "textcolor", tip: isFill ? "Fill color" : "Text color" });
      l._hcInput = inp; ctxbar.appendChild(cw);
    });
    tsep();
    selDD("borders", "Borders", pool["Borders/Borders"]);
    actDD("merge", "Merge cells", [["Merge cells", function () { P("Cells/Merge"); }], ["Unmerge cells", function () { P("Cells/Unmerge"); }]]);
    tsep();
    actDD("alignl", "Horizontal align", [["Left", function () { P("Align/Left"); }], ["Center", function () { P("Align/Center"); }], ["Right", function () { P("Align/Right"); }]]);
    selDD("valign", "Vertical align", pool["Align/Vertical alignment"]); selDD("wrap", "Text wrapping", pool["Align/Text wrapping"]); selDD("rotate", "Text rotation", pool["Align/Text rotation"]);
    tsep();
    dirBtn = tbTxt("&#8646; RTL", "Direction: flip the sheet's columns right to left", toggleSheetDir); cdirBtn = tbTxt("&para; RTL", "Cell direction: run the selected text right to left or back", function () { cellDir((cellOf(S.addr(state.sel.r, state.sel.c)).f || {}).dir === "rtl" ? "ltr" : "rtl"); });
    ctxbar.appendChild(calcBtn); tsep();
    tbBtn("link", "Insert link (Ctrl+K)", insertLink); tbBtn("comment", "Insert comment (Ctrl+Alt+M)", function () { P("Filter/Comment"); }, true);
    actDD("chart", "Insert chart", [["Bar chart", function () { P("Chart the selection/Bar"); }], ["Line chart", function () { P("Chart the selection/Line"); }], ["Pie chart", function () { P("Chart the selection/Pie"); }]].concat(Array.prototype.slice.call((pool["Chart the selection/More charts"] || { options: [] }).options, 1).map(function (o) { return [o.textContent, function () { PS("Chart the selection/More charts", o.value); }]; })));
    tbBtn("filter", "Create a filter", function () { P("Filter/Filter"); });
    actDD("sigma", "Functions", ["SUM", "AVERAGE", "COUNT", "MAX", "MIN"].map(function (f) { return [f, function () { insertFunction(f); }]; }));
    ["Text/B", "Text/I", "Text/U", "Text/S", "Text/Font", "Text/Font size", "Number/Number format", "Color/L:Text", "Color/L:Fill", "Borders/Borders", "Align/Vertical alignment", "Align/Text wrapping", "Align/Text rotation"].forEach(function (k) { MAP[k] = (MAP[k] ? MAP[k] + " | " : "") + "toolbar"; });
    MAP["Rules/Close panel"] = "Tools > Close the open panel (Esc, and the x on every panel)";
    root.hearthPool = pool; root.hearthMap = MAP;
    var peersSlot = el("span", "dk-ctxright"); peersSlot.appendChild(peersEl); ctxbar.appendChild(peersSlot);
    // font, size and number format show what the selected cell has
    function syncTools() {
      var f = cellOf(S.addr(state.sel.r, state.sel.c)).f || {};
      if (fontN && document.activeElement !== fontN) { fontN.value = f.ff || ""; if (fontN.selectedIndex < 0) { fontN.selectedIndex = 0; } }
      if (sizeN && document.activeElement !== sizeN) { sizeN.value = f.sz ? String(f.sz) : ""; if (sizeN.selectedIndex < 0) { sizeN.selectedIndex = 0; } }
      if (fmtN && document.activeElement !== fmtN) { fmtN.value = f.fmt || ""; if (fmtN.selectedIndex < 0) { fmtN.selectedIndex = 0; } }
      HC.setOn(tbn.b, f.b); HC.setOn(tbn.i, f.i); HC.setOn(tbn.u, f.u); HC.setOn(tbn.st, f.st);
    }
    var paintSrc = null;
    function paintFormat() { paintSrc = copyF(cellOf(S.addr(state.sel.r, state.sel.c)).f); state.status = "Paint format: select the cells to give this look to."; draw(); }
    function printPdf() { var a = document.createElement("a"); a.href = "/sheets/" + docId + "/export/pdf"; document.body.appendChild(a); a.click(); a.remove(); }

    // ---- right-click menus on cells, rows and columns ----
    function showCtx(e, build) { kit.context(e, build); }
    // after a right-click menu item the page has no focus owner, so undo and the arrow keys went nowhere until the grid was clicked; give the grid back its focus unless the item opened a box of its own
    document.addEventListener("click", function (e) {
      if (!root.isConnected || !e.target.closest || !e.target.closest(".hc-ctxmenu")) { return; }
      setTimeout(function () { var a = document.activeElement; if (root.isConnected && (!a || a === document.body)) { scroller.focus(); } }, 0);
    }, true);
    function clipRows(p, path) {
      row(p, "Cut", "Ctrl+X", function () { scroller.focus(); document.execCommand("cut"); }, false, path); row(p, "Copy", "Ctrl+C", function () { scroller.focus(); document.execCommand("copy"); }, true, path);
      row(p, "Paste", "Ctrl+V", function () { pasteFromSystem("all"); }, false, path);
      submenu(p, "Paste special", function (sp, q) { row(sp, "Values only", "Ctrl+Shift+V", function () { pasteFromSystem("values"); }, false, q); row(sp, "Format only", "", function () { pasteFromSystem("format"); }, false, q); row(sp, "Formulas only", "", function () { pasteFromSystem("formulas"); }, false, q); row(sp, "Transposed", "", function () { pasteFromSystem("transposed"); }, false, q); row(sp, "Everything except borders", "", function () { pasteFromSystem("noborders"); }, false, q); pasteMore(sp, q); }, path);
      sep(p);
    }
    table.addEventListener("contextmenu", function (e) {
      var th = e.target.closest && e.target.closest("th.sheet-col"), rh = e.target.closest && e.target.closest("th.sheet-row"), td = cellOf2(e.target);
      if (th) {
        var c = +th.dataset.c, s0 = norm(state.sel); if (!(s0.c1 <= c && c <= s0.c2 && s0.r1 === 0 && s0.r2 === rowsN() - 1)) { state.sel = { r: 0, c: c, r2: rowsN() - 1, c2: c }; draw(); }
        showCtx(e, function (p, pth) {
          clipRows(p, pth);
          K(p, "Columns/Insert left", "Insert column left", "", pth); K(p, "Columns/Insert right", "Insert column right", "", pth); K(p, "Columns/Delete", "Delete column", "", pth);
          row(p, "Clear column", "", clearValues, false, pth); sep(p);
          K(p, "Hide and group/Hide columns", "Hide column", "Ctrl+Alt+0", pth); K(p, "Hide and group/Show columns", "Show hidden columns", "", pth);
          K(p, "Hide and group/Group columns", "Group columns", "", pth); K(p, "Hide and group/Ungroup columns", "Ungroup columns", "", pth); sep(p);
          row(p, "Sort sheet A to Z", "", function () { PS("Data/Sort", "az"); }, false, pth); row(p, "Sort sheet Z to A", "", function () { PS("Data/Sort", "za"); }, false, pth);
        });
      } else if (rh) {
        var r = +rh.dataset.r, s1 = norm(state.sel); if (!(s1.r1 <= r && r <= s1.r2 && s1.c1 === 0 && s1.c2 === colsN() - 1)) { state.sel = { r: r, c: 0, r2: r, c2: colsN() - 1 }; draw(); }
        showCtx(e, function (p, pth) {
          clipRows(p, pth);
          K(p, "Rows/Insert above", "Insert row above", "", pth); K(p, "Rows/Insert below", "Insert row below", "", pth); K(p, "Rows/Delete", "Delete row", "", pth);
          row(p, "Clear row", "", clearValues, false, pth); sep(p);
          K(p, "Hide and group/Hide rows", "Hide row", "Ctrl+Alt+9", pth); K(p, "Hide and group/Show rows", "Show hidden rows", "", pth);
          K(p, "Hide and group/Group rows", "Group rows", "", pth); K(p, "Hide and group/Ungroup rows", "Ungroup rows", "", pth);
        });
      } else if (td) {
        var s2 = norm(state.sel); if (!(s2.r1 <= td.r && td.r <= s2.r2 && s2.c1 <= td.c && td.c <= s2.c2)) { state.sel = { r: td.r, c: td.c, r2: td.r, c2: td.c }; draw(); }
        showCtx(e, function (p, pth) {
          clipRows(p, pth);
          K(p, "Rows/Insert above", "Insert row above", "", pth); K(p, "Rows/Insert below", "Insert row below", "", pth);
          K(p, "Columns/Insert left", "Insert column left", "", pth); K(p, "Columns/Insert right", "Insert column right", "", pth);
          K(p, "Rows/Delete", "Delete row", "", pth); K(p, "Columns/Delete", "Delete column", "", pth); sep(p);
          K(p, "Filter/Comment", "Insert comment", "Ctrl+Alt+M", pth); K(p, "Filter/Note", "Insert note", "Shift+F2", pth); sep(p);
          row(p, "Insert link", "Ctrl+K", insertLink, false, pth); K(p, "Filter/Filter", "Create a filter", "", pth);
          submenu(p, "Sort range", function (sp, q) { row(sp, "A to Z", "", function () { PS("Data/Sort", "az"); }, false, q); row(sp, "Z to A", "", function () { PS("Data/Sort", "za"); }, false, q); }, pth);
          sep(p); K(p, "Rules/Validation", "Data validation", "", pth); K(p, "Rules/Format rules", "Conditional formatting", "", pth); K(p, "Filter/Protect", "Protect range", "", pth); sep(p);
          row(p, "Delete values", "Delete", clearValues, false, pth); row(p, "Clear formatting", "Ctrl+\\", clearFormats, false, pth);
        });
      }
    });
    function cellOf2(t) { return cellAt(t); }

    // ---- search the menus (Alt+/) and the shortcut list (Ctrl+/) ----
    // Google's own list (support.google.com/docs/answer/181110, Windows and Chrome OS), one row each; "Not in Hearth" rows are marked so the list never promises what is not there
    var SHORTCUTS = [
      ["Undo", "Ctrl+Z"], ["Redo", "Ctrl+Y, Ctrl+Shift+Z or F4"], ["Cut, copy, paste", "Ctrl+X, Ctrl+C, Ctrl+V"], ["Paste values only", "Ctrl+Shift+V"],
      ["Select all", "Ctrl+A or Ctrl+Shift+Space"], ["Select column, row", "Ctrl+Space, Shift+Space"], ["Find, find and replace", "Ctrl+F, Ctrl+H"], ["Fill the selection with the active cell", "Ctrl+Enter"],
      ["Fill down, right", "Ctrl+D, Ctrl+R"], ["Smart fill", "Ctrl+E"], ["Save (every change is saved as you make it)", "Ctrl+S"], ["Open a sheet", "Ctrl+O"], ["Print (PDF)", "Ctrl+P"],
      ["Show the shortcuts", "Ctrl+/"], ["Search the menus", "Alt+/"], ["Compact controls", "Ctrl+Shift+F"], ["Insert link", "Ctrl+K"], ["Open the link in the cell", "Alt+Enter"],
      ["Insert time, date, date and time", "Ctrl+Shift+;, Ctrl+;, Ctrl+Alt+Shift+;"], ["Clear formatting", "Ctrl+\\"], ["Revision history", "Ctrl+Alt+Shift+H"],
      ["Start of the row, end of the row", "Home, End"], ["Start of the sheet, end of the sheet", "Ctrl+Home, Ctrl+End"], ["To the edge of the data", "Ctrl+arrow"], ["Scroll to the active cell", "Ctrl+Backspace"], ["Page down, page up", "Page Down, Page Up"],
      ["Insert rows or columns (whole rows or columns selected)", "Ctrl+Alt+="], ["Delete rows or columns (whole rows or columns selected)", "Ctrl+Alt+-"],
      ["Hide row, column", "Ctrl+Alt+9, Ctrl+Alt+0"], ["Show row, column", "Ctrl+Shift+9, Ctrl+Shift+0"], ["Group, ungroup", "Alt+Shift+Right, Alt+Shift+Left"], ["Expand, collapse a group", "Alt+Shift+Down, Alt+Shift+Up"],
      ["New sheet", "Shift+F11"], ["Rename the sheet", "Alt+1"], ["Next sheet, previous sheet", "Alt+Down, Alt+Up"], ["Move to the sheet tabs", "Alt+Shift+K"],
      ["Bold, italic, underline", "Ctrl+B, Ctrl+I, Ctrl+U"], ["Strikethrough", "Alt+Shift+5"], ["Align center, left, right", "Ctrl+Shift+E, Ctrl+Shift+L, Ctrl+Shift+R"],
      ["Top, right, bottom, left border", "Alt+Shift+1, 2, 3, 4"], ["Remove borders", "Alt+Shift+6"], ["Outer border", "Alt+Shift+7 or Ctrl+Shift+7"],
      ["Format as decimal, time, date, currency, percent, exponent", "Ctrl+Shift+1 to 6"], ["Insert or edit a note", "Shift+F2"], ["Insert or edit a comment", "Ctrl+Alt+M"],
      ["Open a menu", "Alt+F, E, V, I, O, D, T, N, H"], ["Filter drop-down of the cell", "Ctrl+Alt+R"], ["Sheet menu of the active tab", "Alt+Shift+S"], ["Move focus to the toolbar", "Ctrl+Alt+. or Ctrl+Alt+,"], ["Open the comments", "Ctrl+Alt+Shift+A"], ["Context menu", "Ctrl+Shift+\\ or Shift+F10"],
      ["Show all formulas", "Ctrl+`"], ["Array formula (while typing)", "Ctrl+Shift+Enter"], ["Absolute or relative reference (while typing)", "F4"], ["Open, fold the formula bar (while typing)", "Ctrl+Down, Ctrl+Up"], ["New line in the cell (while typing)", "Alt+Enter"], ["Convert the range to a table", "Ctrl+Alt+T"], ["Edit the cell", "F2"], ["Input tools on or off", "Ctrl+Shift+K"],
      ["Read the column, read the row aloud", "Ctrl+Alt+Shift+C, Ctrl+Alt+Shift+R"], ["Say the sum of the selection", "Alt+Shift+Q"], ["Screen reader note", "Ctrl+Alt+Z"]];
    function openShortcuts() {
      panel.textContent = ""; panel.hidden = false; panel.appendChild(el("strong", "", "Keyboard shortcuts"));
      var t = el("table", "sheet-keys"), keyBox = el("div", "sheet-keys-box"); SHORTCUTS.forEach(function (s) { var tr = el("tr"); tr.appendChild(el("td", "", s[0])); tr.appendChild(el("td", "sheet-keycap", s[1])); t.appendChild(tr); }); keyBox.appendChild(t); panel.appendChild(keyBox);
    }

    // ---- put the pieces on the page ----
    if (head) {
      var hist = HC.iconLink("history", "Version history", histHref || "/documents/" + docId + "/history");
      HC.header(head, { home: { href: "/files?kind=sheet", tip: "All sheets" }, form: titleForm, input: titleIn, title: (head.querySelector("h1") || {}).textContent, right: [hist], share: { href: "/documents/" + docId, tip: "Share, comments and people" } });
    }
    root.appendChild(live); root.appendChild(linkCard);
    table.addEventListener("click", function (e) {
      var a = e.target.closest && e.target.closest("a.sheet-a"); if (!a) { return; }
      var h = a.getAttribute("href") || "";
      if (h.charAt(0) === "#") { e.preventDefault(); gotoLink(h); } else if (!(e.ctrlKey || e.metaKey)) { e.preventDefault(); }
    });
    var holder = el("div", "sheet-chrome hc-chrome"); holder.appendChild(menubar); holder.appendChild(ctxbar); HC.fit(ctxbar);
    root.insertBefore(holder, tools); root.removeChild(tools);
    document.addEventListener("mouseup", function (e) {
      if (!paintSrc || !root.isConnected || !(e.target.closest && e.target.closest(".sheet-grid"))) { return; }
      var f = paintSrc; paintSrc = null; setCells(selCells().map(function (a) { return { c: a, f: copyF(f) }; })); state.status = ""; draw();
    });
    if (!canEdit) { Array.prototype.forEach.call(ctxbar.querySelectorAll("select, input"), function (n) { if (n.getAttribute("data-always") === null) { n.disabled = true; } }); }

    // ---- the other people ----
    var lastPing = 0;
    function ping() { var n = Date.now(); if (n - lastPing > 700 && session) { lastPing = n; session.ping(); } }

    // ---- the session ----
    S.loadEngine(draw); // the Go formula engine, in the page; the sheet answers with the built in one until it arrives
    var adapter = {
      replay: true, keep: true, // edits made with no link are kept in this browser, come back after a reload, and go up in order when the link returns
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
      lost: function () { window.location.reload(); },
      // the sheet always says whether what was typed has reached the server; with no link the edits wait on this device and go up when it returns
      net: function (st, n) {
        var was = state.netOff; state.netOff = st === "offline";
        if (st === "offline") { state.offlineSeen = true; state.status = "Offline. " + (n ? n + " edit" + (n === 1 ? " is" : "s are") + " kept on this device and sync when you are back." : "Edits you make are kept on this device and sync when you are back."); }
        else if (st === "syncing") { state.status = state.offlineSeen ? "Back online. Syncing " + n + " edit" + (n === 1 ? "" : "s") + "." : "Saving..."; }
        else if (state.offlineSeen) { state.offlineSeen = false; state.status = "Back online. Everything is synced."; }
        else if (was || state.status === "Saving...") { state.status = "All changes saved"; setTimeout(function () { if (state.status === "All changes saved") { state.status = ""; draw(); } }, 2500); }
        draw();
      }
    });
    session.start().then(function () { draw(); scroller.focus(); }).catch(function (e) { state.status = "Could not open the sheet: " + e.message; draw(); });
    draw();
  }

  function scan() { var root = document.querySelector("[data-sheet]"); if (root) { init(root); } }
  document.addEventListener("hearth:load", scan);
  window.addEventListener("load", scan);
  scan();
})();
