// Editing together. The server keeps one order of edits per document (internal/collab); this is the browser's half.
//
// A session holds the document as this browser sees it (the model), the revision it is settled at, and the edits typed
// but not yet confirmed. An edit goes to the server with the revision it was written against. Edits other people made
// arrive over the live stream, and the unconfirmed ones are rebased over them with the same rules the server uses.
// The text rules here are the ones in internal/collab/text.go, and internal/collab/testdata holds the answers both
// sides are held to.
(function () {
  "use strict";

  // ---- text: a list of splices {p,d,i}, positions in UTF-16 units, written against the text before the edit ----
  var Text = {
    apply: function (body, op) {
      var ss = (op.s || []).slice().sort(function (a, b) { return b.p - a.p; });
      for (var k = 0; k < ss.length; k++) {
        var s = ss[k];
        if (s.p < 0 || s.d < 0 || s.p + s.d > body.length) { throw new Error("edit does not fit"); }
        body = body.slice(0, s.p) + s.i + body.slice(s.p + s.d);
      }
      return body;
    },
    one: function (a, b, bFirst) {
      var bi = b.i.length, bEnd = b.p + b.d, delta = bi - b.d;
      function mapIns(x) {
        if (x < b.p) { return x; }
        if (x === b.p) { return bFirst ? b.p + bi : b.p; }
        if (x <= bEnd) { return b.p + bi; }
        return x + delta;
      }
      if (a.d === 0) { return [{ p: mapIns(a.p), d: 0, i: a.i }]; }
      var s = a.p, e = a.p + a.d, parts = [];
      if (s < b.p) { parts.push({ p: s, d: Math.min(e, b.p) - s, i: "" }); }
      if (e > bEnd) { var st = Math.max(s, bEnd); parts.push({ p: st + delta, d: e - st, i: "" }); }
      var ip = mapIns(s);
      function byPos(x, y) { return x.p !== y.p ? y.p - x.p : y.d - x.d; }
      if (a.i === "") { return parts.sort(byPos); }
      for (var k = 0; k < parts.length; k++) {
        if (parts[k].p === ip) { parts[k].i = a.i; return parts.sort(byPos); }
      }
      parts.push({ p: ip, d: 0, i: a.i });
      return parts.sort(byPos);
    },
    transform: function (a, b, bFirst) {
      var cur = (a.s || []).slice();
      var bs = (b.s || []).slice().sort(function (x, y) { return y.p - x.p; });
      for (var k = 0; k < bs.length; k++) {
        var next = [];
        for (var j = 0; j < cur.length; j++) { next = next.concat(Text.one(cur[j], bs[k], bFirst)); }
        cur = next;
      }
      return { s: cur.sort(function (x, y) { return y.p - x.p; }) };
    },
    diff: function (a, b) {
      var p = 0;
      while (p < a.length && p < b.length && a.charCodeAt(p) === b.charCodeAt(p)) { p++; }
      var ea = a.length, eb = b.length;
      while (ea > p && eb > p && a.charCodeAt(ea - 1) === b.charCodeAt(eb - 1)) { ea--; eb--; }
      if (ea === p && eb === p) { return { s: [] }; }
      return { s: [{ p: p, d: ea - p, i: b.slice(p, eb) }] };
    },
    // Fold b, written after a, into one edit when b lands inside or beside what a typed. Typing a word is one edit.
    compose: function (a, b) {
      if (a.s.length !== 1 || b.s.length !== 1) { return null; }
      var x = a.s[0], y = b.s[0];
      if (y.p >= x.p && y.p + y.d <= x.p + x.i.length) {
        var at = y.p - x.p;
        return { s: [{ p: x.p, d: x.d, i: x.i.slice(0, at) + y.i + x.i.slice(at + y.d) }] };
      }
      return null;
    },
    empty: function (op) { return !op.s || op.s.length === 0; }
  };

  // ---- edits kept through a lost connection ----
  // A kind that sets keep (the slide deck) stores, in this browser, the document as the server last settled it and the edits not yet
  // confirmed. A tab closed or reloaded while offline gets its edits back, and a deck opens with no signal and can be edited.
  // The edits are replayed over what the server did meanwhile by the ordinary path: fetch the edits since the stored revision, rebase
  // ours over them, send.
  var Keep = {
    db: function () {
      return new Promise(function (res, rej) {
        if (!window.indexedDB) { rej(new Error("no storage")); return; }
        var r = window.indexedDB.open("hearth-collab", 1);
        r.onupgradeneeded = function () { r.result.createObjectStore("docs"); };
        r.onsuccess = function () { res(r.result); };
        r.onerror = function () { rej(r.error); };
      });
    },
    get: function (id) {
      return Keep.db().then(function (db) {
        return new Promise(function (res) { var q = db.transaction("docs").objectStore("docs").get(id); q.onsuccess = function () { res(q.result || null); }; q.onerror = function () { res(null); }; });
      }).catch(function () { return null; });
    },
    put: function (id, v) {
      return Keep.db().then(function (db) {
        return new Promise(function (res) { var t = db.transaction("docs", "readwrite"); t.objectStore("docs").put(v, id); t.oncomplete = function () { res(true); }; t.onerror = function () { res(false); }; });
      }).catch(function () { return false; });
    }
  };

  // ---- a session over one document ----
  function Session(docId, adapter, hooks) {
    this.id = docId;
    this.a = adapter;
    this.h = hooks || {};
    this.rev = 0;
    this.model = null;
    // replay: a kind whose edits do not change each other's coordinates (cells, shapes) keeps the settled document and
    // the unsent edits apart, and shows the one replayed on the other. Every copy is then the server's document plus
    // its own unsent edits, whatever order things arrive in.
    this.replay = !!adapter.replay;
    this.confirmed = null;
    this.syncOp = null;
    this.pending = [];   // edits typed but not confirmed; the first is in flight once sent
    this.sent = false;
    this.busy = false;
    this.me = "";
    this.dead = false;
    this.timer = null;
    this.keepOn = !!adapter.keep;
    this.net = "online";
    this.lastN = 0;
    this.onEvent = this.onEvent.bind(this);
    this.onNet = this.onNet.bind(this);
    this.onLeave = this.onLeave.bind(this);
    this.onHidden = this.onHidden.bind(this);
    this.onClose = this.onClose.bind(this);
  }
  Session.prototype.fetchJSON = function (url, body) {
    var opt = { credentials: "same-origin", headers: { "Accept": "application/json" } };
    if (body !== undefined) { opt.method = "POST"; opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    var s = this;
    return fetch(url, opt).then(function (r) {
      // The sign-in has ended: the server answers 401, or an older server redirects to the sign-in page and fetch follows it to a page that is not JSON.
      // Say so once and stop calling, rather than ask every few seconds for good with nobody told.
      if (r.status === 401 || r.redirected) { s.signedOut(); return { status: 401, json: { error: "your sign-in has ended; sign in again" } }; }
      return r.json().then(function (j) { return { status: r.status, json: j }; });
    });
  };
  // One prompt however many sessions a page has: a line across the top with a way back in that returns to this page.
  Session.prototype.signedOut = function () {
    if (this.dead) { return; }
    this.stop();
    // Stopped is not lost: what is typed from here on still goes to this device, and the way back in restores it.
    this.gone = true;
    this.remember(true);
    this.h.signedOut && this.h.signedOut();
    var d = window.document || (typeof document !== "undefined" ? document : null);
    if (!d || !d.createElement || !d.body || (d.getElementById && d.getElementById("hearth-signin-again"))) { return; }
    var bar = d.createElement("div");
    bar.id = "hearth-signin-again";
    bar.setAttribute("role", "alert");
    bar.style.cssText = "position:fixed;top:0;left:0;right:0;z-index:2147483000;padding:.6rem 1rem;background:#1f2933;color:#fff;text-align:center;font:14px system-ui,sans-serif";
    var path = (window.location && window.location.pathname || "/") + (window.location && window.location.search || "");
    bar.appendChild(d.createTextNode("Your sign-in ended, so editing has paused. "));
    var a = d.createElement("a");
    a.href = "/login?next=" + encodeURIComponent(path);
    a.textContent = "Sign in again to keep editing";
    a.style.cssText = "color:#fff;font-weight:600;text-decoration:underline";
    bar.appendChild(a);
    d.body.insertBefore(bar, d.body.firstChild);
  };
  Session.prototype.start = function () {
    var s = this;
    function begin() {
      window.addEventListener("hearth:collab", s.onEvent);
      window.addEventListener("online", s.onNet); window.addEventListener("offline", s.onNet);
      // Leaving the page by any road keeps the unsent edits on this device right now, and a tab closed with edits still unsent asks first.
      window.addEventListener("pagehide", s.onLeave); window.addEventListener("beforeunload", s.onClose);
      if (window.document && window.document.addEventListener) { window.document.addEventListener("visibilitychange", s.onHidden); }
      s.presenceTimer = setInterval(function () { s.ping(); }, 4000);
    }
    return s.fetchJSON("/collab/" + s.id + "/open").then(function (r) {
      if (r.status !== 200) { throw new Error(r.json.error || "cannot open"); }
      s.rev = r.json.rev;
      s.model = s.a.parse(r.json.body);
      s.confirmed = s.model;
      s.version = r.json.version;
      var got = s.keepOn ? Keep.get(s.id) : Promise.resolve(null);
      return got.then(function (saved) {
        // edits an earlier visit never got to the server: put the document back as that visit last saw it, replay them, and catch up
        var again = saved && saved.ops && saved.ops.length && saved.rev <= s.rev;
        if (again) {
          try { s.confirmed = s.a.parse(saved.confirmed); s.pending = saved.ops.slice(); s.rev = saved.rev; s.restoring = true; s.quiet = s.pending.length; s.recompute(); } catch (e) { again = false; }
        }
        begin();
        s.h.opened && s.h.opened(s.model, r.json);
        if (again) { s.setNet("syncing"); s.pull(); } else { s.remember(); }
        s.ping();
        return s;
      });
    }, function (err) {
      // no connection: a deck seen before opens from what this browser kept
      // the service worker answers a lost connection with its own page, which is not JSON: that is no signal too
      if (!s.keepOn || !(err && (err.name === "TypeError" || err.name === "SyntaxError"))) { throw err; }
      return Keep.get(s.id).then(function (saved) {
        if (!saved || !saved.confirmed) { throw err; }
        s.rev = saved.rev; s.confirmed = s.a.parse(saved.confirmed); s.pending = (saved.ops || []).slice(); s.recompute();
        s.restoring = true; s.quiet = s.pending.length;
        begin();
        s.setNet("offline");
        s.h.opened && s.h.opened(s.model, { offline: true });
        if (s.pending.length) { s.schedule(); }
        return s;
      });
    });
  };
  Session.prototype.setNet = function (state) {
    var n = this.pending.length;
    if (state === this.net && n === this.lastN) { return; }
    this.net = state; this.lastN = n;
    this.h.net && this.h.net(state, n);
  };
  Session.prototype.onNet = function () {
    if (this.dead) { return; }
    if (navigator.onLine === false) { this.setNet("offline"); return; }
    this.pull(); this.ping();
  };
  // Keep this browser's copy current: the settled document and the unconfirmed edits, soon after either changes.
  Session.prototype.remember = function (now) {
    var s = this;
    if (!s.keepOn || (s.dead && !s.gone) || !s.confirmed) { return; }
    clearTimeout(s.kt);
    function put() {
      var ops = s.pending.filter(function (p) { return p !== s.syncOp; });
      return Keep.put(s.id, { at: Date.now(), rev: s.rev, confirmed: JSON.stringify(s.confirmed), ops: ops });
    }
    if (now) { return put(); }
    s.kt = setTimeout(put, s.pending.length ? 250 : 1500);
  };
  // The page is going away (closed, navigated, sent to the background): write the unsent edits to this device now, not after the wait, and try the server once more.
  Session.prototype.onLeave = function () {
    if (this.pending.length) { this.remember(true); }
  };
  Session.prototype.onHidden = function () {
    var d = window.document;
    if (d && d.visibilityState === "hidden") { this.onLeave(); if (!this.dead) { this.flush(); } }
  };
  // A tab closed while edits are still unsent: the browser asks the person to stay. Normally the last edit is confirmed a fraction of a second after it is typed.
  Session.prototype.onClose = function (ev) {
    if (!this.pending.length) { return; }
    this.remember(true);
    if (ev) { ev.preventDefault(); ev.returnValue = ""; }
    return "";
  };
  // Whether anything typed has not reached the server yet.
  Session.prototype.unsaved = function () { return this.pending.length; };
  Session.prototype.stop = function () {
    this.dead = true;
    window.removeEventListener("hearth:collab", this.onEvent);
    window.removeEventListener("online", this.onNet); window.removeEventListener("offline", this.onNet);
    window.removeEventListener("pagehide", this.onLeave); window.removeEventListener("beforeunload", this.onClose);
    if (window.document && window.document.removeEventListener) { window.document.removeEventListener("visibilitychange", this.onHidden); }
    clearInterval(this.presenceTimer);
    clearTimeout(this.timer);
  };
  Session.prototype.onEvent = function (ev) {
    var d = ev.detail || {};
    if (d.name === "presence") { this.h.peers && this.h.peers(d.peers || [], this.me); return; }
    if (d.name === "collab" && d.rev > this.rev) { this.pull(); }
  };
  // Another browser's edits, fetched when the stream says the revision moved, or after our own edit settled.
  Session.prototype.pull = function () {
    var s = this;
    if (s.busy || s.dead) { s.again = true; return; }
    s.busy = true;
    s.fetchJSON("/collab/" + s.id + "/ops?since=" + s.rev).then(function (r) {
      s.busy = false;
      if (r.status !== 200) {
        // the history this browser's copy was written against is gone: let go of the copy rather than reload into the same wall
        if (s.restoring) { s.restoring = false; s.pending = []; Keep.put(s.id, { at: Date.now(), rev: 0, confirmed: "", ops: [] }); }
        s.h.lost && s.h.lost(r.json); return;
      }
      s.restoring = false;
      s.me = r.json.me || s.me;
      (r.json.ops || []).forEach(function (o) { if (o.rev === s.rev + 1) { s.remote(o.op); s.rev = o.rev; } });
      s.setNet(s.pending.length ? "syncing" : "online");
      s.remember();
      if (s.again) { s.again = false; s.pull(); } else { s.flush(); }
    }).catch(function () { s.busy = false; s.setNet("offline"); });
  };
  // Take an edit somebody else committed: rebase ours over it, then apply it to the model and show it.
  Session.prototype.remote = function (op) {
    var a = this.a, r = op;
    if (this.replay) {
      this.confirmed = a.apply(this.confirmed, op);
      for (var j = 0; j < this.pending.length; j++) { this.pending[j] = a.transform(this.pending[j], op); }
      this.recompute();
      this.h.remote && this.h.remote(this.model, op);
      return;
    }
    for (var k = 0; k < this.pending.length; k++) {
      var mine = this.pending[k];
      var mine2 = a.transform(mine, r, true);
      r = a.transform(r, mine, false);
      this.pending[k] = mine2;
    }
    var before = this.model;
    this.model = a.apply(this.model, r);
    this.h.remote && this.h.remote(this.model, r, before);
  };
  Session.prototype.recompute = function () {
    var m = this.confirmed;
    for (var k = 0; k < this.pending.length; k++) {
      if (this.pending[k] === this.syncOp) { continue; }
      try { m = this.a.apply(m, this.pending[k]); } catch (e) { /* an edit that no longer fits is dropped by the server too */ }
    }
    this.model = m;
  };
  // An edit of a replay kind. It shows at once and goes to the server.
  Session.prototype.edit = function (op) {
    this.pending.push(op);
    this.recompute();
    this.h.remote && this.h.remote(this.model, null);
    this.setNet(this.net === "offline" ? "offline" : "syncing");
    this.remember();
    this.schedule();
  };
  // An edit that moves things under the others (rows, columns): wait for the rest to settle, send it alone, and show it
  // when the server has it, so no copy ever holds it in a different place than the server does.
  Session.prototype.editSync = function (op) {
    var s = this;
    return s.drain().then(function () {
      s.syncOp = op;
      s.pending.push(op);
      return s.flush();
    });
  };
  // The person changed the document: next is the whole model after their change.
  Session.prototype.local = function (next) {
    var op = this.a.diff(this.model, next);
    if (this.a.empty(op)) { return; }
    this.model = next;
    var last = this.pending.length - 1;
    if (last >= 0 && !(last === 0 && this.sent) && this.a.compose) {
      var c = this.a.compose(this.pending[last], op);
      if (c) { this.pending[last] = c; this.setNet(this.net === "offline" ? "offline" : "syncing"); this.schedule(); return; }
    }
    this.pending.push(op);
    this.setNet(this.net === "offline" ? "offline" : "syncing");
    this.schedule();
  };
  Session.prototype.schedule = function () {
    var s = this;
    clearTimeout(s.timer);
    s.timer = setTimeout(function () { s.flush(); }, 120);
  };
  Session.prototype.flush = function () {
    var s = this;
    if (s.dead || s.busy || s.sent || !s.pending.length) { return Promise.resolve(); }
    s.busy = true; s.sent = true;
    var op = s.pending[0];
    return s.fetchJSON("/collab/" + s.id + "/ops", { base: s.rev, op: op }).then(function (r) {
      s.busy = false; s.sent = false;
      if (r.status === 429 || r.status >= 500) {
        // told to slow down, or the server is busy or restarting: the edit stays and goes again in a moment, never dropped and never shown as refused
        s.setNet("offline"); s.remember(true);
        setTimeout(function () { s.flush(); }, 1500);
        return;
      }
      if (r.status !== 200) {
        if (r.json && r.json.reload) { s.h.lost && s.h.lost(r.json); return; }
        // an edit replayed from an earlier visit may already be on the server: refusing it again is no news to the person
        if (s.quiet > 0) { s.quiet--; } else { s.h.error && s.h.error(r.json && r.json.error); }
        var bad = s.pending.shift();
        if (bad === s.syncOp) { s.syncOp = null; }
        if (s.replay) { s.recompute(); s.h.remote && s.h.remote(s.model, null); }
        return;
      }
      // Edits that landed between our revision and this one come first, then ours settles.
      (r.json.missed || []).forEach(function (o) { s.remote(o.op); });
      var done = s.pending.shift();
      if (s.quiet > 0) { s.quiet--; }
      if (done === s.syncOp) { s.syncOp = null; }
      if (s.replay) { s.confirmed = s.a.apply(s.confirmed, r.json.op); s.recompute(); s.h.remote && s.h.remote(s.model, r.json.op); }
      s.rev = r.json.rev;
      s.version = r.json.version;
      s.setNet(s.pending.length ? "syncing" : "online");
      s.remember();
      s.h.settled && s.h.settled(s);
      if (s.again) { s.again = false; s.pull(); } else if (s.pending.length) { s.flush(); }
    }).catch(function () { s.busy = false; s.sent = false; s.setNet("offline"); setTimeout(function () { s.flush(); }, 1500); });
  };
  // Resolves when everything typed is confirmed, for a form about to be sent.
  Session.prototype.drain = function () {
    var s = this;
    return new Promise(function (resolve) {
      (function tick(n) {
        if (!s.pending.length && !s.busy) { resolve(); return; }
        if (n > 100) { resolve(); return; }
        s.flush().then(function () { setTimeout(function () { tick(n + 1); }, 60); });
      })(0);
    });
  };
  Session.prototype.ping = function () {
    var s = this;
    if (s.dead) { return; }
    var body = s.h.presence ? s.h.presence() : {};
    s.fetchJSON("/collab/" + s.id + "/presence", body).then(function (r) {
      if (r.status === 200) {
        if (s.net === "offline") { s.pull(); }
        s.me = r.json.me || s.me; s.h.peers && s.h.peers(r.json.peers || [], s.me);
        // The live signal can be missed (a dropped stream, a sleeping tab); the heartbeat says where the document is, so the next beat catches up.
        if (r.json.rev > s.rev) { s.pull(); }
      }
    }).catch(function () {});
  };

  // ---- the text adapter and the Markdown box ----
  var textAdapter = {
    parse: function (b) { return b; },
    apply: Text.apply, transform: Text.transform, diff: Text.diff, compose: Text.compose, empty: Text.empty
  };

  function plain(editor) { return editor.state.doc.textBetween(0, editor.state.doc.content.size, "\n", "\n"); }
  function plainAt(editor, pos) { return editor.state.doc.textBetween(0, pos, "\n", "\n").length; }
  function posAt(editor, off) {
    var lo = 0, hi = editor.state.doc.content.size;
    while (lo < hi) { var mid = (lo + hi) >> 1; if (plainAt(editor, mid) < off) { lo = mid + 1; } else { hi = mid; } }
    return lo;
  }
  // Put text back in the editor and keep the caret on the words it was in, by looking for the text around it.
  function render(box, md) {
    var rich = box.hearthRich;
    if (!rich) {
      var a = box.selectionStart, b = box.selectionEnd;
      box.value = md;
      try { box.setSelectionRange(Math.min(a, md.length), Math.min(b, md.length)); } catch (e) { /* not focused */ }
      return;
    }
    // The editor changes only what differs and keeps the caret where it is; the old whole-text swap below is the way out.
    if (rich.applyRemote && rich.applyRemote(md)) { return; }
    var ed = rich.editor, st = ed.state.selection;
    var oldPlain = plain(ed), from = plainAt(ed, st.from), to = plainAt(ed, st.to), focused = ed.isFocused;
    ed.commands.setContent(md, { contentType: "markdown", emitUpdate: false });
    var np = plain(ed);
    function find(off) {
      var before = oldPlain.slice(Math.max(0, off - 14), off);
      if (!before) { return Math.min(off, np.length); }
      var best = -1, bestD = 1e9, i = np.indexOf(before);
      while (i >= 0) { var d = Math.abs(i + before.length - off); if (d < bestD) { bestD = d; best = i + before.length; } i = np.indexOf(before, i + 1); }
      return best < 0 ? Math.min(off, np.length) : best;
    }
    if (focused) {
      try { ed.commands.setTextSelection({ from: posAt(ed, find(from)), to: posAt(ed, find(to)) }); } catch (e) { /* out of range */ }
    }
  }

  function chips(box, peers, me) {
    var host = box.parentNode.querySelector(".collab-peers");
    if (!host) { host = document.createElement("div"); host.className = "collab-peers muted small"; box.parentNode.insertBefore(host, box); }
    var others = peers.filter(function (p) { return p.id !== me; });
    host.textContent = "";
    if (!others.length) { host.hidden = true; return; }
    host.hidden = false;
    others.forEach(function (p) {
      var c = document.createElement("span");
      c.className = "collab-chip"; c.style.borderColor = p.color; c.textContent = p.name;
      host.appendChild(c);
    });
    var t = document.createElement("span"); t.textContent = others.length === 1 ? " is editing this too" : " are editing this too";
    host.appendChild(t);
  }

  // Draw the other people's carets and selections in the rich editor, from the plain-text offsets they sent.
  function carets(box, peers, me) {
    var rich = box.hearthRich;
    if (!rich || !rich.setCarets) { return; }
    var ed = rich.editor, list = [];
    peers.forEach(function (p) {
      if (p.id === me || !p.sel || p.sel.length < 2) { return; }
      list.push({ from: posAt(ed, p.sel[0]), to: posAt(ed, p.sel[1]), color: p.color, name: p.name });
    });
    rich.setCarets(list);
  }

  function attachText(box) {
    if (box.hearthCollab) { return; }
    var form = box.form;
    var session = new Session(box.dataset.collab, textAdapter, {
      opened: function (model) {
        // The page was drawn a moment ago; the server's text is the truth.
        if (box.value !== model) { render(box, model); if (!box.hearthRich) { box.value = model; } }
        setVersion(session.version);
        var rich = box.hearthRich;
        if (rich) { rich.editor.on("selectionUpdate", caretMoved); rich.editor.on("update", caretMoved); }
        else { box.addEventListener("keyup", caretMoved); box.addEventListener("click", caretMoved); }
      },
      remote: function (model) { render(box, model); if (session.lastPeers) { carets(box, session.lastPeers, session.me); } },
      settled: function (s) { setVersion(s.version); },
      peers: function (peers, me) { chips(box, peers, me); session.lastPeers = peers; carets(box, peers, me); },
      presence: function () {
        var ed = box.hearthRich && box.hearthRich.editor;
        if (!ed) { return { sel: [box.selectionStart || 0, box.selectionEnd || 0] }; }
        return { sel: [plainAt(ed, ed.state.selection.from), plainAt(ed, ed.state.selection.to)] };
      },
      lost: function () { box.hearthCollab = null; session.stop(); window.dispatchEvent(new CustomEvent("hearth:refresh")); }
    });
    function setVersion(v) {
      var f = form && form.querySelector('input[name="version"]');
      if (f && v) { f.value = v; }
    }
    box.hearthCollab = session;
    var moved = null;
    // Tell the others where the caret is soon after it moves, not only on the heartbeat, so their view of it keeps up.
    function caretMoved() { if (moved || session.dead) { return; } moved = setTimeout(function () { moved = null; session.ping(); }, 350); }
    // Tell the others where the caret is soon after it moves, not only on the heartbeat, so their view of it keeps up.
    var moved = null;
    function caretMoved() { if (moved || session.dead) { return; } moved = setTimeout(function () { moved = null; session.ping(); }, 350); }
    box.addEventListener("input", function () { if (!session.dead && session.model !== null) { session.local(box.value); } });
    if (form) {
      // Saving sends the title and the text together; first let every typed edit settle and take the settled text.
      form.addEventListener("submit", function (ev) {
        if (form.hearthCollabGo || session.dead) { return; }
        ev.preventDefault(); ev.stopImmediatePropagation();
        session.drain().then(function () {
          box.value = session.model; setVersion(session.version);
          form.hearthCollabGo = true;
          if (form.requestSubmit) { form.requestSubmit(); } else { form.submit(); }
        });
      }, true);
    }
    session.start().catch(function () { box.hearthCollab = null; });
  }

  // The edit panel of a document sits in the page, opened by its Edit button, and closed again by Cancel or when a save reloads the page.
  function panelOpen(id, on) {
    var p = document.getElementById(id);
    if (!p) { return; }
    p.hidden = !on;
    if (on) { p.scrollIntoView({ block: "nearest" }); }
    scan();
  }
  document.addEventListener("click", function (ev) {
    var t = ev.target.closest && ev.target.closest("[data-open-panel],[data-close-panel]");
    if (!t) { return; }
    var pop = t.closest("[popover]");
    if (pop && pop.hidePopover) { try { pop.hidePopover(); } catch (e) { /* already closed */ } }
    if (t.hasAttribute("data-open-panel")) { panelOpen(t.getAttribute("data-open-panel"), true); } else { panelOpen(t.getAttribute("data-close-panel"), false); }
  });

  function scan() {
    document.querySelectorAll("textarea[data-collab]").forEach(function (box) {
      var pop = box.closest("[popover],[data-collab-panel]");
      var open = !pop || (pop.hasAttribute("popover") ? pop.matches(":popover-open") : !pop.hidden);
      if (open && !box.hearthCollab && box.isConnected) {
        // The rich editor attaches on the same pass; wait a tick so the session can render into it.
        setTimeout(function () { attachText(box); }, 50);
      }
      if (!open && box.hearthCollab) { box.hearthCollab.stop(); box.hearthCollab = null; }
    });
  }
  document.addEventListener("toggle", scan, true);
  document.addEventListener("hearth:load", scan);
  window.addEventListener("load", scan);

  window.HearthCollab = { Session: Session, Text: Text };
})();
