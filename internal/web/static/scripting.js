// Scripts and add-ons for Sheets and Documents: the editor (Extensions > Scripts), runs, permissions, and what a script shows (messages, dialogs,
// menus and sandboxed panels). The page only asks the server to run a function; everything a script does happens there, as the person.
(function () {
  "use strict";
  function el(tag, cls, text) { var n = document.createElement(tag); if (cls) { n.className = cls; } if (text !== undefined) { n.textContent = text; } return n; }
  function btn(label, cls, fn) { var b = el("button", cls || "ghost small", label); b.type = "button"; if (fn) { b.addEventListener("click", fn); } return b; }
  function api(method, url, body) {
    var o = { method: method, credentials: "same-origin", headers: { "Accept": "application/json" } };
    if (body !== undefined) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body); }
    return fetch(url, o).then(function (r) { return r.json().catch(function () { return {}; }).then(function (j) { return { status: r.status, json: j }; }); });
  }
  var SCOPE_ORDER = ["doc.read", "doc.write", "records.read", "records.write", "fetch", "ui"];
  var REFERENCE = [
    ["Sheets", "Sheets.active() is the open sheet. getSheets(), getSheetByName(n), getActiveSheet(), insertSheet(n), deleteSheet(s), getActiveRange()."],
    ["Sheet", "getName, setName, getRange(\"A1:B2\") or getRange(row, col, rows, cols), getDataRange, getLastRow, getLastColumn, appendRow(values), insertRowsBefore/After, deleteRows, insertColumnsBefore/After, deleteColumns, setFrozenRows, setFrozenColumns, clear."],
    ["Range", "getValues, getValue, getDisplayValues, getFormulas, setValues, setValue, setFormula, setFormulas, setNote, clear, clearContent, clearFormat, setBackground, setFontColor, setFontWeight, setFontStyle, setFontSize, setFontFamily, setNumberFormat, setHorizontalAlignment, setVerticalAlignment, setWrap, setLink, merge, breakApart, sort({column, ascending}), offset."],
    ["Docs", "Docs.active() (also DocumentApp.getActiveDocument()) is the open document: getBody(), getText(), getSelection(), getCursor(), append(text), replace(find, with, all). The body has getParagraphs, getTables, getLists, appendParagraph(text), insertParagraph(index, text), appendListItem(text, numbered), appendTable(rows), appendHorizontalRule, replaceText(regex, text), findText(regex), clear. A paragraph has getText, setText, setHeading(DocumentApp.ParagraphHeading.HEADING1), editAsText(); text has setBold, setItalic, setUnderline, setStrikethrough and setLinkUrl, for the whole paragraph or (start, endInclusive, on). A table has getRow, getCell, appendTableRow(values), removeRow; a cell has getText and setText."],
    ["UI", "UI.alert(text), UI.toast(text), UI.dialog({title, fields, submit}), UI.html({title, html, sidebar}), UI.menu(name).item(label, fn).separator().add()."],
    ["Utilities", "formatDate, base64Encode, base64Decode, sha256, uuid, parseCsv, formatCsv, sleep."],
    ["Hearth", "Hearth.tasks.list({status, limit}), Hearth.tasks.create({title, body}), Hearth.documents.list({kind, limit}), Hearth.me(). They see what you can see and change what you can change."],
    ["Fetch", "Fetch.get(url) and Fetch.post(url, body, {contentType, headers}) return {body, type} for a web address on a host you allowed in Script permissions. An object body is sent as JSON; Authorization and your own X- headers are allowed, Cookie is not. A run makes at most 100 web calls."],
    ["Others", "Session.user(), Storage.get/set/delete/keys, console.log, Logger.log."],
  ];


  // ---- the code box: colors for what is being read, and suggestions as you type ----
  // The server sends the catalogue of what a script can call (api.json: each object, its methods, what they return), so the suggestions are always the real API.
  var hlEsc = { "&": "&amp;", "<": "&lt;", ">": "&gt;" };
  function hlHTML(src, words) {
    var out = "", i = 0, n = src.length, prev = "", m;
    function span(c, s) { return '<span class="hs-' + c + '">' + s.replace(/[&<>]/g, function (x) { return hlEsc[x]; }) + "</span>"; }
    function plain(s) { return s.replace(/[&<>]/g, function (x) { return hlEsc[x]; }); }
    while (i < n) {
      var c = src.charAt(i), rest = src.slice(i);
      if (c === "/" && src.charAt(i + 1) === "/") { m = /^\/\/[^\n]*/.exec(rest); out += span("c", m[0]); i += m[0].length; continue; }
      if (c === "/" && src.charAt(i + 1) === "*") { m = /^\/\*[\s\S]*?(\*\/|$)/.exec(rest); out += span(/^\/\*\*/.test(m[0]) ? "d" : "c", m[0]); i += m[0].length; continue; }
      if (c === '"' || c === "'") { m = (c === '"' ? /^"(?:[^"\\\n]|\\.)*("|$)/ : /^'(?:[^'\\\n]|\\.)*('|$)/).exec(rest); out += span("s", m[0]); i += m[0].length; prev = "s"; continue; }
      if (c === "`") { m = /^`(?:[^`\\]|\\[\s\S])*(`|$)/.exec(rest); out += span("s", m[0]); i += m[0].length; prev = "s"; continue; }
      if (c === "/" && (prev === "" || /[(,=:[!&|?{};+\-*%<>~^]$/.test(prev)) && (m = /^\/(?:[^\/\\\n\[]|\\.|\[(?:[^\]\\\n]|\\.)*\])+\/[a-z]*/.exec(rest))) { out += span("r", m[0]); i += m[0].length; prev = "s"; continue; }
      if (/[0-9]/.test(c) || (c === "." && /[0-9]/.test(src.charAt(i + 1)) && !/[\w)\]]$/.test(prev))) { m = /^(0[xX][0-9a-fA-F]+|\d[\d_]*\.?\d*(?:[eE][+-]?\d+)?|\.\d+)/.exec(rest); out += span("n", m[0]); i += m[0].length; prev = "n"; continue; }
      if (/[A-Za-z_$]/.test(c)) {
        m = /^[A-Za-z_$][\w$]*/.exec(rest); var w = m[0], cls = "";
        if (words.kw[w]) { cls = "k"; } else if (words.api[w]) { cls = "a"; } else if (words.def[w] && /function\s*$/.test(src.slice(Math.max(0, i - 20), i))) { cls = "f"; }
        out += cls ? span(cls, w) : plain(w); i += w.length; prev = w; continue;
      }
      out += plain(c); if (!/\s/.test(c)) { prev = c; } i++;
    }
    return out;
  }
  function hlWords(api, files) {
    var kw = {}, ap = {}, def = {};
    ((api && api.keywords) || []).forEach(function (k) { kw[k] = true; });
    ((api && api.globals) || []).forEach(function (g) { ap[g.n] = true; });
    ((api && api.builtins) || []).forEach(function (g) { ap[g] = true; });
    var re = /^\s*(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/gm, mm;
    (files || []).forEach(function (f) { re.lastIndex = 0; while ((mm = re.exec(f.code))) { def[mm[1]] = true; } });
    return { kw: kw, api: ap, def: def };
  }

  // What the cursor is after: the type of the thing before the last dot, so the list shows the methods that thing really has.
  function typeOfChain(expr, api, files, depth) {
    expr = expr.trim();
    if (!api || depth > 4) { return ""; }
    var types = api.types, cur = "", rest = expr, m = /^([A-Za-z_$][\w$]*)/.exec(rest);
    if (!m) { return ""; }
    var name = m[1]; rest = rest.slice(name.length);
    var g = (api.globals || []).filter(function (x) { return x.n === name; })[0];
    if (g) { cur = g.type; }
    else {
      // a variable the code set from a chain: var sheet = Sheets.active().getActiveSheet();
      var src = (files || []).map(function (f) { return f.code; }).join("\n"), re = new RegExp("(?:var|let|const)\\s+" + name.replace(/\$/g, "\\$") + "\\s*=\\s*([^;\\n]+)"), vm = re.exec(src);
      if (!vm) { return ""; }
      cur = typeOfChain(vm[1], api, files, (depth || 0) + 1);
    }
    while (cur && rest) {
      rest = rest.replace(/^\s+/, "");
      var pm = /^\.\s*([A-Za-z_$][\w$]*)/.exec(rest); if (!pm) { break; }
      rest = rest.slice(pm[0].length);
      var depthN = 0, j = 0;
      if (rest.charAt(0) === "(") { for (j = 0; j < rest.length; j++) { if (rest.charAt(j) === "(") { depthN++; } else if (rest.charAt(j) === ")") { depthN--; if (depthN === 0) { j++; break; } } } if (depthN !== 0) { return ""; } rest = rest.slice(j); }
      var mem = ((types[cur] || []).filter(function (x) { return x.n === pm[1]; })[0]);
      if (!mem || !mem.ret) { return ""; }
      cur = mem.ret.replace(/\[\]$/, "");
      while (/^\s*\[[^\]]*\]/.test(rest)) { rest = rest.replace(/^\s*\[[^\]]*\]/, ""); }
    }
    return rest.trim() ? "" : cur;
  }

  // suggest(textBeforeCursor) -> {from: how many characters the typed word is, items: [{n, sig, doc, kind}]}
  function suggest(before, api, files, force) {
    if (!api) { return null; }
    var m = /([A-Za-z_$][\w$]*)?$/.exec(before), word = m ? m[1] || "" : "", head = before.slice(0, before.length - word.length);
    var items = [], seen = {};
    function add(n, sig, doc, kind) { if (!seen[n] && n.toLowerCase().indexOf(word.toLowerCase()) === 0 && n !== word) { seen[n] = true; items.push({ n: n, sig: sig || n, doc: doc || "", kind: kind }); } }
    if (/\.\s*$/.test(head)) {
      var expr = head.replace(/\.\s*$/, ""), cm = /((?:[A-Za-z_$][\w$]*)(?:\s*\([^()]*\))?(?:\s*\[[^\]]*\])*(?:\s*\.\s*[A-Za-z_$][\w$]*(?:\s*\([^()]*\))?(?:\s*\[[^\]]*\])*)*)$/.exec(expr);
      var ty = cm ? typeOfChain(cm[1], api, files, 0) : "";
      if (ty && api.types[ty]) { api.types[ty].forEach(function (x) { add(x.n, x.sig, x.doc, "method"); }); }
      else if (/^[A-Za-z_$]/.test(word) || force) {
        // a type we cannot work out: offer every method a script has, so a typo is not a dead end
        (api.union || ["Spreadsheet", "Sheet", "Range", "Menu"]).forEach(function (t) { (api.types[t] || []).forEach(function (x) { add(x.n, x.sig, x.doc, "method"); }); });
      }
    } else if (word || force) {
      (api.globals || []).forEach(function (g) { add(g.n, g.n, g.doc, "api"); });
      (api.builtins || []).forEach(function (b) { add(b, b, "", "api"); });
      var fre = /^\s*(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(([^)]*)\)/gm, mm;
      (files || []).forEach(function (f) { fre.lastIndex = 0; while ((mm = fre.exec(f.code))) { add(mm[1], mm[1] + "(" + mm[2] + ")", "A function in this project.", "fn"); } });
      (api.keywords || []).forEach(function (k) { add(k, k, "", "kw"); });
      var wre = /[A-Za-z_$][\w$]{2,}/g, src = (files || []).map(function (f) { return f.code; }).join("\n"), wm, cnt = 0;
      while ((wm = wre.exec(src)) && cnt < 400) { cnt++; add(wm[0], wm[0], "", "word"); }
    }
    if (!items.length) { return null; }
    items.sort(function (a, b) { var o = { method: 0, fn: 1, api: 2, kw: 3, word: 4 }; return (o[a.kind] - o[b.kind]) || (a.n < b.n ? -1 : 1); });
    return { from: word.length, items: items.slice(0, 12) };
  }

  var kitCache = null;
  function overlay() { var o = el("div", "hs-overlay"); document.body.appendChild(o); return o; }
  function modal(title, body, buttons, wide) {
    var o = overlay(), box = el("div", "hs-modal" + (wide ? " hs-wide" : "")); o.appendChild(box);
    box.setAttribute("role", "dialog"); box.setAttribute("aria-label", title);
    if (title) { box.appendChild(el("strong", "hs-title", title)); }
    box.appendChild(body);
    var row = el("div", "hs-buttons"); box.appendChild(row);
    var api2 = { close: function () { o.remove(); document.removeEventListener("keydown", esc); }, box: box, row: row };
    function esc(e) { if (e.key === "Escape") { api2.close(); } }
    document.addEventListener("keydown", esc);
    (buttons || []).forEach(function (b) { row.appendChild(btn(b[0], b[2] ? "ghost small primary" : "ghost small", function () { if (b[1]() !== false) { api2.close(); } })); });
    var first = box.querySelector("input,select,textarea,button.primary"); if (first) { setTimeout(function () { first.focus(); }, 0); }
    return api2;
  }

  HS_attach.scopeText = null;
  function HS_attach(o) {
    var docId = o.docId, canEdit = !!o.canEdit, state = null, drawer = null, started = false, ctl = { menus: [], listeners: [] };

    function load() {
      return api("GET", "/scripts/" + docId).then(function (r) { if (r.status === 200) { state = r.json; } return state; });
    }
    function toast(text) {
      var t = el("div", "hs-toast", text); document.body.appendChild(t);
      setTimeout(function () { t.classList.add("hs-out"); setTimeout(function () { t.remove(); }, 400); }, 3500);
    }
    function scopeLabel(sc) { return (state && state.scopeText && state.scopeText[sc]) || sc; }

    // which scopes the code seems to use, so the prompt asks once for what the script needs and the person can untick any of it
    function likelyScopes() {
      var src = ((state && state.files) || []).map(function (f) { return f.code; }).join("\n"), out = {};
      if (/\b(Sheets|SpreadsheetApp|Docs|DocumentApp)\b/.test(src)) { out["doc.read"] = true; }
      if (/\.(set[A-Z]\w*|append\w*|insert\w*|delete\w*|clear\w*|merge|breakApart|sort|replace)\s*\(/.test(src)) { out["doc.write"] = true; }
      if (/\bUI\./.test(src)) { out.ui = true; }
      if (/\bHearth\./.test(src)) { out["records.read"] = true; }
      if (/\bHearth\.tasks\.create/.test(src)) { out["records.write"] = true; }
      if (/\bFetch\./.test(src)) { out.fetch = true; }
      return out;
    }

    // ---- permissions: the person says what the script may do, and can take it back ----
    function askScopes(need) {
      return new Promise(function (resolve) {
        var body = el("div", "hs-perm"), checks = {};
        body.appendChild(el("p", "small", need ? "This script needs your permission to go on. It runs as you, so it can only do what you can do." : "What this script may do for you. It runs as you, so it can only do what you can do."));
        var have = {}; ((state && state.granted) || []).forEach(function (s) { have[s] = true; });
        var likely = likelyScopes();
        SCOPE_ORDER.forEach(function (sc) {
          var lab = el("label", "hs-scope"), cb = document.createElement("input"); cb.type = "checkbox"; cb.checked = !!have[sc] || sc === need || !!likely[sc]; checks[sc] = cb;
          lab.appendChild(cb); lab.appendChild(el("span", "", scopeLabel(sc)));
          if (sc === need) { lab.classList.add("hs-need"); }
          body.appendChild(lab);
        });
        var hostBox = document.createElement("input"); hostBox.type = "text"; hostBox.placeholder = "Web hosts it may call, like api.example.com"; hostBox.value = ((state && state.hosts) || []).join(", "); hostBox.setAttribute("aria-label", "Web hosts the script may call");
        body.appendChild(hostBox);
        var m = modal("Script permissions", body, [
          ["Cancel", function () { resolve(false); }],
          ["Allow", function () {
            var want = SCOPE_ORDER.filter(function (s) { return checks[s].checked; });
            var hosts = hostBox.value.split(",").map(function (x) { return x.trim(); }).filter(Boolean);
            api("POST", "/scripts/" + docId + "/grants", { scopes: want, hosts: hosts }).then(function (r) { if (state) { state.granted = (r.json && r.json.granted) || want; state.hosts = hosts; } resolve(r.status === 200); });
          }, true],
        ]);
        var close = m.close; m.close = function () { close(); };
      });
    }

    // ---- running ----
    function run(fn, args, source, addon) {
      return api("POST", "/scripts/" + docId + "/run", { function: fn, args: args || [], source: source || "editor", tab: o.getTab ? o.getTab() : "", selection: o.getSelection ? o.getSelection() : "", addon: addon || "" }).then(function (r) {
        if (r.status !== 200) { return { error: { kind: "error", message: (r.json && r.json.error) || "The script could not run." }, logs: [], ui: [] }; }
        var out = r.json;
        if (out.error && out.error.kind === "permission" && out.error.need && addon) {
          modal("Add-on permission", el("p", "", "This add-on was installed without permission to: " + scopeLabel(out.error.need).toLowerCase() + ". Remove it and install it again from Extensions, Add-ons to change what it may do."), [["OK", function () {}, true]]);
          return out;
        }
        if (out.error && out.error.kind === "permission" && out.error.need && (source || "editor") !== "open" && (source || "editor") !== "edit") {
          return askScopes(out.error.need).then(function (ok) { return ok ? run(fn, args, source) : out; });
        }
        return out;
      }).then(function (out) { handleUI(out); ctl.listeners.forEach(function (f) { f("run", out); }); return out; });
    }
    ctl.run = run;

    // ---- what a script shows ----
    function handleUI(out) {
      (out.ui || []).forEach(function (u) {
        if (u.type === "toast") { toast(u.text); }
        else if (u.type === "alert") { var b = el("p", "", u.text); modal(u.title || "", b, [["OK", function () {}, true]]); }
        else if (u.type === "dialog") { showDialog(u); }
        else if (u.type === "html") { showFrame(u); }
        else if (u.type === "menu") { setMenu(u); }
      });
    }
    function showDialog(u) {
      var body = el("div", "hs-form"), ctrls = [];
      if (u.text) { body.appendChild(el("p", "small", u.text)); }
      (u.fields || []).forEach(function (f, i) {
        var lab = el("label", "hs-field"), c;
        lab.appendChild(el("span", "small", f.label || f.name || ("Field " + (i + 1))));
        if (f.type === "select") { c = document.createElement("select"); (f.options || []).forEach(function (op) { var x = el("option", "", String(op)); x.value = String(op); c.appendChild(x); }); }
        else if (f.type === "checkbox") { c = document.createElement("input"); c.type = "checkbox"; c.checked = !!f.value; }
        else if (f.type === "textarea") { c = document.createElement("textarea"); c.rows = 4; c.value = f.value == null ? "" : String(f.value); }
        else { c = document.createElement("input"); c.type = f.type === "number" ? "number" : "text"; c.value = f.value == null ? "" : String(f.value); }
        ctrls.push([f.name || ("field" + (i + 1)), f.type, c]); lab.appendChild(c); body.appendChild(lab);
      });
      modal(u.title, body, [["Cancel", function () {}], [u.label || "OK", function () {
        var vals = {}; ctrls.forEach(function (x) { vals[x[0]] = x[1] === "checkbox" ? x[2].checked : (x[1] === "number" && x[2].value !== "" ? Number(x[2].value) : x[2].value); });
        run(u.submit, [vals], "dialog");
      }, true]]);
    }
    function showFrame(u) {
      var f = el("iframe", "hs-frame"); f.setAttribute("sandbox", "allow-scripts allow-forms allow-modals"); f.src = u.src; f.title = u.title || "Script panel";
      var m;
      function onMsg(e) {
        if (e.source !== f.contentWindow || !e.data || !e.data.hs) { return; }
        var d = e.data;
        if (d.close) { m.close(); return; }
        if (typeof d.fn !== "string" || !/^[A-Za-z_$][A-Za-z0-9_$]{0,79}$/.test(d.fn)) { return; }
        run(d.fn, Array.isArray(d.args) ? d.args : [], "dialog").then(function (out) {
          var rep = out.error ? { hs: 1, id: d.id, ok: false, error: out.error.message } : { hs: 1, id: d.id, ok: true, value: out.value === undefined ? null : out.value };
          f.contentWindow && f.contentWindow.postMessage(rep, "*");
        });
      }
      window.addEventListener("message", onMsg);
      var sidebar = !!u.sidebar;
      if (sidebar) {
        var side = el("div", "hs-side"); var hd = el("div", "hs-side-head"); hd.appendChild(el("strong", "", u.title || "Script"));
        hd.appendChild(btn("Close", "ghost small", function () { side.remove(); window.removeEventListener("message", onMsg); }));
        side.appendChild(hd); side.appendChild(f); document.body.appendChild(side); m = { close: function () { side.remove(); window.removeEventListener("message", onMsg); } };
      } else {
        f.style.width = (u.width || 480) + "px"; f.style.height = (u.height || 320) + "px";
        var w = el("div", "hs-framewrap"); w.appendChild(f);
        m = modal(u.title || "", w, [["Close", function () { window.removeEventListener("message", onMsg); }]], true);
      }
    }
    function setMenu(u) {
      var i = ctl.menus.findIndex(function (m) { return m.name === u.name && (m.addon || "") === (u.addon || ""); });
      if (i >= 0) { ctl.menus[i] = u; } else { ctl.menus.push(u); }
      ctl.listeners.forEach(function (f) { f("menus", ctl.menus); });
    }

    // ---- the editor drawer ----
    function openEditor(tab) {
      if (drawer) { drawer.show(tab || "code"); return; }
      load().then(function () { buildDrawer(); drawer.show(tab || "code"); });
    }
    ctl.open = openEditor;

    function buildDrawer() {
      var d = el("aside", "hs-drawer"); d.setAttribute("aria-label", "Scripts"); d.hidden = true; document.body.appendChild(d);
      var head = el("div", "hs-head"); d.appendChild(head);
      head.appendChild(el("strong", "", "Scripts"));
      var tabs = el("div", "hs-tabs"); head.appendChild(tabs);
      var closeB = btn("Close", "ghost small", function () { d.hidden = true; }); head.appendChild(closeB);
      var panes = {}, tabBtns = {};
      [["code", "Editor"], ["trig", "Triggers"], ["runs", "Executions"], ["perm", "Permissions"], ["pub", "Add-on"], ["ref", "Reference"]].forEach(function (t) {
        var b = btn(t[1], "ghost small hs-tab", function () { show(t[0]); }); tabs.appendChild(b); tabBtns[t[0]] = b;
        var p = el("div", "hs-pane"); p.hidden = true; d.appendChild(p); panes[t[0]] = p;
      });
      var files = (state.files && state.files.length ? state.files : [{ name: "Code.js", code: starter() }]).map(function (f) { return { name: f.name, code: f.code }; });
      var cur = 0, version = state.version || 0, dirty = !(state.files && state.files.length);

      // code pane
      var cp = panes.code, bar = el("div", "hs-bar"), fileSel = document.createElement("select"), fnSel = document.createElement("select"), status = el("span", "small hs-status", "");
      fileSel.setAttribute("aria-label", "File"); fnSel.setAttribute("aria-label", "Function to run");
      bar.appendChild(fileSel);
      var addB = btn("New file", "ghost small", function () {
        var n = prompt("File name, like Helpers.js"); if (!n) { return; } if (!/\.(js|gs)$/.test(n)) { n += ".js"; }
        if (files.some(function (f) { return f.name.toLowerCase() === n.toLowerCase(); })) { say("That file exists."); return; }
        files.push({ name: n, code: "" }); cur = files.length - 1; dirty = true; refreshFiles(); ta.value = ""; ta.focus(); gut();
      });
      var delB = btn("Delete file", "ghost small", function () {
        if (files.length < 2) { say("A project keeps at least one file."); return; }
        if (!confirm("Delete " + files[cur].name + "?")) { return; }
        files.splice(cur, 1); cur = 0; dirty = true; refreshFiles(); ta.value = files[0].code; gut();
      });
      if (canEdit) { bar.appendChild(addB); bar.appendChild(delB); }
      var saveB = btn("Save", "ghost small primary", function () { save(); });
      var runB = btn("Run", "ghost small primary", function () { go(); });
      bar.appendChild(el("span", "hs-grow"));
      bar.appendChild(fnSel); bar.appendChild(runB); if (canEdit) { bar.appendChild(saveB); }
      cp.appendChild(bar);
      var wrap = el("div", "hs-code"), gutter = el("pre", "hs-gutter"), box = el("div", "hs-box"), hl = el("pre", "hs-hl"), ta = document.createElement("textarea"), pop = el("div", "hs-suggest");
      ta.className = "hs-ta"; ta.spellcheck = false; ta.setAttribute("aria-label", "Script code"); ta.setAttribute("autocapitalize", "off"); ta.readOnly = !canEdit; ta.value = files[0].code;
      hl.setAttribute("aria-hidden", "true"); pop.hidden = true; pop.setAttribute("role", "listbox");
      box.appendChild(hl); box.appendChild(ta); box.appendChild(pop); wrap.appendChild(gutter); wrap.appendChild(box); cp.appendChild(wrap);
      var sug = null, sel = 0;
      var out = el("div", "hs-out-pane"); cp.appendChild(out); cp.appendChild(status);
      function say(t) { status.textContent = t; }
      function gut() {
        var n = ta.value.split("\n").length, s = ""; for (var i = 1; i <= n; i++) { s += i + "\n"; } gutter.textContent = s; gutter.scrollTop = ta.scrollTop;
        hl.innerHTML = hlHTML(ta.value, hlWords(state && state.api, files)) + "\n "; hl.scrollTop = ta.scrollTop; hl.scrollLeft = ta.scrollLeft;
      }
      // the suggestion list: under the word being typed, chosen with the arrow keys, taken with Tab or Enter, closed with Escape
      var cw = 0;
      function charW() { if (!cw) { var c = document.createElement("canvas").getContext("2d"); c.font = "12.5px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace"; cw = c.measureText("M").width || 7.5; } return cw; }
      function closeSug() { sug = null; pop.hidden = true; pop.textContent = ""; }
      function showSug(force) {
        if (!canEdit || !state || !state.api) { return; }
        var before = ta.value.slice(0, ta.selectionStart), r = suggest(before, state.api, files, force);
        if (!r) { closeSug(); return; }
        sug = r; sel = 0; paintSug();
        var lines = before.split("\n"), col = lines[lines.length - 1].length - r.from;
        pop.style.left = Math.max(0, 8 + col * charW() - ta.scrollLeft) + "px"; pop.style.top = (8 + lines.length * 18.75 - ta.scrollTop + 2) + "px"; pop.hidden = false;
      }
      function paintSug() {
        pop.textContent = "";
        sug.items.forEach(function (it, i) {
          var row = el("div", "hs-sug" + (i === sel ? " on" : "")); row.setAttribute("role", "option");
          row.appendChild(el("span", "hs-sug-n", it.sig)); if (it.doc) { row.appendChild(el("span", "hs-sug-d", it.doc)); }
          row.addEventListener("mousedown", function (e) { e.preventDefault(); sel = i; takeSug(); });
          pop.appendChild(row);
        });
      }
      function takeSug() {
        if (!sug) { return; }
        var it = sug.items[sel], end = ta.selectionStart, start = end - sug.from, call = "";
        // a method or function takes its bracket with it: both brackets when it takes nothing, the opening one when it takes something; none when one is already there
        if ((it.kind === "method" || it.kind === "fn") && ta.value.charAt(end) !== "(") { call = /\(\s*\)\s*$/.test(it.sig) || !/\(/.test(it.sig) ? "()" : "("; }
        ta.setRangeText(it.n + call, start, end, "end"); closeSug(); ta.dispatchEvent(new Event("input", { bubbles: false })); closeSug();
      }
      ta.addEventListener("input", function (e) { files[cur].code = ta.value; dirty = true; gut(); fnList(); var last = ta.value.charAt(ta.selectionStart - 1); if (/[\w$.]/.test(last)) { showSug(false); } else { closeSug(); } });
      ta.addEventListener("blur", function () { setTimeout(closeSug, 120); });
      ta.addEventListener("click", closeSug);
      ta.addEventListener("scroll", function () { gutter.scrollTop = ta.scrollTop; hl.scrollTop = ta.scrollTop; hl.scrollLeft = ta.scrollLeft; if (sug) { closeSug(); } });
      ta.addEventListener("keydown", function (e) {
        if (sug) {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); sel = (sel + (e.key === "ArrowDown" ? 1 : sug.items.length - 1)) % sug.items.length; paintSug(); return; }
          if (e.key === "Enter" || e.key === "Tab") { e.preventDefault(); takeSug(); return; }
          if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeSug(); return; }
        }
        if ((e.ctrlKey || e.metaKey) && e.key === " ") { e.preventDefault(); showSug(true); return; }
        if (e.key === "Tab" && !e.ctrlKey && !e.altKey) {
          e.preventDefault(); var s = ta.selectionStart; ta.setRangeText("  ", s, ta.selectionEnd, "end"); ta.dispatchEvent(new Event("input"));
        } else if ((e.ctrlKey || e.metaKey) && e.key === "s") { e.preventDefault(); save(); }
        else if ((e.ctrlKey || e.metaKey) && e.key === "Enter") { e.preventDefault(); go(); }
      });
      function refreshFiles() {
        fileSel.textContent = ""; files.forEach(function (f, i) { var x = el("option", "", f.name); x.value = String(i); fileSel.appendChild(x); }); fileSel.value = String(cur); fnList();
      }
      fileSel.addEventListener("change", function () { cur = +fileSel.value; ta.value = files[cur].code; gut(); });
      function fnList() {
        var seen = [], re = /^\s*(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(/gm, want = fnSel.value;
        files.forEach(function (f) { var m; re.lastIndex = 0; while ((m = re.exec(f.code))) { if (m[1].slice(-1) !== "_" && seen.indexOf(m[1]) < 0) { seen.push(m[1]); } } });
        seen.sort(); fnSel.textContent = ""; seen.forEach(function (n) { var x = el("option", "", n); x.value = n; fnSel.appendChild(x); }); if (seen.indexOf(want) >= 0) { fnSel.value = want; }
        fnSel.hidden = !seen.length;
      }
      function save() {
        if (!canEdit) { return Promise.resolve(false); }
        say("Saving...");
        return api("PUT", "/scripts/" + docId, { version: version, files: files }).then(function (r) {
          if (r.status === 200) { version = r.json.version; state.version = version; state.files = files.map(function (f) { return { name: f.name, code: f.code }; }); state.functions = r.json.functions; functionsChanged(r.json.custom, r.json.customDocs); dirty = false; say("Saved."); return true; }
          say((r.json && r.json.error) || "Not saved."); return false;
        });
      }
      function go() {
        var fn = fnSel.value; if (!fn) { say("Write a function first."); return; }
        var p = canEdit && dirty ? save() : Promise.resolve(true);
        p.then(function (ok) {
          if (!ok) { return; }
          say("Running " + fn + "...");
          return run(fn, [], "editor").then(function (res) { say(res.error ? "Failed." : "Done."); showResult(res); drawerRuns(); });
        });
      }
      function showResult(res) {
        out.textContent = "";
        var head = el("div", "small " + (res.error ? "hs-bad" : "hs-good"), res.error ? ("Failed: " + res.error.message) : ("Done in " + Math.round((res.duration || 0) / 1e6) + " ms, " + (res.applied || 0) + " change" + (res.applied === 1 ? "" : "s") + " to the file."));
        out.appendChild(head);
        if (res.value !== undefined && res.value !== null) { out.appendChild(el("pre", "hs-pre", "Returned: " + JSON.stringify(res.value))); }
        (res.logs || []).forEach(function (l) { out.appendChild(el("pre", "hs-pre hs-" + l.level, l.text)); });
      }
      refreshFiles(); gut();

      // runs pane
      function drawerRuns() {
        var p = panes.runs; p.textContent = "";
        api("GET", "/scripts/" + docId + "/runs").then(function (r) {
          var runs = (r.json && r.json.runs) || [];
          if (!runs.length) { p.appendChild(el("p", "small", "Nothing has run yet.")); return; }
          var tbl = el("table", "hs-table"), hd = el("tr"); ["When", "Function", "From", "By", "Result", "Time"].forEach(function (h) { hd.appendChild(el("th", "", h)); }); tbl.appendChild(hd);
          runs.forEach(function (x) {
            var tr = el("tr"); tr.appendChild(el("td", "small", new Date(x.at).toLocaleString())); tr.appendChild(el("td", "small", x.function)); tr.appendChild(el("td", "small", x.source));
            tr.appendChild(el("td", "small", x.by || "")); tr.appendChild(el("td", "small " + (x.ok ? "hs-good" : "hs-bad"), x.ok ? "Done" : (x.errorText || x.errorKind))); tr.appendChild(el("td", "small", x.durationMs + " ms"));
            tbl.appendChild(tr);
            (x.logs || []).forEach(function (l) { var t2 = el("tr"); var c = el("td", "small hs-logline", l.text); c.colSpan = 6; t2.appendChild(c); tbl.appendChild(t2); });
          });
          p.appendChild(tbl);
        });
      }

      // triggers pane: simple ones are the reserved names, installable ones are set up here and run as you
      function drawerTrig() {
        var p = panes.trig; p.textContent = "";
        p.appendChild(el("p", "small", "Name a function onOpen or onEdit and it runs when someone who can edit opens the file or changes a cell. Triggers below run the function you pick, as you, with the permissions you granted. A schedule can also run a function of an add-on you installed, in this file."));
        Promise.all([api("GET", "/scripts/" + docId + "/triggers"), api("GET", "/addons")]).then(function (both) {
          var r = both[0], kind = o.kind === "sheet" ? "sheet" : "document";
          // the add-ons this person has installed that run in this kind of file, each with the functions it defines: a schedule can run one of them
          var mine = ((both[1].json && both[1].json.addons) || []).filter(function (a) { return a.installed && !a.withdrawn && (a.runsIn || []).indexOf(kind) >= 0; }).map(function (a) {
            var names = [], re = /^\s*(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(/gm, m; (a.files || []).forEach(function (f) { re.lastIndex = 0; while ((m = re.exec(f.code))) { if (m[1].slice(-1) !== "_" && names.indexOf(m[1]) < 0 && !/^on(Open|Edit|Install|Change)$/.test(m[1])) { names.push(m[1]); } } });
            return { id: a.id, name: a.name, names: names.sort() };
          }).filter(function (a) { return a.names.length; });
          var me = r.json.me, list = r.json.triggers || [], box = el("div");
          if (!list.length) { box.appendChild(el("p", "small", "No triggers set up yet.")); }
          list.forEach(function (t) {
            var row = el("div", "hs-trig small");
            row.appendChild(el("span", "", t.function + (t.addonId ? "  of the add-on " + (t.addonName || "") : "") + "  on " + trigText(t) + (t.enabled ? "" : "  (" + (t.note || "off after repeated failures") + ")") + (t.failures ? "  failed " + t.failures + " in a row" : "")));
            if (t.principal === me || canEdit) { row.appendChild(btn("Remove", "ghost small", function () { api("DELETE", "/scripts/" + docId + "/triggers/" + t.id).then(drawerTrig); })); }
            box.appendChild(row);
          });
          p.appendChild(box);
          if (!canEdit) { return; }
          var form = el("div", "hs-form"), fn = document.createElement("select"), ev = document.createElement("select"), ev2 = document.createElement("select"), n = document.createElement("select"), hr = document.createElement("input"), wd = document.createElement("select"), md = document.createElement("input");
          fn.setAttribute("aria-label", "Function"); ev.setAttribute("aria-label", "Event");
          [["open", "When the file opens"], ["edit", "When a cell is edited"], ["change", "When rows, columns or tabs change"], ["time", "On a schedule"]].forEach(function (x) { var o2 = el("option", "", x[1]); o2.value = x[0]; ev.appendChild(o2); });
          [["minutes", "Every few minutes"], ["hour", "Every few hours"], ["day", "Every day"], ["week", "Every week"], ["month", "Every month"]].forEach(function (x) { var o2 = el("option", "", x[1]); o2.value = x[0]; ev2.appendChild(o2); });
          ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"].forEach(function (x, i) { var o2 = el("option", "", x); o2.value = String(i); wd.appendChild(o2); });
          hr.type = "number"; hr.min = "0"; hr.max = "23"; hr.value = "9"; hr.setAttribute("aria-label", "Hour of the day, 0 to 23"); md.type = "number"; md.min = "1"; md.max = "28"; md.value = "1"; md.setAttribute("aria-label", "Day of the month");
          var names = [], from = document.createElement("select"); from.setAttribute("aria-label", "Whose function");
          var o0 = el("option", "", "This file's script"); o0.value = ""; from.appendChild(o0);
          mine.forEach(function (a) { var o3 = el("option", "", "Add-on: " + a.name); o3.value = a.id; from.appendChild(o3); });
          function fillFns() {
            fn.textContent = ""; var pick = mine.filter(function (a) { return a.id === from.value; })[0];
            (pick ? pick.names : fnNames()).forEach(function (f) { names.push(f); var o2 = el("option", "", f); o2.value = f; fn.appendChild(o2); });
          }
          fillFns(); from.addEventListener("change", fillFns);
          function nOptions() { n.textContent = ""; var vals = ev2.value === "minutes" ? [1, 5, 10, 15, 30] : [1, 2, 3, 4, 6, 8, 12]; vals.forEach(function (v) { var o2 = el("option", "", String(v)); o2.value = String(v); n.appendChild(o2); }); }
          function vis() { var t = ev.value === "time"; from.hidden = !t || !mine.length; if (!t) { from.value = ""; fillFns(); } ev2.hidden = !t; n.hidden = !t || (ev2.value !== "minutes" && ev2.value !== "hour"); hr.hidden = !t || ["day", "week", "month"].indexOf(ev2.value) < 0; wd.hidden = !t || ev2.value !== "week"; md.hidden = !t || ev2.value !== "month"; nOptions(); }
          ev.addEventListener("change", vis); ev2.addEventListener("change", vis); vis();
          [from, fn, ev, ev2, n, wd, md, hr].forEach(function (c) { form.appendChild(c); });
          form.appendChild(btn("Add trigger", "ghost small primary", function () {
            if (!fn.value) { toast("Write a function first."); return; }
            var body = { event: ev.value, function: fn.value }; if (from.value) { body.addonId = from.value; }
            if (ev.value === "time") { body.every = ev2.value; body.interval = +n.value || 0; body.atHour = +hr.value || 0; body.weekday = +wd.value || 0; body.monthday = +md.value || 1; try { body.zone = Intl.DateTimeFormat().resolvedOptions().timeZone; } catch (e) { /* the server picks */ } }
            api("POST", "/scripts/" + docId + "/triggers", body).then(function (r2) { if (r2.status === 200) { drawerTrig(); } else { toast((r2.json && r2.json.error) || "Not added."); } });
          }));
          p.appendChild(form);
        });
      }
      function fnNames() { return Array.prototype.map.call(fnSel.options, function (x) { return x.value; }); }
      function trigText(t) {
        if (t.event === "open") { return "open"; } if (t.event === "edit") { return "edit"; } if (t.event === "change") { return "change"; }
        if (t.every === "minutes") { return "a schedule, every " + t.interval + " minutes"; } if (t.every === "hour") { return "a schedule, every " + t.interval + " hours"; }
        if (t.every === "day") { return "a schedule, daily at " + t.atHour + ":00"; } if (t.every === "week") { return "a schedule, weekly on day " + t.weekday + " at " + t.atHour + ":00"; }
        return "a schedule, monthly on day " + t.monthday + " at " + t.atHour + ":00";
      }
      // add-on pane: an admin publishes this script as an add-on for the organization, and withdraws one
      function drawerPub() {
        var p = panes.pub; p.textContent = "";
        api("GET", "/addons").then(function (r) {
          if (r.status !== 200) { p.appendChild(el("p", "small", "The add-ons could not be reached.")); return; }
          if (!r.json.admin) { p.appendChild(el("p", "small", "An admin of your organization publishes a script as an add-on. Once it is published, everyone finds it under Extensions, Add-ons, Get add-ons.")); }
          if (r.json.admin) {
            p.appendChild(el("p", "small", "Publish this script as an add-on. People who install it choose what it may do, up to the permissions you list here."));
            var form = el("div", "hs-form"), nm = document.createElement("input"), ds = document.createElement("input"), checks = {}, runs = {};
            nm.type = "text"; nm.placeholder = "Add-on name"; ds.type = "text"; ds.placeholder = "What it does, in one line";
            form.appendChild(nm); form.appendChild(ds);
            [["sheet", "Runs in sheets"], ["document", "Runs in documents"]].forEach(function (x) { var lab = el("label", "hs-scope"), cb = document.createElement("input"); cb.type = "checkbox"; cb.checked = x[0] === o.kind || (o.kind === "doc" && x[0] === "document"); runs[x[0]] = cb; lab.appendChild(cb); lab.appendChild(el("span", "", x[1])); form.appendChild(lab); });
            form.appendChild(el("div", "small hs-muted", "It asks people for:"));
            SCOPE_ORDER.forEach(function (sc) { var lab = el("label", "hs-scope"), cb = document.createElement("input"); cb.type = "checkbox"; cb.checked = sc === "doc.read" || sc === "doc.write" || sc === "ui"; checks[sc] = cb; lab.appendChild(cb); lab.appendChild(el("span", "", scopeLabel(sc))); form.appendChild(lab); });
            form.appendChild(btn("Publish add-on", "ghost small primary", function () {
              save().then(function (ok) {
                if (!ok) { return; }
                api("POST", "/addons", { documentId: docId, name: nm.value, description: ds.value, runsIn: Object.keys(runs).filter(function (k) { return runs[k].checked; }), scopes: SCOPE_ORDER.filter(function (k) { return checks[k].checked; }) }).then(function (r2) {
                  if (r2.status === 200) { toast("Published " + r2.json.name + ", version " + r2.json.version + "."); drawerPub(); } else { toast((r2.json && r2.json.error) || "Not published."); }
                });
              });
            }));
            p.appendChild(form);
            p.appendChild(el("strong", "small", "Published add-ons"));
            (r.json.addons || []).forEach(function (a) {
              var row = el("div", "hs-trig small"); row.appendChild(el("span", "", a.name + "  v" + a.version + (a.withdrawn ? "  (withdrawn)" : "")));
              if (!a.withdrawn) { row.appendChild(btn("Withdraw", "ghost small", function () { api("DELETE", "/addons/" + a.id).then(drawerPub); })); }
              p.appendChild(row);
            });
          }
        });
      }
      // permissions pane
      function drawerPerm() {
        var p = panes.perm; p.textContent = ""; p.appendChild(el("p", "small", "What this script may do for you. Scripts run as you, so they only do what you can already do. Take a permission back at any time."));
        var have = {}; (state.granted || []).forEach(function (s) { have[s] = true; });
        var checks = {};
        SCOPE_ORDER.forEach(function (sc) { var lab = el("label", "hs-scope"), cb = document.createElement("input"); cb.type = "checkbox"; cb.checked = !!have[sc]; checks[sc] = cb; lab.appendChild(cb); lab.appendChild(el("span", "", scopeLabel(sc))); p.appendChild(lab); });
        var hostBox = document.createElement("input"); hostBox.type = "text"; hostBox.placeholder = "Web hosts it may call, like api.example.com"; hostBox.value = (state.hosts || []).join(", "); hostBox.setAttribute("aria-label", "Web hosts the script may call"); p.appendChild(hostBox);
        p.appendChild(btn("Save permissions", "ghost small primary", function () {
          if (!state.id) { toast("Save the script first."); return; }
          api("POST", "/scripts/" + docId + "/grants", { scopes: SCOPE_ORDER.filter(function (s) { return checks[s].checked; }), hosts: hostBox.value.split(",").map(function (x) { return x.trim(); }).filter(Boolean) }).then(function (r) { if (r.status === 200) { state.granted = r.json.granted; toast("Permissions saved."); } else { toast((r.json && r.json.error) || "Not saved."); } });
        }));
      }
      // reference pane
      REFERENCE.forEach(function (x) { var row = el("div", "hs-ref"); row.appendChild(el("strong", "small", x[0])); row.appendChild(el("div", "small", x[1])); panes.ref.appendChild(row); });

      function show(which) {
        d.hidden = false;
        Object.keys(panes).forEach(function (k) { panes[k].hidden = k !== which; tabBtns[k].classList.toggle("on", k === which); });
        if (which === "runs") { drawerRuns(); }
        if (which === "trig") { drawerTrig(); }
        if (which === "pub") { drawerPub(); }
        if (which === "perm") { api("GET", "/scripts/" + docId).then(function (r) { if (r.status === 200) { state = r.json; } drawerPerm(); }); }
        if (which === "code") { ta.focus(); }
      }
      drawer = { show: show, el: d };
    }
    function starter() {
      return o.kind === "sheet"
        ? "// Runs as you, on this sheet. Choose a function above and press Run.\nfunction hello() {\n  const sheet = Sheets.active().getActiveSheet();\n  sheet.getRange(\"A1\").setValue(\"Hello from a script\");\n  UI.toast(\"Wrote A1\");\n}\n"
        : "// Runs as you, on this document. Choose a function above and press Run.\nfunction hello() {\n  Docs.active().append(\"Hello from a script\");\n  UI.toast(\"Added a paragraph\");\n}\n";
    }

    // ---- triggers from the page: opening the file, and a person's own edits ----
    function functionsChanged(names, docs) { if (o.onFunctions) { o.onFunctions(names || [], docs || []); } }
    ctl.start = function () {
      load().then(function (st) { if (st) { functionsChanged(st.custom, st.customDocs); } });
      if (!canEdit) { return; }
      api("POST", "/scripts/" + docId + "/event", { event: "open", tab: o.getTab ? o.getTab() : "" }).then(function (r) {
        if (r.status === 200) { (r.json.ui || []).forEach(function (u) { if (u.type === "menu") { setMenu(u); } }); }
      });
    };
    // a change to the shape of the sheet (rows, columns, tabs) is the "change" event of an installable trigger
    var changeTimer = 0;
    ctl.changed = function (op) {
      clearTimeout(changeTimer);
      changeTimer = setTimeout(function () { api("POST", "/scripts/" + docId + "/event", { event: "change", tab: o.getTab ? o.getTab() : "", data: { changeType: op && op.t ? op.t : "other" } }); }, 1000);
    };
    var pending = null, timer = 0;
    ctl.edited = function (op) {
      var cells = (op.cells || []).filter(function (c) { return c.v !== undefined; });
      if (!cells.length) { return; }
      pending = pending || { first: cells[0], n: 0 }; pending.n += cells.length;
      clearTimeout(timer);
      timer = setTimeout(function () {
        var p = pending; pending = null;
        api("POST", "/scripts/" + docId + "/event", { event: "edit", tab: o.getTab ? o.getTab() : "", data: { range: p.first.c, value: p.first.v, cells: p.n } }).then(function (r) {
          if (r.status === 200) { (r.json.ui || []).forEach(function (u) { if (u.type === "menu") { setMenu(u); } }); }
        });
      }, 1000);
    };

    // ---- add-ons: an organization's published scripts; a person installs one and grants it what it asks for ----
    function scopeList(scopes, text) { var u = el("ul", "hs-scopes small"); (scopes || []).forEach(function (sc) { u.appendChild(el("li", "", (text || {})[sc] || scopeLabel(sc))); }); if (!(scopes || []).length) { u.appendChild(el("li", "", "Nothing beyond what it shows")); } return u; }
    function openAddons(manage) {
      api("GET", "/addons").then(function (r) {
        if (r.status !== 200) { toast((r.json && r.json.error) || "The add-ons could not be reached."); return; }
        var kind = o.kind === "sheet" ? "sheet" : "document", body = el("div", "hs-addons"), text = r.json.scopeText || {}, list = (r.json.addons || []).filter(function (a) { return !a.withdrawn && a.runsIn.indexOf(kind) >= 0 && (!manage || a.installed); });
        if (!list.length) { body.appendChild(el("p", "small", manage ? "You have not installed any add-ons." : "No add-ons are published for this yet. An admin publishes one from the script editor.")); }
        var m;
        list.forEach(function (a) {
          var card = el("div", "hs-addon"), hd = el("div", "hs-addon-head");
          hd.appendChild(el("strong", "", a.name + "  v" + a.version)); card.appendChild(hd);
          if (a.description) { card.appendChild(el("div", "small", a.description)); }
          card.appendChild(el("div", "small hs-muted", "It asks to:")); card.appendChild(scopeList(a.scopes, text));
          var det = document.createElement("details"); det.appendChild(el("summary", "small", "Read the code before you install"));
          (a.files || []).forEach(function (f) { det.appendChild(el("div", "small", f.name)); det.appendChild(el("pre", "hs-pre", f.code)); }); card.appendChild(det);
          var act = el("div", "hs-buttons");
          if (a.installed) {
            act.appendChild(btn("Remove", "ghost small", function () { api("DELETE", "/addons/" + a.id + "/install").then(function (rr) { if (rr.status === 200) { ctl.menus = ctl.menus.filter(function (x) { return x.addon !== a.id; }); ctl.listeners.forEach(function (f) { f("menus", ctl.menus); }); toast("Removed " + a.name + "."); m.close(); } }); }));
          } else {
            act.appendChild(btn("Install", "ghost small primary", function () { installAddon(a, text, m); }));
          }
          card.appendChild(act); body.appendChild(card);
        });
        m = modal(manage ? "Manage add-ons" : "Get add-ons", body, [["Close", function () {}]], true);
      });
    }
    function installAddon(a, text, parent) {
      var body = el("div", "hs-perm"), checks = {};
      body.appendChild(el("p", "small", a.name + " runs as you. Choose what it may do; it cannot do more than you can."));
      (a.scopes || []).forEach(function (sc) { var lab = el("label", "hs-scope"), cb = document.createElement("input"); cb.type = "checkbox"; cb.checked = true; checks[sc] = cb; lab.appendChild(cb); lab.appendChild(el("span", "", text[sc] || sc)); body.appendChild(lab); });
      var hostBox = null;
      if ((a.scopes || []).indexOf("fetch") >= 0) { hostBox = document.createElement("input"); hostBox.type = "text"; hostBox.placeholder = "Web hosts it may call, like api.example.com"; hostBox.setAttribute("aria-label", "Web hosts the add-on may call"); body.appendChild(hostBox); }
      modal("Install " + a.name, body, [["Cancel", function () {}], ["Install", function () {
        var want = Object.keys(checks).filter(function (k) { return checks[k].checked; });
        api("POST", "/addons/" + a.id + "/install", { scopes: want, hosts: hostBox ? hostBox.value.split(",").map(function (x) { return x.trim(); }).filter(Boolean) : [], docId: docId, tab: o.getTab ? o.getTab() : "" }).then(function (r) {
          if (r.status === 200) { (r.json.ui || []).forEach(function (u) { if (u.type === "menu") { setMenu(u); } }); toast("Installed " + a.name + "."); if (o.onFunctions) { ctl.start(); } if (parent) { parent.close(); } }
          else { toast((r.json && r.json.error) || "Not installed."); }
        });
      }, true]]);
      return false;
    }
    ctl.openAddons = openAddons;

    // ---- the Extensions menu rows, for either editor's menu kit ----
    ctl.buildMenu = function (kit, p, path) {
      kit.row(p, "Script editor", "", function () { openEditor("code"); }, true, path);
      kit.row(p, "Executions", "", function () { openEditor("runs"); }, true, path);
      kit.row(p, "Script permissions", "", function () { openEditor("perm"); }, true, path);
      kit.sep(p);
      kit.sub(p, "Add-ons", function (sp, q) {
        kit.row(sp, "Get add-ons", "", function () { openAddons(false); }, true, q);
        kit.row(sp, "Manage add-ons", "", function () { openAddons(true); }, true, q);
      }, path);
      var dyn = el("div", "hs-menus"); p.appendChild(dyn);
      function paint() {
        dyn.textContent = "";
        ctl.menus.forEach(function (m) {
          kit.sep(dyn);
          kit.sub(dyn, m.name, function (sp, q) {
            m.items.forEach(function (it) { if (it.sep) { kit.sep(sp); } else { kit.row(sp, it.label, "", function () { run(it.fn, [], "menu", m.addon); }, true, q); } });
          }, path);
        });
      }
      ctl.listeners.push(function (what) { if (what === "menus") { paint(); } });
      paint();
      if (!started) { started = true; ctl.start(); }
    };
    return ctl;
  }
  window.HearthScripts = { attach: HS_attach, editor: { hlHTML: hlHTML, hlWords: hlWords, suggest: suggest, typeOfChain: typeOfChain } };
})();
