/* Hearth editor chrome: the one menu bar, icon toolbar, dropdown, tooltip and header that Documents, Sheets and Slides share.
   The editors keep their own controls and their own behavior; this file only decides how a control looks and where it sits, so the three cannot drift.
   It reads the page's own tokens (--panel, --line, --edge, --fg, --muted, --hover, --accent) and so follows light and dark. */
(function () {
  "use strict";
  if (window.HearthChrome) { return; }
  var HC = window.HearthChrome = {};
  function el(tag, cls, text) { var n = document.createElement(tag); if (cls) { n.className = cls; } if (text !== undefined) { n.textContent = text; } return n; }
  HC.el = el;

  // ---------------------------------------------------------------- icons
  // One 24 grid line set. A name with no icon draws a dot and says so in the console, so a missing one is found, never shipped quietly.
  var P = {
    undo: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10a6 6 0 0 1 0 12h-3"/>', redo: '<path d="m15 14 5-5-5-5"/><path d="M20 9H10a6 6 0 0 0 0 12h3"/>',
    print: '<path d="M6 9V3h12v6"/><rect x="4" y="9" width="16" height="8" rx="2"/><path d="M7 14h10v7H7z"/>', paint: '<rect x="4" y="3" width="13" height="6" rx="1"/><path d="M17 6h3v5H11v3"/><rect x="9" y="14" width="4" height="7" rx="1"/>',
    bold: '<path d="M7 5h6a3.500 3.500 0 0 1 0 7H7zM7 12h7a3.500 3.500 0 0 1 0 7H7z"/>', italic: '<path d="M19 4h-9M14 20H5M15 4 9 20"/>', underline: '<path d="M7 4v7a5 5 0 0 0 10 0V4M5 20h14"/>',
    strike: '<path d="M16 6.500A4 4 0 0 0 12 4.500c-2.500 0-4 1.100-4 2.800 0 4 8 2.200 8 6.200 0 1.800-1.700 3-4 3a5 5 0 0 1-4-2M4 12h16"/>',
    sup: '<path d="m4 19 8-8M12 19 4 11M20 11h-4c0-1.500 4-2 4-4.500a2 2 0 0 0-3.500-1"/>', sub: '<path d="m4 5 8 8M12 5l-8 8M20 21h-4c0-1.500 4-2 4-4.500a2 2 0 0 0-3.500-1"/>',
    textcolor: '<path d="m6 15 6-12 6 12M8.500 10h7"/>', highlight: '<path d="m9 11-6 6v3h9l3-3"/><path d="m22 12-4.500 4.500a2 2 0 0 1-2.800 0l-4.400-4.400a2 2 0 0 1 0-2.800L14.500 4"/>',
    fill: '<path d="m5 11 7-7 7 7-7 7z"/><path d="M19 15s2 2.200 2 3.500a2 2 0 0 1-4 0c0-1.300 2-3.500 2-3.500z"/>', borders: '<rect x="4" y="4" width="16" height="16"/><path d="M12 4v16M4 12h16"/>',
    merge: '<rect x="3" y="6" width="18" height="12" rx="1"/><path d="M8 12h8m-6-3-3 3 3 3m4-6 3 3-3 3"/>', alignl: '<path d="M4 6h16M4 10h10M4 14h16M4 18h10"/>', alignc: '<path d="M4 6h16M7 10h10M4 14h16M7 18h10"/>',
    alignr: '<path d="M4 6h16M10 10h10M4 14h16M10 18h10"/>', justify: '<path d="M4 6h16M4 10h16M4 14h16M4 18h16"/>', valign: '<path d="M4 4h16M4 20h16"/><path d="M12 8v8m-3-3 3 3 3-3"/>',
    wrap: '<path d="M4 6h16M4 12h13a3 3 0 0 1 0 6h-4"/><path d="m15 15-2 3 2 3M4 18h5"/>', rotate: '<path d="M5 19 15 9"/><path d="M12 9h3v3"/><path d="M4 12a8 8 0 0 1 8-8"/>',
    link: '<path d="M10 14a4 4 0 0 0 5.700 0l3-3a4 4 0 0 0-5.700-5.700l-1 1"/><path d="M14 10a4 4 0 0 0-5.700 0l-3 3a4 4 0 0 0 5.700 5.700l1-1"/>',
    image: '<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.500" cy="8.500" r="1.500"/><path d="m21 15-5-5L5 21"/>', comment: '<path d="M4 5h16v11H9l-5 4z"/><path d="M12 8v5M9.500 10.500h5"/>',
    comments: '<path d="M4 5h16v11H9l-5 4z"/><path d="M8 9h8M8 12h5"/>', chart: '<path d="M4 20V4"/><path d="M4 20h16"/><rect x="8" y="11" width="3" height="6"/><rect x="14" y="7" width="3" height="10"/>',
    filter: '<path d="M4 5h16l-6 8v6l-4-2v-4z"/>', sigma: '<path d="M18 5H6l6 7-6 7h12"/>', zoom: '<circle cx="11" cy="11" r="6"/><path d="m20 20-4.500-4.500"/>', cur: '<path d="M16 7c-1-1.500-2.500-2-4-2-2.500 0-4 1.300-4 3 0 4.500 8 2 8 6.500 0 1.700-1.500 3-4 3-1.500 0-3-.5-4-2M12 3v18"/>',
    pct: '<path d="M18 5 6 19"/><circle cx="7.500" cy="7.500" r="2.500"/><circle cx="16.500" cy="16.500" r="2.500"/>', ul: '<path d="M9 6h12M9 12h12M9 18h12"/><circle cx="4.500" cy="6" r="1"/><circle cx="4.500" cy="12" r="1"/><circle cx="4.500" cy="18" r="1"/>',
    ol: '<path d="M10 6h11M10 12h11M10 18h11M4 6h1v4M4 10h2M6 18H4c0-1 2-2 2-3s-1-1.500-2-1"/>', checklist: '<path d="m3 6 1.500 1.500L7 5M3 12l1.500 1.500L7 11M3 18l1.500 1.500L7 17M11 6h10M11 12h10M11 18h10"/>',
    indent: '<path d="M3 6h18M11 12h10M11 18h10M3 9l3 3-3 3"/>', outdent: '<path d="M3 6h18M11 12h10M11 18h10M6 9l-3 3 3 3"/>', clear: '<path d="M4 7V4h16v3"/><path d="M5 20h6"/><path d="M13 4 8 20"/><path d="m15 15 5 5"/><path d="m20 15-5 5"/>',
    table: '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 10h18M3 15h18M9 4v16M15 4v16"/>', plus: '<path d="M12 5v14M5 12h14"/>', minus: '<path d="M5 12h14"/>',
    chev: '<path d="m6 9 6 6 6-6"/>', chevr: '<path d="m9 6 6 6-6 6"/>', check: '<path d="m5 12 5 5 9-10"/>', search: '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.300-4.300"/>', menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
    star: '<path d="m12 3 2.800 5.800 6.200.9-4.500 4.400 1.100 6.200L12 17.300l-5.600 3 1.100-6.200L3 9.700l6.200-.9z"/>', folder: '<path d="M3 6a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
    history: '<path d="M3 12a9 9 0 1 0 3-6.700L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l3 2"/>', back: '<path d="m15 18-6-6 6-6"/>', users: '<circle cx="9" cy="8" r="3.500"/><path d="M2.500 20a6.500 6.500 0 0 1 13 0"/><path d="M16 4.500a3.500 3.500 0 0 1 0 7M18 14a6 6 0 0 1 3.500 6"/>',
    lock: '<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>', present: '<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>', textbox: '<path d="M4 7V5h16v2M12 5v14M9 19h6"/>',
    shape: '<rect x="3" y="3" width="10" height="10" rx="1"/><circle cx="16" cy="16" r="5"/>', line: '<path d="M5 19 19 5"/>', arrow: '<path d="M5 19 19 5M9 5h10v10"/>', cursor: '<path d="m5 3 14 8-6 2-2 6z"/>',
    pencil: '<path d="M4 20h4L19 9a2.800 2.800 0 0 0-4-4L4 16z"/><path d="m14 6 4 4"/>', eye: '<path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>', suggest: '<path d="M4 20h4L19 9a2.800 2.800 0 0 0-4-4L4 16z"/><path d="M14 20h6"/>',
    spell: '<path d="m4 14 4-10 4 10M5.500 11h5"/><path d="m14 15 3 3 5-6"/>', video: '<rect x="3" y="6" width="13" height="12" rx="2"/><path d="m16 10 5-3v10l-5-3z"/>', audio: '<path d="M4 10v4h4l5 4V6L8 10z"/><path d="M16 9a4 4 0 0 1 0 6"/>',
    ruler: '<rect x="2" y="8" width="20" height="8" rx="1"/><path d="M6 8v4M10 8v3M14 8v4M18 8v3"/>', outline: '<path d="M4 6h16M8 12h12M12 18h8"/>', page: '<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/>',
    spacing: '<path d="M21 6H11M21 12H11M21 18H11M5 5v14M3 7l2-2 2 2M3 17l2 2 2-2"/>', close: '<path d="M6 6l12 12M18 6 6 18"/>', more: '<circle cx="5" cy="12" r="1.200"/><circle cx="12" cy="12" r="1.200"/><circle cx="19" cy="12" r="1.200"/>',
    note: '<path d="M5 4h14v12l-5 5H5z"/><path d="M14 21v-5h5"/>', fullscreen: '<path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"/>', slide: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 9h18"/>',
    arrange: '<rect x="3" y="3" width="11" height="11" rx="1"/><rect x="10" y="10" width="11" height="11" rx="1"/>', share: '<circle cx="6" cy="12" r="2.500"/><circle cx="18" cy="6" r="2.500"/><circle cx="18" cy="18" r="2.500"/><path d="m8.200 10.800 7.600-3.600M8.200 13.200l7.600 3.600"/>',
    trash: '<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>', calc: '<rect x="5" y="3" width="14" height="18" rx="2"/><path d="M8 7h8M8 12h2M12 12h2M8 16h2M12 16h2"/>', sortaz: '<path d="M4 6h7M4 12h5M4 18h3"/><path d="m16 5 4 4M16 5l-4 4M16 5v14"/>', sortza: '<path d="M4 6h3M4 12h5M4 18h7"/><path d="m16 19 4-4M16 19l-4-4M16 19V5"/>', evencols: '<rect x="3" y="4" width="18" height="16" rx="1"/><path d="M9 4v16M15 4v16"/>', evenrows: '<rect x="3" y="4" width="18" height="16" rx="1"/><path d="M3 9.500h18M3 14.500h18"/>', pin: '<path d="M12 17v5M9 3h6l-1 6 3 3H7l3-3z"/>', moverowup: '<rect x="3" y="11" width="18" height="9" rx="1"/><path d="M12 8V3M9.500 5.500 12 3l2.500 2.500"/>', moverowdown: '<rect x="3" y="4" width="18" height="9" rx="1"/><path d="M12 16v5M9.500 18.500 12 21l2.500-2.500"/>', movecolleft: '<rect x="11" y="3" width="9" height="18" rx="1"/><path d="M8 12H3M5.500 9.500 3 12l2.500 2.500"/>', movecolright: '<rect x="4" y="3" width="9" height="18" rx="1"/><path d="M16 12h5M18.500 9.500 21 12l-2.500 2.500"/>', crop: '<path d="M6 2v14a2 2 0 0 0 2 2h14M18 22V8a2 2 0 0 0-2-2H2"/>', stroke: '<path d="M4 20h4L19 9a2.800 2.800 0 0 0-4-4L4 16z"/><path d="M3 21h18"/>', copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>'
  };
  HC.icons = P;
  HC.svg = function (name, size) {
    var d = P[name]; if (!d) { if (window.console) { console.warn("HearthChrome: no icon named " + name); } d = '<circle cx="12" cy="12" r="2"/>'; }
    return '<svg viewBox="0 0 24 24" width="' + (size || 18) + '" height="' + (size || 18) + '" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">' + d + '</svg>';
  };
  HC.icon = function (name, size) { var s = el("span", "hc-ico"); s.innerHTML = HC.svg(name, size); return s; };

  // ---------------------------------------------------------------- tooltips
  // One tooltip for the whole page, so none is clipped by a toolbar that scrolls. It names the control and shows its shortcut.
  var tipBox = null, tipTimer = 0, tipNode = null;
  function hideTip() { clearTimeout(tipTimer); tipNode = null; if (tipBox) { tipBox.hidden = true; } }
  function showTip(n) {
    var t = n.getAttribute("data-tip"); if (!t || n.disabled && false) { return; }
    if (!tipBox) { tipBox = el("div", "hc-tip"); tipBox.setAttribute("role", "tooltip"); tipBox.hidden = true; document.body.appendChild(tipBox); }
    tipBox.textContent = ""; tipBox.appendChild(el("span", "hc-tip-t", t)); var k = n.getAttribute("data-tipkey"); if (k) { tipBox.appendChild(el("kbd", "hc-tip-k", k)); }
    tipBox.hidden = false; tipNode = n;
    var r = n.getBoundingClientRect(), b = tipBox.getBoundingClientRect(), x = Math.max(6, Math.min(r.left + r.width / 2 - b.width / 2, window.innerWidth - b.width - 6)), y = r.bottom + 8;
    if (y + b.height > window.innerHeight - 4) { y = r.top - b.height - 8; }
    tipBox.style.left = x + "px"; tipBox.style.top = y + "px";
  }
  document.addEventListener("mouseover", function (e) {
    var n = e.target.closest ? e.target.closest("[data-tip]") : null; if (n === tipNode) { return; } hideTip();
    if (n && !(window.matchMedia && window.matchMedia("(pointer: coarse)").matches)) { tipTimer = setTimeout(function () { showTip(n); }, 350); }
  });
  document.addEventListener("focusin", function (e) { var n = e.target.closest ? e.target.closest("[data-tip]") : null; hideTip(); if (n && n.matches && n.matches(":focus-visible")) { showTip(n); } });
  ["mousedown", "keydown", "scroll", "wheel", "blur"].forEach(function (ev) { window.addEventListener(ev, hideTip, true); });
  // name a control: the tooltip, the screen-reader name and, for a shortcut, the key
  HC.tip = function (n, name, key) {
    n.setAttribute("data-tip", name); if (key) { n.setAttribute("data-tipkey", key); } else { n.removeAttribute("data-tipkey"); }
    n.setAttribute("aria-label", key ? name + " (" + key + ")" : name); n.removeAttribute("title"); return n;
  };
  // "Bold (Ctrl+B)" becomes a name and a key
  HC.split = function (t) { var m = /^(.*?)\s*\(([^()]+)\)$/.exec(t || ""); return m && /(Ctrl|Alt|Shift|Cmd|Esc|Tab|Enter|Delete|F\d)/.test(m[2]) ? [m[1], m[2]] : [t || "", ""]; };

  // ---------------------------------------------------------------- popovers (dropdown lists, palettes, the menu search)
  var pop = null;
  function closePop() { if (pop) { var p = pop; pop = null; p.panel.remove(); if (p.btn) { p.btn.classList.remove("on"); p.btn.setAttribute("aria-expanded", "false"); } if (p.onclose) { p.onclose(); } } }
  HC.closePop = closePop;
  function place(panel, btn, x, y) {
    var r = btn ? btn.getBoundingClientRect() : { left: x, right: x, top: y, bottom: y, width: 0 };
    panel.style.position = "fixed"; panel.style.left = "0px"; panel.style.top = "0px"; panel.style.maxHeight = (window.innerHeight - 16) + "px";
    var b = panel.getBoundingClientRect(), left = Math.max(6, Math.min(r.left, window.innerWidth - b.width - 6)), top = r.bottom + 4;
    if (top + b.height > window.innerHeight - 6) { top = Math.max(6, r.top - b.height - 4); if (top < 6 || r.top < b.height) { top = Math.max(6, window.innerHeight - b.height - 6); } }
    panel.style.left = left + "px"; panel.style.top = top + "px";
  }
  function openPop(btn, build, cls, onclose) {
    if (pop && pop.btn === btn) { closePop(); return null; }
    closePop();
    var panel = el("div", "hc-pop " + (cls || "")); build(panel); document.body.appendChild(panel);
    place(panel, btn); if (btn) { btn.classList.add("on"); btn.setAttribute("aria-expanded", "true"); }
    pop = { panel: panel, btn: btn, onclose: onclose }; return panel;
  }
  document.addEventListener("mousedown", function (e) { if (pop && !pop.panel.contains(e.target) && !(pop.btn && pop.btn.contains(e.target))) { closePop(); } }, true);
  document.addEventListener("keydown", function (e) { if (e.key === "Escape" && pop) { var b = pop.btn; closePop(); if (b) { b.focus(); } } });
  window.addEventListener("resize", closePop); window.addEventListener("scroll", function (e) { if (pop && !pop.panel.contains(e.target)) { closePop(); } }, true);

  // ---------------------------------------------------------------- toolbar buttons
  // A flat icon button. run is optional: when the control already has its own handler, restyle it with HC.flat instead.
  HC.btn = function (o) {
    var b = el("button", "hc-btn" + (o.cls ? " " + o.cls : "")); b.type = "button";
    if (o.icon) { b.appendChild(HC.icon(o.icon, o.size)); } else if (o.html) { b.innerHTML = o.html; }
    HC.tip(b, o.tip || o.label || "", o.key || "");
    b.addEventListener("mousedown", function (e) { e.preventDefault(); });
    if (o.run) { b.addEventListener("click", function (e) { if (b.disabled) { return; } o.run(e); }); }
    return b;
  };
  // restyle a control the editor already made and wired: the node, its listeners and its place in the editor stay, only the face changes
  HC.flat = function (n, o) {
    o = o || {}; var t = o.tip || ""; var keyed = HC.split(n.getAttribute("title") || n.getAttribute("aria-label") || n.textContent || "");
    if (!o.tip) { t = keyed[0]; }
    var key = o.key !== undefined ? o.key : keyed[1];
    n.setAttribute("data-hc-name", keyed[0] || t);
    n.classList.remove("ghost", "small", "primary"); n.classList.add("hc-btn");
    if (o.cls) { n.classList.add(o.cls); }
    if (o.icon) { n.textContent = ""; n.appendChild(HC.icon(o.icon, o.size)); } else if (o.html) { n.innerHTML = o.html; }
    HC.tip(n, t, key);
    return n;
  };
  HC.sep = function () { var s = el("span", "hc-sep"); s.setAttribute("role", "separator"); return s; };
  HC.setOn = function (n, on) { n.classList.toggle("on", !!on); n.setAttribute("aria-pressed", on ? "true" : "false"); };

  // ---------------------------------------------------------------- dropdown
  // opts: options [{v, t, css}] or a function returning them, value, text (what the button shows for a value), icon (icon only), width, tip, onpick(v, option), cls, current check
  HC.dropdown = function (o) {
    var b = el("button", "hc-dd" + (o.icon ? " hc-dd-ico" : "") + (o.cls ? " " + o.cls : "")); b.type = "button";
    b.setAttribute("aria-haspopup", "listbox"); b.setAttribute("aria-expanded", "false");
    var face = el("span", "hc-dd-face"), val = el("span", "hc-dd-val"); if (o.icon) { face.appendChild(HC.icon(o.icon)); if (o.swatch) { face.appendChild(el("span", "hc-bar")); } } else { face.appendChild(val); }
    b.appendChild(face); b.appendChild(HC.icon("chev", 12)); b.lastChild.className = "hc-ico hc-dd-chev";
    if (o.width) { b.style.width = o.width; }
    HC.tip(b, o.tip || "", o.key || "");
    var cur = o.value, api = { el: b };
    function list() { return typeof o.options === "function" ? o.options() : (o.options || []); }
    api.set = function (v, text) {
      cur = v; var t = text; if (t === undefined) { var m = list().filter(function (x) { return String(x.v) === String(v); })[0]; t = m ? m.t : (o.text ? o.text(v) : v); }
      val.textContent = o.text ? o.text(v, t) : (t === undefined || t === null ? "" : t); if (o.fontFace) { val.style.fontFamily = v || ""; }
    };
    api.get = function () { return cur; };
    b.addEventListener("mousedown", function (e) { e.preventDefault(); });
    b.addEventListener("click", function () {
      if (b.disabled) { return; }
      var items = list();
      var panel = openPop(b, function (p) {
        p.setAttribute("role", "listbox"); if (o.menuWidth) { p.style.minWidth = o.menuWidth; }
        items.forEach(function (x) {
          if (x === "|") { p.appendChild(el("div", "hc-msep")); return; }
          var r = el("button", "hc-opt" + (String(x.v) === String(cur) ? " on" : "")); r.type = "button"; r.setAttribute("role", "option"); r.setAttribute("aria-selected", String(x.v) === String(cur) ? "true" : "false");
          var ck = el("span", "hc-opt-ck"); if (String(x.v) === String(cur)) { ck.appendChild(HC.icon("check", 14)); } r.appendChild(ck);
          var lbl = el("span", "hc-opt-t", x.t); if (x.css) { lbl.style.cssText = x.css; } if (o.fontFace && x.v) { lbl.style.fontFamily = x.v; } r.appendChild(lbl); if (x.key) { r.appendChild(el("span", "hc-mi-key", x.key)); }
          r.addEventListener("mousedown", function (e) { e.preventDefault(); });
          r.addEventListener("click", function () { closePop(); api.set(x.v, x.t); if (o.onpick) { o.onpick(x.v, x); } });
          p.appendChild(r);
        });
        p.addEventListener("keydown", function (e) {
          var rs = Array.prototype.slice.call(p.querySelectorAll(".hc-opt")), k = rs.indexOf(document.activeElement);
          if (e.key === "ArrowDown") { e.preventDefault(); rs[(k + 1) % rs.length].focus(); } else if (e.key === "ArrowUp") { e.preventDefault(); rs[(k + rs.length - 1) % rs.length].focus(); }
        });
      }, "hc-list");
      if (panel) { var on = panel.querySelector(".hc-opt.on") || panel.querySelector(".hc-opt"); if (on) { on.focus({ preventScroll: true }); on.scrollIntoView({ block: "nearest" }); } }
    });
    b.addEventListener("keydown", function (e) { if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); b.click(); } });
    api.set(cur); return api;
  };

  // A select the editor made and reads: it stays in the page, hidden, as the source of truth; the dropdown on top of it shows its value and sets it.
  var valueD = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value"), indexD = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "selectedIndex");
  HC.adopt = function (sel, o) {
    o = o || {};
    var name = sel.getAttribute("aria-label") || sel.title || "";
    function opts() {
      return Array.prototype.map.call(sel.options, function (x) { return { v: x.value, t: x.textContent }; }).filter(function (x, i) { return !(o.skipFirst && i === 0); });
    }
    function shown() { var x = sel.options[sel.selectedIndex]; return x ? x.textContent : ""; }
    var dd = HC.dropdown({
      options: opts, value: sel.value, icon: o.icon, swatch: o.swatch, width: o.width, tip: o.tip || name, key: o.key || "", cls: o.cls, fontFace: o.fontFace, menuWidth: o.menuWidth,
      text: function (v, t) { return o.text ? o.text(shown(), v) : shown(); },
      onpick: function (v) { valueD.set.call(sel, v); sel.dispatchEvent(new Event("input", { bubbles: true })); sel.dispatchEvent(new Event("change", { bubbles: true })); sync(); }
    });
    function sync() { dd.set(sel.value, shown()); dd.el.disabled = sel.disabled; if (o.fontFace) { dd.el.querySelector(".hc-dd-val").style.fontFamily = sel.value || ""; } }
    try {
      Object.defineProperty(sel, "value", { configurable: true, get: function () { return valueD.get.call(sel); }, set: function (v) { valueD.set.call(sel, v); sync(); } });
      Object.defineProperty(sel, "selectedIndex", { configurable: true, get: function () { return indexD.get.call(sel); }, set: function (v) { indexD.set.call(sel, v); sync(); } });
    } catch (e) { /* the select keeps its own value; the dropdown follows it on change */ }
    sel.addEventListener("change", sync);
    new MutationObserver(sync).observe(sel, { attributes: true, attributeFilter: ["disabled"], childList: true });
    sel.classList.add("hc-src"); sel.setAttribute("data-hc-name", name); sel.tabIndex = -1; sel.setAttribute("aria-hidden", "true");
    sel.parentNode.insertBefore(dd.el, sel); sync(); dd.el.setAttribute("data-hc-for", name);
    dd.refresh = sync; return dd;
  };

  // font size: minus, the size, plus, the way Google draws it
  HC.stepper = function (sel, o) {
    o = o || {}; var w = el("span", "hc-step"), dd;
    function nums() { return Array.prototype.map.call(sel.options, function (x, i) { return { i: i, v: x.value }; }).filter(function (x) { return x.v !== "" && !isNaN(parseFloat(x.v)); }); }
    function go(d) {
      var n = nums(), cur = parseFloat(sel.value), at = -1, i;
      if (isNaN(cur)) { cur = o.start || 11; }
      if (d > 0) { for (i = 0; i < n.length; i++) { if (parseFloat(n[i].v) > cur) { at = i; break; } } } else { for (i = n.length - 1; i >= 0; i--) { if (parseFloat(n[i].v) < cur) { at = i; break; } } }
      if (at < 0) { return; } valueD.set.call(sel, n[at].v); sel.dispatchEvent(new Event("input", { bubbles: true })); sel.dispatchEvent(new Event("change", { bubbles: true }));
    }
    var minus = HC.btn({ icon: "minus", size: 14, tip: "Decrease font size", key: "Ctrl+Shift+,", cls: "hc-btn-sm", run: function () { go(-1); } }), plus = HC.btn({ icon: "plus", size: 14, tip: "Increase font size", key: "Ctrl+Shift+.", cls: "hc-btn-sm", run: function () { go(1); } });
    w.appendChild(minus); dd = HC.adopt(sel, { cls: "hc-dd-num", skipFirst: true, tip: o.tip || "Font size", text: function (t) { return t; } }); w.appendChild(dd.el); w.appendChild(plus);
    var chev = dd.el.querySelector(".hc-dd-chev"); if (chev) { chev.remove(); }
    return { el: w, dd: dd };
  };

  // the same stepper for a number input (Slides text size)
  HC.stepInput = function (inp, o) {
    o = o || {}; var w = el("span", "hc-step"), step = o.step || 1;
    function go(d) { var v = parseFloat(inp.value); if (isNaN(v)) { v = o.start || 24; } v = Math.max(o.min || 1, Math.min(o.max || 999, v + d * step)); inp.value = String(v); inp.dispatchEvent(new Event("input", { bubbles: true })); inp.dispatchEvent(new Event("change", { bubbles: true })); }
    var minus = HC.btn({ icon: "minus", size: 14, tip: "Decrease font size", cls: "hc-btn-sm", run: function () { go(-1); } }), plus = HC.btn({ icon: "plus", size: 14, tip: "Increase font size", cls: "hc-btn-sm", run: function () { go(1); } });
    inp.classList.add("hc-num"); HC.tip(inp, o.tip || "Font size", ""); inp.removeAttribute("data-tipkey");
    w.appendChild(minus); w.appendChild(inp); w.appendChild(plus);
    new MutationObserver(function () { minus.disabled = plus.disabled = inp.disabled; }).observe(inp, { attributes: true, attributeFilter: ["disabled"] });
    return { el: w };
  };

  // ---------------------------------------------------------------- color: icon with the chosen color as a bar under it, and a palette
  var PALETTE = [
    ["#000000", "#434343", "#666666", "#999999", "#b7b7b7", "#cccccc", "#d9d9d9", "#efefef", "#f3f3f3", "#ffffff"],
    ["#980000", "#ff0000", "#ff9900", "#ffff00", "#00ff00", "#00ffff", "#4a86e8", "#0000ff", "#9900ff", "#ff00ff"],
    ["#e6b8af", "#f4cccc", "#fce5cd", "#fff2cc", "#d9ead3", "#d0e0e3", "#c9daf8", "#cfe2f3", "#d9d2e9", "#ead1dc"],
    ["#dd7e6b", "#ea9999", "#f9cb9c", "#ffe599", "#b6d7a8", "#a2c4c9", "#a4c2f4", "#9fc5e8", "#b4a7d6", "#d5a6bd"],
    ["#cc4125", "#e06666", "#f6b26b", "#ffd966", "#93c47d", "#76a5af", "#6d9eeb", "#6fa8dc", "#8e7cc3", "#c27ba0"],
    ["#a61c00", "#cc0000", "#e69138", "#f1c232", "#6aa84f", "#45818e", "#3c78d8", "#3d85c6", "#674ea7", "#a64d79"],
    ["#5b0f00", "#660000", "#783f04", "#7f6000", "#274e13", "#0c343d", "#1c4587", "#073763", "#20124d", "#4c1130"]
  ];
  // the swatch grid, drawn into a container; pick(color) is called with the choice
  HC.palette = function (host, pick) {
    PALETTE.forEach(function (rowc) {
      var r = el("div", "hc-prow");
      rowc.forEach(function (c) { var s = el("button", "hc-swatch"); s.type = "button"; s.style.background = c; s.setAttribute("aria-label", c); s.setAttribute("data-tip", c); s.addEventListener("mousedown", function (e) { e.preventDefault(); }); s.addEventListener("click", function () { pick(c); }); r.appendChild(s); });
      host.appendChild(r);
    });
  };
  // set a color input and let the editor hear it
  HC.setColor = function (input, v) { input.value = v; input.dispatchEvent(new Event("input", { bubbles: true })); input.dispatchEvent(new Event("change", { bubbles: true })); };
  // input: the editor's own color input (kept, hidden); icon: the glyph; the bar under the glyph shows what the input holds
  HC.color = function (input, o) {
    o = o || {}; var wrap = el("span", "hc-color"), b = el("button", "hc-btn hc-btn-color"); b.type = "button"; b.setAttribute("aria-haspopup", "true"); b.setAttribute("aria-expanded", "false");
    var bar = el("span", "hc-bar"), ic = HC.icon(o.icon || "textcolor"); b.appendChild(ic); b.appendChild(bar);
    var name = o.tip || input.getAttribute("aria-label") || input.title || "Color"; HC.tip(b, name, o.key || "");
    function paint() { bar.style.background = input.value || "#000000"; }
    input.classList.add("hc-src"); input.tabIndex = -1; input.setAttribute("data-hc-name", name); input.setAttribute("aria-hidden", "true");
    function setv(v) { input.value = v; paint(); input.dispatchEvent(new Event("input", { bubbles: true })); input.dispatchEvent(new Event("change", { bubbles: true })); }
    input.addEventListener("input", paint); input.addEventListener("change", paint);
    b.addEventListener("mousedown", function (e) { e.preventDefault(); });
    b.addEventListener("click", function () {
      if (b.disabled) { return; }
      openPop(b, function (p) {
        p.classList.add("hc-palette");
        if (o.none) { var nb = el("button", "hc-opt hc-none", o.none); nb.type = "button"; nb.addEventListener("click", function () { closePop(); if (o.onnone) { o.onnone(); } }); p.appendChild(nb); }
        HC.palette(p, function (c) { closePop(); setv(c); });
        var cu = el("button", "hc-opt hc-custom"); cu.type = "button"; cu.appendChild(HC.icon("plus", 14)); cu.appendChild(el("span", "", "Custom")); cu.addEventListener("click", function () { closePop(); input.click(); }); p.appendChild(cu);
      }, "hc-pal");
    });
    new MutationObserver(function () { b.disabled = input.disabled; }).observe(input, { attributes: true, attributeFilter: ["disabled"] });
    wrap.appendChild(b); wrap.appendChild(input); paint(); wrap.hcBtn = b; wrap.hcInput = input; wrap.hcPaint = paint; return wrap;
  };

  // ---------------------------------------------------------------- the toolbar
  HC.toolbar = function (label) {
    var t = el("div", "hc-tb"); t.setAttribute("role", "toolbar"); t.setAttribute("aria-label", label || "Formatting");
    t.addEventListener("keydown", function (e) {
      if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") { return; }
      var all = Array.prototype.slice.call(t.querySelectorAll("button:not([disabled]):not(.hc-src)")).filter(function (x) { return x.offsetParent !== null; }), k = all.indexOf(document.activeElement);
      if (k < 0) { return; } e.preventDefault(); all[(k + (e.key === "ArrowRight" ? 1 : all.length - 1)) % all.length].focus();
    });
    return t;
  };

  // When the toolbar is narrower than its icons, the last ones move into a "More" panel (the same nodes, so nothing is cut off and nothing is rewired).
  HC.fit = function (t) {
    var more = HC.btn({ icon: "more", tip: "More", cls: "hc-more", run: function () { toggle(); } }), panel = el("div", "hc-pop hc-tb-over"), moved = [], raf = 0;
    more.hidden = true; more.classList.add("hc-more"); t.appendChild(more); panel.hidden = true;
    function toggle() { if (!panel.isConnected) { document.body.appendChild(panel); } panel.hidden = !panel.hidden; more.classList.toggle("on", !panel.hidden); if (!panel.hidden) { place(panel, more); } }
    function items() { return Array.prototype.filter.call(t.children, function (c) { return c !== more && !c.hidden && !c.classList.contains("hc-src") && !c.classList.contains("hc-right"); }); }
    function layout() {
      raf = 0;
      while (panel.firstChild) { t.insertBefore(panel.firstChild, more); }
      more.hidden = true; if (!t.clientWidth || t.hidden || window.innerWidth < 700) { return; }
      if (t.scrollWidth <= t.clientWidth + 1) { panel.hidden = true; return; }
      more.hidden = false; var it = items();
      while (t.scrollWidth > t.clientWidth + 1 && it.length) { panel.insertBefore(it.pop(), panel.firstChild); }
      it = items(); while (it.length && it[it.length - 1].classList.contains("hc-sep")) { panel.insertBefore(it.pop(), panel.firstChild); }
      if (!panel.firstChild) { more.hidden = true; panel.hidden = true; }
    }
    function soon() { if (!raf) { raf = requestAnimationFrame(layout); } }
    t.hcLayout = soon; new ResizeObserver(soon).observe(t); var mo = window.MutationObserver ? new MutationObserver(function () { soon(); }) : null; if (mo) { mo.observe(t, { childList: true }); var run = layout; layout = function () { run(); mo.takeRecords(); }; } window.addEventListener("resize", soon); if (document.fonts && document.fonts.ready) { document.fonts.ready.then(soon); }
    document.addEventListener("mousedown", function (e) { if (!panel.hidden && !panel.contains(e.target) && !more.contains(e.target) && !(pop && pop.panel.contains(e.target))) { panel.hidden = true; more.classList.remove("on"); } }, true);
    soon(); return soon;
  };

  // ---------------------------------------------------------------- the menu kit
  // o.canEdit(): whether the editor may change things; menus build rows with kit.row, kit.sub, kit.sep, kit.node and are mounted on a bar with kit.mount
  HC.menus = function (o) {
    var kit = { finder: [], bar: null, btns: [], panels: [] }, openMenu = null, ctxMenu = null;
    function can() { return o.canEdit ? o.canEdit() : true; }
    function closeMenus() { if (openMenu) { openMenu.panel.hidden = true; openMenu.btn.classList.remove("on"); openMenu.btn.setAttribute("aria-expanded", "false"); openMenu = null; } closeCtx(); }
    function closeCtx() { if (ctxMenu) { ctxMenu.remove(); ctxMenu = null; } }
    kit.close = closeMenus;
    function fitPanel(p, b) {
      p.style.position = ""; p.style.top = ""; p.style.left = ""; p.style.width = ""; p.style.maxHeight = "";
      if (window.innerWidth < 700) { var r = b.getBoundingClientRect(); p.style.position = "fixed"; p.style.top = r.bottom + "px"; p.style.left = "8px"; p.style.width = (window.innerWidth - 16) + "px"; p.style.maxHeight = (window.innerHeight - r.bottom - 12) + "px"; return; }
      var q = p.getBoundingClientRect(); if (q.right > window.innerWidth - 6) { p.style.left = "auto"; p.style.right = "0"; } else { p.style.right = ""; }
    }
    // a row: a label, the shortcut Google uses for it, and what it does; ro marks a row that works on a document you may only read
    kit.row = function (parent, label, key, run, ro, path, extra) {
      var r = el("div", "hc-mi"), b = el("button", "", ""); b.type = "button"; b.setAttribute("role", "menuitem");
      if (extra && extra.icon) { b.appendChild(el("span", "hc-mi-lead")).appendChild(HC.icon(extra.icon, 16)); } else { b.appendChild(el("span", "hc-mi-lead")); }
      b.appendChild(el("span", "hc-mi-label", label)); if (key) { b.appendChild(el("span", "hc-mi-key", key)); }
      if (!can() && !ro) { b.disabled = true; }
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("click", function () { closeMenus(); run(); });
      r.appendChild(b); parent.appendChild(r);
      if (path) { kit.finder.push({ path: path + " > " + label, label: label, menu: path.split(" > ")[0], run: run, off: b.disabled }); }
      return b;
    };
    kit.sep = function (parent) { if (parent.lastChild && !parent.lastChild.classList.contains("hc-msep")) { parent.appendChild(el("div", "hc-msep")); } };
    kit.sub = function (parent, label, build, path) {
      var r = el("div", "hc-mi hc-sub"), b = el("button", "", ""), sp = el("div", "hc-pop hc-subpanel"); b.type = "button"; b.setAttribute("aria-haspopup", "true"); sp.hidden = true; sp.setAttribute("role", "menu");
      b.appendChild(el("span", "hc-mi-lead")); b.appendChild(el("span", "hc-mi-label", label)); b.appendChild(HC.icon("chevr", 14)).classList.add("hc-mi-arrow");
      build(sp, (path ? path + " > " : "") + label);
      function show() {
        Array.prototype.forEach.call(parent.querySelectorAll(":scope > .hc-sub > .hc-subpanel"), function (x) { if (x !== sp) { x.hidden = true; } });
        sp.hidden = false;
        if (window.innerWidth >= 700) {
          var q = b.getBoundingClientRect(); sp.style.position = "fixed"; sp.style.left = (q.right - 4) + "px"; sp.style.top = (q.top - 6) + "px";
          var h = sp.getBoundingClientRect(); if (h.right > window.innerWidth - 4) { sp.style.left = Math.max(4, q.left - h.width + 4) + "px"; } if (h.bottom > window.innerHeight - 4) { sp.style.top = Math.max(4, window.innerHeight - h.height - 4) + "px"; }
        }
      }
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("mouseenter", function () { if (window.innerWidth >= 700) { show(); } });
      b.addEventListener("click", function (e) { e.stopPropagation(); if (sp.hidden) { show(); } else { sp.hidden = true; } });
      r.addEventListener("mouseleave", function (e) { if (window.innerWidth >= 700 && !sp.contains(e.relatedTarget)) { sp.hidden = true; } });
      r.appendChild(b); r.appendChild(sp); parent.appendChild(r); return sp;
    };
    // a control the editor already has, as a menu row: a button is pressed, a list opens as the choices it offers, a color well opens its palette
    kit.node = function (parent, n, label, key, path) {
      if (!n) { return null; }
      var l = label || HC.split(n.getAttribute("data-hc-name") || n.getAttribute("aria-label") || n.title || n.textContent)[0] || n.textContent;
      if (n.tagName === "SELECT") { return kit.selSub(parent, l, n, path); }
      if (n.tagName === "INPUT" && n.type === "color") { return kit.colorSub(parent, l, n, path); }
      if (n.tagName === "LABEL") { var ci = n.querySelector("input"); if (ci) { return kit.colorSub(parent, l, ci, path); } }
      if (n.tagName === "INPUT") { return kit.row(parent, l, "", function () { n.focus(); }, false, path); }
      var rb = kit.row(parent, l, key || n.getAttribute("data-tipkey") || "", function () { if (!n.disabled) { n.click(); } }, true, path);
      // a control that shows it is on (a class or aria-pressed) shows it in the menu too
      function st() { rb.classList.toggle("on", n.classList.contains("sgon") || n.classList.contains("on") || n.getAttribute("aria-pressed") === "true"); } st();
      new MutationObserver(st).observe(n, { attributes: true, attributeFilter: ["class", "aria-pressed"] });
      return rb;
    };
    // a color: a flyout of swatches, and Custom for any other
    kit.colorSub = function (parent, label, input, path) {
      var shared = !!(input.closest && input.closest(".hc-color")); if (!shared) { input.classList.add("hc-wellin"); input.classList.remove("hc-src"); }
      var sp = kit.sub(parent, label, function (p) {
        p.classList.add("hc-palette"); HC.palette(p, function (c) { closeMenus(); HC.setColor(input, c); });
        var cu = el("button", "hc-opt hc-custom"); cu.type = "button"; cu.appendChild(HC.icon("plus", 14)); cu.appendChild(el("span", "", "Custom")); cu.addEventListener("click", function () { closeMenus(); input.click(); }); p.appendChild(cu);
      }, path);
      var sb = sp.parentNode; if (!shared) { sb.appendChild(input); } if (!can()) { sb.firstChild.disabled = true; } return sb;
    };
    kit.selSub = function (parent, label, sel, path, skip) {
      if (skip === undefined) { skip = !!(sel.options[0] && sel.options[0].value === "" && sel.options.length > 1); }
      return kit.sub(parent, label, function (sp, pth) {
        Array.prototype.forEach.call(sel.options, function (x, i) {
          if (i === 0 && skip) { return; }
          var b = kit.row(sp, x.textContent, "", function () { sel.value = x.value; sel.dispatchEvent(new Event("input", { bubbles: true })); sel.dispatchEvent(new Event("change", { bubbles: true })); }, false, pth);
          if (sel.selectedIndex === i) { b.classList.add("on"); }
        });
      }, path);
    };
    function openAt(m) { closeMenus(); m.panel.hidden = false; m.btn.classList.add("on"); m.btn.setAttribute("aria-expanded", "true"); openMenu = m; fitPanel(m.panel, m.btn); }
    // menus: [[name, function (panel, path) {...}], ...]; bar: where the titles go; keys: {f: 0, e: 1, ...} for Alt+letter
    kit.mount = function (bar, menus, keys) {
      kit.bar = bar; bar.classList.add("hc-menubar"); bar.setAttribute("role", "menubar");
      menus.forEach(function (mn) {
        var wrap = el("div", "hc-menu"), b = el("button", "hc-menubtn", mn[0]); b.type = "button"; b.setAttribute("aria-haspopup", "true"); b.setAttribute("aria-expanded", "false"); b.setAttribute("role", "menuitem"); wrap.setAttribute("role", "none");
        var p = el("div", "hc-pop hc-menupanel"); p.hidden = true; p.setAttribute("role", "menu");
        mn[1](p, mn[0]); while (p.lastChild && p.lastChild.classList.contains("hc-msep")) { p.removeChild(p.lastChild); }
        var m = { panel: p, btn: b, name: mn[0] }; kit.btns.push(b); kit.panels.push(m);
        b.addEventListener("mousedown", function (e) { e.preventDefault(); });
        b.addEventListener("click", function (e) { e.stopPropagation(); var was = openMenu && openMenu.panel === p; closeMenus(); if (!was) { openAt(m); } });
        b.addEventListener("mouseenter", function () { if (openMenu && openMenu.panel !== p) { openAt(m); } });
        b.openIt = function () { openAt(m); };
        wrap.appendChild(b); wrap.appendChild(p); bar.appendChild(wrap);
      });
      var sf = el("button", "hc-find"); sf.type = "button"; sf.setAttribute("role", "menuitem"); sf.appendChild(HC.icon("search", 15)); sf.appendChild(el("span", "hc-find-t", "Search the menus")); sf.appendChild(el("kbd", "hc-find-k", "Alt+/"));
      HC.tip(sf, "Search the menus", "Alt+/"); sf.addEventListener("click", function () { kit.openFinder(sf); }); bar.appendChild(sf); kit.findBtn = sf;
      bar.addEventListener("keydown", function (e) {
        var at = kit.btns.indexOf(document.activeElement);
        if (at >= 0) {
          if (e.key === "ArrowRight" || e.key === "ArrowLeft") { e.preventDefault(); var nb = kit.btns[(at + (e.key === "ArrowRight" ? 1 : kit.btns.length - 1)) % kit.btns.length]; nb.focus(); if (openMenu) { nb.click(); } }
          else if (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ") { e.preventDefault(); if (!openMenu || openMenu.btn !== document.activeElement) { document.activeElement.click(); } var f = openMenu && openMenu.panel.querySelector("button:not([disabled])"); if (f) { f.focus(); } }
          return;
        }
        if (!openMenu || !openMenu.panel.contains(document.activeElement)) { return; }
        // Left and Right from inside a menu go to the neighbouring menu, as in Docs
        if ((e.key === "ArrowRight" && !document.activeElement.parentNode.classList.contains("hc-sub")) || (e.key === "ArrowLeft" && !document.activeElement.closest(".hc-subpanel"))) {
          e.preventDefault(); var cur = kit.btns.indexOf(openMenu.btn), nb2 = kit.btns[(cur + (e.key === "ArrowRight" ? 1 : kit.btns.length - 1)) % kit.btns.length]; nb2.focus(); nb2.click(); return;
        }
        var scope = document.activeElement.closest(".hc-subpanel") || openMenu.panel;
        var items = Array.prototype.slice.call(scope.querySelectorAll(":scope > .hc-mi > button")).filter(function (x) { return !x.disabled; }), k = items.indexOf(document.activeElement);
        if (e.key === "ArrowDown") { e.preventDefault(); items[(k + 1) % items.length].focus(); }
        else if (e.key === "ArrowUp") { e.preventDefault(); items[(k + items.length - 1) % items.length].focus(); }
        else if (e.key === "ArrowRight" && document.activeElement.parentNode.classList.contains("hc-sub")) { e.preventDefault(); document.activeElement.click(); var s2 = document.activeElement.parentNode.querySelector(".hc-subpanel button:not([disabled])"); if (s2) { s2.focus(); } }
        else if (e.key === "ArrowLeft" && scope.classList.contains("hc-subpanel")) { e.preventDefault(); scope.hidden = true; scope.parentNode.querySelector(":scope > button").focus(); }
        else if (e.key === "Escape") { var b0 = openMenu.btn; closeMenus(); b0.focus(); }
      });
      document.addEventListener("click", function (e) { if (openMenu && !bar.contains(e.target)) { closeMenus(); } });
      document.addEventListener("keydown", function (e) {
        if (e.key === "Escape" && (openMenu || ctxMenu)) { closeMenus(); }
        if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && bar.isConnected) {
          var mi = keys ? keys[e.key.toLowerCase()] : undefined;
          if (mi !== undefined && kit.btns[mi] && e.key.length === 1) { e.preventDefault(); kit.btns[mi].openIt(); var f1 = openMenu && openMenu.panel.querySelector("button:not([disabled])"); if (f1) { f1.focus(); } }
          else if (e.key === "/") { e.preventDefault(); kit.openFinder(sf); }
        }
      });
    };
    // Alt+/: type a command, pick it. The field opens under the menu bar.
    kit.openFinder = function (anchor) {
      closeMenus();
      var items = kit.finder.slice(); (o.extraFinder ? o.extraFinder() : []).forEach(function (x) { items.push(x); });
      var panel = openPop(anchor || kit.bar, function (p) {
        p.classList.add("hc-finderbox"); var inp = el("input", "hc-finder-in"); inp.type = "search"; inp.placeholder = "Search the menus"; inp.setAttribute("aria-label", "Search the menus"); var list = el("div", "hc-finder-list"); list.setAttribute("role", "listbox");
        p.appendChild(inp); p.appendChild(list); var at = 0, shown = [];
        function draw() {
          var t = inp.value.trim().toLowerCase(); shown = items.filter(function (x) { return !x.off && (!t || x.path.toLowerCase().indexOf(t) >= 0); }).slice(0, 12); at = Math.min(at, Math.max(0, shown.length - 1)); list.textContent = "";
          shown.forEach(function (x, i) { var r = el("button", "hc-opt" + (i === at ? " on" : "")); r.type = "button"; r.setAttribute("role", "option"); r.appendChild(el("span", "hc-opt-t", x.label)); r.appendChild(el("span", "hc-mi-key", x.menu)); r.addEventListener("click", function () { closePop(); x.run(); }); list.appendChild(r); });
          if (!shown.length) { list.appendChild(el("div", "hc-empty", "No command by that name")); }
        }
        inp.addEventListener("input", function () { at = 0; draw(); });
        inp.addEventListener("keydown", function (e) {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); at = Math.max(0, Math.min(shown.length - 1, at + (e.key === "ArrowDown" ? 1 : -1))); draw(); }
          else if (e.key === "Enter" && shown[at]) { e.preventDefault(); var x = shown[at]; closePop(); x.run(); }
        });
        draw(); setTimeout(function () { inp.focus(); }, 0);
      }, "hc-finderpop");
      return panel;
    };
    // a right-click menu at the pointer
    kit.context = function (e, build) {
      e.preventDefault(); closeMenus(); closeCtx(); closePop();
      var m = el("div", "hc-pop hc-ctxmenu"); m.setAttribute("role", "menu"); build(m, "Context");
      while (m.lastChild && m.lastChild.classList.contains("hc-msep")) { m.removeChild(m.lastChild); }
      document.body.appendChild(m); ctxMenu = m; m.style.position = "fixed"; m.style.left = "0px"; m.style.top = "0px";
      var w = m.getBoundingClientRect(); m.style.left = Math.max(4, Math.min(e.clientX, window.innerWidth - w.width - 4)) + "px"; m.style.top = Math.max(4, Math.min(e.clientY, window.innerHeight - w.height - 4)) + "px";
      var f = m.querySelector("button:not([disabled])"); if (f) { f.focus({ preventScroll: true }); }
      m.addEventListener("keydown", function (ev) {
        var its = Array.prototype.slice.call(m.querySelectorAll(":scope > .hc-mi > button:not([disabled])")), k = its.indexOf(document.activeElement);
        if (ev.key === "ArrowDown") { ev.preventDefault(); its[(k + 1) % its.length].focus(); } else if (ev.key === "ArrowUp") { ev.preventDefault(); its[(k + its.length - 1) % its.length].focus(); } else if (ev.key === "Escape") { closeCtx(); }
      });
      return m;
    };
    kit.closeCtx = closeCtx;
    document.addEventListener("mousedown", function (e) { if (ctxMenu && !ctxMenu.contains(e.target)) { closeCtx(); } });
    window.addEventListener("scroll", function (e) { if (ctxMenu && !ctxMenu.contains(e.target)) { closeCtx(); } }, true);
    return kit;
  };

  // ---------------------------------------------------------------- Back
  // The arrow at the start of an editor's header goes back to where the person came from. That is history when the app moved here from one of its own
  // pages (history.state.d counts them, ui/src/lib/router.svelte.ts) or the browser loaded this page from a page of the same site (New in Files posts and
  // redirects, so the page before it is the referrer). A file opened straight from a link, a bookmark or another site has neither, so Back goes to the
  // editor's own list, through a link click so the app moves there without a reload.
  HC.goBack = function (list) {
    var st = window.history.state, d = st && typeof st.d === "number" ? st.d : 0, same = false;
    try { same = !!document.referrer && new URL(document.referrer).origin === window.location.origin; } catch (e) { same = false; }
    if ((d > 0 || same) && window.history.length > 1) { window.history.back(); return; }
    var a = el("a"); a.href = list; a.hidden = true; document.body.appendChild(a); a.click(); a.remove();
  };

  // ---------------------------------------------------------------- the header: the title edited where it is, and the small actions beside it
  // head: the editor's own header element (its form and links are read, then hidden); o: {home:{href,tip}, form, input, left:[btn], right:[btn], share:{href}, readonly title}
  HC.header = function (head, o) {
    var bar = el("div", "hc-head"); head.classList.add("hc-head-old");
    if (o.home) { var h = HC.btn({ icon: "back", tip: "Back", run: function () { HC.goBack(o.home.href); }, cls: "hc-head-home" }); h.setAttribute("data-editor-back", ""); h.setAttribute("data-list", o.home.href); bar.appendChild(h); }
    var tw = el("div", "hc-titlewrap");
    if (o.input) {
      var inp = o.input; inp.classList.add("hc-title"); inp.classList.remove("sheet-title", "write-title", "deck-title"); if (o.form) { var rb = o.form.querySelector("button"); if (rb) { rb.hidden = true; } }
      function save() { if (o.form && inp.value.trim() && inp.value !== inp.defaultValue) { o.form.requestSubmit(); } }
      inp.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); save(); inp.blur(); } else if (e.key === "Escape") { inp.value = inp.defaultValue; inp.blur(); } });
      inp.addEventListener("blur", save);
      var span = el("span", "hc-title-size"); function fit() { span.textContent = inp.value || " "; inp.style.width = Math.min(Math.max(span.offsetWidth + 16, 120), 520) + "px"; }
      tw.appendChild(inp); tw.appendChild(span); setTimeout(fit, 0); inp.addEventListener("input", fit); if (document.fonts && document.fonts.ready) { document.fonts.ready.then(fit); }
      HC.tip(inp, "Rename", ""); inp.setAttribute("aria-label", "Name. Click to rename, then press Enter.");
      if (o.form) { o.form.classList.add("hc-titleform"); o.form.insertBefore(tw, o.form.firstChild); bar.appendChild(o.form); } else { bar.appendChild(tw); }
    } else { var t = el("h1", "hc-title hc-title-ro", o.title || ""); tw.appendChild(t); bar.appendChild(tw); }
    (o.left || []).forEach(function (x) { bar.appendChild(x); });
    bar.appendChild(el("span", "hc-head-fill"));
    var right = el("div", "hc-head-right"); (o.right || []).forEach(function (x) { right.appendChild(x); });
    if (o.share) { var sh = el("a", "hc-share"); sh.href = o.share.href; sh.appendChild(HC.icon("users", 16)); sh.appendChild(el("span", "", "Share")); HC.tip(sh, o.share.tip || "Share and see who has access", ""); right.appendChild(sh); }
    bar.appendChild(right); head.parentNode.insertBefore(bar, head); head.hidden = true; return bar;
  };
  // an icon link in the header
  HC.iconLink = function (icon, tip, href) { var a = el("a", "hc-btn hc-link"); a.href = href; a.appendChild(HC.icon(icon)); HC.tip(a, tip, ""); return a; };
})();
