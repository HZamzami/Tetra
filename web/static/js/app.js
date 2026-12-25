// Tetra client: Alpine stores + components. Data always goes through htmx;
// Alpine only keeps local UI state (form edits, draft, clock).
(() => {
  "use strict";

  const store = {
    get(k) { try { return JSON.parse(localStorage.getItem(k)); } catch { return null; } },
    set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch {} },
    del(k) { try { localStorage.removeItem(k); } catch {} },
  };
    // Always show operations time (Riyadh), even if a PC's timezone is wrong.
  const TZ = document.documentElement.dataset.tz || "Asia/Riyadh";
  const fmt = new Intl.DateTimeFormat("en-GB", { timeZone: TZ, hourCycle: "h23", year: "numeric", month: "2-digit",
    day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const clockAt = (d) => {
    const p = Object.fromEntries(fmt.formatToParts(d).map((x) => [x.type, x.value]));
    return { time: `${p.hour}:${p.minute}:${p.second}`, date: `${p.year}-${p.month}-${p.day}`,
             minute: Number(p.hour) * 60 + Number(p.minute) };
  };
  const clockNow = () => clockAt(new Date());
  // Wall-clock arithmetic on "YYYY-MM-DD" and "HH:MM[:SS]" (no time zones involved).
  const wall = (date, time) => Date.parse(date + "T" + time + "Z");
  const addDays = (date, n) => new Date(wall(date, "00:00:00") + n * 864e5).toISOString().slice(0, 10);
  const latin = (v) => (v || "").replace(/[٠-٩]/g, (d) => "٠١٢٣٤٥٦٧٨٩".indexOf(d));
  // What the same keys give on the Arabic layout, for when the keyboard was left on English: s6 is س6.
  const KEYS = Object.fromEntries([..."qwertyuiop[]asdfghjkl;'zxcvnm,./`"].map((k, i) => [k, "ضصثقفغعهخحجدشسيبلاتنمكطئءؤرىةوزظذ"[i]]));
  const arabic = (v) => (v || "").toLowerCase().replace(/b/g, "لا").replace(/[^\d\s]/g, (c) => KEYS[c] || c);
  const OPS = "عمليات كدانة"; // this center's own call-sign
  const LATE_MS = 5 * 60e3; // same limits as internal/calls/times.go
  const LONG_MIN = 180; // a call open longer than this is shown in red
  const CLOSED = "مغلق";
  const QUICK = 450; // ms: the same after a place, where the next Enter saves the call and may well be meant
  const REST = 2500; // ms: and so do the digits left of a sign that was known early, even when they are dictated slowly
  const HABIT = 700; // ms: a key this soon after a field was taken by itself still belongs to that field
  const PAGE = 40; // options drawn at a time in a picker
  // يوم، يومين، 3 أيام، 11 يومًا، 100 يوم
  const counted = (n, one, two, few, many) => (n === 1 ? one : n === 2 ? two : `${n} ${n % 100 > 10 ? many : n % 100 > 2 ? few : one}`);
  const iso = (s) => "\u2066" + s + "\u2069";
  const norm = (s) => (s || "").replace(/ـ/g, "").replace(/\s+/g, " ").trim();
  const fold = (s) => norm(s).toLowerCase().replace(/[أإآ]/g, "ا").replace(/ة/g, "ه").replace(/ى/g, "ي");

  document.addEventListener("alpine:init", () => {
    const A = window.Alpine;

    // Directory data shipped with the console page.
    const raw = document.getElementById("dir-data");
    const dir = raw ? JSON.parse(raw.textContent) : { contacts: [], codes: [], quick: [], shifts: [] };
    dir.contactMap = Object.fromEntries(dir.contacts.map((c) => [c.c, c]));
    dir.codeMap = Object.fromEntries(dir.codes.map((c) => [c.c, c]));
    const tight = (v) => fold(v).replace(/[\s.]/g, "");
    const index = (c, text) => { c._f = fold(text); c._k = tight(c.c); c._n = /^(\D+?)(\d+)$/.exec(c._k); };
    dir.contacts.forEach((c) => index(c, c.c + " " + c.n + " " + c.d));
    dir.codes.forEach((c) => index(c, c.c + " " + c.d + " " + c.t));
    A.store("dir", dir);

    // Moments stamped with F9 while the radio is talking, used when the call is written up.
    A.store("moments", {
      items: [],
      init() {
        const old = clockAt(new Date(Date.now() - 12 * 3600e3)), from = old.date + " " + old.time;
        this.items = (store.get("tetra.moments") || []).filter((m) => m > from);
      },
      add() {
        const n = clockNow(), at = n.date + " " + n.time;
        if (!this.items.includes(at)) this.items.push(at);
        this.keep();
      },
      drop(list) { this.items = this.items.filter((m) => !list.includes(m)); this.keep(); },
      keep() { store.set("tetra.moments", this.items); },
    });

    A.store("clock", {
      time: "", date: "", shift: "", hm: "",
      init() { this.tick(); setInterval(() => this.tick(), 1000); },
      tick() {
        const n = clockNow();
        this.time = n.time; this.date = n.date; this.hm = n.time.slice(0, 5);
        const sh = [...(dir.shifts || [])].sort((a, b) => a.s - b.s);
        let cur = sh[sh.length - 1];
        for (const s of sh) if (s.s <= n.minute) cur = s;
        this.shift = cur ? cur.n : "";
      },
      // How long ago "YYYY-MM-DD HH:MM:SS" was; follows the clock by the minute.
      mins(at) { return this.hm ? Math.max(0, (wall(this.date, this.hm) - wall(at.slice(0, 10), at.slice(11, 16))) / 6e4) : 0; },
      long(at) { return this.mins(at) >= LONG_MIN; },
      since(at) {
        const m = this.mins(at);
        return m < 1 ? "الآن" : "منذ " + this.span(m);
      },
      span(m) {
        const h = Math.floor(m / 60), d = Math.floor(h / 24);
        return (m < 60 ? counted(m, "دقيقة", "دقيقتين", "دقائق", "دقيقة") : h < 24 ? counted(h, "ساعة", "ساعتين", "ساعات", "ساعة") : counted(d, "يوم", "يومين", "أيام", "يومًا"));
      },
    });


    A.store("toasts", {
      items: [], seq: 0,
      // Long enough to read; errors stay until closed.
      push(msg, level = "info", ms = 10000, undo = null) {
        const id = ++this.seq;
        this.items.push({ id, msg, level, undo });
        if (level !== "error") setTimeout(() => this.dismiss(id), ms);
      },
      dismiss(id) { this.items = this.items.filter((t) => t.id !== id); },
      undo(t) { this.dismiss(t.id); callStatus(t.undo.id, { status: t.undo.status }); },
    });

    A.store("form", { id: 0, type: "incident" }); // which call is open (highlights the rail row)

    A.store("card", {
      img: "", lat: "", lng: "",
      now: () => new Date().toLocaleString("sv-SE", { timeZone: "Asia/Riyadh" }).slice(0, 16),
      photo(e) {
        const f = e.target.files && e.target.files[0];
        if (!f) return;
        const r = new FileReader();
        r.onload = () => (this.img = r.result);
        r.readAsDataURL(f);
      },
      dms() {
        const conv = (v, pos, neg) => {
          const n = parseFloat(v);
          if (isNaN(n)) return "";
          const a = Math.abs(n), d = Math.floor(a), m = Math.floor((a - d) * 60), s = ((a - d - m / 60) * 3600).toFixed(1);
          return `${d}° ${m}' ${s}" ${n >= 0 ? pos : neg}`;
        };
        const la = conv(this.lat, "N", "S"), lo = conv(this.lng, "E", "W");
        return la && lo ? `${la}  ${lo}` : "";
      },
    });

    // ── Rail (tabs, and closing a call from the list) ──
    // The server answers with a toast; the list refreshes when the change is announced.
    const callStatus = (id, values) => htmx.ajax("POST", `/calls/${id}/status`, { source: "#close-ask", swap: "none", values });
    const openForm = () => { const f = document.getElementById("call-form"); return f ? A.$data(f) : null; };

    // The question «كيف انتهى؟», shared by the list and the map: each has its own ask(id), step(±1) and leave().
    const closer = () => ({
      closing: 0, call: {}, dup: false, dupOf: "",
      choices() { return this.call.type === "incident" ? A.store("dir").outcomes : [{ c: "", n: "نعم" }]; },
      askKey(e) {
        if (e.ctrlKey || e.altKey || e.metaKey) return;
        const d = { ArrowDown: 1, ArrowUp: -1 }[e.key];
        if (e.key === "Escape") { e.preventDefault(); this.leave(); }
        else if (d) { e.preventDefault(); this.step(d); }
        else if (!this.dup) {
          const o = this.choices()[Number(latin(e.key)) - 1];
          if (o) { e.preventDefault(); this.choose(o.c); }
        }
      },
      choose(outcome) {
        if (outcome === "duplicate" && !this.dup) { this.dup = true; this.$nextTick(() => document.getElementById("close-dup").focus()); return; }
        callStatus(this.closing, { status: CLOSED, outcome, duplicate_of: this.dup ? latin(this.dupOf).replace(/\D/g, "") : "" });
        this.leave();
      },
    });

    A.data("rail", () => ({
      ...closer(), tab: "open",
      seek: false, want: 0, back: null, _root: null, // Alt+C: search, then close the first match
      init() { this._root = this.$el; },
      select(t) {
        this.tab = t; this.closing = 0;
        this.refresh();
      },
      refresh() { this.$nextTick(() => htmx.trigger("#call-list", "refresh")); },
      field() { return document.getElementById("rail-search"); },
      rows() { return [...this._root.querySelectorAll("#call-list [data-id]")]; },
      row(id) { return this.rows().find((r) => Number(r.dataset.id) === id); },
      // ↑ ↓ walk the list, and go between it and the search field.
      arrows(e) {
        const d = { ArrowDown: 1, ArrowUp: -1 }[e.key], all = this.rows();
        if (!d || !all.length) return;
        e.preventDefault();
        const i = all.indexOf(e.target.closest("[data-id]")) + d;
        if (i < 0) this.field().focus(); else if (all[i]) all[i].focus();
      },
      searchKey(e) {
        if (e.key === "ArrowDown") return this.arrows(e);
        if (!this.seek) return;
        if (e.key === "Escape") { e.preventDefault(); this.leave(); }
        else if (e.key === "Enter") { e.preventDefault(); this.want = Date.now(); this.refresh(); }
        else if (/^\d$/.test(latin(e.key)) && Date.now() - this.want < 1500) e.preventDefault(); // an answer before the question is shown is not a search
      },
      // Alt+C with no saved call on the form: which one ended?
      find() {
        if (!this.seek) this.back = document.activeElement;
        this.seek = true; this.closing = 0;
        const go = () => { this.field().focus(); this.field().select(); };
        go(); // at once: the next key is already the place
        if (this.tab !== "open") { this.select("open"); if (document.activeElement !== this.field()) setTimeout(go, 40); } // hidden on «الوحدات»
      },
      // Enter waits for the list of what is typed now, not of an earlier letter.
      listed(e) {
        if (e.detail.target.id !== "call-list") return;
        const q = new URL(e.detail.pathInfo.finalRequestPath, location.href).searchParams.get("q");
        if (this.want && q === this.field().value) {
          this.want = 0;
          const first = this.rows()[0];
          if (first) this.ask(Number(first.dataset.id));
        } else if (this.closing && !this.row(this.closing)) this.leave(); // someone else closed it
      },
      ask(id) {
        const f = openForm(), r = this.row(id);
        if (f && f.s.id === id) { this.back = null; this.leave(); return f.askClose(); } // with what is being changed there
        if (!r || this.tab !== "open") return;
        if (!this.closing && !this.seek) this.back = document.activeElement;
        this.closing = id; this.call = { ...r.dataset }; this.dup = false; this.dupOf = "";
        this.$nextTick(() => { document.getElementById("close-ask").focus(); r.scrollIntoView({ block: "nearest" }); });
      },
      step(d) {
        const f = openForm(), all = this.rows().filter((r) => !f || Number(r.dataset.id) !== f.s.id), to = all[all.indexOf(this.row(this.closing)) + d];
        if (to) this.ask(Number(to.dataset.id));
      },
      // Back to where the operator was: closing one call does not disturb another being written.
      leave() {
        const at = document.activeElement, here = at === document.body || this._root.contains(at), back = this.back;
        if (this.seek) { this.field().value = ""; this.refresh(); }
        this.closing = this.want = 0; this.seek = false; this.back = null;
        if (here && back && back.isConnected && back !== document.body) back.focus();
      },
    }));

    // ── The map: a light for each open call ──
    // Lights are placed on the chart in metres; "view" is the part of it on screen.
    A.data("board", () => ({
      ...closer(),
      calls: [], view: { x: 0, y: 0, w: 1, h: 1 }, at: store.get("tetra.map") || "", ready: false, lost: false, moving: false, wall: false,
      init() {
        const sky = this.$refs.sky;
        if (!this.regions().some((r) => r.name === this.at)) this.at = "";
        this.show(this.fit("")); // the whole of the Mashaer first, then the part last looked at
        const whole = () => {
          // Full screen by the button or by F11, which the page is not told about.
          this.wall = !!document.fullscreenElement || (innerHeight >= screen.height - 2 && innerWidth >= screen.width - 2);
          document.documentElement.classList.toggle("on-wall", this.wall);
        };
        whole(); addEventListener("resize", whole); document.addEventListener("fullscreenchange", whole);
        new ResizeObserver(() => { if (!this._raf) this.show(this.fit(this.at)); }).observe(sky);
        setTimeout(() => { this.fly(this.fit(this.at)); this.refresh(); }, 500);
        this.listen();
        setInterval(() => this.refresh(), 60e3); // in case an announcement was missed
      },
      regions() { return A.store("dir").regions || []; },
      listen() {
        const es = new EventSource("/events");
        es.addEventListener("calls-changed", () => this.refresh());
        es.onopen = () => this.refresh();
        // A server that restarts refuses for a moment, and the browser then stops trying.
        es.onerror = () => { this.lost = true; if (es.readyState === 2) setTimeout(() => this.listen(), 5e3); };
      },
      async refresh() {
        if (this._busy) { this._again = true; return; }
        this._busy = true;
        try {
          const had = this.open().map((c) => c.id).slice(0, 300).join(",");
          const r = await fetch("/map/calls?had=" + had);
          if (r.redirected) { location.href = "/login"; return; }
          if (!r.ok) throw new Error(r.status);
          this.merge(await r.json());
          this.lost = false;
        } catch { this.lost = true; }
        this._busy = false;
        if (this._again) { this._again = false; this.refresh(); }
      },
      merge(now) {
        const first = !this.ready, here = new Map(now.calls.map((c) => [c.id, c])), known = new Map(this.calls.map((c) => [c.id, c]));
        const kept = this.calls.filter((c) => {
          if (c.over || here.has(c.id)) return true;
          if (!now.ended.includes(c.id)) return false; // deleted: it simply goes
          const m = A.store("clock").mins(c.at);
          c.over = m < 1 ? "أُغلق في حينه" : "أُغلق بعد " + A.store("clock").span(m);
          setTimeout(() => { this.calls = this.calls.filter((x) => x.id !== c.id || !x.over); this.tags(); }, 7e3);
          return true;
        });
        let n = 0;
        now.calls.forEach((c) => {
          const old = known.get(c.id);
          if (old && !old.over) { Object.assign(old, c); return; }
          if (old) kept.splice(kept.indexOf(old), 1); // closed a moment ago, and opened again
          const lit = { ...c, over: "", fresh: true, side: "", wait: first ? 700 + Math.min(n++ * 140, 1800) : 0 };
          kept.push(lit);
          setTimeout(() => { const x = this.calls.find((y) => y.id === c.id); if (x) x.fresh = false; }, lit.wait + 9e3);
        });
        this.calls = kept.sort((a, b) => (a.at < b.at ? -1 : a.at > b.at ? 1 : a.id - b.id));
        this.ready = true;
        if (this.closing && !here.has(this.closing)) this.leave();
        this.tags();
      },
      open() { return this.calls.filter((c) => !c.over); },
      lit() { return this.calls.filter((c) => c.x !== null); },
      rest() { return this.open().filter((c) => !c.side); }, // with no light, or no room for its words
      // Many lights at once are drawn smaller, so that each can still be told apart.
      glow() { return Math.min(1, Math.max(0.3, 2 / Math.sqrt(this.lit().length || 1))).toFixed(2); },
      late(c) { return !c.over && A.store("clock").long(c.at); },
      line(c) { return [c.code, c.what, c.place, c.who].filter(Boolean).join(" · "); },
      title() {
        const n = this.open().length;
        return n === 0 ? "لا نداء مفتوح" : n === 1 ? "نداء واحد مفتوح" : n === 2 ? "نداءان مفتوحان" : counted(n, "", "", "نداءات", "نداءً") + (n % 100 > 10 ? " مفتوحًا" : " مفتوحة");
      },

      // What to show for a مشعر, or for all: its box with a margin, widened to the shape of the screen.
      fit(name) {
        const rs = this.regions().filter((r) => !name || r.name === name), b = this.$refs.sky.getBoundingClientRect();
        if (!rs.length || !b.width) return this.view;
        const x0 = Math.min(...rs.map((r) => r.x)), y0 = Math.min(...rs.map((r) => r.y));
        const x1 = Math.max(...rs.map((r) => r.x + r.w)), y1 = Math.max(...rs.map((r) => r.y + r.h));
        const k = Math.max((x1 - x0) / (b.width * 0.86), (y1 - y0) / (b.height * 0.82)), w = b.width * k, h = b.height * k;
        return { x: (x0 + x1 - w) / 2, y: (y0 + y1 - h) / 2, w, h };
      },
      show(v, moving = false) {
        this.view = v; this.moving = moving;
        this.$refs.dots.setAttribute("viewBox", [v.x, v.y, v.w, v.h].map((n) => n.toFixed(1)).join(" "));
        if (!moving) this.tags();
      },
      go(name) { this.at = name; store.set("tetra.map", name); this.fly(this.fit(name)); },
      fly(to, ms = 1500) {
        cancelAnimationFrame(this._raf);
        const from = { ...this.view }, t0 = performance.now(), mid = (v) => [v.x + v.w / 2, v.y + v.h / 2];
        const same = Math.abs(from.w - to.w) < 1 && Math.abs(from.x - to.x) < 1 && Math.abs(from.y - to.y) < 1;
        if (same || matchMedia("(prefers-reduced-motion: reduce)").matches) { this._raf = 0; return this.show(to); }
        const [ax, ay] = mid(from), [bx, by] = mid(to), grow = Math.log(to.w / from.w);
        const step = (t) => {
          const p = Math.min(1, (t - t0) / ms), e = p < 0.5 ? 4 * p ** 3 : 1 - (2 - 2 * p) ** 3 / 2;
          const w = from.w * Math.exp(grow * e), h = w * to.h / to.w;
          // Closing in, the way to go shrinks with the width, so the target stays on a straight line.
          const q = Math.abs(grow) < 0.01 ? e : (1 - Math.exp(grow * e)) / (1 - Math.exp(grow));
          this.show({ x: ax + (bx - ax) * q - w / 2, y: ay + (by - ay) * q - h / 2, w, h }, p < 1);
          this._raf = p < 1 ? requestAnimationFrame(step) : 0;
        };
        this._raf = requestAnimationFrame(step);
      },
      spot(x, y) { const v = this.view; return `left:${((x - v.x) / v.w * 100).toFixed(3)}%;top:${((y - v.y) / v.h * 100).toFixed(3)}%`; },
      // Words go beside a light only where they cover no other light and no other words;
      // the calls left without are listed under the count.
      tags() {
        const b = this.$refs.sky.getBoundingClientRect(), em = parseFloat(getComputedStyle(this._root || this.$root).fontSize), v = this.view;
        if (!b.width || !this.calls.length) return;
        const px = (c) => [(c.x - v.x) / v.w * b.width, (c.y - v.y) / v.h * b.height];
        const all = this.lit(), dots = all.map(px), taken = [], W = 17 * em, H = 4.6 * em, gap = 1.5 * em;
        const top = { x: b.width - 19 * em, y: 0, w: 19 * em, h: 6 * em };
        const hit = (p, q) => p.x < q.x + q.w && q.x < p.x + p.w && p.y < q.y + q.h && q.y < p.y + p.h;
        const first = (c) => (c.id === this.closing ? 0 : c.over || c.fresh ? 1 : 2);
        this.calls.forEach((c) => { if (c.x === null) c.side = ""; });
        [...all].sort((p, q) => first(p) - first(q)).forEach((c) => {
          const [x, y] = px(c);
          const fits = (side) => {
            const r = { x: side === "left" ? x - gap - W : x + gap, y: y - H / 2, w: W, h: H };
            return r.x > 0 && r.x + W < b.width && r.y > 0 && r.y + H < b.height && !hit(r, top) && !taken.some((t) => hit(r, t))
              && !dots.some(([dx, dy], i) => all[i] !== c && dx > r.x - em && dx < r.x + W + em && dy > r.y - em && dy < r.y + H + em) && (taken.push(r), true);
          };
          c.side = x < 0 || x > b.width || y < 0 || y > b.height ? "" : [c.side || "left", "left", "right"].find(fits) || "";
        });
      },

      // Closing from the map.
      key(e) {
        const here = document.getElementById("close-ask").contains(e.target);
        if (this.closing && !here && !e.altKey) return this.askKey(e); // answered before the question had the focus
        if (e.altKey && !e.ctrlKey && e.code === "KeyC") {
          e.preventDefault();
          if (this.closing) this.step(1); else if (this.open().length) this.ask(this.open()[0].id); // the oldest first
        } else if (e.code === "KeyF" && !e.altKey && !e.ctrlKey && !e.metaKey && !/^(INPUT|TEXTAREA)$/.test(e.target.tagName)) this.full();
      },
      ask(id) {
        const c = this.open().find((x) => x.id === id);
        if (!c) return;
        this.closing = id; this.call = { code: c.code || c.what, place: c.place, who: c.who, type: c.type }; this.dup = false; this.dupOf = "";
        this.tags();
        this.$nextTick(() => document.getElementById("close-ask").focus());
      },
      step(d) { const all = this.open(), to = all[(all.findIndex((c) => c.id === this.closing) + d + all.length) % all.length]; if (to) this.ask(to.id); },
      leave() { this.closing = 0; this.tags(); },
      full() { if (document.fullscreenElement) document.exitFullscreen(); else document.documentElement.requestFullscreen().catch(() => {}); },
    }));

    // ── Code picker (contacts or case codes) ──
    A.data("picker", (kind, placeholder = "") => ({
      kind, placeholder, value: "", q: "", open: false, hi: 0, max: PAGE,
      list() {
        if (kind !== "codes") return A.store("dir").contacts;
        const t = A.store("form").type || "incident";
        return A.store("dir").codes.filter((c) => c.t === t);
      },
      // What this field was given lately comes first.
      field() { const f = this.$el.closest("[data-flow]"); return f ? f.dataset.flow : kind; },
      recent() { return (store.get("tetra.recent") || {})[this.field()] || []; },
      results() { return this.find(this.said()); },
      // What was typed, read on the Arabic layout if as it stands it finds nothing.
      said() { return /[a-z;'[\]`]/i.test(this.q) && !this.find(this.q).length && this.find(arabic(this.q)).length ? arabic(this.q) : this.q; },
      find(typed) {
        const q = fold(typed), k = tight(latin(typed)), all = this.list(), recent = this.recent();
        const seen = (o) => { const i = recent.indexOf(o.c); return i < 0 ? 99 : i; };
        if (!q) return [...all].sort((a, b) => seen(a) - seen(b)).slice(0, this.max);
        const short = /^(\D+)(\d+)$/.exec(k), rank = (o) => {
          if (o._k === k) return 0;
          if (o.c === OPS && o._k.startsWith(k)) return 0.5; // ع is enough
          if (short && o._n && o._n[2] === short[2] && o._n[1].startsWith(short[1])) return 1; // س1 = سلامة 1
          if (o._k.startsWith(k)) return 2;
          return o._f.includes(q) ? 3 : 9;
        };
        return all.map((o) => [rank(o), seen(o), o]).filter((x) => x[0] < 9)
          .sort((a, b) => a[0] - b[0] || a[1] - b[1]).slice(0, this.max).map((x) => x[2]);
      },
      exact() { return !!A.store("dir").contactMap[norm(this.q)]; },
      info(v) {
        if (kind === "codes") { const c = A.store("dir").codeMap[v]; return c ? c.d : "رمز غير معروف"; }
        const c = A.store("dir").contactMap[v];
        return c ? (c.n || c.p || "") : "غير موجود في الدليل";
      },
      plateFor(v) {
        if (kind === "codes") return "plate-3";
        const c = A.store("dir").contactMap[v];
        return c ? c.k : "plate-unknown";
      },
      focus() { this.$refs.q.focus(); },
      openList() { this.open = true; },
      close() { this.open = false; this.q = ""; this.max = PAGE; },
      // One step wraps around once the whole list is drawn; a page stops at the ends.
      move(d) {
        if (!this.open) { this.hi = 0; this.openList(); return this.show(); }
        if (this.hi + d >= this.max - 1) this.max += PAGE;
        const n = this.results().length, to = this.hi + d;
        if (!n) return;
        this.hi = Math.abs(d) === 1 && n < this.max ? (to + n) % n : Math.min(Math.max(to, 0), n - 1);
        this.show();
      },
      // Keeps the highlighted option in view.
      show() {
        this.$nextTick(() => { const l = this.$refs.list, o = l && l.querySelectorAll('[role="option"]')[this.hi]; if (o) o.scrollIntoView({ block: "nearest" }); });
      },
      more(el) { if (el.scrollTop + el.clientHeight > el.scrollHeight - 80 && this.results().length === this.max) this.max += PAGE; },
      // Typing. A case code is taken as soon as no other code could follow: 91 is 9.1, but 71 may still be 7.10.
      typed(e) {
        this.openList(); this.hi = 0; this.max = PAGE; this.show();
        const k = tight(latin(this.said())), field = this.field(), short = /^(\D+)(\d+)$/.exec(k);
        if (!k || !/^insert/.test(e.inputType || "")) return;
        let fits = [];
        if (field === "code") fits = this.list().filter((c) => c._k.startsWith(k)).map((c) => [c, c._k === k]);
        // A caller likewise: ط1 is طاقة 1 at once, but س1 may be سلامة 1 or سلامة 12.
        else if (field === "caller" && short) fits = this.list().filter((c) => c._n && c._n[1].startsWith(short[1]) && c._n[2].startsWith(short[2])).map((c) => [c, c._n[2] === short[2]]);
        if (fits.length === 1 && fits[0][1]) this.take(fits[0][0].c, this.q);
      },
      take(c, auto = "") { this.remember(c); this.value = c; this.close(); this.$dispatch("picked", { kind, auto }); },
      pick(i) {
        const o = this.results()[i];
        // Enter in an empty, closed field only opens the list: never pick what was not shown.
        if (!this.q && !this.open) { this.hi = 0; this.openList(); return; }
        if (o) this.take(o.c);
        else if (kind === "contacts" && this.q) this.useTyped();
      },
      remember(c) {
        const all = store.get("tetra.recent") || {}, f = this.field();
        all[f] = [c, ...(all[f] || []).filter((x) => x !== c)].slice(0, 12);
        store.set("tetra.recent", all);
      },
      useTyped() { this.value = norm(this.q); this.close(); this.$dispatch("picked", { kind }); },
      clear() { this.value = ""; this.$nextTick(() => this.focus()); },
    }));

    // ── The call form ──
    A.data("callForm", () => ({
      s: {}, peekOpen: false, peekCode: "", draftOffer: false, _timer: null, user: 0,
      logTab: "log", draftLine: "", ctxOpen: false, _dupTimer: null, editing: 0, editText: "",
      unitsFor: "", unitQ: "", agOpen: false,
      placeQ: "", placeHits: [], placeOpen: false, placeHi: 0, _placeSeq: 0, _placeFor: "", _root: null,
      ops: OPS, later: false, asking: false, typing: { key: "", t: "" }, badCell: "", inCell: "", momentAt: 0, used: [], auto: null, closing: false,

      init() {
        this._root = this.$el; // $root is lost once the field that asked for it is gone
        this.s = JSON.parse(this.$el.dataset.state);
        this.user = Number(this.$el.dataset.user || 0);
        this.normalize();
        A.store("form").id = this.s.id;
        A.store("form").type = this.s.type;
        this.$watch("s.type", (t) => (A.store("form").type = t));
        this.$watch("s.caseCode", (v, old) => this.onCode(v, old));
        this.$watch("s.requested", () => this.syncPartyStations());
        if (!this.s.id) {
          if (this.isBlank()) this.fillOps();
          this.$watch("s.type", () => this.fillOps());
          this.$watch("s.callerCode", (v, old) => { if (v === OPS || old === OPS) this.fillOps(); });
        }
        this.$watch("$store.clock.time", () => {
          // The call time runs with the clock only until the operator starts writing.
          if (!this.s.id && !this.s.manual && this.isBlank()) this.snapNow();
        });
        if (!this.s.id) {
          if (!this.s.channel) this.s.channel = store.get("tetra.channel") || "";
          this.$watch("s.channel", (v) => store.set("tetra.channel", v));
          const d = store.get("tetra.draft");
          if (d && this.isBlank() && (d.caseCode || d.callerCode || (d.newNotes || []).length)) this.draftOffer = true;
          this._timer = setInterval(() => this.saveDraft(), 4000);
        }
        if (!this.s.id) this.$nextTick(() => setTimeout(() => { if (!document.activeElement || document.activeElement === document.body) this.focusFlow("caller"); }, 60));
      },
      destroy() {
        clearInterval(this._timer);
      },
      normalize() {
        const s = this.s;
        s.type = s.type || "incident";
        s.requested = s.requested && s.requested.length ? s.requested : [""];
        s.responses = s.responses || [];
        while (s.responses.length < s.requested.length) s.responses.push("pending");
        s.responsesAt = s.responses.map((_, i) => (s.responsesAt || [])[i] || "");
        s.events = s.events || []; s.newNotes = s.newNotes || []; s.noteEdits = s.noteEdits || [];
        s.timeEdits = s.timeEdits || []; s.saved = s.saved || {}; s.statusAt = s.statusAt || "";
        s.stations = s.stations || []; s.notes = s.notes || ""; s.site = s.site || "";
        s.stations.forEach((x) => (x.units = x.units || []));
        s.placeId = s.placeId || 0; s.place = s.placeId ? s.place : null;
        s.outcome = s.outcome || ""; s.duplicateOf = s.duplicateOf || 0; s.agencies = s.agencies || [];
      },

      // Most calls are made to this center, so it is filled in. A call it makes itself needs the other party.
      fillOps() {
        const s = this.s, ours = ["incident", "request"].includes(s.type) && s.callerCode !== OPS && !!this.contact(OPS).c;
        if (s.requested.length !== 1) return;
        if (ours && !s.requested[0]) s.requested[0] = OPS;
        else if (!ours && s.requested[0] === OPS) s.requested[0] = "";
      },

      // ── place ──
      setPlace(p) {
        this.s.placeId = p.id; this.s.place = p;
        if (p.location && p.location !== this.s.location) { this.s.location = p.location; this.rebuildStations(this.code); }
        const good = p.lat && p.quality !== "suspect" && p.quality !== "missing";
        this.s.lat = good ? p.lat : null; this.s.lng = good ? p.lng : null;
      },
      // Place picker (Maximo locations: شاخص 17/404, دورة 311016, مبنى …).
      async placeSearch(e) {
        const q = this.placeQ.trim();
        const seq = ++this._placeSeq;
        if (!q) { this.placeHits = []; this.placeOpen = false; return; }
        try {
          const r = await fetch("/places?q=" + encodeURIComponent(q) + "&loc=" + encodeURIComponent(this.s.location || ""), { headers: { Accept: "application/json" } });
          if (!r.ok || seq !== this._placeSeq) return;
          this.placeHits = await r.json(); this.placeHi = 0; this.placeOpen = true; this._placeFor = q; this.placeShow();
          const first = this.placeHits[0];
          // Taken as soon as it can be no other place, even before its last digit: the rest, if it is still typed, is checked by autoKey.
          if (first && first.sure && e && /^insert/.test(e.inputType || "") && this.placeQ.trim() === q)
            this.placePick(0, { q, code: this.digits(first.code) === this.digits(q) ? "" : this.digits(first.code), until: e.timeStamp + QUICK, rest: e.timeStamp + REST });
        } catch { /* offline: «غير مدرج» still works */ }
      },
      placeMove(d) { const n = this.placeHits.length + 1; this.placeOpen = true; this.placeHi = (this.placeHi + d + n) % n; this.placeShow(); },
      placeShow() { this.$nextTick(() => { const o = this._root.querySelectorAll('[data-flow="place"] [role="option"]')[this.placeHi]; if (o) o.scrollIntoView({ block: "nearest" }); }); },
      // Enter before the list is shown takes only the one place with exactly this number.
      async placeEnter() {
        const q = this.placeQ.trim();
        if (!q) return this.focusFlow("times");
        if (this._placeFor === q && this.placeOpen) return this.placePick(this.placeHi);
        await this.placeSearch();
        const same = this.placeHits.map((p, i) => (p.sure || p.label.split(" ").includes(latin(q)) ? i : -1)).filter((i) => i >= 0);
        if (this._placeFor === q && same.length === 1) this.placePick(same[0]);
      },
      placePick(i, auto = null) {
        const p = this.placeHits[i];
        if (auto) this.auto = { flow: "place", ...auto };
        if (!p) { if (this.placeQ.trim()) this.placeUnlisted(); return; }
        this.setPlace(p);
        this.placeQ = ""; this.placeHits = []; this.placeOpen = false; this._placeSeq++;
        this.$nextTick(() => this.focusFlow(this.s.caseCode ? "risk" : "code"));
      },
      placeUnlisted() { this.s.placeId = 0; this.s.place = null; this.s.site = this.placeQ.trim(); this.placeQ = ""; this.placeOpen = false; this._placeSeq++; this.$nextTick(() => this.focusFlow("risk")); },
      clearPlace() { this.s.placeId = 0; this.s.place = null; this.s.lat = null; this.s.lng = null; this.s.site = ""; },
      qualityLabel(q) {
        return { ok: "إحداثيات موثوقة", derived: "إحداثيات تقريبية (من المربع)", suspect: "إحداثيات مشكوك فيها", missing: "بدون إحداثيات" }[q] || "";
      },
      digits(v) { return latin(v).replace(/\D/g, ""); },

      // ── call types ──
      get code() { return A.store("dir").codeMap[this.s.caseCode] || null; },
      typeName(t) { const x = A.store("dir").types.find((y) => y.c === t); return x ? x.n : t; },
      usesCaller() { return this.s.type !== "broadcast"; },
      usesRequested() { return ["incident", "patch", "request", "violation"].includes(this.s.type); },
      usesLocation() { return this.s.type === "incident" || this.s.type === "request"; },
      codesOfType() { return A.store("dir").codes.filter((c) => c.t === this.s.type); },
      fewCodes() { return ["unit_status", "radio_check", "patch", "request"].includes(this.s.type); },
      setTypeIdx(i) { const t = A.store("dir").types[i]; if (t) this.setType(t.c); },
      setType(t) {
        if (this.s.type === t) return;
        this.s.type = t;
        A.store("form").type = t;
        if (this.code && this.code.t !== t) { this.s.caseCode = ""; this.s.level = ""; }
        if (!this.usesLocation()) this.s.stations = [];
        if (!this.s.id) {
          const def = A.store("dir").types.find((x) => x.c === t);
          if (def) this.s.status = def.def;
        }
        this.$nextTick(() => this.focusFlow(this.usesCaller() && !this.s.callerCode ? "caller" : (this.usesRequested() ? "req" : "code")));
      },
      pickCode(c) { this.s.caseCode = c; this.$nextTick(() => this.focusFlow("risk")); },

      risks() {
        const c = this.code;
        if (!c || !c.r || !c.r.length) return [];
        return c.num ? [A.store("dir").assess, ...c.r] : c.r;
      },
      riskTone(r) {
        if (/^10|كلي|غير طبيعية|عاجل/.test(r)) return "tone-alarm";
        if (/^5|جزئي|هام/.test(r)) return "tone-warn";
        if (/^1 |طبيعية|^تعميم$/.test(r)) return "tone-ok";
        return "tone-ink";
      },
      riskColor(l) {
        if (!l || l === "لا ينطبق") return "transparent";
        return { "tone-alarm": "var(--alarm)", "tone-warn": "var(--warn)", "tone-ok": "var(--ok)" }[this.riskTone(l)] || "var(--ink-3)";
      },
      onCode(v, old) {
        if (v === old) return;
        const risks = this.risks();
        if (!risks.includes(this.s.level)) this.s.level = risks.length === 1 ? risks[0] : "";
        this.rebuildStations(this.code);
      },
      setLocation(loc) { if (!this.usesLocation()) return; this.s.location = loc; this.rebuildStations(this.code); },
      rebuildStations(c) {
        if (this.s.type !== "incident") { this.s.stations = []; return; }
        const prev = Object.fromEntries(this.s.stations.map((x) => [x.source + x.name, x]));
        const main = c && c.st ? (c.st[this.s.location] || []).map((n) => prev["main" + n] || { name: n, prepared: false, arrived: false, preparedAt: "", arrivedAt: "", source: "main", units: [] }) : [];
        const extra = this.s.stations.filter((x) => x.source !== "main" && !main.some((m) => m.name === x.name));
        this.s.stations = [...main, ...extra];
      },
      // A requested call-sign's home station joins the units strip automatically.
      syncPartyStations() {
        if (this.s.type !== "incident") return;
        const home = A.store("dir").homeStation || {};
        for (const r of this.s.requested.filter(Boolean)) {
          const st = home[r];
          if (st && !this.s.stations.some((x) => x.name === st)) this.s.stations.push({ name: st, prepared: false, arrived: false, preparedAt: "", arrivedAt: "", source: "party", units: [] });
        }
      },
      addPeek() {
        const c = A.store("dir").codeMap[this.peekCode];
        if (!c || !c.st) return;
        for (const n of c.st[this.s.location] || []) {
          if (!this.s.stations.some((x) => x.name === n)) this.s.stations.push({ name: n, prepared: false, arrived: false, preparedAt: "", arrivedAt: "", source: "peek", units: [] });
        }
        this.peekCode = ""; this.peekOpen = false;
      },

      // ── parties & responses ──
      reqList() { return this.s.requested.filter(Boolean); },
      resp(i) { return this.s.responses[i] || "pending"; },
      setResp(i, v) { this.s.responses[i] = v; this.s.responsesAt[i] = v === "pending" ? "" : this.nowTS(); },
      cycleResp(i) { this.setResp(i, { pending: "responded", responded: "no_response", no_response: "pending" }[this.resp(i)]); },
      addParty() { this.s.requested.push(""); this.s.responses.push("pending"); this.s.responsesAt.push(""); this.$nextTick(() => this.focusFlow("req")); },
      removeParty(i) { this.s.requested.splice(i, 1); this.s.responses.splice(i, 1); this.s.responsesAt.splice(i, 1); },
      others() { return this.reqList().filter((r) => r !== OPS); }, // the center does not confirm its own calls
      pendingParties() { return this.s.requested.map((r, i) => (r && r !== OPS && this.resp(i) === "pending" ? i : -1)).filter((i) => i >= 0); },
      ackAll() { for (const i of this.pendingParties()) this.setResp(i, "responded"); },
      noResponse() { const i = this.pendingParties()[0]; if (i !== undefined) this.setResp(i, "no_response"); },
      setStatus(v) { this.s.status = v; this.s.statusAt = this.nowTS(); if (v !== CLOSED) this.closing = false; },
      // Alt+C on a saved call: saying how it ended closes and saves it.
      canClose() { return !!this.s.id && this.s.saved.status !== CLOSED; },
      askClose() { this.setStatus(CLOSED); this.closing = true; this.finish(); },
      requestPresence() {
        const r = this.others().join(" و ") || "الجهات";
        const where = [this.s.place && this.s.place.label, this.s.site].filter(Boolean).join(" ");
        this.addNote(`طلب ${this.s.callerCode || OPS} حضور ${r} في الموقع${where ? " (" + where + ")" : ""}`);
      },

      // ── keyboard flow ──
      // After a field was taken without Enter: an Enter pressed out of habit, in the
      // same rhythm as the typing, does nothing; Backspace goes back to what was typed.
      // The rest of a sign's number is taken in too, and a digit that is not in it
      // means another number was being typed: back to the field, with all of it.
      autoKey(e) {
        const a = this.auto, plain = !e.ctrlKey && !e.altKey && !e.metaKey;
        if (!a || ["Shift", "Alt", "Control", "Meta"].includes(e.key)) return;
        // While one field gives way to the next, a fast key may come when neither has the focus.
        if (e.target !== document.body && !this._root.contains(e.target)) { this.auto = null; return; }
        if (a.back) {
          if (e.target.closest('[data-flow="place"]') || !plain || !/^[\d/]$/.test(latin(e.key))) { this.auto = null; return; }
          e.preventDefault(); e.stopPropagation(); this.placeQ += latin(e.key);
          return;
        }
        if (a.code && plain && e.timeStamp < a.rest && /^[\d/]$/.test(latin(e.key))) {
          e.preventDefault(); e.stopPropagation();
          a.q += latin(e.key); a.until = e.timeStamp + QUICK; a.rest = e.timeStamp + REST;
          const n = this.digits(a.q);
          if (!a.code.startsWith(n)) this.reopen("place", a.q);
          else if (a.code === n) a.code = ""; // all of it: the next digit is for the next field
          return;
        }
        const habit = e.key === "Enter" && !e.ctrlKey && e.timeStamp < a.until, back = e.key === "Backspace" && !e.target.value;
        if (!habit) this.auto = null;
        if (!habit && !back) return;
        e.preventDefault(); e.stopPropagation();
        if (back) { this.auto = null; this.reopen(a.flow, a.q.slice(0, -1)); }
      },
      reopen(flow, q) {
        const input = () => this._root.querySelector(`[data-flow="${flow}"] input[role=combobox]`);
        if (flow !== "place") {
          if (flow === "code") this.s.caseCode = ""; else this.s.callerCode = "";
          this.$nextTick(() => { const el = input(), list = A.$data(el); list.q = q; list.hi = 0; el.focus(); list.openList(); });
        } else {
          this.clearPlace(); this.placeQ = q; this.auto = { flow, q, back: true };
          this.$nextTick(() => { input().focus(); this.placeSearch(); });
        }
      },
      advance(e) {
        const from = e.target.closest("[data-flow]");
        if (!from) return;
        if (e.detail.auto) this.auto = { flow: from.dataset.flow, q: e.detail.auto, until: e.timeStamp + HABIT };
        const order = { caller: this.usesRequested() ? "req" : "code", req: "code", code: "risk" }[from.dataset.flow];
        this.$nextTick(() => setTimeout(() => this.focusFlow(order), 30));
      },
      focusFlow(name) {
        const root = this._root;
        if (name === "caller" && !this.usesCaller()) name = "code";
        if (name === "req") {
          if (!this.usesRequested()) name = "code";
          else {
            const reqs = [...root.querySelectorAll('[data-flow="req"]')];
            const empty = reqs.find((r, i) => !this.s.requested[i]);
            if (empty) {
              const input = empty.querySelector("input[role=combobox]"), list = A.$data(input);
              input.focus();
              if (list.recent().length) { list.hi = 0; list.openList(); } // usually the same as last time: Enter
              return;
            }
            name = this.s.caseCode ? "risk" : "code";
          }
        }
        if (name === "code" && this.s.caseCode) name = "risk";
        if (name === "code" && this.fewCodes()) { const b = root.querySelector('.seg[data-flow="code"] button'); return b && b.focus(); }
        if (name === "risk") {
          const b = root.querySelector('[data-flow="risk"] button');
          if (this.risks().length && !this.s.level && b) return b.focus();
          name = "place";
        }
        if (this.s.id && ["place", "times"].includes(name)) return this.focusLine();
        if (name === "place") {
          const p = root.querySelector('[data-flow="place"] input[role=combobox]');
          if (this.usesLocation() && !this.s.placeId && !this.s.site && p) return p.focus();
          name = "times";
        }
        if (name === "times") {
          // A live call already has its time, so go straight to calling the stations.
          const live = !this.s.manual && !this.writtenLater() && !this.moment("call");
          const cells = this.cells(), call = live ? cells.findIndex((c) => c.key === "prepared" && !c.off && !c.on) : -1;
          const i = call < 0 ? cells.findIndex((c) => !c.off && !c.on) : call;
          return i < 0 ? this.finish() : this.focusCell(cells[i].key);
        }
        if (name === "line") return this.focusLine();
        const el = root.querySelector(`[data-flow="${name}"] input[role=combobox]`);
        if (el) el.focus();
      },
      focusLine() { this.$nextTick(() => { this.logTab = "log"; this.$nextTick(() => { const l = this._root.querySelector('[data-flow="line"]'); if (l) l.focus(); }); }); },
      pickRisk(i) { const r = this.risks()[i]; if (r) this.setRisk(r); },
      setRisk(r) { this.s.level = r; this.$nextTick(() => this.focusFlow("place")); },
      // On the risk buttons: 1, 5, 0 (= 10), or the first letter (ج / ك).
      riskKey(e) {
        const k = fold(latin(e.key));
        if (k.length !== 1 || e.ctrlKey || e.altKey || e.metaKey || k === " ") return;
        const r = this.risks().find((x) => (/\d/.test(k) ? x.split(" ")[0] === (k === "0" ? "10" : k) : fold(x).startsWith(k)));
        if (r) { e.preventDefault(); this.setRisk(r); }
      },
      // Arrows move along a row of buttons; the row reads right to left.
      rowArrows(e) {
        const d = { ArrowLeft: 1, ArrowRight: -1 }[e.key];
        if (!d) return;
        const all = [...e.currentTarget.querySelectorAll("button")], b = all[all.indexOf(document.activeElement) + d];
        if (b) { e.preventDefault(); b.focus(); }
      },

      // ── times row: the whole call as 1642 43 45 58 1720 ──
      // on = it happened; at = when, empty if not known.
      cells() {
        const s = this.s, out = [], party = s.responses.findIndex((v, i) => s.requested[i] && s.requested[i] !== OPS && v === "responded");
        out.push({ key: "call", name: "النداء", on: !!s.manual, at: s.manual ? s.time.slice(0, 5) : "" });
        if (this.usesRequested() && s.type !== "violation" && this.others().length) out.push({ key: "ack", name: "الاستلام", on: party >= 0, at: party < 0 ? "" : this.when(s.responsesAt[party]) });
        if (s.type !== "incident") return out;
        const called = this.plain().filter((x) => x.prepared);
        out.push({ key: "prepared", name: "التحضير", off: !this.plain().length, on: !!called.length, at: called.length ? this.when(called[0].preparedAt) : "" });
        for (const x of this.plain()) if (x.arrived) out.push({ key: "arrived|" + x.name, name: "وصول " + x.name.replace("محطة ", ""), on: true, at: this.when(x.arrivedAt) });
        out.push({ key: "closed", name: "الإغلاق", on: s.status === "مغلق", at: s.status === "مغلق" ? this.when(s.statusAt) : "" });
        return out;
      },
      // Stations handled as a whole; one with named units keeps its times on them.
      plain() { return this.s.stations.filter((x) => !x.units.length); },
      // Writes one step; on=false takes it back, at="" means it happened at an unknown time.
      setCell(key, on, at) {
        const s = this.s;
        if (key === "call") {
          if (!on) return this.snapNow();
          s.manual = true;
          if (at.length > 5) { s.date = at.slice(0, 10); s.time = at.slice(11).padEnd(8, ":00"); }
          else { s.time = at + ":00"; this.callTimeTyped(); }
        } else if (key === "ack") {
          s.requested.forEach((r, i) => {
            if (!r || this.resp(i) === "no_response") return;
            s.responses[i] = on ? "responded" : "pending"; s.responsesAt[i] = on ? at : "";
          });
        } else if (key === "closed") {
          s.status = on ? "مغلق" : "مفتوح"; s.statusAt = on ? at : "";
          if (!on) s.outcome = "";
        } else if (key === "prepared") {
          // All of them are called at once; correcting the time leaves out those taken off.
          const all = this.plain(), called = all.filter((x) => x.prepared);
          for (const x of called.length ? called : all) { x.prepared = on || x.arrived; x.preparedAt = on ? at : ""; }
        } else {
          const x = s.stations.find((y) => "arrived|" + y.name === key);
          if (x) { x.arrived = on; x.arrivedAt = on ? at : ""; }
        }
      },
      // The last known time before this step.
      baseOf(key) {
        let at = this.s.time.slice(0, 5);
        for (const c of this.cells()) { if (c.key === key) break; if (c.on && c.at) at = this.hm(c.at).slice(0, 5); }
        return at;
      },
      // 1642 or 905 = a time · 43 = the next :43 · +3 = three minutes later. "" when it is none of these.
      readCell(key, t) {
        const d = t.replace(/\D/g, ""), hhmm = (m) => String(Math.floor(m / 60) % 24).padStart(2, "0") + ":" + String(m % 60).padStart(2, "0");
        if (d.length > 2) { const v = this.normTime(d.slice(0, 4)).slice(0, 5); return d.length < 5 && /^\d\d:\d\d$/.test(v) ? v : ""; }
        if (!d || key === "call") return "";
        const [h, m] = this.baseOf(key).split(":").map(Number), n = Number(d), base = h * 60 + m;
        if (t.includes("+")) return hhmm(base + n);
        return n > 59 ? "" : hhmm(base + ((n - m + 60) % 60));
      },
      cellText(c) { return this.typing.key === c.key ? this.typing.t : c.at ? this.hm(c.at).slice(0, 5) : ""; },
      // What Enter takes in an empty cell: a stamp, or now while the call is live. ؟ = it happened, time not known.
      cellHint(c) {
        const m = this.moment(c.key);
        return m ? m.slice(11, 16) : c.on ? "؟" : !c.off && !this.writtenLater() && ["call", "prepared"].includes(c.key) ? "الآن" : "";
      },
      cellInput(key, el) {
        const t = latin(el.value).trim(), d = t.replace(/\D/g, ""), n = Number(d);
        this.typing = { key, t: el.value }; this.badCell = "";
        if (/^[-؟?]$/.test(t) && key !== "call") { this.setCell(key, true, ""); return this.nextCell(key); }
        if (t.includes("+")) return;
        // Move on as soon as no further digit could change the meaning.
        if (d.length === 4 || (d.length === 3 && n >= 300) || (key !== "call" && d.length === 2 && n > 23 && n < 60)) this.cellEnter(key);
      },
      // The stations cannot be called before the call, nor half a day from now: such
      // a time, typed while the call has none of its own, is the call's.
      isCallTime(key, t, v) {
        if (key !== "prepared" || this.s.id || this.s.manual || t.replace(/\D/g, "").length < 3) return false;
        const min = (x) => Number(x.slice(0, 2)) * 60 + Number(x.slice(3, 5)), d = min(v) - min(this.s.time);
        return d < 0 || d > 720;
      },
      // Leaving a cell keeps what was typed in it. false = it is not a time, "call" = it was the call's.
      commitCell(key) {
        if (this.typing.key !== key) return true;
        const t = latin(this.typing.t).trim(), v = this.readCell(key, t);
        if (t && !v) { this.badCell = key; return false; }
        const call = !!t && this.isCallTime(key, t, v);
        this.setCell(call ? "call" : key, !!t, v); this.typing = { key: "", t: "" };
        return call ? "call" : true;
      },
      cellEnter(key) {
        const c = this.cells().find((x) => x.key === key), m = this.moment(key);
        if (this.typing.key === key) {
          const done = this.commitCell(key);
          if (!done) return;
          if (done === "call") return this.focusCell(key);
        } else if (!c.at && m) this.useMoment(key, m);
        else if (!c.on && key === "prepared" && !this.writtenLater()) { this.setCell(key, true, this.nowTS()); return this.$nextTick(() => this.submit(this._root)); } // called this minute: nothing is left but to save
        this.nextCell(key);
      },
      nextCell(key, d = 1) {
        this.typing = { key: "", t: "" }; this.momentAt = 0;
        const all = this.cells();
        let i = all.findIndex((c) => c.key === key) + d;
        while (all[i] && all[i].off) i += d;
        if (all[i]) this.focusCell(all[i].key); else if (d > 0) this.finish();
      },
      focusCell(key) { this.$nextTick(() => { const el = this._root.querySelector(`[data-cell="${CSS.escape(key)}"]`); if (el) { el.focus(); el.select(); } }); },
      // After the last time: how it ended, then save.
      finish() {
        this.$nextTick(() => {
          const ask = this.s.type === "incident" && this.s.status === "مغلق" && !this.s.outcome;
          const b = this._root.querySelector(ask ? '[data-flow="outcome"] button' : ".js-save");
          if (b) b.focus();
        });
      },
      setOutcome(c) {
        this.s.outcome = this.s.outcome === c ? "" : c;
        if (!this.s.outcome) return;
        if (this.closing && c === "duplicate") this.$nextTick(() => { this.$refs.dupOf.focus(); this.$refs.dupOf.select(); }); // of which? Enter saves
        else if (this.closing) this.submit(this._root);
        else if (c !== "duplicate" && !this.s.id) this.finish();
      },
      outcomeKey(e) {
        if (e.key === "Escape" && this.closing) { this.setStatus(this.s.saved.status); this.s.statusAt = ""; return; }
        const o = A.store("dir").outcomes[Number(latin(e.key)) - 1];
        if (!o || e.ctrlKey || e.altKey) return;
        e.preventDefault();
        if (this.s.outcome !== o.c) this.setOutcome(o.c);
      },

      // ── moments (F9) ──
      freeMoments() { return A.store("moments").items.filter((m) => !this.used.includes(m)); },
      // The stamps offered in the empty cells, one after the other; ↑ ↓ try another in this cell.
      offers() {
        const out = {}, free = this.freeMoments();
        let last = "", i = 0;
        for (const c of this.cells()) {
          if (c.off) continue;
          if (c.at) { last = c.key === "call" ? this.s.date + " " + c.at : this.dayOf(c.at) + " " + this.hm(c.at).slice(0, 5); continue; }
          const left = free.slice(i).filter((m) => m.slice(0, 16) >= last);
          if (!left.length) break;
          const n = c.key === this.inCell ? ((this.momentAt % left.length) + left.length) % left.length : 0;
          out[c.key] = left[n]; i = free.indexOf(left[n]) + 1; last = left[n].slice(0, 16);
        }
        return out;
      },
      moment(key) { return this.offers()[key] || ""; },
      useMoment(key, m) {
        const hm = m.slice(11, 16);
        this.setCell(key, true, key === "call" ? m : this.dayOf(hm) === m.slice(0, 10) ? hm : m.slice(0, 16));
        this.used.push(m);
      },
      // F9: into the time cell being filled, otherwise kept for later.
      stamp(el) {
        const key = el && el.dataset && el.dataset.cell;
        if (!key) return A.store("moments").add();
        const c = A.store("clock");
        this.setCell(key, true, key === "call" ? c.date + " " + c.time : c.time.slice(0, 5));
        this.nextCell(key);
      },

      // ── transcript (structured events) ──
      nowTS() { const c = A.store("clock"); return c.date + " " + c.time; },

      // A new call is logged live: a tap records the time it was made
      // ("YYYY-MM-DD HH:MM:SS"). Once the call is given an earlier time, or the
      // operator says it happened before, taps no longer tell the time; it is
      // typed ("HH:MM", or "YYYY-MM-DD HH:MM") or left empty = not known.
      looksFinished() { return this.s.type === "incident" && (this.s.status === "مغلق" || this.s.stations.some((x) => x.arrived)); },
      writtenLater() {
        const s = this.s;
        if (s.id || s.live) return false;
        if (this.later) return true;
        const c = clockAt(new Date(s.startedAt * 1000));
        return s.manual && wall(c.date, c.time) - wall(s.date, s.time) >= LATE_MS;
      },
      setLater(on) { this.later = on; this.s.live = !on; this.asking = false; if (on && !this.s.manual) this.focusCell("call"); },
      // A finished incident entered in one go was probably written up afterwards:
      // ask once, so that it does not silently get the time of typing.
      guard(e) {
        const s = this.s;
        if (s.id || s.manual || s.live || this.later || !this.looksFinished()) return;
        e.preventDefault(); e.stopImmediatePropagation();
        if (Date.now() / 1000 - s.startedAt > 600) return this.saveLive();
        this.asking = true;
        setTimeout(() => { const b = this._root.querySelector("[data-ask] button"); if (b) b.focus(); }, 40); // once it is shown
      },
      saveLive() { this.asking = false; this.s.live = true; this.$nextTick(() => this._root.requestSubmit()); },
      when(at) { return at && at.length === 19 && this.writtenLater() ? "" : at || ""; },
      hm(at) { return at.length > 5 && /^\d{4}-/.test(at) ? at.slice(11, 16) : at; },
      badTime(at) { return !!at && !/^(\d{4}-\d\d-\d\d )?\d\d:\d\d(:\d\d)?$/.test(at); },
      // The day a line falls on: a typed "HH:MM" is the first one after the call.
      dayOf(at) {
        if (at.length > 8) return at.slice(0, 10);
        return at < this.s.time.slice(0, 5) ? addDays(this.s.date, 1) : this.s.date;
      },
      // "21/05" when that is not the day of the call.
      otherDay(at) {
        if (!at || this.badTime(at)) return "";
        const day = this.dayOf(at);
        return day === this.s.date ? "" : day.slice(8, 10) + "/" + day.slice(5, 7);
      },
      // Before the call, or later than now: the server refuses it.
      notYet(at) {
        if (!at || at.length === 19 || this.badTime(at) || !/^\d{4}-\d\d-\d\d$/.test(this.s.date)) return false;
        return this.dayOf(at) + " " + this.hm(at) > this.nowTS();
      },
      // What the operator typed: 1412, 14:12, or 21/5 14:12 for another day.
      typedTime(v, was) {
        const t = latin(v).trim(), m = /^(\d{1,2})[\/.-](\d{1,2})\s+(.+)$/.exec(t);
        const hm = this.normTime(m ? m[3] : t).slice(0, 5);
        if (!t || !/^\d\d:\d\d$/.test(hm)) return t; // the server says what is wrong with it
        if (m) return `${this.s.date.slice(0, 4)}-${m[2].padStart(2, "0")}-${m[1].padStart(2, "0")} ${hm}`;
        if (!this.s.id || was.length < 16) return hm;
        // correcting a known time keeps its day, as far as that is possible
        let day = was.slice(0, 10);
        if (day + " " + hm > this.nowTS()) day = addDays(day, -1);
        if (day + " " + hm < this.s.date + " " + this.s.time.slice(0, 5)) day = addDays(day, 1);
        return day + " " + hm;
      },
      setTime(l, el) { const v = this.typedTime(el.value, l.at); l.set(v); el.value = this.hm(v); },
      nextTime(el) {
        const all = [...this.$refs.tl.querySelectorAll("input.tl-time")];
        const next = all.slice(all.indexOf(el) + 1).find((x) => !x.value);
        if (next) next.focus(); else this.focusLine();
      },
      editTime(e, v) {
        this.s.timeEdits = this.s.timeEdits.filter((x) => x.id !== e.id);
        if (v !== (e.known ? e.at : "")) this.s.timeEdits.push({ id: e.id, at: v });
      },
      // What the server will add to the log on save; mirrors Service.Save.
      pending() {
        const s = this.s, out = [], saved = s.saved;
        const add = (key, text, o, k) => out.push({ key, text, at: this.when(o[k]), set: (v) => (o[k] = v), timed: true, kind: "ghost" });
        s.requested.forEach((r, i) => {
          const v = this.resp(i);
          if (!r || v === "pending" || saved["party|" + r] === v) return;
          add("party|" + r, v === "responded" ? "أكد " + r + " استلام النداء" : "لم يستجب " + r + " للنداء", s.responsesAt, i);
        });
        // stations called together are one line with one time
        const called = {};
        if (s.type === "incident") for (const x of this.plain()) if (x.prepared && !saved[`prepared|${x.name}|`]) (called[this.when(x.preparedAt)] ||= []).push(x);
        for (const at in called) {
          const all = called[at];
          out.push({ key: "prepared|" + all[0].name, text: "تم تحضير " + all.map((x) => x.name).join("، "), at, set: (v) => all.forEach((x) => (x.preparedAt = v)), timed: true, kind: "ghost" });
        }
        if (s.type === "incident") for (const st of s.stations) {
          for (const [step, verb] of [["prepared", "تم تحضير "], ["arrived", "تم وصول "]]) {
            if (step === "prepared" && !st.units.length) continue;
            const units = st.units.filter((u) => u[step] && !saved[`${step}|${st.name}|${u.code}`]);
            for (const u of units) add(`${step}|${st.name}|${u.code}`, `${verb}${u.code} (${st.name})`, u, step + "At");
            if (st[step] && !units.length && !saved[`${step}|${st.name}|`]) add(`${step}|${st.name}|`, verb + st.name, st, step + "At");
          }
        }
        return out;
      },
      pendingStatus() {
        const s = this.s, was = s.saved.status || "";
        const type = A.store("dir").types.find((x) => x.c === s.type) || {};
        const text = s.status === was || (!s.id && type.def === "مغلق") ? ""
          : { "قيد المعالجة": "يتم معالجة البلاغ", "مغلق": "تم إغلاق النداء", "مفتوح": was === "مغلق" ? "تمت إعادة فتح النداء" : "" }[s.status];
        return text ? [{ key: "status", text, at: this.when(s.statusAt), set: (v) => (s.statusAt = v), timed: true, kind: "ghost" }] : [];
      },
      addNote(text) {
        this.s.newNotes.push({ at: this.nowTS(), text });
        this.$nextTick(() => { const t = this.$refs.tl; if (t) t.scrollTop = t.scrollHeight; });
      },
      appendLine() { const t = this.draftLine.trim(); if (!t) return; this.addNote(t); this.draftLine = ""; },
      lines() {
        const out = [];
        const edits = Object.fromEntries(this.s.noteEdits.map((e) => [e.id, e]));
        const times = Object.fromEntries(this.s.timeEdits.map((e) => [e.id, e.at]));
        for (const e of this.s.events) {
          const ed = edits[e.id];
          if (ed && ed.delete) continue;
          const own = e.kind !== "note" || e.userId === this.user, now = e.id in times ? times[e.id] : e.known ? e.at : "", last = out[out.length - 1];
          const together = e.kind === "station_prepared" && !e.contact ? [e] : null;
          if (together && last && last.together && last.at === now) {
            const all = last.together; all.push(e);
            last.text += "، " + e.station; last.set = (v) => all.forEach((x) => this.editTime(x, v));
            continue;
          }
          out.push({ key: "e" + e.id, id: e.id, together, text: ed ? ed.text : e.text, user: e.user,
                     at: now, set: (v) => this.editTime(e, v), timed: own && e.kind !== "received",
                     kind: e.kind === "note" ? "op" : e.kind === "closed" ? "close" : e.kind.startsWith("station") ? "unit" : "system",
                     editable: e.kind === "note" && own });
        }
        // preview of what the server records on save
        if (!this.s.id && this.s.caseCode) out.push({ key: "received", text: "تم استلام النداء " + this.s.caseCode, at: this.s.date + " " + this.s.time, timed: false, kind: "ghost" });
        out.push(...this.pending());
        this.s.newNotes.forEach((n, i) => out.push({ key: "n" + i, id: -(i + 1), text: n.text, at: this.when(n.at), set: (v) => (n.at = v), timed: true, kind: "op", editable: true, user: "" }));
        out.push(...this.pendingStatus());
        return out;
      },
      startEdit(l) { this.editing = l.id; this.editText = l.text; },
      saveEdit(l) {
        const t = this.editText.trim();
        if (l.id < 0) { const n = this.s.newNotes[-l.id - 1]; if (n && t) n.text = t; }
        else if (t) { this.s.noteEdits = this.s.noteEdits.filter((e) => e.id !== l.id).concat([{ id: l.id, text: t }]); }
        this.editing = 0;
      },
      deleteLine(l) {
        if (l.id < 0) this.s.newNotes.splice(-l.id - 1, 1);
        else this.s.noteEdits = this.s.noteEdits.filter((e) => e.id !== l.id).concat([{ id: l.id, text: "", delete: true }]);
      },

      // ── units (CAD status cycle) ──
      unitState(st) { return st.arrived ? 2 : st.prepared ? 1 : 0; },
      unitTitle(st) { return ["اضغط عند التحضير", "تم التحضير — اضغط عند الوصول", "تم الوصول — اضغط للتراجع"][this.unitState(st)] + " (الزر الأيمن للرجوع)"; },
      pulse(el) { el.classList.remove("pulse"); void el.offsetWidth; el.classList.add("pulse"); },
      // One place moves a station or a unit between required (0), prepared (1) and arrived (2).
      setStage(x, n) {
        const was = this.unitState(x);
        x.prepared = n >= 1; x.arrived = n === 2;
        if (n < 1) x.preparedAt = ""; else if (was < 1) x.preparedAt = this.nowTS();
        if (n < 2) x.arrivedAt = ""; else if (was < 2) x.arrivedAt = this.nowTS();
      },
      callAll() { for (const st of this.s.stations) if (!this.unitState(st)) this.setStage(st, 1); if (this.writtenLater()) this.focusCell("prepared"); },
      // ✕: it was not called after all, or an added one does not belong here.
      uncall(st, i) { if (this.unitState(st)) { st.units = []; this.setStage(st, 0); } else this.s.stations.splice(i, 1); },
      back(st, el) { const n = this.unitState(st); if (!n) return; this.setStage(st, n - 1); this.pulse(el); },
      unitSummary() { const n = this.s.stations.length, a = this.s.stations.filter((x) => x.arrived).length; return `${a}/${n} وصلت`; },

      // ── which call-sign of a station (اسكان 20 of محطة إسكان) ──
      // Units this operator picked recently come first.
      stationUnits(name) {
        const home = A.store("dir").homeStation || {};
        const recent = (store.get("tetra.units") || {})[name] || [];
        let all = Object.keys(home).filter((c) => home[c] === name && c !== name);
        const q = fold(this.unitQ);
        if (q) all = all.filter((c) => fold(c + " " + (this.contact(c).n || "")).includes(q));
        const rank = (c) => { const i = recent.indexOf(c); return i < 0 ? 99 : i; };
        return all.sort((a, b) => rank(a) - rank(b) || a.localeCompare(b, "ar", { numeric: true }));
      },
      hasUnits(name) { const home = A.store("dir").homeStation || {}; return Object.keys(home).some((c) => home[c] === name && c !== name); },
      openUnits(st) { this.unitQ = ""; this.unitsFor = this.unitsFor === st.name ? "" : st.name; },
      tapStation(st, el) {
        if (st.units.length) return this.openUnits(st);
        const n = this.unitState(st) === 1 ? 2 : 1;
        this.setStage(st, n); this.pulse(el);
        if (!this.s.id && this.writtenLater()) this.focusCell(n === 2 ? "arrived|" + st.name : "prepared");
      },
      unitOf(st, code) { return (st.units || []).find((u) => u.code === code); },
      syncStation(st) {
        const us = st.units || [];
        this.setStage(st, Math.max(0, ...us.map((u) => this.unitState(u))));
      },
      cycleUnit(st, code) {
        st.units = st.units || [];
        const u = this.unitOf(st, code);
        if (!u) {
          st.units.push({ code, prepared: true, arrived: false, preparedAt: this.nowTS(), arrivedAt: "" });
          this.rememberUnit(st.name, code);
        } else if (!u.arrived) this.setStage(u, 2);
        else st.units = st.units.filter((x) => x.code !== code);
        this.syncStation(st);
      },
      rememberUnit(name, code) {
        const r = store.get("tetra.units") || {};
        r[name] = [code, ...(r[name] || []).filter((x) => x !== code)].slice(0, 12);
        store.set("tetra.units", r);
      },
      backUnit(st, code) {
        const u = this.unitOf(st, code);
        if (!u) return;
        if (u.arrived) this.setStage(u, 1); else st.units = st.units.filter((x) => x.code !== code);
        this.syncStation(st);
      },

      // ── context ──
      contact(code) { return A.store("dir").contactMap[code] || {}; },
      plateFor(code) { const c = A.store("dir").contactMap[code]; return c ? c.k : "plate-unknown"; },
      copyPhone(p) {
        try { navigator.clipboard.writeText(p).then(() => A.store("toasts").push("تم نسخ الرقم " + p, "ok", 2500)); }
        catch { A.store("toasts").push(p, "info"); }
      },
      loadDups() {
        const { id, placeId, caseCode, callerCode } = this.s;
        clearTimeout(this._dupTimer);
        if (!(placeId || caseCode || callerCode) || !this.$refs.dups) return;
        this._dupTimer = setTimeout(() => {
          if (!this.$refs.dups || !this.$refs.dups.offsetParent) return;
          htmx.ajax("GET", "/calls/similar?" + new URLSearchParams({ id, place: placeId || 0, code: caseCode, caller: callerCode }), { target: this.$refs.dups, swap: "innerHTML" })
            .then(() => {
              if (this.s.type !== "incident") return;
              // "مكرر": this call reports the same incident as that one (outcome = duplicate).
              this.$refs.dups.querySelectorAll("[data-id]").forEach((row) => {
                const b = document.createElement("button");
                b.type = "button"; b.className = "btn btn-sm absolute end-3 bottom-2 z-10"; b.textContent = "مكرر";
                b.title = "هذا البلاغ مكرر لهذا النداء";
                b.addEventListener("click", () => { this.s.outcome = "duplicate"; this.s.duplicateOf = +row.dataset.id; });
                const wrap = document.createElement("div"); wrap.className = "relative";
                row.querySelector("[data-by]").style.visibility = "hidden"; // the button is there
                row.replaceWith(wrap); wrap.append(row, b); // rows are buttons: no button inside
              });
            });
        }, 400);
      },

      // 24h fields
      normTime(v) {
        const d = latin(v).replace(/[^\d]/g, " ").trim().split(/\s+/).filter(Boolean);
        let h, m, sec;
        if (d.length === 1 && d[0].length >= 3) { const x = d[0].padStart(4, "0"); h = x.slice(0, 2); m = x.slice(2, 4); sec = x.slice(4, 6) || "0"; }
        else { [h, m = "0", sec = "0"] = d; }
        const n = [h, m, sec].map((x) => Number(x));
        if (n.some(isNaN) || n[0] > 23 || n[1] > 59 || n[2] > 59) return v;
        return n.map((x) => String(x).padStart(2, "0")).join(":");
      },
      normDate(v) {
        const t = latin(v).trim();
        let m = /^(\d{4})\D?(\d{1,2})\D?(\d{1,2})$/.exec(t);
        if (m) return `${m[1]}-${m[2].padStart(2, "0")}-${m[3].padStart(2, "0")}`;
        m = /^(\d{1,2})\D(\d{1,2})\D(\d{4})$/.exec(t);
        if (m) return `${m[3]}-${m[2].padStart(2, "0")}-${m[1].padStart(2, "0")}`;
        return t;
      },
      snapNow() {
        const c = A.store("clock");
        this.s.manual = false; this.s.time = c.time; this.s.date = c.date; this.s.startedAt = Math.floor(Date.now() / 1000);
      },
      // Just after midnight, "23:50" is yesterday's.
      callTimeTyped() {
        this.s.time = this.normTime(this.s.time);
        const c = A.store("clock");
        if (!this.s.id && this.s.date === c.date && wall(c.date, this.s.time) - wall(c.date, c.time) > LATE_MS) this.s.date = addDays(c.date, -1);
      },
      // Leaving the field first commits a time that is still being typed.
      submit(form) { if (document.activeElement) document.activeElement.blur(); this.$nextTick(() => form.requestSubmit()); },

      payloadJSON() {
        const req = [], resp = [], respAt = [];
        this.s.requested.forEach((r, i) => { if (r) { req.push(r); resp.push(this.resp(i)); respAt.push(this.when(this.s.responsesAt[i])); } });
        const times = (x) => ({ ...x, preparedAt: this.when(x.preparedAt), arrivedAt: this.when(x.arrivedAt) });
        return JSON.stringify({ ...this.s, requested: req, responses: resp, responsesAt: respAt, statusAt: this.when(this.s.statusAt),
                                stations: this.s.stations.map((st) => ({ ...times(st), units: st.units.map(times) })),
                                newNotes: this.s.newNotes.map((n) => ({ ...n, at: this.when(n.at) })), events: [], saved: { status: this.s.saved.status || "" } });
      },

      // ── draft (kept locally, offered back on the next new call) ──
      isBlank() {
        return !this.s.id && !this.s.callerCode && !this.s.caseCode && !this.s.newNotes.length && !this.others().length;
      },
      blank() {
        const ck = A.store("clock");
        return { id: 0, type: this.s.type, date: ck.date, time: ck.time, manual: false, live: false, officerId: this.s.officerId, channel: this.s.channel,
                 callerCode: "", requested: [""], responses: ["pending"], responsesAt: [""], statusAt: "", timeEdits: [], saved: {}, caseCode: "", level: "", location: this.s.location || "منى", site: "",
                 placeId: 0, place: null, outcome: "", duplicateOf: 0, agencies: [],
                 lat: null, lng: null, notes: "", status: (A.store("dir").types.find((x) => x.c === this.s.type) || {}).def || "مفتوح",
                 malikRef: "", stations: [], startedAt: Math.floor(Date.now() / 1000), events: [], newNotes: [], noteEdits: [] };
      },
      clearForm() {
        if (!this.isBlank() && !confirm("مسح كل ما كُتب في هذا النداء؟")) return;
        this.s = this.blank(); this.fillOps(); this.later = this.asking = false; this.used = []; this.typing = { key: "", t: "" }; store.del("tetra.draft");
      },
      saveDraft() { if (this.s.id) return; if (this.isBlank()) store.del("tetra.draft"); else store.set("tetra.draft", this.s); },
      restoreDraft() { const d = store.get("tetra.draft"); if (d) { this.s = { ...this.blank(), ...d, id: 0 }; this.normalize(); } this.draftOffer = false; },
      discardDraft() { store.del("tetra.draft"); this.draftOffer = false; },
    }));
  });

  // ── global shortcuts: Alt+N new call · Alt+C close a call · Alt+M map · / search ──
  // Hold Alt to reveal key tips.
  const keys = (on) => document.documentElement.classList.toggle("show-keys", on);
  document.addEventListener("keydown", (e) => { if (e.key === "Alt") keys(true); });
  document.addEventListener("keyup", (e) => { if (e.key === "Alt") keys(false); });
  window.addEventListener("blur", () => keys(false));
  document.addEventListener("keydown", (e) => {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName);
    if (e.altKey && (e.key === "n" || e.key === "N" || e.code === "KeyN")) { e.preventDefault(); const b = document.getElementById("new-call"); if (b) b.click(); }
    else if (e.altKey && !e.ctrlKey && e.code === "KeyC" && window.Alpine) {
      const f = document.getElementById("call-form"), r = document.querySelector('[x-data="rail"]'), row = e.target.closest("#call-list [data-id]");
      if (!f || !r) return;
      e.preventDefault();
      const form = Alpine.$data(f), rail = Alpine.$data(r);
      if (row && rail.tab === "open") rail.ask(Number(row.dataset.id)); else if (form.canClose()) form.askClose(); else rail.find();
    }
    else if (e.altKey && !e.ctrlKey && e.code === "KeyM") { e.preventDefault(); location.href = document.getElementById("board") ? "/" : "/map"; }
    else if (e.key === "/" && !typing) { const s = document.getElementById("rail-search"); if (s) { e.preventDefault(); s.focus(); } }
    else if (e.key === "F9" && window.Alpine) {
      e.preventDefault();
      const f = document.getElementById("call-form");
      if (f) Alpine.$data(f).stamp(e.target); else Alpine.store("moments").add();
    }
    else if (/^F[2-8]$/.test(e.key)) {
      const f = document.getElementById("call-form");
      if (f && window.Alpine) { e.preventDefault(); e.stopPropagation(); Alpine.$data(f).setTypeIdx(Number(e.key.slice(1)) - 2); }
    }
  });
  // After htmx loads a fresh new-call form, put the cursor in the caller field.
  document.addEventListener("htmx:afterSwap", (e) => {
    const f = document.getElementById("call-form");
    if (f && e.detail.target && e.detail.target.id === "call-form" && f.getAttribute("hx-post")) {
      setTimeout(() => { const i = f.querySelector('[data-flow="caller"] input[role=combobox]'); if (i) i.focus(); }, 80);
    }
  });

  // ── htmx glue ──
  document.addEventListener("htmx:beforeSwap", (e) => {
    // A saved new call clears the local draft, before the next blank form looks for one.
    // Saving a correction to an older call leaves the draft alone.
    const rq = e.detail.requestConfig;
    if (e.detail.xhr.status === 200 && rq && rq.verb === "post" && rq.elt.id === "call-form") {
      store.del("tetra.draft");
      if (window.Alpine) Alpine.store("moments").drop(Alpine.$data(rq.elt).used);
    }
  });
  // In full screen the map says it itself: the light goes out.
  const onWall = () => document.documentElement.classList.contains("on-wall");
  document.addEventListener("toast", (e) => window.Alpine && !(e.detail.level === "ok" && onWall()) && Alpine.store("toasts").push(e.detail.msg, e.detail.level, undefined, e.detail.undo));
  document.addEventListener("htmx:responseError", (e) => {
    const s = e.detail.xhr.status;
    const msg = s === 403 ? "لا تملك صلاحية لهذا الإجراء." : s === 404 ? "العنصر غير موجود (ربما حُذف)." : "حدث خطأ في الخادم. حاول مرة أخرى.";
    Alpine.store("toasts").push(msg, "error", 6000);
  });
  document.addEventListener("htmx:sendError", () => Alpine.store("toasts").push("تعذّر الاتصال بالخادم. تحقق من الشبكة.", "error", 6000));
})();
