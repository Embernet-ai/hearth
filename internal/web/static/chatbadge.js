// The unread count for Chat, for the sites that carry Hearth's chat (EmberOps and Thoth). They keep this page in a hidden frame; it holds the
// person's own live stream and tells the parent the count the moment it changes, so their Chat entry shows the same badge Hearth does.
(function () {
  var parent = window.parent;
  if (!parent || parent === window) { return; }
  var target = "*";
  try { if (location.ancestorOrigins && location.ancestorOrigins.length) { target = location.ancestorOrigins[0]; } } catch (e) { /* any parent */ }
  var last = -1;
  function look() {
    fetch("/chat/api/unread", { credentials: "same-origin", headers: { Accept: "application/json" } })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (d) {
        if (!d || typeof d.unread !== "number" || d.unread === last) { return; }
        last = d.unread;
        parent.postMessage({ type: "hearth-chat-unread", unread: d.unread }, target);
      })
      .catch(function () { /* the next event or the minute tick tries again */ });
  }
  look();
  var es = new EventSource("/events");
  ["chat", "message", "inbox"].forEach(function (n) { es.addEventListener(n, look); });
  setInterval(look, 60000);
})();
