// Tetra client: Alpine stores + components. Data always goes through htmx;
// Alpine only keeps local UI state (form edits, park slots, theme, clock).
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
  const clockNow = () => {
    const p = Object.fromEntries(fmt.formatToParts(new Date()).map((x) => [x.type, x.value]));
    return { time: `${p.hour}:${p.minute}:${p.second}`, date: `${p.year}-${p.month}-${p.day}`,
             minute: Number(p.hour) * 60 + Number(p.minute) };
  };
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
    dir.contacts.forEach((c) => (c._f = fold(c.c + " " + c.n + " " + c.d)));
    dir.codes.forEach((c) => (c._f = fold(c.c + " " + c.d + " " + c.t)));
    A.store("dir", dir);

    A.store("clock", {
      time: "", date: "", shift: "",
      init() { this.tick(); setInterval(() => this.tick(), 1000); },
      tick() {
        const n = clockNow();
        this.time = n.time; this.date = n.date;
        const sh = [...(dir.shifts || [])].sort((a, b) => a.s - b.s);
        let cur = sh[sh.length - 1];
        for (const s of sh) if (s.s <= n.minute) cur = s;
        this.shift = cur ? cur.n : "";
      },
    });

    A.store("theme", {
      dark: false,
      init() {
        const t = document.documentElement.dataset.theme;
        this.dark = t ? t === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
      },
      toggle() {
        this.dark = !this.dark;
        const t = this.dark ? "dark" : "light";
        document.documentElement.dataset.theme = t;
        try { localStorage.setItem("tetra.theme", t); } catch {}
      },
    });

    A.store("toasts", {
      items: [], seq: 0,
      push(msg, level = "info", ms = 4500) {
        const id = ++this.seq;
        this.items.push({ id, msg, level });
        setTimeout(() => this.dismiss(id), ms);
      },
      dismiss(id) { this.items = this.items.filter((t) => t.id !== id); },
    });

    A.store("form", { id: 0 }); // which call is open (highlights the rail row)

    A.store("park", {
      slots: store.get("tetra.park") || [null, null],
      label(s) { return [s.callerCode, (s.requested || [])[0]].filter(Boolean).join(" ← ") || s.caseCode || "نداء معلّق"; },
      save() { store.set("tetra.park", this.slots); },
      put(state) {
        const i = this.slots.findIndex((s) => !s);
        if (i < 0) { A.store("toasts").push("خانتا التعليق ممتلئتان. استكمل أحد النداءات المعلّقة أولاً.", "warn"); return false; }
        this.slots[i] = state; this.save(); return true;
      },
      restore(i) {
        const s = this.slots[i];
        if (!s) return;
        this.slots[i] = null; this.save();
        window.dispatchEvent(new CustomEvent("restore-call", { detail: s }));
      },
    });

    A.store("card", {
      img: "", lat: "", lng: "",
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

    // ── Rail (tabs) ──
    A.data("rail", () => ({
      tab: "open",
      select(t) {
        this.tab = t;
        this.$nextTick(() => htmx.trigger("#call-list", "refresh"));
      },
    }));

    // ── Code picker (contacts or case codes) ──
    A.data("picker", (kind, placeholder = "") => ({
      kind, placeholder, value: "", q: "", open: false, hi: 0,
      list() { return kind === "codes" ? A.store("dir").codes : A.store("dir").contacts; },
      results() {
        const q = fold(this.q);
        const all = this.list();
        if (!q) return all.slice(0, 40);
        const starts = [], has = [];
        for (const o of all) {
          const c = fold(o.c);
          if (c === q || c.startsWith(q)) starts.push(o);
          else if (o._f.includes(q)) has.push(o);
          if (starts.length > 40) break;
        }
        return starts.concat(has).slice(0, 40);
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
      close() { this.open = false; this.q = ""; },
      move(d) { const n = this.results().length; if (!n) return; this.open = true; this.hi = (this.hi + d + n) % n; },
      pick(i) {
        const o = this.results()[i];
        if (o) { this.value = o.c; this.close(); this.$dispatch("picked", { kind }); }
        else if (kind === "contacts" && this.q) this.useTyped();
      },
      useTyped() { this.value = norm(this.q); this.close(); this.$dispatch("picked", { kind }); },
      clear() { this.value = ""; this.$nextTick(() => this.focus()); },
    }));

    // ── The call form ──
    A.data("callForm", () => ({
      s: {}, peekOpen: false, peekCode: "", draftOffer: false, _timer: null,
      logTab: "log", rawLog: false, draftLine: "", ctxOpen: false, _dupTimer: null,

      init() {
        this.s = JSON.parse(this.$el.dataset.state);
        if (!this.s.requested || !this.s.requested.length) this.s.requested = [""];
        A.store("form").id = this.s.id;
        this.$watch("s.caseCode", (v, old) => this.onCode(v, old));
        this.$watch("$store.clock.time", () => {
          if (!this.s.id && !this.s.manual) { this.s.time = A.store("clock").time; this.s.date = A.store("clock").date; }
        });
        if (!this.s.id) {
          if (!this.s.channel) this.s.channel = store.get("tetra.channel") || "";
          this.$watch("s.channel", (v) => store.set("tetra.channel", v));
          const d = store.get("tetra.draft");
          if (d && this.isBlank() && (d.caseCode || d.callerCode || (d.log || "").trim())) this.draftOffer = true;
          this._timer = setInterval(() => this.saveDraft(), 4000);
        }
        this._onRestore = (e) => this.load(e.detail);
        this._onActing = (e) => { if (!this.s.id) this.s.officerId = e.detail.id; };
        window.addEventListener("restore-call", this._onRestore);
        if (!this.s.id) this.$nextTick(() => setTimeout(() => { if (!document.activeElement || document.activeElement === document.body) this.focusFlow("caller"); }, 60));
        window.addEventListener("acting-changed", this._onActing);
      },
      destroy() {
        clearInterval(this._timer);
        window.removeEventListener("restore-call", this._onRestore);
        window.removeEventListener("acting-changed", this._onActing);
      },

      get code() { return A.store("dir").codeMap[this.s.caseCode] || null; },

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
      // ── live road sign ──
      riskColor(l) {
        if (!l || l === "لا ينطبق") return "transparent";
        return { "tone-alarm": "var(--alarm)", "tone-warn": "var(--warn)", "tone-ok": "var(--ok)" }[this.riskTone(l)] || "var(--ink-3)";
      },
      doneCount() {
        const p = this.s.stations.filter((x) => x.prepared).length, a = this.s.stations.filter((x) => x.arrived).length;
        return `تحضير ${p}/${this.s.stations.length} · وصول ${a}/${this.s.stations.length}`;
      },
      signReady() { return !!(this.s.callerCode || this.s.caseCode || this.reqList().length); },
      reqList() { return this.s.requested.filter(Boolean); },
      riskNum(r) {
        if (r === A.store("dir").assess) return "؟";
        const m = /^(\d+)\s*(.*)$/.exec(r);
        return m ? m[1] : r;
      },
      riskWord(r) {
        if (r === A.store("dir").assess) return r;
        const m = /^(\d+)\s*(.*)$/.exec(r);
        return m ? m[2] : "";
      },
      // 24h fields: accept "1405", "14:5", "14.05.30" → "14:05:30"; dates "20261112" / "12/11/2026".
      normTime(v) {
        const d = (v || "").replace(/[^\d]/g, " ").trim().split(/\s+/).filter(Boolean);
        let h, m, sec;
        if (d.length === 1 && d[0].length >= 3) { const x = d[0].padStart(4, "0"); h = x.slice(0, 2); m = x.slice(2, 4); sec = x.slice(4, 6) || "0"; }
        else { [h, m = "0", sec = "0"] = d; }
        const n = [h, m, sec].map((x) => Number(x));
        if (n.some(isNaN) || n[0] > 23 || n[1] > 59 || n[2] > 59) return v;
        return n.map((x) => String(x).padStart(2, "0")).join(":");
      },
      normDate(v) {
        const t = (v || "").trim();
        let m = /^(\d{4})\D?(\d{1,2})\D?(\d{1,2})$/.exec(t);
        if (m) return `${m[1]}-${m[2].padStart(2, "0")}-${m[3].padStart(2, "0")}`;
        m = /^(\d{1,2})\D(\d{1,2})\D(\d{4})$/.exec(t);
        if (m) return `${m[3]}-${m[2].padStart(2, "0")}-${m[1].padStart(2, "0")}`;
        return t;
      },
      locationEdge() {
        return { "منى": "!border-s-mina", "مزدلفة": "!border-s-muzdalifa", "عرفات": "!border-s-arafat" }[this.s.location] || "";
      },
      stationPlate(name) {
        // Stations are departments-as-places: keep them neutral slate.
        return "plate-3";
      },

      // Changing the case code resets level and main stations.
      onCode(v, old) {
        if (v === old) return;
        const c = this.code;
        const risks = this.risks();
        if (!risks.includes(this.s.level)) this.s.level = risks.length === 1 ? risks[0] : "";
        this.rebuildStations(c);
      },
      setLocation(loc) {
        this.s.location = loc;
        this.rebuildStations(this.code);
      },
      rebuildStations(c) {
        const prev = Object.fromEntries(this.s.stations.map((x) => [x.source + x.name, x]));
        const main = c ? (c.st[this.s.location] || []).map((n) => prev["main" + n] || { name: n, prepared: false, arrived: false, source: "main" }) : [];
        const peek = this.s.stations.filter((x) => x.source === "peek" && !main.some((m) => m.name === x.name));
        this.s.stations = [...main, ...peek];
      },
      addPeek() {
        const c = A.store("dir").codeMap[this.peekCode];
        if (!c) return;
        for (const n of c.st[this.s.location] || []) {
          if (!this.s.stations.some((x) => x.name === n)) this.s.stations.push({ name: n, prepared: false, arrived: false, source: "peek" });
        }
        this.peekCode = ""; this.peekOpen = false;
      },

      addQuick(q) {
        const ck = A.store("clock");
        const req = this.s.requested.filter(Boolean).join(" و ");
        const text = q.text.replaceAll("{c}", this.s.callerCode || "…").replaceAll("{r}", req || "…")
          .replaceAll("{time}", iso(ck.time)).replaceAll("{date}", iso(ck.date));
        this.pushLine(text, q.text.includes("{time}"));
        if (q.code && !this.s.caseCode) this.s.caseCode = q.code;
        if (q.status) this.s.status = q.status;
      },

      // ── keyboard flow: each pick jumps to the next blank (caller → requested → code → risk → log) ──
      advance(e) {
        const from = e.target.closest("[data-flow]");
        if (!from) return;
        const order = { caller: "req", req: "code", code: "risk", risk: "line" }[from.dataset.flow];
        this.$nextTick(() => setTimeout(() => this.focusFlow(order), 30));
      },
      focusFlow(name) {
        const root = this.$root;
        if (name === "req") {
          const reqs = [...root.querySelectorAll('[data-flow="req"]')];
          const empty = reqs.find((r, i) => !this.s.requested[i]);
          if (empty) return empty.querySelector("input[role=combobox]").focus();
          name = this.s.caseCode ? "risk" : "code";
        }
        if (name === "code" && this.s.caseCode) name = "risk";
        if (name === "risk") {
          if (!this.risks().length || this.s.level) return this.focusLine();
          const b = root.querySelector('[data-flow="risk"] button');
          return b ? b.focus() : this.focusLine();
        }
        if (name === "line") return this.focusLine();
        const el = root.querySelector(`[data-flow="${name}"] input[role=combobox]`);
        if (el) el.focus();
      },
      focusLine() { this.$nextTick(() => { this.logTab = "log"; this.rawLog = false; this.$nextTick(() => this.$refs.line && this.$refs.line.focus()); }); },
      pickRisk(i) { const r = this.risks()[i]; if (r) { this.s.level = r; this.focusLine(); } },

      // ── transcript ──
      pushLine(text, hasTime) {
        const line = hasTime ? text : iso(A.store("clock").time) + " " + text;
        this.s.log = (this.s.log ? this.s.log.trimEnd() + "\n" : "") + line;
        this.$nextTick(() => { const t = this.$refs.tl; if (t) t.scrollTop = t.scrollHeight; });
      },
      appendLine() {
        const t = this.draftLine.trim();
        if (!t) return;
        this.pushLine(t, false);
        this.draftLine = "";
      },
      lines() {
        const out = [];
        const timeIn = /بتمام الساعة\s*\u2066?(\d{1,2}:\d{2}(?::\d{2})?)/;
        const lead = /^\u2066?(\d{1,2}:\d{2}(?::\d{2})?)\u2069?\s+/;
        for (let raw of (this.s.log || "").split("\n")) {
          raw = raw.trim();
          if (!raw || raw.startsWith("تم تحضير ") || raw.startsWith("تم وصول ")) continue;
          let time = "", text = raw, m;
          if ((m = lead.exec(text))) { time = m[1]; text = text.slice(m[0].length); }
          else if ((m = timeIn.exec(text))) { time = m[1]; }
          const kind = text.startsWith("تم إغلاق") ? "close"
            : /^(تم استلام طلب|تم فتح النداء)/.test(text) ? "system" : "op";
          if (kind !== "op") text = text.replace(/\s*بتمام الساعة.*$/, "");
          out.push({ time, text: text.replace(/[\u2066-\u2069]/g, ""), kind });
        }
        // live station summary (rebuilt by the server on save)
        const p = this.s.stations.filter((x) => x.prepared).map((x) => x.name);
        const a = this.s.stations.filter((x) => x.arrived).map((x) => x.name);
        if (p.length) out.push({ time: "", text: "تم تحضير " + p.join("، "), kind: "unit" });
        if (a.length) out.push({ time: "", text: "تم وصول " + a.join("، "), kind: "unit" });
        // what the server will add on save
        if (!this.s.id && this.s.caseCode) out.push({ time: "", text: "تم استلام طلب رقم " + this.s.caseCode, kind: "ghost" });
        if (!this.s.id && this.s.status === "مفتوح" && this.s.caseCode) out.push({ time: "", text: "تم فتح النداء", kind: "ghost" });
        return out;
      },

      // ── units (CAD status cycle) ──
      unitState(st) { return st.arrived ? 2 : st.prepared ? 1 : 0; },
      unitTitle(st) { return ["مطلوب — اضغط عند التحضير", "تم التحضير — اضغط عند الوصول", "تم الوصول — اضغط للتصفير"][this.unitState(st)] + " (الزر الأيمن للرجوع)"; },
      pulse(el) { el.classList.remove("pulse"); void el.offsetWidth; el.classList.add("pulse"); },
      cycle(st, el) {
        const n = (this.unitState(st) + 1) % 3;
        st.prepared = n >= 1; st.arrived = n === 2; this.pulse(el);
      },
      back(st, el) {
        const n = this.unitState(st);
        if (!n) return;
        st.prepared = n - 1 >= 1; st.arrived = false; this.pulse(el);
      },
      unitSummary() {
        const n = this.s.stations.length, p = this.s.stations.filter((x) => x.prepared).length, a = this.s.stations.filter((x) => x.arrived).length;
        return `${a}/${n} وصلت`;
      },

      // ── context ──
      contact(code) { return A.store("dir").contactMap[code] || {}; },
      plateFor(code) { const c = A.store("dir").contactMap[code]; return c ? c.k : "plate-unknown"; },
      copyPhone(p) {
        try { navigator.clipboard.writeText(p).then(() => A.store("toasts").push("تم نسخ الرقم " + p, "ok", 2500)); }
        catch { A.store("toasts").push(p, "info"); }
      },
      loadDups() {
        const q = this.s.callerCode || this.s.caseCode;
        const id = this.s.id;
        clearTimeout(this._dupTimer);
        if (!q || !this.$refs.dups) return;
        this._dupTimer = setTimeout(() => {
          if (getComputedStyle(this.$refs.dups).display === "none" || !this.$refs.dups.offsetParent) return;
          htmx.ajax("GET", "/calls?tab=open&q=" + encodeURIComponent(q), { target: this.$refs.dups, swap: "innerHTML" })
            .then(() => { const own = this.$refs.dups.querySelector(`[data-id="${id}"]`); if (own) own.remove(); });
        }, 400);
      },

      snapNow() {
        this.s.manual = false;
        this.s.time = A.store("clock").time; this.s.date = A.store("clock").date;
      },

      payloadJSON() {
        return JSON.stringify({ ...this.s, requested: this.s.requested.filter(Boolean) });
      },

      isBlank() {
        return !this.s.id && !this.s.callerCode && !this.s.caseCode && !(this.s.log || "").trim() && !this.s.requested.filter(Boolean).length;
      },
      blank() {
        const ck = A.store("clock");
        return { id: 0, date: ck.date, time: ck.time, manual: false, officerId: this.s.officerId, channel: this.s.channel,
                 callerCode: "", requested: [""], caseCode: "", level: "", location: this.s.location, log: "", notes: "",
                 status: "مفتوح", malikRef: "", stations: [], startedAt: Math.floor(Date.now() / 1000) };
      },
      load(state) {
        if (this.s.id) { // editing a saved call: restore into a fresh new-call form
          htmx.ajax("GET", "/calls/new", { target: "#call-form", swap: "outerHTML" }).then(() =>
            window.dispatchEvent(new CustomEvent("restore-call", { detail: state })));
          return;
        }
        if (!this.isBlank() && !A.store("park").put(JSON.parse(JSON.stringify(this.s)))) return;
        this.s = { ...this.blank(), ...state };
        this.draftOffer = false;
        if (!this.s.requested.length) this.s.requested = [""];
      },
      park() {
        if (this.s.id) return;
        if (this.isBlank()) { A.store("toasts").push("لا يوجد شيء لتعليقه.", "info"); return; }
        if (A.store("park").put(JSON.parse(JSON.stringify(this.s)))) {
          this.s = this.blank(); store.del("tetra.draft");
          A.store("toasts").push("تم تعليق النداء. اضغط عليه في الأعلى لاستكماله.", "ok");
        }
      },
      clearForm() {
        if (!this.isBlank() && !confirm("مسح كل ما كُتب في هذا النداء؟")) return;
        this.s = this.blank(); store.del("tetra.draft");
      },
      saveDraft() {
        if (this.s.id) return;
        if (this.isBlank()) store.del("tetra.draft"); else store.set("tetra.draft", this.s);
      },
      restoreDraft() {
        const d = store.get("tetra.draft");
        if (d) this.s = { ...this.blank(), ...d, id: 0 };
        this.draftOffer = false;
      },
      discardDraft() { store.del("tetra.draft"); this.draftOffer = false; },
    }));
  });

  // ── global shortcuts: Alt+N new call · / search ──
  // Hold Alt to reveal key tips.
  const keys = (on) => document.documentElement.classList.toggle("show-keys", on);
  document.addEventListener("keydown", (e) => { if (e.key === "Alt") keys(true); });
  document.addEventListener("keyup", (e) => { if (e.key === "Alt") keys(false); });
  window.addEventListener("blur", () => keys(false));
  document.addEventListener("keydown", (e) => {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName);
    if (e.altKey && (e.key === "n" || e.key === "N" || e.code === "KeyN")) { e.preventDefault(); const b = document.getElementById("new-call"); if (b) b.click(); }
    else if (e.key === "/" && !typing) { const s = document.getElementById("rail-search"); if (s) { e.preventDefault(); s.focus(); } }
  });
  // After htmx loads a fresh new-call form, put the cursor in the caller field.
  document.addEventListener("htmx:afterSwap", (e) => {
    const f = document.getElementById("call-form");
    if (f && e.detail.target && e.detail.target.id === "call-form" && f.getAttribute("hx-post")) {
      setTimeout(() => { const i = f.querySelector('[data-flow="caller"] input[role=combobox]'); if (i) i.focus(); }, 80);
    }
  });

  // ── htmx glue ──
  document.addEventListener("htmx:afterRequest", (e) => {
    // Successful create clears the local draft.
    if (e.detail.successful && e.detail.elt && e.detail.elt.id === "call-form") store.del("tetra.draft");
  });
  document.addEventListener("toast", (e) => window.Alpine && Alpine.store("toasts").push(e.detail.msg, e.detail.level));
  document.addEventListener("htmx:responseError", (e) => {
    const s = e.detail.xhr.status;
    const msg = s === 403 ? "لا تملك صلاحية لهذا الإجراء." : s === 404 ? "العنصر غير موجود (ربما حُذف)." : "حدث خطأ في الخادم. حاول مرة أخرى.";
    Alpine.store("toasts").push(msg, "error", 6000);
  });
  document.addEventListener("htmx:sendError", () => Alpine.store("toasts").push("تعذّر الاتصال بالخادم. تحقق من الشبكة.", "error", 6000));
})();
