// The slide deck's rules in the browser: applying an edit. Each rule is the one in internal/slides/deck.go;
// internal/collab/testdata/deck-vectors.json holds the answers both are tested against.
(function () {
  "use strict";
  var W = 1280, H = 720, MAX_SLIDES = 300, MAX_ELS = 300;
  var colorRE = /^#[0-9a-fA-F]{6}$/;
  function clone(x) { return JSON.parse(JSON.stringify(x)); }
  function validID(s) { return typeof s === "string" && s !== "" && s.length <= 40 && !/[ "<>&]/.test(s); }
  function clamp(i, lo, hi) { return Math.max(lo, Math.min(hi, i)); }
  function slideAt(d, id) { for (var i = 0; i < d.slides.length; i++) { if (d.slides[i].id === id) { return i; } } return -1; }
  function parse(body) {
    if (!body || !body.trim()) { return fresh("Untitled presentation"); }
    var d = JSON.parse(body);
    if (!(d.w >= 1) || !(d.h >= 1)) { d.w = W; d.h = H; }
    d.slides = d.slides || [];
    return d;
  }
  function fresh(title) {
    return { v: 1, w: W, h: H, slides: [{ id: "s1", els: [
      { id: "e1", t: "text", x: 100, y: 250, w: 1080, h: 130, text: title, size: 64, b: true, al: "c" },
      { id: "e2", t: "text", x: 100, y: 400, w: 1080, h: 70, text: "Click to add a subtitle", size: 28, c: "#666666", al: "c" }] }] };
  }
  var TYPES = { elbow: 1, curve: 1, text: 1, rect: 1, ellipse: 1, img: 1, round: 1, tri: 1, diamond: 1, star: 1, rarrow: 1, larrow: 1, pent: 1, hex: 1, oct: 1, plus: 1, chev: 1, uarrow: 1, darrow: 1, lrarrow: 1, trap: 1, para: 1, rtri: 1, star4: 1, star6: 1, call: 1, snip1: 1, snip2: 1, snipd: 1, rnd1: 1, rnd2: 1, rndd: 1, fold: 1, can: 1, cube: 1, pie: 1, chord: 1, heart: 1, bolt: 1, sun: 1, hept: 1, dec: 1, dodec: 1, ribbon: 1, udarrow: 1, qarrow: 1, barrow: 1, narrow: 1, parrow: 1, rcarrow: 1, lcarrow: 1, ucarrow: 1, dcarrow: 1, lrcarrow: 1, bup: 1, plaq: 1, wave: 1, dwave: 1, uturn: 1, circarrow: 1, ocall: 1, fdelay: 1, mplus: 1, mminus: 1, mmul: 1, mequal: 1, mnoteq: 1, fproc: 1, falt: 1, fdec: 1, fdata: 1, fterm: 1, fprep: 1, fman: 1, fmop: 1, foff: 1, fcard: 1, fcoll: 1, fext: 1, fmerge: 1, fdisp: 1, fdoc: 1, fconn: 1, fsum: 1, fdisk: 1, star7: 1, star8: 1, star10: 1, star12: 1, star16: 1, star24: 1, star32: 1, frame: 1, donut: 1, barc: 1, smile: 1, tear: 1, cloud: 1, moon: 1, carrow: 1, rrcall: 1, ccall: 1, fstored: 1, mdiv: 1, line: 1, arrow: 1, table: 1, video: 1, audio: 1, chart: 1, eq: 1 };
  var FX = { appear: 1, fade: 1, fly: 1, zoom: 1, spin: 1 };
  var TRANS = { "": 1, none: 1, fade: 1, slide: 1, zoom: 1, flip: 1, cube: 1, gallery: 1, dissolve: 1 };
  function validLink(s) { return s === "" || (s.length <= 2000 && /^(https:\/\/|http:\/\/|mailto:|#slide:)/.test(s) && !/[\\"<> \n]/.test(s)); }
  function validSnap(s) {
    if (s === "") { return true; }
    if (s.length > 40000) { return false; }
    var c; try { c = JSON.parse(s); } catch (x) { return false; }
    if (!c || (c.type !== "bar" && c.type !== "line" && c.type !== "pie") || !Array.isArray(c.labels) || c.labels.length > 200 || !Array.isArray(c.series) || c.series.length < 1 || c.series.length > 12) { return false; }
    var ok = true;
    c.labels.forEach(function (l) { if (typeof l !== "string" || l.length > 200) { ok = false; } });
    c.series.forEach(function (sr) { if (!sr || typeof sr.name !== "string" || sr.name.length > 200 || !Array.isArray(sr.v) || sr.v.length !== c.labels.length) { ok = false; return; } sr.v.forEach(function (n) { if (typeof n !== "number") { ok = false; } }); });
    return ok;
  }
  function validMedia(s) {
    if (s === "") { return true; }
    if (s.length > 2000 || /[\\"'<> \n\r]/.test(s)) { return false; }
    return s.indexOf("https://") === 0 || (s.charAt(0) === "/" && s.charAt(1) !== "/");
  }
  function validTable(s) {
    if (s === "") { return true; }
    if (s.length > 60000) { return false; }
    var t;
    try { t = JSON.parse(s); } catch (x) { return false; }
    if (!t || !Array.isArray(t.rows) || t.rows.length < 1 || t.rows.length > 50) { return false; }
    var cols = Array.isArray(t.rows[0]) ? t.rows[0].length : 0, ok = cols >= 1 && cols <= 20;
    t.rows.forEach(function (r) { if (!Array.isArray(r) || r.length !== cols) { ok = false; return; } r.forEach(function (c) { if (typeof c !== "string" || c.length > 2000) { ok = false; } }); });
    if (ok && t.cw !== undefined && t.cw !== null) {
      if (!Array.isArray(t.cw) || t.cw.length !== cols) { return false; }
      t.cw.forEach(function (w) { if (!(typeof w === "number" && w > 0 && w < 1000)) { ok = false; } });
    }
    if (ok && t.fl !== undefined && t.fl !== null) {
      if (typeof t.fl !== "object" || Array.isArray(t.fl) || Object.keys(t.fl).length > t.rows.length * cols) { return false; }
      Object.keys(t.fl).forEach(function (k) {
        var m = /^(\d+),(\d+)$/.exec(k);
        if (!m || +m[1] >= t.rows.length || +m[2] >= cols || String(+m[1]) !== m[1] || String(+m[2]) !== m[2] || !colorRE.test(t.fl[k])) { ok = false; }
      });
    }
    if (ok && t.mg !== undefined && t.mg !== null) {
      if (!Array.isArray(t.mg) || t.mg.length > 200) { return false; }
      var seen = {};
      t.mg.forEach(function (m) {
        if (!Array.isArray(m) || m.length !== 4 || !m.every(function (x) { return Number.isInteger(x); }) || m[0] < 0 || m[1] < 0 || m[2] < 1 || m[3] < 1 || m[2] * m[3] < 2 || m[0] + m[2] > t.rows.length || m[1] + m[3] > cols) { ok = false; return; }
        for (var r = m[0]; r < m[0] + m[2]; r++) { for (var c = m[1]; c < m[1] + m[3]; c++) { if (seen[r + "," + c]) { ok = false; } seen[r + "," + c] = 1; } }
      });
    }
    return ok;
  }
  function validCrop(s) {
    if (s === "") { return true; }
    var p = s.split(",");
    if (p.length !== 4) { return false; }
    var v = p.map(function (x) { return /^[0-9]*\.?[0-9]+$|^[0-9]+\.$/.test(x) ? parseFloat(x) : NaN; });
    for (var i = 0; i < 4; i++) { if (!(v[i] >= 0 && v[i] <= 0.9)) { return false; } }
    return v[0] + v[2] <= 0.9 && v[1] + v[3] <= 0.9;
  }
  var RECOLORS = ["", "sepia", "invert", "blue", "red", "green", "purple", "warm", "cool"];
  function num(v, lo, hi) { return typeof v === "number" && v >= lo && v <= hi; }
  function setField(e, k, v) {
    switch (k) {
      case "id": case "t": return;
      case "x": case "y": if (!num(v, -5000, 10000)) { throw new Error("bad"); } e[k] = v; return;
      case "w": case "h": if (!num(v, 1, 10000)) { throw new Error("bad"); } e[k] = v; return;
      case "size": if (!num(v, 6, 400)) { throw new Error("bad"); } e.size = v; return;
      case "sw": if (!num(v, 0, 50)) { throw new Error("bad"); } e.sw = v; return;
      case "text": if (typeof v !== "string" || v.length > 20000) { throw new Error("bad"); } e.text = v; return;
      case "b": case "i": case "u": if (typeof v !== "boolean") { throw new Error("bad"); } e[k] = v; return;
      case "c": case "fill": case "fill2": case "stroke": if (typeof v !== "string" || (v !== "" && !colorRE.test(v))) { throw new Error("bad"); } e[k] = v; return;
      case "gk": if (v !== "" && v !== "linear" && v !== "radial") { throw new Error("bad"); } e.gk = v; return;
      case "ga": if (!num(v, -360, 360)) { throw new Error("bad"); } e.ga = v; return;
      case "al": if (v !== "" && v !== "l" && v !== "c" && v !== "r") { throw new Error("bad"); } e.al = v; return;
      case "rot": if (!num(v, -360, 360)) { throw new Error("bad"); } e.rot = v; return;
      case "op": if (!num(v, 0, 1)) { throw new Error("bad"); } e.op = v; return;
      case "pb": case "pa": case "li": if (!num(v, 0, 400)) { throw new Error("bad"); } e[k] = v; return;
      case "fi": if (!num(v, -400, 400)) { throw new Error("bad"); } e.fi = v; return;
      case "bl": if (v !== "" && v !== "sup" && v !== "sub") { throw new Error("bad"); } e.bl = v; return;
      case "rc": if (RECOLORS.indexOf(v) < 0) { throw new Error("bad"); } e.rc = v; return;
      case "ca": case "cb": if (typeof v !== "string" || (v !== "" && !validID(v))) { throw new Error("bad"); } e[k] = v; return;
      case "cas": case "cbs": if (["", "t", "r", "b", "l"].indexOf(v) < 0) { throw new Error("bad"); } e[k] = v; return;
      case "ls": if (!num(v, 0, 4)) { throw new Error("bad"); } e.ls = v; return;
      case "font": if (typeof v !== "string" || (v !== "" && !/^[A-Za-z0-9 ._-]{1,60}$/.test(v))) { throw new Error("bad"); } e.font = v; return;
      case "st": case "ah": case "at": case "fx": case "fy": if (typeof v !== "boolean") { throw new Error("bad"); } e[k] = v; return;
      case "list": if (v !== "" && v !== "ul" && v !== "ol") { throw new Error("bad"); } e.list = v; return;
      case "va": if (v !== "" && v !== "t" && v !== "m" && v !== "b") { throw new Error("bad"); } e.va = v; return;
      case "fit": if (v !== "" && v !== "shrink") { throw new Error("bad"); } e.fit = v; return;
      case "wa": if (v !== "" && v !== "outline" && v !== "shadow" && v !== "glow" && v !== "gradient" && v !== "neon" && v !== "retro") { throw new Error("bad"); } e.wa = v; return;
      case "dash": if (v !== "" && v !== "dash" && v !== "dot") { throw new Error("bad"); } e.dash = v; return;
      case "br": case "ct": if (!num(v, -1, 1)) { throw new Error("bad"); } e[k] = v; return;
      case "gs": case "sh": if (typeof v !== "boolean") { throw new Error("bad"); } e[k] = v; return;
      case "mask": if (v !== "" && v !== "ellipse" && v !== "round" && v !== "tri" && v !== "diamond" && v !== "star") { throw new Error("bad"); } e.mask = v; return;
      case "cr": if (typeof v !== "string" || !validCrop(v)) { throw new Error("bad"); } e.cr = v; return;
      case "url": if (typeof v !== "string" || !validMedia(v)) { throw new Error("bad"); } e.url = v; return;
      case "vs": case "ve": if (!num(v, 0, 86400)) { throw new Error("bad"); } e[k] = v; return;
      case "auto": case "loop": if (typeof v !== "boolean") { throw new Error("bad"); } e[k] = v; return;
      case "sheet": case "cid": if (typeof v !== "string" || (v !== "" && !validID(v))) { throw new Error("bad"); } e[k] = v; return;
      case "snap": if (typeof v !== "string" || !validSnap(v)) { throw new Error("bad"); } e.snap = v; return;
      case "runs": {
        if (v === null || (Array.isArray(v) && v.length === 0)) { delete e.runs; return; }
        if (!Array.isArray(v) || v.length > 400) { throw new Error("bad"); }
        v.forEach(function (r) {
          if (!r || !(r.s >= 0) || !(r.e > r.s) || r.e > 20000 || (r.c && !colorRE.test(r.c)) || (r.size && !(r.size >= 6 && r.size <= 400)) || (r.font && !/^[A-Za-z0-9 ._-]{1,60}$/.test(r.font)) || (r.link && !validLink(r.link)) || (r.bl && r.bl !== "sup" && r.bl !== "sub")) { throw new Error("bad"); }
          ["b", "i", "u", "st"].forEach(function (k) { if (r[k] !== undefined && typeof r[k] !== "boolean") { throw new Error("bad"); } });
        });
        e.runs = clone(v); return;
      }
      case "tbl": if (typeof v !== "string" || !validTable(v)) { throw new Error("bad"); } e.tbl = v; return;
      case "g": if (typeof v !== "string" || (v !== "" && !validID(v))) { throw new Error("bad"); } e.g = v; return;
      case "link": if (typeof v !== "string" || !validLink(v)) { throw new Error("bad"); } e.link = v; return;
      case "alt": if (typeof v !== "string" || v.length > 500) { throw new Error("bad"); } e.alt = v; return;
      case "src": if (typeof v !== "string" || v.length > 900 * 1024 || (v !== "" && v.indexOf("data:image/") !== 0)) { throw new Error("bad"); } e.src = v; return;
    }
    throw new Error("bad");
  }
  // apply returns a new deck; the one it is given is left as it was.
  function apply(d0, op) {
    var d = clone(d0), i, s;
    switch (op.t) {
      case "s+": {
        var sl = op.slide;
        if (!sl || !validID(sl.id) || d.slides.length >= MAX_SLIDES || (sl.els || []).length > MAX_ELS) { throw new Error("bad"); }
        if (slideAt(d, sl.id) >= 0) { break; }
        sl = clone(sl); sl.els = sl.els || [];
        if ((sl.bg && !colorRE.test(sl.bg)) || !TRANS[sl.tr || ""] || (sl.bg2 && !colorRE.test(sl.bg2)) || (sl.bgk && sl.bgk !== "linear" && sl.bgk !== "radial") || (sl.bgimg && (sl.bgimg.length > 900 * 1024 || sl.bgimg.indexOf("data:image/") !== 0))) { throw new Error("bad"); }
        sl.els.forEach(function (e) { if (!validID(e.id)) { throw new Error("bad"); } });
        d.slides.splice(clamp(op.at || 0, 0, d.slides.length), 0, sl);
        break;
      }
      case "an": {
        i = slideAt(d, op.id);
        if (i < 0) { break; }
        var list = op.an || [], seen = {};
        if (list.length > MAX_ELS) { throw new Error("bad"); }
        list.forEach(function (a) {
          if (!validID(a.id) || !FX[a.fx] || (a.on !== "click" && a.on !== "with" && a.on !== "after") || seen[a.id]) { throw new Error("bad"); }
          seen[a.id] = 1;
        });
        d.slides[i].an = clone(list);
        if (!d.slides[i].an.length) { delete d.slides[i].an; }
        break;
      }
      case "sz": {
        if (!(op.w >= 400 && op.w <= 4000 && op.h >= 300 && op.h <= 4000)) { throw new Error("bad"); }
        var kx = op.w / d.w, ky = op.h / d.h, r1 = function (v) { return Math.round(v * 10) / 10; };
        d.slides.forEach(function (sl) { sl.els.forEach(function (e) { e.x = r1(e.x * kx); e.w = r1(e.w * kx); e.y = r1(e.y * ky); e.h = r1(e.h * ky); }); });
        d.w = op.w; d.h = op.h;
        break;
      }
      case "s-": i = slideAt(d, op.id); if (i >= 0) { d.slides.splice(i, 1); } break;
      case "s>": i = slideAt(d, op.id); if (i >= 0) { s = d.slides.splice(i, 1)[0]; d.slides.splice(clamp(op.to || 0, 0, d.slides.length), 0, s); } break;
      case "s~": {
        var tgt = null;
        if (op.id === "master") { d.master = d.master || { id: "master", els: [] }; tgt = d.master; }
        else if (typeof op.id === "string" && op.id.indexOf("ly:") === 0) {
          (d.layouts || []).forEach(function (l) { if (l.id === op.id.slice(3)) { tgt = l; } });
          if (!tgt) { break; }
        } else { i = slideAt(d, op.id); if (i < 0) { break; } tgt = d.slides[i]; }
        function bad() { throw new Error("bad"); }
        if (op.bg !== undefined && op.bg !== null && op.bg !== "" && !colorRE.test(op.bg)) { bad(); }
        if (op.bg2 !== undefined && op.bg2 !== null && op.bg2 !== "" && !colorRE.test(op.bg2)) { bad(); }
        if (op.bgk !== undefined && op.bgk !== null && op.bgk !== "" && op.bgk !== "linear" && op.bgk !== "radial") { bad(); }
        if (op.bga !== undefined && op.bga !== null && !(op.bga >= 0 && op.bga <= 360)) { bad(); }
        if (op.bgimg !== undefined && op.bgimg !== null && (op.bgimg.length > 900 * 1024 || (op.bgimg !== "" && op.bgimg.indexOf("data:image/") !== 0))) { bad(); }
        ["bg", "bg2", "bgk", "bgimg"].forEach(function (k) { if (op[k] !== undefined && op[k] !== null) { if (op[k] === "") { delete tgt[k]; } else { tgt[k] = op[k]; } } });
        if (op.bga !== undefined && op.bga !== null) { if (op.bga === 0) { delete tgt.bga; } else { tgt.bga = op.bga; } }
        if (tgt === d.master || tgt.els === undefined) { if (tgt === d.master) { break; } }
        if (op.id !== "master" && op.id.indexOf("ly:") === 0) {
          if (op.notes !== undefined && op.notes !== null) { if (op.notes.length > 120) { bad(); } tgt.name = op.notes; }
          break;
        }
        if (op.notes !== undefined && op.notes !== null) { if (op.notes.length > 20000) { bad(); } tgt.notes = op.notes; }
        if (op.tr !== undefined && op.tr !== null) { if (!TRANS[op.tr]) { bad(); } tgt.tr = op.tr; }
        if (op.skip !== undefined && op.skip !== null) { tgt.skip = !!op.skip; }
        break;
      }
      case "ly+": {
        var ls = op.slide;
        if (!ls || !validID(ls.id) || (ls.els || []).length > MAX_ELS || (ls.name || "").length > 120) { throw new Error("bad"); }
        (ls.els || []).forEach(function (e) { if (!validID(e.id) || !TYPES[e.t]) { throw new Error("bad"); } });
        if ((ls.bg && !colorRE.test(ls.bg)) || (ls.bg2 && !colorRE.test(ls.bg2)) || (ls.bgk && ls.bgk !== "linear" && ls.bgk !== "radial") || (ls.bgimg && (ls.bgimg.length > 900 * 1024 || ls.bgimg.indexOf("data:image/") !== 0))) { throw new Error("bad"); }
        d.layouts = d.layouts || [];
        var ln = { id: ls.id, name: ls.name || "", els: clone(ls.els || []) };
        ["bg", "bg2", "bgk", "bgimg", "bga"].forEach(function (k) { if (ls[k]) { ln[k] = ls[k]; } });
        if (!ln.name) { delete ln.name; }
        var at0 = -1; d.layouts.forEach(function (l, k) { if (l.id === ln.id) { at0 = k; } });
        if (at0 >= 0) { d.layouts[at0] = ln; break; }
        if (d.layouts.length >= 40) { throw new Error("bad"); }
        d.layouts.splice(clamp(op.at || 0, 0, d.layouts.length), 0, ln);
        break;
      }
      case "ly-": if (d.layouts) { d.layouts = d.layouts.filter(function (l) { return l.id !== op.id; }); if (!d.layouts.length) { delete d.layouts; } } break;
      case "sg+": {
        i = slideAt(d, op.sid);
        if (i < 0) { break; }
        var g = op.sg, sl = d.slides[i];
        if (!g || !validID(g.id) || !validID(g.el) || (g.name || "").length > 100 || (g.by || "").length > 80 || (sl.sg || []).length >= 200) { throw new Error("bad"); }
        if ((sl.sg || []).some(function (x) { return x.id === g.id; })) { break; }
        var tg = null; sl.els.forEach(function (e) { if (e.id === g.el) { tg = e; } });
        if (!tg) { break; }
        if (!g.del) {
          var probe = clone(tg);
          if (!g.patch || !Object.keys(g.patch).length) { throw new Error("bad"); }
          Object.keys(g.patch).forEach(function (k) { setField(probe, k, g.patch[k]); });
        }
        sl.sg = (sl.sg || []).concat([clone(g)]);
        break;
      }
      case "sg-": {
        i = slideAt(d, op.sid);
        if (i < 0) { break; }
        if (d.slides[i].sg) { d.slides[i].sg = d.slides[i].sg.filter(function (x) { return x.id !== op.id; }); if (!d.slides[i].sg.length) { delete d.slides[i].sg; } }
        break;
      }
      case "e": case "e-": case "ez": {
        if (op.sid === "master") { d.master = d.master || { id: "master", els: [] }; s = d.master; } else if (typeof op.sid === "string" && op.sid.indexOf("ly:") === 0) {
          s = null; (d.layouts || []).forEach(function (l) { if (l.id === op.sid.slice(3)) { s = l; } });
          if (!s) { break; }
        } else {
          i = slideAt(d, op.sid);
          if (i < 0) { break; }
          s = d.slides[i];
        }
        var id = op.t === "e" ? (op.el || {}).id : op.id, at = -1;
        s.els.forEach(function (e, k) { if (e.id === id) { at = k; } });
        if (op.t === "e-") { if (at >= 0) { s.els.splice(at, 1); } break; }
        if (op.t === "ez") { if (at >= 0) { var m = s.els.splice(at, 1)[0]; if (op.z === "back") { s.els.unshift(m); } else if (op.z === "bwd" || op.z === "fwd") { s.els.splice(clamp(op.z === "fwd" ? at + 1 : at - 1, 0, s.els.length), 0, m); } else { s.els.push(m); } } break; }
        if (!validID(id)) { throw new Error("bad"); }
        var el;
        if (at >= 0) { el = s.els[at]; } else {
          var t = op.el.t;
          if (!TYPES[t] || s.els.length >= MAX_ELS) { throw new Error("bad"); }
          el = { id: id, t: t, x: 0, y: 0, w: 100, h: 60 };
        }
        Object.keys(op.el).forEach(function (k) { setField(el, k, op.el[k]); });
        if (at >= 0) { s.els[at] = el; } else { s.els.push(el); }
        break;
      }
      default: throw new Error("bad");
    }
    return d;
  }
  function transform(op) { return op; }
  window.HearthDeck = { parse: parse, apply: apply, transform: transform, fresh: fresh, W: W, H: H };
})();
