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


    A.store("toasts", {
      items: [], seq: 0,
      // Long enough to read; errors stay until closed.
      push(msg, level = "info", ms = 10000) {
        const id = ++this.seq;
        this.items.push({ id, msg, level });
        if (level !== "error") setTimeout(() => this.dismiss(id), ms);
      },
      dismiss(id) { this.items = this.items.filter((t) => t.id !== id); },
    });

    A.store("form", { id: 0, type: "incident" }); // which call is open (highlights the rail row)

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
      list() {
        if (kind !== "codes") return A.store("dir").contacts;
        const t = A.store("form").type || "incident";
        return A.store("dir").codes.filter((c) => c.t === t);
      },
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
      s: {}, peekOpen: false, peekCode: "", draftOffer: false, _timer: null, user: 0,
      logTab: "log", draftLine: "", ctxOpen: false, _dupTimer: null, editing: 0, editText: "",
      unitsFor: "", unitQ: "", agOpen: false,
      placeQ: "", placeHits: [], placeOpen: false, placeHi: 0, _placeSeq: 0,

      init() {
        this.s = JSON.parse(this.$el.dataset.state);
        this.user = Number(this.$el.dataset.user || 0);
        this.normalize();
        this.savedResp = Object.fromEntries(this.s.requested.map((r, i) => [r, this.s.responses[i]]));
        A.store("form").id = this.s.id;
        A.store("form").type = this.s.type;
        this.$watch("s.type", (t) => (A.store("form").type = t));
        this.$watch("s.caseCode", (v, old) => this.onCode(v, old));
        this.$watch("s.requested", () => this.syncPartyStations());
        this.$watch("$store.clock.time", () => {
          if (!this.s.id && !this.s.manual) { this.s.time = A.store("clock").time; this.s.date = A.store("clock").date; }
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
        s.events = s.events || []; s.newNotes = s.newNotes || []; s.noteEdits = s.noteEdits || [];
        s.stations = s.stations || []; s.notes = s.notes || ""; s.site = s.site || "";
        s.stations.forEach((x) => (x.units = x.units || []));
        s.placeId = s.placeId || 0; s.place = s.placeId ? s.place : null;
        s.outcome = s.outcome || ""; s.duplicateOf = s.duplicateOf || 0; s.agencies = s.agencies || [];
      },

      // ── place ──
      setPlace(p) {
        this.s.placeId = p.id; this.s.place = p;
        if (p.location && p.location !== this.s.location) { this.s.location = p.location; this.rebuildStations(this.code); }
        const good = p.lat && p.quality !== "suspect" && p.quality !== "missing";
        this.s.lat = good ? p.lat : null; this.s.lng = good ? p.lng : null;
      },
      // Place picker (Maximo locations: شاخص 17/404, دورة 311016, مبنى …).
      async placeSearch() {
        const q = this.placeQ.trim();
        if (!q) { this.placeHits = []; this.placeOpen = false; return; }
        const seq = ++this._placeSeq;
        try {
          const r = await fetch("/places?q=" + encodeURIComponent(q) + "&loc=" + encodeURIComponent(this.s.location || ""), { headers: { Accept: "application/json" } });
          if (!r.ok || seq !== this._placeSeq) return;
          this.placeHits = await r.json(); this.placeHi = 0; this.placeOpen = true;
        } catch { /* offline: «غير مدرج» still works */ }
      },
      placeMove(d) { const n = this.placeHits.length + 1; this.placeOpen = true; this.placeHi = (this.placeHi + d + n) % n; },
      placePick(i) {
        const p = this.placeHits[i];
        if (!p) { if (this.placeQ.trim()) this.placeUnlisted(); return; }
        this.setPlace(p);
        this.placeQ = ""; this.placeHits = []; this.placeOpen = false;
        this.$nextTick(() => this.focusFlow(this.s.caseCode ? "risk" : "code"));
      },
      placeUnlisted() { this.s.placeId = 0; this.s.place = null; this.s.site = this.placeQ.trim(); this.placeQ = ""; this.placeOpen = false; },
      clearPlace() { this.s.placeId = 0; this.s.place = null; this.s.lat = null; this.s.lng = null; this.s.site = ""; },
      qualityLabel(q) {
        return { ok: "إحداثيات موثوقة", derived: "إحداثيات تقريبية (من المربع)", suspect: "إحداثيات مشكوك فيها", missing: "بدون إحداثيات" }[q] || "";
      },
      digits(v) { return (v || "").replace(/[٠-٩]/g, (d) => "٠١٢٣٤٥٦٧٨٩".indexOf(d)).replace(/\D/g, ""); },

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
        const main = c && c.st ? (c.st[this.s.location] || []).map((n) => prev["main" + n] || { name: n, prepared: false, arrived: false, source: "main", units: [] }) : [];
        const extra = this.s.stations.filter((x) => x.source !== "main" && !main.some((m) => m.name === x.name));
        this.s.stations = [...main, ...extra];
      },
      // A requested call-sign's home station joins the units strip automatically.
      syncPartyStations() {
        if (this.s.type !== "incident") return;
        const home = A.store("dir").homeStation || {};
        for (const r of this.s.requested.filter(Boolean)) {
          const st = home[r];
          if (st && !this.s.stations.some((x) => x.name === st)) this.s.stations.push({ name: st, prepared: false, arrived: false, source: "party", units: [] });
        }
      },
      addPeek() {
        const c = A.store("dir").codeMap[this.peekCode];
        if (!c || !c.st) return;
        for (const n of c.st[this.s.location] || []) {
          if (!this.s.stations.some((x) => x.name === n)) this.s.stations.push({ name: n, prepared: false, arrived: false, source: "peek", units: [] });
        }
        this.peekCode = ""; this.peekOpen = false;
      },

      // ── parties & responses ──
      reqList() { return this.s.requested.filter(Boolean); },
      resp(i) { return this.s.responses[i] || "pending"; },
      cycleResp(i) { const n = { pending: "responded", responded: "no_response", no_response: "pending" }; this.s.responses[i] = n[this.resp(i)]; },
      addParty() { this.s.requested.push(""); this.s.responses.push("pending"); this.$nextTick(() => this.focusFlow("req")); },
      removeParty(i) { this.s.requested.splice(i, 1); this.s.responses.splice(i, 1); },
      pendingParties() { return this.s.requested.map((r, i) => (r && this.resp(i) === "pending" ? i : -1)).filter((i) => i >= 0); },
      ackAll() { for (const i of this.pendingParties()) this.s.responses[i] = "responded"; },
      noResponse() { const i = this.pendingParties()[0]; if (i !== undefined) this.s.responses[i] = "no_response"; },
      requestPresence() {
        const r = this.reqList().join(" و ") || "…";
        const where = [this.s.place && this.s.place.label, this.s.site].filter(Boolean).join(" ");
        this.addNote(`طلب ${this.s.callerCode || "عمليات كدانة"} حضور ${r} في الموقع${where ? " (" + where + ")" : ""}`);
      },

      // ── keyboard flow ──
      advance(e) {
        const from = e.target.closest("[data-flow]");
        if (!from) return;
        const order = { caller: this.usesRequested() ? "req" : "code", req: "code", code: "risk", risk: "line" }[from.dataset.flow];
        this.$nextTick(() => setTimeout(() => this.focusFlow(order), 30));
      },
      focusFlow(name) {
        const root = this.$root;
        if (name === "caller" && !this.usesCaller()) name = "code";
        if (name === "req") {
          if (!this.usesRequested()) name = "code";
          else {
            const reqs = [...root.querySelectorAll('[data-flow="req"]')];
            const empty = reqs.find((r, i) => !this.s.requested[i]);
            if (empty) return empty.querySelector("input[role=combobox]").focus();
            name = this.s.caseCode ? "risk" : "code";
          }
        }
        if (name === "code" && this.s.caseCode) name = "risk";
        if (name === "code" && this.fewCodes()) { const b = root.querySelector('.seg[data-flow="code"] button'); return b && b.focus(); }
        if (name === "risk") {
          if (!this.risks().length || this.s.level) return this.focusLine();
          const b = root.querySelector('[data-flow="risk"] button');
          return b ? b.focus() : this.focusLine();
        }
        if (name === "line") return this.focusLine();
        const el = root.querySelector(`[data-flow="${name}"] input[role=combobox]`);
        if (el) el.focus();
      },
      focusLine() { this.$nextTick(() => { this.logTab = "log"; this.$nextTick(() => this.$refs.line && this.$refs.line.focus()); }); },
      pickRisk(i) { const r = this.risks()[i]; if (r) { this.s.level = r; this.focusLine(); } },

      // ── transcript (structured events) ──
      nowTS() { const c = A.store("clock"); return c.date + " " + c.time; },
      addNote(text) {
        this.s.newNotes.push({ at: this.nowTS(), text });
        this.$nextTick(() => { const t = this.$refs.tl; if (t) t.scrollTop = t.scrollHeight; });
      },
      appendLine() { const t = this.draftLine.trim(); if (!t) return; this.addNote(t); this.draftLine = ""; },
      lines() {
        const out = [];
        const edits = Object.fromEntries(this.s.noteEdits.map((e) => [e.id, e]));
        for (const e of this.s.events) {
          const ed = edits[e.id];
          if (ed && ed.delete) continue;
          out.push({ key: "e" + e.id, id: e.id, time: (e.at || "").slice(11, 19), text: ed ? ed.text : e.text, user: e.user,
                     kind: e.kind === "note" ? "op" : e.kind === "closed" ? "close" : e.kind.startsWith("station") ? "unit" : "system",
                     editable: e.kind === "note" && e.userId === this.user });
        }
        this.s.newNotes.forEach((n, i) => out.push({ key: "n" + i, id: -(i + 1), time: n.at.slice(11, 19), text: n.text, kind: "op", editable: true, user: "" }));
        // preview of what the server records on save
        const ghost = (text) => out.push({ key: "g" + text, time: "", text, kind: "ghost" });
        if (!this.s.id && this.s.caseCode) ghost("تم استلام النداء " + this.s.caseCode);
        this.s.requested.forEach((r, i) => {
          if (!r || (this.savedResp || {})[r] === this.resp(i)) return;
          if (this.resp(i) === "responded") ghost("أكد " + r + " استلام النداء");
          if (this.resp(i) === "no_response") ghost("لم يستجب " + r + " للنداء");
        });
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
      unitTitle(st) { return ["مطلوب — اضغط عند التحضير", "تم التحضير — اضغط عند الوصول", "تم الوصول — اضغط للتصفير"][this.unitState(st)] + " (الزر الأيمن للرجوع)"; },
      pulse(el) { el.classList.remove("pulse"); void el.offsetWidth; el.classList.add("pulse"); },
      cycle(st, el) { const n = (this.unitState(st) + 1) % 3; st.prepared = n >= 1; st.arrived = n === 2; this.pulse(el); },
      back(st, el) { const n = this.unitState(st); if (!n) return; st.prepared = n - 1 >= 1; st.arrived = false; this.pulse(el); },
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
      tapStation(st, el) {
        if (!this.stationUnits(st.name).length && !this.unitQ) return this.cycle(st, el);
        this.unitQ = "";
        this.unitsFor = this.unitsFor === st.name ? "" : st.name;
      },
      unitOf(st, code) { return (st.units || []).find((u) => u.code === code); },
      syncStation(st) {
        const us = st.units || [];
        if (us.length) { st.prepared = us.some((u) => u.prepared); st.arrived = us.some((u) => u.arrived); }
      },
      cycleUnit(st, code) {
        st.units = st.units || [];
        const u = this.unitOf(st, code);
        if (!u) {
          st.units.push({ code, prepared: true, arrived: false });
          const r = store.get("tetra.units") || {};
          r[st.name] = [code, ...(r[st.name] || []).filter((x) => x !== code)].slice(0, 12);
          store.set("tetra.units", r);
        } else if (!u.arrived) u.arrived = true;
        else st.units = st.units.filter((x) => x.code !== code);
        this.syncStation(st);
        if (!st.units.length) { st.prepared = false; st.arrived = false; }
      },
      backUnit(st, code) {
        const u = this.unitOf(st, code);
        if (!u) return;
        if (u.arrived) u.arrived = false; else st.units = st.units.filter((x) => x.code !== code);
        this.syncStation(st);
        if (!st.units.length) { st.prepared = false; st.arrived = false; }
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
          if (!this.$refs.dups || !this.$refs.dups.offsetParent) return;
          htmx.ajax("GET", "/calls?tab=open&q=" + encodeURIComponent(q), { target: this.$refs.dups, swap: "innerHTML" })
            .then(() => {
              const own = this.$refs.dups.querySelector(`[data-id="${id}"]`); if (own) own.remove();
              if (this.s.type !== "incident") return;
              // "مكرر": this call reports the same incident as that one (outcome = duplicate).
              this.$refs.dups.querySelectorAll("[data-id]").forEach((row) => {
                const b = document.createElement("button");
                b.type = "button"; b.className = "btn btn-sm absolute end-3 bottom-2 z-10"; b.textContent = "مكرر";
                b.title = "هذا البلاغ مكرر لهذا النداء";
                b.addEventListener("click", () => { this.s.outcome = "duplicate"; this.s.duplicateOf = +row.dataset.id; });
                const wrap = document.createElement("div"); wrap.className = "relative";
                row.replaceWith(wrap); wrap.append(row, b); // rows are buttons: no button inside
              });
            });
        }, 400);
      },

      // 24h fields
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
      snapNow() { this.s.manual = false; this.s.time = A.store("clock").time; this.s.date = A.store("clock").date; },

      payloadJSON() {
        const req = [], resp = [];
        this.s.requested.forEach((r, i) => { if (r) { req.push(r); resp.push(this.resp(i)); } });
        return JSON.stringify({ ...this.s, requested: req, responses: resp, events: [] });
      },

      // ── draft (kept locally, offered back on the next new call) ──
      isBlank() {
        return !this.s.id && !this.s.callerCode && !this.s.caseCode && !this.s.newNotes.length && !this.s.requested.filter(Boolean).length;
      },
      blank() {
        const ck = A.store("clock");
        return { id: 0, type: this.s.type, date: ck.date, time: ck.time, manual: false, officerId: this.s.officerId, channel: this.s.channel,
                 callerCode: "", requested: [""], responses: ["pending"], caseCode: "", level: "", location: this.s.location || "منى", site: "",
                 placeId: 0, place: null, outcome: "", duplicateOf: 0, agencies: [],
                 lat: null, lng: null, notes: "", status: (A.store("dir").types.find((x) => x.c === this.s.type) || {}).def || "مفتوح",
                 malikRef: "", stations: [], startedAt: Math.floor(Date.now() / 1000), events: [], newNotes: [], noteEdits: [] };
      },
      clearForm() {
        if (!this.isBlank() && !confirm("مسح كل ما كُتب في هذا النداء؟")) return;
        this.s = this.blank(); store.del("tetra.draft");
      },
      saveDraft() { if (this.s.id) return; if (this.isBlank()) store.del("tetra.draft"); else store.set("tetra.draft", this.s); },
      restoreDraft() { const d = store.get("tetra.draft"); if (d) { this.s = { ...this.blank(), ...d, id: 0 }; this.normalize(); } this.draftOffer = false; },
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
