/* Public unified search box. One script for every public site: <ember-site-search> is the box and its dropdown, <ember-site-results>
   is the results page. Results come from the search host this script was loaded from; a click is a plain link to the page on its own
   site. Titles and snippets arrive escaped with <mark> as the only markup. */
(function () {
  'use strict';
  if (window.customElements && customElements.get('ember-site-search')) return;
  var script = document.currentScript;
  var API = script && script.src ? new URL(script.src).origin : 'https://search.embernet.ai';
  var HOSTS = ['embernet.ai', 'fireballindustries.com', 'hotloop.io', 'stablewerx.com', 'store.embernet.ai'];
  var CSS = [
    ':host{display:block;position:relative;font:14px/1.4 var(--ess-font,system-ui,sans-serif);color:var(--ess-fg,#1b1b1f);--b:var(--ess-accent,#e8590c);--bg:var(--ess-bg,#fff);--line:var(--ess-line,#d8d8de);--muted:var(--ess-muted,#5f6068)}',
    ':host([data-brand=hotloop]){--b:var(--ess-accent,#00a6a6)}:host([data-brand=stableworks]){--b:var(--ess-accent,#6b705c)}:host([data-brand=fireball]){--b:var(--ess-accent,#d9480f)}',
    '@media (prefers-color-scheme:dark){:host{--bg:var(--ess-bg,#17171a);--line:var(--ess-line,#34343b);--muted:var(--ess-muted,#a5a6ae);color:var(--ess-fg,#ececf0)}}',
    '.box{display:flex;align-items:center;gap:8px;border:1px solid var(--line);border-radius:8px;background:var(--bg);padding:0 10px;height:38px}',
    '.box:focus-within{border-color:var(--b);box-shadow:0 0 0 2px color-mix(in srgb,var(--b) 25%,transparent)}',
    'svg{width:16px;height:16px;flex:none;stroke:var(--muted);fill:none;stroke-width:2;stroke-linecap:round}',
    'input{flex:1;min-width:0;border:0;outline:0;background:transparent;color:inherit;font:inherit;height:100%}',
    'input::-webkit-search-cancel-button{display:none}',
    '.pop{position:absolute;z-index:50;left:0;right:0;top:calc(100% + 6px);background:var(--bg);border:1px solid var(--line);border-radius:10px;box-shadow:0 12px 32px rgba(0,0,0,.18);max-height:70vh;overflow:auto;min-width:min(520px,92vw)}',
    '.pop[hidden]{display:none}',
    '.grp{padding:6px 0;border-top:1px solid var(--line)}.grp:first-child{border-top:0}',
    '.gh{padding:4px 14px;font-size:11px;letter-spacing:.06em;text-transform:uppercase;color:var(--muted)}',
    'a.row{display:block;padding:7px 14px;color:inherit;text-decoration:none}',
    'a.row[aria-selected=true],a.row:hover{background:color-mix(in srgb,var(--b) 10%,transparent)}',
    '.t{font-weight:600}.s{color:var(--muted);font-size:13px;overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}',
    'mark{background:color-mix(in srgb,var(--b) 28%,transparent);color:inherit;border-radius:2px}',
    '.all,.none{display:block;padding:9px 14px;color:var(--b);text-decoration:none;font-weight:600;border-top:1px solid var(--line)}.none{color:var(--muted);font-weight:400;border:0}',
    '.chips{display:flex;flex-wrap:wrap;gap:6px;margin:0 0 14px}.chip{border:1px solid var(--line);background:transparent;color:inherit;border-radius:999px;padding:4px 12px;cursor:pointer;font:inherit}',
    '.chip[aria-pressed=true]{background:var(--b);border-color:var(--b);color:#fff}',
    '.res a.row{padding:10px 0;border-bottom:1px solid var(--line)}.res .u{font-size:12px;color:var(--muted);word-break:break-all}.more{margin-top:14px}',
    'button.more{border:1px solid var(--b);color:var(--b);background:transparent;border-radius:8px;padding:8px 16px;cursor:pointer;font:inherit}'
  ].join('');
  var sheet = null;
  function style(root) {
    try {
      if (!sheet && window.CSSStyleSheet && 'replaceSync' in CSSStyleSheet.prototype) { sheet = new CSSStyleSheet(); sheet.replaceSync(CSS); }
      if (sheet && 'adoptedStyleSheets' in root) { root.adoptedStyleSheets = [sheet]; return; }
    } catch (e) { /* fall through to a style element */ }
    var el = document.createElement('style'); el.textContent = CSS; root.appendChild(el);
  }
  function safe(u) {
    try { var x = new URL(u); return x.protocol === 'https:' && HOSTS.indexOf(x.host) >= 0 ? x.href : ''; } catch (e) { return ''; }
  }
  function track(name, params) {
    try {
      var d = { bubbles: true, composed: true, detail: Object.assign({ name: name }, params) };
      document.dispatchEvent(new CustomEvent('ember:site-search', d));
      if (typeof window.clarity === 'function') window.clarity('event', name);
      if (typeof window.gtag === 'function') window.gtag('event', name === 'site_search' ? 'search' : name, params);
    } catch (e) { /* analytics never breaks search */ }
  }
  /* The site keys each brand's own pages carry, so a box ranks its own site first. */
  var HOME = { embernet: 'embernet,embernet-docs,store', fireball: 'fireball,blog', hotloop: 'hotloop,hotloop-docs', stableworks: 'stableworks' };
  function get(el, q, extra) {
    var u = new URL(API + '/v1/search');
    u.searchParams.set('q', q);
    var home = HOME[el.getAttribute('data-brand')]; if (home) u.searchParams.set('home', home);
    u.searchParams.set('lang', (document.documentElement.lang || 'en').toLowerCase());
    Object.keys(extra || {}).forEach(function (k) { u.searchParams.set(k, extra[k]); });
    return fetch(u, { credentials: 'omit' }).then(function (r) { if (!r.ok) throw new Error(String(r.status)); return r.json(); });
  }
  /* Words the box and the results page say, set by the page in its own language: data-none="No pages match {q}." and so on. */
  function say(el, name, def, q) { var v = el.getAttribute('data-' + name) || def; return q == null ? v : v.replace('{q}', q); }
  function h(tag, cls, html) { var e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; }
  function esc(s) { return String(s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }
  function row(it, withUrl) {
    var href = safe(it.url);
    if (!href) return null;
    var a = h('a', 'row'); a.href = href; a.setAttribute('role', 'option');
    a.appendChild(h('div', 't', it.title));
    if (it.snippet) a.appendChild(h('div', 's', it.snippet));
    if (withUrl) a.appendChild(h('div', 'u', esc(href)));
    a.addEventListener('click', function () { track('site_search_click', { site: it.site, link_url: href }); });
    return a;
  }

  class Box extends HTMLElement {
    connectedCallback() {
      if (this.shadowRoot) return;
      var root = this.attachShadow({ mode: 'open' }); style(root);
      var label = this.getAttribute('data-label') || 'Search every page';
      var box = h('div', 'box', '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/></svg>');
      var input = h('input'); input.type = 'search'; input.autocomplete = 'off'; input.spellcheck = false;
      input.placeholder = this.getAttribute('data-placeholder') || label; input.setAttribute('aria-label', label);
      input.setAttribute('role', 'combobox'); input.setAttribute('aria-expanded', 'false'); input.setAttribute('aria-autocomplete', 'list');
      box.appendChild(input);
      var pop = h('div', 'pop'); pop.hidden = true; pop.setAttribute('role', 'listbox');
      root.append(box, pop);
      var self = this, timer = 0, seq = 0, sel = -1;
      var page = this.getAttribute('data-results-path') || '/search';
      var rows = function () { return Array.prototype.slice.call(pop.querySelectorAll('a.row')); };
      function mark(i) {
        var r = rows(); r.forEach(function (x, j) { x.setAttribute('aria-selected', j === i ? 'true' : 'false'); });
        sel = i; if (r[i]) r[i].scrollIntoView({ block: 'nearest' });
      }
      function close() { pop.hidden = true; input.setAttribute('aria-expanded', 'false'); sel = -1; }
      function go() { var q = input.value.trim(); if (q) { track('site_search', { search_term: q, kind: 'results_page' }); location.href = page + '?q=' + encodeURIComponent(q); } }
      function draw(d, q) {
        pop.textContent = '';
        (d.groups || []).forEach(function (g) {
          var box = h('div', 'grp'); box.appendChild(h('div', 'gh', esc(g.siteName || g.site)));
          g.items.forEach(function (it) { var r = row(it, false); if (r) box.appendChild(r); });
          pop.appendChild(box);
        });
        if (!pop.firstChild) pop.appendChild(h('div', 'none', esc(say(self, 'none', 'No pages match {q}.', q))));
        else { var all = h('a', 'all', esc(say(self, 'all', 'See every result'))); all.href = page + '?q=' + encodeURIComponent(q); pop.appendChild(all); }
        pop.hidden = false; input.setAttribute('aria-expanded', 'true'); sel = -1;
        // A box near the right edge opens its list to the left, so it never runs off the page.
        pop.style.left = ''; pop.style.right = '';
        var rc = pop.getBoundingClientRect();
        if (rc.right > window.innerWidth - 8) { pop.style.left = 'auto'; pop.style.right = '0'; }
      }
      input.addEventListener('input', function () {
        clearTimeout(timer);
        var q = input.value.trim();
        if (q.length < 2) { close(); return; }
        timer = setTimeout(function () {
          var n = ++seq;
          get(self, q, { quick: '1' }).then(function (d) { if (n === seq) { draw(d, q); track('site_search', { search_term: q, kind: 'dropdown' }); } }).catch(close);
        }, 150);
      });
      input.addEventListener('keydown', function (e) {
        var r = rows();
        if (e.key === 'ArrowDown' && r.length) { e.preventDefault(); mark((sel + 1) % r.length); }
        else if (e.key === 'ArrowUp' && r.length) { e.preventDefault(); mark((sel - 1 + r.length) % r.length); }
        else if (e.key === 'Enter') { e.preventDefault(); if (sel >= 0 && r[sel]) r[sel].click(); else go(); }
        else if (e.key === 'Escape') { close(); input.blur(); }
      });
      document.addEventListener('click', function (e) { if (!e.composedPath().includes(self)) close(); });
      document.addEventListener('keydown', function (e) {
        if (e.key === '/' && !/^(input|textarea|select)$/i.test((e.target.tagName || '')) && !e.target.isContentEditable) { e.preventDefault(); input.focus(); }
      });
    }
  }

  var CHIPS = [['', 'All'], ['embernet', 'EmberNet'], ['embernet-docs', 'EmberNet Docs'], ['hotloop', 'HotLoop'], ['hotloop-docs', 'HotLoop Docs'], ['fireball', 'Fireball'], ['blog', 'Blog'], ['stableworks', 'Stable Works'], ['store', 'Store']];
  class Results extends HTMLElement {
    connectedCallback() {
      if (this.shadowRoot) return;
      var root = this.attachShadow({ mode: 'open' }); style(root);
      var p = new URLSearchParams(location.search), q = (p.get('q') || '').trim(), site = p.get('site') || '', offset = 0, self = this;
      var chips = h('div', 'chips'), out = h('div', 'res'), more = h('button', 'more', esc(say(self, 'more', 'Show more'))); more.hidden = true;
      CHIPS.forEach(function (c) {
        var b = h('button', 'chip', esc(c[0] ? c[1] : say(self, 'all-chip', 'All'))); b.type = 'button'; b.setAttribute('aria-pressed', String(c[0] === site));
        b.addEventListener('click', function () { var u = new URL(location.href); if (c[0]) u.searchParams.set('site', c[0]); else u.searchParams.delete('site'); location.href = u.href; });
        chips.appendChild(b);
      });
      root.append(chips, out, more);
      function load() {
        if (q.length < 2) { out.textContent = say(self, 'short', 'Type at least two letters to search.'); return; }
        get(self, q, { limit: '10', offset: String(offset), site: site }).then(function (d) {
          if (offset === 0) { track('site_search', { search_term: q, kind: 'results' }); if (!d.total) out.textContent = say(self, 'none', 'No pages match {q}.', q); }
          (d.groups || []).forEach(function (g) { g.items.forEach(function (it) { var r = row(it, true); if (r) out.appendChild(r); }); });
          offset += 10; more.hidden = offset >= d.total;
        }).catch(function () { out.textContent = say(self, 'error', 'Search is not available right now.'); });
      }
      more.addEventListener('click', load);
      load();
    }
  }
  customElements.define('ember-site-search', Box);
  customElements.define('ember-site-results', Results);
})();
