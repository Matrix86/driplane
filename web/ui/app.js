/* driplane web UI
 *
 * One page, four views (overview, editor, pipelines, logs) switched by the
 * URL hash. Everything that comes from the API -- rule names, file names,
 * log lines -- is operator- or attacker-controlled text, so every node is
 * built with createElement/textContent (see el() below) and nothing is ever
 * assigned through innerHTML.
 */
(function () {
  'use strict';

  // ---------------------------------------------------------------- auth

  // The token comes from the sign-in form, or once from the query string
  // (the link the daemon prints at startup). It lives in sessionStorage, or
  // in localStorage when "Keep me signed in" is ticked, and never stays in
  // the address bar.
  var TOKEN_KEY = 'driplane-token';
  var params = new URLSearchParams(window.location.search);
  if (params.get('token')) {
    sessionStorage.setItem(TOKEN_KEY, params.get('token'));
    history.replaceState(null, '', window.location.pathname + window.location.hash);
  }
  var token = sessionStorage.getItem(TOKEN_KEY) || localStorage.getItem(TOKEN_KEY) || '';

  function forgetToken() {
    token = '';
    sessionStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(TOKEN_KEY);
  }

  function api(method, path, body) {
    var opts = {
      method: method,
      headers: { 'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json' }
    };
    if (body !== undefined) { opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (res) {
      if (res.status === 401) {
        lock('The token is no longer accepted. Sign in again.');
        throw new Error('Not signed in.');
      }
      if (res.status === 204) { return null; }
      return res.json().then(function (data) {
        if (!res.ok) { throw new Error(data.error || ('HTTP ' + res.status)); }
        return data;
      });
    });
  }

  // ------------------------------------------------------------- helpers

  function $(id) { return document.getElementById(id); }

  // el builds an element. attrs keys starting with "on" become listeners,
  // "text" sets textContent, everything else is set as an attribute.
  // children may be nodes or strings (always inserted as text).
  function el(tag, attrs, children) {
    var node = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      var v = attrs[k];
      if (v === undefined || v === null || v === false) { return; }
      if (k === 'text') { node.textContent = v; }
      else if (k === 'className') { node.className = v; }
      else if (k.indexOf('on') === 0) { node.addEventListener(k.slice(2), v); }
      else { node.setAttribute(k, v === true ? '' : v); }
    });
    (children || []).forEach(function (c) {
      if (c === null || c === undefined) { return; }
      node.appendChild(typeof c === 'string' ? document.createTextNode(c) : c);
    });
    return node;
  }

  function fmtNum(n) { return (n || 0).toLocaleString('en-US'); }

  function basename(p) {
    var parts = String(p || '').split(/[\\/]/);
    return parts[parts.length - 1];
  }

  // Node names carry the factory suffix ("rssfeeder", "textfilter").
  function shortName(name) { return String(name || '').replace(/(feeder|filter)$/, ''); }

  function relTime(ms) {
    if (!ms) { return 'never'; }
    var s = Math.max(0, Math.round((Date.now() - ms) / 1000));
    if (s < 2) { return 'just now'; }
    if (s < 60) { return s + ' s ago'; }
    if (s < 3600) { return Math.floor(s / 60) + ' min ago'; }
    if (s < 86400) { return Math.floor(s / 3600) + ' h ago'; }
    return new Date(ms).toLocaleDateString();
  }

  function duration(ms) {
    var s = Math.max(0, Math.floor(ms / 1000));
    var d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
    if (d) { return d + 'd ' + (h < 10 ? '0' : '') + h + 'h'; }
    if (h) { return h + 'h ' + (m < 10 ? '0' : '') + m + 'm'; }
    return m + 'm';
  }

  function clock(iso) {
    if (!iso) { return '-'; }
    var d = new Date(iso);
    if (isNaN(d)) { return '-'; }
    return d.toLocaleTimeString([], { hour12: false });
  }

  function replaceChildren(node, children) {
    node.replaceChildren.apply(node, children);
  }

  // syncChildren puts nodes in parent in order, moving only what is out of
  // place, so a focused row is not detached by a refresh.
  function syncChildren(parent, nodes) {
    nodes.forEach(function (n, i) {
      if (parent.children[i] !== n) { parent.insertBefore(n, parent.children[i] || null); }
    });
    while (parent.children.length > nodes.length) { parent.lastElementChild.remove(); }
  }

  // ---------------------------------------------------------- live values

  var reducedMotion = window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : { matches: false };

  function motion() { return !reducedMotion.matches && !document.hidden; }

  // flash restarts a one-shot CSS animation class on node.
  function flash(node, cls) {
    if (!motion()) { return; }
    node.classList.remove(cls);
    void node.offsetWidth;
    node.classList.add(cls);
  }

  // setNum shows value in node. A change after the first one counts up to
  // the new value and, when it grew, flashes the node.
  function setNum(node, value, format) {
    format = format || fmtNum;
    value = value || 0;
    var had = node.dataset.num !== undefined;
    var prev = had ? Number(node.dataset.num) : value;
    var prevFormat = node._format;
    node.dataset.num = String(value);
    node._format = format;
    if (node._tween) { cancelAnimationFrame(node._tween); node._tween = null; }
    if (!had || prev === value || !motion() || prevFormat !== format) {
      node.textContent = format(value);
      return;
    }
    if (value > prev) { flash(node, 'bump'); }
    var start = performance.now();
    function step(now) {
      var p = Math.min(1, (now - start) / 500);
      var eased = 1 - Math.pow(1 - p, 3);
      node.textContent = format(Math.round(prev + (value - prev) * eased));
      node._tween = p < 1 ? requestAnimationFrame(step) : null;
    }
    node._tween = requestAnimationFrame(step);
  }

  // setText replaces the text of node and flashes it when it changed.
  function setText(node, text) {
    if (node.textContent === text) { return; }
    var had = node.textContent !== '' && node.textContent !== '-';
    node.textContent = text;
    if (had) { flash(node, 'bump'); }
  }

  // setRel shows a relative time ("12 s ago") that the 1s ticker keeps
  // current; a newer timestamp flashes the node.
  function setRel(node, ms, prefix) {
    var prev = Number(node.dataset.ts || 0);
    node.dataset.ts = String(ms || 0);
    node.dataset.prefix = prefix || '';
    node.textContent = (prefix || '') + relTime(ms);
    if (prev && ms > prev) { flash(node, 'fresh'); }
  }

  function tickTimes() {
    document.querySelectorAll('[data-ts]').forEach(function (n) {
      if (n.offsetParent === null) { return; }
      n.textContent = n.dataset.prefix + relTime(Number(n.dataset.ts));
    });
  }

  var SVG_NS = 'http://www.w3.org/2000/svg';
  function svgEl(tag, attrs) {
    var node = document.createElementNS(SVG_NS, tag);
    Object.keys(attrs || {}).forEach(function (k) { node.setAttribute(k, attrs[k]); });
    return node;
  }

  // sparkline draws values as an area chart in a 120x28 viewBox.
  function sparkline(svg, values) {
    var w = 120, h = 28;
    var max = Math.max.apply(null, values.concat([1]));
    var step = values.length > 1 ? w / (values.length - 1) : w;
    var pts = values.map(function (v, i) {
      return (i * step).toFixed(1) + ',' + (h - 2 - (v / max) * (h - 4)).toFixed(1);
    });
    if (pts.length < 2) { replaceChildren(svg, []); return; }
    replaceChildren(svg, [
      svgEl('path', { class: 'area', d: 'M0,' + h + ' L' + pts.join(' L') + ' L' + w + ',' + h + ' Z' }),
      svgEl('polyline', { class: 'line', points: pts.join(' ') })
    ]);
  }

  // activityBars draws one bar per sample in a 60x18 viewBox.
  function activityBars(svg, values) {
    var w = 60, h = 18, n = values.length;
    var max = Math.max.apply(null, values.concat([1]));
    var bw = w / Math.max(n, 1);
    replaceChildren(svg, values.map(function (v, i) {
      var bh = v ? Math.max(2, (v / max) * h) : 1;
      return svgEl('rect', { x: (i * bw + 0.5).toFixed(1), y: (h - bh).toFixed(1), width: Math.max(bw - 1, 0.5).toFixed(1), height: bh.toFixed(1), class: v ? 'on' : 'off' });
    }));
  }

  var toastTimer = null;
  function toast(message, isError) {
    var t = $('toast');
    t.textContent = message;
    t.className = 'toast' + (isError ? ' error' : '');
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { t.hidden = true; }, isError ? 8000 : 4000);
  }

  // --------------------------------------------------------------- state

  var state = {
    view: null,
    status: null,
    meta: { filters: [], feeders: [], kinds: [] },
    logs: [],            // {time, level, message, rule}
    logsConnected: false,
    // editor
    kind: null, name: null, mtime: null, dirty: false, pendingJump: null,
    // pipelines
    pl: { file: null, name: null, sel: 0, sourceKey: null, built: null },
    // logs view
    lg: { off: {}, rule: '', search: '', paused: false, pausedAt: 0 }
  };

  // ------------------------------------------------------------- routing

  function parseHash() {
    var parts = window.location.hash.replace(/^#\/?/, '').split('/').map(function (p) {
      try { return decodeURIComponent(p); } catch (e) { return p; }
    });
    return { view: parts[0] || 'overview', args: parts.slice(1) };
  }

  function go(hash) {
    if (window.location.hash === hash) { route(); } else { window.location.hash = hash; }
  }

  var views = ['overview', 'editor', 'pipelines', 'logs'];

  function route() {
    var r = parseHash();
    if (views.indexOf(r.view) < 0) { r.view = 'overview'; }
    var changed = state.view !== r.view;
    views.forEach(function (v) { $('view-' + v).hidden = v !== r.view; });
    state.view = r.view;
    if (changed) { flash($('view-' + r.view), 'view-enter'); }
    document.querySelectorAll('.tabs a').forEach(function (a) {
      if (a.dataset.view === r.view) { a.setAttribute('aria-current', 'page'); } else { a.removeAttribute('aria-current'); }
    });

    if (r.view === 'overview') { renderOverview(); renderMiniLog(); }
    if (r.view === 'editor') {
      editor.refresh();
      if (r.args.length >= 2 && (r.args[0] !== state.kind || r.args[1] !== state.name)) {
        open(r.args[0], r.args[1]);
      } else if (state.pendingJump) {
        jumpToRule(state.pendingJump);
        state.pendingJump = null;
        editor.focus();
      }
    }
    if (r.view === 'pipelines') {
      state.pl.file = r.args[0] || null;
      state.pl.name = r.args[1] || null;
      renderPipelines();
    }
    if (r.view === 'logs') { renderLogs(true); }
  }

  window.addEventListener('hashchange', route);
  window.addEventListener('beforeunload', function (e) {
    if (state.dirty) { e.preventDefault(); e.returnValue = ''; }
  });

  // -------------------------------------------------------------- status

  function ruleKey(r) { return basename(r.file) + '/' + r.name; }

  function ruleState(r) {
    if (!r.has_feeder) { return { cls: 'callable', label: 'Callable' }; }
    if (r.running) { return { cls: 'running', label: 'Running' }; }
    if (state.status && state.status.paused) { return { cls: 'paused', label: 'Paused' }; }
    return { cls: 'stopped', label: 'Stopped' };
  }

  function ruleSummary(r) {
    var nodes = r.nodes || [];
    var feeder = nodes.filter(function (n) { return n.kind === 'feeder'; })[0];
    var filters = nodes.filter(function (n) { return n.kind === 'filter'; });
    var last = 0;
    nodes.forEach(function (n) { if ((n.last || 0) > last) { last = n.last; } });
    return {
      feeder: feeder ? shortName(feeder.name) : null,
      messages: feeder ? feeder.in : (filters[0] ? filters[0].in : 0),
      errors: filters.reduce(function (a, n) { return a + (n.errors || 0); }, 0),
      last: feeder ? (feeder.last || 0) : last
    };
  }

  function statusDot(cls, label) {
    return el('span', { className: 'status ' + cls }, [el('span', { className: 'dot' }), label]);
  }

  var statusFailures = 0;

  // History of message counters, one sample per poll, for the rates and
  // sparklines. Counters restart at zero on reload: negative steps count
  // as zero.
  var HISTORY = 60;
  var samples = { t: [], msgs: [], errs: [], rules: {} };

  function recordHistory(status) {
    var now = Date.now();
    var last = samples.t[samples.t.length - 1];
    if (last && now - last > 10000) {
      // the tab was hidden and polling stopped: the gap is not a rate
      samples = { t: [], msgs: [], errs: [], rules: {} };
    }
    var totalIn = 0, totalErr = 0, seen = {};
    (status.rules || []).forEach(function (r) {
      var s = ruleSummary(r);
      var key = ruleKey(r);
      if (r.has_feeder) { totalIn += s.messages; }
      totalErr += s.errors;
      seen[key] = true;
      var h = samples.rules[key] || (samples.rules[key] = []);
      h.push(s.messages);
      if (h.length > HISTORY + 1) { h.shift(); }
    });
    Object.keys(samples.rules).forEach(function (k) { if (!seen[k]) { delete samples.rules[k]; } });
    samples.t.push(now);
    samples.msgs.push(totalIn);
    samples.errs.push(totalErr);
    if (samples.t.length > HISTORY + 1) { samples.t.shift(); samples.msgs.shift(); samples.errs.shift(); }
  }

  function deltas(series) {
    var out = [];
    for (var i = 1; i < series.length; i++) { out.push(Math.max(0, series[i] - series[i - 1])); }
    return out;
  }

  // bucket sums every n values: a feeder slower than the poll otherwise
  // draws a 0/1 zig-zag.
  function bucket(values, n) {
    var out = [];
    for (var i = values.length % n; i < values.length; i += n) {
      out.push(values.slice(i, i + n).reduce(function (a, b) { return a + b; }, 0));
    }
    return out;
  }

  // perMinute is the rate of series over the sampled window.
  function perMinute(series) {
    var n = samples.t.length;
    if (n < 2) { return 0; }
    var secs = (samples.t[n - 1] - samples.t[0]) / 1000;
    var sum = deltas(series).reduce(function (a, b) { return a + b; }, 0);
    return secs > 0 ? (sum / secs) * 60 : 0;
  }

  function fmtRate(v) {
    if (!v) { return '0/min'; }
    if (v < 10) { return v.toFixed(1) + '/min'; }
    return fmtNum(Math.round(v)) + '/min';
  }

  // Polling is fast while the page is visible and stops while it is not.
  var POLL_MS = 1000;
  var pollTimer = null;

  function schedulePoll() {
    clearTimeout(pollTimer);
    if (document.hidden || !token) { return; }
    pollTimer = setTimeout(function () { refreshStatus().then(schedulePoll); }, POLL_MS);
  }

  document.addEventListener('visibilitychange', function () {
    if (!token) { return; }
    if (!document.hidden) { refreshStatus().then(schedulePoll); }
    else { clearTimeout(pollTimer); }
  });

  function refreshStatus() {
    return api('GET', 'api/status').then(function (status) {
      statusFailures = 0;
      state.status = status;
      recordHistory(status);
      renderHeader();
      if (state.view === 'overview') { renderOverview(); }
      if (state.view === 'pipelines') { renderPipelines(); }
      updateLogRuleOptions();
    }).catch(function () {
      statusFailures += 1;
      // A few misses in a row: show "unreachable" instead of freezing on
      // the last good snapshot, which would look like an idle daemon.
      if (statusFailures >= 3) {
        var pill = $('state');
        pill.className = 'pill unreachable';
        pill.querySelector('.label').textContent = 'unreachable';
        pill.querySelector('.extra').textContent = '';
      }
    });
  }

  function renderHeader() {
    var st = state.status;
    var pill = $('state');
    var label = st.paused && st.state === 'stopped' ? 'paused' : st.state;
    pill.className = 'pill ' + label;
    pill.querySelector('.label').textContent = label.charAt(0).toUpperCase() + label.slice(1);
    var rules = st.rules || [];
    var feeders = rules.filter(function (r) { return r.has_feeder; });
    var running = feeders.filter(function (r) { return r.running; });
    pill.querySelector('.extra').textContent = '· ' + rules.length + ' rules · ' + running.length + '/' + feeders.length + ' feeders';

    var pause = $('btn-pause');
    pause.textContent = st.paused ? 'Resume feeders' : 'Pause feeders';

    var banner = $('banner');
    if (st.state === 'error' && st.error) {
      banner.textContent = 'The rule set failed to load. Fix it and reload.\n' + st.error;
      banner.hidden = false;
    } else {
      banner.hidden = true;
    }
  }

  // /api/reload, /api/start and /api/stop only *request* the action: the
  // daemon rebuilds asynchronously, so ok:true means "accepted", not
  // "succeeded". The outcome shows in the state pill on the next poll.
  function action(path, label) {
    return api('POST', path, {}).then(function (res) {
      if (res.ok) { toast(label + ' requested. Watch the state indicator.', false); }
      else { toast(res.error, true); }
      setTimeout(refreshStatus, 400);
    }).catch(function (err) { toast(err.message, true); });
  }

  $('btn-reload').onclick = function () { action('api/reload', 'Reload'); };
  $('btn-pause').onclick = function () {
    if (state.status && state.status.paused) { action('api/start', 'Resume'); }
    else { action('api/stop', 'Pause'); }
  };

  // ------------------------------------------------------------ overview

  function renderOverviewSub() {
    var st = state.status;
    if (!st) { return; }
    var sub = [];
    if (st.loaded_at) { sub.push('Rules loaded ' + relTime(Date.parse(st.loaded_at))); }
    if (st.started_at) { sub.push('up ' + duration(Date.now() - Date.parse(st.started_at))); }
    $('ov-sub').textContent = sub.join(' \u00b7 ');
  }

  // Overview rows are kept by rule and updated in place, so counters can
  // animate and a focused link survives the poll.
  var ovRows = {};

  function overviewRow(r) {
    var key = ruleKey(r);
    var row = ovRows[key];
    if (!row) {
      var href = '#/pipelines/' + encodeURIComponent(basename(r.file)) + '/' + encodeURIComponent(r.name);
      row = {
        name: el('a', { href: href }),
        feeder: el('td', { className: 'feeder' }),
        file: el('td', { className: 'file' }),
        state: el('td'),
        last: el('td', { className: 'muted' }),
        activity: svgEl('svg', { class: 'bars', viewBox: '0 0 60 18', preserveAspectRatio: 'none', 'aria-hidden': 'true' }),
        msgs: el('td', { className: 'num' }),
        errs: el('td', { className: 'num' })
      };
      row.tr = el('tr', { className: 'clickable' + (Object.keys(ovRows).length ? ' enter' : ''), onclick: function (e) { if (e.target.tagName !== 'A') { go(href); } } }, [
        el('th', { scope: 'row' }, [row.name]),
        row.feeder, row.file, row.state, row.last,
        el('td', { className: 'activity' }, [row.activity]),
        row.msgs, row.errs
      ]);
      ovRows[key] = row;
    }
    var s = ruleSummary(r);
    var rs = ruleState(r);
    row.name.textContent = (r.has_feeder ? '' : '@') + r.name;
    row.feeder.textContent = s.feeder || 'called by other rules';
    row.file.textContent = basename(r.file);
    if (row.state.dataset.label !== rs.label) {
      var changed = row.state.dataset.label !== undefined;
      row.state.dataset.label = rs.label;
      replaceChildren(row.state, [statusDot(rs.cls, rs.label)]);
      if (changed) { flash(row.state, 'bump'); }
    }
    setRel(row.last, s.last);
    var h = samples.rules[key] || [];
    var d = deltas(h);
    while (d.length < 30) { d.unshift(0); }
    activityBars(row.activity, d.slice(-30));
    setNum(row.msgs, s.messages);
    setNum(row.errs, s.errors);
    row.errs.className = 'num' + (s.errors ? ' bad' : '');
    return row.tr;
  }

  function renderOverview() {
    var st = state.status;
    if (!st) { return; }
    var rules = st.rules || [];
    var feeders = rules.filter(function (r) { return r.has_feeder; });
    var running = feeders.filter(function (r) { return r.running; });
    var totalIn = samples.msgs[samples.msgs.length - 1] || 0;
    var totalErr = samples.errs[samples.errs.length - 1] || 0;

    setNum($('st-rules'), rules.length);
    setText($('st-feeders'), running.length + ' / ' + feeders.length);
    setNum($('st-in'), totalIn);
    setNum($('st-errors'), totalErr);
    $('st-errors').classList.toggle('bad', totalErr > 0);

    var inSeries = deltas(samples.msgs), errSeries = deltas(samples.errs);
    while (inSeries.length < HISTORY) { inSeries.unshift(0); errSeries.unshift(0); }
    sparkline($('st-in-spark'), bucket(inSeries, 3));
    sparkline($('st-err-spark'), bucket(errSeries, 3));
    $('st-in-rate').textContent = fmtRate(perMinute(samples.msgs));
    $('st-err-rate').textContent = fmtRate(perMinute(samples.errs));
    $('st-feeders-sub').textContent = st.paused ? 'paused' : (feeders.length - running.length ? (feeders.length - running.length) + ' not running' : 'all running');
    $('st-rules-sub').textContent = (rules.length - feeders.length) + ' callable';

    renderOverviewSub();

    var q = $('ov-filter').value.trim().toLowerCase();
    var live = {};
    var rows = rules.filter(function (r) {
      live[ruleKey(r)] = true;
      if (!q) { return true; }
      var s = ruleSummary(r);
      return (r.name + ' ' + basename(r.file) + ' ' + (s.feeder || '')).toLowerCase().indexOf(q) >= 0;
    }).map(overviewRow);
    Object.keys(ovRows).forEach(function (k) { if (!live[k]) { delete ovRows[k]; } });
    syncChildren(document.querySelector('#ov-rules tbody'), rows);
    $('ov-empty').hidden = rows.length > 0;
    $('ov-empty').textContent = rules.length ? 'No rules match the filter.' : 'No rules loaded.';
  }

  $('ov-filter').addEventListener('input', renderOverview);
  $('ov-new').onclick = function () {
    go('#/editor');
    startCreate('rules');
  };

  // ------------------------------------------------------------- editor

  var editor = CodeMirror.fromTextArea($('code'), {
    theme: 'driplane',
    lineNumbers: true,
    mode: 'driplane-rule',
    extraKeys: {
      'Ctrl-S': function () { save(); },
      'Cmd-S': function () { save(); },
      'Ctrl-Space': 'autocomplete'
    },
    hintOptions: { hint: hints }
  });

  function hints(cm) {
    var cur = cm.getCursor();
    var line = cm.getLine(cur.line).slice(0, cur.ch);
    var word = (line.match(/[a-zA-Z_\d-]*$/) || [''])[0];
    var list = state.meta.filters;
    if (/<\s*[a-zA-Z_\d-]*$/.test(line)) { list = state.meta.feeders; }
    list = list.filter(function (n) { return n.indexOf(word) === 0; });
    return { list: list, from: CodeMirror.Pos(cur.line, cur.ch - word.length), to: cur };
  }

  var errorLine = null;
  function diagnostics(message, kind) {
    var box = $('diagnostics');
    box.textContent = message || '';
    box.className = 'diagnostics' + (kind ? ' ' + kind : '');
    if (errorLine !== null) {
      editor.removeLineClass(errorLine, 'background', 'cm-error-line');
      errorLine = null;
    }
    // Parser errors carry "line:column"; highlight that line.
    if (kind === 'error' && state.kind === 'rules') {
      var m = /(?:^|:)\s*(\d+):(\d+):/.exec(message || '');
      if (m) {
        var line = parseInt(m[1], 10) - 1;
        if (line >= 0 && line < editor.lineCount()) {
          errorLine = editor.addLineClass(line, 'background', 'cm-error-line');
        }
      }
    }
  }

  function markDirty(dirty) {
    state.dirty = dirty;
    $('dirty').hidden = !dirty;
    var active = document.querySelector('#tree li.active');
    if (active) { active.classList.toggle('dirty', dirty); }
  }

  function kindLabel(kind) {
    if (kind === 'js') { return 'JS plugins'; }
    return kind.charAt(0).toUpperCase() + kind.slice(1);
  }

  // One <section> per configured kind (general.templates_path and
  // general.js_path are optional, so the server may only expose "rules").
  var KIND_ORDER = ['rules', 'templates', 'js'];
  function buildTreeSections(kinds) {
    kinds = (kinds || []).slice().sort(function (a, b) {
      var ia = KIND_ORDER.indexOf(a), ib = KIND_ORDER.indexOf(b);
      return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib);
    });
    var sections = kinds.map(function (kind) {
      return el('section', { 'data-kind': kind }, [
        el('h2', {}, [
          kindLabel(kind),
          el('button', { type: 'button', 'aria-label': 'New file in ' + kindLabel(kind).toLowerCase(), text: '+', onclick: function () { startCreate(kind); } })
        ]),
        el('div', { className: 'new-slot' }),
        el('ul')
      ]);
    });
    replaceChildren($('tree'), sections);
  }

  function loadTree() {
    (state.meta.kinds || []).forEach(function (kind) {
      api('GET', 'api/files?kind=' + kind).then(function (files) {
        var ul = document.querySelector('#tree section[data-kind="' + kind + '"] ul');
        if (!ul) { return; }
        var items = (files || []).map(function (f) {
          var active = state.kind === kind && state.name === f.name;
          var li = el('li', { className: active ? 'active' + (state.dirty ? ' dirty' : '') : '' }, [
            el('button', { type: 'button', className: 'name', text: f.name, title: f.name, onclick: function () { go('#/editor/' + kind + '/' + encodeURIComponent(f.name)); } }),
            el('button', { type: 'button', className: 'delete', text: '\u00d7', 'aria-label': 'Delete ' + f.name, onclick: function () { remove(kind, f.name); } })
          ]);
          return li;
        });
        replaceChildren(ul, items);
      }).catch(function (err) { diagnostics(err.message, 'error'); });
    });
  }

  // startCreate shows an inline name field at the top of a tree section.
  function startCreate(kind) {
    var slot = document.querySelector('#tree section[data-kind="' + kind + '"] .new-slot');
    if (!slot) { return; }
    var ext = kind === 'rules' ? '.rule' : (kind === 'js' ? '.js' : '');
    var input = el('input', { type: 'text', 'aria-label': 'New file name', placeholder: 'name' + ext, spellcheck: 'false' });
    var done = false;
    function finish(commit) {
      if (done) { return; }
      done = true;
      var name = input.value.trim();
      replaceChildren(slot, []);
      if (!commit || !name) { return; }
      if (ext && name.indexOf('.') < 0) { name += ext; }
      api('POST', 'api/files/' + kind, { name: name, content: '' }).then(function () {
        loadTree();
        go('#/editor/' + kind + '/' + encodeURIComponent(name));
      }).catch(function (err) { diagnostics(err.message, 'error'); });
    }
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter') { e.preventDefault(); finish(true); }
      if (e.key === 'Escape') { e.preventDefault(); finish(false); }
    });
    input.addEventListener('blur', function () { finish(true); });
    replaceChildren(slot, [el('div', { className: 'new-file' }, [input])]);
    input.focus();
  }

  function clearBuffer() {
    state.kind = null;
    state.name = null;
    state.mtime = null;
    clearTimeout(validateTimer);
    // setValue fires 'change' (which marks dirty), so markDirty(false) must
    // run after it to be the one that sticks.
    editor.setValue('');
    markDirty(false);
    $('current').textContent = 'no file open';
    diagnostics('', '');
  }

  function remove(kind, name) {
    if (!window.confirm('Delete ' + name + '? This cannot be undone.')) { return; }
    api('DELETE', 'api/files/' + kind + '/' + encodeURIComponent(name)).then(function () {
      if (state.kind === kind && state.name === name) {
        clearBuffer();
        history.replaceState(null, '', '#/editor');
      }
      loadTree();
      toast(name + ' deleted', false);
    }).catch(function (err) { diagnostics(err.message, 'error'); });
  }

  function modeFor(kind) {
    if (kind === 'js') { return 'javascript'; }
    if (kind === 'rules') { return 'driplane-rule'; }
    return 'null';
  }

  function open(kind, name) {
    if (state.dirty && !window.confirm('Discard the unsaved changes?')) {
      // put the URL back on the file that is still open
      if (state.name) { history.replaceState(null, '', '#/editor/' + state.kind + '/' + encodeURIComponent(state.name)); }
      return;
    }
    // Cancel a debounced validate for the file being left: it would read the
    // new file's content and paint a bogus result.
    clearTimeout(validateTimer);
    api('GET', 'api/files/' + kind + '/' + encodeURIComponent(name)).then(function (file) {
      state.kind = kind;
      state.name = name;
      state.mtime = file.mtime;
      editor.setOption('mode', modeFor(kind));
      editor.setValue(file.content);
      editor.clearHistory();
      markDirty(false);
      $('current').textContent = kind + ' / ' + name;
      diagnostics('', '');
      if (kind === 'rules') { validate(); }
      loadTree();
      if (state.pendingJump) {
        jumpToRule(state.pendingJump);
        state.pendingJump = null;
      }
      editor.focus();
    }).catch(function (err) { diagnostics(err.message, 'error'); });
  }

  function jumpToRule(ruleName) {
    var re = new RegExp('^\\s*' + ruleName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*=>');
    for (var i = 0; i < editor.lineCount(); i++) {
      if (re.test(editor.getLine(i))) {
        editor.setCursor({ line: i, ch: 0 });
        editor.scrollIntoView({ line: i, ch: 0 }, 120);
        return;
      }
    }
  }

  function save() {
    if (!state.name) { diagnostics('Open a file to save it.', 'error'); return Promise.reject(new Error('no file')); }
    return api('PUT', 'api/files/' + state.kind + '/' + encodeURIComponent(state.name), {
      content: editor.getValue(),
      mtime: state.mtime
    }).then(function (res) {
      state.mtime = res.mtime;
      markDirty(false);
      diagnostics('Saved.', 'ok');
      loadTree();
    }).catch(function (err) {
      diagnostics(err.message + ' (reopen the file to load the version on disk)', 'error');
      throw err;
    });
  }

  $('btn-save').onclick = function () { save().catch(function () {}); };
  $('btn-save-reload').onclick = function () {
    save().then(function () { return action('api/reload', 'Reload'); }).catch(function () {});
  };

  function validate() {
    var name = state.name;
    return api('POST', 'api/validate', { kind: 'rules', source: editor.getValue() }).then(function (res) {
      if (state.kind !== 'rules' || state.name !== name) { return; }
      diagnostics(res.ok ? 'Syntax OK.' : res.error, res.ok ? 'ok' : 'error');
    }).catch(function (err) {
      if (state.kind !== 'rules' || state.name !== name) { return; }
      diagnostics(err.message, 'error');
    });
  }

  $('btn-validate').onclick = function () {
    if (state.kind !== 'rules') { diagnostics('Only rule files can be validated.', 'error'); return; }
    validate();
  };

  var validateTimer = null;
  editor.on('change', function (cm, change) {
    if (change.origin === 'setValue') { return; }
    markDirty(true);
    if (state.kind !== 'rules') { return; }
    // Re-checked when the timer fires: open() also cancels it, but this
    // covers the window between the debounce firing and being processed.
    var name = state.name;
    clearTimeout(validateTimer);
    validateTimer = setTimeout(function () {
      if (state.kind !== 'rules' || state.name !== name) { return; }
      validate();
    }, 500);
  });

  function selectSideTab(which) {
    var run = which === 'run';
    $('tab-run').setAttribute('aria-selected', String(run));
    $('tab-ref').setAttribute('aria-selected', String(!run));
    $('panel-run').hidden = !run;
    $('panel-ref').hidden = run;
  }
  $('tab-run').onclick = function () { selectSideTab('run'); };
  $('tab-ref').onclick = function () { selectSideTab('ref'); };

  $('btn-test').onclick = function () {
    if (state.kind !== 'rules') { diagnostics('Open a rule file to run it.', 'error'); return; }
    selectSideTab('run');
    var btn = $('btn-test');
    btn.disabled = true;
    $('run-result').hidden = false;
    $('run-status').textContent = 'Running...';
    $('run-status').className = 'run-status';
    $('run-output').textContent = '';
    api('POST', 'api/test', { name: state.name, source: editor.getValue() }).then(function (res) {
      $('run-status').textContent = res.ok ? 'The rule set compiles.' : 'Failed: ' + (res.error || 'unknown error');
      $('run-status').className = 'run-status ' + (res.ok ? 'ok' : 'error');
      // the subprocess writes a colored terminal log
      $('run-output').textContent = (res.output || '(no output)').replace(/\u001b\[[0-9;]*m/g, '');
    }).catch(function (err) {
      $('run-status').textContent = err.message;
      $('run-status').className = 'run-status error';
    }).then(function () { btn.disabled = false; });
  };

  function buildReference() {
    function chips(target, names, isFeeder) {
      target.className = 'chips ' + (isFeeder ? 'feeders' : 'filters');
      replaceChildren(target, names.map(function (n) {
        return el('button', { type: 'button', text: n, onclick: function () {
          var text = isFeeder ? '<' + n + ': >' : n + '()';
          editor.replaceSelection(text);
          var cur = editor.getCursor();
          editor.setCursor({ line: cur.line, ch: cur.ch - 1 });
          editor.focus();
        } });
      }));
    }
    chips($('ref-feeders'), state.meta.feeders || [], true);
    chips($('ref-filters'), state.meta.filters || [], false);
  }

  document.addEventListener('keydown', function (e) {
    if (state.view === 'editor' && (e.ctrlKey || e.metaKey) && e.key === 's') {
      e.preventDefault();
      save().catch(function () {});
    }
  });

  // ---------------------------------------------------------- pipelines

  var sourceView = null;

  function findRule(file, name) {
    var rules = (state.status && state.status.rules) || [];
    for (var i = 0; i < rules.length; i++) {
      if (basename(rules[i].file) === file && rules[i].name === name) { return rules[i]; }
    }
    return null;
  }

  function renderPipelineList() {
    var rules = (state.status && state.status.rules) || [];
    // rebuilt only when something it shows changed: keeps focus and hover
    var sig = state.pl.file + '/' + state.pl.name + '|' + rules.map(function (r) {
      return ruleKey(r) + ':' + ruleState(r).label;
    }).join(',');
    var list = $('pl-list');
    if (list.dataset.sig === sig) { return; }
    list.dataset.sig = sig;
    var byFile = {};
    var order = [];
    rules.forEach(function (r) {
      var f = basename(r.file);
      if (!byFile[f]) { byFile[f] = []; order.push(f); }
      byFile[f].push(r);
    });
    var nodes = order.map(function (f) {
      return el('section', {}, [
        el('h2', { text: f }),
        el('div', {}, byFile[f].map(function (r) {
          var rs = ruleState(r);
          var current = state.pl.file === f && state.pl.name === r.name;
          return el('a', {
            className: 'rule-link',
            href: '#/pipelines/' + encodeURIComponent(f) + '/' + encodeURIComponent(r.name),
            'aria-current': current ? 'page' : null,
            title: rs.label
          }, [el('span', { className: 'status ' + rs.cls }, [el('span', { className: 'dot' })]), (r.has_feeder ? '' : '@') + r.name]);
        }))
      ]);
    });
    if (!nodes.length) { nodes = [el('p', { className: 'empty', text: 'No rules loaded.' })]; }
    replaceChildren($('pl-list'), nodes);
  }

  function renderPipelines() {
    renderPipelineList();
    var rule = state.pl.file ? findRule(state.pl.file, state.pl.name) : null;
    if (!rule && !state.pl.file && state.status && (state.status.rules || []).length) {
      // nothing selected: open the first rule
      var first = state.status.rules[0];
      history.replaceState(null, '', '#/pipelines/' + encodeURIComponent(basename(first.file)) + '/' + encodeURIComponent(first.name));
      state.pl.file = basename(first.file);
      state.pl.name = first.name;
      renderPipelineList();
      rule = first;
    }
    $('pl-empty').hidden = !!rule;
    $('pl-body').hidden = !rule;
    if (!rule) {
      var none = !state.status || !(state.status.rules || []).length;
      $('pl-empty').textContent = none ? 'No rules loaded.' : (state.pl.file ? 'Rule ' + state.pl.name + ' is not loaded.' : 'Select a rule.');
      return;
    }

    var key = ruleKey(rule);
    var nodes = rule.nodes || [];
    var rebuilt = state.pl.built !== key + '#' + nodes.length;
    if (rebuilt) {
      if (state.pl.built && state.pl.built.split('#')[0] !== key) { state.pl.sel = 0; }
      state.pl.built = key + '#' + nodes.length;
    }
    if (state.pl.sel >= nodes.length) { state.pl.sel = 0; }

    $('pl-file').textContent = basename(rule.file);
    $('pl-name').textContent = (rule.has_feeder ? '' : '@') + rule.name;
    var rs = ruleState(rule);
    replaceChildren($('pl-state'), [statusDot(rs.cls, rs.label)]);
    $('pl-edit').onclick = function () {
      // route() (same file already open) or open() (another file) jumps
      // once the editor is visible
      state.pendingJump = rule.name;
      go('#/editor/rules/' + encodeURIComponent(basename(rule.file)));
    };

    renderFlow(nodes, rebuilt);
    renderInspector(rule, nodes[state.pl.sel]);
    loadRuleSource(rule);
    renderPipelineLog(rule);
  }

  function fmtOut(v) { return fmtNum(v) + ' out'; }
  function fmtPass(v) { return fmtNum(v) + ' pass'; }
  function fmtDrop(v) { return fmtNum(v) + ' drop'; }
  function fmtErr(v) { return fmtNum(v) + ' err'; }
  function fmtPct(v) { return v + '%'; }

  // The flow is rebuilt only when the rule or its shape changes, otherwise
  // its nodes are updated in place so keyboard focus survives the 3s poll.
  function renderFlow(nodes, rebuild) {
    var flow = $('pl-flow');
    if (rebuild || flow.querySelectorAll('.node').length !== nodes.length) {
      var children = [];
      nodes.forEach(function (n, i) {
        if (i > 0) {
          children.push(el('div', { className: 'edge', 'aria-hidden': 'true' }, [el('div', { className: 'count' }), el('div', { className: 'arrow' }, [el('span', { className: 'packet' })])]));
        }
        children.push(el('button', { type: 'button', className: 'node', onclick: function () {
          state.pl.sel = i;
          renderPipelines();
        } }, [
          el('span', { className: 'kind' }),
          el('span', { className: 'nname' }),
          el('span', { className: 'last' }),
          el('span', { className: 'nmeta' }, [el('span', { className: 'pass' }), el('span', { className: 'drop' })])
        ]));
      });
      if (!nodes.length) { children.push(el('p', { className: 'muted', text: 'This rule has no nodes.' })); }
      replaceChildren(flow, children);
    }

    var buttons = flow.querySelectorAll('.node');
    var edges = flow.querySelectorAll('.edge .count');
    nodes.forEach(function (n, i) {
      var b = buttons[i];
      var feeder = n.kind === 'feeder';
      b.setAttribute('aria-pressed', String(i === state.pl.sel));
      b.querySelector('.kind').textContent = n.kind;
      b.querySelector('.kind').className = 'kind ' + n.kind;
      b.querySelector('.nname').textContent = shortName(n.name);
      setRel(b.querySelector('.last'), n.last, 'last ');
      var prevIn = b.dataset.in === undefined ? null : Number(b.dataset.in);
      b.dataset.in = String(n.in || 0);
      if (prevIn !== null && (n.in || 0) > prevIn) {
        flash(b, 'pulse');
        // a packet travels along the edge that delivered the messages
        if (i > 0) { flash(edges[i - 1].parentNode, 'flowing'); }
      }
      if (b.dataset.errors !== undefined && (n.errors || 0) > Number(b.dataset.errors)) { flash(b, 'pulse-bad'); }
      b.dataset.errors = String(n.errors || 0);
      var pass = b.querySelector('.pass'), drop = b.querySelector('.drop');
      if (feeder) {
        setNum(pass, n.in, fmtOut);
        drop.textContent = '';
      } else {
        setNum(pass, n.matched, fmtPass);
        if (n.errors) { setNum(drop, n.errors, fmtErr); }
        else { setNum(drop, Math.max(0, n.in - n.matched), fmtDrop); }
        drop.classList.toggle('bad', !!n.errors);
      }
      if (i > 0) { setNum(edges[i - 1], n.in); }
    });
  }

  // The inspector is rebuilt when the selected node changes and updated in
  // place on every poll.
  function renderInspector(rule, n) {
    var dl = $('pl-node-stats');
    if (!n) {
      $('pl-node-title').textContent = 'Node';
      $('pl-node-kind').textContent = '';
      dl.dataset.key = '';
      replaceChildren(dl, []);
      return;
    }
    $('pl-node-title').textContent = shortName(n.name);
    $('pl-node-kind').textContent = n.kind;
    $('pl-node-kind').className = 'kind ' + n.kind;

    var fields = n.kind === 'feeder'
      ? [['in', 'Messages emitted'], ['last', 'Last emitted'], ['state', 'State'], ['node', 'Node']]
      : [['in', 'Received'], ['matched', 'Passed'], ['dropped', 'Dropped'], ['errors', 'Errors'], ['rate', 'Pass rate'], ['last', 'Last received']];
    var key = ruleKey(rule) + '#' + state.pl.sel + '#' + n.kind;
    if (dl.dataset.key !== key) {
      dl.dataset.key = key;
      replaceChildren(dl, fields.map(function (f) {
        return el('div', {}, [
          el('dt', { text: f[1] }),
          el('dd', { 'data-f': f[0] }),
          f[0] === 'matched' ? el('div', { className: 'rate', 'aria-hidden': 'true' }, [el('span')]) : null
        ]);
      }));
    }
    function dd(f) { return dl.querySelector('[data-f="' + f + '"]'); }
    setNum(dd('in'), n.in);
    setRel(dd('last'), n.last);
    if (n.kind === 'feeder') {
      dd('state').textContent = ruleState(rule).label;
      dd('node').textContent = n.name;
      return;
    }
    var rate = n.in ? Math.round((n.matched / n.in) * 100) : 0;
    setNum(dd('matched'), n.matched);
    setNum(dd('dropped'), Math.max(0, n.in - n.matched));
    setNum(dd('errors'), n.errors);
    dd('errors').classList.toggle('bad', !!n.errors);
    if (n.in) { setNum(dd('rate'), rate, fmtPct); } else { delete dd('rate').dataset.num; dd('rate').textContent = '-'; }
    dl.querySelector('.rate span').style.transform = 'scaleX(' + (rate / 100) + ')';
  }

  // extractRule returns the text of "name => ... ;" from a rule file,
  // skipping semicolons inside quoted strings.
  function extractRule(text, name) {
    var re = new RegExp('(^|\\n)([ \\t]*' + name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*=>)');
    var m = re.exec(text);
    if (!m) { return null; }
    var start = m.index + m[1].length;
    var quote = null;
    for (var i = start; i < text.length; i++) {
      var c = text[i];
      if (quote) {
        if (c === '\\') { i++; } else if (c === quote) { quote = null; }
      } else if (c === '"' || c === '\'') {
        quote = c;
      } else if (c === ';') {
        return text.slice(start, i + 1);
      }
    }
    return text.slice(start);
  }

  function loadRuleSource(rule) {
    var key = ruleKey(rule);
    if (state.pl.sourceKey === key) { return; }
    state.pl.sourceKey = key;
    var box = $('pl-source');
    api('GET', 'api/files/rules/' + encodeURIComponent(basename(rule.file))).then(function (file) {
      if (state.pl.sourceKey !== key) { return; }
      var src = extractRule(file.content, rule.name);
      if (src === null) {
        replaceChildren(box, [el('p', { className: 'empty', text: 'Rule not found in the file on disk. It may have changed since the last reload.' })]);
        sourceView = null;
        return;
      }
      if (!sourceView || !box.contains(sourceView.getWrapperElement())) {
        replaceChildren(box, []);
        sourceView = CodeMirror(box, { value: '', theme: 'driplane', mode: 'driplane-rule', readOnly: true, lineNumbers: false, lineWrapping: true });
      }
      sourceView.setValue(src);
      setTimeout(function () { sourceView.refresh(); }, 0);
    }).catch(function (err) {
      if (state.pl.sourceKey !== key) { return; }
      state.pl.sourceKey = null;
      replaceChildren(box, [el('p', { className: 'empty', text: err.message })]);
    });
  }

  function renderPipelineLog(rule) {
    var lines = state.logs.filter(function (l) { return l.rule === rule.name; }).slice(-40);
    var box = $('pl-log');
    if (!lines.length) {
      replaceChildren(box, [el('p', { className: 'muted', text: 'No log lines for this rule yet. Filters log at debug level.' })]);
    } else {
      var since = newSince(box, lines, ruleKey(rule));
      replaceChildren(box, lines.map(function (l) { return logMiniLine(l, since); }));
      box.scrollTop = box.scrollHeight;
    }
    $('pl-logs-link').href = '#/logs';
    $('pl-logs-link').onclick = function () { state.lg.rule = rule.name; $('lg-rule').value = rule.name; };
  }

  // --------------------------------------------------------------- logs

  var LEVELS = [
    { id: 'err', label: 'Error', match: ['err', '!!!'] },
    { id: 'war', label: 'Warning', match: ['war'] },
    { id: 'inf', label: 'Info', match: ['inf', 'imp'] },
    { id: 'dbg', label: 'Debug', match: ['dbg'] }
  ];
  var MAX_LOGS = 2000;

  function levelGroup(level) {
    for (var i = 0; i < LEVELS.length; i++) {
      if (LEVELS[i].match.indexOf(level) >= 0) { return LEVELS[i].id; }
    }
    return 'inf';
  }

  function levelClass(level) { return level === '!!!' ? 'lv-fatal' : 'lv-' + level; }

  // The daemon's log format ("[{datetime}] {level:name} {message}") is
  // already applied to the line the server relays; the time and level are
  // also sent as fields, so drop the duplicated prefix for display.
  var LOG_PREFIX = /^\[\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\]\s+\S+\s+/;

  // Filters log as "[rule::filter] message"; that prefix gives the rule.
  // The rule compiler logs "['rule'] ...".
  function ruleOf(message) {
    var m = /^\[([^\]:']+)::[^\]]*\]/.exec(message || '') || /^\['([^']+)'\]/.exec(message || '');
    return m ? m[1] : '';
  }

  // Debug lines can dump whole message structs: clip them in the small
  // panels, the Logs view always shows the full text.
  var MINI_MAX = 220;

  // newSince returns the last line sequence box showed before this render
  // (lines after it are new and fade in), and records the current one.
  // The first render of a box, or of another rule in it, animates nothing.
  function newSince(box, lines, key) {
    var since = box.dataset.seq === undefined || box.dataset.key !== (key || '') ? Infinity : Number(box.dataset.seq);
    box.dataset.key = key || '';
    if (lines.length) { box.dataset.seq = String(lines[lines.length - 1].seq); }
    else if (box.dataset.seq === undefined) { box.dataset.seq = '0'; }
    return since;
  }

  function logMiniLine(l, since) {
    return el('div', { className: 'line' + (l.seq > since ? ' new' : '') }, [
      el('span', { className: 't', text: clock(l.time) }),
      el('span', { className: 'lv ' + levelClass(l.level), text: l.level }),
      ' ' + (l.message.length > MINI_MAX ? l.message.slice(0, MINI_MAX) + '\u2026' : l.message)
    ]);
  }

  var renderQueued = false;
  function queueLogRender() {
    if (renderQueued) { return; }
    renderQueued = true;
    requestAnimationFrame(function () {
      renderQueued = false;
      if (state.view === 'overview') { renderMiniLog(); }
      if (state.view === 'logs') { renderLogs(false); }
      if (state.view === 'pipelines' && state.status) {
        var rule = findRule(state.pl.file, state.pl.name);
        if (rule) { renderPipelineLog(rule); }
      }
    });
  }

  function renderMiniLog() {
    var box = $('ov-log');
    // the overview shows what an operator acts on: info and above
    var lines = state.logs.filter(function (l) { return l.level !== 'dbg'; }).slice(-14);
    if (!lines.length) {
      replaceChildren(box, [el('p', { className: 'muted', text: state.logsConnected ? 'Waiting for log lines...' : 'Connecting to the log stream...' })]);
      return;
    }
    var since = newSince(box, lines);
    replaceChildren(box, lines.map(function (l) { return logMiniLine(l, since); }));
    box.scrollTop = box.scrollHeight;
  }

  function searchMatcher(q) {
    if (!q) { return null; }
    var m = /^\/(.*)\/([a-z]*)$/.exec(q);
    if (m) {
      try {
        var re = new RegExp(m[1], m[2].replace(/[^imsu]/g, ''));
        $('lg-search').removeAttribute('aria-invalid');
        return function (s) { return re.test(s); };
      } catch (e) {
        $('lg-search').setAttribute('aria-invalid', 'true');
      }
    } else {
      $('lg-search').removeAttribute('aria-invalid');
    }
    var needle = q.toLowerCase();
    return function (s) { return s.toLowerCase().indexOf(needle) >= 0; };
  }

  function filteredLogs() {
    var lg = state.lg;
    var match = searchMatcher(lg.search);
    var source = lg.paused ? state.logs.slice(0, lg.pausedAt) : state.logs;
    return source.filter(function (l) {
      if (lg.off[levelGroup(l.level)]) { return false; }
      if (lg.rule && l.rule !== lg.rule) { return false; }
      if (match && !match(l.message)) { return false; }
      return true;
    });
  }

  function renderLevelChips() {
    var counts = {};
    state.logs.forEach(function (l) { var g = levelGroup(l.level); counts[g] = (counts[g] || 0) + 1; });
    replaceChildren($('lg-levels'), LEVELS.map(function (lv) {
      var on = !state.lg.off[lv.id];
      return el('button', { type: 'button', 'aria-pressed': String(on), onclick: function () {
        state.lg.off[lv.id] = on;
        renderLogs(true);
      } }, [
        el('span', { className: 'dot', style: 'background: var(--' + ({ err: 'error', war: 'warn', inf: 'accent', dbg: 'muted' })[lv.id] + ')' }),
        lv.label + ' ',
        el('span', { className: 'n', text: fmtNum(counts[lv.id] || 0) })
      ]);
    }));
  }

  function renderLogs(force) {
    var scroller = $('lg-scroll');
    var follow = force || scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 40;
    renderLevelChips();
    var rows = filteredLogs();
    var shown = rows.slice(-1000);
    var since = newSince($('lg-body'), shown);
    replaceChildren($('lg-body'), shown.map(function (l) {
      return el('tr', { className: (levelGroup(l.level) === 'err' ? 'row-err' : '') + (l.seq > since ? ' new' : '') }, [
        el('td', { className: 't', text: clock(l.time) }),
        el('td', { className: 'lv ' + levelClass(l.level), text: l.level }),
        el('td', { className: 'r', text: l.rule || '-' }),
        el('td', { className: 'm', text: l.message })
      ]);
    }));
    $('lg-empty').hidden = shown.length > 0;
    var status = state.logsConnected ? 'Streaming' : 'Disconnected, retrying';
    if (state.lg.paused) {
      status = 'Paused, ' + fmtNum(state.logs.length - state.lg.pausedAt) + ' new lines held';
    }
    $('lg-count').textContent = status + ' · ' + fmtNum(shown.length) + ' of ' + fmtNum(state.logs.length) + ' lines';
    if (follow) { scroller.scrollTop = scroller.scrollHeight; }
  }

  function updateLogRuleOptions() {
    var select = $('lg-rule');
    var names = {};
    ((state.status && state.status.rules) || []).forEach(function (r) { names[r.name] = true; });
    state.logs.forEach(function (l) { if (l.rule) { names[l.rule] = true; } });
    var sorted = Object.keys(names).sort();
    var existing = Array.prototype.slice.call(select.options, 1).map(function (o) { return o.value; });
    if (existing.join('\n') === sorted.join('\n')) { return; }
    replaceChildren(select, [el('option', { value: '', text: 'all rules' })].concat(sorted.map(function (n) {
      return el('option', { value: n, text: n });
    })));
    select.value = state.lg.rule;
  }

  $('lg-rule').addEventListener('change', function () { state.lg.rule = this.value; renderLogs(true); });
  $('lg-search').addEventListener('input', function () { state.lg.search = this.value.trim(); renderLogs(true); });
  $('lg-pause').onclick = function () {
    state.lg.paused = !state.lg.paused;
    state.lg.pausedAt = state.logs.length;
    this.setAttribute('aria-pressed', String(state.lg.paused));
    this.textContent = state.lg.paused ? 'Resume stream' : 'Pause stream';
    renderLogs(true);
  };
  $('lg-clear').onclick = function () {
    state.logs = [];
    state.lg.pausedAt = 0;
    renderLogs(true);
  };
  $('lg-download').onclick = function () {
    var text = filteredLogs().map(function (l) {
      return (l.time || '') + ' ' + l.level + ' ' + l.message;
    }).join('\n') + '\n';
    var url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }));
    var a = el('a', { href: url, download: 'driplane-' + new Date().toISOString().replace(/[:.]/g, '-') + '.log' });
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
  };

  var logSeq = 0;
  var logSource = null;

  function streamLogs() {
    if (!token || logSource) { return; }
    var source = new EventSource('api/logs?token=' + encodeURIComponent(token));
    logSource = source;
    var first = true;
    source.onopen = function () { state.logsConnected = true; };
    source.onmessage = function (event) {
      var line;
      try { line = JSON.parse(event.data); } catch (e) { return; }
      if (first) {
        // a reconnect replays the server backlog: start over to avoid
        // showing every buffered line twice
        first = false;
        state.logs = [];
        state.lg.pausedAt = 0;
      }
      line.level = String(line.level || '').toLowerCase();
      line.message = String(line.message || '').replace(LOG_PREFIX, '');
      line.rule = ruleOf(line.message);
      line.seq = ++logSeq;
      state.logs.push(line);
      if (state.logs.length > MAX_LOGS) {
        var drop = state.logs.length - MAX_LOGS;
        state.logs.splice(0, drop);
        state.lg.pausedAt = Math.max(0, state.lg.pausedAt - drop);
      }
      queueLogRender();
    };
    source.onerror = function () {
      state.logsConnected = false;
      source.close();
      if (logSource === source) { logSource = null; }
      queueLogRender();
      // a bad token also ends here (EventSource hides the 401): the next
      // status poll finds out and shows the sign-in screen
      setTimeout(streamLogs, 3000);
    };
  }

  // ------------------------------------------------------------ sign-in

  // checkToken asks the daemon whether candidate is the token: true, false,
  // or an error when the daemon cannot be reached.
  function checkToken(candidate) {
    return fetch('api/status', { headers: { 'Authorization': 'Bearer ' + candidate } }).then(function (res) {
      if (res.status === 401) { return false; }
      if (!res.ok) { throw new Error('The daemon answered HTTP ' + res.status + '.'); }
      return true;
    }, function () {
      throw new Error('The daemon cannot be reached.');
    });
  }

  // lock covers the app with the sign-in screen and stops talking to the
  // daemon. The page underneath is kept, unsaved editor changes included,
  // and picks up again after signing in.
  function lock(message) {
    forgetToken();
    clearTimeout(pollTimer);
    if (logSource) { logSource.close(); logSource = null; }
    document.body.classList.add('locked');
    $('login').hidden = false;
    $('login-error').textContent = message || '';
    $('login-error').hidden = !message;
    $('login-submit').disabled = false;
    var input = $('login-token');
    input.value = '';
    input.removeAttribute('aria-invalid');
    setTimeout(function () { input.focus(); }, 0);
  }

  function unlock() {
    document.body.classList.remove('locked');
    $('login').hidden = true;
    start();
  }

  $('login-form').addEventListener('submit', function (e) {
    e.preventDefault();
    var candidate = $('login-token').value.trim();
    if (!candidate) { return; }
    var btn = $('login-submit');
    btn.disabled = true;
    $('login-error').hidden = true;
    checkToken(candidate).then(function (ok) {
      btn.disabled = false;
      if (!ok) {
        $('login-token').setAttribute('aria-invalid', 'true');
        $('login-error').textContent = 'That token is not valid.';
        $('login-error').hidden = false;
        $('login-token').select();
        return;
      }
      token = candidate;
      (($('login-remember').checked) ? localStorage : sessionStorage).setItem(TOKEN_KEY, token);
      unlock();
    }).catch(function (err) {
      btn.disabled = false;
      $('login-error').textContent = err.message;
      $('login-error').hidden = false;
    });
  });

  // Signing out reloads the page, so nothing the daemon sent stays in it;
  // the unsaved-changes guard still asks first.
  $('btn-signout').onclick = function () {
    forgetToken();
    window.location.reload();
  };

  // --------------------------------------------------------------- boot

  var booted = false;

  function start() {
    if (!booted) {
      booted = true;
      route();
      renderMiniLog();
      // relative times ("12 s ago") and the uptime move every second
      setInterval(function () {
        if (document.hidden) { return; }
        tickTimes();
        if (state.view === 'overview') { renderOverviewSub(); }
      }, 1000);
    }
    if (!state.meta.kinds.length) {
      api('GET', 'api/meta').then(function (meta) {
        state.meta = meta;
        buildTreeSections(meta.kinds || []);
        buildReference();
        loadTree();
      }).catch(function (err) { diagnostics(err.message, 'error'); });
    }
    refreshStatus().then(schedulePoll);
    streamLogs();
  }

  if (!token) {
    lock('');
  } else {
    // a saved token may have been rotated since: check it before showing
    // anything; if the daemon is down, start anyway and show "unreachable"
    checkToken(token).then(function (ok) {
      if (ok) { start(); } else { lock('The saved token is no longer accepted. Sign in again.'); }
    }, function () { start(); });
  }
})();
