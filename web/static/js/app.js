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
  const OPS = "عمليات كدانة"; // this center's own call-sign
  const LATE_MS = 5 * 60e3; // same limits as internal/calls/times.go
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
      // What this field was given lately comes first.
      field() { const f = this.$el.closest("[data-flow]"); return f ? f.dataset.flow : kind; },
      recent() { return (store.get("tetra.recent") || {})[this.field()] || []; },
      results() {
        const q = fold(this.q), k = tight(latin(this.q)), all = this.list(), recent = this.recent();
        const seen = (o) => { const i = recent.indexOf(o.c); return i < 0 ? 99 : i; };
        if (!q) return [...all].sort((a, b) => seen(a) - seen(b)).slice(0, 40);
        const short = /^(\D+)(\d+)$/.exec(k), rank = (o) => {
          if (o._k === k) return 0;
          if (o.c === OPS && o._k.startsWith(k)) return 0.5; // ع is enough
          if (short && o._n && o._n[2] === short[2] && o._n[1].startsWith(short[1])) return 1; // س1 = سلامة 1
          if (o._k.startsWith(k)) return 2;
          return o._f.includes(q) ? 3 : 9;
        };
        return all.map((o) => [rank(o), seen(o), o]).filter((x) => x[0] < 9)
          .sort((a, b) => a[0] - b[0] || a[1] - b[1]).slice(0, 40).map((x) => x[2]);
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
        // Enter in an empty, closed field only opens the list: never pick what was not shown.
        if (!this.q && !this.open) { this.hi = 0; this.openList(); return; }
        if (o) { this.remember(o.c); this.value = o.c; this.close(); this.$dispatch("picked", { kind }); }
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
      ops: OPS, later: false, asking: false, typing: { key: "", t: "" }, badCell: "", inCell: "", momentAt: 0, used: [],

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
      async placeSearch() {
        const q = this.placeQ.trim();
        const seq = ++this._placeSeq;
        if (!q) { this.placeHits = []; this.placeOpen = false; return; }
        try {
          const r = await fetch("/places?q=" + encodeURIComponent(q) + "&loc=" + encodeURIComponent(this.s.location || ""), { headers: { Accept: "application/json" } });
          if (!r.ok || seq !== this._placeSeq) return;
          this.placeHits = await r.json(); this.placeHi = 0; this.placeOpen = true; this._placeFor = q;
        } catch { /* offline: «غير مدرج» still works */ }
      },
      placeMove(d) { const n = this.placeHits.length + 1; this.placeOpen = true; this.placeHi = (this.placeHi + d + n) % n; },
      // Enter before the list is shown takes only the one place with exactly this number.
      async placeEnter() {
        const q = this.placeQ.trim();
        if (!q) return this.focusFlow("times");
        if (this._placeFor === q && this.placeOpen) return this.placePick(this.placeHi);
        await this.placeSearch();
        const same = this.placeHits.map((p, i) => (p.label.split(" ").includes(latin(q)) ? i : -1)).filter((i) => i >= 0);
        if (this._placeFor === q && same.length === 1) this.placePick(same[0]);
      },
      placePick(i) {
        const p = this.placeHits[i];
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
      setStatus(v) { this.s.status = v; this.s.statusAt = this.nowTS(); },
      requestPresence() {
        const r = this.others().join(" و ") || "الجهات";
        const where = [this.s.place && this.s.place.label, this.s.site].filter(Boolean).join(" ");
        this.addNote(`طلب ${this.s.callerCode || OPS} حضور ${r} في الموقع${where ? " (" + where + ")" : ""}`);
      },

      // ── keyboard flow ──
      advance(e) {
        const from = e.target.closest("[data-flow]");
        if (!from) return;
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
          const cells = this.cells(), i = cells.findIndex((c) => !c.off && !c.on);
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
      // Leaving a cell keeps what was typed in it. false = it is not a time.
      commitCell(key) {
        if (this.typing.key !== key) return true;
        const t = latin(this.typing.t).trim(), v = this.readCell(key, t);
        if (t && !v) { this.badCell = key; return false; }
        this.setCell(key, !!t, v); this.typing = { key: "", t: "" };
        return true;
      },
      cellEnter(key) {
        const c = this.cells().find((x) => x.key === key), m = this.moment(key);
        if (this.typing.key === key) { if (!this.commitCell(key)) return; }
        else if (!c.at && m) this.useMoment(key, m);
        else if (!c.on && key === "prepared" && !this.writtenLater()) this.setCell(key, true, this.nowTS());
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
      setOutcome(c) { this.s.outcome = this.s.outcome === c ? "" : c; if (this.s.outcome && c !== "duplicate" && !this.s.id) this.finish(); },
      outcomeKey(e) {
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
                                newNotes: this.s.newNotes.map((n) => ({ ...n, at: this.when(n.at) })), events: [], saved: {} });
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
  document.addEventListener("toast", (e) => window.Alpine && Alpine.store("toasts").push(e.detail.msg, e.detail.level));
  document.addEventListener("htmx:responseError", (e) => {
    const s = e.detail.xhr.status;
    const msg = s === 403 ? "لا تملك صلاحية لهذا الإجراء." : s === 404 ? "العنصر غير موجود (ربما حُذف)." : "حدث خطأ في الخادم. حاول مرة أخرى.";
    Alpine.store("toasts").push(msg, "error", 6000);
  });
  document.addEventListener("htmx:sendError", () => Alpine.store("toasts").push("تعذّر الاتصال بالخادم. تحقق من الشبكة.", "error", 6000));
})();
