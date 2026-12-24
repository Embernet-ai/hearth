/* Hearth input tools: type the scripts of Hearth's 13 languages on an English keyboard. Everything runs here in the page, with no outside service.
   HearthInput.convert(lang, typed) turns what has been typed since the last space or punctuation mark into the script; HearthInput.candidates
   (Chinese) lists the characters for a pinyin syllable. The page layers in sheetsui.js and the editor attach this to the keys. Held to its tests by
   editor/test/inputtools.mjs. The Chinese table is built from the Unicode Han database by tools/gen-pinyin.py (Unicode License). */
(function () {
  "use strict";
  var LANGS = [
    { code: "es", name: "Spanish", native: "Español", sample: "n~ \u2192 ñ, a' \u2192 á" },
    { code: "fr", name: "French", native: "Français", sample: "e' \u2192 é, c, \u2192 ç" },
    { code: "it", name: "Italian", native: "Italiano", sample: "a` \u2192 à, e' \u2192 é" },
    { code: "de", name: "German", native: "Deutsch", sample: "a\" \u2192 ä, s^ \u2192 ß" },
    { code: "nb", name: "Norwegian", native: "Norsk bokmål", sample: "aa \u2192 å, o/ \u2192 ø" },
    { code: "bg", name: "Bulgarian", native: "Български", sample: "zdravej \u2192 здравей" },
    { code: "el", name: "Greek", native: "Ελληνικά", sample: "kalhmera \u2192 καλημερα" },
    { code: "ko", name: "Korean", native: "한국어", sample: "gksrmf \u2192 한글" },
    { code: "ja", name: "Japanese", native: "日本語", sample: "konnichiha \u2192 こんにちは" },
    { code: "vi", name: "Vietnamese", native: "Tiếng Việt", sample: "vieejt \u2192 việt" },
    { code: "hi", name: "Hindi", native: "हिन्दी", sample: "namaste \u2192 नमस्ते" },
    { code: "zh-Hans", name: "Chinese (Simplified)", native: "简体中文", sample: "nihao \u2192 你好" },
    { code: "ar", name: "Arabic", native: "العربية", sample: "marhaba \u2192 مرحبا" }
  ];

  // ---- the Latin languages: a letter, then a mark key, gives the accented letter ----
  var MARKS = {
    "'": { a: "á", e: "é", i: "í", o: "ó", u: "ú", y: "ý", A: "Á", E: "É", I: "Í", O: "Ó", U: "Ú", Y: "Ý" },
    "`": { a: "à", e: "è", i: "ì", o: "ò", u: "ù", A: "À", E: "È", I: "Ì", O: "Ò", U: "Ù" },
    "^": { a: "â", e: "ê", i: "î", o: "ô", u: "û", s: "ß", A: "Â", E: "Ê", I: "Î", O: "Ô", U: "Û" },
    "\"": { a: "ä", e: "ë", i: "ï", o: "ö", u: "ü", y: "ÿ", A: "Ä", E: "Ë", I: "Ï", O: "Ö", U: "Ü" },
    "~": { n: "ñ", a: "ã", o: "õ", N: "Ñ", A: "Ã", O: "Õ" },
    ",": { c: "ç", C: "Ç" },
    "/": { o: "ø", O: "Ø" }
  };
  var LATIN = {
    es: { marks: "'~\"", extra: { "?": "¿", "!": "¡" } },
    fr: { marks: "'`^\",", extra: {} },
    it: { marks: "'`", extra: {} },
    de: { marks: "\"^", extra: {} },
    nb: { marks: "/", extra: {}, pairs: { aa: "å", AA: "Å", Aa: "Å", ae: "æ", AE: "Æ", Ae: "Æ" } }
  };
  function latin(lang, s) {
    var L = LATIN[lang], out = "", i, c, m;
    for (i = 0; i < s.length; i++) {
      c = s[i]; m = MARKS[c];
      if (m && L.marks.indexOf(c) >= 0 && out.length && m[out[out.length - 1]] && !/[\u00c0-\u024f]/.test(out[out.length - 1])) { out = out.slice(0, -1) + m[out[out.length - 1]]; continue; }
      if (L.pairs && out.length && L.pairs[out[out.length - 1] + c]) { out = out.slice(0, -1) + L.pairs[out[out.length - 1] + c]; continue; }
      out += c;
    }
    return out;
  }

  // ---- Bulgarian and Greek: letter for letter by sound ----
  function alpha(table, s, finalSigma) {
    var keys = Object.keys(table).sort(function (a, b) { return b.length - a.length; }), out = "", i = 0, k, j, hit, up;
    while (i < s.length) {
      hit = null;
      for (j = 0; j < keys.length; j++) { k = keys[j]; if (s.substr(i, k.length).toLowerCase() === k) { hit = k; break; } }
      if (!hit) { out += s[i]; i++; continue; }
      up = s[i] !== s[i].toLowerCase();
      var r = table[hit];
      if (up) { r = r.charAt(0).toUpperCase() + r.slice(1); }
      out += r; i += hit.length;
    }
    if (finalSigma) { out = out.replace(/σ$/, "ς").replace(/σ(?=[^\u0370-\u03ff])/g, "ς"); }
    return out;
  }
  var BG = { sht: "щ", zh: "ж", ch: "ч", sh: "ш", yu: "ю", ya: "я", ts: "ц", a: "а", b: "б", v: "в", w: "в", g: "г", d: "д", e: "е", z: "з", i: "и", j: "й", k: "к", l: "л", m: "м", n: "н", o: "о", p: "п", r: "р", s: "с", t: "т", u: "у", f: "ф", h: "х", c: "ц", y: "ъ", q: "я", x: "ь" };
  var EL = { th: "θ", ch: "χ", ps: "ψ", ou: "ου", ai: "αι", ei: "ει", oi: "οι", a: "α", b: "β", v: "β", g: "γ", d: "δ", e: "ε", z: "ζ", h: "η", i: "ι", k: "κ", l: "λ", m: "μ", n: "ν", x: "ξ", o: "ο", p: "π", r: "ρ", s: "σ", t: "τ", y: "υ", u: "υ", f: "φ", w: "ω", c: "κ", j: "ι", q: "κ" };
  var TONOS = { α: "ά", ε: "έ", η: "ή", ι: "ί", ο: "ό", υ: "ύ", ω: "ώ", Α: "Ά", Ε: "Έ", Η: "Ή", Ι: "Ί", Ο: "Ό", Υ: "Ύ", Ω: "Ώ" };
  function greek(s) {
    var out = alpha(EL, s.replace(/'/g, "\u0001"), false);
    out = out.replace(/(.)\u0001/g, function (m, c) { return TONOS[c] || c + "'"; }).replace(/\u0001/g, "'");
    return out.replace(/σ(?![\u0370-\u03ff])/g, "ς");
  }

  // ---- Japanese: romaji to kana; capital letters give katakana ----
  var KA = {
    a: "あ", i: "い", u: "う", e: "え", o: "お", ka: "か", ki: "き", ku: "く", ke: "け", ko: "こ", sa: "さ", shi: "し", si: "し", su: "す", se: "せ", so: "そ",
    ta: "た", chi: "ち", ti: "ち", tsu: "つ", tu: "つ", te: "て", to: "と", na: "な", ni: "に", nu: "ぬ", ne: "ね", no: "の", ha: "は", hi: "ひ", fu: "ふ", hu: "ふ", he: "へ", ho: "ほ",
    ma: "ま", mi: "み", mu: "む", me: "め", mo: "も", ya: "や", yu: "ゆ", yo: "よ", ra: "ら", ri: "り", ru: "る", re: "れ", ro: "ろ", wa: "わ", wo: "を", wi: "ゐ", we: "ゑ",
    ga: "が", gi: "ぎ", gu: "ぐ", ge: "げ", go: "ご", za: "ざ", ji: "じ", zi: "じ", zu: "ず", ze: "ぜ", zo: "ぞ", da: "だ", di: "ぢ", du: "づ", de: "で", "do": "ど",
    ba: "ば", bi: "び", bu: "ぶ", be: "べ", bo: "ぼ", pa: "ぱ", pi: "ぴ", pu: "ぷ", pe: "ぺ", po: "ぽ", va: "ゔぁ", vu: "ゔ",
    kya: "きゃ", kyu: "きゅ", kyo: "きょ", sha: "しゃ", shu: "しゅ", sho: "しょ", sya: "しゃ", syu: "しゅ", syo: "しょ", cha: "ちゃ", chu: "ちゅ", cho: "ちょ", tya: "ちゃ", tyu: "ちゅ", tyo: "ちょ",
    nya: "にゃ", nyu: "にゅ", nyo: "にょ", hya: "ひゃ", hyu: "ひゅ", hyo: "ひょ", mya: "みゃ", myu: "みゅ", myo: "みょ", rya: "りゃ", ryu: "りゅ", ryo: "りょ",
    gya: "ぎゃ", gyu: "ぎゅ", gyo: "ぎょ", ja: "じゃ", ju: "じゅ", jo: "じょ", jya: "じゃ", jyu: "じゅ", jyo: "じょ", zya: "じゃ", zyu: "じゅ", zyo: "じょ",
    bya: "びゃ", byu: "びゅ", byo: "びょ", pya: "ぴゃ", pyu: "ぴゅ", pyo: "ぴょ", fa: "ふぁ", fi: "ふぃ", fe: "ふぇ", fo: "ふぉ", tsa: "つぁ", che: "ちぇ", she: "しぇ", je: "じぇ",
    xa: "ぁ", xi: "ぃ", xu: "ぅ", xe: "ぇ", xo: "ぉ", la: "ぁ", li: "ぃ", lu: "ぅ", le: "ぇ", lo: "ぉ", xya: "ゃ", xyu: "ゅ", xyo: "ょ", lya: "ゃ", lyu: "ゅ", lyo: "ょ", xtu: "っ", ltu: "っ", xtsu: "っ", ltsu: "っ", xwa: "ゎ",
    "-": "ー", "n'": "ん"
  };
  var KAKEYS = Object.keys(KA).sort(function (a, b) { return b.length - a.length; });
  function kata(h) { return h.replace(/[\u3041-\u3096]/g, function (c) { return String.fromCharCode(c.charCodeAt(0) + 0x60); }); }
  function japanese(s) {
    var out = "", i = 0, j, k, rest, low, hit, upper;
    while (i < s.length) {
      low = s.slice(i).toLowerCase(); upper = s[i] !== s[i].toLowerCase() || (/[A-Z]/.test(s[i]));
      hit = null;
      for (j = 0; j < KAKEYS.length; j++) { k = KAKEYS[j]; if (low.indexOf(k) === 0) { hit = k; break; } }
      if (hit) { var kana = KA[hit]; out += /[A-Z]/.test(s[i]) ? kata(kana) : kana; i += hit.length; continue; }
      var c = low[0], nx = low[1];
      if (c === "n" && nx && !/[aiueoy]/.test(nx) && nx !== "'") {
        // "nn" before a vowel is ん and then the n of the next syllable; at the end or before a consonant it is one ん
        var both = nx === "n" && (!low[2] || !/[aiueoy]/.test(low[2]));
        out += /[A-Z]/.test(s[i]) ? "ン" : "ん"; i += both ? 2 : 1; continue;
      }
      if (nx && c === nx && /[bcdfghjklmpqrstvwxyz]/.test(c)) { out += /[A-Z]/.test(s[i]) ? "ッ" : "っ"; i++; continue; }
      out += s[i]; i++;
    }
    return out;
  }

  // ---- Hindi: Latin to Devanagari (the common ITRANS habits); a consonant carries its own "a" until a vowel or the next consonant says otherwise ----
  var HI_V = { aa: ["आ", "ा"], ai: ["ऐ", "ै"], au: ["औ", "ौ"], ee: ["ई", "ी"], ii: ["ई", "ी"], oo: ["ऊ", "ू"], uu: ["ऊ", "ू"], ri: ["ऋ", "ृ"], A: ["आ", "ा"], I: ["ई", "ी"], U: ["ऊ", "ू"], a: ["अ", ""], i: ["इ", "ि"], u: ["उ", "ु"], e: ["ए", "े"], o: ["ओ", "ो"] };
  var HI_C = { ksh: "क्ष", chh: "छ", gya: null, jn: "ज्ञ", tr: "त्र", kh: "ख", gh: "घ", ch: "च", jh: "झ", Th: "ठ", Dh: "ढ", th: "थ", dh: "ध", ph: "फ", bh: "भ", sh: "श", Sh: "ष", Ch: "छ", k: "क", g: "ग", c: "च", j: "ज", T: "ट", D: "ड", N: "ण", t: "त", d: "द", n: "न", p: "प", b: "ब", m: "म", y: "य", r: "र", l: "ल", v: "व", w: "व", s: "स", h: "ह", q: "क", f: "फ", z: "ज", x: "क्स" };
  var HI_X = { M: "ं", ".N": "ँ", H: "ः", ".": "।", "..": "॥" };
  var HI_KEYS = []; (function () { var k; for (k in HI_V) { HI_KEYS.push([k, "v"]); } for (k in HI_C) { if (HI_C[k] !== null) { HI_KEYS.push([k, "c"]); } } for (k in HI_X) { HI_KEYS.push([k, "x"]); } HI_KEYS.sort(function (a, b) { return b[0].length - a[0].length; }); })();
  function hindi(s) {
    var out = "", i = 0, pend = false, j, hit, kind, key;
    while (i < s.length) {
      hit = null;
      for (j = 0; j < HI_KEYS.length; j++) { if (s.substr(i, HI_KEYS[j][0].length) === HI_KEYS[j][0]) { hit = HI_KEYS[j]; break; } }
      if (!hit && /[A-Z]/.test(s[i])) { /* a capital with no capital table entry is read as its lower case */
        var low = s[i].toLowerCase();
        for (j = 0; j < HI_KEYS.length; j++) { if (low === HI_KEYS[j][0] || s.substr(i, HI_KEYS[j][0].length).toLowerCase() === HI_KEYS[j][0]) { hit = HI_KEYS[j]; break; } }
      }
      if (!hit) { out += s[i]; pend = false; i++; continue; }
      key = s.substr(i, hit[0].length); kind = hit[1];
      if (kind === "c") {
        key = HI_C[hit[0]] ? hit[0] : key.toLowerCase();
        if (pend) { out += "\u094d"; }
        out += HI_C[key]; pend = true;
        if (HI_C[key].indexOf("\u094d") > 0 && HI_C[key].length > 1) { pend = true; }
      } else if (kind === "v") {
        var vv = HI_V[hit[0]] || HI_V[key.toLowerCase()];
        if (pend) { out += vv[1]; pend = false; } else { out += vv[0]; }
      } else { out += HI_X[hit[0]]; pend = false; }
      i += hit[0].length;
    }
    return out;
  }

  // ---- Arabic: by sound, short vowels left out inside a word as written Arabic does ----
  var AR_C = { sh: "ش", kh: "خ", gh: "غ", th: "ث", dh: "ذ", b: "ب", t: "ت", j: "ج", H: "ح", d: "د", r: "ر", z: "ز", s: "س", S: "ص", D: "ض", T: "ط", Z: "ظ", "2": "ء", "3": "ع", "5": "خ", "6": "ط", "7": "ح", "8": "غ", "9": "ق", f: "ف", q: "ق", k: "ك", l: "ل", m: "م", n: "ن", h: "ه", w: "و", y: "ي", "'": "ء", p: "ب", v: "ف", g: "غ", c: "ك", x: "كس" };
  var AR_KEYS = Object.keys(AR_C).sort(function (a, b) { return b.length - a.length; });
  function arabic(s) {
    var out = "", i = 0, j, hit, c, n2, atStart, atEnd, rest;
    while (i < s.length) {
      c = s[i]; rest = s.slice(i);
      atStart = out === "" || !/[\u0600-\u06ff]/.test(out[out.length - 1]);
      if (/^[aA]{2}/.test(rest)) { out += atStart ? "آ" : "ا"; i += 2; continue; }
      if (/^(ee|ii|EE|II)/.test(rest)) { out += "ي"; i += 2; continue; }
      if (/^(oo|uu|OO|UU)/.test(rest)) { out += "و"; i += 2; continue; }
      if (/^[aeiouAEIOU]/.test(c)) {
        atEnd = i + 1 >= s.length || !/[a-zA-Z0-9']/.test(s[i + 1]);
        var low = c.toLowerCase();
        if (atStart) { out += low === "a" ? "ا" : low === "i" || low === "e" ? "إ" : "أ"; }
        else if (atEnd && s.length > 2) { out += low === "a" ? "ا" : low === "i" || low === "e" ? "ي" : "و"; }
        i++; continue;
      }
      hit = null;
      for (j = 0; j < AR_KEYS.length; j++) { if (s.substr(i, AR_KEYS[j].length) === AR_KEYS[j]) { hit = AR_KEYS[j]; break; } }
      if (!hit) { var lk = s.substr(i, 2).toLowerCase(); for (j = 0; j < AR_KEYS.length; j++) { if (AR_KEYS[j].length === 2 && lk === AR_KEYS[j]) { hit = AR_KEYS[j]; break; } } }
      if (!hit) { var l1 = c.toLowerCase(); if (AR_C[l1]) { hit = l1; } }
      if (hit) { out += AR_C[hit]; i += hit.length; continue; }
      out += c; i++;
    }
    return out.replace(/\?/g, "؟").replace(/,/g, "،");
  }

  // ---- Korean: the two-set keyboard (each key a jamo), joined into syllables as you type ----
  var KO_KEY = { q: "ㅂ", w: "ㅈ", e: "ㄷ", r: "ㄱ", t: "ㅅ", y: "ㅛ", u: "ㅕ", i: "ㅑ", o: "ㅐ", p: "ㅔ", a: "ㅁ", s: "ㄴ", d: "ㅇ", f: "ㄹ", g: "ㅎ", h: "ㅗ", j: "ㅓ", k: "ㅏ", l: "ㅣ", z: "ㅋ", x: "ㅌ", c: "ㅊ", v: "ㅍ", b: "ㅠ", n: "ㅜ", m: "ㅡ", Q: "ㅃ", W: "ㅉ", E: "ㄸ", R: "ㄲ", T: "ㅆ", O: "ㅒ", P: "ㅖ" };
  var CHO = "ㄱㄲㄴㄷㄸㄹㅁㅂㅃㅅㅆㅇㅈㅉㅊㅋㅌㅍㅎ", JUNG = "ㅏㅐㅑㅒㅓㅔㅕㅖㅗㅘㅙㅚㅛㅜㅝㅞㅟㅠㅡㅢㅣ", JONG = ["", "ㄱ", "ㄲ", "ㄳ", "ㄴ", "ㄵ", "ㄶ", "ㄷ", "ㄹ", "ㄺ", "ㄻ", "ㄼ", "ㄽ", "ㄾ", "ㄿ", "ㅀ", "ㅁ", "ㅂ", "ㅄ", "ㅅ", "ㅆ", "ㅇ", "ㅈ", "ㅊ", "ㅋ", "ㅌ", "ㅍ", "ㅎ"];
  var VCOMBO = { "ㅗㅏ": "ㅘ", "ㅗㅐ": "ㅙ", "ㅗㅣ": "ㅚ", "ㅜㅓ": "ㅝ", "ㅜㅔ": "ㅞ", "ㅜㅣ": "ㅟ", "ㅡㅣ": "ㅢ" };
  var JCOMBO = { "ㄱㅅ": "ㄳ", "ㄴㅈ": "ㄵ", "ㄴㅎ": "ㄶ", "ㄹㄱ": "ㄺ", "ㄹㅁ": "ㄻ", "ㄹㅂ": "ㄼ", "ㄹㅅ": "ㄽ", "ㄹㅌ": "ㄾ", "ㄹㅍ": "ㄿ", "ㄹㅎ": "ㅀ", "ㅂㅅ": "ㅄ" };
  var JSPLIT = {}; Object.keys(JCOMBO).forEach(function (k) { JSPLIT[JCOMBO[k]] = k; });
  function isV(j) { return JUNG.indexOf(j) >= 0; }
  function syl(c, v, f) { return String.fromCharCode(0xac00 + (CHO.indexOf(c) * 21 + JUNG.indexOf(v)) * 28 + (f ? JONG.indexOf(f) : 0)); }
  function korean(s) {
    var out = "", cho = "", jung = "", jong = "", i, j, ch;
    function flush() { if (cho && jung) { out += syl(cho, jung, jong); } else { out += cho + jung + jong; } cho = jung = jong = ""; }
    for (i = 0; i < s.length; i++) {
      j = KO_KEY[s[i]] || KO_KEY[s[i].toLowerCase()];
      if (!j) { flush(); out += s[i]; continue; }
      if (isV(j)) {
        if (!cho && !jung) { jung = j; continue; }
        if (cho && !jung) { jung = j; continue; }
        if (jung && !jong) { if (VCOMBO[jung + j]) { jung = VCOMBO[jung + j]; } else { flush(); jung = j; } continue; }
        // a final consonant moves to the next syllable as its first letter
        var mv = jong; if (JSPLIT[jong]) { mv = JSPLIT[jong][1]; jong = JSPLIT[jong][0]; } else { jong = ""; }
        flush(); cho = mv; jung = j; continue;
      }
      if (!cho && !jung) { cho = j; continue; }
      if (cho && !jung) { flush(); cho = j; continue; }
      if (!jong) { if (JONG.indexOf(j) > 0) { jong = j; } else { flush(); cho = j; } continue; }
      if (JCOMBO[jong + j]) { jong = JCOMBO[jong + j]; continue; }
      flush(); cho = j;
    }
    flush();
    return out;
  }

  // ---- Vietnamese: Telex ----
  var VOW = "aăâeêioôơuưy", TONES = { s: 1, f: 2, r: 3, x: 4, j: 5 };
  var TONEMAP = { a: "aáàảãạ", "ă": "ăắằẳẵặ", "â": "âấầẩẫậ", e: "eéèẻẽẹ", "ê": "êếềểễệ", i: "iíìỉĩị", o: "oóòỏõọ", "ô": "ôốồổỗộ", "ơ": "ơớờởỡợ", u: "uúùủũụ", "ư": "ưứừửữự", y: "yýỳỷỹỵ" };
  function baseOf(c) { var k, i; for (k in TONEMAP) { i = TONEMAP[k].indexOf(c); if (i >= 0) { return [k, i]; } } return null; }
  function viSyllable(w) {
    var ch = [], tone = 0, i, c, lc, up, last, b, prev;
    for (i = 0; i < w.length; i++) {
      c = w[i]; lc = c.toLowerCase(); up = c !== lc; last = ch.length ? ch[ch.length - 1] : null;
      var lastLow = last ? last.c : "", lb = last ? baseOf(lastLow) : null;
      if (lc === "d" && last && last.c === "d") { last.c = "đ"; continue; }
      if (lc === "a" && lb && lb[0] === "a" && !lb[1]) { last.c = "â"; continue; }
      if (lc === "e" && lb && lb[0] === "e" && !lb[1]) { last.c = "ê"; continue; }
      if (lc === "o" && lb && lb[0] === "o" && !lb[1]) { last.c = "ô"; continue; }
      if (lc === "w") {
        var t = null, q;
        for (q = ch.length - 1; q >= 0 && q >= ch.length - 3; q--) { var bq = baseOf(ch[q].c); if (bq && (bq[0] === "a" || bq[0] === "o" || bq[0] === "u")) { t = q; break; } if (!bq) { break; } }
        if (t !== null) { var bt = baseOf(ch[t].c)[0]; ch[t].c = bt === "a" ? "ă" : bt === "o" ? "ơ" : "ư"; continue; }
        if (!ch.length || !/[aăâeêioôơuưy]/.test(ch[ch.length - 1].c)) { ch.push({ c: "ư", up: up }); continue; }
      }
      if (lc === "z") { tone = 0; continue; }
      if (TONES[lc] && ch.some(function (x) { return baseOf(x.c); })) { tone = TONES[lc]; continue; }
      ch.push({ c: lc, up: up });
    }
    // the tone sits on the vowel the spelling rules pick
    if (tone) {
      var idx = [], k;
      ch.forEach(function (x, n) { if (baseOf(x.c) && !(x.c === "u" && n && ch[n - 1].c === "q") && !(x.c === "i" && n === 1 && ch[0].c === "g" && ch.length > 2 && baseOf(ch[2].c))) { idx.push(n); } });
      var runs = [], run = [];
      idx.forEach(function (n) { if (run.length && n !== run[run.length - 1] + 1) { runs.push(run); run = []; } run.push(n); }); if (run.length) { runs.push(run); }
      var r = runs[0] || [], at;
      var accent = r.filter(function (n) { return /[ăâêôơư]/.test(ch[n].c); });
      var finalC = r.length && r[r.length - 1] < ch.length - 1;
      if (accent.length) { at = accent.length > 1 ? accent[accent.length - 1] : accent[0]; if (/ê|ơ/.test(ch[r[r.length - 1]].c) && accent.length > 1) { at = r[r.length - 1]; } }
      else if (r.length === 1) { at = r[0]; }
      else if (r.length === 2) { var pair = ch[r[0]].c + ch[r[1]].c; at = finalC ? r[1] : r[0]; }
      else if (r.length >= 3) { at = r[1]; }
      if (at !== undefined) { var bb = baseOf(ch[at].c); ch[at].c = TONEMAP[bb[0]][tone]; }
    }
    return ch.map(function (x) { return x.up ? x.c.toUpperCase() : x.c; }).join("");
  }
  function vietnamese(s) { return viSyllable(s); }

  // ---- Chinese: pinyin to characters, picked from a list ----
  var PINYIN = {
a:"啊阿吖腌锕",
ai:"爱哎挨碍哀矮癌埃蔼隘叆唉嗌嗳嫒暧欸毐瑷皑砹艾锿霭",
an:"安按岸暗案俺氨鹌黯唵垵埯庵桉犴盦胺谙铵鞍𩽾",
ang:"昂卬盎肮",
ao:"傲袄凹熬嗷坳奡奥媪岙嶅廒懊拗敖澳獒璈翱聱薁螯遨鏊鏖隩骜鳌",
ba:"把吧罢八爸巴拔扒霸叭坝笆妭岜捌朳灞疤粑羓耙胈芭菝蚆跋钯靶魃鲃鲅",
bai:"百白摆败伯拜柏掰佰捭稗",
ban:"办半般板班搬伴版拌瓣扮扳颁坂攽斑昄柈湴瘢癍绊钣阪靽𨭉",
bang:"帮膀棒绑傍榜磅邦梆塝搒浜玤蒡蚌谤镑𠳐",
bao:"报保包抱宝剥爆炮暴胞饱薄堡瀑豹雹刨孢曝枹煲苞葆褒褓趵鲍鸨龅",
bei:"被备北背倍悲杯辈碑臂贝呗卑狈孛悖惫棓椑焙琲碚糒蓓褙邶鐾钡鞁鞴鹎𬇙",
ben:"本奔笨倴坌栟犇畚苯贲锛",
beng:"甭蹦崩绷泵嘣琫甏祊蚌迸镚",
bi:"比必笔鼻避秘壁毕闭逼辟臂彼蔽币碧泌毙鄙痹佖俾匕吡咇哔坒妣婢嬖庇庳弊弼愎敝毖沘滗濞狴珌璧畀皕秕筚箅篦舭芘苾荜荸萆蓖薜裨襞觱诐赑跸邲铋陛馝髀鲾",
bian:"边变便遍编辩扁辫辨鞭匾蝙卞弁忭抃昪汴煸砭碥笾苄萹褊贬鳊𨚕",
biao:"表标俵儦婊幖彪摽杓瀌熛瘭脿膘藨裱镖镳飑飙骉骠鳔",
bie:"别憋瘪癿蹩鳖",
bin:"滨宾傧彬摈斌槟殡濒玢缤膑豳邠镔髌鬓",
bing:"并病兵冰饼丙柄屏摒昺槟炳禀秉蛃邴",
bo:"玻剥播伯博波薄脖拨勃膊搏泊驳卜柏簸舶跛亳僰哱啵嶓帛擘桲檗欂浡渤砵礴箔艴菠蕃袯踣钵钹铂镈饽馞鲌鹁𬭛",
bu:"不部步布补捕怖卜堡哺埠卟埔埗晡瓿簿蔀逋醭钚𬷕",
ca:"擦嚓",
cai:"才材采菜财彩猜踩裁偲睬蔡",
can:"参残蚕惨餐灿惭䅟璨粲骖黪",
cang:"藏舱苍仓伧沧鸧",
cao:"草操槽糙嘈曹漕艚螬𥕢",
ce:"策测侧册厕恻",
cen:"参岑涔",
ceng:"层曾蹭噌嶒",
cha:"查察差茶插诧刹侘叉喳嚓垞姹岔嵖搽杈槎檫汊猹碴茬衩蹅锸镲馇𥻗",
chai:"差柴拆豺侪瘥茝虿钗",
chan:"产单颤蝉缠铲搀阐馋儳冁刬啴婵孱巉廛忏掺旵梴浐潺澶瀍禅羼蒇蟾襜觇谄谗躔辿镡镵韂骣𬊤",
chang:"长常场厂唱肠倡尝敞畅偿伥娼嫦徜怅惝昌昶氅猖苌菖阊鬯鲳鲿𬬮",
chao:"朝超潮吵抄嘲巢钞炒弨怊晁焯绰耖",
che:"车彻尺撤扯㬚坼掣澈砗",
chen:"沉称晨趁尘衬陈臣忱嗔宸抻梣棽榇煁琛疢瞋碜谌谶辰郴龀𬘭",
cheng:"成程城称承乘盛诚呈撑铛惩秤丞偁埕塍宬庱憕晟枨柽橙澂澄牚珵珹琤瞠蛏裎赪逞酲铖骋",
chi:"吃持尺迟翅齿池耻哧斥驰赤蚩匙侈傺叱啻嗤墀媸弛彳摛敕漦炽瓻痓痴瘛眵笞篪胣茌螭褫豉踟饬魑鸱𫄨",
chong:"种重虫冲充涌崇憧㳘宠忡摏漴珫翀舂艟茺铳",
chou:"抽臭仇愁瞅丑绸踌酬稠侴俦帱惆杻椆犨畴瘳筹雠",
chu:"出处除初础楚触厨储躇锄畜矗䝙䢺亍俶刍怵憷搐摴斶杵楮樗橱滁濋琡绌蜍褚蹰雏黜𬺓",
chuai:"揣啜搋踹",
chuan:"船传穿串喘川椽氚舛遄钏",
chuang:"创床窗闯噇幢怆疮",
chui:"吹垂捶锤炊倕圌棰槌陲",
chun:"春纯唇鹑淳䲠堾椿瑃莼蝽蠢醇𬭚",
chuo:"啜惙戳绰踔辍逴龊",
ci:"次此差刺磁词瓷伺辞雌慈佽兹呲泚玼疵祠糍茈茨莿赐跐鹚𫚖",
cong:"从匆聪丛囱葱悰枞淙熜琮璁苁骢",
cou:"凑腠辏",
cu:"粗促醋簇卒徂殂猝蔟蹙蹴",
cuan:"窜攒撺汆爨篡蹿镩",
cui:"脆摧催粹啐崔悴榱毳淬漼璀瘁缞翠萃",
cun:"村存寸忖皴邨",
cuo:"错措挫搓厝嵯撮棤瑳痤矬磋脞莝蹉锉鹾",
da:"大打达答搭瘩耷哒嗒垯妲怛沓溚炟笪荙褡跶靼鞑鿎𨱏𫟼",
dai:"大代带待袋戴呆逮傣叇呔垈埭岱怠歹殆玳绐贷轪迨骀黛",
dan:"但石单弹担蛋淡胆诞旦耽丹氮亶儋啖惮憺掸殚澹疍疸瘅眈箪聃膻萏赕郸𫢸𬘘",
dang:"党当挡荡档铛凼垱宕珰砀筜菪裆谠𣗋𬍡",
dao:"到道导倒刀岛稻盗捣悼蹈叨帱忉捯氘祷纛舠鱽",
de:"的地得德嘚锝",
dei:"得嘚",
den:"扽",
deng:"等灯登凳瞪蹬噔嶝戥澄璒磴邓镫",
di:"的地第提敌底低帝弟抵滴递堤涤嘀缔笛䃅䗖坻娣媂嫡杕柢棣氐狄玓睇砥碲禘籴羝翟茋荻菂蒂觌诋谛踶蹢迪邸镝鞮骶髢𤧛𬱖",
dia:"嗲",
dian:"点电店典颠殿淀甸奠垫佃惦踮坫巅扂掂滇玷琔癜癫碘簟钿阽靛",
diao:"掉调钓吊雕叼凋刁汈碉窎貂铞铫鲷",
die:"爹跌叠蝶碟喋垤堞昳楪牒瓞绖耋谍蹀迭鲽𫶇",
ding:"定顶订盯钉叮丁锭仃啶玎町疔碇耵腚萣酊鼎",
diu:"丢铥",
dong:"动东懂冬洞冻侗咚垌岽峒恫栋氡硐胨胴董鸫𬟽",
dou:"都斗读豆抖逗兜陡蚪痘窦篼蔸钭",
du:"都度读独毒渡肚堵督镀杜赌厾嘟妒椟渎牍犊睹笃芏蠹阇髑黩𬭊",
duan:"断段短端锻缎塅椴煅瑖簖耑",
dui:"对队堆兑怼碓祋",
dun:"盾顿吨蹲墩囤惇敦沌炖盹砘礅趸蹾遁钝镦",
duo:"多度夺躲朵踱哆驮跺㙍亸剁剟咄哚垛埵堕惰掇舵裰铎饳",
e:"阿饿恶额哦鹅呃愕鳄俄峨蛾厄噩垩堨姶娥婀屙崿扼欸涐腭苊莪萼讹谔轭遏鄂锇锷颚鹗𥔲𫫇",
en:"恩摁蒽",
er:"而儿二耳尔咡洱珥耏贰迩铒陑饵鲕鸸",
fa:"发法乏伐阀罚垡珐砝筏",
fan:"反饭翻犯范泛凡繁番烦返帆贩墦幡梵樊氾燔璠畈矾藩蘩蹯钒𫔍𬸪",
fang:"方放房防仿纺访妨坊肪昉枋牥舫芳蚄邡钫鲂",
fei:"飞非费肥匪废肺沸啡剕吠妃悱扉斐朏棐榧淝狒痱篚绯翡腓芾菲蜚诽镄霏鲱𬴂",
fen:"分奋粉愤纷份忿吩坟粪氛偾坋棻棼汾瀵焚玢翂芬豮酚鲼鼢𣸣",
feng:"风封丰疯蜂峰缝锋逢奉凤讽俸冯唪崶枫沣沨浲烽砜葑赗酆",
fo:"佛",
fou:"否缶",
fu:"复服父府夫负妇富副佛傅福浮附幅伏肤腐符付咐扶斧袱缚俘辅辐脯覆腹俯孵敷蝠抚凫甫赴㕮㳇匐呋垺孚宓幞弗怫拂拊桴榑氟洑涪滏玞琈砆祓稃簠绂绋罘腑芙芣芾苻茀茯莩菔蚨蜉蝮讣赋赙趺跗郛鄜釜阜韨馥驸鲋麸黻黼𫓧𫖯",
ga:"夹咖伽嘎噶尕尜尬戛旮钆",
gai:"改该概盖溉钙丐垓戤晐芥荄赅陔𬮿",
gan:"干感赶敢杆肝甘竿秆㽏坩尴擀旰柑橄泔淦澉玕疳矸绀苷虷赣酐鳡",
gang:"刚钢纲岗港扛缸冈㭎冮堽戆杠矼筻罡肛鿍",
gao:"高告搞稿膏糕羔杲槁槔皋睾筶篙缟藁诰郜锆镐",
ge:"个革各合哥歌格盖隔割胳搁骼疙蛤鸽仡咯哿嗝圪塥戈滆硌膈舸葛虼袼铬镉阁饹鬲",
gei:"给",
gen:"跟根哏亘艮茛",
geng:"更耕梗颈哽埂庚暅浭绠羹耿赓鲠鹒𬒔",
gong:"工共公功攻供巩贡拱宫弓汞躬蚣䢼恭珙硔肱觥龚",
gou:"够句构狗沟勾钩购佝垢姤媾岣彀枸笱篝缑耇苟觏诟遘雊鞲",
gu:"古姑故固顾鼓股骨谷估孤雇咕钴菇辜呱嘏堌崮梏榖毂汩沽瀔牯牿痼瞽箍罟羖臌菰蓇蛄蛊觚诂贾轱酤锢馉鲴鸪鹄鹘𦙶",
gua:"挂瓜刮寡褂剐卦呱坬栝胍诖鸹",
guai:"怪拐乖夬掴",
guan:"关观管官馆惯灌贯纶罐棺倌冠掼毌涫爟琯瓘盥祼筦莞蒄鳏鳤鹳",
guang:"光广逛咣垙桄洸犷珖胱𨐈",
gui:"规鬼贵柜归轨跪闺诡硅龟刽刿匦圭妫姽宄庋晷桂桧炅珪瑰癸皈筀簋邽鬶鲑鳜",
gun:"滚棍磙绲衮辊鲧",
guo:"国过果锅裹涡呙埚崞帼椁粿聒腘虢蜾蝈郭馃馘𬇹",
ha:"哈蛤铪",
hai:"还孩海害咳嗨嗐亥咍氦胲醢骇骸",
han:"喊含汉寒焊旱汗憾捍撼㘎函垾崡嵅悍憨扞撖晗暵浛涵瀚焓犴琀罕翰菡蔊虷蚶邗邯酣韩顸颔鼾",
hang:"行航巷吭夯杭沆绗颃",
hao:"好号毫耗豪壕浩嗥嚆嚎昊淏濠灏皓皞蒿薅蚝貉郝鄗颢",
he:"和合河何呵喝吓盒荷核贺嗬褐劾垎壑曷涸熇盉盍禾纥翮翯菏诃貉赫郃阂阖隺鞨颌饸鹖鹤龁龢𬌗",
hei:"黑嘿𬭶",
hen:"很恨狠痕𬣳",
heng:"行哼横衡恒亨堼姮桁珩蘅鸻",
hng:"哼",
hong:"红轰洪宏哄烘吽唝弘泓玒竑纮翃荭蕻薨虹訇讧谼闳鸿黉𫟹𬭎",
hou:"后候厚猴吼喉侯垕堠瘊篌糇逅郈骺鲎鲘齁𬭤",
hu:"和忽护呼乎互湖胡虎户糊核壶蝴葫狐瑚唬惚冱唿囫嫭岵弧怙戽扈斛昈昒槲沪浒淴滹烀煳猢琥瓠祜笏縠觳轷鄠醐鳠鹄鹕鹘鹱",
hua:"话化花画划滑哗华猾桦婳砉觟铧骅",
huai:"坏怀徊槐淮踝",
huan:"还换环欢缓幻唤患㬊圜奂宦寰峘擐桓洹浣涣漶澴焕獾痪缳荁萑豢貆逭郇锾镮鬟鲩鹮𤩽𬘫",
huang:"黄慌皇蝗荒晃煌恍谎凰惶㿠喤媓幌徨湟滉潢瑝璜癀篁簧肓艎蟥遑锽隍鳇𨱑",
hui:"会回挥灰恢辉毁汇慧悔绘溃㧑卉咴哕喙彗徽恚惠晖晦桧橞洄浍烠烩硊秽翙翚茴荟蕙虺蛔蟪袆讳诙诲贿隳麾𬤝𬭬",
hun:"混昏浑婚魂惛溷珲碈荤诨阍馄",
huo:"和活或火伙货获豁祸惑㸌佸劐嚄嚯夥攉漷濩耠藿蠖钬锪镬霍𬴃",
ji:"给己机几级计期济极基记集系及技际击急积即纪激继奇既鸡季挤绩寄迹剂寂疾肌辑圾脊饥籍讥吉㴔乩亟伋伎佶偈冀剞叽唧垍堲墼妓姞姬嫉屐岌嵇嵴徛忌悸惎戟戢掎暨枅棘楫殛汲洎漈瀱犄玑畸畿瘠矶祭稷稽穄笄笈箕缉罽羁耤芨芰荠蒺蓟蕺藉虮觊觭赍跻跽蹐霁骥髻鱾鲚鲫鹡麂齑𪟝𫌀𫓯𫓹𬯀𬶨𬶭",
jia:"家加价架假稼夹甲驾嫁佳茄颊伽嘉岬恝戛斝枷槚泇浃珈痂瘕笳胛荚葭蛱袈贾跏迦郏钾铗镓𬂩",
jian:"见间建件坚渐简检践减艰肩尖健监歼箭拣剑键兼剪鉴碱贱捡溅煎舰奸荐槛茧俭僭戋戬搛暕枧柬楗毽涧湔牮犍睑笕笺篯缄缣翦腱菅蒹裥謇谏谫趼踺蹇锏鞬鞯饯鲣鳒鹣𬣡",
jiang:"将强讲江降匠奖酱僵浆缰桨疆姜弶洚犟礓糨绛耩膙茳蒋虹豇鳉",
jiao:"叫教觉较交脚校角焦骄浇搅胶轿郊剿狡缴嚼蕉娇椒窖饺酵䴔佼侥僬噍姣峤峧徼恔敫斠湫滘漖燋璬皎皦皭矫礁绞艽茭藠蛟跤醮铰鲛鹪",
jie:"阶解结界接节价街姐借介揭洁届截戒竭杰捷睫桔皆诫㛃劫劼喈嗟婕孑岊悈拮桀楷檞湝玠疖疥碣秸絜羯芥藉蚧蜐褯讦诘颉骱鲒",
jin:"进今紧近金仅斤劲尽巾禁筋浸锦津谨襟卺噤堇墐妗廑晋槿殣浕溍烬珒琎瑨瑾矜祲缙荩衿觐赆靳馑𬬱",
jing:"经睛精静惊竟景劲镜境警净井敬竞径鲸晶腈茎颈憬䴖京倞儆兢刭婧旌汫泾猄獍璟璥痉竫粳肼胫荆菁迳阱靓靖麖鼱",
jiong:"炯䌹冏坰扃泂炅窘迥颎𬳶",
jiu:"就九究旧久酒救纠舅揪啾㠇僦厩咎柩桕氿灸玖疚臼赳阄韭鬏鸠鹫",
ju:"车据具句举局巨居距剧柜聚拒橘矩鞠俱拘惧咀锯菊驹䴗倨娵屦岠岨崌弆掬枸椐榉沮泃澽炬焗犋狙琚疽砠秬窭筥腒苣苴莒蒟裾讵趄踞踽遽醵钜锔雎鞫飓龃𬶋",
juan:"圈卷倦绢鹃捐娟桊涓焆狷眷蠲鄄锩镌隽",
jue:"决觉角绝撅嚼掘㵐倔傕劂厥噘孓崛抉攫桷橛爝爵獗玃玦珏矍砄蕨觖诀谲蹶镢𫔎𫘝",
jun:"军均菌君峻龟䐃俊捃晙浚焌珺畯皲竣筠莙葰郡钧骏鲪麇",
ka:"卡咖咔咯喀胩",
kai:"开慨揩凯剀垲忾恺楷炌蒈铠锎锴闿",
kan:"看砍刊堪槛勘坎侃墈崁嵁戡瞰磡莰衎阚龛",
kang:"抗炕康扛慷亢伉糠钪闶𡐓𩾌",
kao:"靠考烤㸆尻拷栲洘犒铐",
ke:"可科刻客课颗克棵壳渴咳磕瞌蝌匼嗑坷岢恪柯氪溘炣牁珂疴稞窠缂苛轲锞颏骒髁",
kei:"剋",
ken:"肯恳啃垦裉",
keng:"坑吭硁铿",
kong:"空控孔恐倥埪崆硿箜",
kou:"口扣寇叩抠眍筘芤蔻𫸩",
ku:"苦哭库裤酷枯窟刳喾圐矻绔骷",
kua:"跨夸垮挎侉姱胯",
kuai:"会快块筷㧟侩哙狯脍蒯郐鲙",
kuan:"宽款髋",
kuang:"况矿狂筐框眶旷匡哐圹夼洭纩诓诳贶邝𫛭",
kui:"亏愧盔葵溃傀匮喟喹夔奎岿悝愦戣揆暌櫆煃睽窥篑聩蒉蝰跬逵馈馗骙魁𫠆",
kun:"困昆捆坤堃壸婫悃焜琨裈醌锟阃髡鲲鹍",
kuo:"括扩阔廓蛞",
la:"啦拉落蜡垃喇辣剌旯瘌砬腊蝲邋镴鞡𬶟",
lai:"来赖俫崃徕梾涞濑癞睐籁莱赉铼",
lan:"烂蓝篮拦览栏懒滥兰婪岚揽斓榄漤澜缆罱褴襕谰镧阑𬒗",
lang:"浪狼朗㫰㮾啷埌塱崀廊桹榔烺琅稂筤莨蒗蓢螂郎锒阆",
lao:"老劳落捞牢络佬唠姥嫪崂栳涝烙痨耢荖酪醪铑铹𫭼",
le:"了乐勒仂叻泐簕饹鳓",
lei:"类泪累雷垒勒磊儡嘞嫘擂檑癗礌缧罍羸耒肋蕾藟诔酹镭",
leng:"冷愣堎塄崚棱楞",
li:"里力理利立历离例哩丽璃厉礼粒励隶厘李黎沥荔狸篱梨鹂鲤犁砾㰀俐俚俪傈凓吏呖唳喱坜娌嫠戾朸枥栎栗浬浰溧漓澧猁珕疠疬痢砺笠篥粝缡罹苈莅莉蓠藜蛎蜊蠡詈跞轹逦郦醨醴锂雳骊鬲鲡鳢黧𫵷𬍛",
lia:"俩",
lian:"连脸联炼练怜帘镰廉恋链奁敛梿楝殓浰涟潋濂琏瑓莲蔹蠊裢裣鲢𬶠",
liang:"两量亮粮良俩辆凉梁谅晾俍墚悢椋粱莨踉辌靓魉𫟅𬜯",
liao:"了料瞭疗僚辽聊撩撂嘹嫽寥寮尥廖憭橑漻潦燎獠簝缭蓼蹽钌镣髎鹩𪤗",
lie:"烈列猎裂咧劣䴕冽埒峛捩洌脟趔躐鬣𫚭",
lin:"林临淋邻磷凛吝啉嶙廪懔拎檩潾琳璘瞵箖粼翷膦蔺赁躏辚遴霖鳞麟𬭸𬴊",
ling:"领另令零灵铃岭龄陵伶玲㥄凌呤囹坽姈昤柃棂棱泠澪瓴祾绫羚翎聆舲苓菱蛉酃鲮鸰",
liu:"流六留陆榴柳溜硫碌刘旒浏熘珋琉瑬疁瘤绺罶遛鎏锍镏镠飗馏骝鹠鹨",
lo:"咯",
long:"弄龙拢隆笼胧垄咙窿珑哢昽栊泷漋癃眬砻聋茏陇𬕂",
lou:"露楼漏喽搂陋䁖偻剅娄嵝溇瘘篓耧蒌蝼镂髅𦝼𪣻",
lu:"路露绿陆炉录芦虏碌鹿僇勠卢卤噜垆庐戮掳撸栌橹氇泸渌漉潞澛琭璐甪禄稑箓簏胪舻菉蕗赂轳辂辘逯镥颅鲁鲈鸬鹭麓𫘧𬬻",
luan:"乱卵峦娈孪挛栾滦脔銮鸾",
lun:"论轮纶抡仑伦囵沦𫭢𬬭",
luo:"落骆锣络萝逻骡箩倮咯啰捋摞椤泺洛漯烙猡珞瘰罗脶荦蓏螺蠃裸雒",
lv:"律绿率旅虑驴铝缕侣偻吕垏屡履捋梠榈氯滤稆膂葎褛闾𦝼",
lve:"略掠䂮圙锊",
m:"呒呣",
ma:"吗妈马嘛骂麻码抹蚂摩蟆杩犸玛祃",
mai:"买卖麦脉埋迈劢唛荬霾鿏",
man:"满慢埋漫馒瞒墁嫚幔曼缦蔓蛮螨谩镘鞔颟鬘鳗𬜬",
mang:"忙茫盲芒氓厖尨杧漭牤牻硭莽蟒邙",
mao:"毛矛帽冒貌猫贸茂茅髦牦卯峁懋旄昴楙泖瑁眊瞀耄芼茆蝥蟊袤鄚铆锚",
me:"么",
mei:"没每美煤妹眉梅霉昧枚镁酶媄媒媚寐嵋楣浼渼湄玫瑂糜莓袂郿镅魅鹛",
men:"们门闷呇懑扪焖钔𫞩",
meng:"猛梦盟蒙朦㠓勐孟幪懵檬獴甍瞢礞艋艨萌虻蜢蠓锰鹲𫑡",
mi:"米密秘迷蜜眯弥泌咪嘧宓幂弭敉汨洣猕祕祢糜縻脒芈蓂蘼觅谜谧醚醾靡麋",
mian:"面棉免眠勉绵丏偭冕勔娩愐沔渑湎眄缅腼𩾃",
miao:"秒妙苗描庙渺瞄喵杪淼眇缈缪藐邈鹋",
mie:"灭蔑乜咩篾",
min:"民敏抿岷忞悯愍旻泯湣珉皿缗苠闵闽鳘黾",
ming:"命明名鸣冥暝洺溟瞑茗螟酩铭",
miu:"谬缪",
mo:"没无万模摸默脉漠磨膜魔末墨抹莫寞陌沫摩蘑嫫嬷摹殁瘼秣耱茉蓦藦谟貊貘镆靺馍麽𬙊",
mou:"某谋侔哞牟眸缪蛑鍪",
mu:"目母木模幕亩牧慕墓姆拇牡穆仫募暮毪沐牟睦苜钼𧿹𬭁",
na:"那呐哪拿南纳乸娜捺肭衲钠镎𦰡",
nai:"奶耐乃奈佴柰氖耏艿萘迺鼐",
nan:"难南男喃囡婻楠腩萳蝻赧",
nang:"囊囔攮曩馕齉",
nao:"脑闹恼呶垴孬峱挠淖猱瑙硇臑蛲铙",
ne:"呢哪讷",
nei:"内馁",
nen:"嫩恁",
neng:"能",
ng:"嗯",
ni:"你呢泥拟伲倪匿坭妮尼怩旎昵溺猊睨腻薿逆铌霓鲵麑𨺙𫐐𫠜",
nian:"年念黏粘捻碾廿撵埝拈蔫辇鲇",
niang:"娘酿",
niao:"鸟尿脲茑袅",
nie:"捏乜啮嗫孽嵲涅糵聂臬菍蘖蹑镊镍陧颞𫔶",
nin:"您",
ning:"凝拧宁咛佞柠泞狞甯聍苧",
niu:"牛扭纽妞忸拗杻狃钮",
nong:"农弄浓侬哝秾脓𬪩",
nou:"耨",
nu:"努怒奴傉孥弩砮笯胬驽",
nuan:"暖",
nuo:"傩喏娜懦挪搦糯诺锘𦰡",
nv:"女恧衄钕",
nve:"疟虐",
o:"噢哦",
ou:"区偶欧鸥呕怄殴沤瓯耦藕讴𠙶𫭟𬉼",
pa:"怕爬啪趴扒帕杷潖琶筢耙舥葩",
pai:"派排迫拍牌徘湃俳哌簰蒎",
pan:"判盘番盼叛攀胖畔槃泮潘爿磐磻蟠袢襻蹒",
pang:"旁膀胖乓庞磅彷滂耪螃逄雱鳑",
pao:"跑炮泡抛袍咆刨匏庖狍疱脬",
pei:"配培陪呸佩赔沛帔旆胚衃裴辔醅锫霈",
pen:"盆喷湓",
peng:"朋碰捧棚膨怦蓬篷砰澎嘭堋弸彭抨搒椪淜烹硼芃蟛鹏",
pi:"批皮否披脾匹疲辟屁譬坯劈啤䴙丕仳伾僻噼嚭圮埤媲枇毗淠澼狉琵甓痞癖睥砒纰罴苉蚍蜱貔邳郫铍陂陴霹鲏鼙𬳵",
pian:"便片篇偏骗扁㛹楩犏翩胼谝蹁骈𡎚",
piao:"票飘漂朴瓢剽嘌嫖殍瞟缥蔈薸螵骠",
pie:"瞥撇氕苤𬭯",
pin:"品拼贫频姘嫔牝玭聘颦𬞟",
ping:"平评凭瓶苹乒屏俜坪娉帡枰泙洴涄玶荓萍蚲鲆",
po:"破迫繁坡婆朴颇泼泊魄䥽叵桲珀皤笸粕鄱酦钋钷",
pou:"剖抔掊裒",
pu:"普扑铺朴葡脯堡瀑菩仆匍噗圃埔墣曝氆浦溥潽濮璞穙莆蒱蒲谱蹼酺镤镨",
qi:"起气其期七器汽奇企旗齐骑漆妻启欺戚岂弃砌棋凄泣崎沏䓫乞亓亟俟嘁圻埼契婍屺岐愭憩杞柒栖桤棨槭欹歧汔洓淇玘琦琪畦碛碶磜祁祇祈祺綦绮缉耆脐芑芪荠萁萋葺蕲蛴蜞讫跂蹊迄郪锜颀骐鲯鳍麒𨙸𬨂",
qia:"恰卡掐拤洽葜袷髂",
qian:"前千钱纤牵浅签铅欠潜迁遣谦歉嵌钳谴乾仟伣佥倩圲堑墘岍悭愆慊扦掮搴杄椠汧犍磏缱肷芊芡茜荨蒨虔褰钎钤阡靬骞鹐黔𬘬",
qiang:"强枪墙抢腔呛嫱戕戗樯炝玱羌羟蔃蔷蜣襁跄锖锵镪",
qiao:"桥瞧悄巧敲壳雀翘锹峭乔侨俏劁峤愀憔撬樵橇硗硚窍缲荞诮谯跷鞒鞘",
qie:"且切窃怯茄伽妾惬慊挈箧趄郄锲",
qin:"亲侵勤琴钦吣嗪噙寝嵚慬揿擒梣檎沁溱禽秦芩芹衾覃锓骎",
qing:"情亲轻青清请倾晴庆顷蜻氢勍卿圊庼擎檠氰碃磬箐綮罄苘鲭黥",
qiong:"穷䓖琼穹筇茕蛩邛銎",
qiu:"求球秋仇丘蚯龟俅囚巯楸泅湫犰璆糗萩虬蝤裘訄赇逑遒邱酋鞧鳅鹙鼽𨱇",
qu:"去区取趣曲渠娶屈趋岖驱蛆躯㭕䓛劬坥岨戌朐氍灈焌璩癯瞿磲祛竘胠苣蕖蘧蛐蠼衢袪觑诎阒鸲麹黢鼩龋𪨰𫭟",
quan:"全权圈劝拳泉犬佺券婘悛棬瑔畎痊筌绻荃蜷诠辁醛铨颧鬈鳈𨟠",
que:"却确缺雀鹊埆悫榷炔瘸碏阕阙𬒈",
qun:"群裙囷逡麇",
ran:"然燃染䎃冉苒蚺髯",
rang:"让嚷壤儴攘瀼瓤禳穰蘘",
rao:"绕扰饶娆桡荛",
re:"热惹",
ren:"人认任忍韧仁仞刃壬妊稔纫纴荏葚衽讱轫饪",
reng:"仍扔",
ri:"日驲",
rong:"容荣溶绒融熔茸榕冗嵘戎狨瑢蓉蝾镕",
rou:"肉柔揉糅蹂鞣𫐓",
ru:"如入乳辱蠕儒嚅嬬孺汝洳溽濡缛茹蓐薷褥襦铷颥",
ruan:"软堧媆瓀阮",
rui:"锐枘汭瑞睿芮蕊蕤蚋",
run:"润闰",
ruo:"弱若偌婼爇箬蒻鄀",
sa:"撒洒萨仨卅挲潵脎靸飒",
sai:"赛塞腮噻鳃",
san:"三散伞叁毵糁馓",
sang:"嗓丧桑搡磉颡",
sao:"嫂扫搔埽溞瘙缫臊骚",
se:"色塞啬涩瑟璱穑铯",
sen:"森",
seng:"僧",
sha:"沙杀啥纱傻砂刹厦杉煞霎唼嗄歃痧莎裟铩鲨",
shai:"色晒筛",
shan:"山单闪善衫扇杉珊删剡埏墡姗嬗嶦擅晱栅汕潸烻煽疝禅缮膳膻舢芟苫蟮讪赡跚鄯钐陕骟鳝𫮃",
shang:"上商伤尚赏裳晌垧墒殇熵绱觞",
shao:"少烧召绍稍哨梢捎劭勺柖潲玿睄筲艄芍苕蛸邵鞘韶",
she:"社设射折摄蛇舍拾舌涉佘厍奢慑歙滠猞畲赊赦阇麝𪨶",
shei:"谁",
shen:"什甚身神深参伸婶审慎渗申绅呻侁哂娠屾棽椹沈燊珅甡瘆瞫矧砷糁肾胂莘葚蜃诜谂鲹𬬹𬳽",
sheng:"生声胜省剩升牲绳盛圣嵊昇甥眚笙陞",
shi:"是时十什事实使世师石识史市始似式失士示势室视试适食施湿诗殖释驶蚀拾氏饰逝誓狮侍尸屎匙拭嘘䏡䴓仕嗜噬埘奭媞峙弑恃柿栻浉湜炻矢祏筮舐莳蓍虱螫襫谥豕贳轼邿酾铈鲥鲺鸤鼫𫚕𬤊",
shou:"手受收首熟守授瘦售兽寿狩绶艏",
shu:"书数术树熟属束输叔舒述殊鼠蔬梳竖署疏枢暑薯倏塾墅姝婌孰庶恕戍抒摅曙殳毹沭淑漱澍秫纾腧菽蜀赎鄃陎隃黍𬬸",
shua:"刷唰耍",
shuai:"率摔甩蟀衰帅",
shuan:"拴栓涮腨闩",
shuang:"双霜爽孀泷漴礵骦鹴",
shui:"说水谁睡税帨",
shun:"顺吮楯瞬舜",
shuo:"说数烁妁搠朔槊硕蒴铄",
si:"四思死似司丝私斯撕饲伺嘶㟃俟兕凘厮咝嗣姒寺巳楒汜泗涘澌祀笥缌耜肆虒蛳锶飔驷鸶",
song:"送松耸颂讼诵㧐凇娀宋崧嵩忪怂悚淞竦菘",
sou:"搜嗽艘叟嗖嗾廋擞溲瞍蒐薮螋锼飕馊",
su:"速诉素缩肃塑宿俗苏傃僳嗉夙愫涑溯甦稣窣簌粟蔌觫谡蹜酥骕鹔𫗧",
suan:"算酸蒜狻",
sui:"随虽岁碎隧穗尿旞濉燧璲眭睢祟穟绥荽襚谇遂邃隋髓𫟦𬭼",
sun:"损孙榫狲笋荪隼飧",
suo:"所缩索锁嗦琐唆唢嗍娑挲桫梭溹睃羧莎葰蓑",
ta:"他她它踏塔塌蹋拓挞榻沓溻獭褟趿遢铊闼阘鞳鳎鿎",
tai:"太台态抬胎汰泰炱肽苔薹跆邰酞钛骀鲐",
tan:"谈弹叹探坦炭摊滩碳贪毯潭痰倓坍坛忐惔昙榃檀澹璮瘫磹菼袒覃谭郯钽锬镡",
tang:"躺堂糖趟塘倘汤烫膛淌搪䣘傥唐嘡埫帑棠樘溏瑭羰耥螗螳蹚鄌铴镋镗",
tao:"讨套逃掏桃萄淘陶涛滔叨啕弢慆梼洮焘绦绹韬饕鼗𫘦",
te:"特忑慝铽",
teng:"疼腾藤䲢滕熥縢螣誊",
ti:"体题提替踢梯屉惕蹄涕剔啼䏲䴘倜剃嚏悌擿瑅绨缇荑裼趯逖遆醍锑鳀鹈𫘨",
tian:"天田添甜填舔忝恬掭晪殄沺淟湉瑱畋盷腆阗黇",
tiao:"条跳调挑粜眺佻嬥朓祧窕笤蜩迢髫鲦龆",
tie:"铁贴帖萜餮",
ting:"听停挺庭厅亭艇蜓䗴侹圢婷廷桯梃汀渟烃烶珽莛葶铤霆颋𬘩",
tong:"同通统痛洞铜桶童筒㛚仝佟僮哃嗵垌峂峒彤恸捅曈桐橦潼烔瞳砼穜茼酮鲖𦒍𫍣",
tou:"头透投偷骰",
tu:"土图突途徒涂兔吐凸屠秃㻬堍梌稌腯荼菟葖酴钍𬳿",
tuan:"团彖抟湍煓猯疃",
tui:"推腿退忒煺蜕褪颓魋𬯎",
tun:"吞囤坉屯忳暾焞臀褪豚饨鲀",
tuo:"脱拖驼托妥驮唾椭佗侂圫坨庹拓柁柝橐沱砣箨萚跎酡铊陀鸵鼍𬶍",
wa:"挖哇蛙瓦娃袜佤坬娲洼畖窊腽",
wai:"外歪崴",
wan:"完万晚碗玩弯挽顽湾惋丸豌剜塆婉婠宛椀烷琬畹皖纨绾脘腕芄莞菀蔓蜿𬇕",
wang:"望往忘王网亡妄旺枉汪尢尪惘罔辋魍",
wei:"为位委围伟微维卫未危味唯威谓尾喂惟违胃慰伪纬苇畏偎桅猬巍亹圩娓尉峗嵬帏帷廆沩洈洧涠渭溦潍炜煟煨猥玮琟痿硙碨艉萎葳蔚薇薳螱诿逶闱隈隗霨韦韪魏鲔鳂鳚𣲗𫇭𬀩𬱟𬶏",
wen:"问文温稳闻纹蚊吻刎榅汶炆玟璺瘟紊芠蕰辒阌雯鳁𫘜",
weng:"嗡翁滃瓮蓊蕹鹟𬭩",
wo:"我握窝喔卧涡沃蜗倭偓幄挝斡渥硪肟莴踒龌",
wu:"物无五屋误务武午伍舞恶污雾乌悟侮捂诬呜蜈仵兀勿吴吾唔圬坞妩婺寤屼峿巫庑忤怃戊旿晤杌梧毋洿浯焐牾珷珸痦芜芴迕邬郚鋈钨铻靰骛鹀鹉鹜鼯𣲘",
xi:"西细习席系喜息吸希洗戏析惜悉牺稀媳袭嘻溪膝晰隙熄夕锡蟋犀俙傒僖兮咥唏奚嬉屃屣嶍嶲巇徙恓憙昔晞暿曦枲樨檄汐浠淅潟烯熙熹熻爔玺皙睎硒禊禧穸窸粞绤羲翕肸舄舾茜菥葸蓰蜥螅裼觋觿谿豨蹊郗郤酅醯釐铣阋隰饩饻鳛鼷𠅤𫘬𬭳𬶮",
xia:"下夏吓峡瞎虾狭厦霞侠匣叚呷暇柙狎瑕硖罅翈辖遐黠",
xian:"现见先线显县洗限险纤鲜献闲陷掀宪嫌羡仙弦衔咸馅㬎伭冼娴孅岘崄忺挦暹氙涎燹狝猃痫祆禒筅籼缐腺舷苋莶藓蚬贤跣跹酰锨霰鹇𪾢𫍯𬀪𬸣",
xiang:"想象向相响乡降项像香箱详享巷橡祥厢镶翔庠湘珦瓖缃芗葙襄飨饷骧鲞𬙋",
xiao:"小笑消校效削销晓肖宵啸哮硝箫哓嚣孝崤敩枭枵洨涍淆滧潇猇皛筱绡翛萧虓蛸蟏逍霄骁魈鸮𫍲",
xie:"些解写血叶鞋谢械协斜歇胁卸携挟屑泄㙦亵偕偰勰廨懈揳撷楔榍榭泻渫澥瀣燮獬絜绁缬薢薤蝎蟹谐躞邂邪颉𤫉𬹼",
xin:"心新信辛欣薪芯锌衅䜣伈囟忻昕歆炘莘鑫馨𫷷",
xing:"行性形星兴省型幸姓醒刑猩腥婞悻惺擤杏煋瑆硎荇荥邢钘铏陉饧骍𫰛",
xiong:"雄胸兄凶熊汹匈夐芎讻诇",
xiu:"修休袖秀臭宿朽绣锈嗅䗛咻岫庥溴滫珛琇羞脩貅馐髹鸺",
xu:"许需须续序绪虚徐畜吁叙蓄嘘㳚冔勖圩垿墟婿媭恤戌旭旴昫栩欻洫浒湑溆煦珝盱糈絮胥蓿诩谞酗醑顼魆𦈡𬣙",
xuan:"选宣旋悬漩绚暄儇券咺喧嬛愃昡晅暶楦泫渲炫烜煊玄玹琄瑄璇痃癣眩碹禤翾萱衒谖轩铉𫍽𫓶𫠊",
xue:"学雪血削靴噱峃穴茓薛谑踅鳕",
xun:"迅讯寻训循旬询熏巡汛逊勋噀埙峋巽徇恂曛栒殉洵浔浚獯珣荀荨蕈薰郇醺驯鲟𫄸𬊈𬍤𬘓𬩽",
ya:"呀压牙鸦丫崖鸭押讶芽亚轧衙蚜哑伢垭堐娅岈揠桠氩涯猰玡琊睚砑迓雅",
yan:"眼研验严烟演言沿颜掩铅岩盐厌燕延炎淹艳宴焰咽檐堰衍䶮俨偃兖厣唁墕奄妍嫣嬿崦弇彦恹戭扊掞晏棪殷沇渰湮滟漹焉焱琰甗砚筵罨胭腌芫虤蜒蝘觃谚谳赝郾鄢酽闫阉阎阏雁餍魇黡鼹𪩘𫄧𬙂𬸘",
yang:"样阳养央洋羊扬氧杨仰秧漾痒佯咉垟徉怏恙旸殃泱炀烊玚疡羕蛘钖鞅飏鸯",
yao:"要约药摇咬腰窑耀吆邀遥舀谣钥㙘侥垚夭妖姚媱尧峣崾幺徭曜杳爻猺珧瑶疟窅窈肴轺铫靿鳐鹞",
ye:"也业夜爷野叶液冶页咽倻噎掖揶晔曳椰烨耶腋谒邺铘靥馌",
yi:"一以义已意衣艺议易医依益移亿尾疑异役仪忆椅遗译宜姨抑乙咦蚁亦倚谊毅翼屹伊疫㑊乂佁佚佾刈劓勚匜呓咿嗌噫圯埸壹夷奕嫕宧峄嶷廙弈弋彝怡怿悒懿扅扆挹揖旖杙枍椸殪沂洢浥溢漪潩熠燚猗痍瘗癔眙矣祎簃繄绎缢羿翊翌翳肄胰臆舣艾苡荑薏蜴螠裔裛诒诣贻踦轶迤逸邑酏钇铱镒镱颐饴驿鹝鹢黟𫄷𫖮𬟁𬬩𬺈",
yin:"因音引印银阴隐饮吟姻蚓䲟吲喑嚚垠堙夤寅尹崟愔慭歅殷氤洇淫溵狺珢瘾硍禋窨胤茚茵荫蟫訚鄞铟霪骃龂龈𬘡𬤇𬮱",
ying:"应影营映英硬迎蝇婴鹰萤莹颖䓨嘤媖媵嬴撄楹樱溁滢潆瀛瑛璎瘿盈缨罂膺茔荥荧莺萦蓥赢郢锳颍鹦",
yo:"哟唷",
yong:"用永勇涌拥泳庸㶲佣俑咏喁埇墉壅恿慵栐澭甬痈臃蛹踊邕鄘镛雍颙饔鲬鳙",
you:"有又由油右友游优尤幼犹邮忧铀悠诱佑侑卣呦囿宥幽攸柚槱浟牖猷疣祐繇羑耰莜莠莸蚰蚴蝣蝤酉釉铕鱿鲉麀黝鼬𬨎",
yu:"于与育雨鱼余语遇预宇愈域玉狱愉欲御渔予豫誉屿吁裕羽娱竽郁寓舆愚㺄伛俞俣喁喻圄圉堉妤妪尉峪嵎嵛庾彧悆揄敔於昱棫榆欤毓浴淤淯渝滪潏煜熨燏燠狳玙瑀瑜畬瘀瘐盂矞禹禺窬窳纡聿腴臾舁艅芋萸蓣蔚虞蜮蝓褕觎谀谕迂逾遹邘鄅钰阈隅雩饫驭髃鬻鹆鹬龉",
yuan:"员原远院愿源元园圆援猿缘冤怨圜垣垸塬妧媛嫄掾橼沅涴渊湲爰瑗眢箢羱芫苑蜎螈袁辕鸢鸳鼋𫘪",
yue:"月越约乐跃悦阅钥曰刖哕岳彟栎樾瀹爚玥籥粤钺龠𫐄𬸚",
yun:"员运云允匀晕蕴妘孕恽愠昀殒氲沄涢煴熨狁筠筼纭缊耘芸赟郓郧酝鋆陨韫韵馧𫖳",
za:"杂扎砸咂咋匝拶臜",
zai:"在再仔灾载栽宰崽哉甾",
zan:"咱赞暂攒寁拶昝瓒簪糌趱酂錾",
zang:"藏脏葬奘牂臧赃驵",
zao:"造早遭糟皂凿躁燥灶澡枣噪唣慥璪簉藻蚤𥖨",
ze:"则责择咋仄啧帻昃泽笮箦舴赜迮",
zei:"贼鲗",
zen:"怎谮",
zeng:"增曾综䎖憎甑矰缯罾赠鄫锃",
zha:"查炸扎眨渣轧闸咋䃎乍劄吒咤哳喋喳奓拃挓揸札柞栅楂榨溠痄砟蚱诈铡霅馇鲊鲝齇",
zhai:"摘择宅窄债寨斋瘵祭翟豸",
zhan:"战展站占盏沾崭粘毡瞻蘸偡搌斩旃栈栴湛绽詹谵辗飐鳣鹯𫗴",
zhang:"长张章掌帐仗丈障涨胀樟仉嫜嶂幛彰暲杖漳獐璋瘴蟑账鄣",
zhao:"着找照朝召招罩爪兆啁旐昭曌棹沼笊肇诏赵钊𬬿𬶐",
zhe:"这着者哲折遮蔗䗪啫喆晢柘浙磔蛰蜇褶詟谪赭辄辙锗鹧",
zhen:"真阵针震镇珍振侦枕诊圳帧揕斟昣朕桢榛浈瑧甄畛疹砧祯禛稹箴纼缜胗臻葴蓁袗贞赈轸鬒鸩",
zheng:"正政争整证征睁蒸挣症郑怔峥拯烝狰筝诤钲铮",
zhi:"只知之志制直指治识质至织支纸止值致枝执植职置殖智帜秩脂氏肢蜘址稚掷芝汁侄卮吱咫埴峙帙庤彘徵忮扺挚摭旨晊枳栀栉桎梽榰沚泜滍滞炙畤疐痔痣祉祗禔稙窒絷胝芷蛭觯豸贽趾跖跱踬踯轵轾郅酯铚锧陟雉骘鸷黹𦭜𬃊",
zhong:"中种重众钟终忠肿仲冢柊盅舯茽螽衷踵锺",
zhou:"周洲宙皱粥轴州昼骤帚舟咒㑇㤘啁妯婤碡籀纣绉肘胄荮诌赒辀酎鸼",
zhu:"著主住术助注逐筑珠竹祝猪柱株烛煮铸嘱蛛驻诸拄蛀伫侏朱杼柷槠橥洙渚潴炷疰瘃瞩砫竺箸纻翥舳苎茱蠋诛贮躅邾铢麈𬣞",
zhua:"抓爪髽",
zhuai:"拽",
zhuan:"转传专砖赚䏝僎啭撰沌瑑篆颛馔",
zhuang:"装庄状壮撞桩奘妆幢戆",
zhui:"追缀坠惴椎缒赘锥隹骓",
zhun:"准窀肫衠谆𬘯",
zhuo:"着著桌捉浊琢啄茁䓬䦃倬卓叕拙擢斫晫棁椓汋浞涿濯灼禚诼酌镯𬸦",
zi:"子自资字仔紫姿滋姊籽兹吱咨嗞孖孜孳嵫恣梓淄渍滓眦秭笫粢缁耔茈虸觜訾赀趑辎鄑锱镃髭鲻鼒龇",
zong:"总综宗纵踪倧偬枞棕疭粽腙鬃鬷",
zou:"走奏揍诹邹鄹陬驺鲰",
zu:"组族祖足阻租俎卒崒珇菹诅镞",
zuan:"钻攥纂缵躜",
zui:"最嘴罪醉咀槜蕞",
zun:"尊遵僔噂嶟撙樽鳟𨱔",
zuo:"作做坐左座昨琢佐唑嘬岞怍捽撮柞祚笮胙酢阼"
  };
  var PY_KEYS = null;
  function pyTable() { if (!PY_KEYS) { PY_KEYS = {}; Object.keys(PINYIN).forEach(function (k) { PY_KEYS[k] = Array.from(PINYIN[k]); }); } return PY_KEYS; }
  // candidates lists, for the pinyin typed so far, the characters of its first syllable (the longest one the table has), best first; used is how many letters that syllable took
  function candidates(typed) {
    var t = pyTable(), s = String(typed).toLowerCase().replace(/ü/g, "v").replace(/u:/g, "v"), n;
    for (n = Math.min(6, s.length); n >= 1; n--) { if (t[s.slice(0, n)]) { return { list: t[s.slice(0, n)], used: n, syllable: s.slice(0, n) }; } }
    return { list: [], used: 0, syllable: "" };
  }

  var ENGINES = { es: function (s) { return latin("es", s); }, fr: function (s) { return latin("fr", s); }, it: function (s) { return latin("it", s); }, de: function (s) { return latin("de", s); }, nb: function (s) { return latin("nb", s); },
    bg: function (s) { return alpha(BG, s, false); }, el: greek, ko: korean, ja: japanese, vi: vietnamese, hi: hindi, ar: arabic, "zh-Hans": function (s) { return s; } };
  // convert is what the typed letters read as in the language
  function convert(lang, typed) { var f = ENGINES[lang]; return f ? f(String(typed)) : String(typed); }
  // letters that belong to a word being typed in the language; anything else ends it
  function wordKey(lang, ch, started) {
    if (lang === "ar") { return started ? /[A-Za-z0-9']/.test(ch) : /[A-Za-z']/.test(ch); }
    if (lang === "ja") { return /[A-Za-z'\-]/.test(ch); }
    if (lang === "hi") { return /[A-Za-z]/.test(ch); }
    if (lang === "vi") { return /[A-Za-z]/.test(ch); }
    if (lang === "es" || lang === "fr" || lang === "it" || lang === "de" || lang === "nb") { return /[A-Za-z'`^"~,\/]/.test(ch); }
    if (lang === "el") { return /[A-Za-z']/.test(ch); }
    return /[A-Za-z`']/.test(ch);
  }
  var api = { LANGS: LANGS, convert: convert, candidates: candidates, wordKey: wordKey };

  // ================= the page layer: the keys, the language panel and the Chinese list =================
  var browser = typeof window !== "undefined" && typeof document !== "undefined";
  if (browser) {
    var KEY = "hearth.inputtools", st = { lang: "", on: false }, nodes = new WeakMap(), listeners = [], badge = null, panel = null, candBox = null;
    try { var saved = JSON.parse(window.localStorage.getItem(KEY) || "{}"); if (saved && ENGINES[saved.lang]) { st.lang = saved.lang; st.on = !!saved.on; } } catch (_) { /* a private window keeps nothing */ }
    var save = function () { try { window.localStorage.setItem(KEY, JSON.stringify({ lang: st.lang, on: st.on })); } catch (_) { /* nothing kept */ } };
    var langOf = function (c) { for (var i = 0; i < LANGS.length; i++) { if (LANGS[i].code === c) { return LANGS[i]; } } return null; };
    var active = function () { return st.on && !!st.lang; };
    var nodeState = function (n) { var x = nodes.get(n); if (!x) { x = { buf: "", shown: "", page: 0 }; nodes.set(n, x); } return x; };
    var isText = function (n) { return n && (n.tagName === "TEXTAREA" || n.tagName === "INPUT"); };
    var graphemes = function (t) { try { return Array.from(new Intl.Segmenter(undefined, { granularity: "grapheme" }).segment(t)).length; } catch (_) { return Array.from(t).length; } };
    var hideCands = function () { if (candBox) { candBox.hidden = true; } };
    var reset = function (n) { var x = nodeState(n); x.buf = ""; x.shown = ""; x.page = 0; hideCands(); };
    // put text where the word being typed was: the caret is at its end
    function replaceShown(n, x, text) {
      if (isText(n)) {
        var end = n.selectionEnd, begin = end - x.shown.length;
        if (begin < 0) { begin = 0; }
        n.setRangeText(text, begin, end, "end");
        n.dispatchEvent(new Event("input", { bubbles: true }));
      } else {
        var sel = window.getSelection(), i, back = graphemes(x.shown);
        for (i = 0; i < back; i++) { sel.modify("extend", "backward", "character"); }
        if (text === "") { document.execCommand("delete"); } else { document.execCommand("insertText", false, text); }
      }
      x.shown = text;
    }
    function caretRect(n) {
      if (!isText(n)) { var s = window.getSelection(); if (s && s.rangeCount) { var r = s.getRangeAt(0).getClientRects(); if (r.length) { return r[r.length - 1]; } } }
      return n.getBoundingClientRect();
    }
    function showCands(n, x) {
      var c = candidates(x.buf);
      if (!c.list.length) { hideCands(); return c; }
      if (!candBox) { candBox = document.createElement("div"); candBox.className = "hc-it-cand"; candBox.setAttribute("role", "listbox"); candBox.setAttribute("aria-label", "Characters"); document.body.appendChild(candBox); }
      var from = x.page * 9, shown = c.list.slice(from, from + 9), r = caretRect(n);
      candBox.textContent = "";
      var head = document.createElement("span"); head.className = "hc-it-py"; head.textContent = c.syllable; candBox.appendChild(head);
      shown.forEach(function (ch, i) { var b = document.createElement("button"); b.type = "button"; b.setAttribute("role", "option"); b.textContent = (i + 1) + " " + ch; b.addEventListener("mousedown", function (e) { e.preventDefault(); pick(n, x, i + 1); }); candBox.appendChild(b); });
      candBox.hidden = false; candBox.style.left = Math.max(4, Math.min(r.left, window.innerWidth - 320)) + "px"; candBox.style.top = (r.bottom + 4) + "px";
      return c;
    }
    function pick(n, x, i) {
      var c = candidates(x.buf), ch = c.list[x.page * 9 + i - 1];
      if (!ch) { return false; }
      var rest = x.buf.slice(c.used); replaceShown(n, x, ch + rest); x.buf = rest; x.shown = rest; x.page = 0;
      if (rest) { showCands(n, x); } else { hideCands(); }
      return true;
    }
    function render(n, x) {
      if (st.lang === "zh-Hans") { replaceShown(n, x, x.buf); if (x.buf) { showCands(n, x); } else { hideCands(); } return; }
      replaceShown(n, x, convert(st.lang, x.buf));
    }
    // feed handles one typed key; true when it was taken
    function feed(n, key) {
      if (!active()) { return false; }
      var x = nodeState(n);
      if (key === "Backspace") { if (!x.buf) { return false; } x.buf = x.buf.slice(0, -1); render(n, x); return true; }
      if (st.lang === "zh-Hans" && x.buf && candBox && !candBox.hidden) {
        if (key === " ") { return pick(n, x, 1) || false; }
        if (/^[1-9]$/.test(key)) { return pick(n, x, +key); }
        if (key === "=" || key === ".") { x.page++; if (!candidates(x.buf).list[x.page * 9]) { x.page--; } showCands(n, x); return true; }
        if (key === "-" || key === ",") { if (x.page) { x.page--; } showCands(n, x); return true; }
        if (key === "Escape") { reset(n); return true; }
      }
      if (key.length === 1 && wordKey(st.lang, key, x.buf !== "")) { x.buf += key; render(n, x); return true; }
      if (x.buf) { reset(n); }
      return false;
    }
    // skip(node) says when a box should be left alone, as a spreadsheet cell that holds a formula
    function attach(n, skip) {
      if (!n || n.__hearthInput) { return; }
      n.__hearthInput = true;
      n.addEventListener("keydown", function (e) {
        if (!active() || e.isComposing || e.ctrlKey || e.metaKey || e.altKey) { return; }
        if (skip && skip(n)) { return; }
        if (feed(n, e.key)) { e.preventDefault(); e.stopPropagation(); }
      }, true);
      ["blur", "mousedown", "touchstart"].forEach(function (t) { n.addEventListener(t, function () { reset(n); }); });
    }
    // contenteditable pages: attach to the editor box on focus, the pages that build theirs later need no call
    document.addEventListener("focusin", function (e) { var t = e.target; if (t && t.isContentEditable && t.closest && (t.closest(".ProseMirror") || t.getAttribute("role") === "textbox")) { attach(t.closest(".ProseMirror") || t); } }, true);
    document.addEventListener("keydown", function (e) { if (e.key === "ArrowLeft" || e.key === "ArrowRight" || e.key === "ArrowUp" || e.key === "ArrowDown" || e.key === "Home" || e.key === "End" || e.key === "Enter" || e.key === "Tab") { var t = document.activeElement; if (t && nodes.has(t)) { reset(t); } } }, true);

    function paint() {
      if (!badge) {
        badge = document.createElement("button"); badge.type = "button"; badge.className = "hc-it-badge"; badge.addEventListener("click", function () { openPanel(badge); });
        document.body.appendChild(badge);
      }
      var l = langOf(st.lang); badge.hidden = !active();
      if (l) { badge.textContent = "\u6587A " + l.native; badge.title = "Input tools: " + l.name + ". Ctrl+Shift+K turns them off."; badge.setAttribute("aria-label", "Input tools, typing " + l.name + ". Open the language list."); }
    }
    function setLang(code) { st.lang = code; st.on = !!code; save(); paint(); listeners.forEach(function (f) { f(active()); }); if (!active()) { hideCands(); } }
    function toggle() { if (!st.lang) { openPanel(null); return; } st.on = !st.on; save(); paint(); if (!st.on) { hideCands(); } listeners.forEach(function (f) { f(active()); }); }
    function closePanel() { if (panel) { panel.remove(); panel = null; } }
    function openPanel(anchor) {
      closePanel();
      panel = document.createElement("div"); panel.className = "hc-it-panel"; panel.setAttribute("role", "dialog"); panel.setAttribute("aria-label", "Input tools");
      var h = document.createElement("div"); h.className = "hc-it-h"; h.textContent = "Type in your language on an English keyboard"; panel.appendChild(h);
      LANGS.forEach(function (l) {
        var b = document.createElement("button"); b.type = "button"; b.className = "hc-it-l" + (active() && st.lang === l.code ? " on" : "");
        var a = document.createElement("span"); a.className = "hc-it-n"; a.textContent = l.native; var c = document.createElement("span"); c.className = "hc-it-s"; c.textContent = l.name + ": " + l.sample;
        b.appendChild(a); b.appendChild(c); b.addEventListener("click", function () { setLang(l.code); closePanel(); }); panel.appendChild(b);
      });
      var off = document.createElement("button"); off.type = "button"; off.className = "hc-it-l"; off.textContent = "Turn input tools off"; off.addEventListener("click", function () { st.on = false; save(); paint(); hideCands(); listeners.forEach(function (f) { f(false); }); closePanel(); }); panel.appendChild(off);
      document.body.appendChild(panel);
      var r = anchor ? anchor.getBoundingClientRect() : { left: window.innerWidth / 2 - 160, bottom: 80, top: 80 };
      panel.style.left = Math.max(8, Math.min(r.left, window.innerWidth - 340)) + "px"; panel.style.top = Math.min(r.bottom + 6, window.innerHeight - 440 > 8 ? r.bottom + 6 : 8) + "px";
      var first = panel.querySelector("button"); if (first) { first.focus(); }
    }
    document.addEventListener("mousedown", function (e) { if (panel && !panel.contains(e.target) && !(e.target.closest && e.target.closest(".hc-it-badge"))) { closePanel(); } });
    document.addEventListener("keydown", function (e) { if (e.key === "Escape" && panel) { closePanel(); } });
    // Ctrl+Alt+Shift+K works on every page; Sheets also answers to Ctrl+Shift+K (Documents keeps that one for small caps)
    document.addEventListener("keydown", function (e) { if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.altKey && (e.code === "KeyK" || e.key === "k" || e.key === "K")) { e.preventDefault(); toggle(); } });
    paint();
    api.wordKey = wordKey; api.attach = attach; api.feed = feed; api.active = active; api.toggle = toggle; api.openPanel = openPanel; api.setLang = setLang; api.state = function () { return { lang: st.lang, on: active() }; };
    api.onChange = function (f) { listeners.push(f); };
  }
  if (typeof module !== "undefined" && module.exports) { module.exports = api; }
  if (typeof window !== "undefined") { window.HearthInput = api; }
})();
