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
    var state = { sel: { r: 0, c: 0, r2: 0, c2: 0 }, peers: [], me: "", editing: null, scrollTop: 0, dragging: false, ev: null, status: "" };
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

    // ---- drawing ----
    var pending = false;
    function draw() { if (pending) { return; } pending = true; requestAnimationFrame(function () { pending = false; paint(); }); }
    function paint() {
      ev = null;
      drawTabs();
      var h = scroller.clientHeight || 480;
      var first = Math.max(0, Math.floor(state.scrollTop / ROW_H) - 6), last = Math.min(rowsN() - 1, first + Math.ceil(h / ROW_H) + 12);
      spacer.style.height = (rowsN() * ROW_H + ROW_H) + "px";
      table.style.transform = "translateY(" + (first * ROW_H) + "px)";
      var s = norm(state.sel);
      var peerCells = {};
      state.peers.forEach(function (p) { if (p.id !== state.me && p.cell) { peerCells[p.cell] = p; } });
      var head = el("tr", "sheet-head");
      var corner = el("th", "sheet-corner"); head.appendChild(corner);
      for (var c = 0; c < colsN(); c++) {
        var th = el("th", "sheet-col" + (c >= s.c1 && c <= s.c2 ? " on" : ""), S.colName(c));
        th.style.minWidth = th.style.width = colW(c) + "px"; th.dataset.c = c;
        var grip = el("span", "sheet-grip"); grip.dataset.grip = c; th.appendChild(grip);
        head.appendChild(th);
      }
      var thead = el("thead"); thead.appendChild(head);
      var tbody = el("tbody");
      var wa = [];
      for (var wr = first; wr <= last; wr++) { for (var wc = 0; wc < colsN(); wc++) { wa.push(S.addr(wr, wc)); } }
      evaluator().warm(wa); // the Go engine works out the drawn cells in one go
      for (var r = first; r <= last; r++) {
        var tr = el("tr"); tr.style.height = ROW_H + "px";
        var rh = el("th", "sheet-row" + (r >= s.r1 && r <= s.r2 ? " on" : ""), String(r + 1)); rh.dataset.r = r; tr.appendChild(rh);
        for (var cc = 0; cc < colsN(); cc++) {
          var a = S.addr(r, cc), cell = grid.cells[a], td = el("td", "sheet-cell");
          td.dataset.r = r; td.dataset.c = cc;
          var f = cell && cell.f;
          var sv = null; // a cell an array formula filled
          if (!(cell && cell.v) && evaluator().pre && evaluator().pre.any() && evaluator().pre.get(a)) { sv = evaluator().cell(a); }
          if ((cell && cell.v) || sv) {
            var v = sv || evaluator().cell(a);
            td.textContent = S.display(v, f);
            if (v.k === "n") { td.classList.add("num"); }
            if (v.k === "e") { td.classList.add("err"); }
          }
          if (f) {
            if (f.b) { td.style.fontWeight = "700"; }
            if (f.i) { td.style.fontStyle = "italic"; }
            if (f.u) { td.style.textDecoration = "underline"; }
            if (f.bg) { td.style.background = f.bg; }
            if (f.fg) { td.style.color = f.fg; }
            if (f.al) { td.style.textAlign = f.al === "c" ? "center" : f.al === "r" ? "right" : "left"; }
          }
          if (r >= s.r1 && r <= s.r2 && cc >= s.c1 && cc <= s.c2) { td.classList.add("in"); if (r === state.sel.r && cc === state.sel.c) { td.classList.add("cur"); } }
          var pc = peerCells[a];
          if (pc) { td.style.outline = "2px solid " + pc.color; td.title = pc.name; }
          td.style.minWidth = td.style.width = colW(cc) + "px";
          tr.appendChild(td);
        }
        tbody.appendChild(tr);
      }
      table.textContent = "";
      table.appendChild(thead); table.appendChild(tbody);
      var cur = cellOf(S.addr(state.sel.r, state.sel.c));
      cellBox.value = S.addr(state.sel.r, state.sel.c);
      if (!state.editing) { fx.value = cur.v || ""; }
      statusEl.textContent = state.status;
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
      if ((cellOf(a).v || "") !== v) { setCells([{ c: a, v: v }]); }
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
      var r = Math.max(0, Math.min(rowsN() - 1, (extend ? state.sel.r2 : state.sel.r) + dr));
      var c = Math.max(0, Math.min(colsN() - 1, (extend ? state.sel.c2 : state.sel.c) + dc));
      if (extend) { state.sel.r2 = r; state.sel.c2 = c; } else { state.sel = { r: r, c: c, r2: r, c2: c }; }
      var top = r * ROW_H, h = scroller.clientHeight - ROW_H * 2;
      if (top < scroller.scrollTop) { scroller.scrollTop = top; } else if (top > scroller.scrollTop + h) { scroller.scrollTop = top - h; }
      ping(); draw();
    }

    // ---- mouse ----
    function cellAt(t) { var td = t.closest && t.closest("td.sheet-cell"); return td ? { r: +td.dataset.r, c: +td.dataset.c } : null; }
    table.addEventListener("mousedown", function (e) {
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
    table.addEventListener("dblclick", function (e) { if (cellAt(e.target)) { beginEdit("", false); } });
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
        case "Delete": case "Backspace": e.preventDefault(); setCells(selCells().filter(function (a) { return cellOf(a).v; }).map(function (a) { return { c: a, v: "" }; })); return;
        case "Home": e.preventDefault(); go(0, -state.sel.c); return;
      }
      if (mod && (e.key === "b" || e.key === "i" || e.key === "u")) { e.preventDefault(); formatSel(e.key === "b" ? { b: "toggle" } : e.key === "i" ? { i: "toggle" } : { u: "toggle" }); return; }
      if (!mod && !e.altKey && e.key.length === 1 && canEdit) { e.preventDefault(); beginEdit(e.key, true); }
    });
    scroller.addEventListener("copy", function (e) {
      var s = norm(state.sel), lines = [];
      for (var r = s.r1; r <= s.r2; r++) { var row = []; for (var c = s.c1; c <= s.c2; c++) { row.push(S.display(evaluator().cell(S.addr(r, c)), cellOf(S.addr(r, c)).f)); } lines.push(row.join("\t")); }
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
    group("Align");
    btn("Left", "Align left", function () { formatSel({ al: "l" }); });
    btn("Center", "Center", function () { formatSel({ al: "c" }); });
    btn("Right", "Align right", function () { formatSel({ al: "r" }); });
    group("Number");
    var fmtSel = el("select", "small"); fmtSel.setAttribute("aria-label", "Number format");
    [["", "Automatic"], ["0", "1235"], ["0.00", "1234.50"], ["#,##0", "1,235"], ["#,##0.00", "1,234.50"], ["0%", "12%"], ["0.00%", "12.35%"], ["$#,##0.00", "$1,234.50"]].forEach(function (o) { var op = el("option", "", o[1]); op.value = o[0]; fmtSel.appendChild(op); });
    fmtSel.addEventListener("change", function () { formatSel({ fmt: fmtSel.value }); scroller.focus(); });
    cur.appendChild(fmtSel);
    function colorPick(label, key) {
      var l = el("label", "small sheet-color", label), i = el("input"); i.type = "color"; i.value = key === "bg" ? "#fff3bf" : "#c92a2a";
      i.addEventListener("change", function () { var o = {}; o[key] = i.value; formatSel(o); });
      l.appendChild(i); cur.appendChild(l);
    }
    group("Color");
    colorPick("Fill", "bg"); colorPick("Text", "fg");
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
