---
name: templ
description: templ v0.3.1118 syntax and Tetra conventions — components, children, attributes, classes, URL safety, JSON to Alpine, htmx attributes, rendering in chi handlers, fragments, CLI/watch, pitfalls with Alpine @/: attributes. Load before writing any .templ file.
---
# templ v0.3.1118
Source: templ.guide + GitHub releases (fetched 2026-11-12). v0.3.1118 is non-breaking; v0.3.1100 tightened attribute-name security (case-insensitive `OnClick`, `HREF`).

## Syntax
```templ
templ Card(title string, body templ.Component) { <div><h2>{ title }</h2>@body</div> }
templ Shell() { <main>{ children... }</main> }      // caller: @Shell() { <p>x</p> }
```
- All tags closed (`<input/>`). Go control flow: `if/else`, `for`, `switch`; raw Go `{{ x := f() }}`.
- `{ expr }` accepts strings, numbers, bools, and `(T, error)` funcs.
- Bool attr: `disabled?={ cond }`. Conditional attr block: `<div if cond { class="x" }>`. Spread: `<div { attrs... }>` with `templ.Attributes` (bool value = bare attr).
- Classes: `class={ "base", extra, templ.KV("is-on", on), map[string]bool{...} }`. (`templ.Classes` is not documented — don't use.)
- Style: `style={ "a:b;", templ.KV("c:d", cond) }`.
- URLs: string in href/src/action/*url*/*uri*/*src* attrs is sanitized. **hx-get/hx-post etc. are NOT treated as URLs automatically — wrap dynamic ones: `hx-get={ templ.URL(fmt.Sprintf("/calls/%d/edit", id)) }`.** `templ.SafeURL` bypasses.
- JSON: `x-data={ templ.JSONString(v) }`, `hx-vals={ templ.JSONString(v) }`, `@templ.JSONScript("id", v)`.
- Raw HTML: `@templ.Raw(s)` — trusted only.
- Dynamic `on*`/`hx-on*` values must be `templ.JSFuncCall(...)`; string literals are fine.
- Once-per-page script: `var h = templ.NewOnceHandle()` + `@h.Once(){ <script>…</script> }`. Don't use legacy `script` templates.

## Alpine inside templ
Alpine attrs pass through as plain attributes with **constant** values: `@click="open = !open"`, `x-on:keydown.ctrl.s.prevent="save()"`, `:class="{ 'on': open }"`, `x-show="open"`. Never interpolate user data into them — put data in `x-data={ templ.JSONString(...) }` or `data-*` attrs.
Pitfalls: `@` after whitespace in text = component call (write `{ "@x" }`); text starting with `if`/`for`/`switch` parses as Go (wrap in `{ "..." }`); literal braces via `{ "{" }`.

## Rendering
- Full page: `templ.Handler(c).ServeHTTP` or `c.Render(r.Context(), w)` (prefer Handler: buffers, so status can still be set). Options: `templ.WithStatus(422)`, `WithFragments("name")`.
- Fragments: `@templ.Fragment("list") { ... }` + `templ.Handler(Page(), templ.WithFragments("list"))` — whole template still executes; for hot paths render a dedicated partial component instead.
- Context: implicit `ctx`; use typed getters (`auth.UserFrom(ctx)`) — missing keys must not panic. `context` is not auto-imported.
- Tetra helper: `web.Render(w, r, status, comp)`; partials live in `web/templates/partials`.

## CLI
`templ generate` (prod), `templ generate --watch --proxy=http://localhost:8080 --cmd="go run ./cmd/tetra"` (dev; proxy on :7331; watch output not for prod). `templ fmt -fail .` in CI. Generated `*_templ.go` are committed? **No** — gitignored and generated in Docker build.
