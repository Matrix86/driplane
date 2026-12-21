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

  // The token arrives once in the query string and then lives in
  // sessionStorage so it does not stay visible in the address bar.
  var params = new URLSearchParams(window.location.search);
  if (params.get('token')) {
    sessionStorage.setItem('driplane-token', params.get('token'));
    history.replaceState(null, '', window.location.pathname + window.location.hash);
  }
  var token = sessionStorage.getItem('driplane-token') || '';

  function api(method, path, body) {
    var opts = {
      method: method,
      headers: { 'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json' }
    };
    if (body !== undefined) { opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (res) {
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
    state.view = r.view;
    views.forEach(function (v) { $('view-' + v).hidden = v !== r.view; });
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

  function refreshStatus() {
    return api('GET', '/api/status').then(function (status) {
      statusFailures = 0;
      state.status = status;
      renderHeader();
      if (state.view === 'overview') { renderOverview(); }
      if (state.view === 'pipelines') { renderPipelines(); }
      updateLogRuleOptions();
    }).catch(function () {
      statusFailures += 1;
      // Two misses in a row (6s): show "unreachable" instead of freezing on
      // the last good snapshot, which would look like an idle daemon.
      if (statusFailures >= 2) {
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

  $('btn-reload').onclick = function () { action('/api/reload', 'Reload'); };
  $('btn-pause').onclick = function () {
    if (state.status && state.status.paused) { action('/api/start', 'Resume'); }
    else { action('/api/stop', 'Pause'); }
  };

  // ------------------------------------------------------------ overview

  function renderOverview() {
    var st = state.status;
    if (!st) { return; }
    var rules = st.rules || [];
    var feeders = rules.filter(function (r) { return r.has_feeder; });
    var running = feeders.filter(function (r) { return r.running; });
    var totalIn = 0, totalErr = 0;
    rules.forEach(function (r) {
      var s = ruleSummary(r);
      if (r.has_feeder) { totalIn += s.messages; }
      totalErr += s.errors;
    });

    $('st-rules').textContent = fmtNum(rules.length);
    $('st-feeders').textContent = running.length + ' / ' + feeders.length;
    $('st-in').textContent = fmtNum(totalIn);
    $('st-errors').textContent = fmtNum(totalErr);
    $('st-errors').className = 'stat-value' + (totalErr ? ' bad' : '');

    var sub = [];
    if (st.loaded_at) { sub.push('Rules loaded ' + relTime(Date.parse(st.loaded_at))); }
    if (st.started_at) { sub.push('up ' + duration(Date.now() - Date.parse(st.started_at))); }
    $('ov-sub').textContent = sub.join(' · ');

    var q = $('ov-filter').value.trim().toLowerCase();
    var rows = rules.filter(function (r) {
      if (!q) { return true; }
      var s = ruleSummary(r);
      return (r.name + ' ' + basename(r.file) + ' ' + (s.feeder || '')).toLowerCase().indexOf(q) >= 0;
    }).map(function (r) {
      var s = ruleSummary(r);
      var rs = ruleState(r);
      var href = '#/pipelines/' + encodeURIComponent(basename(r.file)) + '/' + encodeURIComponent(r.name);
      var tr = el('tr', { className: 'clickable', onclick: function (e) { if (e.target.tagName !== 'A') { go(href); } } }, [
        el('th', { scope: 'row' }, [el('a', { href: href, text: (r.has_feeder ? '' : '@') + r.name })]),
        el('td', { className: 'feeder', text: s.feeder || 'called by other rules' }),
        el('td', { className: 'file', text: basename(r.file) }),
        el('td', {}, [statusDot(rs.cls, rs.label)]),
        el('td', { className: 'muted', text: relTime(s.last) }),
        el('td', { className: 'num', text: fmtNum(s.messages) }),
        el('td', { className: 'num' + (s.errors ? ' bad' : ''), text: fmtNum(s.errors) })
      ]);
      return tr;
    });
    replaceChildren(document.querySelector('#ov-rules tbody'), rows);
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
      api('GET', '/api/files?kind=' + kind).then(function (files) {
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
      api('POST', '/api/files/' + kind, { name: name, content: '' }).then(function () {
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
    api('DELETE', '/api/files/' + kind + '/' + encodeURIComponent(name)).then(function () {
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
    api('GET', '/api/files/' + kind + '/' + encodeURIComponent(name)).then(function (file) {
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
    return api('PUT', '/api/files/' + state.kind + '/' + encodeURIComponent(state.name), {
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
    save().then(function () { return action('/api/reload', 'Reload'); }).catch(function () {});
  };

  function validate() {
    var name = state.name;
    return api('POST', '/api/validate', { kind: 'rules', source: editor.getValue() }).then(function (res) {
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
    api('POST', '/api/test', { name: state.name, source: editor.getValue() }).then(function (res) {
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

  // The flow is rebuilt only when the rule or its shape changes, otherwise
  // its nodes are updated in place so keyboard focus survives the 3s poll.
  function renderFlow(nodes, rebuild) {
    var flow = $('pl-flow');
    if (rebuild || flow.querySelectorAll('.node').length !== nodes.length) {
      var children = [];
      nodes.forEach(function (n, i) {
        if (i > 0) {
          children.push(el('div', { className: 'edge', 'aria-hidden': 'true' }, [el('div', { className: 'count' }), el('div', { className: 'arrow' })]));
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
      b.querySelector('.last').textContent = 'last ' + relTime(n.last);
      var pass = b.querySelector('.pass'), drop = b.querySelector('.drop');
      if (feeder) {
        pass.textContent = fmtNum(n.in) + ' out';
        drop.textContent = '';
      } else {
        pass.textContent = fmtNum(n.matched) + ' pass';
        drop.textContent = n.errors ? fmtNum(n.errors) + ' err' : fmtNum(Math.max(0, n.in - n.matched)) + ' drop';
        drop.className = 'drop' + (n.errors ? ' bad' : '');
      }
      if (i > 0) { edges[i - 1].textContent = fmtNum(n.in); }
    });
  }

  function renderInspector(rule, n) {
    var dl = $('pl-node-stats');
    if (!n) {
      $('pl-node-title').textContent = 'Node';
      $('pl-node-kind').textContent = '';
      replaceChildren(dl, []);
      return;
    }
    $('pl-node-title').textContent = shortName(n.name);
    $('pl-node-kind').textContent = n.kind;
    $('pl-node-kind').className = 'kind ' + n.kind;

    function item(label, value, extra) {
      return el('div', {}, [el('dt', { text: label }), el('dd', { text: value }), extra || null]);
    }
    var items;
    if (n.kind === 'feeder') {
      items = [
        item('Messages emitted', fmtNum(n.in)),
        item('Last emitted', relTime(n.last)),
        item('State', ruleState(rule).label),
        item('Node', n.name)
      ];
    } else {
      var rate = n.in ? Math.round((n.matched / n.in) * 100) : 0;
      items = [
        item('Received', fmtNum(n.in)),
        item('Passed', fmtNum(n.matched), el('div', { className: 'rate', 'aria-hidden': 'true' }, [el('span', { style: 'width:' + rate + '%' })])),
        item('Dropped', fmtNum(Math.max(0, n.in - n.matched))),
        item('Errors', fmtNum(n.errors)),
        item('Pass rate', n.in ? rate + '%' : '-'),
        item('Last received', relTime(n.last))
      ];
    }
    replaceChildren(dl, items);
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
    api('GET', '/api/files/rules/' + encodeURIComponent(basename(rule.file))).then(function (file) {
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
      replaceChildren(box, lines.map(logMiniLine));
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

  function logMiniLine(l) {
    return el('div', { className: 'line' }, [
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
    replaceChildren(box, lines.map(logMiniLine));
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
    replaceChildren($('lg-body'), shown.map(function (l) {
      return el('tr', { className: levelGroup(l.level) === 'err' ? 'row-err' : '' }, [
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

  function streamLogs() {
    var source = new EventSource('/api/logs?token=' + encodeURIComponent(token));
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
      queueLogRender();
      setTimeout(streamLogs, 3000);
    };
  }

  // --------------------------------------------------------------- boot

  api('GET', '/api/meta').then(function (meta) {
    state.meta = meta;
    buildTreeSections(meta.kinds || []);
    buildReference();
    loadTree();
  }).catch(function (err) { diagnostics(err.message, 'error'); });

  route();
  renderMiniLog();
  refreshStatus();
  setInterval(refreshStatus, 3000);
  // relative times ("2 min ago") drift between polls otherwise
  setInterval(function () { if (state.view === 'overview') { renderOverview(); } }, 30000);
  streamLogs();
})();
