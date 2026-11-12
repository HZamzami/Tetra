---
name: tailwind-v4
description: Tailwind CSS v4.3.5 via standalone CLI (no Node) for Tetra — input.css structure, @source for templ/go, @theme tokens (Tetra design system), data-theme dark variant, @utility components, RTL logical utilities, v4 pitfalls. Load before editing CSS or adding classes in templates.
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
@custom-variant dark (&:where([data-theme=dark], [data-theme=dark] *));
@font-face { font-family:"Readex Pro"; src:url("/static/fonts/ReadexPro.woff2") format("woff2"); font-weight:300 700; font-display:swap; }
@theme { --color-*: initial; --color-tent:#EEF0EC; ... --font-sans:"IBM Plex Sans Arabic",system-ui,sans-serif; --font-sign:"Readex Pro",var(--font-sans); --radius-plate:.5rem; --radius-field:.375rem; }
@utility btn { ... }      /* variant-capable component classes */
```
- Tokens that reference other vars: `@theme inline { ... }`. Theme switching: define semantic CSS vars on `:root` and `[data-theme=dark]` in `@layer base`, then map in `@theme inline { --color-surface: var(--surface); }` so `bg-surface` flips automatically.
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
