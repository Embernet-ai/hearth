"use strict";
// The script's world. Everything a script can touch is built here over three calls the host hands in: __host (a checked bridge),
// __log and __ui. There is no fetch, no timer, no file and no process: they are removed below and the engine has no way to add them.
(function (g) {
  var host = g.__host, logf = g.__log, uif = g.__ui;
  ["std", "os", "setTimeout", "setInterval", "clearTimeout", "clearInterval", "setImmediate", "require", "process", "fetch", "XMLHttpRequest", "WebSocket", "importScripts", "scriptArgs", "print"].forEach(function (n) {
    try { delete g[n]; } catch (e) { g[n] = undefined; }
  });
  delete g.__host; delete g.__log; delete g.__ui;
  function call(name, args) {
    var out = host(name, JSON.stringify(args === undefined ? null : args));
    if (out === "" || out === undefined) { return undefined; }
    return JSON.parse(out);
  }
  g.__call = call;
  function fmt(a) {
    return Array.prototype.map.call(a, function (x) {
      if (typeof x === "string") { return x; }
      try { return JSON.stringify(x); } catch (e) { return String(x); }
    }).join(" ");
  }
  g.console = {
    log: function () { logf("log", fmt(arguments)); }, info: function () { logf("info", fmt(arguments)); },
    warn: function () { logf("warn", fmt(arguments)); }, error: function () { logf("error", fmt(arguments)); },
  };
  g.Logger = { log: function () { logf("log", fmt(arguments)); } };
  var ui = function (o) { uif(JSON.stringify(o)); };
  g.UI = {
    alert: function (text, title) { ui({ type: "alert", text: String(text), title: title ? String(title) : "" }); },
    toast: function (text) { ui({ type: "toast", text: String(text) }); },
    // dialog: a form the page draws; when the person submits it, the page runs the function named in submit with the values.
    dialog: function (o) {
      if (!o || typeof o.submit !== "string") { throw new Error("UI.dialog needs submit: the name of the function to run"); }
      ui({ type: "dialog", title: String(o.title || ""), text: String(o.text || ""), fields: o.fields || [], submit: o.submit, label: String(o.label || "OK") });
    },
    // html: a sandboxed panel (sidebar or dialog). Its page reaches the script only through hearth.run(fn, args).
    html: function (o) {
      ui({ type: "html", title: String((o && o.title) || ""), html: String((o && o.html) || ""), sidebar: !!(o && o.sidebar), width: (o && o.width) | 0, height: (o && o.height) | 0 });
    },
    // menu: items the page adds to the document's menu bar; each runs a function by name.
    menu: function (name) {
      var items = [];
      var m = {
        item: function (label, fn) { items.push({ label: String(label), fn: String(fn) }); return m; },
        separator: function () { items.push({ sep: true }); return m; },
        add: function () { ui({ type: "menu", name: String(name), items: items }); },
      };
      return m;
    },
  };
  g.Session = { user: function () { return call("session.user"); } };
  g.Utilities = {
    formatDate: function (d, zone, pattern) { return call("util.formatDate", [d instanceof Date ? d.toISOString() : String(d), String(zone), String(pattern)]); },
    base64Encode: function (s) { return call("util.base64Encode", [String(s)]); },
    base64Decode: function (s) { return call("util.base64Decode", [String(s)]); },
    sha256: function (s) { return call("util.sha256", [String(s)]); },
    uuid: function () { return call("util.uuid"); },
    parseCsv: function (s, delim) { return call("util.parseCsv", [String(s), delim || ","]); },
    formatCsv: function (rows, delim) { return call("util.formatCsv", [rows, delim || ","]); },
    sleep: function (ms) { call("util.sleep", [ms | 0]); },
  };
  // Storage: a small key/value store that belongs to the script.
  g.Storage = {
    get: function (k) { return call("store.get", [String(k)]); },
    set: function (k, v) { call("store.set", [String(k), v]); },
    delete: function (k) { call("store.delete", [String(k)]); },
    keys: function () { return call("store.keys"); },
  };
  g.__invoke = function (name, argsJSON) {
    var f = g[name];
    if (typeof f !== "function") { throw new Error("function not found: " + name); }
    var r = f.apply(null, JSON.parse(argsJSON));
    return r;
  };
})(globalThis);
