---
title: "Web interface"
weight: 6
---

driplane ships an optional web interface, served by the daemon itself, to
create and edit rules, templates and JavaScript plugins, validate them, and
watch the running pipelines.

## Enabling it

```yaml
web:
  enable: true
  address: "127.0.0.1:8080"
  token: ""
```

Or from the command line:

```bash
driplane -config config.yaml -web
driplane -config config.yaml -web-address 127.0.0.1:9000
```

`-web-address` enables the interface on its own — you do not need to also
pass `-web`.

When `token` is empty a random one is generated at every startup and printed in
the log together with the URL to open:

```
[2026-08-19 10:00:00] imp web interface on http://127.0.0.1:8080/?token=Xy...
```

Opening that link signs you in directly. Opening the plain address shows a
sign-in screen that asks for the token and checks it with the daemon. The
token is kept for the browser tab only, or in the browser's local storage
when **Keep me signed in** is ticked; either way it is removed from the
address bar. **Sign out** forgets it. If the token stops working, because
it was changed in the configuration or a new one was generated at restart,
the sign-in screen comes back over the page without reloading it, so
unsaved changes in the editor are kept.

![The sign-in screen](screenshots/webui-login.png)

## Security

The interface writes the files that the daemon executes: rules, templates and
JS plugins. Whoever reaches it can run code on the host.

- It binds to `127.0.0.1` by default. Binding it anywhere else logs a warning.
- Every `/api/*` endpoint requires the token, with no exceptions: there is no
  anonymous access to any data or action. The static UI shell — the HTML,
  CSS, JS and vendored CodeMirror files — is served on `GET` without a token,
  because a browser cannot attach one to `<link>` and `<script src>` requests
  and the UI could not load otherwise. Nothing under that exemption is
  per-installation data: it is only the page itself and its vendored editor
  library, the same bytes for every install.
- To expose it outside the machine, put it behind a reverse proxy handling TLS
  and, if needed, an additional authentication layer.
- The page loads everything, API calls included, with paths relative to
  its own address, so the proxy can publish it under a prefix such as
  `https://host/driplane/`. The proxy must strip the prefix before passing
  the request on, must not buffer `GET /api/logs` (a server-sent event stream),
  and the page must be opened with the trailing slash: `/driplane/`, not
  `/driplane`. Most proxies redirect to it. For nginx:

  ```nginx
  location /driplane/ {
      proxy_pass http://127.0.0.1:8080/;   # trailing slash strips the prefix
      proxy_buffering off;                 # keep the log stream live
      proxy_read_timeout 1h;
  }
  ```
- The web package's own code never reads or writes `config.yaml`: it does not
  parse feeder credentials out of it or serve them back. It does, however,
  hand the daemon's real config file path to the `/api/test` subprocess, so
  that a rule test runs against the same configuration the live daemon uses
  and behaves like the real thing — including whatever `general.debug`
  setting is in effect on that file.

## What it does

The interface has four views, switched from the top bar. The bar also shows the
daemon state (running, paused, reloading, error) with the number of rules and
running feeders, and the **Reload** and **Pause/Resume feeders** buttons.

- **Overview** — counters since the last load (rules, running feeders,
  messages emitted by the feeders, filter errors), the table of loaded rules
  with their feeder, file, state, last event and counters, and the latest log
  lines at info level and above.

  ![Overview: counters with message rates, the rules table with live activity, and the latest log lines](screenshots/webui-overview.png)

- **Editor** — rules, templates and JS plugins, with syntax highlighting for
  the rule DSL, autocompletion of filter and feeder names (`Ctrl+Space`), and
  syntax validation while typing; a parse error highlights its line.
  **Save** (`Ctrl+S`) keeps the previous version in a `.bak` file next to it;
  **Save & reload** also asks the daemon to reload. **Dry run** compiles the
  whole rule set, with the open buffer in place of the file on disk, through
  the driplane binary in a temporary copy of the rules directory, so the
  running daemon is never touched. The **Reference** tab lists every feeder
  and filter and inserts one at the cursor.

  ![Editor: a rule file open, with the file tree on the left and the Reference tab on the right](screenshots/webui-editor.png)

- **Pipelines** — one rule at a time, drawn as its chain of nodes, each with
  the messages it emitted (feeder) or received, passed and dropped (filters),
  and when it last saw one. Selecting a node shows its counters; below it are
  the rule's source, read from the file on disk, and the log lines that rule
  wrote. **Edit source** opens the file in the editor at that rule.

  ![Pipelines: a rule drawn as feeder, text filter and format filter, with the selected filter's counters and the rule source](screenshots/webui-pipelines.png)

- **Logs** — the live log, filterable by level, by rule (from the
  `[rule::filter]` prefix the filters log with) and by text or `/regex/`.
  The stream can be paused while reading, and the visible lines downloaded.

  ![Logs: the live log with level, rule and text filters](screenshots/webui-logs.png)

The status is polled every second while the page is visible, and not at all
while the tab is in the background. The Overview also shows, from those
samples, the message and error rates over the last minute and each rule's
activity over the last 30 seconds; this history lives in the page and starts
over when it is reloaded. Counters that grow briefly light up, and in
Pipelines a dot runs along an edge when messages cross it. All of this is
off when the system asks for reduced motion.

Counters restart from zero on every reload, because a reload builds a new set
of rules.

Reload, Pause and Resume only ask the daemon to act; they answer as soon as
the request is accepted, before the rebuild has actually happened, so a `200`
response means "requested", not "succeeded". Watch the state indicator (it
refreshes every second) to see whether a reload went through. If it did not —
a rule with a syntax error, for instance — a banner shows the error, and the
daemon does **not** keep running the previous rules: it stops collecting
entirely and stays stopped until a valid reload arrives, because feeders are
always stopped before the rebuild is attempted.

## API additions

`GET /api/status` reports, besides `state`, `error` and `rules`:

- `paused` — the feeders are held stopped by a Pause;
- `started_at` — when the daemon started;
- `loaded_at` — when the current rule set was built (absent until the first
  successful build);
- for each node, `last` — the Unix time in milliseconds of its latest message
  (emitted by a feeder, received by a filter), absent if there was none.

Each line of `GET /api/logs` carries a `time` field.
