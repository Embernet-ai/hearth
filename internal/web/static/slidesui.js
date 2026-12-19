// The slides page: a filmstrip, a stage you place text, shapes and pictures on, speaker notes, present mode, and the other people
// editing the same deck. The rules are deck.js; keeping every copy in step is collab.js.
(function () {
  "use strict";
  var D = window.HearthDeck, C = window.HearthCollab;

  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (text !== undefined) { e.textContent = text; } return e; }
  function uid(p) { var a = new Uint8Array(6); if (window.crypto && window.crypto.getRandomValues) { window.crypto.getRandomValues(a); } else { for (var i = 0; i < 6; i++) { a[i] = Math.random() * 256; } } return p + Array.prototype.map.call(a, function (b) { return b.toString(36); }).join("").slice(0, 8); }

  function drawSlide(deck, slide) {
    var box = el("div", "dk-slide");
    box.style.width = deck.w + "px"; box.style.height = deck.h + "px";
    box.style.background = slide.bg || "#ffffff";
    (slide.els || []).forEach(function (e) {
      var n = el("div", "dk-el dk-" + e.t);
      n.dataset.id = e.id;
      n.style.left = e.x + "px"; n.style.top = e.y + "px"; n.style.width = e.w + "px"; n.style.height = e.h + "px";
      if (e.t === "img") {
        var im = el("img"); im.src = e.src || ""; im.alt = ""; im.draggable = false; n.appendChild(im);
      } else {
        if (e.fill) { n.style.background = e.fill; }
        if (e.stroke && e.sw) { n.style.border = e.sw + "px solid " + e.stroke; }
        if (e.t === "ellipse") { n.style.borderRadius = "50%"; }
        var t = el("div", "dk-text", e.text || "");
        t.style.fontSize = (e.size || 24) + "px"; t.style.color = e.c || "#000000";
        t.style.fontWeight = e.b ? "700" : "400"; t.style.fontStyle = e.i ? "italic" : "normal"; t.style.textDecoration = e.u ? "underline" : "none";
        t.style.textAlign = e.al === "c" ? "center" : e.al === "r" ? "right" : "left";
        if (e.t !== "text") { t.style.textAlign = e.al === "l" ? "left" : e.al === "r" ? "right" : "center"; n.style.display = "flex"; n.style.alignItems = "center"; n.style.justifyContent = "center"; }
        n.appendChild(t);
      }
      box.appendChild(n);
    });
    return box;
  }
  function scaled(deck, slide, width) {
    var wrap = el("div", "dk-thumb"), k = width / deck.w;
    wrap.style.width = width + "px"; wrap.style.height = (deck.h * k) + "px";
    var s = drawSlide(deck, slide); s.style.transform = "scale(" + k + ")"; s.style.transformOrigin = "0 0";
    wrap.appendChild(s); return wrap;
  }

  function init(root) {
    if (!root || root.hearthDeck) { return; }
    root.hearthDeck = true;
    var docId = root.dataset.deck, canEdit = root.dataset.edit === "1";
    var deck = D.fresh("Untitled presentation");
    var st = { cur: 0, sel: "", busy: false, peers: [], me: "", status: "" };
    var session;

    var tools = el("div", "sheet-tools"), body = el("div", "dk-body"), strip = el("div", "dk-strip"), main = el("div", "dk-main"), stageBox = el("div", "dk-stage-box");
    var notes = el("textarea", "dk-notes"); notes.placeholder = "Speaker notes"; notes.rows = 3; notes.readOnly = !canEdit; notes.setAttribute("aria-label", "Speaker notes");
    var status = el("span", "muted small");
    main.appendChild(stageBox); main.appendChild(notes); body.appendChild(strip); body.appendChild(main);
    root.textContent = ""; root.appendChild(tools); root.appendChild(body); root.appendChild(status);

    function slide() { return deck.slides[Math.min(st.cur, deck.slides.length - 1)]; }
    function find(id) { var s = slide(); return s && (s.els || []).filter(function (e) { return e.id === id; })[0]; }
    function send(op) { if (canEdit && session) { session.edit(op); } }
    function put(id, patch) { var p = { id: id }; for (var k in patch) { p[k] = patch[k]; } send({ t: "e", sid: slide().id, el: p }); }

    function btn(label, title, fn, cls) {
      var b = el("button", "ghost small " + (cls || ""), label); b.type = "button"; b.title = title; b.setAttribute("aria-label", title);
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("click", function () { if (canEdit || fn.always) { fn(); } });
      cur.appendChild(b); return b;
    }
    // A captioned group of controls in the toolbar: the caption says what the buttons act on.
    var cur = tools;
    function group(caption) {
      var g = el("div", "sheet-group"), row = el("div", "sheet-group-row");
      g.appendChild(row); g.appendChild(el("span", "sheet-cap", caption));
      tools.appendChild(g); cur = row;
    }
    function addSlide(from) {
      var s = { id: uid("s"), bg: from ? from.bg : "", els: [] };
      if (from) { s.els = JSON.parse(JSON.stringify(from.els)); s.notes = from.notes || ""; }
      send({ t: "s+", at: st.cur + 1, slide: s }); st.cur += 1; st.sel = "";
    }
    group("Slide");
    btn("+ Slide", "Add a slide after this one", function () { addSlide(null); });
    btn("Duplicate", "Duplicate this slide", function () { addSlide(slide()); });
    btn("Delete slide", "Delete this slide", function () { var s = slide(); if (s && deck.slides.length > 1) { send({ t: "s-", id: s.id }); st.cur = Math.max(0, st.cur - 1); st.sel = ""; } });
    btn("Move up", "Move this slide earlier", function () { var s = slide(); if (s && st.cur > 0) { send({ t: "s>", id: s.id, to: st.cur - 1 }); st.cur -= 1; } });
    btn("Move down", "Move this slide later", function () { var s = slide(); if (s && st.cur < deck.slides.length - 1) { send({ t: "s>", id: s.id, to: st.cur + 1 }); st.cur += 1; } });
    function addEl(t, extra) { var e = { id: uid("e"), t: t, x: 140, y: 120, w: 400, h: 120 }; for (var k in extra) { e[k] = extra[k]; } send({ t: "e", sid: slide().id, el: e }); st.sel = e.id; }
    group("Add");
    btn("Text", "Add a text box", function () { addEl("text", { text: "Text", size: 32 }); });
    btn("Rectangle", "Add a rectangle", function () { addEl("rect", { fill: "#1c7ed6", w: 300, h: 180 }); });
    btn("Ellipse", "Add an ellipse", function () { addEl("ellipse", { fill: "#d9480f", w: 240, h: 240 }); });
    var file = el("input"); file.type = "file"; file.accept = "image/png,image/jpeg,image/gif"; file.hidden = true;
    file.addEventListener("change", function () { if (file.files[0]) { pictureFrom(file.files[0]); file.value = ""; } });
    root.appendChild(file);
    btn("Picture", "Add a picture", function () { file.click(); });
    group("Text");
    var num = el("input", "dk-size"); num.type = "number"; num.min = 6; num.max = 400; num.title = "Text size"; num.placeholder = "Size"; num.setAttribute("aria-label", "Text size");
    num.addEventListener("change", function () { if (st.sel) { put(st.sel, { size: Math.max(6, Math.min(400, +num.value || 24)) }); } });
    cur.appendChild(num);
    function tog(k) { return function () { var e = find(st.sel); if (e) { var p = {}; p[k] = !e[k]; put(e.id, p); } }; }
    btn("B", "Bold", tog("b"), "tb-b"); btn("I", "Italic", tog("i"), "tb-i"); btn("U", "Underline", tog("u"), "tb-u");
    group("Align");
    btn("Left", "Align left", function () { if (st.sel) { put(st.sel, { al: "l" }); } });
    btn("Centre", "Centre", function () { if (st.sel) { put(st.sel, { al: "c" }); } });
    btn("Right", "Align right", function () { if (st.sel) { put(st.sel, { al: "r" }); } });
    function colour(label, apply, def) {
      var l = el("label", "small sheet-color", label), i = el("input"); i.type = "color"; i.value = def;
      i.addEventListener("change", function () { if (canEdit) { apply(i.value); } }); l.appendChild(i); cur.appendChild(l);
    }
    group("Colour");
    colour("Text", function (v) { if (st.sel) { put(st.sel, { c: v }); } }, "#000000");
    colour("Fill", function (v) { if (st.sel) { put(st.sel, { fill: v }); } }, "#1c7ed6");
    colour("Line", function (v) { if (st.sel) { put(st.sel, { stroke: v, sw: (find(st.sel) || {}).sw || 3 }); } }, "#000000");
    colour("Background", function (v) { send({ t: "s~", id: slide().id, bg: v }); }, "#ffffff");
    group("Arrange");
    btn("Front", "Bring to front", function () { if (st.sel) { send({ t: "ez", sid: slide().id, id: st.sel, z: "front" }); } });
    btn("Back", "Send to back", function () { if (st.sel) { send({ t: "ez", sid: slide().id, id: st.sel, z: "back" }); } });
    btn("Remove", "Remove the selected item", function () { if (st.sel) { send({ t: "e-", sid: slide().id, id: st.sel }); st.sel = ""; } });
    group("Show");
    var presentFn = function () { present(st.cur); }; presentFn.always = true;
    btn("Present", "Present full screen (Esc ends)", presentFn, "primary");
    var peersEl = el("span", "sheet-peers"); tools.appendChild(peersEl);

    function pictureFrom(f) {
      var rd = new FileReader();
      rd.onload = function () {
        var img = new Image();
        img.onload = function () {
          var k = Math.min(1, 1280 / img.width, 960 / img.height), c = document.createElement("canvas");
          c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
          c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
          var src = "", q = 0.9;
          for (; q > 0.3; q -= 0.15) { src = c.toDataURL("image/jpeg", q); if (src.length < 800 * 1024) { break; } }
          if (f.type === "image/png") { var p = c.toDataURL("image/png"); if (p.length < 800 * 1024) { src = p; } }
          if (src.length >= 880 * 1024) { st.status = "That picture is too large to keep in a deck."; draw(); return; }
          var w = Math.min(600, c.width), h = Math.round(w * c.height / c.width);
          addEl("img", { src: src, w: w, h: h, x: 200, y: 100 });
        };
        img.src = rd.result;
      };
      rd.readAsDataURL(f);
    }

    var queued = false, dirty = false, stageScale = 1;
    function draw() { if (st.busy) { dirty = true; return; } if (queued) { return; } queued = true; requestAnimationFrame(function () { queued = false; paint(); }); }
    function onSlide(sl) { return st.peers.filter(function (p) { return p.id !== st.me && p.cell && p.cell.split("|")[0] === sl.id; }); }
    function paint() {
      dirty = false;
      if (st.cur >= deck.slides.length) { st.cur = Math.max(0, deck.slides.length - 1); }
      var s = slide();
      strip.textContent = "";
      deck.slides.forEach(function (sl, i) {
        var t = el("button", "dk-tile" + (i === st.cur ? " on" : "")); t.type = "button"; t.setAttribute("aria-label", "Slide " + (i + 1));
        t.appendChild(scaled(deck, sl, 150)); t.appendChild(el("span", "dk-n", String(i + 1)));
        onSlide(sl).forEach(function (p) { var d = el("span", "dk-dot"); d.style.background = p.color; d.title = p.name; t.appendChild(d); });
        t.addEventListener("click", function () { st.cur = i; st.sel = ""; draw(); });
        strip.appendChild(t);
      });
      stageBox.textContent = "";
      if (!s) { stageBox.appendChild(el("p", "muted", canEdit ? "No slides. Add one." : "This deck has no slides.")); notes.value = ""; return; }
      var avail = Math.max(240, Math.min(stageBox.clientWidth || 880, 980));
      stageScale = avail / deck.w;
      var frame = el("div", "dk-frame"); frame.style.width = avail + "px"; frame.style.height = (deck.h * stageScale) + "px";
      var canvas = drawSlide(deck, s); canvas.style.transform = "scale(" + stageScale + ")"; canvas.style.transformOrigin = "0 0";
      frame.appendChild(canvas); stageBox.appendChild(frame);
      st.peers.forEach(function (p) {
        if (p.id === st.me || !p.cell) { return; }
        var parts = p.cell.split("|");
        if (parts[0] !== s.id || !parts[1]) { return; }
        var n = canvas.querySelector('[data-id="' + parts[1] + '"]');
        if (n) { n.style.outline = "4px solid " + p.color; n.title = p.name; }
      });
      var cur = find(st.sel);
      if (cur) {
        var n2 = canvas.querySelector('[data-id="' + cur.id + '"]');
        if (n2) { n2.classList.add("sel"); if (canEdit) { ["nw", "ne", "sw", "se"].forEach(function (h) { var g = el("span", "dk-h dk-h-" + h); g.dataset.h = h; n2.appendChild(g); }); } }
        num.value = cur.size || "";
      } else { st.sel = ""; }
      if (document.activeElement !== notes) { notes.value = s.notes || ""; }
      status.textContent = st.status;
    }
    window.addEventListener("resize", draw);

    stageBox.addEventListener("mousedown", function (e) {
      var node = e.target.closest && e.target.closest(".dk-el");
      if (!node) { st.sel = ""; draw(); ping(); return; }
      if (node.querySelector(".dk-text[contenteditable]")) { return; }
      st.sel = node.dataset.id; ping();
      var item = find(st.sel);
      if (!item || !canEdit) { draw(); return; }
      var handle = e.target.dataset && e.target.dataset.h, x0 = e.clientX, y0 = e.clientY, o = { x: item.x, y: item.y, w: item.w, h: item.h };
      st.busy = true; e.preventDefault();
      node.classList.add("sel");
      function move(ev) {
        var dx = (ev.clientX - x0) / stageScale, dy = (ev.clientY - y0) / stageScale;
        if (!handle) { node.style.left = (o.x + dx) + "px"; node.style.top = (o.y + dy) + "px"; return; }
        var nx = o.x, ny = o.y, nw = o.w, nh = o.h;
        if (handle.indexOf("e") >= 0) { nw = Math.max(20, o.w + dx); }
        if (handle.indexOf("s") >= 0) { nh = Math.max(20, o.h + dy); }
        if (handle.indexOf("w") >= 0) { nw = Math.max(20, o.w - dx); nx = o.x + o.w - nw; }
        if (handle.indexOf("n") >= 0) { nh = Math.max(20, o.h - dy); ny = o.y + o.h - nh; }
        node.style.left = nx + "px"; node.style.top = ny + "px"; node.style.width = nw + "px"; node.style.height = nh + "px";
        node.dataset.box = [nx, ny, nw, nh].join(",");
      }
      function up(ev) {
        document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up);
        st.busy = false;
        var dx = (ev.clientX - x0) / stageScale, dy = (ev.clientY - y0) / stageScale;
        if (!handle) { if (Math.abs(dx) + Math.abs(dy) > 2) { put(item.id, { x: Math.round(o.x + dx), y: Math.round(o.y + dy) }); } else { draw(); } }
        else if (node.dataset.box) { var b = node.dataset.box.split(",").map(Number); put(item.id, { x: Math.round(b[0]), y: Math.round(b[1]), w: Math.round(b[2]), h: Math.round(b[3]) }); }
        else { draw(); }
      }
      document.addEventListener("mousemove", move); document.addEventListener("mouseup", up);
    });
    stageBox.addEventListener("dblclick", function (e) {
      var node = e.target.closest && e.target.closest(".dk-el");
      if (!node || !canEdit) { return; }
      var item = find(node.dataset.id), t = node.querySelector(".dk-text");
      if (!item || !t) { return; }
      st.busy = true; st.sel = item.id;
      t.contentEditable = "true";
      t.focus();
      var r = document.createRange(); r.selectNodeContents(t); var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
      function done() {
        t.removeEventListener("blur", done); st.busy = false;
        var v = t.innerText.replace(/\n$/, "");
        t.removeAttribute("contenteditable");
        if (v !== (item.text || "")) { put(item.id, { text: v }); } else { draw(); }
      }
      t.addEventListener("blur", done);
      t.addEventListener("keydown", function (ev) { if (ev.key === "Escape") { t.innerText = item.text || ""; t.blur(); } });
    });
    document.addEventListener("keydown", function (e) {
      if (!root.isConnected || st.busy || !st.sel || !canEdit) { return; }
      var tag = (e.target.tagName || "").toLowerCase();
      if (tag === "input" || tag === "textarea" || e.target.isContentEditable) { return; }
      var item = find(st.sel); if (!item) { return; }
      var step = e.shiftKey ? 10 : 1;
      if (e.key === "Delete" || e.key === "Backspace") { e.preventDefault(); send({ t: "e-", sid: slide().id, id: item.id }); st.sel = ""; }
      else if (e.key === "ArrowLeft") { e.preventDefault(); put(item.id, { x: item.x - step }); }
      else if (e.key === "ArrowRight") { e.preventDefault(); put(item.id, { x: item.x + step }); }
      else if (e.key === "ArrowUp") { e.preventDefault(); put(item.id, { y: item.y - step }); }
      else if (e.key === "ArrowDown") { e.preventDefault(); put(item.id, { y: item.y + step }); }
    });
    var noteTimer;
    notes.addEventListener("input", function () { clearTimeout(noteTimer); noteTimer = setTimeout(function () { send({ t: "s~", id: slide().id, notes: notes.value }); }, 600); });

    function present(from) {
      var i = from, over = el("div", "dk-present"), stage = el("div", "dk-pstage"), hint = el("div", "dk-hint small");
      over.appendChild(stage); over.appendChild(hint); document.body.appendChild(over);
      function show() {
        stage.textContent = "";
        var s = deck.slides[i]; if (!s) { return; }
        var k = Math.min(window.innerWidth / deck.w, window.innerHeight / deck.h);
        var c = drawSlide(deck, s); c.style.transform = "scale(" + k + ")"; c.style.transformOrigin = "0 0";
        var f = el("div", "dk-pframe"); f.style.width = (deck.w * k) + "px"; f.style.height = (deck.h * k) + "px"; f.appendChild(c); stage.appendChild(f);
        hint.textContent = (i + 1) + " / " + deck.slides.length + "   Arrow keys or click to move. Esc to end.";
      }
      function key(e) {
        if (e.key === "Escape") { stop(); }
        else if (e.key === "ArrowRight" || e.key === " " || e.key === "PageDown" || e.key === "Enter") { e.preventDefault(); if (i < deck.slides.length - 1) { i++; show(); } else { stop(); } }
        else if (e.key === "ArrowLeft" || e.key === "PageUp" || e.key === "Backspace") { e.preventDefault(); if (i > 0) { i--; show(); } }
      }
      function stop() { document.removeEventListener("keydown", key, true); window.removeEventListener("resize", show); if (document.fullscreenElement) { document.exitFullscreen().catch(function () {}); } over.remove(); }
      over.addEventListener("click", function () { if (i < deck.slides.length - 1) { i++; show(); } else { stop(); } });
      document.addEventListener("keydown", key, true); window.addEventListener("resize", show);
      if (over.requestFullscreen) { over.requestFullscreen().catch(function () {}); }
      show();
    }

    var lastPing = 0;
    function ping() { var n = Date.now(); if (n - lastPing > 700 && session) { lastPing = n; session.ping(); } }
    session = new C.Session(docId, { replay: true, parse: D.parse, apply: D.apply, transform: D.transform, empty: function () { return false; }, diff: function () { return {}; } }, {
      opened: function (m) { deck = m; draw(); },
      remote: function (m) { deck = m; draw(); },
      peers: function (peers, me) {
        st.peers = peers; st.me = me; peersEl.textContent = "";
        peers.filter(function (p) { return p.id !== me; }).forEach(function (p) { var c = el("span", "collab-chip", p.name); c.style.borderColor = p.color; peersEl.appendChild(c); });
        draw();
      },
      presence: function () { return { cell: (slide() ? slide().id : "") + "|" + st.sel }; },
      error: function (m) { st.status = m || "That change was not accepted."; draw(); },
      lost: function () { window.location.reload(); }
    });
    session.start().then(draw).catch(function (e) { st.status = "Could not open the deck: " + e.message; draw(); });
    draw();
  }

  function scan() { var root = document.querySelector("[data-deck]"); if (root) { init(root); } }
  document.addEventListener("hearth:load", scan);
  window.addEventListener("load", scan);
  scan();
})();
