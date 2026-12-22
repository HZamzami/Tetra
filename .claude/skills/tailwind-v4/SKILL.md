---
name: tailwind-v4
description: Tailwind CSS v4.3.5 via standalone CLI (no Node) for Tetra — input.css structure, @source for templ/go, @theme tokens (Kidana design kit palette, light only), @utility components, RTL logical utilities, v4 pitfalls. Load before editing CSS or adding classes in templates.
---
# Tailwind v4.3.5 (standalone CLI)
Source: tailwindcss.com docs (install/CLI, theme, directives, source detection, dark mode, upgrade guide), fetched 2026-11-12.

## CLI
Binary `tailwindcss-linux-x64` (glibc) / `-musl` (alpine) from `releases/download/v4.3.5/`. Commands:
`tailwindcss -i web/styles/input.css -o web/static/css/app.css [--watch [--poll]] [--minify]`. No tailwind.config.js, no `init` (v3 only).

## input.css skeleton (paths are relative to the CSS file!)
```css
@import "tailwindcss" source(none);
@source "../templates/**/*.templ";
@source "../../internal/**/*.go";
@font-face { font-family:"Avenir Next Arabic"; src:url("/static/fonts/avenir-next-arabic-400.woff2") format("woff2"); font-weight:400; font-display:swap; }
@theme { --color-*: initial; ... --font-sans:"Avenir Next Arabic","Segoe UI",Tahoma,Arial,sans-serif; --radius-field:.5rem; --radius-panel:.625rem; }
@utility btn { ... }      /* variant-capable component classes */
```
- Tokens that reference other vars: `@theme inline { ... }`. Semantic CSS vars live on `:root` in `@layer base` and are mapped in `@theme inline { --color-surface: var(--surface); }`. Their values are the Kidana design kit palette (~/Downloads/kidana-design-kit, shared with kidana-qa and mashaer-analytics): ink #4C4F53, gold #B59666, green #627D4C, sky #93BBCA, fail #A65A4E; go lighter, not darker (the only darker tone is `gold-deep`, for gold text). Light only, no dark mode.
- Functions: `--spacing(4)`, `--alpha(var(--color-x) / 50%)`. `theme()` deprecated.

## RTL
App is RTL-only (`<html lang="ar" dir="rtl">`): use logical utilities `ms-/me-/ps-/pe-/start-/end-/text-start/rounded-s-/border-e-`; don't sprinkle `rtl:` variants. Numbers/phones get `dir="ltr"` + `tabular-nums`.

## Pitfalls (v4)
1. Class names must appear as full literal strings in .templ/.go (map Go values → full class strings; safelist via `@source inline("{bg,text}-risk-{low,mid,high}")`).
2. `border` defaults to currentColor → always give a color (or base-layer default).
3. `ring` = 1px currentColor; use `ring-2 ring-...`.
4. Renames: shadow-sm→shadow-xs, shadow→shadow-sm, rounded→rounded-sm scale shift, outline-none→outline-hidden, opacity utils → `/50` modifiers, flex-grow→grow.
5. Important suffix `flex!`; CSS var arbitrary `bg-(--x)`; variants stack left→right; `hover:` only on hover-capable devices; prefer `gap` over `space-*`; buttons default `cursor:default` (add pointer in base); `hidden` attr beats display utils.
6. `@layer utilities` no longer makes variant-capable classes → use `@utility`.
7. Requires Chrome 111+/Safari 16.4+/Firefox 128+ (fine for managed Edge/Chrome ops PCs).
