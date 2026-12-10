// Schedule & Time: send the phone's location with a clock-in or clock-out, and drag a shift to another day or person.
//
// Both are delegated from the document, so a page swapped in by the interface keeps working without rebinding anything.
// Neither replaces a form: the clock form posts without a location when the phone gives none (the punch is then flagged
// for the manager, never refused), and a drag fills in and submits the shift's own edit form, so the server decides
// and says why when it refuses.
(function () {
  // The clock: ask the device where it is, once, before the form goes.
  document.addEventListener("submit", function (ev) {
    var form = ev.target;
    if (!form || !form.matches || !form.matches("form[data-geo]") || form.dataset.geoDone === "1") { return; }
    if (!("geolocation" in navigator)) { return; }
    ev.preventDefault();
    var note = form.querySelector("[data-geo-note]");
    var send = function (pos) {
      if (pos) {
        form.elements.lat.value = pos.coords.latitude;
        form.elements.lng.value = pos.coords.longitude;
        form.elements.accuracy_m.value = pos.coords.accuracy;
      }
      form.dataset.geoDone = "1";
      if (form.requestSubmit) { form.requestSubmit(); } else { form.submit(); }
      // The flag only lets this one submit through; the interface keeps the same form after the page redraws, and a clock-out
      // must ask for the position again.
      setTimeout(function () { delete form.dataset.geoDone; }, 0);
    };
    if (note) { note.textContent = "Finding your location..."; }
    navigator.geolocation.getCurrentPosition(send, function () { send(null); },
      { enableHighAccuracy: true, timeout: 8000, maximumAge: 15000 });
  }, true);

  // The grid: drag a chip onto a cell.
  var dragging = null;
  document.addEventListener("dragstart", function (ev) {
    var chip = ev.target.closest ? ev.target.closest(".sched-chip[draggable='true']") : null;
    if (!chip) { return; }
    dragging = chip;
    ev.dataTransfer.setData("text/plain", chip.getAttribute("data-shift") || "");
    ev.dataTransfer.effectAllowed = "move";
  });
  document.addEventListener("dragend", function () {
    dragging = null;
    document.querySelectorAll(".sched-cell.drop").forEach(function (el) { el.classList.remove("drop"); });
  });
  document.addEventListener("dragover", function (ev) {
    var cell = ev.target.closest ? ev.target.closest(".sched-cell[data-row]") : null;
    if (!cell || !dragging) { return; }
    ev.preventDefault();
    cell.classList.add("drop");
  });
  document.addEventListener("dragleave", function (ev) {
    var cell = ev.target.closest ? ev.target.closest(".sched-cell[data-row]") : null;
    if (cell) { cell.classList.remove("drop"); }
  });
  document.addEventListener("drop", function (ev) {
    var cell = ev.target.closest ? ev.target.closest(".sched-cell[data-row]") : null;
    if (!cell || !dragging) { return; }
    ev.preventDefault();
    cell.classList.remove("drop");
    var form = dragging.querySelector("form[action$='/change']");
    dragging = null;
    if (!form) { return; }
    form.elements.date.value = cell.getAttribute("data-date");
    var row = cell.getAttribute("data-row") || "";
    var who = form.elements.person_id;
    if (who && row === "open") { who.value = ""; }
    if (who && row.indexOf("e:") === 0) { who.value = row.slice(2); }
    var pos = form.elements.position_id;
    if (pos && row.indexOf("p:") === 0) { pos.value = row.slice(2); }
    if (form.requestSubmit) { form.requestSubmit(); } else { form.submit(); }
  });
})();
