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
      case "c": case "fill": case "stroke": if (typeof v !== "string" || (v !== "" && !colorRE.test(v))) { throw new Error("bad"); } e[k] = v; return;
      case "al": if (v !== "" && v !== "l" && v !== "c" && v !== "r") { throw new Error("bad"); } e.al = v; return;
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
        if (sl.bg && !colorRE.test(sl.bg)) { throw new Error("bad"); }
        sl.els.forEach(function (e) { if (!validID(e.id)) { throw new Error("bad"); } });
        d.slides.splice(clamp(op.at || 0, 0, d.slides.length), 0, sl);
        break;
      }
      case "s-": i = slideAt(d, op.id); if (i >= 0) { d.slides.splice(i, 1); } break;
      case "s>": i = slideAt(d, op.id); if (i >= 0) { s = d.slides.splice(i, 1)[0]; d.slides.splice(clamp(op.to || 0, 0, d.slides.length), 0, s); } break;
      case "s~":
        i = slideAt(d, op.id);
        if (i < 0) { break; }
        if (op.bg !== undefined && op.bg !== null) { if (op.bg !== "" && !colorRE.test(op.bg)) { throw new Error("bad"); } d.slides[i].bg = op.bg; }
        if (op.notes !== undefined && op.notes !== null) { if (op.notes.length > 20000) { throw new Error("bad"); } d.slides[i].notes = op.notes; }
        break;
      case "e": case "e-": case "ez": {
        i = slideAt(d, op.sid);
        if (i < 0) { break; }
        s = d.slides[i];
        var id = op.t === "e" ? (op.el || {}).id : op.id, at = -1;
        s.els.forEach(function (e, k) { if (e.id === id) { at = k; } });
        if (op.t === "e-") { if (at >= 0) { s.els.splice(at, 1); } break; }
        if (op.t === "ez") { if (at >= 0) { var m = s.els.splice(at, 1)[0]; if (op.z === "back") { s.els.unshift(m); } else { s.els.push(m); } } break; }
        if (!validID(id)) { throw new Error("bad"); }
        var el;
        if (at >= 0) { el = s.els[at]; } else {
          var t = op.el.t;
          if ((t !== "text" && t !== "rect" && t !== "ellipse" && t !== "img") || s.els.length >= MAX_ELS) { throw new Error("bad"); }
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
