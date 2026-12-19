// The Notebook's wait. A question can take a while when the model has gone cold, so the button says it is working and counts the seconds.
(function () {
  "use strict";
  document.addEventListener("submit", function (ev) {
    var f = ev.target;
    if (!f || !f.matches || !f.matches("form[data-notebook-form]")) { return; }
    var btn = f.querySelector("button[type=submit]"), wait = f.querySelector("[data-notebook-wait]"), t = f.querySelector("[data-notebook-time]");
    if (btn) { btn.disabled = true; btn.textContent = "Working"; }
    if (wait) { wait.hidden = false; }
    var n = 0;
    setInterval(function () { n++; if (t) { t.textContent = n + " s"; } }, 1000);
  });
})();
