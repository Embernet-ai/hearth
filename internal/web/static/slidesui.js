// The slides page: a filmstrip, a stage you place text, shapes, lines and pictures on, speaker notes, present mode with a presenter
// view, a slide sorter, undo, copy and paste, grouping, snapping, find and replace, printing, and the other people editing the same
// deck. The rules are deck.js; keeping every copy in step is collab.js.
(function () {
  "use strict";
  var D = window.HearthDeck, C = window.HearthCollab;

  function el(tag, cls, text) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (text !== undefined) { e.textContent = text; } return e; }
  function uid(p) { var a = new Uint8Array(6); if (window.crypto && window.crypto.getRandomValues) { window.crypto.getRandomValues(a); } else { for (var i = 0; i < 6; i++) { a[i] = Math.random() * 256; } } return p + Array.prototype.map.call(a, function (b) { return b.toString(36); }).join("").slice(0, 8); }
  function clone(x) { return JSON.parse(JSON.stringify(x)); }

  var FONTS = ["Calibri", "Arial", "Georgia", "Times New Roman", "Verdana", "Trebuchet MS", "Courier New", "Comic Sans MS", "Impact", "Roboto", "Open Sans", "Lato"];
  var TRANS = [["none", "No transition"], ["fade", "Fade"], ["slide", "Slide in"], ["zoom", "Zoom"], ["flip", "Flip"], ["cube", "Cube"], ["gallery", "Gallery"], ["dissolve", "Dissolve"]];
  var SHAPES = [["#Basic", "Basic"], ["rect", "Rectangle"], ["round", "Rounded rectangle"], ["ellipse", "Ellipse"], ["tri", "Triangle"], ["diamond", "Diamond"], ["star", "Star"], ["rarrow", "Right arrow"], ["larrow", "Left arrow"], ["pent", "Pentagon"], ["hex", "Hexagon"], ["oct", "Octagon"], ["plus", "Cross"], ["chev", "Chevron"], ["uarrow", "Up arrow"], ["darrow", "Down arrow"], ["lrarrow", "Left and right arrow"], ["trap", "Trapezoid"], ["para", "Parallelogram"], ["rtri", "Right triangle"], ["star4", "4-point star"], ["star6", "6-point star"], ["call", "Speech bubble"], ["#Shapes", "Shapes"], ["snip1", "Snip one corner rectangle"], ["snip2", "Snip two corner rectangle"], ["snipd", "Snip diagonal corner rectangle"], ["rnd1", "Round one corner rectangle"], ["rnd2", "Round two corner rectangle"], ["rndd", "Round diagonal corner rectangle"], ["fold", "Folded corner"], ["can", "Can"], ["cube", "Cube"], ["pie", "Pie"], ["chord", "Chord"], ["heart", "Heart"], ["bolt", "Lightning bolt"], ["sun", "Sun"], ["hept", "Heptagon"], ["dec", "Decagon"], ["dodec", "Dodecagon"], ["ribbon", "Ribbon"], ["plaq", "Plaque"], ["wave", "Wave"], ["dwave", "Double wave"], ["frame", "Frame"], ["donut", "Donut"], ["barc", "Block arc"], ["smile", "Smiley face"], ["tear", "Teardrop"], ["cloud", "Cloud"], ["moon", "Moon"], ["#Arrows", "Arrows"], ["udarrow", "Up and down arrow"], ["qarrow", "Four way arrow"], ["barrow", "Bent arrow"], ["narrow", "Notched right arrow"], ["parrow", "Pentagon arrow"], ["rcarrow", "Right arrow callout"], ["lcarrow", "Left arrow callout"], ["ucarrow", "Up arrow callout"], ["dcarrow", "Down arrow callout"], ["lrcarrow", "Left right arrow callout"], ["bup", "Bent up arrow"], ["uturn", "U turn arrow"], ["circarrow", "Circular arrow"], ["carrow", "Curved arrow"], ["#Callouts", "Callouts"], ["ocall", "Oval callout"], ["rrcall", "Rounded rectangular callout"], ["ccall", "Cloud callout"], ["#Flowchart", "Flowchart"], ["fdelay", "Delay"], ["fproc", "Process"], ["falt", "Alternate process"], ["fdec", "Decision"], ["fdata", "Data"], ["fterm", "Terminator"], ["fprep", "Preparation"], ["fman", "Manual input"], ["fmop", "Manual operation"], ["foff", "Off page connector"], ["fcard", "Card"], ["fcoll", "Collate"], ["fext", "Extract"], ["fmerge", "Merge"], ["fdisp", "Display"], ["fdoc", "Document"], ["fconn", "Connector"], ["fsum", "Summing junction"], ["fdisk", "Magnetic disk"], ["fstored", "Stored data"], ["#Equation", "Equation"], ["mplus", "Math plus"], ["mminus", "Math minus"], ["mmul", "Math multiply"], ["mequal", "Math equal"], ["mnoteq", "Math not equal"], ["mdiv", "Math divide"], ["#Stars", "Stars"], ["star7", "7-point star"], ["star8", "8-point star"], ["star10", "10-point star"], ["star12", "12-point star"], ["star16", "16-point star"], ["star24", "24-point star"], ["star32", "32-point star"]];
  var SIZES = [["1280x720", "Widescreen 16:9"], ["1024x768", "Standard 4:3"], ["1280x800", "Widescreen 16:10"], ["1600x900", "Large 16:9"], ["custom", "Custom size..."]];
  var LAYOUTS = {
    title: [["text", 100, 250, 1080, 130, "Click to add title", 64, true, "c"], ["text", 100, 400, 1080, 70, "Click to add a subtitle", 28, false, "c", "#666666"]],
    body: [["text", 80, 50, 1120, 100, "Click to add title", 44, true, "l"], ["text", 80, 180, 1120, 480, "Click to add text", 28, false, "l", "", "ul"]],
    section: [["text", 100, 280, 1080, 140, "Section title", 56, true, "l"]],
    two: [["text", 80, 50, 1120, 100, "Click to add title", 44, true, "l"], ["text", 80, 180, 540, 480, "Click to add text", 26, false, "l", "", "ul"], ["text", 660, 180, 540, 480, "Click to add text", 26, false, "l", "", "ul"]],
    caption: [["text", 80, 540, 1120, 90, "Click to add a caption", 30, false, "c", "#444444"]],
    blank: []
  };
  var THEMES = {
    light: { name: "Simple light", bg: "#ffffff", c: "#111111", font: "Calibri" },
    dark: { name: "Simple dark", bg: "#1e1e24", c: "#f1f3f5", font: "Calibri" },
    ember: { name: "Ember", bg: "#fff4e6", c: "#7a2e00", font: "Georgia" },
    ocean: { name: "Ocean", bg: "#e7f5ff", c: "#0b3d66", font: "Verdana" },
    paper: { name: "Paper", bg: "#f8f4e8", c: "#2b2b2b", font: "Times New Roman" }
  };
  var NUMKEYS = { sw: 0, rot: 0, op: 0, ls: 0, br: 0, ct: 0, size: 24, vs: 0, ve: 0, pb: 0, pa: 0, li: 0, fi: 0 };
  var BOOLKEYS = { b: 1, i: 1, u: 1, st: 1, ah: 1, at: 1, fx: 1, fy: 1, gs: 1, sh: 1, auto: 1, loop: 1 };

  // recolors: the matrix of each look, drawn through one hidden SVG of filters the page keeps
  var RECOLORS = [["sepia", "Sepia", "0.393 0.769 0.189 0 0  0.349 0.686 0.168 0 0  0.272 0.534 0.131 0 0  0 0 0 1 0"], ["invert", "Invert", "-1 0 0 0 1  0 -1 0 0 1  0 0 -1 0 1  0 0 0 1 0"], ["blue", "Blue", "0.2 0.2 0.2 0 0  0.3 0.3 0.3 0 0.1  0.5 0.5 0.5 0 0.3  0 0 0 1 0"], ["red", "Red", "0.6 0.6 0.6 0 0.2  0.15 0.15 0.15 0 0  0.1 0.1 0.1 0 0  0 0 0 1 0"], ["green", "Green", "0.15 0.15 0.15 0 0  0.6 0.6 0.6 0 0.2  0.15 0.15 0.15 0 0  0 0 0 1 0"], ["purple", "Purple", "0.5 0.5 0.5 0 0.1  0.15 0.15 0.15 0 0  0.6 0.6 0.6 0 0.2  0 0 0 1 0"], ["warm", "Warm", "1.1 0 0 0 0.05  0 1 0 0 0  0 0 0.85 0 0  0 0 0 1 0"], ["cool", "Cool", "0.85 0 0 0 0  0 1 0 0 0  0 0 1.1 0 0.05  0 0 0 1 0"]];
  function recolorDefs(inner) {
    return '<defs>' + RECOLORS.map(function (r) { return '<filter id="dk-rc-' + r[0] + '" color-interpolation-filters="sRGB"><feColorMatrix type="matrix" values="' + r[2] + '"/></filter>'; }).join("") + '</defs>';
  }
  function ensureRecolorDefs() {
    if (document.getElementById("dk-rc-defs")) { return; }
    var h = document.createElement("div"); h.id = "dk-rc-defs"; h.setAttribute("aria-hidden", "true"); h.style.cssText = "position:absolute;width:0;height:0;overflow:hidden";
    h.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0">' + recolorDefs() + "</svg>"; document.body.appendChild(h);
  }
  // a slide's background: a color, a gradient between two, a picture over them
  function bgOf(slide, m) { return (slide.bg || slide.bg2 || slide.bgimg || !m) ? slide : m; }
  function bgStyle(box, slide, m) {
    var b = bgOf(slide, m), c1 = b.bg || "#ffffff", layers = [];
    if (b.bgimg) { layers.push('url("' + b.bgimg + '")'); }
    if (b.bg2 && b.bgk) { layers.push(b.bgk === "radial" ? "radial-gradient(circle at 50% 50%, " + c1 + ", " + b.bg2 + ")" : "linear-gradient(" + ((b.bga || 0) + 90) + "deg, " + c1 + ", " + b.bg2 + ")"); }
    box.style.backgroundColor = c1;
    if (layers.length) { box.style.backgroundImage = layers.join(", "); box.style.backgroundSize = "cover"; box.style.backgroundPosition = "center"; box.style.backgroundRepeat = "no-repeat"; }
  }
  // ---- drawing ----
  function starPoints() {
    var p = [], i, a, r;
    for (i = 0; i < 10; i++) { r = i % 2 ? 19 : 50; a = -Math.PI / 2 + i * Math.PI / 5; p.push((50 + r * Math.cos(a)).toFixed(1) + "," + (52 + r * Math.sin(a)).toFixed(1)); }
    return p.join(" ");
  }
  function shapeLabel(t) { for (var i = 0; i < SHAPES.length; i++) { if (SHAPES[i][0] === t) { return SHAPES[i][1]; } } return ""; }
  var POLY = { snip1: "0,0 70,0 100,30 100,100 0,100", snip2: "15,0 85,0 100,15 100,100 0,100 0,15", snipd: "0,0 85,0 100,15 100,100 15,100 0,85", rnd1: "0,0 82,0 86.7,0.6 91,2.4 94.7,5.3 97.6,9 99.4,13.3 100,18 100,100 0,100", rnd2: "0,18 0.6,13.3 2.4,9 5.3,5.3 9,2.4 13.3,0.6 18,0 82,0 86.7,0.6 91,2.4 94.7,5.3 97.6,9 99.4,13.3 100,18 100,100 0,100", rndd: "0,18 0.6,13.3 2.4,9 5.3,5.3 9,2.4 13.3,0.6 18,0 100,0 100,82 99.4,86.7 97.6,91 94.7,94.7 91,97.6 86.7,99.4 82,100 0,100", fold: "0,0 100,0 100,72 72,100 0,100", can: "0,12 1,9.7 3.8,7.4 8.4,5.3 14.6,3.5 22.2,2 30.9,0.9 40.2,0.2 50,0 59.8,0.2 69.1,0.9 77.8,2 85.4,3.5 91.6,5.3 96.2,7.4 99,9.7 100,12 100,88 100,88 99,90.3 96.2,92.6 91.6,94.7 85.4,96.5 77.8,98 69.1,99.1 59.8,99.8 50,100 40.2,99.8 30.9,99.1 22.2,98 14.6,96.5 8.4,94.7 3.8,92.6 1,90.3 0,88", cube: "0,25 25,0 100,0 100,75 75,100 0,100", pie: "50,50 50,0 56.5,0.4 62.9,1.7 69.1,3.8 75,6.7 80.4,10.3 85.4,14.6 89.7,19.6 93.3,25 96.2,30.9 98.3,37.1 99.6,43.5 100,50 99.6,56.5 98.3,62.9 96.2,69.1 93.3,75 89.7,80.4 85.4,85.4 80.4,89.7 75,93.3 69.1,96.2 62.9,98.3 56.5,99.6 50,100 43.5,99.6 37.1,98.3 30.9,96.2 25,93.3 19.6,89.7 14.6,85.4 10.3,80.4 6.7,75 3.8,69.1 1.7,62.9 0.4,56.5 0,50", chord: "75,6.7 80.1,10.1 84.7,14 88.9,18.5 92.4,23.5 95.3,28.9 97.6,34.5 99.1,40.5 99.9,46.5 99.9,52.6 99.2,58.7 97.8,64.6 95.7,70.3 92.9,75.8 89.4,80.8 85.4,85.4 80.8,89.4 75.8,92.9 70.3,95.7 64.6,97.8 58.7,99.2 52.6,99.9 46.5,99.9 40.5,99.1 34.5,97.6 28.9,95.3 23.5,92.4 18.5,88.9 14,84.7 10.1,80.1 6.7,75", heart: "50,31.6 50.1,30.9 50.4,29.1 51.4,26.3 53.1,22.9 55.8,19.3 59.4,16 63.8,13.5 68.9,11.9 74.4,11.7 80,12.9 85.2,15.3 89.7,19 93.2,23.6 95.4,28.8 96.1,34.5 95.4,40.2 93.2,45.9 89.7,51.5 85.2,56.8 80,61.9 74.4,66.7 68.9,71.4 63.8,75.9 59.4,80.2 55.8,84.2 53.1,87.8 51.4,90.8 50.4,93.1 50.1,94.5 50,95 49.9,94.5 49.6,93.1 48.6,90.8 46.9,87.8 44.2,84.2 40.6,80.2 36.2,75.9 31.1,71.4 25.6,66.7 20,61.9 14.8,56.8 10.3,51.5 6.8,45.9 4.6,40.2 3.9,34.5 4.6,28.8 6.8,23.6 10.3,19 14.8,15.3 20,12.9 25.6,11.7 31.1,11.9 36.2,13.5 40.6,16 44.2,19.3 46.9,22.9 48.6,26.3 49.6,29.1 49.9,30.9", bolt: "40,0 15,50 40,50 25,100 85,38 55,38 75,0", sun: "50,0 59.3,15.2 75,6.7 75.5,24.5 93.3,25 84.8,40.7 100,50 84.8,59.3 93.3,75 75.5,75.5 75,93.3 59.3,84.8 50,100 40.7,84.8 25,93.3 24.5,75.5 6.7,75 15.2,59.3 0,50 15.2,40.7 6.7,25 24.5,24.5 25,6.7 40.7,15.2", hept: "50,0 89.1,18.8 98.7,61.1 71.7,95 28.3,95 1.3,61.1 10.9,18.8", dec: "50,0 79.4,9.5 97.6,34.5 97.6,65.5 79.4,90.5 50,100 20.6,90.5 2.4,65.5 2.4,34.5 20.6,9.5", dodec: "50,0 75,6.7 93.3,25 100,50 93.3,75 75,93.3 50,100 25,93.3 6.7,75 0,50 6.7,25 25,6.7", ribbon: "0,20 20,20 20,0 80,0 80,20 100,20 90,45 100,70 80,70 80,60 20,60 20,70 0,70 10,45", udarrow: "50,0 100,30 75,30 75,70 100,70 50,100 0,70 25,70 25,30 0,30", qarrow: "50,0 70,20 58,20 58,42 80,42 80,30 100,50 80,70 80,58 58,58 58,80 70,80 50,100 30,80 42,80 42,58 20,58 20,70 0,50 20,30 20,42 42,42 42,20 30,20", barrow: "0,100 0,45 10,25 30,12 60,12 60,0 100,25 60,50 60,38 35,38 25,48 25,100", narrow: "0,25 60,25 60,0 100,50 60,100 60,75 0,75 12,50", parrow: "0,0 70,0 100,50 70,100 0,100", rcarrow: "0,10 55,10 55,28 78,28 78,0 100,50 78,100 78,72 55,72 55,90 0,90", lcarrow: "100,10 45,10 45,28 22,28 22,0 0,50 22,100 22,72 45,72 45,90 100,90", ucarrow: "10,100 10,45 28,45 28,22 0,22 50,0 100,22 72,22 72,45 90,45 90,100", dcarrow: "10,0 90,0 90,55 72,55 72,78 100,78 50,100 0,78 28,78 28,55 10,55", lrcarrow: "0,50 20,22 20,38 35,38 35,10 65,10 65,38 80,38 80,22 100,50 80,78 80,62 65,62 65,90 35,90 35,62 20,62 20,78", bup: "0,62 62,62 62,22 40,22 75,0 100,22 85,22 85,100 0,100", plaq: "16,0 84,0 100,16 100,84 84,100 16,100 0,84 0,16", wave: "0,16 3.3,18.1 6.7,20.1 10,21.9 13.3,23.4 16.7,24.7 20,25.5 23.3,25.9 26.7,25.9 30,25.5 33.3,24.7 36.7,23.4 40,21.9 43.3,20.1 46.7,18.1 50,16 53.3,13.9 56.7,11.9 60,10.1 63.3,8.6 66.7,7.3 70,6.5 73.3,6.1 76.7,6.1 80,6.5 83.3,7.3 86.7,8.6 90,10.1 93.3,11.9 96.7,13.9 100,16 100,84 96.7,81.9 93.3,79.9 90,78.1 86.7,76.6 83.3,75.3 80,74.5 76.7,74.1 73.3,74.1 70,74.5 66.7,75.3 63.3,76.6 60,78.1 56.7,79.9 53.3,81.9 50,84 46.7,86.1 43.3,88.1 40,89.9 36.7,91.4 33.3,92.7 30,93.5 26.7,93.9 23.3,93.9 20,93.5 16.7,92.7 13.3,91.4 10,89.9 6.7,88.1 3.3,86.1 0,84", dwave: "0,16 2.5,19.1 5,21.9 7.5,24.1 10,25.5 12.5,26 15,25.5 17.5,24.1 20,21.9 22.5,19.1 25,16 27.5,12.9 30,10.1 32.5,7.9 35,6.5 37.5,6 40,6.5 42.5,7.9 45,10.1 47.5,12.9 50,16 52.5,19.1 55,21.9 57.5,24.1 60,25.5 62.5,26 65,25.5 67.5,24.1 70,21.9 72.5,19.1 75,16 77.5,12.9 80,10.1 82.5,7.9 85,6.5 87.5,6 90,6.5 92.5,7.9 95,10.1 97.5,12.9 100,16 100,84 97.5,80.9 95,78.1 92.5,75.9 90,74.5 87.5,74 85,74.5 82.5,75.9 80,78.1 77.5,80.9 75,84 72.5,87.1 70,89.9 67.5,92.1 65,93.5 62.5,94 60,93.5 57.5,92.1 55,89.9 52.5,87.1 50,84 47.5,80.9 45,78.1 42.5,75.9 40,74.5 37.5,74 35,74.5 32.5,75.9 30,78.1 27.5,80.9 25,84 22.5,87.1 20,89.9 17.5,92.1 15,93.5 12.5,94 10,93.5 7.5,92.1 5,89.9 2.5,87.1 0,84", uturn: "0,100 0,40 0.5,34.5 2.1,29.3 4.7,24.4 8.2,20.2 12.4,16.7 17.3,14.1 22.5,12.5 28,12 60,12 60,0 100,28 60,56 60,44 34,44 28,52 28,100", circarrow: "6.7,61.9 6,54.1 7,46.3 9.7,38.9 14,32.1 19.6,26.1 26.4,21.3 34.1,17.7 42.4,15.6 51,15 59.5,15.9 67.7,18.4 75.2,22.2 81.8,27.3 87.1,33.5 91,40.5 93.3,48.1 82,52 100,52 91,72 77.6,50.5 76.1,45.6 73.6,41 70.2,37 66.1,33.7 61.3,31.2 56.1,29.6 50.6,29 45.1,29.4 39.9,30.8 35,33.1 30.6,36.2 27.1,40.1 24.4,44.5 22.7,49.4 22,54.4 22.4,59.5", ocall: "28.1,79.7 22.6,77.1 17.6,74 13.1,70.3 9.1,66.2 5.9,61.7 3.3,56.9 1.4,51.9 0.3,46.7 0,41.4 0.5,36.2 1.7,31 3.8,26 6.5,21.3 10,16.8 14,12.8 18.7,9.3 23.8,6.2 29.3,3.8 35.2,1.9 41.3,0.6 47.6,0.1 53.8,0.1 60.1,0.9 66.1,2.2 71.9,4.3 77.4,6.9 82.4,10 86.9,13.7 90.9,17.8 94.1,22.3 96.7,27.1 98.6,32.1 99.7,37.3 100,42.6 99.5,47.8 98.3,53 96.2,58 93.5,62.7 90,67.2 86,71.2 30,94", fdelay: "0,0 50,0 59.8,1 69.1,3.8 77.8,8.4 85.4,14.6 91.6,22.2 96.2,30.9 99,40.2 100,50 99,59.8 96.2,69.1 91.6,77.8 85.4,85.4 77.8,91.6 69.1,96.2 59.8,99 50,100 0,100", mplus: "35,10 65,10 65,35 90,35 90,65 65,65 65,90 35,90 35,65 10,65 10,35 35,35", mminus: "10,35 90,35 90,65 10,65", mmul: "20,6 50,36 80,6 94,20 64,50 94,80 80,94 50,64 20,94 6,80 36,50 6,20", mequal: "10,20 90,20 90,42 10,42 10,20 10,58 90,58 90,80 10,80 10,58", mnoteq: "10,20 52,20 62,0 80,8 74,20 90,20 90,40 66,40 60,60 90,60 90,80 50,80 40,100 22,92 30,80 10,80 10,60 34,60 40,40 10,40", fproc: "0,0 100,0 100,100 0,100", falt: "0,18 0.6,13.3 2.4,9 5.3,5.3 9,2.4 13.3,0.6 18,0 82,0 86.7,0.6 91,2.4 94.7,5.3 97.6,9 99.4,13.3 100,18 100,82 99.4,86.7 97.6,91 94.7,94.7 91,97.6 86.7,99.4 82,100 18,100 13.3,99.4 9,97.6 5.3,94.7 2.4,91 0.6,86.7 0,82", fdec: "50,0 100,50 50,100 0,50", fdata: "20,0 100,0 80,100 0,100", fterm: "25,100 18.5,98.3 12.5,93.3 7.3,85.4 3.3,75 0.9,62.9 0,50 0.9,37.1 3.3,25 7.3,14.6 12.5,6.7 18.5,1.7 25,0 75,0 81.5,1.7 87.5,6.7 92.7,14.6 96.7,25 99.1,37.1 100,50 99.1,62.9 96.7,75 92.7,85.4 87.5,93.3 81.5,98.3 75,100", fprep: "20,0 80,0 100,50 80,100 20,100 0,50", fman: "0,20 100,0 100,100 0,100", fmop: "0,0 100,0 80,100 20,100", foff: "0,0 100,0 100,70 50,100 0,70", fcard: "25,0 100,0 100,100 0,100 0,25", fcoll: "0,0 100,0 0,100 100,100", fext: "50,0 100,100 0,100", fmerge: "0,0 100,0 50,100", fdisp: "0,50 20,0 70,0 77.8,1.7 85,6.7 91.2,14.6 96,25 99,37.1 100,50 99,62.9 96,75 91.2,85.4 85,93.3 77.8,98.3 70,100 20,100", fdoc: "0,0 100,0 100,82 95,85.1 90,87.9 85,90.1 80,91.5 75,92 70,91.5 65,90.1 60,87.9 55,85.1 50,82 45,78.9 40,76.1 35,73.9 30,72.5 25,72 20,72.5 15,73.9 10,76.1 5,78.9 0,82", fconn: "100,50 99,59.8 96.2,69.1 91.6,77.8 85.4,85.4 77.8,91.6 69.1,96.2 59.8,99 50,100 40.2,99 30.9,96.2 22.2,91.6 14.6,85.4 8.4,77.8 3.8,69.1 1,59.8 0,50 1,40.2 3.8,30.9 8.4,22.2 14.6,14.6 22.2,8.4 30.9,3.8 40.2,1 50,0 59.8,1 69.1,3.8 77.8,8.4 85.4,14.6 91.6,22.2 96.2,30.9 99,40.2 100,50", fsum: "100,50 99,59.8 96.2,69.1 91.6,77.8 85.4,85.4 77.8,91.6 69.1,96.2 59.8,99 50,100 40.2,99 30.9,96.2 22.2,91.6 14.6,85.4 8.4,77.8 3.8,69.1 1,59.8 0,50 1,40.2 3.8,30.9 8.4,22.2 14.6,14.6 22.2,8.4 30.9,3.8 40.2,1 50,0 59.8,1 69.1,3.8 77.8,8.4 85.4,14.6 91.6,22.2 96.2,30.9 99,40.2 100,50", fdisk: "0,12 1,9.7 3.8,7.4 8.4,5.3 14.6,3.5 22.2,2 30.9,0.9 40.2,0.2 50,0 59.8,0.2 69.1,0.9 77.8,2 85.4,3.5 91.6,5.3 96.2,7.4 99,9.7 100,12 100,88 100,88 99,90.3 96.2,92.6 91.6,94.7 85.4,96.5 77.8,98 69.1,99.1 59.8,99.8 50,100 40.2,99.8 30.9,99.1 22.2,98 14.6,96.5 8.4,94.7 3.8,92.6 1,90.3 0,88", star7: "50,0 63.9,21.2 89.1,18.8 81.2,42.9 98.7,61.1 75,70 71.7,95 50,82 28.3,95 25,70 1.3,61.1 18.8,42.9 10.9,18.8 36.1,21.2", star8: "50,0 63.8,16.7 85.4,14.6 83.3,36.2 100,50 83.3,63.8 85.4,85.4 63.8,83.3 50,100 36.2,83.3 14.6,85.4 16.7,63.8 0,50 16.7,36.2 14.6,14.6 36.2,16.7", star10: "50,0 61.7,13.9 79.4,9.5 80.7,27.7 97.6,34.5 88,50 97.6,65.5 80.7,72.3 79.4,90.5 61.7,86.1 50,100 38.3,86.1 20.6,90.5 19.3,72.3 2.4,65.5 12,50 2.4,34.5 19.3,27.7 20.6,9.5 38.3,13.9", star12: "50,0 60.9,9.4 75,6.7 79.7,20.3 93.3,25 90.6,39.1 100,50 90.6,60.9 93.3,75 79.7,79.7 75,93.3 60.9,90.6 50,100 39.1,90.6 25,93.3 20.3,79.7 6.7,75 9.4,60.9 0,50 9.4,39.1 6.7,25 20.3,20.3 25,6.7 39.1,9.4", star16: "50,0 58.6,6.8 69.1,3.8 74.4,13.4 85.4,14.6 86.6,25.6 96.2,30.9 93.2,41.4 100,50 93.2,58.6 96.2,69.1 86.6,74.4 85.4,85.4 74.4,86.6 69.1,96.2 58.6,93.2 50,100 41.4,93.2 30.9,96.2 25.6,86.6 14.6,85.4 13.4,74.4 3.8,69.1 6.8,58.6 0,50 6.8,41.4 3.8,30.9 13.4,25.6 14.6,14.6 25.6,13.4 30.9,3.8 41.4,6.8", star24: "50,0 56,4.4 62.9,1.7 67.6,7.5 75,6.7 78,13.5 85.4,14.6 86.5,22 93.3,25 92.5,32.4 98.3,37.1 95.6,44 100,50 95.6,56 98.3,62.9 92.5,67.6 93.3,75 86.5,78 85.4,85.4 78,86.5 75,93.3 67.6,92.5 62.9,98.3 56,95.6 50,100 44,95.6 37.1,98.3 32.4,92.5 25,93.3 22,86.5 14.6,85.4 13.5,78 6.7,75 7.5,67.6 1.7,62.9 4.4,56 0,50 4.4,44 1.7,37.1 7.5,32.4 6.7,25 13.5,22 14.6,14.6 22,13.5 25,6.7 32.4,7.5 37.1,1.7 44,4.4", star32: "50,0 54.6,3.2 59.8,1 63.6,5 69.1,3.8 72.2,8.5 77.8,8.4 79.8,13.7 85.4,14.6 86.3,20.2 91.6,22.2 91.5,27.8 96.2,30.9 95,36.4 99,40.2 96.8,45.4 100,50 96.8,54.6 99,59.8 95,63.6 96.2,69.1 91.5,72.2 91.6,77.8 86.3,79.8 85.4,85.4 79.8,86.3 77.8,91.6 72.2,91.5 69.1,96.2 63.6,95 59.8,99 54.6,96.8 50,100 45.4,96.8 40.2,99 36.4,95 30.9,96.2 27.8,91.5 22.2,91.6 20.2,86.3 14.6,85.4 13.7,79.8 8.4,77.8 8.5,72.2 3.8,69.1 5,63.6 1,59.8 3.2,54.6 0,50 3.2,45.4 1,40.2 5,36.4 3.8,30.9 8.5,27.8 8.4,22.2 13.7,20.2 14.6,14.6 20.2,13.7 22.2,8.4 27.8,8.5 30.9,3.8 36.4,5 40.2,1 45.4,3.2", frame: "0,0 100,0 100,100 0,100 0,0 14,14 14,86 86,86 86,14 14,14 0,0", donut: "100,50 99.4,57.8 97.6,65.5 94.6,72.7 90.5,79.4 85.4,85.4 79.4,90.5 72.7,94.6 65.5,97.6 57.8,99.4 50,100 42.2,99.4 34.5,97.6 27.3,94.6 20.6,90.5 14.6,85.4 9.5,79.4 5.4,72.7 2.4,65.5 0.6,57.8 0,50 0.6,42.2 2.4,34.5 5.4,27.3 9.5,20.6 14.6,14.6 20.6,9.5 27.3,5.4 34.5,2.4 42.2,0.6 50,0 57.8,0.6 65.5,2.4 72.7,5.4 79.4,9.5 85.4,14.6 90.5,20.6 94.6,27.3 97.6,34.5 99.4,42.2 100,50 100,50 74,50 73.7,46.2 72.8,42.6 71.4,39.1 69.4,35.9 67,33 64.1,30.6 60.9,28.6 57.4,27.2 53.8,26.3 50,26 46.2,26.3 42.6,27.2 39.1,28.6 35.9,30.6 33,33 30.6,35.9 28.6,39.1 27.2,42.6 26.3,46.2 26,50 26.3,53.8 27.2,57.4 28.6,60.9 30.6,64.1 33,67 35.9,69.4 39.1,71.4 42.6,72.8 46.2,73.7 50,74 53.8,73.7 57.4,72.8 60.9,71.4 64.1,69.4 67,67 69.4,64.1 71.4,60.9 72.8,57.4 73.7,53.8 74,50 74,50 100,50", barc: "0,50 0.3,44.8 1.1,39.6 2.4,34.5 4.3,29.7 6.7,25 9.5,20.6 12.8,16.5 16.5,12.8 20.6,9.5 25,6.7 29.7,4.3 34.5,2.4 39.6,1.1 44.8,0.3 50,0 55.2,0.3 60.4,1.1 65.5,2.4 70.3,4.3 75,6.7 79.4,9.5 83.5,12.8 87.2,16.5 90.5,20.6 93.3,25 95.7,29.7 97.6,34.5 98.9,39.6 99.7,44.8 100,50 76,50 75.9,47.3 75.4,44.6 74.7,42 73.8,39.4 72.5,37 71,34.7 69.3,32.6 67.4,30.7 65.3,29 63,27.5 60.6,26.2 58,25.3 55.4,24.6 52.7,24.1 50,24 47.3,24.1 44.6,24.6 42,25.3 39.4,26.2 37,27.5 34.7,29 32.6,30.7 30.7,32.6 29,34.7 27.5,37 26.2,39.4 25.3,42 24.6,44.6 24.1,47.3 24,50", smile: "100,50 99.4,57.8 97.6,65.5 94.6,72.7 90.5,79.4 85.4,85.4 79.4,90.5 72.7,94.6 65.5,97.6 57.8,99.4 50,100 42.2,99.4 34.5,97.6 27.3,94.6 20.6,90.5 14.6,85.4 9.5,79.4 5.4,72.7 2.4,65.5 0.6,57.8 0,50 0.6,42.2 2.4,34.5 5.4,27.3 9.5,20.6 14.6,14.6 20.6,9.5 27.3,5.4 34.5,2.4 42.2,0.6 50,0 57.8,0.6 65.5,2.4 72.7,5.4 79.4,9.5 85.4,14.6 90.5,20.6 94.6,27.3 97.6,34.5 99.4,42.2 100,50 100,50 42,38 41.5,34.6 39.9,31.6 37.7,29.7 35,29 32.3,29.7 30.1,31.6 28.5,34.6 28,38 28.5,41.4 30.1,44.4 32.3,46.3 35,47 37.7,46.3 39.9,44.4 41.5,41.4 42,38 42,38 100,50 72,38 71.5,34.6 69.9,31.6 67.7,29.7 65,29 62.3,29.7 60.1,31.6 58.5,34.6 58,38 58.5,41.4 60.1,44.4 62.3,46.3 65,47 67.7,46.3 69.9,44.4 71.5,41.4 72,38 72,38 100,50 20.5,53.2 21.8,58.3 24,63 27,67.3 30.7,71 35,74 39.7,76.2 44.8,77.5 50,78 55.2,77.5 60.3,76.2 65,74 69.3,71 73,67.3 76,63 78.2,58.3 79.5,53.2 71.7,51.5 70.7,54.8 69.1,58 66.9,60.9 64.1,63.3 61,65.3 57.5,66.8 53.8,67.7 50,68 46.2,67.7 42.5,66.8 39,65.3 35.9,63.3 33.1,60.9 30.9,58 29.3,54.8 28.3,51.5 20.5,53.2 100,50", tear: "100,50 99.6,56.5 98.3,62.9 96.2,69.1 93.3,75 89.7,80.4 85.4,85.4 80.4,89.7 75,93.3 69.1,96.2 62.9,98.3 56.5,99.6 50,100 43.5,99.6 37.1,98.3 30.9,96.2 25,93.3 19.6,89.7 14.6,85.4 10.3,80.4 6.7,75 3.8,69.1 1.7,62.9 0.4,56.5 0,50 0.4,43.5 1.7,37.1 3.8,30.9 6.7,25 10.3,19.6 14.6,14.6 19.6,10.3 25,6.7 30.9,3.8 37.1,1.7 43.5,0.4 50,0 100,0", cloud: "91,50 93.2,52.3 95.1,54.8 96.5,57.4 97.1,60.1 97.1,62.8 96.2,65.3 94.6,67.6 92.3,69.5 89.4,71.1 86.1,72.2 82.6,73 79,73.3 78.6,76.2 77.7,79 76.3,81.6 74.4,83.8 72,85.7 69.1,87 66,87.7 62.6,87.7 59.2,87.2 55.9,86.2 52.8,84.7 50,83 47.2,84.7 44.1,86.2 40.8,87.2 37.4,87.7 34,87.7 30.9,87 28,85.7 25.6,83.8 23.7,81.6 22.3,79 21.4,76.2 21,73.3 17.4,73 13.9,72.2 10.6,71.1 7.7,69.5 5.4,67.6 3.8,65.3 2.9,62.8 2.9,60.1 3.5,57.4 4.9,54.8 6.8,52.3 9,50 6.8,47.7 4.9,45.2 3.5,42.6 2.9,39.9 2.9,37.2 3.8,34.7 5.4,32.4 7.7,30.5 10.6,28.9 13.9,27.8 17.4,27 21,26.7 21.4,23.8 22.3,21 23.7,18.4 25.6,16.2 28,14.3 30.9,13 34,12.3 37.4,12.3 40.8,12.8 44.1,13.8 47.2,15.3 50,17 52.8,15.3 55.9,13.8 59.2,12.8 62.6,12.3 66,12.3 69.1,13 72,14.3 74.4,16.2 76.3,18.4 77.7,21 78.6,23.8 79,26.7 82.6,27 86.1,27.8 89.4,28.9 92.3,30.5 94.6,32.4 96.2,34.7 97.1,37.2 97.1,39.9 96.5,42.6 95.1,45.2 93.2,47.7", moon: "50,0 44.8,0.3 39.6,1.1 34.5,2.4 29.7,4.3 25,6.7 20.6,9.5 16.5,12.8 12.8,16.5 9.5,20.6 6.7,25 4.3,29.7 2.4,34.5 1.1,39.6 0.3,44.8 0,50 0.3,55.2 1.1,60.4 2.4,65.5 4.3,70.3 6.7,75 9.5,79.4 12.8,83.5 16.5,87.2 20.6,90.5 25,93.3 29.7,95.7 34.5,97.6 39.6,98.9 44.8,99.7 50,100 50,100 47.5,99.7 45,98.9 42.6,97.6 40.2,95.7 38,93.3 35.9,90.5 33.9,87.2 32.2,83.5 30.6,79.4 29.2,75 28.1,70.3 27.2,65.5 26.5,60.4 26.1,55.2 26,50 26.1,44.8 26.5,39.6 27.2,34.5 28.1,29.7 29.2,25 30.6,20.6 32.2,16.5 33.9,12.8 35.9,9.5 38,6.7 40.2,4.3 42.6,2.4 45,1.1 47.5,0.3 50,0", carrow: "0,0 7.8,0.5 15.5,2 23,4.6 30,8 36.5,12.4 42.4,17.6 47.6,23.5 52,30 55.4,37 58,44.5 59.5,52.2 60,60 75,60 95,60 65,92 35,60 55,60 40,60 39.7,54.8 38.6,49.6 37,44.7 34.6,40 31.7,35.6 28.3,31.7 24.4,28.3 20,25.4 15.3,23 10.4,21.4 5.2,20.3 0,20", rrcall: "0,14.8 0.6,10.9 2.4,7.4 5.3,4.3 9,2 13.3,0.5 18,0 82,0 86.7,0.5 91,2 94.7,4.3 97.6,7.4 99.4,10.9 100,14.8 100,67.2 99.4,71.1 97.6,74.6 94.7,77.7 91,80 86.7,81.5 82,82 70,82 28,100 40,82 18,82 13.3,81.5 9,80 5.3,77.7 2.4,74.6 0.6,71.1 0,67.2", ccall: "91,41 93.2,42.9 95.1,44.9 96.5,47.1 97.1,49.3 97.1,51.5 96.2,53.6 94.6,55.4 92.3,57 89.4,58.3 86.1,59.2 82.6,59.8 79,60.1 78.6,62.5 77.7,64.7 76.3,66.9 74.4,68.7 72,70.2 69.1,71.3 66,71.9 62.6,71.9 59.2,71.5 55.9,70.7 52.8,69.5 50,68.1 47.2,69.5 44.1,70.7 40.8,71.5 37.4,71.9 34,71.9 30.9,71.3 28,70.2 25.6,68.7 23.7,66.9 22.3,64.7 21.4,62.5 14,100 17.4,59.8 13.9,59.2 10.6,58.3 7.7,57 5.4,55.4 3.8,53.6 2.9,51.5 2.9,49.3 3.5,47.1 4.9,44.9 6.8,42.9 9,41 6.8,39.1 4.9,37.1 3.5,34.9 2.9,32.7 2.9,30.5 3.8,28.4 5.4,26.6 7.7,25 10.6,23.7 13.9,22.8 17.4,22.2 21,21.9 21.4,19.5 22.3,17.3 23.7,15.1 25.6,13.3 28,11.8 30.9,10.7 34,10.1 37.4,10.1 40.8,10.5 44.1,11.3 47.2,12.5 50,13.9 52.8,12.5 55.9,11.3 59.2,10.5 62.6,10.1 66,10.1 69.1,10.7 72,11.8 74.4,13.3 76.3,15.1 77.7,17.3 78.6,19.5 79,21.9 82.6,22.2 86.1,22.8 89.4,23.7 92.3,25 94.6,26.6 96.2,28.4 97.1,30.5 97.1,32.7 96.5,34.9 95.1,37.1 93.2,39.1", fstored: "15,0 100,0 85,50 100,100 15,100 18.7,90 22.1,80 24.7,70 26.4,60 27,50 26.4,40 24.7,30 22.1,20 18.7,10", mdiv: "10,42 50,42 50,31 50,31 44.5,29.5 40.5,25.5 39,20 40.5,14.5 44.5,10.5 50,9 55.5,10.5 59.5,14.5 61,20 59.5,25.5 55.5,29.5 50,31 50,31 50,42 90,42 90,58 50,58 50,69 50,69 55.5,70.5 59.5,74.5 61,80 59.5,85.5 55.5,89.5 50,91 44.5,89.5 40.5,85.5 39,80 40.5,74.5 44.5,70.5 50,69 50,69 50,58 10,58", tri: "50,0 100,100 0,100", diamond: "50,0 100,50 50,100 0,50", star: starPoints(), rarrow: "0,25 60,25 60,0 100,50 60,100 60,75 0,75", larrow: "100,25 40,25 40,0 0,50 40,100 40,75 100,75", pent: "50.0,0.0 97.6,34.5 79.4,90.5 20.6,90.5 2.4,34.5", hex: "25,0 75,0 100,50 75,100 25,100 0,50", oct: "30,0 70,0 100,30 100,70 70,100 30,100 0,70 0,30", plus: "35,0 65,0 65,35 100,35 100,65 65,65 65,100 35,100 35,65 0,65 0,35 35,35", chev: "0,0 70,0 100,50 70,100 0,100 30,50", uarrow: "25,100 25,40 0,40 50,0 100,40 75,40 75,100", darrow: "25,0 75,0 75,60 100,60 50,100 0,60 25,60", lrarrow: "0,50 30,0 30,25 70,25 70,0 100,50 70,100 70,75 30,75 30,100", trap: "20,0 80,0 100,100 0,100", para: "25,0 100,0 75,100 0,100", rtri: "0,0 100,100 0,100", star4: "50.0,0.0 64.1,35.9 100.0,50.0 64.1,64.1 50.0,100.0 35.9,64.1 0.0,50.0 35.9,35.9", star6: "50.0,0.0 64.0,25.8 93.3,25.0 78.0,50.0 93.3,75.0 64.0,74.2 50.0,100.0 36.0,74.2 6.7,75.0 22.0,50.0 6.7,25.0 36.0,25.8", call: "0,0 100,0 100,75 40,75 20,100 25,75 0,75" };
  function rgba(hex, op) {
    if (!hex || !op || op >= 1 || !/^#[0-9a-f]{6}$/i.test(hex)) { return hex; }
    return "rgba(" + parseInt(hex.slice(1, 3), 16) + "," + parseInt(hex.slice(3, 5), 16) + "," + parseInt(hex.slice(5, 7), 16) + "," + op + ")";
  }
  // a gradient fill: two colors, linear at an angle (0 left to right, 90 top to bottom) or radial
  function gradCSS(e) {
    if (!e.gk || !e.fill || !e.fill2) { return ""; }
    var a = rgba(e.fill, e.op), b = rgba(e.fill2, e.op);
    return e.gk === "radial" ? "radial-gradient(circle at 50% 50%, " + a + ", " + b + ")" : "linear-gradient(" + ((e.ga || 0) + 90) + "deg, " + a + ", " + b + ")";
  }
  function gradSVG(e, id) {
    var a = e.fill, b = e.fill2, op = e.op && e.op < 1 ? ' stop-opacity="' + e.op + '"' : "";
    var st = '<stop offset="0" stop-color="' + a + '"' + op + '/><stop offset="1" stop-color="' + b + '"' + op + "/>";
    return e.gk === "radial" ? '<defs><radialGradient id="' + id + '" cx="0.5" cy="0.5" r="0.5">' + st + "</radialGradient></defs>"
      : '<defs><linearGradient id="' + id + '" x1="0" y1="0" x2="1" y2="0" gradientTransform="rotate(' + (e.ga || 0) + ' .5 .5)">' + st + "</linearGradient></defs>";
  }
  function dashArr(e, sw) { return e.dash === "dot" ? sw + "," + sw * 2 : sw * 3 + "," + sw * 2; }
  // ---- text in runs: stretches of one item's text with their own style ----
  function runStyleAt(runs, p) {
    var v = {};
    (runs || []).forEach(function (r) {
      if (p < r.s || p >= r.e) { return; }
      ["b", "i", "u", "st"].forEach(function (k) { if (r[k] !== undefined) { v[k] = r[k]; } });
      if (r.c) { v.c = r.c; } if (r.size) { v.size = r.size; } if (r.font) { v.font = r.font; } if (r.link) { v.link = r.link; } if (r.bl) { v.bl = r.bl; }
    });
    return v;
  }
  function sameStyleObj(a, b) { return JSON.stringify(a) === JSON.stringify(b); }
  // the lines of an item's text, each cut into stretches of one style
  function segsOf(e) {
    var lines = String(e.text || "").split("\n"), pos = 0, out = [];
    lines.forEach(function (ln) {
      var segs = [], i = 0;
      while (i < ln.length) {
        var st = runStyleAt(e.runs, pos + i), j = i + 1;
        while (j < ln.length && sameStyleObj(runStyleAt(e.runs, pos + j), st)) { j++; }
        segs.push({ t: ln.slice(i, j), s: st }); i = j;
      }
      out.push(segs); pos += ln.length + 1;
    });
    return out;
  }
  function spanFor(seg) {
    var st = seg.s;
    if (!Object.keys(st).length) { return document.createTextNode(seg.t); }
    var sp = el(st.bl === "sup" ? "sup" : st.bl === "sub" ? "sub" : "span", "", seg.t), dec = [];
    if (st.bl) { sp.style.fontSize = "0.7em"; sp.style.lineHeight = "0"; sp.style.verticalAlign = st.bl === "sup" ? "super" : "sub"; }
    if (st.b !== undefined) { sp.style.fontWeight = st.b ? "700" : "400"; }
    if (st.i !== undefined) { sp.style.fontStyle = st.i ? "italic" : "normal"; }
    if (st.u) { dec.push("underline"); } if (st.st) { dec.push("line-through"); } if (st.link) { sp.dataset.link = st.link; if (!st.u) { dec.push("underline"); } }
    if (dec.length) { sp.style.textDecoration = dec.join(" "); }
    if (st.c) { sp.style.color = st.c; } if (st.size) { sp.style.fontSize = (st.bl ? st.size * 0.7 : st.size) + "px"; }
    if (st.font) { sp.style.fontFamily = '"' + st.font + '", Calibri, Carlito, Arial, sans-serif'; }
    return sp;
  }
  function paraStyle(p, e) {
    if (e.pb) { p.style.marginTop = e.pb + "px"; }
    if (e.pa) { p.style.marginBottom = e.pa + "px"; }
    if (e.li || e.fi) { p.style.paddingLeft = Math.max(0, e.li || 0) + "px"; p.style.textIndent = (e.fi || 0) + "px"; }
  }
  function fillText(t, e) {
    var lines = segsOf(e);
    if (e.list) {
      var l = el(e.list === "ol" ? "ol" : "ul", "dk-list");
      if (e.li || e.fi) { l.style.paddingLeft = (e.li || 0) + 24 + "px"; }
      lines.forEach(function (segs) { var li = el("li"); li.dataset.p = "1"; if (e.pb) { li.style.marginTop = e.pb + "px"; } if (e.pa) { li.style.marginBottom = e.pa + "px"; } if (e.fi) { li.style.textIndent = e.fi + "px"; } segs.forEach(function (sg) { li.appendChild(spanFor(sg)); }); l.appendChild(li); });
      t.appendChild(l); return;
    }
    // paragraph spacing and indents (and by-paragraph animation) need each paragraph as a block of its own
    if (e.pb || e.pa || e.li || e.fi || e._bp) {
      lines.forEach(function (segs) { var p = el("div", "dk-p"); p.dataset.p = "1"; paraStyle(p, e); if (!segs.length) { p.appendChild(document.createElement("br")); } segs.forEach(function (sg) { p.appendChild(spanFor(sg)); }); t.appendChild(p); });
      t.style.whiteSpace = "normal"; return;
    }
    lines.forEach(function (segs, k) { if (k) { t.appendChild(document.createTextNode("\n")); } segs.forEach(function (sg) { t.appendChild(spanFor(sg)); }); });
  }
  function rgbHex(c) { var m = /rgba?\((\d+),\s*(\d+),\s*(\d+)/.exec(c || ""); return m ? "#" + [m[1], m[2], m[3]].map(function (x) { return ("0" + (+x).toString(16)).slice(-2); }).join("") : ""; }
  // read the edited text back: its words and the stretches whose style differs from the box's own
  function serialize(root) {
    var text = "", runs = [], base = getComputedStyle(root);
    function styleOf(node) {
      var cs = getComputedStyle(node.parentElement || root), fam = (cs.fontFamily || "").split(",")[0].replace(/["']/g, "").trim();
      var sup = node.parentElement && node.parentElement.closest("sup,sub"), size = parseFloat(cs.fontSize);
      if (sup && root.contains(sup)) { var anc = getComputedStyle(sup.parentElement || root); size = parseFloat(anc.fontSize); }
      return { b: parseInt(cs.fontWeight, 10) >= 600, i: cs.fontStyle === "italic", u: (cs.textDecorationLine || "").indexOf("underline") >= 0, st: (cs.textDecorationLine || "").indexOf("line-through") >= 0, c: rgbHex(cs.color), size: Math.round(size * 10) / 10, font: fam, bl: sup && root.contains(sup) ? (sup.nodeName === "SUP" ? "sup" : "sub") : "" };
    }
    var bs = { b: parseInt(base.fontWeight, 10) >= 600, i: base.fontStyle === "italic", u: (base.textDecorationLine || "").indexOf("underline") >= 0, st: (base.textDecorationLine || "").indexOf("line-through") >= 0, c: rgbHex(base.color), size: Math.round(parseFloat(base.fontSize) * 10) / 10, font: (base.fontFamily || "").split(",")[0].replace(/["']/g, "").trim() };
    var BLOCK = { DIV: 1, P: 1, LI: 1, UL: 1, OL: 1 };
    function walk(n) {
      if (n.nodeType === 3) {
        var v = n.nodeValue; if (!v) { return; }
        var from = text.length; text += v;
        var cs = styleOf(n), r = { s: from, e: text.length };
        ["b", "i", "u", "st"].forEach(function (k) { if (cs[k] !== bs[k]) { r[k] = cs[k]; } });
        if (cs.c && cs.c !== bs.c) { r.c = cs.c; }
        if (Math.abs(cs.size - bs.size) > 0.5 && cs.size >= 6 && cs.size <= 400) { r.size = cs.size; }
        if (cs.font && cs.font !== bs.font && /^[A-Za-z0-9 ._-]{1,60}$/.test(cs.font)) { r.font = cs.font; }
        if (cs.bl) { r.bl = cs.bl; }
        var lk = n.parentElement && n.parentElement.closest("[data-link]"); if (lk && root.contains(lk)) { r.link = lk.dataset.link; }
        if (Object.keys(r).length > 2) { var last = runs[runs.length - 1]; if (last && last.e === r.s && JSON.stringify(Object.assign({}, last, { s: 0, e: 0 })) === JSON.stringify(Object.assign({}, r, { s: 0, e: 0 }))) { last.e = r.e; } else { runs.push(r); } }
        return;
      }
      if (n.nodeType !== 1) { return; }
      if (n.nodeName === "BR") { text += "\n"; return; }
      var blk = BLOCK[n.nodeName] && n !== root;
      if (blk && text && text.charAt(text.length - 1) !== "\n") { text += "\n"; }
      Array.prototype.forEach.call(n.childNodes, walk);
    }
    Array.prototype.forEach.call(root.childNodes, walk);
    var trimmed = text.replace(/\n+$/, "");
    runs = runs.filter(function (r) { return r.s < trimmed.length; }).map(function (r) { r.e = Math.min(r.e, trimmed.length); return r; }).slice(0, 400);
    return { text: trimmed, runs: runs };
  }
  function textBody(e) {
    var t = el("div", "dk-text");
    t.style.fontSize = (e.size || 24) + "px"; t.style.color = e.c || "#000000";
    t.style.fontWeight = e.b ? "700" : "400"; t.style.fontStyle = e.i ? "italic" : "normal";
    t.style.textDecoration = ((e.u ? "underline " : "") + (e.st ? "line-through" : "")).trim() || "none";
    if (e.font) { t.style.fontFamily = '"' + e.font + '", Calibri, Carlito, Arial, sans-serif'; }
    if (e.ls) { t.style.lineHeight = String(e.ls); }
    t.style.textAlign = e.al === "c" ? "center" : e.al === "r" ? "right" : "left";
    if (e.t !== "text") { t.style.textAlign = e.al === "l" ? "left" : e.al === "r" ? "right" : "center"; }
    if (e.wa) { t.classList.add("dk-wa", "dk-wa-" + e.wa); }
    fillText(t, e);
    return t;
  }
  var YT = /^https:\/\/(?:www\.)?(?:youtube\.com\/watch\?(?:[^#]*&)?v=|youtu\.be\/|youtube\.com\/embed\/|youtube-nocookie\.com\/embed\/)([A-Za-z0-9_-]{6,20})/;
  function mediaNode(e, live) {
    var u = e.url || "", box = el("div", "dk-media-box");
    var m = YT.exec(u);
    if (!live) {
      var host = ""; try { host = new URL(u, window.location.origin).hostname; } catch (x) { host = ""; }
      box.classList.add("poster"); box.appendChild(el("span", "dk-play", e.t === "audio" ? "\u266A" : "\u25B6")); box.appendChild(el("span", "dk-mlabel", (e.t === "audio" ? "Audio" : "Video") + (host ? ": " + host : "")));
      return box;
    }
    if (m) {
      var f = el("iframe"), q = ["rel=0", "playsinline=1"];
      if (e.vs) { q.push("start=" + Math.floor(e.vs)); }
      if (e.ve) { q.push("end=" + Math.floor(e.ve)); }
      if (e.auto) { q.push("autoplay=1", "mute=1"); }
      if (e.loop) { q.push("loop=1", "playlist=" + m[1]); }
      f.src = "https://www.youtube-nocookie.com/embed/" + m[1] + "?" + q.join("&");
      f.referrerPolicy = "strict-origin-when-cross-origin"; f.allow = "autoplay; fullscreen; picture-in-picture"; f.setAttribute("allowfullscreen", ""); f.setAttribute("title", e.alt || "Video"); f.setAttribute("sandbox", "allow-scripts allow-same-origin allow-presentation");
      box.appendChild(f); return box;
    }
    var v = el(e.t === "audio" ? "audio" : "video"); v.controls = true; v.preload = "metadata"; v.loop = !!e.loop;
    v.src = u + (e.vs || e.ve ? "#t=" + (e.vs || 0) + (e.ve ? "," + e.ve : "") : "");
    if (e.auto) { v.autoplay = true; if (e.t === "video") { v.muted = true; } }
    v.addEventListener("error", function () { box.textContent = "This address could not be played. Hearth only plays video from YouTube and from this site's own files."; box.classList.add("failed"); });
    box.appendChild(v); return box;
  }
  // a chart from a sheet: drawn from the numbers kept in the deck, so it shows without the sheet open and goes into files
  function chartNode(e) {
    var NS = "http://www.w3.org/2000/svg", box = el("div", "dk-chart"), c = null;
    try { c = JSON.parse(e.snap || ""); } catch (x) { c = null; }
    var svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 420 240"); svg.setAttribute("width", "100%"); svg.setAttribute("height", "100%"); svg.setAttribute("preserveAspectRatio", "xMidYMid meet");
    svg.setAttribute("role", "img"); svg.setAttribute("aria-label", e.alt || (c && c.title) || "Chart");
    box.appendChild(svg);
    function add(tag, attrs, txt) { var n = document.createElementNS(NS, tag); for (var k in attrs) { n.setAttribute(k, attrs[k]); } if (txt) { n.textContent = txt; } svg.appendChild(n); return n; }
    if (!c || !c.series || !c.labels || !c.labels.length) { add("text", { x: 20, y: 120, "font-size": 14, fill: "#868e96" }, "Chart"); return box; }
    var colors = ["#1c7ed6", "#d9480f", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285"], top = c.title ? 26 : 8;
    if (c.title) { add("text", { x: 210, y: 17, "font-size": 14, "font-weight": 700, "text-anchor": "middle", fill: "#212529" }, c.title.slice(0, 60)); }
    if (c.type === "pie") {
      var vals = c.series[0].v.map(function (x) { return Math.max(0, x); }), tot = vals.reduce(function (a, b) { return a + b; }, 0) || 1, ang = -Math.PI / 2, cy = top + 100;
      vals.forEach(function (x, k) {
        var a2 = ang + (x / tot) * 2 * Math.PI, large = (a2 - ang) > Math.PI ? 1 : 0;
        if (vals.length === 1) { add("circle", { cx: 110, cy: cy, r: 90, fill: colors[0] }); }
        else { add("path", { d: "M110 " + cy + " L" + (110 + 90 * Math.cos(ang)) + " " + (cy + 90 * Math.sin(ang)) + " A90 90 0 " + large + " 1 " + (110 + 90 * Math.cos(a2)) + " " + (cy + 90 * Math.sin(a2)) + " Z", fill: colors[k % colors.length] }); }
        add("rect", { x: 220, y: top + 4 + k * 16, width: 9, height: 9, fill: colors[k % colors.length] });
        add("text", { x: 234, y: top + 13 + k * 16, "font-size": 11, fill: "#212529" }, c.labels[k].slice(0, 18) + " (" + Math.round(x / tot * 100) + "%)");
        ang = a2;
      });
      return box;
    }
    var max = 0, min = 0;
    c.series.forEach(function (sr) { sr.v.forEach(function (x) { max = Math.max(max, x); min = Math.min(min, x); }); });
    if (max === min) { max = min + 1; }
    var X0 = 44, X1 = 412, Y0 = top + 4, Y1 = 196;
    function y(v) { return Y1 - (v - min) / (max - min) * (Y1 - Y0); }
    add("line", { x1: X0, y1: Y1, x2: X1, y2: Y1, stroke: "#495057", "stroke-opacity": .5 });
    add("line", { x1: X0, y1: Y0, x2: X0, y2: Y1, stroke: "#495057", "stroke-opacity": .5 });
    add("text", { x: 4, y: Y0 + 8, "font-size": 10, fill: "#495057" }, String(Math.round(max * 100) / 100));
    add("text", { x: 4, y: Y1, "font-size": 10, fill: "#495057" }, String(Math.round(min * 100) / 100));
    var step = (X1 - X0) / c.labels.length;
    c.labels.forEach(function (l, k) { add("text", { x: X0 + step * (k + .5), y: 210, "font-size": 10, "text-anchor": "middle", fill: "#495057" }, l.slice(0, 10)); });
    c.series.forEach(function (sr, si) {
      if (c.type === "line") { add("polyline", { points: sr.v.map(function (v, k) { return (X0 + step * (k + .5)) + "," + y(v); }).join(" "), fill: "none", stroke: colors[si % colors.length], "stroke-width": 2 }); }
      else { var bw = step * .8 / c.series.length; sr.v.forEach(function (v, k) { add("rect", { x: X0 + step * k + step * .1 + bw * si, y: Math.min(y(v), y(0)), width: bw, height: Math.abs(y(v) - y(0)), fill: colors[si % colors.length] }); }); }
      add("rect", { x: X0 + si * 90, y: 222, width: 9, height: 9, fill: colors[si % colors.length] });
      add("text", { x: X0 + si * 90 + 13, y: 231, "font-size": 10, fill: "#495057" }, sr.name.slice(0, 12));
    });
    return box;
  }
  // ---- equations: KaTeX (MIT), loaded the first time a deck holds one ----
  var MATHBASE = (document.currentScript && document.currentScript.src) ? document.currentScript.src.replace(/[^\/]*$/, "") : "/static/";
  var mathWait = [], mathState = "", mathHooks = [];
  function needMath(fn) {
    if (window.hearthMath) { fn(); return; }
    mathWait.push(fn);
    if (mathState) { return; }
    mathState = "loading";
    var l = el("link"); l.rel = "stylesheet"; l.href = MATHBASE + "katex/katex.css"; document.head.appendChild(l);
    var s = el("script"); s.src = MATHBASE + "math.js"; s.async = true;
    s.onload = function () { mathState = "ready"; var w = mathWait; mathWait = []; w.forEach(function (f) { f(); }); mathHooks.forEach(function (h) { h(); }); };
    s.onerror = function () { mathState = ""; };
    document.head.appendChild(s);
  }
  // ---- spelling: nspell over a Hunspell US dictionary, loaded the first time it is wanted ----
  var spell = { on: window.localStorage && window.localStorage.getItem("hearth.spell") !== "0", api: null, wait: [], state: "", mine: {}, ignore: {} };
  try { (JSON.parse(window.localStorage.getItem("hearth.spell.words") || "[]") || []).forEach(function (w) { spell.mine[w.toLowerCase()] = 1; }); } catch (x) { /* none yet */ }
  function needSpell(fn) {
    if (spell.api) { fn(spell.api); return; }
    spell.wait.push(fn);
    if (spell.state) { return; }
    spell.state = "loading";
    var sc = el("script"); sc.src = MATHBASE + "spell.js"; sc.async = true;
    sc.onload = function () { window.hearthSpell.load(MATHBASE).then(function (api) { spell.api = api; var w = spell.wait; spell.wait = []; w.forEach(function (f) { f(api); }); }); };
    sc.onerror = function () { spell.state = ""; };
    document.head.appendChild(sc);
  }
  var SPELLWORD = /[A-Za-z][A-Za-z'\u2019]*/g;
  function wrong(api, w) {
    var lw = w.toLowerCase().replace(/\u2019/g, "'");
    if (w.length < 2 || (w === w.toUpperCase() && w.length <= 6) || spell.mine[lw] || spell.ignore[lw]) { return false; }
    return !api.ok(w.replace(/\u2019/g, "'")) && !api.ok(lw);
  }
  // every misspelled word of a piece of text: [{word, at}]
  function misspelled(api, text) { var out = [], m; SPELLWORD.lastIndex = 0; while ((m = SPELLWORD.exec(text))) { if (wrong(api, m[0])) { out.push({ word: m[0], at: m.index }); } } return out; }
  // red wavy marks under the misspelled words of the stage, drawn with the CSS highlight API so the text itself is never touched
  function spellPass(canvas) {
    if (!window.CSS || !CSS.highlights || typeof Highlight === "undefined") { return; }
    if (!spell.on) { CSS.highlights.delete("dk-misspelled"); return; }
    needSpell(function (api) {
      if (!canvas.isConnected) { return; }
      var hl = new Highlight();
      Array.prototype.forEach.call(canvas.querySelectorAll(".dk-text"), function (t) {
        if (t.isContentEditable) { return; }
        var w = document.createTreeWalker(t, NodeFilter.SHOW_TEXT), n;
        while ((n = w.nextNode())) { misspelled(api, n.textContent).forEach(function (m) { var r = document.createRange(); r.setStart(n, m.at); r.setEnd(n, m.at + m.word.length); hl.add(r); }); }
      });
      CSS.highlights.set("dk-misspelled", hl);
    });
  }
  function eqNode(e) {
    var box = el("div", "dk-eqbox"), inner = el("div", "dk-eqin");
    box.style.fontSize = (e.size || 36) + "px"; box.style.color = e.c || "#000000";
    box.style.justifyContent = e.al === "l" ? "flex-start" : e.al === "r" ? "flex-end" : "center";
    inner.textContent = e.text || ""; box.appendChild(inner);
    needMath(function () { window.hearthMath.render(e.text || "", inner, true); });
    return box;
  }
  // ---- templates: our own decks, drawn from items every deck already has (text, shapes, lines), in Hearth's colors ----
  var TEMPLATES = [
    { key: "pitch", name: "Pitch", note: "Problem, answer, numbers, the ask", bg: "#1e1e24", ink: "#f1f3f5", acc: "#fb923c" },
    { key: "status", name: "Project status", note: "Where it stands, what is next", bg: "#ffffff", ink: "#212529", acc: "#1c7ed6" },
    { key: "training", name: "Training", note: "Agenda, lessons and a recap", bg: "#e7f5ff", ink: "#0b3d66", acc: "#0b7285" },
    { key: "report", name: "Quarterly report", note: "Highlights, numbers, outlook", bg: "#fff4e6", ink: "#5f2a00", acc: "#c2410c" },
    { key: "intro", name: "Team intro", note: "Who we are and how we work", bg: "#f8f4e8", ink: "#2b2b2b", acc: "#2f9e44" }
  ];
  // returns the slides of one template, in the deck's own 1280 by 720 units
  function templateSlides(key, uidf) {
    var t = TEMPLATES.filter(function (x) { return x.key === key; })[0]; if (!t) { return []; }
    function tx(x, y, w, h, text, size, o) { var e = { id: uidf("e"), t: "text", x: x, y: y, w: w, h: h, text: text, size: size, c: t.ink }; for (var k in (o || {})) { e[k] = o[k]; } return e; }
    function bx(kind, x, y, w, h, fill, text, o) { var e = { id: uidf("e"), t: kind, x: x, y: y, w: w, h: h, fill: fill }; if (text) { e.text = text; e.size = 28; e.c = "#ffffff"; e.al = "c"; e.b = true; } for (var k in (o || {})) { e[k] = o[k]; } return e; }
    function bar(sl) { sl.push(bx("rect", 0, 0, 1280, 14, t.acc)); return sl; }
    function title(txt, sub) { return bar([tx(100, 230, 1080, 150, txt, 66, { b: true, al: "l", font: "Georgia" }), bx("rect", 100, 400, 160, 6, t.acc), tx(100, 430, 1080, 70, sub, 28, { al: "l" })]); }
    function head(txt) { return bar([tx(80, 50, 1120, 90, txt, 44, { b: true, al: "l", font: "Georgia" }), bx("rect", 80, 142, 120, 5, t.acc)]); }
    var S = [];
    function slide(els, notes) { S.push({ id: uidf("s"), bg: t.bg, els: els, notes: notes || "" }); }
    if (key === "pitch") {
      slide(title("Your company, in one line", "Your name, the date"), "Open with the line you want them to repeat.");
      var a = head("The problem"); a.push(tx(80, 190, 1120, 420, "Who has it\nWhat it costs them today\nWhy now", 34, { list: "ul", al: "l" })); slide(a);
      a = head("The answer"); a.push(bx("round", 80, 200, 340, 300, t.acc, "What we built"), bx("round", 470, 200, 340, 300, "#c2410c", "Why it works"), bx("round", 860, 200, 340, 300, "#7048e8", "Who it is for")); slide(a);
      a = head("The numbers"); a.push(tx(80, 230, 340, 130, "0", 110, { b: true, c: t.acc, al: "c" }), tx(80, 370, 340, 60, "customers", 28, { al: "c" }), tx(470, 230, 340, 130, "0%", 110, { b: true, c: t.acc, al: "c" }), tx(470, 370, 340, 60, "growth", 28, { al: "c" }), tx(860, 230, 340, 130, "0", 110, { b: true, c: t.acc, al: "c" }), tx(860, 370, 340, 60, "months of runway", 28, { al: "c" })); slide(a);
      a = head("The ask"); a.push(tx(80, 200, 1120, 120, "What you need from them, and what it unlocks", 40, { al: "l" }), bx("round", 80, 400, 520, 110, t.acc, "Next step")); slide(a);
    } else if (key === "status") {
      slide(title("Project name: status", "Week of, owner"));
      var b = head("Where it stands"); b.push(bx("round", 80, 200, 340, 120, "#2f9e44", "On track"), bx("round", 470, 200, 340, 120, "#e67700", "At risk"), bx("round", 860, 200, 340, 120, "#e03131", "Blocked"), tx(80, 350, 340, 250, "Done and shipping", 28, { list: "ul", al: "l" }), tx(470, 350, 340, 250, "Needs a decision", 28, { list: "ul", al: "l" }), tx(860, 350, 340, 250, "Waiting on someone", 28, { list: "ul", al: "l" })); slide(b);
      b = head("Timeline"); b.push({ id: uidf("e"), t: "line", x: 100, y: 360, w: 1080, h: 1, stroke: t.acc, sw: 6 });
      ["Kickoff", "Design", "Build", "Test", "Launch"].forEach(function (m, i) { var cx = 130 + i * 255; b.push(bx("ellipse", cx - 20, 340, 40, 40, i < 2 ? "#2f9e44" : t.acc), tx(cx - 90, i % 2 ? 390 : 270, 180, 60, m, 26, { al: "c", b: true })); }); slide(b);
      b = head("Next steps"); b.push(tx(80, 190, 1120, 420, "What happens this week, who owns it, and by when", 34, { list: "ol", al: "l" })); slide(b);
    } else if (key === "training") {
      slide(title("Course title", "Presenter, date"));
      var c = head("Agenda"); c.push(tx(80, 190, 1120, 420, "What you will learn\nHow we will do it\nWhat you can do afterward", 36, { list: "ol", al: "l" })); slide(c);
      c = head("Lesson one"); c.push(tx(80, 190, 600, 420, "The idea in a sentence\nAn example from the job\nWhat to watch for", 30, { list: "ul", al: "l" }), bx("round", 740, 190, 460, 380, t.acc, "Picture or demo")); slide(c);
      c = head("Check yourself"); c.push(tx(80, 200, 1120, 120, "Question for the room", 40, { b: true, al: "l" }), bx("round", 80, 360, 540, 100, t.acc, "Answer A"), bx("round", 660, 360, 540, 100, "#c2410c", "Answer B")); slide(c);
      c = head("Recap"); c.push(tx(80, 190, 1120, 420, "Three things to remember", 36, { list: "ul", al: "l" })); slide(c);
    } else if (key === "report") {
      slide(title("Quarterly report", "Quarter and year, team"));
      var d = head("Highlights"); d.push(tx(80, 190, 1120, 420, "The biggest win\nWhat moved the numbers\nWhat we learned", 36, { list: "ul", al: "l" })); slide(d);
      d = head("By the numbers"); d.push({ id: uidf("e"), t: "table", x: 80, y: 190, w: 1120, h: 300, size: 26, c: t.ink, tbl: JSON.stringify({ rows: [["Measure", "Last quarter", "This quarter", "Change"], ["Revenue", "0", "0", "0%"], ["Customers", "0", "0", "0%"], ["Support time", "0", "0", "0%"]], head: true }) }); slide(d);
      d = head("Outlook"); d.push(bx("round", 80, 200, 540, 300, t.acc, "Next quarter"), tx(660, 200, 540, 300, "What we will do\nWhat could change it", 32, { list: "ul", al: "l" })); slide(d);
    } else {
      slide(title("Meet the team", "Who we are"));
      var f = head("What we do"); f.push(tx(80, 190, 1120, 420, "Our work in one sentence\nWho it helps\nWhy we love it", 36, { list: "ul", al: "l" })); slide(f);
      f = head("The people"); [0, 1, 2].forEach(function (i) { f.push(bx("ellipse", 120 + i * 380, 200, 220, 220, ["#2f9e44", t.acc, "#7048e8"][i], "Name"), tx(90 + i * 380, 440, 280, 60, "Role", 28, { al: "c" })); }); slide(f);
      f = head("How to reach us"); f.push(tx(80, 200, 1120, 300, "Email\nChat\nOffice hours", 36, { list: "ul", al: "l" })); slide(f);
    }
    return S;
  }
  function templateGallery(deckW, deckH, uidf, onPick, scaledf) {
    var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-gallery");
    box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Templates");
    box.appendChild(el("h3", "", "Templates"));
    box.appendChild(el("p", "small", "Pick one. A new, empty deck becomes the template; otherwise its slides are added after your last slide."));
    var grid = el("div", "dk-gal");
    TEMPLATES.forEach(function (t) {
      var card = el("button", "ghost dk-galcard"); card.type = "button"; card.setAttribute("data-tpl", t.key);
      var sl = templateSlides(t.key, uidf), fake = { w: deckW, h: deckH, slides: sl };
      card.appendChild(scaledf(fake, sl[1] || sl[0], 220)); card.appendChild(el("b", "", t.name)); card.appendChild(el("span", "small", t.note));
      card.addEventListener("click", function () { o.remove(); onPick(t.key); });
      grid.appendChild(card);
    });
    box.appendChild(grid);
    var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
    o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o); c.focus();
  }
  function drawEl(e, live) {
    var n = el("div", "dk-el dk-" + e.t);
    n.dataset.id = e.id;
    n.style.left = e.x + "px"; n.style.top = e.y + "px"; n.style.width = e.w + "px"; n.style.height = e.h + "px";
    if (e.rot) { n.style.transform = "rotate(" + e.rot + "deg)"; }
    if (e.link) { n.dataset.link = e.link; }
    if (e.alt) { n.setAttribute("aria-label", e.alt); n.setAttribute("role", "img"); }
    if (e.sh) { n.style.filter = "drop-shadow(4px 6px 8px rgba(0,0,0,.4))"; }
    var sx = e.fx ? -1 : 1, sy = e.fy ? -1 : 1;
    if (e.t === "video" || e.t === "audio") { n.appendChild(mediaNode(e, live)); return n; }
    if (e.t === "eq") { n.appendChild(eqNode(e)); return n; }
    if (e.t === "chart") { n.appendChild(chartNode(e)); return n; } // no background of its own: what sits behind it shows through, as in Google Slides
    if (e.t === "img") {
      var im = el("img"); im.src = e.src || ""; im.alt = e.alt || ""; im.draggable = false;
      var cr = (e.cr || "0,0,0,0").split(",").map(Number), l = cr[0] || 0, tp = cr[1] || 0, r = cr[2] || 0, b = cr[3] || 0;
      var cw = 1 - l - r, ch = 1 - tp - b;
      n.style.overflow = "hidden";
      im.style.position = "absolute"; im.style.width = (100 / cw) + "%"; im.style.height = (100 / ch) + "%"; im.style.left = (-100 * l / cw) + "%"; im.style.top = (-100 * tp / ch) + "%";
      var f = [];
      if (e.br) { f.push("brightness(" + (1 + e.br) + ")"); }
      if (e.ct) { f.push("contrast(" + (1 + e.ct) + ")"); }
      if (e.gs) { f.push("grayscale(1)"); }
      if (e.rc) { f.push("url(#dk-rc-" + e.rc + ")"); ensureRecolorDefs(); }
      if (f.length) { im.style.filter = f.join(" "); }
      if (e.mask === "ellipse") { n.style.borderRadius = "50%"; } else if (e.mask === "round") { n.style.borderRadius = Math.min(e.w, e.h) * 0.16 + "px"; } else if (POLY[e.mask]) { n.style.clipPath = "polygon(" + POLY[e.mask].split(" ").map(function (p) { return p.split(",").map(function (v) { return v + "%"; }).join(" "); }).join(",") + ")"; }
      if (e.stroke && e.sw) { n.style.border = e.sw + "px solid " + e.stroke; }
      n.appendChild(im);
      return n;
    }
    if (e.t === "elbow" || e.t === "curve") {
      var cc = e.stroke || "#000000", cw = e.sw || 3, cm = "m" + e.id.replace(/[^A-Za-z0-9]/g, ""), vf = e.cas === "t" || e.cas === "b", W = e.w, H = e.h, pd;
      if (e.t === "curve") { pd = vf ? "M0,0 C0," + H / 2 + " " + W + "," + H / 2 + " " + W + "," + H : "M0,0 C" + W / 2 + ",0 " + W / 2 + "," + H + " " + W + "," + H; }
      else { pd = vf ? "M0,0 L0," + H / 2 + " L" + W + "," + H / 2 + " L" + W + "," + H : "M0,0 L" + W / 2 + ",0 L" + W / 2 + "," + H + " L" + W + "," + H; }
      n.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 ' + W + " " + H + '" style="overflow:visible;transform:scale(' + sx + "," + sy + ')">' +
        '<defs><marker id="' + cm + '" markerWidth="4" markerHeight="4" refX="3.2" refY="2" orient="auto-start-reverse" markerUnits="strokeWidth"><path d="M0,0 L4,2 L0,4 z" fill="' + cc + '"/></marker></defs>' +
        '<path d="' + pd + '" fill="none" stroke="' + cc + '" stroke-width="' + cw + '"' + (e.dash ? ' stroke-dasharray="' + dashArr(e, cw) + '"' : "") + (e.ah ? ' marker-end="url(#' + cm + ')"' : "") + (e.at ? ' marker-start="url(#' + cm + ')"' : "") + "/></svg>";
      if (e.op) { n.style.opacity = e.op; }
      if (e.ca || e.cb) { n.dataset.conn = "1"; }
      return n;
    }
    if (e.t === "line" || e.t === "arrow") {
      var col = e.stroke || "#000000", sw = e.sw || 3, mid = "m" + e.id.replace(/[^A-Za-z0-9]/g, "");
      n.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 ' + e.w + " " + e.h + '" style="overflow:visible;transform:scale(' + sx + "," + sy + ')">' +
        '<defs><marker id="' + mid + '" markerWidth="4" markerHeight="4" refX="3.2" refY="2" orient="auto-start-reverse" markerUnits="strokeWidth"><path d="M0,0 L4,2 L0,4 z" fill="' + col + '"/></marker></defs>' +
        '<line x1="0" y1="0" x2="' + e.w + '" y2="' + e.h + '" stroke="' + col + '" stroke-width="' + sw + '"' + (e.dash ? ' stroke-dasharray="' + dashArr(e, sw) + '"' : "") +
        ((e.ah || (e.t === "arrow" && !e.at)) ? ' marker-end="url(#' + mid + ')"' : "") + (e.at ? ' marker-start="url(#' + mid + ')"' : "") + "/></svg>";
      if (e.op) { n.style.opacity = e.op; }
      return n;
    }
    if (e.t === "table") {
      var tb = null;
      try { tb = JSON.parse(e.tbl || ""); } catch (x) { tb = null; }
      var tab = el("table", "dk-table"); tab.style.width = "100%"; tab.style.height = "100%"; tab.style.fontSize = (e.size || 20) + "px"; tab.style.color = e.c || "#000000";
      if (e.font) { tab.style.fontFamily = '"' + e.font + '", Calibri, Carlito, Arial, sans-serif'; }
      var line = tb && tb.bc ? tb.bc : (e.stroke || "#868e96"), bdw = tb && typeof tb.bw === "number" ? tb.bw : 1;
      var tot = 0, cw = tb && tb.cw && tb.cw.length ? tb.cw : null;
      if (tb && tb.rows.length) {
        if (cw) { cw.forEach(function (w) { tot += w; }); var cg = el("colgroup"); cw.forEach(function (w) { var c = el("col"); c.style.width = (100 * w / tot) + "%"; cg.appendChild(c); }); tab.appendChild(cg); }
        var mgs = tb.mg || [], covered = {}, opens = {};
        mgs.forEach(function (m) { opens[m[0] + "," + m[1]] = m; for (var rr = m[0]; rr < m[0] + m[2]; rr++) { for (var cc = m[1]; cc < m[1] + m[3]; cc++) { if (rr !== m[0] || cc !== m[1]) { covered[rr + "," + cc] = 1; } } } });
        tb.rows.forEach(function (r, ri) {
          var tr = el("tr"); if (tb.rh && tb.rh.length === tb.rows.length) { var rsum = 0; tb.rh.forEach(function (h) { rsum += h; }); tr.style.height = (100 * tb.rh[ri] / rsum) + "%"; } else { tr.style.height = (100 / tb.rows.length) + "%"; }
          r.forEach(function (c, ci) { if (covered[ri + "," + ci]) { return; } var td = el(tb.head && ri === 0 ? "th" : "td", "", c); var mo = opens[ri + "," + ci]; if (mo) { if (mo[2] > 1) { td.rowSpan = mo[2]; } if (mo[3] > 1) { td.colSpan = mo[3]; } } td.dataset.r = ri; td.dataset.c = ci; td.style.border = bdw > 0 ? bdw + "px " + (tb.bd === "dot" ? "dotted" : tb.bd === "dash" ? "dashed" : "solid") + " " + line : "none"; if (tb.va && tb.va[ri + "," + ci]) { td.style.verticalAlign = { t: "top", m: "middle", b: "bottom" }[tb.va[ri + "," + ci]]; } td.style.padding = "4px 8px"; td.style.whiteSpace = "pre-wrap"; if (tb.head && ri === 0) { td.style.background = e.fill || "#e9ecef"; td.style.textAlign = "left"; } if (tb.fl && tb.fl[ri + "," + ci]) { td.style.background = tb.fl[ri + "," + ci]; } tr.appendChild(td); });
          tab.appendChild(tr);
        });
      }
      n.appendChild(tab);
      return n;
    }
    var fill = rgba(e.fill, e.op), grad = gradCSS(e), gid = "gr" + e.id.replace(/[^A-Za-z0-9]/g, "");
    if (POLY[e.t]) {
      n.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 100 100" preserveAspectRatio="none" style="position:absolute;left:0;top:0;transform:scale(' + sx + "," + sy + ')">' + (grad ? gradSVG(e, gid) : "") + '<polygon points="' + POLY[e.t] + '" fill="' + (grad ? "url(#" + gid + ")" : (fill || "none")) + '"' + (e.stroke && e.sw ? ' stroke="' + e.stroke + '" stroke-width="' + e.sw + '" vector-effect="non-scaling-stroke"' + (e.dash ? ' stroke-dasharray="' + dashArr(e, e.sw) + '"' : "") : "") + "/></svg>";
    } else {
      if (grad) { n.style.background = grad; } else if (fill) { n.style.background = fill; }
      if (e.stroke && e.sw) { n.style.border = e.sw + "px " + (e.dash === "dot" ? "dotted" : e.dash === "dash" ? "dashed" : "solid") + " " + e.stroke; }
      if (e.t === "ellipse") { n.style.borderRadius = "50%"; }
      if (e.t === "round") { n.style.borderRadius = Math.min(e.w, e.h) * 0.16 + "px"; }
    }
    var t = textBody(e);
    if (e.fit === "shrink") { n.dataset.fit = "shrink"; }
    if (e.t !== "text" || e.va) {
      n.style.display = "flex"; n.style.flexDirection = "column";
      n.style.justifyContent = e.va === "b" ? "flex-end" : e.va === "t" ? "flex-start" : (e.t === "text" ? "flex-start" : "center");
      if (e.t === "text") { t.style.height = "auto"; }
    }
    n.appendChild(t);
    return n;
  }
  // shrink to fit: the text gets smaller, a step at a time, until it sits inside its box (zoom, so every style inside shrinks together)
  function fitText(root) {
    Array.prototype.forEach.call(root.querySelectorAll('[data-fit="shrink"]'), function (n) {
      var t = n.querySelector(".dk-text"); if (!t || !n.offsetHeight) { return; }
      // the page may scale the whole slide, so heights are read as drawn and brought back to the box's own units
      var k = n.getBoundingClientRect().height / n.offsetHeight || 1, z = 1, guard = 0;
      var rg = document.createRange(); rg.selectNodeContents(t);
      function used() { return rg.getBoundingClientRect().height / k; } // the text itself, even where the box would cut it off
      t.style.zoom = "";
      while (used() > n.offsetHeight + 1 && z > 0.25 && guard++ < 60) { z -= 0.02; t.style.zoom = String(Math.round(z * 100) / 100); }
    });
  }
  function drawSlide(deck, slide, live) {
    var box = el("div", "dk-slide"), m = deck.master, num = deck.slides.indexOf(slide) + 1;
    box.style.width = deck.w + "px"; box.style.height = deck.h + "px";
    bgStyle(box, slide, m && slide !== m ? m : null);
    var bps = {}; (slide.an || []).forEach(function (a) { if (a.bp) { bps[a.id] = 1; } });
    // the master sits behind the slide's own items, and "{n}" in it is this slide's number
    if (m && slide !== m && num > 0) {
      (m.els || []).forEach(function (e) {
        var c = JSON.parse(JSON.stringify(e)); c.text = String(c.text || "").replace(/\{n\}/g, String(num)); delete c.runs;
        var n = drawEl(c, live); n.classList.add("dk-m"); n.dataset.id = "m-" + e.id; box.appendChild(n);
      });
    }
    // a placeholder's "Click to add" hint hides once another object sits on it, as in Google Slides
    var all = slide.els || [];
    function covered(e) {
      return all.some(function (o) { return o !== e && o.x < e.x + e.w && o.x + o.w > e.x && o.y < e.y + e.h && o.y + o.h > e.y && !/^Click to add/.test(o.text || ""); });
    }
    all.forEach(function (e) { if (e.t === "text" && /^Click to add/.test(e.text || "") && !e.runs && covered(e)) { return; } if (live && bps[e.id]) { e = clone(e); e._bp = true; } box.appendChild(drawEl(e, live)); });
    if ((slide.els || []).some(function (e) { return e.fit === "shrink"; }) || (m && (m.els || []).some(function (e) { return e.fit === "shrink"; }))) { requestAnimationFrame(function () { fitText(box); }); }
    return box;
  }
  function scaled(deck, slide, width) {
    var wrap = el("div", "dk-thumb"), k = width / deck.w;
    wrap.style.width = width + "px"; wrap.style.height = (deck.h * k) + "px";
    var s = drawSlide(deck, slide); s.style.transform = "scale(" + k + ")"; s.style.transformOrigin = "0 0";
    wrap.appendChild(s); return wrap;
  }
  function deckCSS() {
    var out = [];
    Array.prototype.forEach.call(document.styleSheets, function (ss) {
      try { Array.prototype.forEach.call(ss.cssRules, function (r) { if (r.cssText && /\.dk-/.test(r.selectorText || "")) { out.push(r.cssText); } }); } catch (x) { /* a sheet from another site */ }
    });
    return out.join("\n");
  }
  // a slide drawn to a picture: through its SVG, so what is saved is what the stage shows (a JPEG gets a white sheet under it)
  function slideBlob(deck, slide, type, cb) {
    var img = new Image();
    img.onload = function () {
      var c = document.createElement("canvas"); c.width = deck.w; c.height = deck.h; var x = c.getContext("2d");
      if (type === "image/jpeg") { x.fillStyle = "#ffffff"; x.fillRect(0, 0, deck.w, deck.h); }
      x.drawImage(img, 0, 0); c.toBlob(function (b) { cb(b); }, type, 0.92);
    };
    img.onerror = function () { cb(null); };
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(slideSVG(deck, slide));
  }
  // a zip of files kept as they are (no compression), which is all pictures need
  function zipStore(files) {
    var tbl = zipStore.t; if (!tbl) { tbl = zipStore.t = []; for (var n = 0; n < 256; n++) { var c = n; for (var k = 0; k < 8; k++) { c = c & 1 ? 0xEDB88320 ^ (c >>> 1) : c >>> 1; } tbl[n] = c >>> 0; } }
    function crc(d) { var c = 0xFFFFFFFF; for (var i = 0; i < d.length; i++) { c = tbl[(c ^ d[i]) & 255] ^ (c >>> 8); } return (c ^ 0xFFFFFFFF) >>> 0; }
    function u16(v) { return [v & 255, (v >>> 8) & 255]; } function u32(v) { return [v & 255, (v >>> 8) & 255, (v >>> 16) & 255, (v >>> 24) & 255]; }
    var parts = [], central = [], off = 0, enc = new TextEncoder();
    files.forEach(function (f) {
      var nm = enc.encode(f.name), cr = crc(f.data);
      var lh = new Uint8Array([0x50, 0x4b, 3, 4].concat(u16(20), u16(0x0800), u16(0), u16(0), u16(0x21), u32(cr), u32(f.data.length), u32(f.data.length), u16(nm.length), u16(0)));
      parts.push(lh, nm, f.data);
      central.push(new Uint8Array([0x50, 0x4b, 1, 2].concat(u16(20), u16(20), u16(0x0800), u16(0), u16(0), u16(0x21), u32(cr), u32(f.data.length), u32(f.data.length), u16(nm.length), u16(0), u16(0), u16(0), u16(0), u32(0), u32(off))), nm);
      off += lh.length + nm.length + f.data.length;
    });
    var csize = 0; central.forEach(function (x) { csize += x.length; });
    var end = new Uint8Array([0x50, 0x4b, 5, 6].concat(u16(0), u16(0), u16(files.length), u16(files.length), u32(csize), u32(off), u16(0)));
    return new Blob(parts.concat(central, [end]), { type: "application/zip" });
  }
  function slideSVG(deck, slide) {
    var html = new XMLSerializer().serializeToString(drawSlide(deck, slide)).replace(/^<div /, '<div xmlns="http://www.w3.org/1999/xhtml" ');
    return '<svg xmlns="http://www.w3.org/2000/svg" width="' + deck.w + '" height="' + deck.h + '" viewBox="0 0 ' + deck.w + " " + deck.h + '">' + (html.indexOf("dk-rc-") >= 0 ? recolorDefs() : "") + '<foreignObject width="100%" height="100%"><style xmlns="http://www.w3.org/1999/xhtml">' + deckCSS().replace(/</g, "&lt;") + "</style>" + html + "</foreignObject></svg>";
  }
  function download(name, blob) { var a = el("a"); a.href = URL.createObjectURL(blob); a.download = name; document.body.appendChild(a); a.click(); setTimeout(function () { URL.revokeObjectURL(a.href); a.remove(); }, 1000); }

  // ---- history: what undoing an edit takes ----
  function slideIdx(d, id) { for (var i = 0; i < d.slides.length; i++) { if (d.slides[i].id === id) { return i; } } return -1; }
  function layoutIdx(d, id) { var l = d.layouts || []; for (var i = 0; i < l.length; i++) { if (l[i].id === id) { return i; } } return -1; }
  function layoutOf(d, id) { var k = layoutIdx(d, id); return k < 0 ? null : d.layouts[k]; }
  function dflt(k) { return k === "runs" ? null : BOOLKEYS[k] ? false : NUMKEYS.hasOwnProperty(k) ? NUMKEYS[k] : ""; }
  function inverse(d, op) {
    var k, s, e, at, o;
    switch (op.t) {
      case "s+": return [{ t: "s-", id: op.slide.id }];
      case "s-": k = slideIdx(d, op.id); return k < 0 ? [] : [{ t: "s+", at: k, slide: clone(d.slides[k]) }];
      case "s>": k = slideIdx(d, op.id); return k < 0 ? [] : [{ t: "s>", id: op.id, to: k }];
      case "s~":
        s = op.id === "master" ? (d.master || { bg: "" }) : String(op.id).indexOf("ly:") === 0 ? layoutOf(d, op.id.slice(3)) : d.slides[slideIdx(d, op.id)]; if (!s) { return []; } o = { t: "s~", id: op.id };
        if (op.bg !== undefined && op.bg !== null) { o.bg = s.bg || ""; }
        ["bg2", "bgk", "bgimg"].forEach(function (k) { if (op[k] !== undefined && op[k] !== null) { o[k] = s[k] || ""; } });
        if (op.bga !== undefined && op.bga !== null) { o.bga = s.bga || 0; }
        if (String(op.id).indexOf("ly:") === 0 && op.notes !== undefined && op.notes !== null) { o.notes = s.name || ""; return [o]; }
        if (op.notes !== undefined && op.notes !== null) { o.notes = s.notes || ""; }
        if (op.tr !== undefined && op.tr !== null) { o.tr = s.tr || ""; }
        if (op.skip !== undefined && op.skip !== null) { o.skip = !!s.skip; }
        return [o];
      case "sg+": return [{ t: "sg-", sid: op.sid, id: op.sg.id }];
      case "sg-": k = slideIdx(d, op.sid); if (k < 0) { return []; } o = (d.slides[k].sg || []).filter(function (x) { return x.id === op.id; })[0]; return o ? [{ t: "sg+", sid: op.sid, sg: clone(o) }] : [];
      case "sz": return [{ t: "sz", w: d.w, h: d.h }];
      case "an": k = slideIdx(d, op.id); return k < 0 ? [] : [{ t: "an", id: op.id, an: clone(d.slides[k].an || []) }];
      case "ly+": k = layoutIdx(d, op.slide.id); return k < 0 ? [{ t: "ly-", id: op.slide.id }] : [{ t: "ly+", at: k, slide: clone(d.layouts[k]) }];
      case "ly-": k = layoutIdx(d, op.id); return k < 0 ? [] : [{ t: "ly+", at: k, slide: clone(d.layouts[k]) }];
      case "e": case "e-": case "ez":
        s = op.sid === "master" ? (d.master || { els: [] }) : String(op.sid).indexOf("ly:") === 0 ? layoutOf(d, op.sid.slice(3)) : d.slides[slideIdx(d, op.sid)]; if (!s) { return []; }
        var id = op.t === "e" ? op.el.id : op.id; at = -1;
        s.els.forEach(function (x, j) { if (x.id === id) { at = j; } });
        if (op.t === "e") {
          if (at < 0) { return [{ t: "e-", sid: op.sid, id: id }]; }
          e = s.els[at]; o = { id: id };
          Object.keys(op.el).forEach(function (key) { if (key !== "id" && key !== "t") { o[key] = e[key] === undefined ? dflt(key) : e[key]; } });
          return [{ t: "e", sid: op.sid, el: o }];
        }
        if (at < 0) { return []; }
        if (op.t === "e-") { return [{ t: "e", sid: op.sid, el: clone(s.els[at]) }]; }
        var back = [], n, last = s.els.length - 1;
        if (op.z === "front") { for (n = 0; n < last - at; n++) { back.push({ t: "ez", sid: op.sid, id: id, z: "bwd" }); } }
        else if (op.z === "back") { for (n = 0; n < at; n++) { back.push({ t: "ez", sid: op.sid, id: id, z: "fwd" }); } }
        else if (op.z === "fwd") { back.push({ t: "ez", sid: op.sid, id: id, z: "bwd" }); }
        else if (op.z === "bwd") { back.push({ t: "ez", sid: op.sid, id: id, z: "fwd" }); }
        return back;
    }
    return [];
  }

  function init(root) {
    if (!root || root.hearthDeck) { return; }
    root.hearthDeck = true;
    var docId = root.dataset.deck, canEdit = root.dataset.edit === "1";
    var deck = D.fresh("Untitled presentation");
    var st = { cur: 0, ids: [], busy: false, peers: [], me: "", status: "", undo: [], redo: [], sorter: false, snap: true, pasteN: 0, theme: "" };
    var session;

    var bar1 = el("div", "sheet-tools dk-tools"), bar2 = el("div", "sheet-tools dk-tools"), tools = bar1, tools2 = bar2, body = el("div", "dk-body"), strip = el("div", "dk-strip"), main = el("div", "dk-main"), stageBox = el("div", "dk-stage-box");
    var sorter = el("div", "dk-sorter"); sorter.hidden = true;
    var findBar = el("div", "dk-find sheet-tools"); findBar.hidden = true;
    var notes = el("textarea", "dk-notes"); notes.placeholder = "Speaker notes"; notes.rows = 3; notes.readOnly = !canEdit; notes.setAttribute("aria-label", "Speaker notes"); notes.spellcheck = true;
    var status = el("span", "muted small"); status.setAttribute("role", "status");
    main.appendChild(findBar); main.appendChild(stageBox); main.appendChild(sorter); main.appendChild(notes); body.appendChild(strip); body.appendChild(main);
    root.textContent = ""; root.appendChild(bar1); root.appendChild(bar2); root.appendChild(body); root.appendChild(status);

    function slide() { if (st.layout && layoutOf(deck, st.layout)) { return Object.assign({}, layoutOf(deck, st.layout), { id: "ly:" + st.layout }); } if (st.master) { return deck.master || { id: "master", bg: "", els: [] }; } return deck.slides[Math.min(st.cur, deck.slides.length - 1)]; }
    function find(id) { var s = slide(); return s && (s.els || []).filter(function (e) { return e.id === id; })[0]; }
    function selEls() { return st.ids.map(find).filter(Boolean); }
    function isSel(id) { return st.ids.indexOf(id) >= 0; }
    function select(ids, add) {
      var s = slide(), out = add ? st.ids.slice() : [];
      ids.forEach(function (id) {
        var e = find(id); if (!e) { return; }
        var group = e.g ? s.els.filter(function (x) { return x.g === e.g; }).map(function (x) { return x.id; }) : [id];
        group.forEach(function (g) { if (out.indexOf(g) < 0) { out.push(g); } });
      });
      st.ids = out;
    }

    // every edit goes through run, which keeps what undoing it takes
    function run(ops, record) {
      if (st.offline && ops.length) { st.status = "You are offline. This copy is for reading and presenting until the connection is back."; draw(); return []; }
      if (!canEdit || !session || !ops.length) { return []; }
      if (st.suggest) { ops = toSuggestions(ops); }
      if (record !== false) { ops = ops.concat(followOps(ops)); }
      var cur = deck, invs = [];
      ops.forEach(function (op) {
        var inv = inverse(cur, op);
        try { cur = D.apply(cur, op); } catch (x) { return; }
        invs = inv.concat(invs);
        session.edit(op);
      });
      if (record !== false && invs.length) { st.undo.push(invs); if (st.undo.length > 200) { st.undo.shift(); } st.redo = []; }
      return invs;
    }

    // ---- connectors: elbow and curved lines whose ends stay on the shapes they are attached to ----
    function anchorOf(e, side) {
      var cx = e.x + e.w / 2, cy = e.y + e.h / 2, x = cx, y = cy;
      if (side === "t") { y = e.y; } else if (side === "b") { y = e.y + e.h; } else if (side === "l") { x = e.x; } else { x = e.x + e.w; }
      if (e.rot) { var a = e.rot * Math.PI / 180, dx = x - cx, dy = y - cy; x = cx + dx * Math.cos(a) - dy * Math.sin(a); y = cy + dx * Math.sin(a) + dy * Math.cos(a); }
      return [x, y];
    }
    function connEnds(c) { var x1 = c.x, y1 = c.y, x2 = c.x + c.w, y2 = c.y + c.h; if (c.fx) { var t = x1; x1 = x2; x2 = t; } if (c.fy) { var t2 = y1; y1 = y2; y2 = t2; } return [x1, y1, x2, y2]; }
    function connGeom(x1, y1, x2, y2) { return { x: Math.round(Math.min(x1, x2)), y: Math.round(Math.min(y1, y2)), w: Math.max(1, Math.round(Math.abs(x2 - x1))), h: Math.max(1, Math.round(Math.abs(y2 - y1))), fx: x1 > x2, fy: y1 > y2 }; }
    function isConn(e) { return e && (e.t === "elbow" || e.t === "curve"); }
    // the ops that keep every attached connector on its shapes after the given ops have run
    function followOps(ops) {
      var sids = {}; ops.forEach(function (o) { if (o.t === "e" || o.t === "e-") { sids[o.sid] = 1; } });
      var touched = {}; ops.forEach(function (o) { if (o.t === "e" && o.el && (o.el.x !== undefined || o.el.y !== undefined || o.el.w !== undefined || o.el.h !== undefined) && o.el.id) { touched[o.sid + "|" + o.el.id] = o.el; } });
      var any = false; Object.keys(sids).forEach(function (sid) { var sl = sid === "master" ? deck.master : String(sid).indexOf("ly:") === 0 ? layoutOf(deck, sid.slice(3)) : deck.slides[slideIdx(deck, sid)]; if (sl && (sl.els || []).some(isConn)) { any = true; } });
      if (!any) { return []; }
      var cur = deck; ops.forEach(function (o) { try { cur = D.apply(cur, o); } catch (x) { /* the real run reports it */ } });
      var out = [];
      Object.keys(sids).forEach(function (sid) {
        var sl = sid === "master" ? cur.master : String(sid).indexOf("ly:") === 0 ? layoutOf(cur, sid.slice(3)) : cur.slides[slideIdx(cur, sid)]; if (!sl) { return; }
        var by = {}; (sl.els || []).forEach(function (e) { by[e.id] = e; });
        (sl.els || []).forEach(function (c) {
          if (!isConn(c) || (!c.ca && !c.cb)) { return; }
          var tc = touched[sid + "|" + c.id];
          if (tc) { // the connector itself was moved or resized by hand: it lets go of the shapes, as in Google Slides, unless the shapes it joins moved with it
            if ((c.ca && touched[sid + "|" + c.ca]) || (c.cb && touched[sid + "|" + c.cb])) { return; }
            if (!tc.ca && !tc.cb && (tc.x !== undefined || tc.y !== undefined || tc.w !== undefined || tc.h !== undefined)) { out.push({ t: "e", sid: sid, el: { id: c.id, ca: "", cas: "", cb: "", cbs: "" } }); }
            return;
          }
          var ends = connEnds(c), pa = c.ca && by[c.ca], pb = c.cb && by[c.cb], patch = {};
          if (c.ca && !pa) { patch.ca = ""; patch.cas = ""; } if (c.cb && !pb) { patch.cb = ""; patch.cbs = ""; }
          if (pa) { var a = anchorOf(pa, c.cas || "r"); ends[0] = a[0]; ends[1] = a[1]; }
          if (pb) { var b = anchorOf(pb, c.cbs || "l"); ends[2] = b[0]; ends[3] = b[1]; }
          var g = connGeom(ends[0], ends[1], ends[2], ends[3]);
          if (Math.abs(g.x - c.x) > 0.5 || Math.abs(g.y - c.y) > 0.5 || Math.abs(g.w - c.w) > 0.5 || Math.abs(g.h - c.h) > 0.5 || !!g.fx !== !!c.fx || !!g.fy !== !!c.fy) { for (var k in g) { patch[k] = g[k]; } }
          if (Object.keys(patch).length) { patch.id = c.id; out.push({ t: "e", sid: sid, el: patch }); }
        });
      });
      return out;
    }
    function sideFor(a, b) { // the side of a that faces b
      var ax = a.x + a.w / 2, ay = a.y + a.h / 2, bx = b.x + b.w / 2, by = b.y + b.h / 2;
      return Math.abs(bx - ax) >= Math.abs(by - ay) ? (bx >= ax ? "r" : "l") : (by >= ay ? "b" : "t");
    }
    function opposite(sd) { return { r: "l", l: "r", t: "b", b: "t" }[sd]; }
    function addConnector(kind) {
      var es = selEls().filter(function (e) { return !isConn(e) && e.t !== "line" && e.t !== "arrow"; });
      var props = { stroke: "#000000", sw: 3, ah: true };
      if (es.length >= 2) {
        var a = es[0], b = es[1], sa = sideFor(a, b), sb = opposite(sa), p1 = anchorOf(a, sa), p2 = anchorOf(b, sb), g = connGeom(p1[0], p1[1], p2[0], p2[1]);
        props = Object.assign(props, g, { ca: a.id, cas: sa, cb: b.id, cbs: sb });
      } else { props = Object.assign(props, { x: 240, y: 200, w: 320, h: 160 }); }
      addEl(kind, props);
    }
    // attach the ends of the selected connector to the nearest shapes
    function attachConnector() {
      var cs = selEls().filter(isConn); if (!cs.length) { st.status = "Select a connector first."; draw(); return; }
      var shapes = slide().els.filter(function (e) { return !isConn(e) && e.t !== "line" && e.t !== "arrow" && e.t !== "img" || e.t === "img"; }).filter(function (e) { return !isConn(e) && e.t !== "line" && e.t !== "arrow"; });
      var ops = [];
      cs.forEach(function (c) {
        var ends = connEnds(c), patch = {}, taken = [c.id];
        [[0, "ca", "cas"], [2, "cb", "cbs"]].forEach(function (q) {
          var best = null, bd = 60;
          shapes.forEach(function (sh) { ["t", "r", "b", "l"].forEach(function (sd) { var a = anchorOf(sh, sd), d = Math.hypot(a[0] - ends[q[0]], a[1] - ends[q[0] + 1]); if (d < bd) { bd = d; best = { sh: sh, sd: sd, a: a }; } }); });
          if (best) { patch[q[1]] = best.sh.id; patch[q[2]] = best.sd; ends[q[0]] = best.a[0]; ends[q[0] + 1] = best.a[1]; }
        });
        if (!patch.ca && !patch.cb) { return; }
        var g = connGeom(ends[0], ends[1], ends[2], ends[3]); for (var k in g) { patch[k] = g[k]; }
        patch.id = c.id; ops.push({ t: "e", sid: slide().id, el: patch, attach: true });
      });
      if (!ops.length) { st.status = "No shape is close to the ends of that connector. Drag its ends next to a shape and try again."; draw(); return; }
      run(ops.map(function (o) { delete o.attach; return o; }));
    }

    // ---- edit layouts: the arrangements new slides start from, kept in the deck and edited like the master ----
    function refreshLayoutPick() {
      if (!layoutSel) { return; }
      var have = Array.prototype.filter.call(layoutSel.options, function (o) { return o.value.indexOf("ly:") === 0; }).map(function (o) { return o.value + o.textContent; }).join("|");
      var want = (deck.layouts || []).map(function (l) { return "ly:" + l.id + (l.name || "Layout"); }).join("|");
      if (have === want) { return; }
      Array.prototype.slice.call(layoutSel.options).forEach(function (o) { if (o.value.indexOf("ly:") === 0) { o.remove(); } });
      (deck.layouts || []).forEach(function (l) { var o = el("option", "", l.name || "Layout"); o.value = "ly:" + l.id; layoutSel.appendChild(o); });
    }
    function layoutsDialog() {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-laydlg"), body = el("div");
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Layouts");
      box.appendChild(el("h3", "", "Layouts")); box.appendChild(el("p", "small", "A layout is the set of boxes a new slide starts with. Make one from the slide you are on, or copy a built-in layout, then edit it on the stage."));
      box.appendChild(body);
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o);
      function mk(name, els, src) {
        var l = { id: uid("l"), name: name, els: els };
        ["bg", "bg2", "bgk", "bga", "bgimg"].forEach(function (k) { if (src && src[k]) { l[k] = src[k]; } });
        run([{ t: "ly+", at: (deck.layouts || []).length, slide: l }]); return l;
      }
      function row(label, actions) {
        var r = el("div", "dk-layrow"); r.appendChild(el("span", "", label));
        actions.forEach(function (a) { var b = el("button", "ghost small", a[0]); b.type = "button"; b.disabled = !canEdit && a[2] !== "always"; b.addEventListener("click", a[1]); r.appendChild(b); });
        body.appendChild(r);
      }
      function show() {
        body.textContent = "";
        row("New layout from this slide", [["Make layout", function () { var sl = deck.slides[st.cur]; if (!sl) { return; } var l = mk("Layout " + ((deck.layouts || []).length + 1), clone(sl.els || []).map(function (e) { e.id = uid("e"); return e; }), sl); st.layout = l.id; st.master = false; st.ids = []; o.remove(); draw(); }]]);
        Object.keys(LAYOUTS).forEach(function (k) {
          var name = { title: "Title", body: "Title and body", section: "Section header", two: "Two columns", caption: "Caption", blank: "Blank" }[k];
          row(name + " (built in)", [["Copy to edit", function () {
            var els = LAYOUTS[k].map(function (p) { var e = { id: uid("e"), t: p[0], x: p[1], y: p[2], w: p[3], h: p[4], text: p[5], size: p[6] }; if (p[7]) { e.b = true; } e.al = p[8]; if (p[9]) { e.c = p[9]; } if (p[10]) { e.list = p[10]; } return e; });
            var l = mk(name + " copy", els); st.layout = l.id; st.master = false; st.ids = []; o.remove(); draw();
          }]]);
        });
        (deck.layouts || []).forEach(function (l) {
          row(l.name || "Layout", [
            ["Edit", function () { st.layout = l.id; st.master = false; st.ids = []; o.remove(); draw(); }, "always"],
            ["New slide", function () { newSlide("ly:" + l.id); o.remove(); }],
            ["Rename", function () { var v = window.prompt("Layout name", l.name || ""); if (v !== null && v.trim()) { run([{ t: "s~", id: "ly:" + l.id, notes: v.trim().slice(0, 120) }]); show(); } }],
            ["Delete", function () { if (st.layout === l.id) { st.layout = null; } run([{ t: "ly-", id: l.id }]); show(); }]
          ]);
        });
      }
      show();
    }
    function undo() { var b = st.undo.pop(); if (!b) { return; } var r = run(b, false); if (r.length) { st.redo.push(r); } afterHistory(); }
    function redo() { var b = st.redo.pop(); if (!b) { return; } var r = run(b, false); if (r.length) { st.undo.push(r); } afterHistory(); }
    function afterHistory() { if (st.cur >= deck.slides.length) { st.cur = deck.slides.length - 1; } st.ids = st.ids.filter(function (i) { return !!find(i); }); draw(); }
    function put(id, patch) { var p = { id: id }; for (var k in patch) { p[k] = patch[k]; } return { t: "e", sid: slide().id, el: p }; }
    var STYLEKEYS = ["b", "i", "u", "st", "c", "size", "font"];
    function putSel(patch) {
      if (st.edit && applyInEdit(patch)) { return; }
      var strip = STYLEKEYS.filter(function (k) { return patch[k] !== undefined; });
      run(st.ids.map(function (id) {
        var p = {}, e = find(id);
        for (var k in patch) { p[k] = patch[k]; }
        // a style set on the whole box replaces what its stretches said about it
        if (strip.length && e && e.runs && e.runs.length) {
          var nr = e.runs.map(function (r) { var q = {}; for (var k2 in r) { if (strip.indexOf(k2) < 0) { q[k2] = r[k2]; } } return q; }).filter(function (r) { return Object.keys(r).length > 2; });
          p.runs = nr.length ? nr : null;
        }
        return put(id, p);
      }));
    }
    // while a box is being typed in, the toolbar styles the selected words
    function applyInEdit(patch) {
      var ed = st.edit; if (!ed || !ed.node.isConnected) { return false; }
      ed.node.focus();
      var sel = window.getSelection();
      if (ed.range) { sel.removeAllRanges(); sel.addRange(ed.range); }
      try { document.execCommand("styleWithCSS", false, true); } catch (x) { /* older browsers */ }
      var did = false;
      function cmd(c, v) { document.execCommand(c, false, v); did = true; }
      for (var k in patch) {
        var v = patch[k];
        if (k === "b") { cmd("bold"); } else if (k === "i") { cmd("italic"); } else if (k === "u") { cmd("underline"); } else if (k === "st") { cmd("strikeThrough"); }
        else if (k === "c") { cmd("foreColor", v); } else if (k === "font") { cmd("fontName", v); }
        else if (k === "size") {
          cmd("fontSize", "7");
          Array.prototype.forEach.call(ed.node.querySelectorAll('font[size="7"], span[style*="xxx-large"]'), function (f) { var sp = el("span"); sp.style.fontSize = v + "px"; while (f.firstChild) { sp.appendChild(f.firstChild); } f.replaceWith(sp); });
        }
      }
      var sel2 = window.getSelection(); if (sel2.rangeCount) { ed.range = sel2.getRangeAt(0).cloneRange(); }
      return did;
    }

    function btn(parent, label, title, fn, cls, always) {
      var b = el("button", "ghost small " + (cls || ""), label); b.type = "button"; b.title = title; b.setAttribute("aria-label", title);
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("click", function () { if (canEdit || always || fn.always) { fn(); } });
      parent.appendChild(b); return b;
    }
    function sep() { /* the captioned groups say where one set of controls ends */ }
    // A captioned group of controls in the toolbar: the caption says what the buttons act on.
    function grp(host, caption) { var g = el("div", "sheet-group"), row = el("div", "sheet-group-row"); g.appendChild(row); g.appendChild(el("span", "sheet-cap", caption)); host.appendChild(g); return row; }
    function pick(parent, title, options, onPick, always) {
      var s = el("select", "dk-pick"); s.title = title; s.setAttribute("aria-label", title);
      var o0 = el("option", "", title); o0.value = ""; s.appendChild(o0);
      var grp = null;
      options.forEach(function (o) {
        if (o[0].charAt(0) === "#") { grp = document.createElement("optgroup"); grp.label = o[1]; s.appendChild(grp); return; }
        var op = el("option", "", o[1]); op.value = o[0]; (grp || s).appendChild(op);
      });
      s.addEventListener("change", function () { if (s.value !== "" && (canEdit || always)) { onPick(s.value); } s.value = ""; });
      if (always) { s.setAttribute("data-always", "1"); }
      parent.appendChild(s); return s;
    }
    var layoutSel = null;
    function newSlide(layout, from) {
      var s = { id: uid("s"), bg: from ? from.bg : "", els: [] };
      if (from) { s.els = clone(from.els); s.notes = from.notes || ""; s.tr = from.tr || ""; }
      else if (layout && String(layout).indexOf("ly:") === 0 && layoutOf(deck, layout.slice(3))) {
        var ly = layoutOf(deck, layout.slice(3));
        s.els = clone(ly.els || []).map(function (e) { e.id = uid("e"); return e; });
        ["bg", "bg2", "bgk", "bga", "bgimg"].forEach(function (k) { if (ly[k]) { s[k] = ly[k]; } });
      }
      else if (layout && LAYOUTS[layout]) {
        s.els = LAYOUTS[layout].map(function (p) { var e = { id: uid("e"), t: p[0], x: p[1], y: p[2], w: p[3], h: p[4], text: p[5], size: p[6] }; if (p[7]) { e.b = true; } e.al = p[8]; if (p[9]) { e.c = p[9]; } if (p[10]) { e.list = p[10]; } return e; });
        var th = THEMES[st.theme]; if (th) { s.bg = th.bg; s.els.forEach(function (e) { e.c = th.c; e.font = th.font; }); }
      }
      st.ids = [];
      run([{ t: "s+", at: st.cur + 1, slide: s }]); st.cur += 1;
    }
    // row one: slides, insert, view, present
    tools = grp(bar1, "Slide");
    btn(tools, "+ Slide", "Add a slide after this one (Ctrl+M)", function () { newSlide("blank"); });
    layoutSel = pick(tools, "New slide with layout", [["title", "Title"], ["body", "Title and body"], ["section", "Section header"], ["two", "Two columns"], ["caption", "Caption"], ["blank", "Blank"]], function (v) { newSlide(v); });
    btn(tools, "Duplicate", "Duplicate this slide", function () { newSlide(null, slide()); });
    btn(tools, "Delete slide", "Delete this slide", function () { var s = slide(); if (s && deck.slides.length > 1) { run([{ t: "s-", id: s.id }]); st.cur = Math.max(0, st.cur - 1); st.ids = []; } });
    btn(tools, "Move up", "Move this slide earlier", function () { var s = slide(); if (s && st.cur > 0) { run([{ t: "s>", id: s.id, to: st.cur - 1 }]); st.cur -= 1; } });
    btn(tools, "Move down", "Move this slide later", function () { var s = slide(); if (s && st.cur < deck.slides.length - 1) { run([{ t: "s>", id: s.id, to: st.cur + 1 }]); st.cur += 1; } });
    btn(tools, "Skip", "Leave this slide out when presenting, or put it back", function () { var s = slide(); if (s) { run([{ t: "s~", id: s.id, skip: !s.skip }]); } });
    sep(tools);
    function addEl(t, extra) { var e = { id: uid("e"), t: t, x: 140, y: 120, w: 400, h: 120 }; for (var k in extra) { e[k] = extra[k]; } run([{ t: "e", sid: slide().id, el: e }]); st.ids = [e.id]; return e; }
    tools = grp(bar1, "Add");
    btn(tools, "Text", "Add a text box", function () { addEl("text", { text: "Text", size: 32 }); });
    pick(tools, "Shape", SHAPES, function (v) { addEl(v, { fill: "#1c7ed6", w: 300, h: 180 }); });
    btn(tools, "Line", "Add a line", function () { addEl("line", { w: 400, h: 1, stroke: "#000000", sw: 4, x: 140, y: 300 }); });
    btn(tools, "Arrow", "Add an arrow", function () { addEl("arrow", { w: 400, h: 1, stroke: "#000000", sw: 4, x: 140, y: 340, ah: true }); });
    btn(tools, "Elbow connector", "Add an elbow connector; with two shapes selected it joins them and follows them when they move", function () { addConnector("elbow"); });
    btn(tools, "Curved connector", "Add a curved connector; with two shapes selected it joins them and follows them when they move", function () { addConnector("curve"); });

    var file = el("input"); file.type = "file"; file.accept = "image/png,image/jpeg,image/gif"; file.hidden = true;
    file.addEventListener("change", function () { if (file.files[0]) { pictureFrom(file.files[0]); file.value = ""; } });
    root.appendChild(file);
    btn(tools, "Picture", "Add a picture from your computer", function () { file.click(); });
    btn(tools, "By link", "Add a picture from a web address", function () {
      var u = window.prompt("Picture address (https://...)"); if (!u) { return; }
      fetch(u, { mode: "cors" }).then(function (r) { if (!r.ok) { throw new Error("no"); } return r.blob(); }).then(function (b) { pictureFrom(b); }).catch(function () { st.status = "That site does not let the picture be copied. Save it and add it from your computer."; draw(); });
    });
    sep(tools);
    // ---- diagrams, word art, equations, special characters, templates ----
    mathHooks.push(function () { draw(); });
    var DIAGRAMS = [["process", "Process"], ["cycle", "Cycle"], ["hierarchy", "Hierarchy"], ["timeline", "Timeline"], ["grid", "Grid"], ["relationship", "Relationship"]];
    var DCOL = ["#c2410c", "#1c7ed6", "#2f9e44", "#7048e8", "#0b7285", "#a61e4d"];
    // a diagram is a group of ordinary shapes, lines and text, so it edits, exports and prints like everything else on the slide
    function diagramEls(kind) {
      var out = [], X0 = 100, Y0 = 150, W = deck.w - 200, H = deck.h - 260, cx = deck.w / 2, cy = Y0 + H / 2;
      function node(shape, x, y, w, h, i, label, o) { var e = { t: shape, x: Math.round(x), y: Math.round(y), w: Math.round(w), h: Math.round(h), fill: DCOL[i % DCOL.length], text: label, size: 28, c: "#ffffff", al: "c", b: true }; for (var k in (o || {})) { e[k] = o[k]; } out.push(e); return e; }
      function vec(x1, y1, x2, y2) { out.push({ t: "arrow", x: Math.round(Math.min(x1, x2)), y: Math.round(Math.min(y1, y2)), w: Math.max(1, Math.round(Math.abs(x2 - x1))), h: Math.max(1, Math.round(Math.abs(y2 - y1))), stroke: "#868e96", sw: 4, ah: true, fx: x2 < x1, fy: y2 < y1 }); }
      function ln(x, y, w, h) { out.push({ t: "line", x: Math.round(x), y: Math.round(y), w: Math.max(1, Math.round(w)), h: Math.max(1, Math.round(h)), stroke: "#868e96", sw: 4 }); }
      var i;
      if (kind === "process") {
        var gap = 56, bw = (W - 3 * gap) / 4;
        for (i = 0; i < 4; i++) { node("round", X0 + i * (bw + gap), cy - 70, bw, 140, i, "Step " + (i + 1)); if (i < 3) { vec(X0 + i * (bw + gap) + bw + 6, cy, X0 + (i + 1) * (bw + gap) - 6, cy); } }
      } else if (kind === "cycle") {
        var rx = Math.min(W / 3, 330), ry = Math.min(H / 2 - 50, 170), pts = [];
        for (i = 0; i < 4; i++) { var a = -Math.PI / 2 + i * Math.PI / 2; pts.push([cx + rx * Math.cos(a), cy + ry * Math.sin(a)]); }
        for (i = 0; i < 4; i++) { var p = pts[i], q = pts[(i + 1) % 4]; vec(p[0] + (q[0] - p[0]) * 0.32, p[1] + (q[1] - p[1]) * 0.32, p[0] + (q[0] - p[0]) * 0.68, p[1] + (q[1] - p[1]) * 0.68); }
        for (i = 0; i < 4; i++) { node("ellipse", pts[i][0] - 110, pts[i][1] - 50, 220, 100, i, "Stage " + (i + 1)); }
      } else if (kind === "hierarchy") {
        var kw = 260, kg = (W - 3 * kw) / 2, ty = Y0 + 10, ky = Y0 + 250;
        ln(cx, ty + 100, 1, 70); ln(X0 + kw / 2, ty + 170, 2 * (kw + kg), 1);
        for (i = 0; i < 3; i++) { ln(X0 + i * (kw + kg) + kw / 2, ty + 170, 1, ky - ty - 170); node("round", X0 + i * (kw + kg), ky, kw, 100, i + 1, "Team " + (i + 1)); }
        node("round", cx - 150, ty, 300, 100, 0, "Leader");
      } else if (kind === "timeline") {
        ln(X0, cy, W, 1); out[out.length - 1].sw = 6;
        for (i = 0; i < 5; i++) {
          var mx = X0 + 40 + i * ((W - 80) / 4);
          node("ellipse", mx - 18, cy - 18, 36, 36, i, "");
          out.push({ t: "text", x: Math.round(mx - 100), y: Math.round(i % 2 ? cy + 40 : cy - 130), w: 200, h: 90, text: "Milestone " + (i + 1) + "\nDate", size: 24, al: "c", c: "#212529" });
        }
      } else if (kind === "grid") {
        var cw = (W - 2 * 30) / 3, ch = (H - 30) / 2;
        for (i = 0; i < 6; i++) { node("round", X0 + (i % 3) * (cw + 30), Y0 + Math.floor(i / 3) * (ch + 30), cw, ch, i, "Item " + (i + 1)); }
      } else {
        var r = 150, d = 85;
        node("ellipse", cx - d - r, cy + 49 - r, 2 * r, 2 * r, 1, "A", { op: 0.6, size: 40 });
        node("ellipse", cx + d - r, cy + 49 - r, 2 * r, 2 * r, 3, "B", { op: 0.6, size: 40 });
        node("ellipse", cx - r, cy - 98 - r, 2 * r, 2 * r, 0, "C", { op: 0.6, size: 40 });
      }
      return out;
    }
    pick(tools, "Diagram", DIAGRAMS, function (v) {
      var g = uid("g"), ids = [], ops = diagramEls(v).map(function (e) { e.id = uid("e"); e.g = g; ids.push(e.id); return { t: "e", sid: slide().id, el: e }; });
      run(ops); st.ids = ids;
    });
    var WORDART = [["outline", "Outline"], ["shadow", "Shadow"], ["glow", "Glow"], ["gradient", "Gradient"], ["neon", "Neon"], ["retro", "Retro"], ["none", "Plain"]];
    var WACOL = { outline: "#c2410c", shadow: "#212529", glow: "#1c7ed6", gradient: "#c2410c", neon: "#e64980", retro: "#c2410c" };
    pick(tools, "Word art", WORDART, function (v) {
      var texts = selEls().filter(function (e) { return e.t === "text"; });
      if (texts.length) { run(texts.map(function (e) { return put(e.id, { wa: v === "none" ? "" : v }); })); return; }
      if (v === "none") { return; }
      addEl("text", { text: "Word art", size: 96, b: true, al: "c", w: 760, h: 150, x: Math.round(deck.w / 2 - 380), y: Math.round(deck.h / 2 - 75), wa: v, c: WACOL[v], font: "Impact" });
    });
    function eqDialog(item) {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-eqdlg"), ta = el("textarea"), prev = el("div", "dk-eqprev");
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Equation");
      box.appendChild(el("h3", "", item ? "Edit equation" : "Insert equation"));
      box.appendChild(el("p", "small", "Write it as LaTeX. The preview shows what lands on the slide."));
      ta.value = item ? item.text : "x = \\frac{-b \\pm \\sqrt{b^{2} - 4ac}}{2a}"; ta.rows = 3; ta.setAttribute("aria-label", "LaTeX"); ta.spellcheck = false; box.appendChild(ta);
      var quick = el("div", "dk-eqquick");
      [["Fraction", "\\frac{a}{b}"], ["Root", "\\sqrt{x}"], ["Power", "x^{2}"], ["Index", "x_{i}"], ["Sum", "\\sum_{i=1}^{n} x_i"], ["Integral", "\\int_{a}^{b} f(x)\\,dx"], ["Limit", "\\lim_{x \\to \\infty} f(x)"], ["Greek", "\\alpha\\ \\beta\\ \\gamma\\ \\pi\\ \\theta"], ["Matrix", "\\begin{bmatrix} a & b \\\\ c & d \\end{bmatrix}"], ["Plus minus", "\\pm"], ["Arrow", "\\rightarrow"], ["Not equal", "\\neq"]].forEach(function (q) {
        var b = el("button", "ghost small", q[0]); b.type = "button"; b.addEventListener("click", function () { var s = ta.selectionStart, e = ta.selectionEnd; ta.value = ta.value.slice(0, s) + q[1] + ta.value.slice(e); ta.focus(); ta.selectionStart = ta.selectionEnd = s + q[1].length; show(); }); quick.appendChild(b);
      });
      box.appendChild(quick); box.appendChild(prev);
      function show() { prev.textContent = ta.value; needMath(function () { window.hearthMath.render(ta.value, prev, true); }); }
      ta.addEventListener("input", show); show();
      var ok = el("button", "primary small", item ? "Update" : "Insert"), no = el("button", "ghost small", "Cancel"); ok.type = "button"; no.type = "button";
      ok.addEventListener("click", function () {
        var v = ta.value.trim().slice(0, 2000); o.remove(); if (!v) { return; }
        if (item) { run([put(item.id, { text: v })]); } else { addEl("eq", { text: v, size: 44, al: "c", c: "#000000", w: 640, h: 130, x: Math.round(deck.w / 2 - 320), y: Math.round(deck.h / 2 - 65) }); }
      });
      no.addEventListener("click", function () { o.remove(); });
      var row = el("div", "dk-eqrow"); row.appendChild(ok); row.appendChild(no); box.appendChild(row);
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o); ta.focus();
    }
    btn(tools, "Equation", "Insert an equation written in LaTeX", function () { eqDialog(null); });
    btn(tools, "Edit equation", "Change the selected equation", function () { var e = selEls()[0]; if (e && e.t === "eq") { eqDialog(e); } });
    var SYMS = [["Arrows", "\u2190 \u2192 \u2191 \u2193 \u2194 \u21D2 \u21D4 \u21A9 \u2197 \u2198"], ["Math", "\u00B1 \u00D7 \u00F7 \u2260 \u2248 \u2264 \u2265 \u221E \u221A \u2211 \u220F \u222B \u2202 \u2206 \u00B0 \u00B5 \u2030 \u00B2 \u00B3"], ["Greek", "\u03B1 \u03B2 \u03B3 \u03B4 \u03B5 \u03B8 \u03BB \u03BC \u03C0 \u03C3 \u03C6 \u03C9 \u0394 \u03A3 \u03A9"], ["Marks", "\u2022 \u25E6 \u25AA \u2605 \u2606 \u2713 \u2717 \u00A7 \u00B6 \u2020 \u00A9 \u00AE \u2122 \u2026 \u2014"], ["Money", "$ \u20AC \u00A3 \u00A5 \u00A2 \u20B9 \u20A9"], ["Emoji", "\uD83D\uDE00 \uD83D\uDE0A \uD83D\uDE0D \uD83E\uDD14 \uD83D\uDC4D \uD83D\uDC4F \uD83D\uDE4C \uD83D\uDD25 \u2B50 \u2705 \u274C \u26A0\uFE0F \uD83D\uDCA1 \uD83C\uDFAF \uD83D\uDE80 \uD83D\uDCC8 \uD83D\uDCC5 \uD83D\uDCCE \uD83D\uDD12 \uD83C\uDF89"]];
    function symbolDialog() {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-symdlg"), ed = document.activeElement && document.activeElement.isContentEditable ? document.activeElement : null, saved = null;
      if (ed && window.getSelection().rangeCount) { saved = window.getSelection().getRangeAt(0).cloneRange(); }
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Special characters");
      box.appendChild(el("h3", "", "Special characters"));
      box.appendChild(el("p", "small", ed ? "Click one to put it in the text you are editing." : "Click one to add it on the slide as text."));
      SYMS.forEach(function (g) {
        box.appendChild(el("b", "small", g[0])); var row = el("div", "dk-symrow");
        g[1].split(" ").forEach(function (ch) {
          var b = el("button", "ghost", ch); b.type = "button"; b.setAttribute("aria-label", "Insert " + ch);
          b.addEventListener("mousedown", function (e) { e.preventDefault(); });
          b.addEventListener("click", function () {
            if (ed && document.body.contains(ed)) { ed.focus(); if (saved) { var s = window.getSelection(); s.removeAllRanges(); s.addRange(saved); } document.execCommand("insertText", false, ch); saved = window.getSelection().rangeCount ? window.getSelection().getRangeAt(0).cloneRange() : saved; }
            else { o.remove(); addEl("text", { text: ch, size: 96, al: "c", w: 200, h: 140 }); }
          });
          row.appendChild(b);
        });
        box.appendChild(row);
      });
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o);
    }
    btn(tools, "Zoom in", "Zoom the slide in (Ctrl+scroll up, or pinch)", function () { slideZoomStep(1); }, "", true);
    btn(tools, "Zoom out", "Zoom the slide out (Ctrl+scroll down, or pinch)", function () { slideZoomStep(-1); }, "", true);
    btn(tools, "Fit slide", "Fit the slide to the window", function () { slideZoomTo(1); }, "", true);
    btn(tools, "High contrast", "Draw the menus, toolbar and focus marks in high contrast", function () { root.classList.toggle("dk-hc"); try { window.localStorage.setItem("hearth.hc", root.classList.contains("dk-hc") ? "1" : "0"); } catch (x) { /* storage off */ } st.status = root.classList.contains("dk-hc") ? "High contrast is on." : "High contrast is off."; draw(); }, "", true);
    if (window.localStorage && window.localStorage.getItem("hearth.hc") === "1") { root.classList.add("dk-hc"); }
    btn(tools, "Accessibility check", "List the pictures and shapes that have no description for a screen reader", function () {
      var missing = []; deck.slides.forEach(function (sl, i) { (sl.els || []).forEach(function (e) { if ((e.t === "img" || e.t === "chart" || e.t === "video") && !e.alt) { missing.push({ i: i, id: e.id }); } }); });
      if (!missing.length) { st.status = "Every picture, chart and video has a description."; draw(); return; }
      st.cur = missing[0].i; st.ids = [missing[0].id]; st.status = missing.length + " picture, chart or video item" + (missing.length === 1 ? " has" : "s have") + " no description. The first is selected; use Format > Alt text."; draw();
    }, "", true);
    btn(tools, "Suggesting", "Suggesting mode: edits to items already on a slide are saved as suggestions instead of changes", function () { st.suggest = !st.suggest; st.status = st.suggest ? "Suggesting: your edits to items on a slide are proposals until someone accepts them." : "Editing: your changes apply at once."; if (st.suggest) { sgPanel.hidden = false; } draw(); }, "", true);
    btn(tools, "Review suggestions", "Show the suggestions on this slide to accept or reject", function () { sgPanel.hidden = !sgPanel.hidden; draw(); }, "", true);
    btn(tools, "Special characters", "Arrows, math signs, Greek letters, marks and emoji", function () { symbolDialog(); });
    function useTemplate(key) {
      var fresh = deck.slides.length === 1 && deck.slides[0].els.every(function (e) { return e.t === "text" && e.w >= 1000 && (e.size === 64 || e.size === 28); }) && !deck.slides[0].notes;
      var sls = templateSlides(key, uid), sx = deck.w / 1280, sy = deck.h / 720;
      if (sx !== 1 || sy !== 1) { sls.forEach(function (s) { s.els.forEach(function (e) { e.x = Math.round(e.x * sx); e.w = Math.max(1, Math.round(e.w * sx)); e.y = Math.round(e.y * sy); e.h = Math.max(1, Math.round(e.h * sy)); }); }); }
      var at = fresh ? 1 : deck.slides.length, ops = sls.map(function (s, i) { return { t: "s+", at: at + i, slide: s }; });
      if (fresh) { ops.push({ t: "s-", id: deck.slides[0].id }); }
      st.ids = []; run(ops); st.cur = fresh ? 0 : at; st.status = "Template added: " + sls.length + " slides."; draw();
    }
    function publishDialog() {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-pubdlg"), body = el("div");
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Publish to the web");
      box.appendChild(el("h3", "", "Publish to the web")); box.appendChild(body);
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
      function call(path, post) { return fetch("/slides/" + docId + "/" + path, { method: post ? "POST" : "GET", credentials: "same-origin", headers: { Accept: "application/json" } }).then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || "failed"); } return j; }); }); }
      function show(j) {
        body.textContent = "";
        if (!j.published) {
          body.appendChild(el("p", "small", "Anyone with the link can read this presentation, with no sign in. They cannot change it. You can stop at any time and the link stops working."));
          var go = el("button", "primary small", "Publish"); go.type = "button"; go.disabled = !j.canManage;
          go.addEventListener("click", function () { call("publish", true).then(show).catch(function (x) { body.appendChild(el("p", "small", x.message)); }); }); body.appendChild(go);
          if (!j.canManage) { body.appendChild(el("p", "small", "Only someone who can edit the presentation publishes it.")); }
          return;
        }
        var url = window.location.origin + j.path;
        body.appendChild(el("p", "small", "This presentation is published. Anyone with this link can read it."));
        var link = el("input"); link.readOnly = true; link.value = url; link.setAttribute("aria-label", "Public link"); link.style.width = "100%"; body.appendChild(link);
        var cp = el("button", "ghost small", "Copy link"); cp.type = "button"; cp.addEventListener("click", function () { link.select(); if (navigator.clipboard) { navigator.clipboard.writeText(url).catch(function () {}); } else { document.execCommand("copy"); } cp.textContent = "Copied"; }); body.appendChild(cp);
        var open = el("a", "button small", "Open"); open.href = url; open.target = "_blank"; open.rel = "noopener"; body.appendChild(open);
        body.appendChild(el("p", "small", "Embed it in a page:"));
        var code = el("textarea"); code.readOnly = true; code.rows = 3; code.style.width = "100%"; code.setAttribute("aria-label", "Embed code");
        code.value = '<iframe src="' + url + '?embed=1" width="960" height="569" frameborder="0" allowfullscreen></iframe>'; body.appendChild(code);
        if (j.canManage) { var stop = el("button", "ghost small", "Stop publishing"); stop.type = "button"; stop.addEventListener("click", function () { call("unpublish", true).then(show).catch(function () {}); }); body.appendChild(stop); }
      }
      call("publish", false).then(show).catch(function (x) { body.textContent = x.message; });
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o);
    }
    btn(tools, "Publish to the web", "Share a read only link to this presentation, and the code to embed it", function () { publishDialog(); }, "", true);
    btn(tools, "Templates", "Start from one of our own decks", function () { templateGallery(deck.w, deck.h, uid, useTemplate, function (d, s, w) { return scaled(d, s, w); }); });
    tools = grp(bar1, "Edit");
    btn(tools, "Undo", "Undo (Ctrl+Z)", undo); btn(tools, "Redo", "Redo (Ctrl+Y)", redo);
    btn(tools, "Find", "Find and replace (Ctrl+H)", function () { toggleFind(); });
    btn(tools, "Sorter", "Show every slide as a grid", function () { st.sorter = !st.sorter; draw(); }, "", true);
    tools = grp(bar1, "Deck");
    btn(tools, "Master", "Edit the master: items placed there show on every slide", function () { st.master = !st.master; st.layout = null; st.ids = []; draw(); }, "", true);
    btn(tools, "Edit layouts", "Edit the layouts new slides start from: add, change, rename and delete them", function () { if (st.layout) { st.layout = null; st.ids = []; draw(); return; } layoutsDialog(); }, "", true);
    btn(tools, "Slide number", "Put the slide number on every slide", function () {
      st.master = true; st.ids = [];
      var e = { id: uid("e"), t: "text", x: deck.w - 180, y: deck.h - 70, w: 140, h: 44, text: "{n}", size: 20, al: "r", c: "#868e96" };
      run([{ t: "e", sid: "master", el: e }]); st.ids = [e.id]; draw();
    });
    pick(tools, "Theme", Object.keys(THEMES).map(function (k) { return [k, THEMES[k].name]; }), function (v) { applyTheme(v); });
    pick(tools, "Slide size", SIZES, function (v) {
      if (v === "custom") {
        // Google asks for inches; the deck is 128 pixels to the inch, so 10 by 5.625 is the 1280 by 720 widescreen
        var a = window.prompt("Custom slide size in inches, width by height (for example 10 x 5.625). Width 3.2 to 31, height 2.4 to 31.", (Math.round(deck.w / 128 * 1000) / 1000) + " x " + (Math.round(deck.h / 128 * 1000) / 1000));
        if (!a) { return; }
        var m = /^\s*([0-9]*\.?[0-9]+)\s*(?:x|by|,|\u00d7)\s*([0-9]*\.?[0-9]+)\s*$/i.exec(a);
        var cw = m ? Math.round(+m[1] * 128) : 0, ch = m ? Math.round(+m[2] * 128) : 0;
        if (!m || cw < 400 || cw > 4000 || ch < 300 || ch > 4000) { st.status = "That size does not fit. Use inches, width 3.2 to 31 and height 2.4 to 31, like 10 x 5.625."; draw(); return; }
        run([{ t: "sz", w: cw, h: ch }]); st.status = "Slide size is " + (cw / 128) + " by " + (ch / 128) + " inches."; draw(); return;
      }
      var p = v.split("x"); run([{ t: "sz", w: +p[0], h: +p[1] }]);
    });
    pick(tools, "Transition", TRANS, function (v) { run([{ t: "s~", id: slide().id, tr: v === "none" ? "" : v }]); });
    sep(tools);
    tools = grp(bar1, "Show");
    btn(tools, "Present", "Present full screen (Ctrl+Enter)", function () { present(st.cur, {}); }, "primary", true);
    btn(tools, "From start", "Present from the first slide", function () { present(0, {}); }, "", true);
    btn(tools, "Presenter view", "Present with a presenter window for notes and a timer", function () { present(st.cur, { presenter: true }); }, "", true);
    btn(tools, "Comment", "Comment on the selected item, or on this slide (Ctrl+Alt+M)", function () { startComment(); }, "", true);
    btn(tools, "Comments", "Show or hide the comments", function () { toggleComments(); }, "", true);
    btn(tools, "Questions", "Audience questions: ask one, vote, or see what the audience asked", function () { toggleQA(); }, "", true);
    var peersEl = el("span", "sheet-peers"); bar1.appendChild(peersEl);

    // row two: format the selection
    tools2 = grp(bar2, "Text");
    var fsel = el("select", "dk-pick dk-font"); fsel.title = "Font"; fsel.setAttribute("aria-label", "Font");
    FONTS.forEach(function (f) { var o = el("option", "", f); o.value = f; fsel.appendChild(o); });
    fsel.addEventListener("change", function () { if (st.ids.length) { putSel({ font: fsel.value }); } });
    tools2.appendChild(fsel);
    var num = el("input", "dk-size"); num.type = "number"; num.min = 6; num.max = 400; num.title = "Text size"; num.setAttribute("aria-label", "Text size");
    num.addEventListener("change", function () { if (st.ids.length) { putSel({ size: Math.max(6, Math.min(400, +num.value || 24)) }); } });
    tools2.appendChild(num);
    function tog(k) { return function () { if (st.edit && (k === "b" || k === "i" || k === "u" || k === "st")) { var q = {}; q[k] = true; putSel(q); return; } var es = selEls(); if (es.length) { var p = {}; p[k] = !es[0][k]; putSel(p); } }; }
    btn(tools2, "B", "Bold (Ctrl+B)", tog("b"), "tb-b"); btn(tools2, "I", "Italic (Ctrl+I)", tog("i"), "tb-i"); btn(tools2, "U", "Underline (Ctrl+U)", tog("u"), "tb-u"); btn(tools2, "S", "Strikethrough", tog("st"), "tb-s");
    tools2 = grp(bar2, "Align");
    btn(tools2, "Left", "Align left", function () { putSel({ al: "l" }); });
    btn(tools2, "Center", "Center", function () { putSel({ al: "c" }); });
    btn(tools2, "Right", "Align right", function () { putSel({ al: "r" }); });
    btn(tools2, "Top", "Align text to the top", function () { cellVA("t"); });
    btn(tools2, "Middle", "Align text to the middle", function () { cellVA("m"); });
    btn(tools2, "Bottom", "Align text to the bottom", function () { cellVA("b"); });
    function cellVA(v) { var e = selEls()[0]; if (e && e.t === "table") { tableEdit(function (t, c) { t.va = t.va || {}; t.va[c.r + "," + c.c] = v; }); } else { putSel({ va: v }); } }
    tools2 = grp(bar2, "Paragraph");
    btn(tools2, "Bullets", "Bulleted list", function () { var e = selEls()[0]; putSel({ list: e && e.list === "ul" ? "" : "ul" }); });
    btn(tools2, "Numbers", "Numbered list", function () { var e = selEls()[0]; putSel({ list: e && e.list === "ol" ? "" : "ol" }); });
    pick(tools2, "Spacing", [["1", "Single"], ["1.15", "1.15"], ["1.5", "1.5"], ["2", "Double"]], function (v) { putSel({ ls: +v }); });
    btn(tools2, "Link", "Link the selected item to a web address or a slide (Ctrl+K)", function () { linkDialog(); });
    sep(tools2);
    tools2 = grp(bar2, "Color");
    function color(label, apply, def) {
      var l = el("label", "small sheet-color", label), i = el("input"); i.type = "color"; i.value = def;
      i.addEventListener("change", function () { if (canEdit) { apply(i.value); } }); l.appendChild(i); tools2.appendChild(l);
    }
    color("Text ", function (v) { putSel({ c: v }); }, "#000000");
    color("Fill ", function (v) { putSel({ fill: v }); }, "#1c7ed6");
    pick(tools2, "Gradient", [["none", "No gradient"], ["linear:0", "Left to right"], ["linear:90", "Top to bottom"], ["linear:45", "Diagonal"], ["radial:0", "Radial"]], function (v) {
      var p = v.split(":"), es = selEls().filter(function (e) { return e.fill || e.t === "rect" || e.t === "ellipse" || e.t === "round" || POLY[e.t]; });
      run(es.map(function (e) {
        if (p[0] === "none") { return put(e.id, { gk: "" }); }
        return put(e.id, { gk: p[0], ga: +p[1], fill: e.fill || "#1c7ed6", fill2: e.fill2 || "#ffffff" });
      }));
    });
    color("Gradient end ", function (v) { run(selEls().map(function (e) { return put(e.id, { fill2: v, fill: e.fill || "#1c7ed6", gk: e.gk || "linear", ga: e.ga || 0 }); })); }, "#ffffff");
    color("Line ", function (v) { run(selEls().map(function (e) { return put(e.id, { stroke: v, sw: e.sw || 3 }); })); }, "#000000");
    color("Background ", function (v) { run([{ t: "s~", id: slide().id, bg: v }]); }, "#ffffff");
    btn(tools2, "All slides", "Use this slide's background on every slide", function () { var b = slide(); run(deck.slides.map(function (s) { return { t: "s~", id: s.id, bg: b.bg || "", bg2: b.bg2 || "", bgk: b.bgk || "", bga: b.bga || 0, bgimg: b.bgimg || "" }; })); });
    tools2 = grp(bar2, "Line");
    pick(tools2, "Weight", [["1", "1 px"], ["2", "2 px"], ["4", "4 px"], ["8", "8 px"], ["16", "16 px"]], function (v) { run(selEls().map(function (e) { return put(e.id, { sw: +v, stroke: e.stroke || "#000000" }); })); });
    pick(tools2, "Dash", [["solid", "Solid"], ["dash", "Dashed"], ["dot", "Dotted"]], function (v) { putSel({ dash: v === "solid" ? "" : v }); });
    btn(tools2, "Arrowhead", "Arrowhead at the end of a line", function () { var e = selEls()[0]; putSel({ ah: !(e && e.ah) }); });
    tools2 = grp(bar2, "Effects");
    pick(tools2, "Transparency", [["0", "None"], ["0.75", "25%"], ["0.5", "50%"], ["0.25", "75%"]], function (v) { putSel({ op: +v }); });
    btn(tools2, "Shadow", "Drop shadow", tog("sh"));
    sep(tools2);
    tools2 = grp(bar2, "Arrange");
    btn(tools2, "Rotate", "Turn 90 degrees", function () { var e = selEls()[0]; if (e) { var r = ((e.rot || 0) + 90) % 360; putSel({ rot: r > 180 ? r - 360 : r }); } });
    btn(tools2, "Flip", "Flip across", tog("fx"));
    btn(tools2, "Flip down", "Flip down", tog("fy"));
    btn(tools2, "Front", "Bring to front", function () { run(st.ids.map(function (id) { return { t: "ez", sid: slide().id, id: id, z: "front" }; })); });
    btn(tools2, "Forward", "Bring forward (Ctrl+Up)", function () { run(st.ids.map(function (id) { return { t: "ez", sid: slide().id, id: id, z: "fwd" }; })); });
    btn(tools2, "Backward", "Send backward (Ctrl+Down)", function () { run(st.ids.map(function (id) { return { t: "ez", sid: slide().id, id: id, z: "bwd" }; })); });
    btn(tools2, "Back", "Send to back", function () { run(st.ids.slice().reverse().map(function (id) { return { t: "ez", sid: slide().id, id: id, z: "back" }; })); });
    sep(tools2);
    tools2 = grp(bar2, "Layout");
    pick(tools2, "Align", [["l", "Left"], ["c", "Center"], ["r", "Right"], ["t", "Top"], ["m", "Middle"], ["b", "Bottom"], ["dh", "Distribute horizontally"], ["dv", "Distribute vertically"]], function (v) { alignSel(v); });
    btn(tools2, "Group", "Group the selected items (Ctrl+G)", function () { group(true); });
    btn(tools2, "Ungroup", "Ungroup (Ctrl+Shift+G)", function () { group(false); });
    tools2 = grp(bar2, "Clipboard");
    btn(tools2, "Copy", "Copy (Ctrl+C)", function () { copySel(); }, "", true);
    btn(tools2, "Cut", "Cut (Ctrl+X)", function () { copySel(); removeSel(); });
    btn(tools2, "Paste", "Paste (Ctrl+V)", function () { pasteClip(); });
    btn(tools2, "Remove", "Remove the selected items (Delete)", function () { removeSel(); });
    sep(tools2);
    tools2 = grp(bar2, "Animate");
    function animSet(fx) {
      var s = slide(), list = (s.an || []).slice();
      st.ids.forEach(function (id) {
        var i = -1; list.forEach(function (a, k) { if (a.id === id) { i = k; } });
        if (fx === "none") { if (i >= 0) { list.splice(i, 1); } return; }
        var a = { id: id, fx: fx, on: st.animOn || "click" }; if (i >= 0 && list[i].bp) { a.bp = true; }
        if (i >= 0) { list[i] = a; } else { list.push(a); }
      });
      run([{ t: "an", id: s.id, an: list }]);
    }
    pick(tools2, "Animation", [["appear", "Appear"], ["fade", "Fade in"], ["fly", "Fly in"], ["zoom", "Zoom in"], ["spin", "Spin in"], ["none", "No animation"]], animSet);
    pick(tools2, "Start", [["click", "On click"], ["with", "With previous"], ["after", "After previous"]], function (v) {
      st.animOn = v; var s = slide(), list = (s.an || []).map(function (a) { return st.ids.indexOf(a.id) >= 0 ? { id: a.id, fx: a.fx, on: v, bp: a.bp || undefined } : a; });
      if (list.length) { run([{ t: "an", id: s.id, an: list }]); }
    });
    btn(tools2, "By paragraph", "Animate the paragraphs of the selected text one click at a time, or all at once", function () {
      var sl = slide(), list = (sl.an || []).slice(), on = false, any = false;
      st.ids.forEach(function (id) { list.forEach(function (a) { if (a.id === id) { any = true; if (!a.bp) { on = true; } } }); });
      if (!any) { st.status = "Give the text an animation first, then turn on By paragraph."; draw(); return; }
      run([{ t: "an", id: sl.id, an: list.map(function (a) { if (st.ids.indexOf(a.id) < 0) { return a; } var q = { id: a.id, fx: a.fx, on: a.on }; if (on) { q.bp = true; } return q; }) }]);
    });
    tools2 = grp(bar2, "Chart");
    var S = window.HearthSheets;
    // read a chart's numbers out of a sheet: the same rule the sheet uses, first row and column are labels
    function snapOf(grid, ch) {
      var m = /^([A-Z]+)([0-9]+):([A-Z]+)([0-9]+)$/.exec(ch.range || ""); if (!m) { return null; }
      var c1 = S.colIndex(m[1]), r1 = +m[2] - 1, c2 = S.colIndex(m[3]), r2 = +m[4] - 1, ev = new S.Eval(grid), labels = [], series = [], i, j;
      if (r2 - r1 > 200 || c2 - c1 > 12) { return null; }
      for (j = c1 + 1; j <= c2; j++) { series.push({ name: S.text(ev.cell(S.addr(r1, j))), v: [] }); }
      for (i = r1 + 1; i <= r2; i++) { labels.push(S.text(ev.cell(S.addr(i, c1)))); for (j = c1 + 1; j <= c2; j++) { var v = ev.cell(S.addr(i, j)); series[j - c1 - 1].v.push(v.k === "n" ? v.n : 0); } }
      if (!labels.length || !series.length) { return null; }
      return JSON.stringify({ type: ch.type === "line" || ch.type === "pie" ? ch.type : "bar", title: ch.title || "", labels: labels, series: series });
    }
    function readSheet(id) {
      return fetch("/collab/" + id + "/open", { credentials: "same-origin", headers: { "Accept": "application/json" } }).then(function (r) { return r.json().then(function (j) { if (r.status !== 200) { throw new Error(j.error || "cannot open that sheet"); } return S.parse(j.body); }); });
    }
    btn(tools2, "From Sheets", "Add a chart from a Hearth sheet", function () {
      var u = window.prompt("The sheet's address, for example /sheets/1234..., or its id"); if (!u) { return; }
      var m = /([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/i.exec(u); if (!m) { st.status = "That is not a sheet address."; draw(); return; }
      readSheet(m[1]).then(function (g) {
        var cs = g.charts || [];
        if (!cs.length) { st.status = "That sheet has no charts yet. Make one in Sheets first."; draw(); return; }
        var k = 0;
        if (cs.length > 1) { var a = window.prompt("Which chart? " + cs.map(function (c, i) { return (i + 1) + " " + (c.title || c.range); }).join(", ")); if (a === null) { return; } k = Math.max(0, Math.min(cs.length - 1, (+a || 1) - 1)); }
        var snap = snapOf(g, cs[k]); if (!snap) { st.status = "That chart could not be read."; draw(); return; }
        addEl("chart", { sheet: m[1], cid: cs[k].id, snap: snap, w: 640, h: 360, x: 200, y: 140, alt: cs[k].title || "Chart from a sheet" });
      }).catch(function (x) { st.status = x.message; draw(); });
    });
    btn(tools2, "Update charts", "Read every chart on this deck again from its sheet", function () {
      var jobs = {}, ops = [];
      deck.slides.forEach(function (sl) { sl.els.forEach(function (e) { if (e.t === "chart" && e.sheet) { (jobs[e.sheet] = jobs[e.sheet] || []).push({ sid: sl.id, e: e }); } }); });
      var ids = Object.keys(jobs); if (!ids.length) { st.status = "No chart here is linked to a sheet."; draw(); return; }
      Promise.all(ids.map(function (id) { return readSheet(id).then(function (g) { jobs[id].forEach(function (j) { var ch = (g.charts || []).filter(function (c) { return c.id === j.e.cid; })[0], snap = ch && snapOf(g, ch); if (snap && snap !== j.e.snap) { ops.push({ t: "e", sid: j.sid, el: { id: j.e.id, snap: snap } }); } }); }).catch(function () {}); })).then(function () { run(ops); st.status = ops.length ? ops.length + " chart" + (ops.length === 1 ? "" : "s") + " updated." : "Every chart is up to date."; draw(); });
    });
    tools2 = grp(bar2, "Media");
    function addMedia(kind) {
      var u = window.prompt((kind === "audio" ? "Audio" : "Video") + " address: a YouTube link, or a file on this site (/files/...)");
      if (!u) { return; }
      u = u.trim();
      if (!/^(https:\/\/|\/(?!\/))/.test(u) || /[\\"'<> ]/.test(u)) { st.status = "Use an https address or a path on this site."; draw(); return; }
      addEl(kind, { url: u, w: kind === "audio" ? 420 : 640, h: kind === "audio" ? 60 : 360, x: 200, y: 160 });
    }
    btn(tools2, "Video", "Add a video from a YouTube link or this site", function () { addMedia("video"); });
    btn(tools2, "Audio", "Add audio from this site", function () { addMedia("audio"); });
    btn(tools2, "Autoplay", "Start by itself when the slide shows", tog("auto"));
    btn(tools2, "Loop", "Play again when it ends", tog("loop"));
    btn(tools2, "Start/stop", "Set where in the media it starts and stops, in seconds", function () {
      var e = selEls()[0]; if (!e || (e.t !== "video" && e.t !== "audio")) { return; }
      var a = window.prompt("Start at (seconds)", String(e.vs || 0)); if (a === null) { return; }
      var b = window.prompt("Stop at (seconds, 0 for the end)", String(e.ve || 0)); if (b === null) { return; }
      putSel({ vs: Math.max(0, +a || 0), ve: Math.max(0, +b || 0) });
    });
    tools2 = grp(bar2, "Table");
    pick(tools2, "Insert table", [["2x2", "2 by 2"], ["3x3", "3 by 3"], ["4x4", "4 by 4"], ["5x3", "5 rows by 3"], ["3x5", "3 rows by 5"]], function (v) {
      var p = v.split("x"), r = +p[0], c = +p[1], rows = [];
      for (var i = 0; i < r; i++) { var row = []; for (var j = 0; j < c; j++) { row.push(i === 0 ? "Header " + (j + 1) : ""); } rows.push(row); }
      addEl("table", { size: 22, w: 700, h: r * 56, x: 140, y: 120, tbl: JSON.stringify({ rows: rows, head: true }) });
    });
    function tableEdit(fn) {
      var e = selEls()[0]; if (!e || e.t !== "table") { return; }
      var t; try { t = JSON.parse(e.tbl); } catch (x) { return; }
      var cell = st.cell && st.cell.id === e.id ? st.cell : { r: t.rows.length - 1, c: t.rows[0].length - 1 }, rowH = e.h / t.rows.length;
      var patch = {}; fn(t, cell, patch);
      patch.tbl = JSON.stringify(t); patch.h = Math.max(30, Math.round(rowH * t.rows.length));
      if (patch.tbl.length > 60000) { st.status = "That table is too large."; draw(); return; }
      run([put(e.id, patch)]);
    }
    // dragging the line between two columns or two rows of a selected table moves it
    function tableBorderDrag(item, tc, axis, e0) {
      var t; try { t = JSON.parse(item.tbl); } catch (x) { return; }
      var tabNode = tc.closest("table"), rows = t.rows.length, cols = t.rows[0].length;
      var k = axis === "c" ? (+tc.dataset.c + (tc.colSpan || 1) - 1) : (+tc.dataset.r + (tc.rowSpan || 1) - 1);
      if (axis === "c" && k >= cols - 1) { return; }
      st.busy = true;
      var trs = tabNode.querySelectorAll("tr"), hs = [], i;
      for (i = 0; i < trs.length; i++) { hs.push(trs[i].getBoundingClientRect().height / stageScale); }
      var cwd = t.cw && t.cw.length === cols ? t.cw.slice() : t.rows[0].map(function () { return 1; }), csum = cwd.reduce(function (a, b) { return a + b; }, 0);
      var guide = el("div", "dk-marquee"); st.canvas.appendChild(guide);
      var base = st.canvas.getBoundingClientRect();
      function place(ev) {
        var dx = (ev.clientX - e0.clientX) / stageScale, dy = (ev.clientY - e0.clientY) / stageScale, nb = tc.getBoundingClientRect();
        if (axis === "c") { guide.style.left = ((nb.right - base.left) / stageScale + dx) + "px"; guide.style.top = ((tabNode.getBoundingClientRect().top - base.top) / stageScale) + "px"; guide.style.width = "1px"; guide.style.height = item.h + "px"; }
        else { guide.style.top = ((nb.bottom - base.top) / stageScale + dy) + "px"; guide.style.left = ((tabNode.getBoundingClientRect().left - base.left) / stageScale) + "px"; guide.style.height = "1px"; guide.style.width = item.w + "px"; }
      }
      place(e0);
      var mv = function (ev) { place(ev); };
      var up = function (ev) {
        document.removeEventListener("mousemove", mv); document.removeEventListener("mouseup", up); st.busy = false; guide.remove();
        var dx = (ev.clientX - e0.clientX) / stageScale, dy = (ev.clientY - e0.clientY) / stageScale, patch = {};
        if (axis === "c") {
          var unit = csum / item.w, d = Math.max(-(cwd[k] - csum * 0.03), Math.min(cwd[k + 1] - csum * 0.03, dx * unit));
          if (Math.abs(dx) < 1) { draw(); return; }
          cwd[k] += d; cwd[k + 1] -= d; t.cw = cwd.map(function (w) { return Math.round(w * 10000) / 10000; });
        } else {
          if (Math.abs(dy) < 1) { draw(); return; }
          var minH = 18, nh = hs.slice(), last = k >= rows - 1;
          if (last) { nh[k] = Math.max(minH, nh[k] + dy); } else { var dd = Math.max(minH - nh[k], Math.min(nh[k + 1] - minH, dy)); nh[k] += dd; nh[k + 1] -= dd; }
          var tot = nh.reduce(function (a, b) { return a + b; }, 0);
          t.rh = nh.map(function (h) { return Math.round(h / tot * 10000) / 100; });
          patch.h = Math.round(tot);
        }
        patch.tbl = JSON.stringify(t); run([put(item.id, patch)]);
      };
      document.addEventListener("mousemove", mv); document.addEventListener("mouseup", up);
    }
    // merged cells follow the rows and columns that are added and taken away
    function mgShift(t, axis, at, by) {
      ["fl", "va"].forEach(function (key) {
        if (!t[key]) { return; }
        var nf = {}, ix = axis === "r" ? 0 : 1;
        Object.keys(t[key]).forEach(function (k) { var q = k.split(",").map(Number); if (by > 0) { if (q[ix] >= at) { q[ix] += by; } } else if (q[ix] === at) { return; } else if (q[ix] > at) { q[ix] -= 1; } nf[q[0] + "," + q[1]] = t[key][k]; });
        t[key] = Object.keys(nf).length ? nf : undefined;
      });
      if (axis === "r" && t.rh) { if (by > 0) { var avg = t.rh.reduce(function (a, b) { return a + b; }, 0) / t.rh.length; t.rh.splice(at, 0, avg); } else { t.rh.splice(at, 1); } if (t.rh.length !== t.rows.length) { t.rh = undefined; } }
      if (!t.mg) { return; }
      var out = [];
      t.mg.forEach(function (m) {
        var a = axis === "r" ? 0 : 1, sp = axis === "r" ? 2 : 3, g = m.slice();
        if (by > 0) { if (g[a] >= at) { g[a] += by; } else if (at < g[a] + g[sp]) { g[sp] += by; } }
        else if (at < g[a]) { g[a] -= 1; }
        else if (at < g[a] + g[sp]) { if (at === g[a] && g[sp] > 1) { g[sp] -= 1; } else if (g[sp] > 1) { g[sp] -= 1; } else { return; } }
        if (g[2] * g[3] >= 2) { out.push(g); }
      });
      t.mg = out.length ? out : undefined;
    }
    function mergeCell(dr, dc) {
      tableEdit(function (t, c, patch) {
        var mg = t.mg || [], hit = null;
        mg.forEach(function (m) { if (c.r >= m[0] && c.r < m[0] + m[2] && c.c >= m[1] && c.c < m[1] + m[3]) { hit = m; } });
        var m = hit ? hit.slice() : [c.r, c.c, 1, 1];
        if (dr) { m[2] += 1; } if (dc) { m[3] += 1; }
        if (m[0] + m[2] > t.rows.length || m[1] + m[3] > t.rows[0].length) { return; }
        var keep = mg.filter(function (g) { return g !== hit && !(g[0] < m[0] + m[2] && g[0] + g[2] > m[0] && g[1] < m[1] + m[3] && g[1] + g[3] > m[1]); });
        var texts = [];
        for (var rr = m[0]; rr < m[0] + m[2]; rr++) { for (var cc = m[1]; cc < m[1] + m[3]; cc++) { if ((rr !== m[0] || cc !== m[1]) && t.rows[rr][cc]) { texts.push(t.rows[rr][cc]); } t.rows[rr][cc] = (rr === m[0] && cc === m[1]) ? t.rows[rr][cc] : ""; } }
        if (texts.length) { t.rows[m[0]][m[1]] = [t.rows[m[0]][m[1]]].concat(texts).filter(Boolean).join("\n"); }
        keep.push(m); t.mg = keep;
      });
    }
    function unmergeCell() { tableEdit(function (t, c) { if (!t.mg) { return; } t.mg = t.mg.filter(function (m) { return !(c.r >= m[0] && c.r < m[0] + m[2] && c.c >= m[1] && c.c < m[1] + m[3]); }); if (!t.mg.length) { t.mg = undefined; } }); }
    btn(tools2, "Merge right", "Merge the selected cell with the one to its right", function () { mergeCell(0, 1); });
    btn(tools2, "Merge down", "Merge the selected cell with the one below it", function () { mergeCell(1, 0); });
    btn(tools2, "Unmerge", "Split the merged cell the selection is in", function () { unmergeCell(); });
    btn(tools2, "Row above", "Insert a row above the selected cell", function () { tableEdit(function (t, c) { var at = t.head && c.r === 0 ? 1 : c.r; t.rows.splice(at, 0, t.rows[0].map(function () { return ""; })); mgShift(t, "r", at, 1); }); });
    btn(tools2, "Row below", "Insert a row below the selected cell", function () { tableEdit(function (t, c) { if (t.rows.length < 50) { t.rows.splice(c.r + 1, 0, t.rows[0].map(function () { return ""; })); mgShift(t, "r", c.r + 1, 1); } }); });
    btn(tools2, "Column left", "Insert a column left of the selected cell", function () { tableEdit(function (t, c) { if (t.rows[0].length < 20) { t.rows.forEach(function (r) { r.splice(c.c, 0, ""); }); mgShift(t, "c", c.c, 1); if (t.cw) { t.cw.splice(c.c, 0, t.cw[c.c] || 1); } } }); });
    btn(tools2, "Column right", "Insert a column right of the selected cell", function () { tableEdit(function (t, c) { if (t.rows[0].length < 20) { t.rows.forEach(function (r) { r.splice(c.c + 1, 0, ""); }); mgShift(t, "c", c.c + 1, 1); if (t.cw) { t.cw.splice(c.c + 1, 0, t.cw[c.c] || 1); } } }); });
    btn(tools2, "Delete row", "Delete the selected cell's row", function () { tableEdit(function (t, c) { if (t.rows.length > 1) { t.rows.splice(c.r, 1); mgShift(t, "r", c.r, -1); } }); });
    btn(tools2, "Delete column", "Delete the selected cell's column", function () { tableEdit(function (t, c) { if (t.rows[0].length > 1) { t.rows.forEach(function (r) { r.splice(c.c, 1); }); mgShift(t, "c", c.c, -1); if (t.cw) { t.cw.splice(c.c, 1); } } }); });
    color("Cell fill ", function (v) { tableEdit(function (t, cell) { t.fl = t.fl || {}; t.fl[cell.r + "," + cell.c] = v; }); }, "#ffe066");
    color("Border color ", function (v) { tableEdit(function (t) { t.bc = v; }); }, "#868e96");
    pick(tools2, "Border weight", [["0", "No borders"], ["0.5", "0.5 px"], ["1", "1 px"], ["2", "2 px"], ["3", "3 px"], ["4", "4 px"], ["6", "6 px"]], function (v) { tableEdit(function (t) { t.bw = +v; }); });
    pick(tools2, "Border dash", [["solid", "Solid"], ["dash", "Dashed"], ["dot", "Dotted"]], function (v) { tableEdit(function (t) { t.bd = v === "solid" ? undefined : v; }); });
    btn(tools2, "Distribute rows", "Make every row the same height", function () { tableEdit(function (t) { t.rh = undefined; }); });
    btn(tools2, "Distribute columns", "Make every column the same width", function () { tableEdit(function (t) { t.cw = undefined; }); });
    btn(tools2, "Header row", "Style the first row as a header, or not", function () { tableEdit(function (t) { t.head = !t.head; }); });
    tools2 = grp(bar2, "Picture");
    pick(tools2, "Image mask", [["none", "None"], ["ellipse", "Ellipse"], ["round", "Rounded"], ["tri", "Triangle"], ["diamond", "Diamond"], ["star", "Star"]], function (v) { putSel({ mask: v === "none" ? "" : v }); });
    pick(tools2, "Crop", [["reset", "Reset"], ["0.1,0.1,0.1,0.1", "10% each side"], ["0.2,0,0.2,0", "Narrow"], ["0,0.2,0,0.2", "Wide"], ["0.25,0.25,0.25,0.25", "Center square"]], function (v) { putSel({ cr: v === "reset" ? "" : v }); });
    pick(tools2, "Brightness", [["-0.3", "Darker"], ["0", "Normal"], ["0.3", "Brighter"]], function (v) { putSel({ br: +v }); });
    pick(tools2, "Contrast", [["-0.3", "Softer"], ["0", "Normal"], ["0.4", "Sharper"]], function (v) { putSel({ ct: +v }); });
    btn(tools2, "Gray", "Show a picture in gray", tog("gs"));
    // ---- group 2: paragraph spacing, indents, superscript, backgrounds, recolor, connectors, Hearth files ----
    function textEls() { return selEls().filter(function (e) { return typeof e.text === "string" && e.t !== "eq" && e.t !== "table"; }); }
    pick(tools2, "Space before", [["0", "None"], ["6", "6 px"], ["12", "12 px"], ["24", "24 px"], ["36", "36 px"]], function (v) { run(textEls().map(function (e) { return put(e.id, { pb: +v }); })); });
    pick(tools2, "Space after", [["0", "None"], ["6", "6 px"], ["12", "12 px"], ["24", "24 px"], ["36", "36 px"]], function (v) { run(textEls().map(function (e) { return put(e.id, { pa: +v }); })); });
    btn(tools2, "Increase indent", "Indent the paragraphs of the selected text more", function () { run(textEls().map(function (e) { return put(e.id, { li: Math.min(400, (e.li || 0) + 30) }); })); });
    btn(tools2, "Decrease indent", "Indent the paragraphs of the selected text less", function () { run(textEls().map(function (e) { return put(e.id, { li: Math.max(0, (e.li || 0) - 30) }); })); });
    pick(tools2, "First line indent", [["0", "None"], ["30", "Indent first line"], ["-30", "Hanging indent"]], function (v) {
      run(textEls().map(function (e) { var f = +v; return put(e.id, f < 0 ? { fi: f, li: Math.max(e.li || 0, -f) } : { fi: f }); }));
    });
    // superscript and subscript: the selected words while typing, else all the text of the selected boxes
    function setBaseline(v) {
      if (st.edit && st.edit.node.isConnected) { st.edit.node.focus(); var sel = window.getSelection(); if (st.edit.range) { sel.removeAllRanges(); sel.addRange(st.edit.range); } document.execCommand(v === "sup" ? "superscript" : "subscript"); var s2 = window.getSelection(); if (s2.rangeCount) { st.edit.range = s2.getRangeAt(0).cloneRange(); } return; }
      run(textEls().map(function (e) {
        var n = utf16Len(e.text); if (!n) { return put(e.id, {}); }
        var all = (e.runs || []).filter(function (r) { return r.bl === v && r.s <= 0 && r.e >= n; }).length > 0, runs = [];
        // every stretch of the text takes the new baseline (or loses it when it already had it); stretches the runs did not cover are added
        var cuts = [0, n]; (e.runs || []).forEach(function (r) { cuts.push(Math.max(0, r.s), Math.min(n, r.e)); });
        cuts = cuts.filter(function (x, i, a) { return a.indexOf(x) === i; }).sort(function (a, b) { return a - b; });
        for (var i = 0; i + 1 < cuts.length; i++) {
          var a = cuts[i], b = cuts[i + 1], q = { s: a, e: b };
          (e.runs || []).forEach(function (r) { if (r.s <= a && r.e >= b) { for (var k in r) { if (k !== "s" && k !== "e") { q[k] = r[k]; } } } });
          if (all) { delete q.bl; } else { q.bl = v; }
          if (Object.keys(q).length > 2) { runs.push(q); }
        }
        return put(e.id, { runs: runs.length ? runs.slice(0, 400) : null });
      }));
    }
    function utf16Len(t) { return String(t || "").length; }
    btn(tools2, "Superscript", "Raise the selected text above the line (Ctrl+.)", function () { setBaseline("sup"); });
    btn(tools2, "Subscript", "Lower the selected text below the line (Ctrl+,)", function () { setBaseline("sub"); });
    // backgrounds: a gradient between two colors, a picture
    function bgPut(patch) { var o = { t: "s~", id: slide().id }; for (var k in patch) { o[k] = patch[k]; } run([o]); }
    pick(tools2, "Background gradient", [["none", "No gradient"], ["linear:0", "Left to right"], ["linear:90", "Top to bottom"], ["linear:45", "Diagonal"], ["radial:0", "Radial"]], function (v) {
      var s0 = slide(), p = v.split(":");
      if (p[0] === "none") { bgPut({ bgk: "", bg2: "", bga: 0 }); return; }
      bgPut({ bg: s0.bg || "#ffffff", bg2: s0.bg2 || "#1c7ed6", bgk: p[0], bga: +p[1] });
    });
    color("Background end ", function (v) { var s0 = slide(); bgPut({ bg: s0.bg || "#ffffff", bg2: v, bgk: s0.bgk || "linear", bga: s0.bga || 0 }); }, "#1c7ed6");
    function imageData(f, cb) {
      var rd = new FileReader();
      rd.onload = function () {
        var img = new Image();
        img.onload = function () {
          var k = Math.min(1, 1600 / img.width, 1200 / img.height), c = document.createElement("canvas"); c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
          c.getContext("2d").drawImage(img, 0, 0, c.width, c.height);
          var src = "", q = 0.9; for (; q > 0.2; q -= 0.15) { src = c.toDataURL("image/jpeg", q); if (src.length < 800 * 1024) { break; } }
          if (src.length >= 880 * 1024) { st.status = "That picture is too large to keep in a deck."; draw(); return; }
          cb(src);
        };
        img.src = rd.result;
      };
      rd.readAsDataURL(f);
    }
    var bgFile = el("input"); bgFile.type = "file"; bgFile.accept = "image/png,image/jpeg,image/gif"; bgFile.hidden = true;
    bgFile.addEventListener("change", function () { if (bgFile.files[0]) { imageData(bgFile.files[0], function (src) { bgPut({ bgimg: src }); }); bgFile.value = ""; } });
    root.appendChild(bgFile);
    btn(tools2, "Background image", "Use a picture from your computer as this slide's background", function () { bgFile.click(); });
    btn(tools2, "Background from files", "Use a picture from Hearth files as this slide's background", function () { filesDialog(function (blob) { imageData(blob, function (src) { bgPut({ bgimg: src }); }); }); });
    btn(tools2, "Remove background image", "Take the picture off this slide's background", function () { bgPut({ bgimg: "" }); });
    // the Hearth files picker
    function filesDialog(onPick) {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-filesdlg"), body = el("div", "dk-filegrid");
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Pictures in Hearth files");
      box.appendChild(el("h3", "", "Pictures in Hearth files")); box.appendChild(body);
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o);
      body.textContent = "Loading...";
      fetch("/slides/" + docId + "/image-files", { credentials: "same-origin", headers: { Accept: "application/json" } }).then(function (r) { if (!r.ok) { throw new Error("could not list your files"); } return r.json(); }).then(function (j) {
        body.textContent = "";
        if (!j.files.length) { body.appendChild(el("p", "small", "No pictures are attached to any document you can open yet. Attach a picture to a document in Hearth files and it appears here.")); return; }
        j.files.forEach(function (f) {
          var b = el("button", "dk-file"); b.type = "button"; b.title = f.name + " in " + (f.title || "a document"); b.setAttribute("aria-label", "Insert " + f.name);
          var im = el("img"); im.loading = "lazy"; im.alt = ""; im.src = "/documents/" + f.doc + "/files/" + f.file + "?inline=1"; b.appendChild(im); b.appendChild(el("span", "small", f.name));
          b.addEventListener("click", function () {
            b.disabled = true;
            fetch(im.src, { credentials: "same-origin" }).then(function (r) { if (!r.ok) { throw new Error("gone"); } return r.blob(); }).then(function (blob) { blob.name = f.name; o.remove(); onPick(blob); }).catch(function () { b.disabled = false; st.status = "That picture could not be opened."; draw(); });
          });
          body.appendChild(b);
        });
      }).catch(function (x) { body.textContent = x.message; });
    }
    btn(tools, "From Hearth files", "Add a picture from the pictures attached to your Hearth documents", function () { filesDialog(function (blob) { pictureFrom(blob); }); });
    // recolor a picture
    pick(tools2, "Recolor", [["none", "No recolor"]].concat(RECOLORS.map(function (r) { return [r[0], r[1]]; })), function (v) { putSel({ rc: v === "none" ? "" : v }); });
    // connectors
    pick(tools2, "Connector start side", [["t", "Top"], ["r", "Right"], ["b", "Bottom"], ["l", "Left"]], function (v) { run(selEls().filter(isConn).map(function (c) { return put(c.id, { cas: v }); })); });
    pick(tools2, "Connector end side", [["t", "Top"], ["r", "Right"], ["b", "Bottom"], ["l", "Left"]], function (v) { run(selEls().filter(isConn).map(function (c) { return put(c.id, { cbs: v }); })); });
    btn(tools2, "Attach connector", "Attach the ends of the selected connector to the shapes next to them", function () { attachConnector(); });
    btn(tools2, "Detach connector", "Let the selected connector go of its shapes", function () { run(selEls().filter(isConn).map(function (c) { return put(c.id, { ca: "", cas: "", cb: "", cbs: "" }); })); });
    tools2 = grp(bar2, "More");
    pick(tools2, "Text fit", [["", "Do not autofit"], ["shrink", "Shrink text on overflow"]], function (v) { putSel({ fit: v }); });
    btn(tools2, "Crop handles", "Drag the edges of the selected picture to crop it", function () { st.crop = !st.crop; draw(); });
    btn(tools2, "Alt text", "Describe the selected item for a screen reader", function () { var e = selEls()[0]; if (!e) { return; } var v = window.prompt("Alt text for a screen reader", e.alt || ""); if (v !== null) { putSel({ alt: v.slice(0, 500) }); } });
    btn(tools2, "Shortcuts", "Keyboard shortcuts", function () { shortcuts(); }, "", true);
    // the spelling dialog: every misspelled word of the deck in turn, with the dictionary's suggestions
    function spellDialog() {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox dk-spelldlg"), body = el("div");
      box.setAttribute("role", "dialog"); box.setAttribute("aria-label", "Spelling");
      box.appendChild(el("h3", "", "Spelling")); box.appendChild(body);
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c);
      o.appendChild(box); o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o);
      body.textContent = "Loading the dictionary...";
      needSpell(function (api) {
        function find() {
          for (var si = 0; si < deck.slides.length; si++) {
            var els = deck.slides[si].els || [];
            for (var k = 0; k < els.length; k++) { var e = els[k]; if (typeof e.text === "string" && e.t !== "eq" && e.t !== "table") { var m = misspelled(api, e.text)[0]; if (m) { return { si: si, e: e, m: m }; } } }
          }
          return null;
        }
        function replace(hit, word) {
          var e = hit.e, d = word.length - hit.m.word.length, end = hit.m.at + hit.m.word.length;
          var patch = { text: e.text.slice(0, hit.m.at) + word + e.text.slice(end) };
          if (e.runs && e.runs.length) { patch.runs = e.runs.map(function (r) { var q = clone(r); if (q.s >= end) { q.s += d; } else if (q.s > hit.m.at) { q.s = hit.m.at; } if (q.e >= end) { q.e += d; } else if (q.e > hit.m.at) { q.e = hit.m.at + word.length; } return q; }).filter(function (r) { return r.e > r.s; }); }
          st.cur = hit.si; st.master = false; st.layout = null; run([put(hit.e.id, patch)]);
        }
        function step() {
          var hit = find(); body.textContent = "";
          if (!hit) { body.appendChild(el("p", "", "No misspelled words. Spelling is checked against US English.")); return; }
          st.cur = hit.si; st.ids = [hit.e.id]; draw();
          var ctx = hit.e.text.slice(Math.max(0, hit.m.at - 25), hit.m.at + hit.m.word.length + 25);
          body.appendChild(el("p", "small", "Slide " + (hit.si + 1) + ": \u2026" + ctx.replace(/\n/g, " ") + "\u2026"));
          var w = el("p"); w.appendChild(el("b", "", hit.m.word)); body.appendChild(w);
          var sug = api.suggest(hit.m.word), row = el("div", "dk-symrow");
          if (!sug.length) { row.appendChild(el("span", "small", "No suggestions.")); }
          sug.forEach(function (x) { var b = el("button", "ghost small", x); b.type = "button"; b.addEventListener("click", function () { replace(hit, x); step(); }); row.appendChild(b); });
          body.appendChild(row);
          var acts = el("div", "dk-eqrow");
          [["Ignore all", function () { spell.ignore[hit.m.word.toLowerCase()] = 1; draw(); step(); }], ["Add to dictionary", function () { var lw = hit.m.word.toLowerCase(); spell.mine[lw] = 1; try { window.localStorage.setItem("hearth.spell.words", JSON.stringify(Object.keys(spell.mine))); } catch (x) { /* storage off */ } draw(); step(); }]].forEach(function (a) {
            var b = el("button", "ghost small", a[0]); b.type = "button"; b.addEventListener("click", a[1]); acts.appendChild(b);
          });
          body.appendChild(acts);
        }
        step();
      });
    }
    btn(tools2, "Spelling", "Go through the misspelled words of this presentation", function () { spellDialog(); }, "", true);
    btn(tools2, "Underline misspellings", "Show or hide the red marks under misspelled words", function () { spell.on = !spell.on; try { window.localStorage.setItem("hearth.spell", spell.on ? "1" : "0"); } catch (x) { /* storage off */ } st.status = spell.on ? "Misspelled words are underlined." : "Spelling marks are off."; draw(); }, "", true);
    pick(tools2, "Download", [["pptx", "PowerPoint (.pptx)"], ["odp", "OpenDocument (.odp)"], ["png", "This slide as PNG"], ["jpg", "This slide as JPEG"], ["allpng", "Every slide as PNG (zip)"], ["svg", "This slide as SVG"], ["txt", "Plain text (.txt)"], ["pdffile", "PDF file (.pdf)"], ["pdf", "PDF (print every slide)"], ["notes", "Slides with notes"], ["h2", "Handout, 2 per page"], ["h4", "Handout, 4 per page"], ["h6", "Handout, 6 per page"]], function (v) { exportAs(v); }, true);
    // ---- the menu bar and the one context toolbar: every control above is moved into one of them, so every action stays reachable ----
    // Items: a control's name, "|" for a divider, "@Name" for a second way to the toolbar control Name, "!Name" for an action listed in ACTS.
    var MENUS = [
      ["File", ["!Rename", "!All presentations", "|", "Templates", "|", "Download", "Publish to the web", "|", "!Version history", "!Move to trash", "|", "!Print"]],
      ["Edit", ["@Undo", "@Redo", "|", "Cut", "Copy", "Paste", "!Select all", "Remove", "|", "Find"]],
      ["View", ["@Present", "From start", "Presenter view", "|", "Sorter", "Master", "Edit layouts", "Comments", "Questions", "|", "Suggesting", "Review suggestions", "|", "Zoom in", "Zoom out", "Fit slide", "|", "High contrast"]],
      ["Insert", ["+ Slide", "New slide with layout", "Slide number", "|", "Text", "Shape", "Line", "Arrow", "Elbow connector", "Curved connector", "Insert table", "Diagram", "Word art", "|", "Picture", "From Hearth files", "By link", "Video", "Audio", "From Sheets", "|", "@Link", "Comment", "|", "Equation", "Special characters"]],
      ["Format", ["@Bold", "@Italic", "@Underline", "@Strikethrough", "|", "@Bullets", "@Numbers", "@Align left", "@Align center", "@Align right", "Top", "Middle", "Bottom", "|", "Text fit", "Spacing", "Space before", "Space after", "Increase indent", "Decrease indent", "First line indent", "Superscript", "Subscript", "|", "Weight", "Dash", "Arrowhead", "Transparency", "Shadow", "Gradient", "L:Gradient end", "|", "L:Background", "Background gradient", "L:Background end", "Background image", "Background from files", "Remove background image", "All slides", "|", "Image mask", "Crop", "Crop handles", "Brightness", "Contrast", "Gray", "Recolor", "|", "Connector start side", "Connector end side", "Attach connector", "Detach connector", "|", "|", "Alt text", "Edit equation", "Autoplay", "Loop", "Start/stop", "|", "Merge right", "Merge down", "Unmerge", "Row above", "Row below", "Column left", "Column right", "Delete row", "Delete column", "Header row", "L:Cell fill", "L:Border color", "Border weight", "Border dash", "Distribute rows", "Distribute columns"]],
      ["Slide", ["Duplicate", "Delete slide", "Skip", "|", "Move up", "Move down", "|", "Theme", "Slide size", "|", "Transition", "Animation", "Start", "By paragraph"]],
      ["Arrange", ["Front", "Forward", "Backward", "Back", "|", "Align", "Rotate", "Flip", "Flip down", "|", "Group", "Ungroup"]],
      ["Tools", ["Spelling", "Underline misspellings", "Accessibility check", "|", "Update charts", "|", "Shortcuts"]]
    ];
    // Google Slides' keys where they exist, and Hearth's own where the key was already taken
    var KEYS = { "Superscript": "Ctrl+.", "Subscript": "Ctrl+,", "+ Slide": "Ctrl+M", "Duplicate": "Ctrl+D", "Cut": "Ctrl+X", "Copy": "Ctrl+C", "Paste": "Ctrl+V", "!Select all": "Ctrl+A", "Remove": "Delete", "Find": "Ctrl+H", "@Undo": "Ctrl+Z", "@Redo": "Ctrl+Y", "@Link": "Ctrl+K", "@Bold": "Ctrl+B", "@Italic": "Ctrl+I", "@Underline": "Ctrl+U", "@Strikethrough": "Alt+Shift+5", "@Bullets": "Ctrl+Shift+8", "@Numbers": "Ctrl+Shift+7", "@Align left": "Ctrl+Shift+L", "@Align center": "Ctrl+Shift+E", "@Align right": "Ctrl+Shift+R", "@Present": "Ctrl+F5", "From start": "Ctrl+Shift+F5", "Group": "Ctrl+Alt+G", "Ungroup": "Ctrl+Alt+Shift+G", "Front": "Ctrl+Shift+Up", "Forward": "Ctrl+Up", "Backward": "Ctrl+Down", "Back": "Ctrl+Shift+Down", "Comment": "Ctrl+Alt+M", "Shortcuts": "Ctrl+/", "!Print": "Ctrl+P" };
    var CTX = ["Undo", "Redo", "|", "Font", "Text size", "B", "I", "U", "S", "L:Text", "L:Fill", "L:Line", "|", "Left", "Center", "Right", "Bullets", "Numbers", "Link"];
    var CTXSLIDE = ["L:Background"], CTXIMAGE = ["Image mask", "Crop", "Crop handles"];
    var pool = {};
    function keyOf(n) {
      if (n._hcKey) { return n._hcKey; }
      if (n.tagName === "BUTTON") { return n.textContent; }
      if (n.tagName === "SELECT") { return n.title || (n.options[0] && n.options[0].textContent) || ""; }
      if (n.tagName === "INPUT") { return n.title; }
      if (n.tagName === "LABEL") { return "L:" + n.textContent.trim(); }
      return "";
    }
    [bar1, bar2].forEach(function (bar) {
      Array.prototype.forEach.call(bar.querySelectorAll(".sheet-group-row"), function (row) {
        Array.prototype.slice.call(row.children).forEach(function (n) { var k = keyOf(n); if (k && !pool[k]) { pool[k] = n; } });
      });
    });
    var ctl = {}; Object.keys(pool).forEach(function (k) { ctl[k] = pool[k]; });
    var PROXY = { "Undo": "Undo", "Redo": "Redo", "Link": "Link", "Bold": "B", "Italic": "I", "Underline": "U", "Strikethrough": "S", "Bullets": "Bullets", "Numbers": "Numbers", "Align left": "Left", "Align center": "Center", "Align right": "Right", "Present": "Present" };
    var ACTS = { "Select all": function () { var sl = slide(); if (sl) { select(sl.els.map(function (x) { return x.id; })); draw(); } }, "Print": function () { exportAs("pdf"); },
      "Rename": function () { var t = document.querySelector(".hc-title"); if (t) { t.focus(); t.select(); } },
      "All presentations": function () { window.location.href = "/files?kind=deck"; },
      "Version history": function () { window.location.href = "/documents/" + root.dataset.deck + "/history"; },
      "Move to trash": function () { var f = document.createElement("form"); f.method = "post"; f.action = "/documents/" + root.dataset.deck + "/delete"; document.body.appendChild(f); f.submit(); } };
    var VIEWONLY = { "Print": 1, "Select all": 1, "All presentations": 1, "Version history": 1 };
    // a menu row that is not the control itself: it presses the toolbar control, or runs an action
    function proxyRow(k) {
      var name = k.slice(1), b = el("button", "ghost small", name === "Present" ? "Present" : name); b.type = "button"; b.setAttribute("data-menu-ref", k);
      b.addEventListener("mousedown", function (e) { e.preventDefault(); });
      b.addEventListener("click", function () {
        closeMenus();
        if (k.charAt(0) === "!") { if (VIEWONLY[name] || canEdit) { ACTS[name](); } return; }
        var t = ctl[PROXY[name]]; if (t && !t.disabled) { t.click(); }
      });
      return b;
    }
    var HC = window.HearthChrome, menubar = el("div", "hc-menubar"), ctxbar = HC.toolbar("Formatting");
    var kit = HC.menus({ canEdit: function () { return canEdit; } }), closeMenus = kit.close, holder = el("div", "hc-holder");
    var NICE = { "+ Slide": "New slide" };
    function nice(k) { return NICE[k] || k.replace(/^L:/, "").replace(/^[@!]/, ""); }
    // a menu row that is not the control itself: it presses the toolbar control, or runs an action
    function proxyRun(k) {
      var name = k.slice(1);
      return function () {
        if (k.charAt(0) === "!") { if (VIEWONLY[name] || canEdit) { ACTS[name](); } return; }
        var t = ctl[PROXY[name]]; if (t && !t.disabled) { t.click(); }
      };
    }
    kit.mount(menubar, MENUS.map(function (m) {
      return [m[0], function (panel, path) {
        m[1].forEach(function (k) {
          if (k === "|") { kit.sep(panel); return; }
          if (k.charAt(0) === "@" || k.charAt(0) === "!") { kit.row(panel, nice(k), KEYS[k] || "", proxyRun(k), true, path); return; }
          var n = pool[k]; if (!n) { return; }
          holder.appendChild(n); kit.node(panel, n, nice(k), KEYS[k], path); delete pool[k];
        });
      }];
    }), { f: 0, e: 1, v: 2, i: 3, o: 4, d: 5, a: 6, t: 7 });
    // right-click menus, as Slides has them: the commands that apply to what was clicked
    var NOEDIT = ["Cut", "Paste", "Remove", "Duplicate", "Delete slide", "Move up", "Move down", "Skip", "+ Slide", "Group", "Ungroup", "Front", "Forward", "Backward", "Back", "Alt text", "Merge right", "Merge down", "Unmerge"];
    function showCtx(e, rows) {
      kit.context(e, function (m) {
        rows.forEach(function (r) {
          if (r === "|") { kit.sep(m); return; }
          var name = r[0], t = (name.charAt(0) === "@" || name.charAt(0) === "!") ? null : ctl[name], label = r[1] || nice(name);
          if (!r[2] && t && t.tagName === "SELECT") { kit.selSub(m, label, t, "Context"); return; }
          var b = kit.row(m, label, KEYS[name] || "", function () {
            if (r[2]) { r[2](); }
            else if (t) { if (t.tagName === "LABEL") { var i = t._hcInput || t.querySelector("input"); if (i) { i.click(); } } else if (!t.disabled) { t.click(); } }
            else if (name.charAt(0) === "@") { var c = ctl[PROXY[name.slice(1)]]; if (c) { c.click(); } }
            else if (name.charAt(0) === "!") { ACTS[name.slice(1)](); }
          }, true, "");
          if (!canEdit && NOEDIT.indexOf(name) >= 0) { b.disabled = true; }
        });
      });
    }
    strip.addEventListener("contextmenu", function (e) {
      var t = e.target.closest ? e.target.closest(".dk-tile") : null; if (!t) { return; }
      var i = Array.prototype.indexOf.call(strip.children, t); if (i < 0) { return; }
      st.cur = i; st.master = false; st.layout = null; st.ids = []; draw();
      showCtx(e, [["+ Slide", "New slide"], ["Duplicate", "Duplicate slide"], ["Delete slide", "Delete slide"], "|", ["Move up", "Move slide up"], ["Move down", "Move slide down"], "|", ["Skip", "Skip slide"], ["Transition", "Transition"], ["Theme", "Change theme"], ["L:Background", "Change background"], "|", ["Comment", "Comment"]]);
    });
    stageBox.addEventListener("contextmenu", function (e) {
      if (e.target.closest && e.target.closest("input, textarea, [contenteditable=true]")) { return; }
      var n = e.target.closest ? e.target.closest(".dk-el:not(.dk-m)") : null;
      if (n && n.dataset.id) {
        if (st.ids.indexOf(n.dataset.id) < 0) { st.ids = [n.dataset.id]; draw(); }
        var it = find(n.dataset.id), rows = [["Cut"], ["Copy"], ["Paste"], ["Duplicate", "Duplicate", function () { copySel(); pasteClip(); }], ["Remove", "Delete"], "|", ["Front", "Bring to front"], ["Forward", "Bring forward"], ["Backward", "Send backward"], ["Back", "Send to back"], "|", ["Group"], ["Ungroup"], "|", ["@Link", "Link"], ["Alt text"], ["Comment"]];
        if (it && it.t === "img") { rows.splice(rows.length - 3, 0, ["Crop"], ["Image mask", "Mask image"], "|"); }
        if (it && it.t === "table") { rows.splice(rows.length - 3, 0, ["Row above", "Insert row above"], ["Row below", "Insert row below"], ["Column left", "Insert column left"], ["Column right", "Insert column right"], ["Delete row"], ["Delete column"], ["Merge right"], ["Merge down"], ["Unmerge"], "|"); }
        showCtx(e, rows); return;
      }
      st.ids = []; draw();
      showCtx(e, [["Paste"], ["!Select all", "Select all"], "|", ["+ Slide", "New slide"], ["L:Background", "Change background"], ["Theme", "Change theme"], ["Slide size", "Slide size"], "|", ["Comment"]]);
    });
    document.addEventListener("keydown", function (e) {
      if (!root.isConnected) { return; }
      if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key === "/") { var tg = (e.target.tagName || "").toLowerCase(); if (tg !== "input" && tg !== "textarea" && !e.target.isContentEditable) { e.preventDefault(); shortcuts(); } }
      else if ((e.ctrlKey || e.metaKey) && e.key === "F5") { e.preventDefault(); present(e.shiftKey ? 0 : st.cur, {}); }
    });
    // ---- the one icon toolbar: flat icons, styled dropdowns, a tooltip with the key (chrome.js) ----
    var ctxNodes = [], ICONS = { "Undo": "undo", "Redo": "redo", "B": "bold", "I": "italic", "U": "underline", "S": "strike", "Left": "alignl", "Center": "alignc", "Right": "alignr", "Bullets": "ul", "Numbers": "ol", "Link": "link", "Crop": "crop", "Crop handles": "arrange" };
    var COLORICON = { "L:Text": ["textcolor", "Text color"], "L:Fill": ["fill", "Fill color"], "L:Line": ["stroke", "Line color"], "L:Background": ["image", "Slide background"] };
    function ctxAdd(keys, cls) {
      keys.forEach(function (k) {
        if (k === "|") { ctxbar.appendChild(HC.sep()); return; }
        var n = pool[k]; if (!n) { return; } delete pool[k];
        n._hcKey = k; var vis = n;
        if (n.tagName === "BUTTON") { HC.flat(n, { icon: ICONS[k] }); ctxbar.appendChild(n); }
        else if (n.tagName === "SELECT") { ctxbar.appendChild(n); var dd = n.classList.contains("dk-font") ? HC.adopt(n, { tip: "Font", width: "8rem", fontFace: true }) : HC.adopt(n, { icon: "shape", tip: n.title || "Choice", skipFirst: true }); vis = dd.el; }
        else if (n.tagName === "INPUT") { var sp = HC.stepInput(n, { min: 6, max: 400, start: 24, tip: "Font size" }); ctxbar.appendChild(sp.el); vis = sp.el; }
        else if (n.tagName === "LABEL") { var ci = n.querySelector("input"), cm = COLORICON[k] || ["fill", n.textContent.trim()], cw = HC.color(ci, { icon: cm[0], tip: cm[1] }); n._hcInput = ci; ctxbar.appendChild(cw); vis = cw; }
        n._hcEl = vis; if (cls) { n.classList.add(cls); vis.classList.add(cls); } ctxNodes.push(n);
      });
    }
    ctxAdd(CTX); ctxAdd(CTXSLIDE, "ctx-slide"); ctxAdd(CTXIMAGE, "ctx-image");
    // controls the menus did not name stay reachable under Tools
    var toolsPanel = kit.panels[kit.panels.length - 1].panel;
    Object.keys(pool).forEach(function (k) { if (k === "Present" || k === "Questions") { return; } holder.appendChild(pool[k]); kit.node(toolsPanel, pool[k], nice(k), KEYS[k], "Tools"); });
    var presentBtn = pool["Present"]; if (presentBtn) { presentBtn._hcKey = "Present"; HC.flat(presentBtn, { icon: "present", tip: "Present full screen", key: "Ctrl+Enter" }); }
    menubar.appendChild(holder);
    ctxbar.setAttribute("data-hc-slides", "1");
    root.removeChild(bar1); root.removeChild(bar2); root.insertBefore(menubar, body); root.insertBefore(ctxbar, body);
    HC.fit(ctxbar);
    var headEl = root.parentNode && root.parentNode.querySelector(".deck-head");
    if (headEl) {
      var hform = headEl.querySelector("form"), hin = hform && hform.querySelector("input[name=title]");
      HC.header(headEl, { home: { href: "/files?kind=deck", tip: "All presentations" }, form: hform, input: hin, title: (headEl.querySelector("h1") || {}).textContent, right: [peersEl, presentBtn, HC.iconLink("history", "Version history", "/documents/" + root.dataset.deck + "/history")].filter(Boolean), share: { href: "/documents/" + root.dataset.deck, tip: "Share, comments and people" } });
    }
    bar1 = menubar; bar2 = ctxbar;
    // what the row shows follows what is selected
    function updateCtx() {
      var es = selEls(), kinds = {};
      es.forEach(function (e) { kinds[e.t] = 1; });
      var none = !es.length, textual = es.some(function (e) { return e.t === "text" || e.t === "table" || e.text !== undefined && e.t !== "img"; }) || es.some(function (e) { return e.t === "rect" || e.t === "ellipse" || e.t === "round" || !!POLY[e.t]; });
      var shapeish = es.some(function (e) { return e.t !== "img" && e.t !== "video" && e.t !== "audio" && e.t !== "chart" && e.t !== "table"; });
      ctxNodes.forEach(function (n) {
        var show = true;
        if (n.classList.contains("ctx-slide")) { show = none; }
        else if (n.classList.contains("ctx-image")) { show = !!kinds.img; }
        else { var k = keyOf(n); if (["Font", "Text size", "B", "I", "U", "S", "L:Text", "Left", "Center", "Right", "Bullets", "Numbers", "Link"].indexOf(k) >= 0 || n.title === "Text size" || n.title === "Font") { show = none || textual; } else if (k === "L:Fill" || k === "L:Line") { show = shapeish || !!kinds.table; } }
        (n._hcEl || n).hidden = !show;
      });
    }
    if (!canEdit) { Object.keys(ctl).forEach(function (k) { var n = ctl[k], i = n._hcInput || (n.tagName === "LABEL" ? n.querySelector("input") : n); if (i && (i.tagName === "SELECT" || i.tagName === "INPUT") && !i.getAttribute("data-always")) { i.disabled = true; } }); }

    function linkDialog() {
      var es = selEls(); if (!es.length) { return; }
      var cur = es[0].link || "";
      var v = window.prompt("Link: a web address, an email as mailto:name@example.com, or #slide:<number>. Leave empty to remove.", cur.indexOf("#slide:") === 0 ? "#slide:" + (slideIdx(deck, cur.slice(7)) + 1) : cur);
      if (v === null) { return; }
      v = v.trim();
      if (/^#slide:\d+$/.test(v)) { var t = deck.slides[+v.slice(7) - 1]; v = t ? "#slide:" + t.id : ""; }
      if (v && !/^(https?:\/\/|mailto:|#slide:)/.test(v)) { v = "https://" + v; }
      putSel({ link: v });
    }
    function applyTheme(k) {
      var th = THEMES[k]; if (!th) { return; }
      st.theme = k; var ops = [];
      deck.slides.forEach(function (s) {
        ops.push({ t: "s~", id: s.id, bg: th.bg });
        s.els.forEach(function (e) { if (e.t === "text" || e.text) { ops.push({ t: "e", sid: s.id, el: { id: e.id, c: th.c, font: th.font } }); } });
      });
      run(ops);
    }
    function removeSel() { var ids = st.ids.slice(); if (ids.length) { st.ids = []; run(ids.map(function (id) { return { t: "e-", sid: slide().id, id: id }; })); } }
    function group(on) {
      var es = selEls(); if (!es.length) { return; }
      if (on && es.length < 2) { return; }
      var g = on ? uid("g") : "", ids = st.ids.slice();
      if (!on) { var gs = {}; es.forEach(function (e) { if (e.g) { gs[e.g] = 1; } }); ids = slide().els.filter(function (e) { return gs[e.g]; }).map(function (e) { return e.id; }); }
      run(ids.map(function (id) { return put(id, { g: g }); }));
    }
    function bounds(es) {
      var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
      es.forEach(function (e) { x0 = Math.min(x0, e.x); y0 = Math.min(y0, e.y); x1 = Math.max(x1, e.x + e.w); y1 = Math.max(y1, e.y + e.h); });
      return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
    }
    function alignSel(how) {
      var es = selEls(); if (!es.length) { return; }
      var ref = es.length > 1 ? bounds(es) : { x: 0, y: 0, w: deck.w, h: deck.h }, ops = [];
      if (how === "dh" || how === "dv") {
        if (es.length < 3) { st.status = "Choose three or more items to distribute."; draw(); return; }
        var hz = how === "dh", sorted = es.slice().sort(function (a, b) { return hz ? a.x - b.x : a.y - b.y; });
        var total = sorted.reduce(function (n, e) { return n + (hz ? e.w : e.h); }, 0), gap = ((hz ? ref.w : ref.h) - total) / (sorted.length - 1), pos = hz ? ref.x : ref.y;
        sorted.forEach(function (e) { ops.push(put(e.id, hz ? { x: Math.round(pos) } : { y: Math.round(pos) })); pos += (hz ? e.w : e.h) + gap; });
      } else {
        es.forEach(function (e) {
          var p = {};
          if (how === "l") { p.x = Math.round(ref.x); } else if (how === "c") { p.x = Math.round(ref.x + (ref.w - e.w) / 2); } else if (how === "r") { p.x = Math.round(ref.x + ref.w - e.w); }
          else if (how === "t") { p.y = Math.round(ref.y); } else if (how === "m") { p.y = Math.round(ref.y + (ref.h - e.h) / 2); } else if (how === "b") { p.y = Math.round(ref.y + ref.h - e.h); }
          ops.push(put(e.id, p));
        });
      }
      run(ops);
    }
    // the clipboard holds JSON, so it crosses slides and decks
    function copySel() {
      var es = selEls(); if (!es.length) { return; }
      var data = JSON.stringify({ hearthDeckItems: clone(es) });
      st.clip = data; st.pasteN = 0;
      try { window.localStorage.setItem("hearth.deck.clip", data); } catch (x) { /* storage off */ }
      if (navigator.clipboard && navigator.clipboard.writeText) { navigator.clipboard.writeText(data).catch(function () {}); }
      st.status = es.length + (es.length === 1 ? " item copied." : " items copied."); status.textContent = st.status;
    }
    function pasteClip() {
      var raw = st.clip; try { raw = raw || window.localStorage.getItem("hearth.deck.clip"); } catch (x) { /* none */ }
      if (!raw) { return; }
      var items; try { items = JSON.parse(raw).hearthDeckItems; } catch (x) { return; }
      if (!items || !items.length) { return; }
      st.pasteN += 1; var gmap = {}, ids = [], ops = [];
      items.forEach(function (e) {
        var n = clone(e); n.id = uid("e"); n.x = (n.x || 0) + 24 * st.pasteN; n.y = (n.y || 0) + 24 * st.pasteN;
        if (n.g) { gmap[n.g] = gmap[n.g] || uid("g"); n.g = gmap[n.g]; }
        ids.push(n.id); ops.push({ t: "e", sid: slide().id, el: n });
      });
      run(ops); st.ids = ids; draw();
    }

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
          addEl("img", { src: src, w: w, h: h, x: 200, y: 100, alt: (f.name || "").replace(/\.[A-Za-z0-9]+$/, "").slice(0, 200) });
        };
        img.src = rd.result;
      };
      rd.readAsDataURL(f);
    }
    root.addEventListener("dragover", function (e) { if (canEdit && e.dataTransfer && Array.prototype.some.call(e.dataTransfer.types || [], function (t) { return t === "Files"; })) { e.preventDefault(); } });
    root.addEventListener("drop", function (e) {
      var f = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
      if (canEdit && f && /^image\/(png|jpeg|gif)$/.test(f.type)) { e.preventDefault(); pictureFrom(f); }
    });
    document.addEventListener("paste", function (e) {
      if (!root.isConnected || !canEdit) { return; }
      var tag = (e.target.tagName || "").toLowerCase();
      if (tag === "input" || tag === "textarea" || e.target.isContentEditable) { return; }
      var items = e.clipboardData && e.clipboardData.items, f = null;
      Array.prototype.forEach.call(items || [], function (it) { if (!f && /^image\/(png|jpeg|gif)$/.test(it.type)) { f = it.getAsFile(); } });
      if (f) { e.preventDefault(); pictureFrom(f); return; }
      var txt = e.clipboardData && e.clipboardData.getData("text/plain");
      if (txt && txt.indexOf("hearthDeckItems") >= 0) { e.preventDefault(); st.clip = txt; pasteClip(); }
      else { e.preventDefault(); pasteClip(); }
    });

    // audience questions: anyone who can open the deck asks; whoever edits it marks one answered
    var qaPanel = el("div", "dk-qa-panel"); qaPanel.hidden = true; main.insertBefore(qaPanel, stageBox);
    var qaTimer = null;
    function qaCall(path, body) {
      var opt = { credentials: "same-origin", headers: { "Accept": "application/json" } };
      if (body) { opt.method = "POST"; opt.body = new URLSearchParams(body); }
      return fetch("/slides/" + docId + "/qa" + path, opt).then(function (r) { return r.json().then(function (j) { if (!r.ok) { throw new Error(j.error || "failed"); } return j; }); });
    }
    function qaRender(into, data, compact) {
      into.textContent = "";
      var list = data.questions || [];
      if (!list.length) { into.appendChild(el("p", "muted small", "No questions yet.")); return; }
      list.slice(0, compact ? 6 : 200).forEach(function (q) {
        var row = el("div", "dk-q" + (q.answered ? " done" : ""));
        row.appendChild(el("span", "dk-qtext", q.text)); row.appendChild(el("span", "muted small", " " + q.asker));
        var v = el("button", "ghost small", "\u25B2 " + q.votes); v.type = "button"; v.title = "Vote for this question";
        v.addEventListener("click", function (ev) { ev.stopPropagation(); qaCall("/vote", { q: q.id }).then(refreshQA).catch(function () {}); });
        row.appendChild(v);
        if (data.canManage) {
          var a = el("button", "ghost small", q.answered ? "Reopen" : "Answered"); a.type = "button";
          a.addEventListener("click", function (ev) { ev.stopPropagation(); qaCall("/answer", { q: q.id }).then(refreshQA).catch(function () {}); });
          row.appendChild(a);
        }
        into.appendChild(row);
      });
    }
    var qaViews = [];
    function refreshQA() { qaCall("").then(function (d) { qaViews.forEach(function (v) { if (v.isConnected) { qaRender(v, d, v.dataset.compact === "1"); } }); }).catch(function () {}); }
    function toggleQA() {
      qaPanel.hidden = !qaPanel.hidden; clearInterval(qaTimer);
      if (qaPanel.hidden) { return; }
      qaPanel.textContent = "";
      var form = el("div", "sheet-tools"), inp = el("input"); inp.placeholder = "Ask a question"; inp.maxLength = 300; inp.setAttribute("aria-label", "Your question");
      var ask = el("button", "primary small", "Ask"); ask.type = "button";
      function send() { var v = inp.value.trim(); if (v) { qaCall("", { text: v }).then(function () { inp.value = ""; refreshQA(); }).catch(function (x) { st.status = x.message; draw(); }); } }
      ask.addEventListener("click", send); inp.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); send(); } });
      form.appendChild(inp); form.appendChild(ask);
      if (canEdit) { var clr = el("button", "ghost small", "Clear all"); clr.type = "button"; clr.addEventListener("click", function () { qaCall("/clear", { x: "1" }).then(refreshQA).catch(function () {}); }); form.appendChild(clr); }
      var listBox = el("div", "dk-qlist"); qaPanel.appendChild(form); qaPanel.appendChild(listBox); qaViews = [listBox];
      refreshQA(); qaTimer = setInterval(refreshQA, 4000);
    }
    // comments on a slide or an item: the shared document_comments table, anchor {"slide": n, "object": id}
    // suggesting mode: a change to an item that is already on the slide becomes a proposal kept beside it (accept applies it, reject drops it)
    function me() { var p = st.peers.filter(function (x) { return x.id === st.me; })[0]; return { id: st.me || "", name: p ? p.name : "Someone" }; }
    function toSuggestions(ops) {
      var out = [], s = slide(); if (st.master || st.layout || !s) { return ops; }
      ops.forEach(function (op) {
        if ((op.t === "e" || op.t === "e-") && op.sid === s.id) {
          var id = op.t === "e" ? op.el.id : op.id, ex = (s.els || []).filter(function (e) { return e.id === id; })[0];
          if (ex) {
            var who = me();
            if (op.t === "e-") { out.push({ t: "sg+", sid: s.id, sg: { id: uid("g"), el: id, del: true, by: who.id, name: who.name } }); return; }
            var patch = {}; Object.keys(op.el).forEach(function (k) { if (k !== "id" && k !== "t" && JSON.stringify(op.el[k]) !== JSON.stringify(ex[k])) { patch[k] = op.el[k]; } });
            if (Object.keys(patch).length) { out.push({ t: "sg+", sid: s.id, sg: { id: uid("g"), el: id, patch: patch, by: who.id, name: who.name } }); }
            return;
          }
        }
        out.push(op);
      });
      return out;
    }
    var sgPanel = el("div", "dk-qa-panel dk-sg-panel"); sgPanel.hidden = true; sgPanel.setAttribute("aria-label", "Suggestions"); main.insertBefore(sgPanel, stageBox);
    function sgNote(e, g) {
      if (g.del) { return "remove this " + (e && e.t === "text" ? "text box" : "item"); }
      var k = Object.keys(g.patch || {});
      if (k.length === 1 && k[0] === "text") { return "change the text to \u201c" + String(g.patch.text).slice(0, 80) + "\u201d"; }
      return "change " + k.join(", ");
    }
    function sgRender() {
      if (sgPanel.hidden) { return; }
      var s = slide(); sgPanel.textContent = ""; sgPanel.appendChild(el("b", "", "Suggestions on this slide"));
      var list = (s && s.sg) || [];
      if (!list.length) { sgPanel.appendChild(el("p", "small", st.suggest ? "Nothing proposed yet. Your edits to items on a slide are saved here as suggestions." : "No suggestions. Turn on View > Suggesting to propose edits instead of making them.")); return; }
      if (canEdit) {
        var all = el("div", "dk-eqrow");
        [["Accept all", true], ["Reject all", false]].forEach(function (a) { var b = el("button", "ghost small", a[0]); b.type = "button"; b.addEventListener("click", function () { list.slice().forEach(function (g) { sgAct(s, g, a[1]); }); }); all.appendChild(b); });
        sgPanel.appendChild(all);
      }
      list.forEach(function (g) {
        var e = (s.els || []).filter(function (x) { return x.id === g.el; })[0], row = el("div", "dk-sg-row");
        row.appendChild(el("span", "small", (g.name || "Someone") + " suggests to " + sgNote(e, g)));
        if (canEdit) {
          [["Accept", true], ["Reject", false]].forEach(function (a) { var b = el("button", "ghost small", a[0]); b.type = "button"; b.addEventListener("click", function () { sgAct(s, g, a[1]); }); row.appendChild(b); });
        }
        // pointing at a suggestion marks its item on the stage without redrawing, so the buttons stay where they are
        row.addEventListener("mouseenter", function () { var n = st.canvas && st.canvas.querySelector('[data-id="' + g.el + '"]'); if (n) { n.style.boxShadow = "0 0 0 5px #2f9e4466"; } });
        row.addEventListener("mouseleave", function () { var n = st.canvas && st.canvas.querySelector('[data-id="' + g.el + '"]'); if (n) { n.style.boxShadow = ""; } });
        sgPanel.appendChild(row);
      });
    }
    function sgAct(s, g, accept) {
      var ops = [];
      if (accept) { ops.push(g.del ? { t: "e-", sid: s.id, id: g.el } : { t: "e", sid: s.id, el: Object.assign({ id: g.el }, g.patch) }); }
      ops.push({ t: "sg-", sid: s.id, id: g.id });
      var was = st.suggest; st.suggest = false; run(ops); st.suggest = was;
    }
    var cmPanel = el("div", "dk-qa-panel dk-cm-panel"); cmPanel.hidden = true; cmPanel.setAttribute("aria-label", "Comments"); main.insertBefore(cmPanel, stageBox);
    var cm = { threads: [], people: [], me: "", pending: null };
    function cmJSON(url, body) {
      var opt = { credentials: "same-origin", headers: { "Accept": "application/json" } };
      if (body !== undefined) { opt.method = "POST"; opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
      return fetch(url, opt).then(function (r) { return r.json().then(function (j) { return { status: r.status, json: j }; }); });
    }
    function loadComments() {
      return cmJSON("/comments/" + docId).then(function (r) {
        if (r.status !== 200) { return; }
        cm.threads = r.json.comments || []; cm.people = r.json.people || []; cm.me = r.json.me || ""; drawComments(); draw();
      }).catch(function () {});
    }
    function cmRoots() { return cm.threads.filter(function (c) { return !c.parent_id && c.anchor_kind === "slide"; }); }
    // the number of the slide a comment sits on is its slide's place in the deck now, found through the slide id kept in the anchor
    function cmSlideIndex(a) {
      if (a && a.sid) { for (var k = 0; k < deck.slides.length; k++) { if (deck.slides[k].id === a.sid) { return k; } } }
      return a && a.slide ? a.slide - 1 : -1;
    }
    function startComment() {
      var s = slide(); if (!s) { return; }
      var e = selEls()[0];
      cm.pending = { sid: s.id, n: st.cur + 1, object: e ? e.id : "", quote: e ? String(e.text || e.t || "").slice(0, 120) : "Slide " + (st.cur + 1) };
      cmPanel.hidden = false; drawComments();
      var t = cmPanel.querySelector("textarea"); if (t) { t.focus(); }
    }
    function toggleComments() { cmPanel.hidden = !cmPanel.hidden; if (!cmPanel.hidden) { loadComments(); } }
    function cmAct(cid, body) { return cmJSON("/comments/" + docId + "/" + cid, body).then(function (r) { if (r.status !== 200) { st.status = r.json.error || "Not saved"; draw(); } return loadComments(); }); }
    function drawComments() {
      cmPanel.textContent = "";
      cmPanel.appendChild(el("div", "dk-cm-title", "Comments"));
      if (cm.pending) {
        var f = el("div", "dk-cm-new"); f.appendChild(el("div", "muted small", "On slide " + cm.pending.n + (cm.pending.object ? ": " + cm.pending.quote : "")));
        var ta = el("textarea"); ta.rows = 3; ta.placeholder = "Comment"; ta.setAttribute("aria-label", "Comment"); f.appendChild(ta);
        var row = el("div", "sheet-tools"), ok = el("button", "primary small", "Comment"), no = el("button", "ghost small", "Cancel"); ok.type = "button"; no.type = "button";
        ok.addEventListener("click", function () {
          var p = cm.pending; if (!p || !ta.value.trim()) { return; }
          cmJSON("/comments/" + docId, { anchor_kind: "slide", anchor: { slide: p.n, sid: p.sid, object: p.object }, body: ta.value }).then(function (r) {
            if (r.status !== 200) { st.status = r.json.error || "The comment was not saved"; draw(); return; }
            cm.pending = null; loadComments();
          });
        });
        no.addEventListener("click", function () { cm.pending = null; drawComments(); });
        row.appendChild(ok); row.appendChild(no); f.appendChild(row); cmPanel.appendChild(f);
      }
      var roots = cmRoots();
      if (!roots.length && !cm.pending) { cmPanel.appendChild(el("p", "muted small", "Select an item or a slide and press Comment.")); }
      function thread(c, done) {
        var t = el("div", "dk-cm-thread" + (done ? " done" : "")); t.dataset.thread = c.id;
        var at = cmSlideIndex(c.anchor), head = el("button", "ghost small", "Slide " + (at + 1) + (c.anchor && c.anchor.object ? ", item" : "")); head.type = "button";
        head.addEventListener("click", function () { if (at >= 0 && at < deck.slides.length) { st.cur = at; st.sorter = false; st.master = false; st.layout = null; st.ids = c.anchor && c.anchor.object && find(c.anchor.object) ? [c.anchor.object] : []; draw(); } });
        t.appendChild(head);
        [c].concat(cm.threads.filter(function (x) { return x.parent_id === c.id; })).forEach(function (x) {
          var m = el("div", "dk-cm-msg"); m.appendChild(el("b", "", x.author_name || "Someone")); m.appendChild(el("span", "muted small", " " + new Date(x.created_at).toLocaleString("en-GB", { timeZone: "America/New_York", hourCycle: "h23" }))); m.appendChild(el("div", "", x.body)); t.appendChild(m);
        });
        if (c.assignee_name) { t.appendChild(el("div", "small dk-cm-assigned", "Assigned to " + c.assignee_name)); }
        var rep = el("input"); rep.type = "text"; rep.placeholder = "Reply"; rep.setAttribute("aria-label", "Reply");
        rep.addEventListener("keydown", function (e) { if (e.key === "Enter" && rep.value.trim()) { cmJSON("/comments/" + docId, { parent_id: c.id, body: rep.value }).then(loadComments); } });
        t.appendChild(rep);
        var row = el("div", "sheet-tools"), rs = el("button", "ghost small", done ? "Reopen" : "Resolve"); rs.type = "button";
        rs.addEventListener("click", function () { cmAct(c.id, { "do": done ? "reopen" : "resolve" }); });
        var sel = el("select"); sel.setAttribute("aria-label", "Assign to"); sel.appendChild(new Option("Assign to", ""));
        cm.people.forEach(function (p) { var o = new Option(p.name, p.id); if (p.id === c.assignee_id) { o.selected = true; } sel.appendChild(o); });
        sel.addEventListener("change", function () { cmAct(c.id, { "do": "assign", assignee_id: sel.value }); });
        var del = el("button", "ghost small", "Delete"); del.type = "button"; del.addEventListener("click", function () { cmAct(c.id, { "do": "delete" }); });
        row.appendChild(rs); row.appendChild(sel); row.appendChild(del); t.appendChild(row);
        return t;
      }
      var open = roots.filter(function (c) { return !c.resolved_at; }), closed = roots.filter(function (c) { return c.resolved_at; });
      open.forEach(function (c) { cmPanel.appendChild(thread(c, false)); });
      if (closed.length) { cmPanel.appendChild(el("div", "dk-cm-title", "Resolved")); closed.forEach(function (c) { cmPanel.appendChild(thread(c, true)); }); }
    }
    window.addEventListener("hearth:collab", function (ev) { var d = ev.detail || {}; if (d.name === "collab" && d.comments) { loadComments(); } });
    document.addEventListener("keydown", function (e) {
      if (!root.isConnected || !canEdit || !(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) { return; }
      var tg = (e.target.tagName || "").toLowerCase(); if (tg === "input" || tg === "textarea" || tg === "select") { return; }
      if (e.key === "." || e.key === ",") { if (!st.ids.length && !(st.edit && st.edit.node.isConnected)) { return; } e.preventDefault(); setBaseline(e.key === "." ? "sup" : "sub"); }
    });
    document.addEventListener("keydown", function (e) { if ((e.ctrlKey || e.metaKey) && e.altKey && (e.key === "m" || e.key === "M") && root.isConnected) { e.preventDefault(); startComment(); } });
    loadComments();
    // find and replace
    var fq = el("input"); fq.placeholder = "Find"; fq.setAttribute("aria-label", "Find");
    var fr = el("input"); fr.placeholder = "Replace with"; fr.setAttribute("aria-label", "Replace with");
    var fcase = el("input"); fcase.type = "checkbox"; var fcl = el("label", "small", "Match case "); fcl.appendChild(fcase);
    var fcount = el("span", "muted small");
    findBar.appendChild(fq); findBar.appendChild(fr); findBar.appendChild(fcl);
    function matcher() { var q = fq.value; if (!q) { return null; } return new RegExp(q.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), fcase.checked ? "g" : "gi"); }
    function hits() {
      var re = matcher(), out = []; if (!re) { return out; }
      deck.slides.forEach(function (s, si) { s.els.forEach(function (e) { if (e.text && e.text.search(re) >= 0) { out.push({ si: si, id: e.id }); } }); });
      return out;
    }
    var fpos = -1;
    function findNext(dir) {
      var h = hits(); fcount.textContent = h.length + (h.length === 1 ? " item" : " items"); if (!h.length) { return; }
      fpos = (fpos + (dir || 1) + h.length) % h.length; st.cur = h[fpos].si; st.ids = [h[fpos].id]; draw();
    }
    btn(findBar, "Previous", "Previous match", function () { findNext(-1); }, "", true);
    btn(findBar, "Next", "Next match", function () { findNext(1); }, "", true);
    btn(findBar, "Replace", "Replace this match", function () { var re = matcher(), e = selEls()[0]; if (re && e && e.text) { run([put(e.id, { text: e.text.replace(re, function () { return fr.value; }) })]); } findNext(1); });
    btn(findBar, "Replace all", "Replace every match", function () {
      var re = matcher(); if (!re) { return; } var ops = [], n = 0;
      deck.slides.forEach(function (s) { s.els.forEach(function (e) { if (e.text && e.text.search(re) >= 0) { n++; ops.push({ t: "e", sid: s.id, el: { id: e.id, text: e.text.replace(re, function () { return fr.value; }) } }); } }); });
      run(ops); fcount.textContent = n + " replaced";
    });
    btn(findBar, "Close", "Close find", function () { findBar.hidden = true; }, "", true);
    findBar.appendChild(fcount);
    fq.addEventListener("input", function () { fpos = -1; var h = hits(); fcount.textContent = h.length + (h.length === 1 ? " item" : " items"); });
    fq.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); findNext(e.shiftKey ? -1 : 1); } });
    function toggleFind() { findBar.hidden = !findBar.hidden; if (!findBar.hidden) { fq.focus(); } }

    // export, print, handouts
    function printDeck(mode) {
      var per = mode === "notes" ? 1 : +(mode.slice(1)) || 0, area = el("div", "dk-print"), style = el("style");
      style.textContent = per ? "@page{size:8.5in 11in;margin:.5in}" : "@page{size:" + deck.w + "px " + deck.h + "px;margin:0}"; area.appendChild(style);
      var cur;
      deck.slides.forEach(function (s, i) {
        if (!per) { var pg = el("div", "dk-pp full"); pg.appendChild(drawSlide(deck, s)); area.appendChild(pg); return; }
        if (mode === "notes") { var np = el("div", "dk-pp notes"); np.appendChild(scaled(deck, s, 640)); np.appendChild(el("p", "dk-pnotes", s.notes || "")); area.appendChild(np); return; }
        if (i % per === 0) { cur = el("div", "dk-pp handout h" + per); area.appendChild(cur); }
        var cell = el("div", "dk-pcell"); cell.appendChild(scaled(deck, s, per <= 2 ? 560 : per <= 4 ? 340 : 230)); cell.appendChild(el("span", "small", String(i + 1))); cur.appendChild(cell);
      });
      document.body.appendChild(area); document.body.classList.add("dk-printing");
      var done = function () { document.body.classList.remove("dk-printing"); area.remove(); window.removeEventListener("afterprint", done); };
      window.addEventListener("afterprint", done);
      setTimeout(function () { window.print(); }, 50);
    }
    function exportAs(v) {
      var s = slide(), name = (document.title || "slide").replace(/[^\w .-]/g, "") || "slide";
      if (v === "pptx" || v === "odp" || v === "pdffile") { window.location.href = "/slides/" + docId + "/export/" + (v === "pdffile" ? "pdf" : v); return; }
      if (v === "svg" && s) { download(name + "-" + (st.cur + 1) + ".svg", new Blob([slideSVG(deck, s)], { type: "image/svg+xml" })); return; }
      if ((v === "png" || v === "jpg") && s) {
        slideBlob(deck, s, v === "jpg" ? "image/jpeg" : "image/png", function (b) {
          if (!b) { st.status = "This browser could not draw the slide to a picture. Use the SVG download."; draw(); return; }
          download(name + "-" + (st.cur + 1) + (v === "jpg" ? ".jpg" : ".png"), b);
        });
        return;
      }
      if (v === "allpng") {
        var files = [], k = 0;
        (function next() {
          if (k >= deck.slides.length) { download(name + "-slides.zip", zipStore(files)); return; }
          slideBlob(deck, deck.slides[k], "image/png", function (b) {
            if (!b) { st.status = "This browser could not draw every slide to a picture."; draw(); return; }
            var r = new FileReader(); var n = "slide-" + (k + 1 < 10 ? "0" : "") + (k + 1) + ".png";
            r.onload = function () { files.push({ name: n, data: new Uint8Array(r.result) }); k++; next(); };
            r.readAsArrayBuffer(b);
          });
        })();
        return;
      }
      if (v === "txt") {
        var out = deck.slides.map(function (sl, i) {
          var parts = (sl.els || []).filter(function (e) { return e.text && e.t !== "eq"; }).map(function (e) { return e.text; });
          (sl.els || []).forEach(function (e) { if (e.t === "table") { try { JSON.parse(e.tbl).rows.forEach(function (r) { parts.push(r.join("\t")); }); } catch (x) { /* not a table */ } } if (e.t === "eq") { parts.push(e.text); } });
          return "Slide " + (i + 1) + "\n" + parts.join("\n") + (sl.notes ? "\nNotes: " + sl.notes : "");
        }).join("\n\n");
        download(name + ".txt", new Blob([out + "\n"], { type: "text/plain;charset=utf-8" }));
        return;
      }
      if (v === "pdf") { printDeck(""); return; }
      if (v === "notes") { printDeck("notes"); return; }
      if (v.charAt(0) === "h") { printDeck(v); }
    }
    function shortcuts() {
      var o = el("div", "dk-help"), box = el("div", "dk-helpbox");
      box.appendChild(el("h3", "", "Slides keyboard shortcuts"));
      [["Ctrl+Z, Ctrl+Y", "Undo, redo"], ["Double-click a table cell", "Edit it"], ["Ctrl+C, Ctrl+X, Ctrl+V", "Copy, cut, paste items"], ["Ctrl+D", "Duplicate the selected items"], ["Ctrl+A", "Select every item on the slide"], ["Shift+click", "Add an item to the selection"],
        ["Ctrl+G, Ctrl+Shift+G", "Group, ungroup"], ["Ctrl+B, Ctrl+I, Ctrl+U", "Bold, italic, underline"], ["Ctrl+K", "Link"], ["Ctrl+H", "Find and replace"], ["Ctrl+M", "New slide"], ["Ctrl+Up, Ctrl+Down", "Bring forward, send backward"],
        ["Arrows, Shift+arrows", "Nudge 1 or 10 pixels"], ["Delete", "Remove the selection"], ["Esc", "Clear the selection"], ["Ctrl+Enter", "Present"], ["In present: arrows, space, click", "Move"], ["In present: B, W", "Black screen, white screen"], ["In present: L", "Laser pointer"], ["In present: D, then E", "Pen on or off, erase the pen marks"], ["In present: P", "Presenter window"], ["In present: R", "Record the screen and microphone"], ["In present: Q", "Show the audience questions"], ["In present: a number, then Enter", "Go to that slide"], ["In present: Esc", "End the presentation"]].forEach(function (r) {
        var p = el("p", "small"); p.appendChild(el("b", "", r[0] + "  ")); p.appendChild(document.createTextNode(r[1])); box.appendChild(p);
      });
      var c = el("button", "ghost small", "Close"); c.type = "button"; c.addEventListener("click", function () { o.remove(); }); box.appendChild(c); o.appendChild(box);
      o.addEventListener("click", function (e) { if (e.target === o) { o.remove(); } }); document.body.appendChild(o); c.focus();
    }

    // painting
    var queued = false, stageScale = 1, slideZoom = 1, guides = [];
    function draw() { if (st.busy) { return; } if (queued) { return; } queued = true; requestAnimationFrame(function () { queued = false; paint(); }); }
    function onSlide(sl) { return st.peers.filter(function (p) { return p.id !== st.me && p.cell && p.cell.split("|")[0] === sl.id; }); }
    var dragFrom = -1;
    function tileDnD(t, i) {
      if (!canEdit) { return; }
      t.draggable = true;
      t.addEventListener("dragstart", function (e) { dragFrom = i; e.dataTransfer.effectAllowed = "move"; try { e.dataTransfer.setData("text/plain", String(i)); } catch (x) { /* ok */ } });
      t.addEventListener("dragover", function (e) { if (dragFrom >= 0) { e.preventDefault(); } });
      t.addEventListener("drop", function (e) { if (dragFrom >= 0 && dragFrom !== i) { e.preventDefault(); e.stopPropagation(); run([{ t: "s>", id: deck.slides[dragFrom].id, to: i }]); st.cur = i; } dragFrom = -1; draw(); });
    }
    function paint() {
      refreshLayoutPick();
      // a repaint queued by the press that began typing must not replace the box being typed in
      if (st.edit && st.edit.node.isConnected) { return; }
      if (st.cur >= deck.slides.length) { st.cur = Math.max(0, deck.slides.length - 1); }
      var s = slide();
      strip.textContent = "";
      deck.slides.forEach(function (sl, i) {
        var t = el("button", "dk-tile" + (i === st.cur ? " on" : "") + (sl.skip ? " skipped" : "")); t.type = "button"; t.setAttribute("aria-label", "Slide " + (i + 1) + (slideTitle(sl) ? ": " + slideTitle(sl) : "") + (sl.skip ? ", skipped" : "")); if (i === st.cur) { t.setAttribute("aria-current", "true"); }
        t.appendChild(scaled(deck, sl, 150)); t.appendChild(el("span", "dk-n", String(i + 1)));
        var nc = cmRoots().filter(function (c) { return !c.resolved_at && cmSlideIndex(c.anchor) === i; }).length;
        if (nc) { var bd = el("span", "dk-cmn", String(nc)); bd.title = nc + " open comment" + (nc > 1 ? "s" : ""); t.appendChild(bd); }
        onSlide(sl).forEach(function (p) { var d = el("span", "dk-dot"); d.style.background = p.color; d.title = p.name; t.appendChild(d); });
        t.addEventListener("click", function () { st.cur = i; st.master = false; st.layout = null; st.ids = []; draw(); });
        tileDnD(t, i);
        strip.appendChild(t);
      });
      sorter.hidden = !st.sorter; stageBox.hidden = st.sorter; notes.hidden = st.sorter || st.master || !!st.layout; strip.hidden = st.sorter;
      sorter.textContent = "";
      if (st.sorter) {
        deck.slides.forEach(function (sl, i) {
          var t = el("button", "dk-tile big" + (i === st.cur ? " on" : "") + (sl.skip ? " skipped" : "")); t.type = "button"; t.setAttribute("aria-label", "Slide " + (i + 1));
          t.appendChild(scaled(deck, sl, 260)); t.appendChild(el("span", "dk-n", String(i + 1)));
          t.addEventListener("click", function () { st.cur = i; st.ids = []; draw(); });
          t.addEventListener("dblclick", function () { st.cur = i; st.sorter = false; draw(); });
          tileDnD(t, i); sorter.appendChild(t);
        });
        status.textContent = st.status; return;
      }
      var focusId = document.activeElement && document.activeElement.classList && document.activeElement.classList.contains("dk-el") && stageBox.contains(document.activeElement) ? document.activeElement.dataset.id : "";
      stageBox.textContent = "";
      if (!s) { stageBox.appendChild(el("p", "muted", canEdit ? "No slides. Add one." : "This deck has no slides.")); notes.value = ""; return; }
      var avail = Math.max(240, stageBox.clientWidth || 880); var zoomed = slideZoom !== 1; if (stageBox.clientHeight > 120 && stageBox.closest("main.ed")) { avail = Math.max(240, Math.min(avail, Math.floor(stageBox.clientHeight * deck.w / deck.h))); } else { avail = Math.min(avail, 1280); }
      if (zoomed) { avail = Math.round(avail * slideZoom); }
      stageBox.classList.toggle("zoomed", zoomed);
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
      ((s && s.sg) || []).forEach(function (g) { var n = canvas.querySelector('[data-id="' + g.el + '"]'); if (n) { n.style.outline = "3px dashed #2f9e44"; n.title = (g.name || "Someone") + " suggests to " + sgNote((s.els || []).filter(function (x) { return x.id === g.el; })[0], g); n.dataset.sg = "1"; } });
      cmRoots().forEach(function (c) {
        if (c.resolved_at || cmSlideIndex(c.anchor) !== st.cur || !c.anchor.object) { return; }
        var n = canvas.querySelector('[data-id="' + c.anchor.object + '"]'); if (n && !n.dataset.cm) { n.dataset.cm = "1"; n.style.outline = "3px dashed #f59f00"; n.title = "Comment: " + c.body.slice(0, 80); }
      });
      st.ids = st.ids.filter(function (i) { return !!find(i); });
      st.ids.forEach(function (id) {
        var n2 = canvas.querySelector('[data-id="' + id + '"]');
        if (n2) { n2.classList.add("sel"); if (canEdit && st.ids.length === 1) { var itm = find(id), hs = st.crop && itm && itm.t === "img" ? ["cl", "ct", "cr", "cb"] : ["nw", "ne", "sw", "se"]; hs.forEach(function (h) { var g = el("span", "dk-h dk-h-" + h); g.dataset.h = h; n2.appendChild(g); }); } }
      });
      (s.an || []).forEach(function (a, k) { var nn = canvas.querySelector('[data-id="' + a.id + '"]'); if (nn) { var b = el("span", "dk-anbadge", String(k + 1)); b.title = a.fx + ", " + a.on; nn.appendChild(b); } });
      var one = selEls()[0];
      num.value = one ? (one.size || 24) : "24"; if (one) { fsel.value = one.font || "Calibri"; }
      updateCtx();
      if (document.activeElement !== notes) { notes.value = s.notes || ""; }
      status.textContent = (st.master ? "Editing the master. Items here show on every slide; {n} is the slide number. " : "") + (st.layout ? "Editing the layout " + ((layoutOf(deck, st.layout) || {}).name || "") + ". New slides made from it start with these items. Choose Edit layouts to finish. " : "") + st.status + (s.skip ? " This slide is skipped when presenting." : "") + (s.tr ? " Transition: " + s.tr + "." : "");
      stageBox.dataset.canvas = "1"; st.canvas = canvas;
      // every item can be reached with Tab, in the order they stack, announced by what it is; focus selects it, Enter edits it
      Array.prototype.forEach.call(canvas.querySelectorAll(".dk-el:not(.dk-m)"), function (n) {
        var it = find(n.dataset.id); if (!it) { return; }
        n.tabIndex = 0; n.setAttribute("aria-label", itemLabel(it)); if (!n.getAttribute("role")) { n.setAttribute("role", "group"); }
        n.addEventListener("focus", function () { if (st.ids.indexOf(it.id) < 0 || st.ids.length > 1) { st.ids = [it.id]; st.keepFocus = it.id; draw(); } });
        n.addEventListener("keydown", function (ev) { if (ev.key === "Enter" && !st.busy && canEdit && ev.target === n) { ev.preventDefault(); beginEdit({ target: n }); } });
      });
      var fid = st.keepFocus || focusId; st.keepFocus = "";
      if (fid) { var fn = canvas.querySelector('[data-id="' + fid + '"]'); if (fn && !st.busy) { fn.focus({ preventScroll: true }); } }
      spellPass(canvas); sgRender();
    }
    // Ctrl+wheel and a pinch zoom the slide, not the browser's page; 100% is the slide fitted to the window, and the point under the pointer stays under it
    var SLIDE_ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3];
    function slideZoomTo(z, cx, cy) {
      z = Math.max(0.5, Math.min(3, Math.round(z * 100) / 100));
      var fr = stageBox.querySelector(".dk-frame"), r0 = fr ? fr.getBoundingClientRect() : null, k0 = slideZoom;
      if (cx === undefined && r0) { var sb = stageBox.getBoundingClientRect(); cx = sb.left + sb.width / 2; cy = sb.top + sb.height / 2; }
      slideZoom = z; paint();
      var fr1 = stageBox.querySelector(".dk-frame");
      if (r0 && fr1) { var r1 = fr1.getBoundingClientRect(), u = (cx - r0.left) / r0.width, v = (cy - r0.top) / r0.height; stageBox.scrollLeft += r1.left + u * r1.width - cx; stageBox.scrollTop += r1.top + v * r1.height - cy; }
      st.status = "Zoom " + Math.round(z * 100) + "%"; status.textContent = st.status;
      return k0;
    }
    function slideZoomStep(dir, cx, cy) {
      var next = dir > 0 ? SLIDE_ZOOMS.filter(function (x) { return x > slideZoom + 0.001; })[0] : SLIDE_ZOOMS.filter(function (x) { return x < slideZoom - 0.001; }).pop();
      if (next) { slideZoomTo(next, cx, cy); }
    }
    stageBox.addEventListener("wheel", function (e) {
      if (!e.ctrlKey && !e.metaKey) { return; }
      e.preventDefault();
      if (e.deltaMode !== 0 || Math.abs(e.deltaY) >= 50) { slideZoomStep(e.deltaY < 0 ? 1 : -1, e.clientX, e.clientY); }
      else { var nz = Math.max(0.5, Math.min(3, slideZoom * Math.exp(-e.deltaY * 0.01))); if (Math.round(nz * 100) !== Math.round(slideZoom * 100)) { slideZoomTo(nz, e.clientX, e.clientY); } }
    }, { passive: false });
    // Safari reports a trackpad pinch as gesture events (scale runs from 1 at the start of the pinch) and sends no wheel events: the slide follows the pinch smoothly
    // The pinch is followed on the document once it starts on the stage, because the stage redraws the slide while it zooms and a pinch aimed at an element that has been redrawn would otherwise stop
    var gestureBase = 1, gestureOn = false;
    stageBox.addEventListener("gesturestart", function (e) { e.preventDefault(); gestureOn = true; gestureBase = slideZoom; }, { passive: false });
    document.addEventListener("gesturechange", function (e) {
      if (!gestureOn) { return; }
      e.preventDefault();
      var nz = Math.max(0.5, Math.min(3, gestureBase * e.scale));
      if (Math.round(nz * 100) !== Math.round(slideZoom * 100)) { slideZoomTo(nz, e.clientX, e.clientY); }
    }, { passive: false });
    document.addEventListener("gestureend", function (e) { if (!gestureOn) { return; } gestureOn = false; e.preventDefault(); }, { passive: false });
    window.addEventListener("resize", draw); if (window.ResizeObserver) { var roW = 0, roH = 0; new ResizeObserver(function () { if (Math.abs(stageBox.clientWidth - roW) > 1 || Math.abs(stageBox.clientHeight - roH) > 1) { roW = stageBox.clientWidth; roH = stageBox.clientHeight; draw(); } }).observe(stageBox); }

    function snapTargets(excl) {
      var xs = [0, deck.w / 2, deck.w], ys = [0, deck.h / 2, deck.h];
      var items = [];
      slide().els.forEach(function (e) { if (excl.indexOf(e.id) >= 0) { return; } xs.push(e.x, e.x + e.w / 2, e.x + e.w); ys.push(e.y, e.y + e.h / 2, e.y + e.h); items.push({ x: e.x, y: e.y, w: e.w, h: e.h }); });
      return { xs: xs, ys: ys, items: items };
    }
    // Smart spacing: along one axis, an item lines up when the gap on one side equals the gap on the other (it sits centered between two
    // neighbors) or equals a gap that already exists between two other items (Google Slides draws these as small distance marks).
    function spacingSnap(b, T, th, horiz) {
      var p = horiz ? "x" : "y", q = horiz ? "w" : "h", o = horiz ? "y" : "x", oq = horiz ? "h" : "w", best = null, i, j;
      function overlaps(a) { return a[o] < b[o] + b[oq] && b[o] < a[o] + a[oq]; }
      var near = T.items.filter(overlaps).sort(function (m, n) { return m[p] - n[p]; });
      function mark(from, to, at) { return horiz ? { x1: from, x2: to, y: at, h: true } : { y1: from, y2: to, x: at, h: false }; }
      function try_(d, marks) { if (Math.abs(d) <= th && (!best || Math.abs(d) < Math.abs(best.d))) { best = { d: d, marks: marks }; } }
      var left = near.filter(function (a) { return a[p] + a[q] <= b[p] + 0.5; }), right = near.filter(function (a) { return a[p] >= b[p] + b[q] - 0.5; });
      if (left.length && right.length) {
        var A = left[left.length - 1], B = right[0], g1 = b[p] - (A[p] + A[q]), g2 = B[p] - (b[p] + b[q]);
        if (g1 >= 0 && g2 >= 0) {
          var mid = b[o] + b[oq] / 2;
          try_((g2 - g1) / 2, [mark(A[p] + A[q], b[p] + (g2 - g1) / 2, mid), mark(b[p] + b[q] + (g2 - g1) / 2, B[p], mid)]);
        }
      }
      for (i = 0; i < near.length; i++) { for (j = i + 1; j < near.length; j++) {
        var P = near[i], Q = near[j], g = Q[p] - (P[p] + P[q]);
        if (g < 4) { continue; }
        var mid2 = b[o] + b[oq] / 2;
        if (Q[p] + Q[q] <= b[p] + 0.5) { try_((Q[p] + Q[q] + g) - b[p], [mark(P[p] + P[q], Q[p], mid2), mark(Q[p] + Q[q], Q[p] + Q[q] + g, mid2)]); }
        if (P[p] >= b[p] + b[q] - 0.5) { try_((P[p] - g - b[q]) - b[p], [mark(P[p] - g, P[p], mid2), mark(P[p] + P[q], Q[p], mid2)]); }
      } }
      return best;
    }
    function snapBox(b, T) {
      var th = 6 / stageScale, dx = 0, dy = 0, gx = null, gy = null, best = th + 1, sp = [];
      [b.x, b.x + b.w / 2, b.x + b.w].forEach(function (v) { T.xs.forEach(function (t) { if (Math.abs(t - v) < best) { best = Math.abs(t - v); dx = t - v; gx = t; } }); });
      best = th + 1;
      [b.y, b.y + b.h / 2, b.y + b.h].forEach(function (v) { T.ys.forEach(function (t) { if (Math.abs(t - v) < best) { best = Math.abs(t - v); dy = t - v; gy = t; } }); });
      var okx = Math.abs(dx) <= th && gx !== null, oky = Math.abs(dy) <= th && gy !== null;
      if (!okx && T.items) { var sx = spacingSnap(b, T, th, true); if (sx) { dx = sx.d; sp = sp.concat(sx.marks); okx = true; gx = null; } }
      if (!oky && T.items) { var sy = spacingSnap({ x: b.x + (okx ? dx : 0), y: b.y, w: b.w, h: b.h }, T, th, false); if (sy) { dy = sy.d; sp = sp.concat(sy.marks); oky = true; gy = null; } }
      return { dx: okx ? dx : 0, dy: oky ? dy : 0, gx: okx ? gx : null, gy: oky ? gy : null, sp: sp };
    }
    function drawGuides(canvas, gx, gy, sp) {
      guides.forEach(function (g) { g.remove(); }); guides = [];
      (sp || []).forEach(function (m) {
        var d = el("div", "dk-guide dk-space " + (m.h ? "h" : "v"));
        if (m.h) { d.style.left = m.x1 + "px"; d.style.width = (m.x2 - m.x1) + "px"; d.style.top = m.y + "px"; d.title = Math.round(m.x2 - m.x1) + " px"; }
        else { d.style.top = m.y1 + "px"; d.style.height = (m.y2 - m.y1) + "px"; d.style.left = m.x + "px"; d.title = Math.round(m.y2 - m.y1) + " px"; }
        d.setAttribute("data-gap", String(Math.round(m.h ? m.x2 - m.x1 : m.y2 - m.y1))); canvas.appendChild(d); guides.push(d);
      });
      if (gx !== null) { var v = el("div", "dk-guide v"); v.style.left = gx + "px"; v.style.height = deck.h + "px"; canvas.appendChild(v); guides.push(v); }
      if (gy !== null) { var h = el("div", "dk-guide h"); h.style.top = gy + "px"; h.style.width = deck.w + "px"; canvas.appendChild(h); guides.push(h); }
    }

    stageBox.addEventListener("mousedown", function (e) {
      if (e.button !== 0) { return; }
      var node = e.target.closest && e.target.closest(".dk-el"), canvas = st.canvas;
      if (!node) {
        st.ids = []; ping();
        if (!canvas || !e.target.closest(".dk-slide")) { draw(); return; }
        var r0 = canvas.getBoundingClientRect(), x0 = (e.clientX - r0.left) / stageScale, y0 = (e.clientY - r0.top) / stageScale, mq = el("div", "dk-marquee"); canvas.appendChild(mq); st.busy = true; e.preventDefault();
        var move0 = function (ev) {
          var x1 = (ev.clientX - r0.left) / stageScale, y1 = (ev.clientY - r0.top) / stageScale;
          mq.style.left = Math.min(x0, x1) + "px"; mq.style.top = Math.min(y0, y1) + "px"; mq.style.width = Math.abs(x1 - x0) + "px"; mq.style.height = Math.abs(y1 - y0) + "px";
        };
        var up0 = function (ev) {
          document.removeEventListener("mousemove", move0); document.removeEventListener("mouseup", up0); st.busy = false;
          var x1 = (ev.clientX - r0.left) / stageScale, y1 = (ev.clientY - r0.top) / stageScale, bx = Math.min(x0, x1), by = Math.min(y0, y1), bw = Math.abs(x1 - x0), bh = Math.abs(y1 - y0);
          if (bw + bh > 6) { select(slide().els.filter(function (q) { return q.x < bx + bw && q.x + q.w > bx && q.y < by + bh && q.y + q.h > by; }).map(function (q) { return q.id; })); }
          draw();
        };
        document.addEventListener("mousemove", move0); document.addEventListener("mouseup", up0);
        return;
      }
      if (node.querySelector(".dk-text[contenteditable]") || node.querySelector("[contenteditable]")) { return; }
      var id = node.dataset.id;
      var nowT = Date.now(), ld = st.lastDown;
      if (!e.shiftKey && ld && ld.id === id && nowT - ld.t < 450 && Math.abs(e.clientX - ld.x) < 6 && Math.abs(e.clientY - ld.y) < 6) {
        st.lastDown = null; e.preventDefault();
        if (canEdit) { beginEdit({ target: e.target }); if (st.busy) { return; } }
      }
      st.lastDown = { id: id, t: nowT, x: e.clientX, y: e.clientY };
      var tc = e.target.closest && e.target.closest("td,th");
      if (tc && tc.dataset.r !== undefined) { st.cell = { id: id, r: +tc.dataset.r, c: +tc.dataset.c }; }
      if (e.shiftKey) { if (isSel(id)) { st.ids = st.ids.filter(function (x) { return x !== id; }); } else { select([id], true); } draw(); ping(); return; }
      if (!isSel(id)) { select([id]); }
      ping();
      var item = find(id);
      if (!item || !canEdit) { draw(); return; }
      if (item.t === "table" && tc && tc.dataset.r !== undefined && st.ids.length === 1 && !(e.target.dataset && e.target.dataset.h)) {
        var tcr = tc.getBoundingClientRect(), hitR = tcr.right - e.clientX < 5 && e.clientX <= tcr.right + 3, hitB = tcr.bottom - e.clientY < 5 && e.clientY <= tcr.bottom + 3;
        if (hitR || hitB) { e.preventDefault(); tableBorderDrag(item, tc, hitR ? "c" : "r", e); return; }
      }
      var handle = e.target.dataset && e.target.dataset.h, x0 = e.clientX, y0 = e.clientY;
      var group = selEls(), o = group.map(function (g) { return { id: g.id, x: g.x, y: g.y, w: g.w, h: g.h }; }), bb = bounds(group), T = snapTargets(st.ids);
      st.busy = true; e.preventDefault();
      var nodes = o.map(function (g) { return canvas.querySelector('[data-id="' + g.id + '"]'); });
      nodes.forEach(function (n) { if (n) { n.classList.add("sel"); } });
      var cur = null;
      function move(ev) {
        var dx = (ev.clientX - x0) / stageScale, dy = (ev.clientY - y0) / stageScale;
        if (!handle) {
          var sn = st.snap && !ev.altKey ? snapBox({ x: bb.x + dx, y: bb.y + dy, w: bb.w, h: bb.h }, T) : { dx: 0, dy: 0, gx: null, gy: null };
          dx += sn.dx; dy += sn.dy; cur = { dx: dx, dy: dy };
          o.forEach(function (g, k) { if (nodes[k]) { nodes[k].style.left = (g.x + dx) + "px"; nodes[k].style.top = (g.y + dy) + "px"; } });
          drawGuides(canvas, sn.gx, sn.gy, sn.sp); return;
        }
        var g = o[0], nx = g.x, ny = g.y, nw = g.w, nh = g.h;
        if (/^c[ltrb]$/.test(handle)) {
          // cropping: the edge moves, the picture stays where it was, and the crop numbers follow
          var c0 = (item.cr || "0,0,0,0").split(",").map(Number), L = c0[0] || 0, T0 = c0[1] || 0, R = c0[2] || 0, B = c0[3] || 0, cwid = 1 - L - R, chei = 1 - T0 - B, d;
          if (handle === "cl") { d = Math.max(-L * g.w / cwid, Math.min(dx, (0.9 - L - R) * g.w / cwid)); L += d * cwid / g.w; nx = g.x + d; nw = g.w - d; }
          if (handle === "cr") { d = Math.min(R * g.w / cwid, Math.max(dx, -(0.9 - L - R) * g.w / cwid)); R -= d * cwid / g.w; nw = g.w + d; }
          if (handle === "ct") { d = Math.max(-T0 * g.h / chei, Math.min(dy, (0.9 - T0 - B) * g.h / chei)); T0 += d * chei / g.h; ny = g.y + d; nh = g.h - d; }
          if (handle === "cb") { d = Math.min(B * g.h / chei, Math.max(dy, -(0.9 - T0 - B) * g.h / chei)); B -= d * chei / g.h; nh = g.h + d; }
          var nn = nodes[0], cw2 = 1 - L - R, ch2 = 1 - T0 - B, im2 = nn.querySelector("img");
          nn.style.left = nx + "px"; nn.style.top = ny + "px"; nn.style.width = nw + "px"; nn.style.height = nh + "px";
          if (im2) { im2.style.width = (100 / cw2) + "%"; im2.style.height = (100 / ch2) + "%"; im2.style.left = (-100 * L / cw2) + "%"; im2.style.top = (-100 * T0 / ch2) + "%"; }
          nn.dataset.crop = [nx, ny, nw, nh].join(",") + "|" + [L, T0, R, B].map(function (v) { return Math.round(v * 10000) / 10000; }).join(",");
          return;
        }
        if (handle.indexOf("e") >= 0) { nw = Math.max(20, g.w + dx); }
        if (handle.indexOf("s") >= 0) { nh = Math.max(20, g.h + dy); }
        if (handle.indexOf("w") >= 0) { nw = Math.max(20, g.w - dx); nx = g.x + g.w - nw; }
        if (handle.indexOf("n") >= 0) { nh = Math.max(20, g.h - dy); ny = g.y + g.h - nh; }
        if (ev.shiftKey || item.t === "img") { var ratio = g.w / g.h; if (nw / nh > ratio) { nw = nh * ratio; } else { nh = nw / ratio; } if (handle.indexOf("w") >= 0) { nx = g.x + g.w - nw; } if (handle.indexOf("n") >= 0) { ny = g.y + g.h - nh; } }
        nodes[0].style.left = nx + "px"; nodes[0].style.top = ny + "px"; nodes[0].style.width = nw + "px"; nodes[0].style.height = nh + "px";
        nodes[0].dataset.box = [nx, ny, nw, nh].join(",");
      }
      function up() {
        document.removeEventListener("mousemove", move); document.removeEventListener("mouseup", up);
        st.busy = false; drawGuides(canvas, null, null);
        if (!handle) {
          if (cur && Math.abs(cur.dx) + Math.abs(cur.dy) > 2) { run(o.map(function (g) { return put(g.id, { x: Math.round(g.x + cur.dx), y: Math.round(g.y + cur.dy) }); })); } else { draw(); }
        } else if (nodes[0].dataset.crop) { var cp = nodes[0].dataset.crop.split("|"), cb = cp[0].split(",").map(Number); run([put(item.id, { x: Math.round(cb[0]), y: Math.round(cb[1]), w: Math.round(cb[2]), h: Math.round(cb[3]), cr: cp[1] === "0,0,0,0" ? "" : cp[1] })]); }
        else if (nodes[0].dataset.box) { var b = nodes[0].dataset.box.split(",").map(Number); run([put(item.id, { x: Math.round(b[0]), y: Math.round(b[1]), w: Math.round(b[2]), h: Math.round(b[3]) })]); }
        else { draw(); }
      }
      document.addEventListener("mousemove", move); document.addEventListener("mouseup", up);
    });
    // a finger does what the mouse does
    stageBox.addEventListener("touchstart", function (e) {
      if (e.touches.length !== 1) { return; }
      var t = e.touches[0], target = document.elementFromPoint(t.clientX, t.clientY);
      if (!target || !target.closest || !target.closest(".dk-el")) { return; }
      var fire = function (type, ev) { var me = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: ev.clientX, clientY: ev.clientY, button: 0 }); (type === "mousedown" ? target : document).dispatchEvent(me); };
      e.preventDefault(); fire("mousedown", t);
      var mv = function (ev) { ev.preventDefault(); fire("mousemove", ev.touches[0]); };
      var en = function (ev) { document.removeEventListener("touchmove", mv); document.removeEventListener("touchend", en); fire("mouseup", ev.changedTouches[0]); };
      document.addEventListener("touchmove", mv, { passive: false }); document.addEventListener("touchend", en);
    }, { passive: false });
    // a second press on the same item starts typing. This is read from the presses, not the browser's double click, because the first
    // release repaints the stage and a double click is lost when the item under the pointer is a new one.
    stageBox.addEventListener("dblclick", function (e) { beginEdit(e); });
    // a slide's name for a screen reader: its first line of text
    function slideTitle(sl) { var e = (sl.els || []).filter(function (x) { return typeof x.text === "string" && x.text.trim() && !/^Click to add/.test(x.text); })[0]; return e ? e.text.split("\n")[0].slice(0, 60) : ""; }
    function itemLabel(e) {
      var kind = { text: "Text box", rect: "Rectangle", ellipse: "Ellipse", round: "Rounded rectangle", tri: "Triangle", diamond: "Diamond", star: "Star", rarrow: "Right arrow", larrow: "Left arrow", pent: "Pentagon", hex: "Hexagon", oct: "Octagon", plus: "Cross", chev: "Chevron", uarrow: "Up arrow", darrow: "Down arrow", lrarrow: "Left and right arrow", trap: "Trapezoid", para: "Parallelogram", rtri: "Right triangle", star4: "4-point star", star6: "6-point star", call: "Speech bubble", line: "Line", arrow: "Arrow", img: "Picture", table: "Table", video: "Video", audio: "Audio", chart: "Chart", eq: "Equation" }[e.t] || shapeLabel(e.t) || "Item";
      var what = e.alt || (typeof e.text === "string" ? e.text.split("\n")[0].slice(0, 60) : "");
      return kind + (what ? ": " + what : "") + (e.t === "img" && !e.alt ? " (no description)" : "");
    }
    function stripZW(root) { var w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), n; while ((n = w.nextNode())) { if (n.textContent.indexOf("\u200b") >= 0) { n.textContent = n.textContent.replace(/\u200b/g, ""); } } }
    function beginEdit(e) {
      if (st.busy) { return; }
      var node = e.target.closest && e.target.closest(".dk-el");
      if (!node || !canEdit) { return; }
      var item = find(node.dataset.id), t = node.querySelector(".dk-text");
      var cellNode = e.target.closest && e.target.closest("td,th");
      if (item && item.t === "eq") { eqDialog(item); return; }
      if (item && item.t === "table" && cellNode) {
        st.busy = true; st.ids = [item.id]; st.cell = { id: item.id, r: +cellNode.dataset.r, c: +cellNode.dataset.c };
        cellNode.contentEditable = "true"; cellNode.spellcheck = true; cellNode.focus(); st.edit = { node: cellNode };
        var rg = document.createRange(); rg.selectNodeContents(cellNode); var sl = window.getSelection(); sl.removeAllRanges(); sl.addRange(rg);
        var finish = function () {
          cellNode.removeEventListener("blur", finish); st.busy = false; st.edit = null;
          var v = cellNode.innerText.replace(/\n$/, ""), tb; cellNode.removeAttribute("contenteditable");
          try { tb = JSON.parse(item.tbl); } catch (x) { draw(); return; }
          if (v !== tb.rows[st.cell.r][st.cell.c]) { tb.rows[st.cell.r][st.cell.c] = v.slice(0, 2000); run([put(item.id, { tbl: JSON.stringify(tb) })]); } else { draw(); }
        };
        cellNode.addEventListener("blur", finish);
        cellNode.addEventListener("keydown", function (ev) {
          if (ev.key === "Escape") { cellNode.innerText = (JSON.parse(item.tbl).rows[st.cell.r][st.cell.c]); cellNode.blur(); }
          else if (ev.key === "Tab") { ev.preventDefault(); cellNode.blur(); }
        });
        return;
      }
      if (!item || !t) { return; }
      st.busy = true; st.ids = [item.id];
      t.contentEditable = "true"; t.spellcheck = true;
      t.focus();
      var r = document.createRange(); r.selectNodeContents(t); var sel = window.getSelection(); sel.removeAllRanges(); sel.addRange(r);
      var ed = { node: t, item: item, range: r.cloneRange() };
      st.edit = ed;
      function remember() { var s2 = window.getSelection(); if (s2.rangeCount && t.contains(s2.anchorNode)) { ed.range = s2.getRangeAt(0).cloneRange(); } }
      document.addEventListener("selectionchange", remember);
      var finished = false;
      function done() {
        if (finished) { return; } finished = true;
        t.removeEventListener("blur", onBlur); document.removeEventListener("selectionchange", remember); document.removeEventListener("mousedown", outside, true);
        st.busy = false; st.edit = null;
        stripZW(t);
        var out = serialize(t);
        t.removeAttribute("contenteditable");
        var same = out.text.replace(/\u200b/g, "") === (item.text || "") && JSON.stringify(out.runs) === JSON.stringify(item.runs || []);
        var patch = { text: out.text, runs: out.runs.length ? out.runs : null };
        if (ed.list) { patch.list = ed.list; same = false; }
        if (!same) { run([put(item.id, patch)]); } else { draw(); }
      }
      // the toolbar's own controls take focus; that is not the end of typing. A click anywhere else is.
      function inBars(n) { return n && ((n.closest && n.closest(".hc-pop, .hc-tb-over")) || bar1.contains(n) || bar2.contains(n) || findBar.contains(n)); }
      function onBlur(ev) { if (inBars(ev.relatedTarget)) { return; } setTimeout(function () { if (!finished && !inBars(document.activeElement) && document.activeElement !== t) { done(); } }, 0); }
      function outside(ev) { if (!t.contains(ev.target) && !inBars(ev.target)) { done(); } }
      t.addEventListener("blur", onBlur);
      document.addEventListener("mousedown", outside, true);
      // Markdown shortcuts as Google Slides has them: "* " or "- " starts a bulleted list, "1. " a numbered one, **bold**, *italic* and ~~strike~~
      // turn into the style when the closing mark is typed
      t.addEventListener("input", function (ev) {
        if (ev.isComposing || ev.inputType === "deleteContentBackward") { return; }
        var sel = window.getSelection(); if (!sel.rangeCount || !sel.isCollapsed) { return; }
        var node = sel.anchorNode, off = sel.anchorOffset; if (!node || node.nodeType !== 3 || !t.contains(node)) { return; }
        var before = node.textContent.slice(0, off);
        if (node === t.firstChild && off <= 3) {
          var m = /^(\*|-|1\.) $/.exec(before.replace(/\u00a0/g, " "));
          if (m) { node.textContent = node.textContent.slice(off); sel.collapse(node, 0); ed.list = m[1] === "1." ? "ol" : "ul"; t.dataset.mdlist = ed.list; return; }
        }
        var rules = [[/\*\*([^*\s](?:[^*]*[^*\s])?)\*\*$/, 1, 4, "font-weight:700"], [/~~([^~\s](?:[^~]*[^~\s])?)~~$/, 1, 4, "text-decoration:line-through"], [/(?:^|[^*])\*([^*\s](?:[^*]*[^*\s])?)\*$/, 1, 2, "font-style:italic"]];
        for (var k = 0; k < rules.length; k++) {
          var mm = rules[k][0].exec(before);
          if (!mm) { continue; }
          var inner = mm[rules[k][1]], start = off - inner.length - rules[k][2];
          var r = document.createRange(); r.setStart(node, start); r.setEnd(node, off); r.deleteContents();
          var span = el("span"); span.style.cssText = rules[k][3]; span.textContent = inner;
          r.insertNode(span);
          // typing carries on outside the styled word: a zero width mark after it holds the caret, and is taken out when typing ends
          var after = document.createTextNode("\u200b"); span.parentNode.insertBefore(after, span.nextSibling);
          sel.collapse(after, 1);
          return;
        }
      });
      t.addEventListener("keydown", function (ev) {
        if (ev.key === "Escape") { ev.preventDefault(); done(); }
      });
    }
    document.addEventListener("keydown", function (e) {
      if (!root.isConnected || st.busy) { return; }
      var tag = (e.target.tagName || "").toLowerCase();
      if (tag === "input" || tag === "textarea" || tag === "select" || e.target.isContentEditable) { return; }
      var mod = e.ctrlKey || e.metaKey, k = e.key.toLowerCase();
      if (mod && k === "enter") { e.preventDefault(); present(st.cur, {}); return; }
      if (!canEdit) { return; }
      if (mod && k === "z") { e.preventDefault(); if (e.shiftKey) { redo(); } else { undo(); } return; }
      if (mod && k === "y") { e.preventDefault(); redo(); return; }
      if (mod && k === "h") { e.preventDefault(); toggleFind(); return; }
      if (mod && k === "m") { e.preventDefault(); newSlide("blank"); return; }
      if (mod && k === "a") { e.preventDefault(); select(slide().els.map(function (x) { return x.id; })); draw(); return; }
      if (mod && k === "v") { return; }
      if (!st.ids.length) { return; }
      if (mod && k === "c") { e.preventDefault(); copySel(); return; }
      if (mod && k === "x") { e.preventDefault(); copySel(); removeSel(); return; }
      if (mod && k === "d") { e.preventDefault(); copySel(); pasteClip(); return; }
      if (mod && k === "g") { e.preventDefault(); group(!e.shiftKey); return; }
      if (mod && e.altKey && k === "g") { e.preventDefault(); group(!e.shiftKey); return; }
      if (mod && e.shiftKey && !e.altKey && ["8", "*"].indexOf(e.key) >= 0) { e.preventDefault(); if (ctl["Bullets"]) { ctl["Bullets"].click(); } return; }
      if (mod && e.shiftKey && !e.altKey && ["7", "&"].indexOf(e.key) >= 0) { e.preventDefault(); if (ctl["Numbers"]) { ctl["Numbers"].click(); } return; }
      if (mod && e.shiftKey && !e.altKey && k === "l") { e.preventDefault(); if (ctl["Left"]) { ctl["Left"].click(); } return; }
      if (mod && e.shiftKey && !e.altKey && k === "e") { e.preventDefault(); if (ctl["Center"]) { ctl["Center"].click(); } return; }
      if (mod && e.shiftKey && !e.altKey && k === "r") { e.preventDefault(); if (ctl["Right"]) { ctl["Right"].click(); } return; }
      if (e.altKey && e.shiftKey && !mod && e.code === "Digit5") { e.preventDefault(); tog("st")(); return; }
      if (mod && k === "b") { e.preventDefault(); tog("b")(); return; }
      if (mod && k === "i") { e.preventDefault(); tog("i")(); return; }
      if (mod && k === "u") { e.preventDefault(); tog("u")(); return; }
      if (mod && k === "k") { e.preventDefault(); linkDialog(); return; }
      if (mod && e.key === "ArrowUp") { e.preventDefault(); run(st.ids.map(function (id) { return { t: "ez", sid: slide().id, id: id, z: e.shiftKey ? "front" : "fwd" }; })); return; }
      if (mod && e.key === "ArrowDown") { e.preventDefault(); run(st.ids.map(function (id) { return { t: "ez", sid: slide().id, id: id, z: e.shiftKey ? "back" : "bwd" }; })); return; }
      var step = e.shiftKey ? 10 : 1, es = selEls();
      if (e.key === "Escape") { st.ids = []; draw(); }
      else if (e.key === "Delete" || e.key === "Backspace") { e.preventDefault(); removeSel(); }
      else if (e.key === "ArrowLeft") { e.preventDefault(); run(es.map(function (x) { return put(x.id, { x: x.x - step }); })); }
      else if (e.key === "ArrowRight") { e.preventDefault(); run(es.map(function (x) { return put(x.id, { x: x.x + step }); })); }
      else if (e.key === "ArrowUp") { e.preventDefault(); run(es.map(function (x) { return put(x.id, { y: x.y - step }); })); }
      else if (e.key === "ArrowDown") { e.preventDefault(); run(es.map(function (x) { return put(x.id, { y: x.y + step }); })); }
    });
    var noteTimer;
    notes.addEventListener("input", function () { clearTimeout(noteTimer); var sid = slide().id, v = notes.value; noteTimer = setTimeout(function () { if (session && canEdit) { session.edit({ t: "s~", id: sid, notes: v }); } }, 600); });

    // present
    function present(from, opts) {
      var i = Math.max(0, Math.min(from, deck.slides.length - 1));
      var over = el("div", "dk-present"), stage = el("div", "dk-pstage"), hint = el("div", "dk-hint small"), laser = el("div", "dk-laser"), cover = el("div", "dk-cover"), pen = el("canvas", "dk-pen"), penOn = false, penDown = false;
      laser.hidden = true; cover.hidden = true;
      over.appendChild(stage); over.appendChild(pen); over.appendChild(cover); over.appendChild(laser); over.appendChild(hint);
      // the pen draws on the slide while presenting, as Slides' does, and the marks go when the slide changes
      function penSize() { var r = over.getBoundingClientRect(); if (pen.width !== Math.round(r.width) || pen.height !== Math.round(r.height)) { pen.width = Math.round(r.width); pen.height = Math.round(r.height); } }
      function penClear() { var c = pen.getContext("2d"); c.clearRect(0, 0, pen.width, pen.height); }
      function penToggle() { penOn = !penOn; penSize(); pen.style.pointerEvents = penOn ? "auto" : "none"; over.style.cursor = penOn ? "crosshair" : (laser.hidden ? "pointer" : "none"); hint.textContent = penOn ? "Pen on. Draw on the slide. D turns it off, E erases." : "Pen off."; }
      pen.addEventListener("pointerdown", function (e) { if (!penOn) { return; } e.stopPropagation(); penDown = true; penSize(); var r = pen.getBoundingClientRect(), c = pen.getContext("2d"); c.strokeStyle = "#e03131"; c.lineWidth = 5; c.lineCap = "round"; c.lineJoin = "round"; c.beginPath(); c.moveTo(e.clientX - r.left, e.clientY - r.top); c.lineTo(e.clientX - r.left + 0.1, e.clientY - r.top); c.stroke(); try { pen.setPointerCapture(e.pointerId); } catch (x) { /* no capture */ } });
      pen.addEventListener("pointermove", function (e) { if (!penDown) { return; } var r = pen.getBoundingClientRect(), c = pen.getContext("2d"); c.lineTo(e.clientX - r.left, e.clientY - r.top); c.stroke(); c.beginPath(); c.moveTo(e.clientX - r.left, e.clientY - r.top); });
      pen.addEventListener("pointerup", function () { penDown = false; }); pen.addEventListener("pointercancel", function () { penDown = false; });
      pen.addEventListener("click", function (e) { e.stopPropagation(); }); document.body.appendChild(over);
      var jump = "", jumpTimer, pw = null, t0 = Date.now(), timerOn = true, paused = 0, pausedAt = 0, ticker = null, pnodes = null;
      var groups = [], at = 0, pframe = null;
      function groupsOf(s) {
        var out = [];
        (s.an || []).forEach(function (a) {
          var it = (s.els || []).filter(function (e) { return e.id === a.id; })[0], n = a.bp && it && typeof it.text === "string" ? Math.max(1, it.text.split("\n").length) : 1;
          for (var q = 0; q < n; q++) {
            var b = a.bp ? { id: a.id, fx: a.fx, on: q === 0 ? a.on : "click", para: q } : a;
            if (b.on === "click" || !out.length) { out.push([b]); } else { out[out.length - 1].push(b); }
          }
        });
        return out;
      }
      // the node an animation moves: the item, or one paragraph of it
      function nodeOf(a) {
        var n = pframe && pframe.querySelector('[data-id="' + a.id + '"]'); if (!n || a.para === undefined) { return n; }
        return n.querySelectorAll("[data-p]")[a.para] || null;
      }
      function playGroup(g) {
        var delay = 0;
        g.forEach(function (a) {
          var n = nodeOf(a); if (!n) { return; }
          if (a.on === "after") { delay += 600; }
          n.style.visibility = "visible";
          if (a.fx !== "appear") { n.style.animation = "dk-fx-" + a.fx + " .6s ease " + (delay / 1000) + "s both"; } else if (delay) { n.style.visibility = "hidden"; setTimeout(function () { n.style.visibility = "visible"; }, delay); }
        });
      }
      var penSlide = -1;
      function show(dir, done) {
        stage.textContent = "";
        var s = deck.slides[i]; if (!s) { return; }
        if (penSlide !== i) { if (penSlide >= 0) { penSize(); penClear(); } penSlide = i; }
        var k = Math.min(window.innerWidth / deck.w, window.innerHeight / deck.h);
        var c = drawSlide(deck, s, true); c.style.transform = "scale(" + k + ")"; c.style.transformOrigin = "0 0";
        var f = el("div", "dk-pframe"); f.style.width = (deck.w * k) + "px"; f.style.height = (deck.h * k) + "px"; f.appendChild(c);
        if (s.tr && dir) { f.classList.add("tr-" + s.tr); }
        stage.appendChild(f);
        pframe = f; groups = groupsOf(s); at = 0;
        groups.forEach(function (g) { g.forEach(function (a) { var n = nodeOf(a); if (n) { n.style.visibility = "hidden"; } }); });
        if (done) { groups.forEach(function (g) { playGroup(g); g.forEach(function (a) { var n = nodeOf(a); if (n) { n.style.animation = "none"; n.style.visibility = "visible"; } }); }); at = groups.length; }
        else if (groups.length && groups[0][0].on !== "click") { playGroup(groups[0]); at = 1; }
        hint.textContent = (i + 1) + " / " + deck.slides.length + "   Arrow keys or click to move. Esc to end.";
        if (pnodes) { renderPresenter(); }
      }
      function onResize() { show(0, true); }
      function step(d) {
        if (d > 0 && at < groups.length) { playGroup(groups[at]); at += 1; return; }
        var j = i + d;
        while (j >= 0 && j < deck.slides.length && deck.slides[j].skip) { j += d; }
        if (j < 0) { return; }
        if (j >= deck.slides.length) { if (d > 0) { stop(); } return; }
        i = j; show(d, d < 0);
      }
      function link(n) {
        var u = n && n.dataset.link; if (!u) { return false; }
        if (u.indexOf("#slide:") === 0) { var k = slideIdx(deck, u.slice(7)); if (k >= 0) { i = k; show(0, true); } return true; }
        window.open(u, "_blank", "noopener,noreferrer"); return true;
      }
      function key(e) {
        var k = e.key;
        if (k === "Escape") { stop(); }
        else if (k === "ArrowRight" || k === " " || k === "PageDown" || k === "ArrowDown" || (k === "Enter" && !jump)) { e.preventDefault(); step(1); }
        else if (k === "ArrowLeft" || k === "PageUp" || k === "Backspace" || k === "ArrowUp") { e.preventDefault(); step(-1); }
        else if (k === "Home") { i = 0; show(0, true); } else if (k === "End") { i = deck.slides.length - 1; show(0, true); }
        else if (/^[0-9]$/.test(k)) { jump += k; clearTimeout(jumpTimer); hint.textContent = "Go to slide " + jump; jumpTimer = setTimeout(function () { jump = ""; show(0); }, 3000); }
        else if (k === "Enter" && jump) { var n = Math.max(1, Math.min(deck.slides.length, +jump)); jump = ""; i = n - 1; show(0, true); }
        else if (k.toLowerCase() === "l") { laser.hidden = !laser.hidden; over.style.cursor = laser.hidden ? "pointer" : "none"; }
        else if (k.toLowerCase() === "d") { penToggle(); }
        else if (k.toLowerCase() === "e" && penOn) { penClear(); }
        else if (k.toLowerCase() === "b") { cover.style.background = "#000"; cover.hidden = !cover.hidden; }
        else if (k.toLowerCase() === "w") { cover.style.background = "#fff"; cover.hidden = !cover.hidden; }
        else if (k.toLowerCase() === "p") { openPresenter(); }
        else if (k.toLowerCase() === "r") { toggleRecording(); }
        else if (k.toLowerCase() === "q") { toggleQ(); }
      }
      // a recording of this screen and the microphone, saved to the computer as a video when it stops
      var qbox = null, qtimer = null;
      function toggleQ() {
        if (qbox) { clearInterval(qtimer); qaViews = qaViews.filter(function (v) { return v !== qbox; }); qbox.remove(); qbox = null; return; }
        qbox = el("div", "dk-qa dk-qbox"); qbox.dataset.compact = "1"; over.appendChild(qbox); qaViews.push(qbox);
        qbox.addEventListener("click", function (ev) { ev.stopPropagation(); });
        refreshQA(); qtimer = setInterval(refreshQA, 3000);
      }
      var rec = null, recChunks = [], recStreams = [];
      function toggleRecording() {
        if (rec) { rec.stop(); return; }
        if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia || !window.MediaRecorder) { hint.textContent = "This browser cannot record the screen."; return; }
        navigator.mediaDevices.getDisplayMedia({ video: true, audio: true }).then(function (screen) {
          recStreams = [screen];
          var tracks = screen.getTracks();
          return (navigator.mediaDevices.getUserMedia ? navigator.mediaDevices.getUserMedia({ audio: true }).catch(function () { return null; }) : Promise.resolve(null)).then(function (mic) {
            if (mic) { recStreams.push(mic); tracks = tracks.concat(mic.getAudioTracks()); }
            var stream = new MediaStream(tracks), type = MediaRecorder.isTypeSupported("video/webm;codecs=vp9,opus") ? "video/webm;codecs=vp9,opus" : "video/webm";
            rec = new MediaRecorder(stream, { mimeType: type }); recChunks = [];
            rec.ondataavailable = function (ev) { if (ev.data && ev.data.size) { recChunks.push(ev.data); } };
            rec.onstop = function () {
              recStreams.forEach(function (x) { x.getTracks().forEach(function (t) { t.stop(); }); });
              var blob = new Blob(recChunks, { type: "video/webm" }); rec = null;
              download((document.title || "presentation").replace(/[^\w .-]/g, "") + ".webm", blob);
              hint.textContent = "Recording saved to your downloads.";
            };
            screen.getVideoTracks()[0].addEventListener("ended", function () { if (rec && rec.state !== "inactive") { rec.stop(); } });
            rec.start(1000); hint.textContent = "Recording. Press R to stop and save.";
          });
        }).catch(function () { hint.textContent = "Recording was not started."; });
      }
      function stop() {
        document.removeEventListener("keydown", key, true); window.removeEventListener("resize", onResize); clearInterval(ticker);
        if (rec && rec.state !== "inactive") { rec.stop(); }
        if (qbox) { toggleQ(); }
        if (pw && !pw.closed) { pw.close(); }
        if (document.fullscreenElement) { document.exitFullscreen().catch(function () {}); }
        over.remove(); draw();
      }
      over.addEventListener("click", function (e) { if (e.target.closest && e.target.closest(".dk-media-box")) { return; } if (link(e.target.closest && e.target.closest("[data-link]"))) { return; } step(1); });
      over.addEventListener("mousemove", function (e) { if (!laser.hidden) { laser.style.left = e.clientX + "px"; laser.style.top = e.clientY + "px"; } });
      document.addEventListener("keydown", key, true); window.addEventListener("resize", onResize);
      if (over.requestFullscreen) { over.requestFullscreen().catch(function () {}); }

      function fmt(ms) { var s = Math.floor(ms / 1000), h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60); s = s % 60; return (h ? h + ":" : "") + (h && m < 10 ? "0" : "") + m + ":" + (s < 10 ? "0" : "") + s; }
      function openPresenter() {
        if (pw && !pw.closed) { pw.focus(); return; }
        pw = window.open("", "hearth-presenter", "width=1100,height=720");
        if (!pw) { hint.textContent = "The browser blocked the presenter window. Allow pop-ups for Hearth."; return; }
        var d = pw.document; d.title = "Presenter view";
        Array.prototype.forEach.call(document.querySelectorAll('link[rel="stylesheet"],style'), function (n) { d.head.appendChild(d.importNode(n, true)); });
        d.body.className = "dk-presenter"; d.body.textContent = "";
        var left = d.createElement("div"), right = d.createElement("div"), cur = d.createElement("div"), nxt = d.createElement("div"), nt = d.createElement("div"), bar = d.createElement("div"), clock = d.createElement("span"), count = d.createElement("span");
        left.className = "dk-pv-left"; right.className = "dk-pv-right"; cur.className = "dk-pv-cur"; nxt.className = "dk-pv-next"; nt.className = "dk-pv-notes"; bar.className = "dk-pv-bar"; clock.className = "dk-pv-clock";
        function b(label, fn) { var x = d.createElement("button"); x.type = "button"; x.className = "ghost small"; x.textContent = label; x.addEventListener("click", fn); bar.appendChild(x); return x; }
        b("Previous", function () { step(-1); }); b("Next", function () { step(1); });
        var pb = b("Pause", function () { if (timerOn) { timerOn = false; pausedAt = Date.now(); pb.textContent = "Resume"; } else { timerOn = true; paused += Date.now() - pausedAt; pb.textContent = "Pause"; } });
        b("Reset timer", function () { t0 = Date.now(); paused = 0; pausedAt = Date.now(); });
        bar.appendChild(clock); bar.appendChild(count);
        left.appendChild(cur); left.appendChild(bar); right.appendChild(nxt); right.appendChild(nt); d.body.appendChild(left); d.body.appendChild(right);
        pnodes = { cur: cur, nxt: nxt, nt: nt, clock: clock, count: count, d: d };
        d.addEventListener("keydown", function (e) { key(e); });
        pw.addEventListener("beforeunload", function () { pnodes = null; });
        clearInterval(ticker);
        ticker = setInterval(function () { if (!pnodes || pw.closed) { return; } var elapsed = (timerOn ? Date.now() : pausedAt) - t0 - paused; pnodes.clock.textContent = "Time " + fmt(elapsed) + "   Clock " + new Date().toLocaleTimeString("en-GB", { timeZone: "America/New_York", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }); }, 500);
        renderPresenter();
      }
      function renderPresenter() {
        if (!pnodes || pw.closed) { return; }
        var s = deck.slides[i], n = deck.slides[i + 1], dd = pnodes.d;
        function sc(sl, wd) { var w = el("div", "dk-thumb"), k = wd / deck.w; w.style.width = wd + "px"; w.style.height = (deck.h * k) + "px"; var c = drawSlide(deck, sl); c.style.transform = "scale(" + k + ")"; c.style.transformOrigin = "0 0"; w.appendChild(c); return dd.importNode(w, true); }
        pnodes.cur.textContent = ""; pnodes.cur.appendChild(sc(s, 640));
        pnodes.nxt.textContent = ""; pnodes.nxt.appendChild(dd.createTextNode("Next")); pnodes.nxt.appendChild(n ? sc(n, 320) : dd.createTextNode(" End of the presentation"));
        pnodes.nt.textContent = s.notes || "No notes for this slide.";
        pnodes.count.textContent = "   Slide " + (i + 1) + " of " + deck.slides.length;
      }
      if (opts && opts.presenter) { openPresenter(); }
      show(0);
    }

    var lastPing = 0;
    function ping() { var n = Date.now(); if (n - lastPing > 700 && session) { lastPing = n; session.ping(); } }
    session = new C.Session(docId, { replay: true, keep: true, parse: D.parse, apply: D.apply, transform: D.transform, empty: function () { return false; }, diff: function () { return {}; } }, {
      opened: function (m) { deck = m; keepCopy(); draw(); },
      remote: function (m) { deck = m; keepCopy(); draw(); },
      peers: function (peers, me) {
        st.peers = peers; st.me = me; peersEl.textContent = "";
        peers.filter(function (p) { return p.id !== me; }).forEach(function (p) { var c = el("span", "collab-chip", p.name); c.style.borderColor = p.color; peersEl.appendChild(c); });
        draw();
      },
      presence: function () { return { cell: (slide() ? slide().id : "") + "|" + (st.ids[0] || "") }; },
      error: function (m) { st.status = m || "That change was not accepted."; draw(); },
      lost: function () { window.location.reload(); },
      // offline: edits are kept on this device (collab.js) and go to the server when the connection is back
      net: function (state, n) {
        // st.netOff is only the connection; st.offline stays the read-only copy of a deck that could not be opened at all
        var was = st.netOff; st.netOff = state === "offline";
        if (state === "offline") { st.offlineSeen = true; st.status = "Offline. " + (n ? n + " edit" + (n === 1 ? " is" : "s are") + " kept on this device and sync when you are back." : "Edits you make are kept on this device and sync when you are back."); }
        else if (st.offlineSeen && state === "syncing") { st.status = "Back online. Syncing " + n + " edit" + (n === 1 ? "" : "s") + "."; }
        else if (state === "syncing") { st.status = "Saving..."; }
        else if (st.offlineSeen && state === "online") { st.offlineSeen = false; st.status = "Back online. Everything is synced."; }
        else if (was || st.status === "Saving...") { st.status = "All changes saved"; setTimeout(function () { if (st.status === "All changes saved") { st.status = ""; draw(); } }, 2500); }
        draw();
      }
    });
    // the last copy seen is kept in the browser, so a deck still opens to read and present when the connection is gone
    var copyKey = "hearth.deck.copy." + docId, copyTimer;
    function keepCopy() {
      clearTimeout(copyTimer);
      copyTimer = setTimeout(function () {
        try { var raw = JSON.stringify({ at: Date.now(), deck: deck }); if (raw.length < 4 * 1024 * 1024) { window.localStorage.setItem(copyKey, raw); } } catch (x) { /* storage full or off */ }
      }, 1500);
    }
    session.start().then(draw).catch(function (e) {
      var saved = null;
      try { saved = JSON.parse(window.localStorage.getItem(copyKey) || "null"); } catch (x) { saved = null; }
      if (saved && saved.deck && saved.deck.slides) {
        deck = saved.deck; st.offline = true;
        st.status = "You are offline. Showing the copy saved " + new Date(saved.at).toLocaleString("en-GB", { timeZone: "America/New_York", hourCycle: "h23" }) + ". You can read and present it.";
      } else { st.status = "Could not open the deck: " + e.message; }
      draw();
    });
    draw();
    root.hearthDeckApi = { run: run, undo: undo, redo: redo, state: st, deck: function () { return deck; }, present: present };
  }

  // ---- the public viewer: a published deck, read only, one slide at a time, scaled to whatever frames it ----
  function initView(root) {
    if (root.dataset.on) { return; } root.dataset.on = "1";
    var embed = /[?&]embed=1/.test(window.location.search), deck = null, i = 0;
    root.style.cssText = "position:relative;width:100%;height:100%;overflow:hidden;background:#111";
    var stage = el("div"), bar = el("div", "dk-vbar"), prev = el("button", "ghost small", "Previous"), next = el("button", "ghost small", "Next"), count = el("span", "small"), full = el("button", "ghost small", "Full screen");
    [prev, next, full].forEach(function (b) { b.type = "button"; });
    prev.setAttribute("aria-label", "Previous slide"); next.setAttribute("aria-label", "Next slide");
    stage.style.cssText = "position:absolute;left:0;top:0;right:0;bottom:" + (embed ? "0" : "2.6rem") + ";display:flex;align-items:center;justify-content:center";
    bar.style.cssText = "position:absolute;left:0;right:0;bottom:0;height:2.6rem;display:" + (embed ? "none" : "flex") + ";gap:.6rem;align-items:center;justify-content:center;background:#1b1b1f";
    bar.appendChild(prev); bar.appendChild(count); bar.appendChild(next); bar.appendChild(full); root.appendChild(stage); root.appendChild(bar);
    function paint() {
      if (!deck) { return; }
      var w = stage.clientWidth, h = stage.clientHeight, k = Math.min(w / deck.w, h / deck.h) || 1;
      stage.textContent = "";
      var wrap = el("div"); wrap.style.cssText = "width:" + deck.w * k + "px;height:" + deck.h * k + "px;position:relative;overflow:hidden";
      var sl = drawSlide(deck, deck.slides[i], true); sl.style.transform = "scale(" + k + ")"; sl.style.transformOrigin = "0 0"; wrap.appendChild(sl); stage.appendChild(wrap);
      count.textContent = "Slide " + (i + 1) + " of " + deck.slides.length; prev.disabled = i === 0; next.disabled = i >= deck.slides.length - 1;
    }
    function go(d) { var n = i + d; if (n >= 0 && n < deck.slides.length) { i = n; paint(); } }
    prev.addEventListener("click", function () { go(-1); }); next.addEventListener("click", function () { go(1); });
    full.addEventListener("click", function () { if (document.fullscreenElement) { document.exitFullscreen(); } else if (root.requestFullscreen) { root.requestFullscreen(); } });
    stage.addEventListener("click", function (e) { if (!e.target.closest("[data-link]")) { go(1); } });
    document.addEventListener("keydown", function (e) {
      if (!deck) { return; }
      if (e.key === "ArrowRight" || e.key === " " || e.key === "PageDown" || e.key === "ArrowDown") { e.preventDefault(); go(1); }
      else if (e.key === "ArrowLeft" || e.key === "PageUp" || e.key === "ArrowUp") { e.preventDefault(); go(-1); }
      else if (e.key === "Home") { i = 0; paint(); } else if (e.key === "End") { i = deck.slides.length - 1; paint(); }
    });
    window.addEventListener("resize", paint);
    fetch(root.dataset.src, { credentials: "omit" }).then(function (r) { if (!r.ok) { throw new Error("gone"); } return r.text(); }).then(function (t) {
      deck = D.parse(t); (deck.slides || []).forEach(function (sl) { sl.els = sl.els || []; }); if (!deck.slides.length) { throw new Error("empty"); }
      var m = /#(\d+)$/.exec(window.location.hash); if (m && +m[1] >= 1 && +m[1] <= deck.slides.length) { i = +m[1] - 1; }
      paint();
    }).catch(function () { stage.textContent = "This presentation is not published any more."; stage.style.color = "#fff"; });
  }

  function scan() { var root = document.querySelector("[data-deck]"); if (root) { init(root); } var v = document.querySelector("[data-deckview]"); if (v) { initView(v); } }
  document.addEventListener("hearth:load", scan);
  window.addEventListener("load", scan);
  scan();
})();
