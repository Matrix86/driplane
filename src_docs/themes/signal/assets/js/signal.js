/* Signal — driplane docs theme. No dependencies; every feature degrades to plain HTML. */
(function () {
  'use strict';

  var doc = document.documentElement;
  var reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)');

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }
  function esc(s) {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  /* ---------- Reveal on scroll ---------- */
  function initReveal() {
    var items = $$('.reveal');
    if (!items.length || !('IntersectionObserver' in window) || reduceMotion.matches) return;
    doc.classList.add('reveal-ready');
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (e) {
        if (e.isIntersecting) { e.target.classList.add('in'); io.unobserve(e.target); }
      });
    }, { rootMargin: '0px 0px -8% 0px', threshold: 0.08 });
    items.forEach(function (el) { io.observe(el); });
  }

  /* ---------- driplane rule syntax ---------- */
  var RULE_RE = /(^\s*#.*$)|("(?:[^"\\]|\\.)*")|(@[A-Za-z_]\w*)|(![A-Za-z_]\w*)(?=\s*\()|([A-Za-z_]\w*)(?=\s*\()|(<)([A-Za-z_]\w*)(?=\s*:)|([A-Za-z_]\w*)(?=\s*=>)|(=>|\||;)/gm;

  function looksLikeRule(text) {
    return /=>|\|\s*[A-Za-z_@!]|<[A-Za-z_]\w*\s*:/.test(text);
  }

  function highlightRule(text) {
    var out = '', last = 0, m;
    RULE_RE.lastIndex = 0;
    while ((m = RULE_RE.exec(text)) !== null) {
      if (m[0] === '') { RULE_RE.lastIndex++; continue; }
      out += esc(text.slice(last, m.index));
      if (m[1]) out += '<span class="tk-com">' + esc(m[1]) + '</span>';
      else if (m[2]) out += '<span class="tk-str">' + esc(m[2]) + '</span>';
      else if (m[3]) out += '<span class="tk-ref">' + esc(m[3]) + '</span>';
      else if (m[4]) out += '<span class="tk-neg">!</span><span class="tk-fn">' + esc(m[4].slice(1)) + '</span>';
      else if (m[5]) out += '<span class="tk-fn">' + esc(m[5]) + '</span>';
      else if (m[6]) out += '&lt;<span class="tk-fn">' + esc(m[7]) + '</span>';
      else if (m[8]) out += '<span class="tk-rule">' + esc(m[8]) + '</span>';
      else if (m[9]) out += '<span class="tk-op">' + esc(m[9]) + '</span>';
      last = RULE_RE.lastIndex;
    }
    return out + esc(text.slice(last));
  }

  function initRuleSyntax() {
    $$('.window .ln').forEach(function (el) { el.innerHTML = highlightRule(el.textContent); });
    $$('.prose pre > code:not([class]), .prose pre > code.language-driplane, .notice code, .prose blockquote code').forEach(function (el) {
      var text = el.textContent;
      if (!looksLikeRule(text)) return;
      el.innerHTML = highlightRule(text);
      if (el.closest('.notice.example')) el.classList.add('rule-code');
    });
  }

  /* ---------- Copy buttons ---------- */
  var COPY_ICONS =
    '<svg class="i-copy" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><rect x="9" y="9" width="11" height="11" rx="2"></rect><path d="M5 15V5a2 2 0 0 1 2-2h10"></path></svg>' +
    '<svg class="i-check" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7"></path></svg>';

  function copyText(text, btn) {
    var done = function () {
      btn.classList.add('done');
      var label = btn.querySelector('.label');
      if (label) label.textContent = 'Copied';
      setTimeout(function () {
        btn.classList.remove('done');
        if (label) label.textContent = 'Copy';
      }, 1600);
    };
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(done);
    } else {
      var ta = document.createElement('textarea');
      ta.value = text; ta.style.position = 'fixed'; ta.style.opacity = '0';
      document.body.appendChild(ta); ta.select();
      try { document.execCommand('copy'); done(); } catch (e) { /* ignore */ }
      document.body.removeChild(ta);
    }
  }

  function initCopy() {
    $$('.prose pre').forEach(function (pre) {
      var host = pre.closest('.highlight') || pre;
      if (host.parentNode.classList.contains('code-block')) return;
      var wrap = document.createElement('div');
      wrap.className = 'code-block';
      host.parentNode.insertBefore(wrap, host);
      wrap.appendChild(host);
      var btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'copy-btn';
      btn.innerHTML = COPY_ICONS + '<span class="label">Copy</span>';
      btn.addEventListener('click', function () {
        // with line numbers in a table, copy only the code column
        var code = host.querySelector('td:last-child code') || pre.querySelector('code') || pre;
        copyText(code.innerText.replace(/\n$/, ''), btn);
      });
      wrap.appendChild(btn);
    });
    $$('[data-copy]').forEach(function (btn) {
      btn.addEventListener('click', function () { copyText(btn.getAttribute('data-copy'), btn); });
    });
  }

  /* ---------- Search ---------- */
  function initSearch() {
    var input = $('#search-input');
    var list = $('#search-results');
    if (!input || !list) return;
    var index = null, loading = null, results = [], active = -1;

    function load() {
      if (index) return Promise.resolve(index);
      if (!loading) {
        loading = fetch(input.getAttribute('data-index'))
          .then(function (r) { return r.json(); })
          .then(function (data) {
            index = data.map(function (d) {
              return { t: d.t, u: d.u, s: d.s || '', c: d.c || '', tl: (d.t || '').toLowerCase(), cl: (d.c || '').toLowerCase() };
            });
            return index;
          })
          .catch(function () { loading = null; return []; });
      }
      return loading;
    }

    function score(item, terms) {
      var s = 0;
      for (var i = 0; i < terms.length; i++) {
        var t = terms[i], ts = 0;
        if (item.tl === t) ts += 100;
        else if (item.tl.indexOf(t) === 0) ts += 40;
        else if (item.tl.indexOf(t) > -1) ts += 20;
        if (item.s.toLowerCase().indexOf(t) > -1) ts += 4;
        var c = item.cl.indexOf(t);
        if (c > -1) ts += 6 + Math.max(0, 4 - c / 500);
        if (!ts) return 0;
        s += ts;
      }
      return s;
    }

    function snippet(item, terms) {
      var pos = -1;
      for (var i = 0; i < terms.length && pos < 0; i++) pos = item.cl.indexOf(terms[i]);
      var start = Math.max(0, pos - 40);
      var text = item.c.slice(start, start + 140).replace(/\s+/g, ' ');
      var html = esc(text);
      terms.forEach(function (t) {
        if (t.length < 2) return;
        html = html.replace(new RegExp('(' + t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + ')', 'ig'), '<mark>$1</mark>');
      });
      return (start > 0 ? '… ' : '') + html + '…';
    }

    function setActive(i) {
      var items = $$('li[role="option"]', list);
      items.forEach(function (li, n) { li.setAttribute('aria-selected', n === i ? 'true' : 'false'); });
      active = i;
      if (items[i]) {
        input.setAttribute('aria-activedescendant', items[i].id);
        var li = items[i];
        if (li.offsetTop < list.scrollTop) list.scrollTop = li.offsetTop;
        else if (li.offsetTop + li.offsetHeight > list.scrollTop + list.clientHeight) list.scrollTop = li.offsetTop + li.offsetHeight - list.clientHeight;
      } else {
        input.removeAttribute('aria-activedescendant');
      }
    }

    function render(q) {
      var terms = q.toLowerCase().split(/\s+/).filter(Boolean);
      if (!terms.length) { close(); return; }
      results = index
        .map(function (it) { return { it: it, s: score(it, terms) }; })
        .filter(function (r) { return r.s > 0; })
        .sort(function (a, b) { return b.s - a.s; })
        .slice(0, 8);
      if (!results.length) {
        list.innerHTML = '<li class="empty" role="presentation">No results for “' + esc(q) + '”</li>';
      } else {
        list.innerHTML = results.map(function (r, n) {
          return '<li role="option" id="sr-' + n + '" aria-selected="false"><a href="' + esc(r.it.u) + '" tabindex="-1">' +
            (r.it.s ? '<span class="r-sec">' + esc(r.it.s) + '</span>' : '') +
            '<span class="r-title">' + esc(r.it.t) + '</span>' +
            '<span class="r-snip">' + snippet(r.it, terms) + '</span></a></li>';
        }).join('');
      }
      list.hidden = false;
      input.setAttribute('aria-expanded', 'true');
      setActive(results.length ? 0 : -1);
    }

    function close() {
      list.hidden = true;
      input.setAttribute('aria-expanded', 'false');
      setActive(-1);
    }

    input.addEventListener('focus', load);
    input.addEventListener('input', function () {
      var q = input.value.trim();
      load().then(function () { if (input.value.trim() === q) render(q); });
    });
    input.addEventListener('keydown', function (e) {
      var n = $$('li[role="option"]', list).length;
      if (e.key === 'ArrowDown' && n) { e.preventDefault(); setActive((active + 1) % n); }
      else if (e.key === 'ArrowUp' && n) { e.preventDefault(); setActive((active - 1 + n) % n); }
      else if (e.key === 'Enter' && active > -1 && results[active]) { e.preventDefault(); window.location.href = results[active].it.u; }
      else if (e.key === 'Escape') { close(); input.blur(); }
    });
    document.addEventListener('click', function (e) {
      if (!e.target.closest('.search')) close();
    });
    document.addEventListener('keydown', function (e) {
      var tag = (e.target.tagName || '').toLowerCase();
      if (e.key === '/' && tag !== 'input' && tag !== 'textarea' && !e.target.isContentEditable) {
        e.preventDefault();
        input.focus();
      }
    });
  }

  /* ---------- Table of contents: active section ---------- */
  function initToc() {
    var links = $$('.toc-list a');
    var marker = $('.toc-marker');
    if (!links.length || !('IntersectionObserver' in window)) return;
    var map = {};
    var heads = links.map(function (a) {
      var id = decodeURIComponent(a.getAttribute('href').slice(1));
      map[id] = a;
      return document.getElementById(id);
    }).filter(Boolean);

    var current = null;
    function activate(a) {
      if (!a || a === current) return;
      if (current) current.classList.remove('active');
      a.classList.add('active');
      current = a;
      if (marker) {
        marker.style.opacity = '1';
        marker.style.height = a.offsetHeight + 'px';
        marker.style.transform = 'translateY(' + a.offsetTop + 'px)';
      }
    }

    var visible = {};
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (e) { visible[e.target.id] = e.isIntersecting; });
      for (var i = 0; i < heads.length; i++) {
        if (visible[heads[i].id]) { activate(map[heads[i].id]); return; }
      }
    }, { rootMargin: '-80px 0px -60% 0px' });
    heads.forEach(function (h) { io.observe(h); });
    activate(links[0]);
  }

  /* ---------- Mobile navigation ---------- */
  function initMenu() {
    var btn = $('#menu-btn');
    if (!btn) return;
    btn.addEventListener('click', function () {
      var open = document.body.classList.toggle('nav-open');
      btn.setAttribute('aria-expanded', open ? 'true' : 'false');
    });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && document.body.classList.contains('nav-open')) {
        document.body.classList.remove('nav-open');
        btn.setAttribute('aria-expanded', 'false');
        btn.focus();
      }
    });
    // keep the current page visible inside the sidebar, without scrolling the page
    var sidebar = $('.sidebar');
    var current = $('.sidebar a[aria-current="page"]');
    if (sidebar && current) sidebar.scrollTop = Math.max(0, current.offsetTop - sidebar.clientHeight / 2);
  }

  function init() {
    initRuleSyntax();
    initCopy();
    initSearch();
    initToc();
    initMenu();
    initReveal();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
