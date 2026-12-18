---
title: Driplane
description: "Event-driven automation pipelines written in Go: monitor anything, react to everything."

hero:
  eyebrow: "Event-driven automation · written in Go"
  title:
    - "Monitor anything."
    - "React to everything."
  text: "Wire feeds, inboxes, chats and websites to alerts, webhooks and LLMs with a pipe syntax you can read at a glance."
  buttons:
    - text: "Get started"
      link: "/doc"
      primary: true
    - text: "Browse filters"
      link: "/doc/filters"
  install: "docker pull ghcr.io/matrix86/driplane:latest"
  ruleFile: "rules/security.rule"
  rule: |
    # reusable action
    notify => telegram(to="@secops");

    security_news =>
      <rss: url="https://example.com/feed.rss", freq="5m">
      | text(pattern="CVE-\d+", regexp="true")
      | cache(ttl="24h")
      | llm(provider="bedrock", prompt="Summarize: {{ .main }}")
      | @notify;

pipeline:
  - kind: feeder
    name: rss
    desc: polls every 5 minutes
  - kind: filter
    name: text
    desc: keeps CVE mentions
  - kind: filter
    name: cache
    desc: drops repeats for 24h
  - kind: filter
    name: llm
    desc: summarizes via Bedrock
  - kind: rule
    name: "@notify"
    desc: sends it to Telegram

featuresTitle: "Small engine, lots of reach"
features:
  - icon: rules
    title: Declarative rules
    text: A pipe-based mini-language wires a source to a chain of filters, one step per line.
  - icon: feed
    title: Many feeders
    text: RSS, Twitter/X, Slack, Telegram, IMAP, files, folders, web pages, APT and timers.
  - icon: filter
    title: Rich filter library
    text: Matching, dedup, hashing, JSON/HTML/PDF/XLS parsing, HTTP calls, rate limits and LLMs.
  - icon: js
    title: JavaScript plugins
    text: Drop custom logic into a pipeline with the embedded JS filter and its packages.
  - icon: compose
    title: Composable
    text: Reuse any rule inside another with @rule_name, and negate a filter with !.
  - icon: box
    title: Docker-ready
    text: One image, one config file. Format output with Go templates and sprig functions.

catalog:
  - name: Text & matching
    filters: [text, hash, striptag, url]
  - name: Data parsing
    filters: [json, html, pdf, mimetype, xls]
  - name: Flow control
    filters: [cache, changed, ratelimit, random]
  - name: Transformation
    filters: [format, override, number]
  - name: Actions
    filters: [http, mail, file, echo, system]
  - name: Integrations
    filters: [slack, telegram, elasticsearch, llm]
  - name: Custom logic
    filters: [js]
---
