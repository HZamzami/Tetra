---
name: htmx-alpine
description: htmx 2.0.11 + htmx-ext-sse 2.2.4 + Alpine 3.17.5 usage rules for Tetra — attributes, triggers, OOB swaps, response headers, config meta, 422 form errors, SSE wiring, Alpine/htmx interplay. Load before writing interactive markup or handlers that return htmx responses.
---
# htmx 2.0.11 / htmx-ext-sse 2.2.4 / Alpine 3.17.5
Chosen over htmx 4 (npm `latest` is 2.x; v4 is `next`). Vendored files (no CDN at runtime):
`web/static/vendor/htmx.min.js` (htmx.org@2.0.11/dist/htmx.min.js), `sse.min.js` (htmx-ext-sse@2.2.4/dist/sse.min.js), `alpine.min.js` (alpinejs@3.17.5/dist/cdn.min.js, `defer`). htmx loaded with a normal blocking `<script>` (not async/module), then sse, then Alpine.

## Config (meta in layout head)
```html
<meta name="htmx-config" content='{"historyCacheSize":0,"historyRestoreAsHxRequest":false,"reportValidityOfForms":true,"selfRequestsOnly":true,
 "responseHandling":[{"code":"204","swap":false},{"code":"[23]..","swap":true},{"code":"422","swap":true},{"code":"[45]..","swap":false,"error":true},{"code":"...","swap":true}]}'>
```
- 422 = validation error: server re-renders the form fragment with errors and status 422; it swaps.
- Other 4xx/5xx: no swap → global `htmx:responseError` listener shows a toast.
- Keep `allowEval` default (true) only if we use `hx-on`/trigger filters; prefer Alpine for logic.

## Attributes
- Defaults: inputs/selects fire on `change`, forms on `submit`, others `click`. `hx-swap` default innerHTML.
- Search: `hx-get="/calls" hx-trigger="input changed delay:300ms, search" hx-target="#call-list" hx-include="#filters"`.
- GET from non-form elements does NOT include the enclosing form → use `hx-include`.
- `hx-disabled-elt="find button[type=submit]"`, `hx-indicator`, `hx-confirm` (prefer our own Modal for illiterate-friendly confirms), `hx-push-url` only for URLs that also render full pages.
- DELETE params go in the URL (`methodsThatUseUrlParams`).
- OOB: response may include `<div id="toast-stack" hx-swap-oob="beforeend">…</div>` or `hx-swap-oob="true"` (outerHTML). Table rows need `<template>` wrapper.

## Server headers
- `HX-Trigger: {"toast":{"level":"ok","msg":"تم حفظ النداء"}}` → Alpine listens `@toast.window`. Also `HX-Trigger-After-Swap`.
- `HX-Retarget`, `HX-Reswap`, `HX-Redirect` (full nav), `HX-Location` (no reload), `HX-Refresh: true`.
- **Never send htmx headers on 3xx** — htmx can't read them; use 200 + `HX-Redirect`.
- Request headers: `HX-Request: true`, `HX-Target`, `HX-Trigger`. Add `Vary: HX-Request`.

## SSE
```html
<body hx-ext="sse"> … <div sse-connect="/events">   <!-- never inside a swapped region -->
  <div id="call-list" hx-get="/calls" hx-trigger="sse:calls-changed" hx-include="#filters"></div>
  <div id="net-board" hx-get="/network" hx-trigger="sse:net-changed"></div>
</div>
```
Server sends `event: calls-changed\ndata: <id>\n\n`. Re-fetch partials on events (keeps per-user filters) rather than broadcasting HTML. Ext auto-reconnects with backoff. Swapping the sse-connect element closes the stream.

## Alpine + htmx
- Alpine listens to htmx events in **kebab-case**: `@htmx:after-request="if($event.detail.successful) …"`, `@htmx:before-request`.
- Swapping an `x-data` root re-initializes it (state lost). Keep long-lived state (park slots, acting-for UI, theme, draft) in `Alpine.store(...)` registered on `alpine:init`, or outside swapped regions. Alpine auto-inits swapped-in nodes.
- If Alpine inserts markup containing hx-* attrs (x-if templates), call `htmx.process(el)`.
- Components: `Alpine.data('codePicker', () => ({...}))` in `web/static/js/app.js`, keep inline expressions short.
- localStorage access always in try/catch.
