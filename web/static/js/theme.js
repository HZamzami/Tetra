/* Kidana theme, shared by every Kidana app and the home page (keep the copies
   identical: mashaer-analytics, Tetra, kidana-qa web/static/js/theme.js and
   home site/theme.js).

   Runs synchronously in <head> so the page paints in the right theme.
   Choice: "light" | "dark" | absent = follow the system. Stored as
   localStorage kd.theme (a JSON string). Sets <html data-theme>; the CSS of
   each app maps the Kidana palette from it. Other scripts listen for the
   "kd-theme" event on window.

   - Any element with data-theme-toggle switches the theme on click and gets
     aria-pressed="true" while dark (no inline script, so it works under CSP).
   - Printing is always light; the page goes back to its theme afterwards.
   - <meta name="theme-color">: its content is the light colour; dark uses
     the dark surface. */
(function () {
  "use strict";
  const KEY = "kd.theme";
  const DARK_BAR = "#222428";
  const root = document.documentElement;
  const media = window.matchMedia ? window.matchMedia("(prefers-color-scheme: dark)") : null;
  let lightBar = "";

  function stored() {
    try {
      const v = JSON.parse(localStorage.getItem(KEY));
      return v === "light" || v === "dark" ? v : "";
    } catch (_) {
      return "";
    }
  }
  function resolved() {
    const s = stored();
    return s || (media && media.matches ? "dark" : "light");
  }
  function paint(t) {
    root.dataset.theme = t;
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      if (!lightBar) lightBar = meta.getAttribute("content") || "#ffffff";
      meta.setAttribute("content", t === "dark" ? DARK_BAR : lightBar);
    }
    document.querySelectorAll("[data-theme-toggle]").forEach((b) => {
      b.setAttribute("aria-pressed", t === "dark" ? "true" : "false");
    });
  }
  function apply() {
    const t = resolved();
    paint(t);
    window.dispatchEvent(new CustomEvent("kd-theme", { detail: { theme: t } }));
  }

  window.KDTheme = {
    get: resolved,
    set(t) {
      try {
        if (t === "light" || t === "dark") localStorage.setItem(KEY, JSON.stringify(t));
        else localStorage.removeItem(KEY);
      } catch (_) {
        /* private mode: the choice lasts for this page only */
      }
      apply();
    },
    toggle() {
      this.set(resolved() === "dark" ? "light" : "dark");
    },
  };

  if (media && media.addEventListener) media.addEventListener("change", () => stored() || apply());
  // Another tab of the same app changed the choice.
  window.addEventListener("storage", (e) => e.key === KEY && apply());
  // Paper is light. Only the attribute flips: listeners (maps) are left alone.
  window.addEventListener("beforeprint", () => (root.dataset.theme = "light"));
  window.addEventListener("afterprint", () => paint(resolved()));
  document.addEventListener("click", (e) => {
    const b = e.target.closest && e.target.closest("[data-theme-toggle]");
    if (b) {
      e.preventDefault();
      window.KDTheme.toggle();
    }
  });
  document.addEventListener("DOMContentLoaded", () => paint(resolved()));

  root.dataset.theme = resolved();
})();
