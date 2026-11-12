# Tetra: نداءات العمليات (Kidana operations call log)

Server-rendered web app for logging radio calls across منى / مزدلفة / عرفات. Operators use it from a browser; nothing installs on the ops PCs.

**Stack:** Go 1.27 · chi · templ · htmx 2 (+ SSE) · Alpine 3 · Tailwind v4 (standalone CLI) · SQLite (modernc, pure Go) · sqlc · goose · Docker + Caddy.

## Run it (dev)

```sh
make dev          # http://localhost:8080   (first login: admin / admin12345, then you must change it)
make test         # unit tests
make gen          # after editing SQL queries or .templ files outside `make dev`
```

The host needs only Docker. Go, templ, sqlc, air and Tailwind live in the `tools` image (`Dockerfile`, target `tools`). Dev data is kept in `./devdata/`.

## How it works

| Concept | Where |
|---|---|
| Calls: derived fields, automatic log lines, closing, audit | `internal/calls` |
| Directory (contacts, case codes, channels, shifts), cleanup + first-run seed | `internal/directory`, `internal/db/seed/*.tsv` |
| Schema / queries | `internal/db/migrations`, `internal/db/queries` → `internal/db/gen` (sqlc) |
| Accounts, sessions (SQLite store), acting-for | `internal/auth` |
| Live updates (SSE) | `internal/realtime`, `GET /events` |
| Excel export (exact legacy 25 columns) / import | `internal/excel` |
| Routes + handlers | `internal/web` |
| UI components / pages | `web/templates/*.templ`, `web/styles/input.css`, `web/static/js/app.js` |

- **الكاتب vs ضابط المحطة.** The writer is always the signed-in user and cannot be changed. The officer defaults to whoever the user is "acting for" (switcher at the top of the side list) and can be changed per call. Every create, edit, close, reopen and delete is written to the audit log.
- **Shifts.** وردية المحطة is computed from the call time. The default is three 8-hour shifts (أ 06–14, ب 14–22, ج 22–06); boundaries can be edited under Admin → القنوات والورديات.
- **Call duration** (مدة المكالمة) is measured from when the new-call form was opened to the first save.
- **Automatic log lines** are added on save: "تم استلام طلب رقم …", "تم فتح النداء …", "تم إغلاق النداء …", and "تم تحضير / تم وصول …" rebuilt from the station toggles.
- **AI** (field extraction, voice dictation) is off. `internal/ai` holds the interfaces. To add a provider, implement them and set `AI_PROVIDER` and `AI_API_KEY` on the server; keys never reach the browser.

## Database and Power BI

SQLite file: `/data/tetra.db` in production (the `app_data` volume) and `devdata/tetra.db` in dev. The schema is in `internal/db/migrations/0001_init.sql`, and the reporting views are in `0002_bi_views.sql`.

**Conventions**
- Every table has a surrogate `id`; foreign keys are named `<entity>_id`.
- Timestamps are text in the form `YYYY-MM-DD HH:MM:SS`, Riyadh local time.
- Booleans are `is_*` columns holding 0 or 1.
- Enums use lower-case English codes (`status` is `open` or `closed`); Arabic labels live in the lookup tables.

**Model (star)**
- **Fact:** `calls`, one row per call. Contains `called_at`, the officer and writer, and keys to channel, caller contact, case code, risk level, location and shift. Also holds `duration_sec`, `closed_at`, `source` (`app` or `import`) and `legacy_id`.
- **Bridge facts:**
  - `call_parties`: one row per requested party, with `pos` 0 as the main one.
  - `call_stations`: one row per responding station, with `prepared_at` and `arrived_at`. These support response-time analysis.
- **Dimensions:** `users`, `contacts` → `departments`, `case_codes` → `case_types`, `risk_levels` (with a numeric `severity`), `locations`, `stations`, `channels`, `shifts`.
- **Configuration:**
  - `case_code_risk_levels`: the levels each code offers.
  - `case_code_stations`: the responders for each code and مشعر.
- **Audit:** `audit_log`, listing every create, update, close, reopen, delete and import.

**Reporting views (use these in Power BI)**

| View | Contents |
|---|---|
| `v_calls` | One row per call. Arabic labels, `call_date`, `call_hour`, `minutes_to_close`, station counts, `risk_severity`, `is_logged_for_other`, and all keys. |
| `v_call_stations` | `minutes_to_prepare` and `minutes_to_arrive` for each station on each call. |
| `v_call_parties` | The requested parties with their names and departments. |
| `v_contacts` | The directory, with department names. |
| `v_audit` | The audit log, with user names. |
| `v_dates` | A continuous calendar to use as the date table. |

Soft-deleted calls are excluded from every view.

**Connecting Power BI:**
1. Install the SQLite ODBC driver (http://www.ch-werner.de/sqliteodbc/).
2. Copy a backup (`make backup`, or the nightly Blob copy) to the analyst PC.
3. Create an ODBC DSN that points at the file.
4. In Power BI: Get Data → ODBC → pick the DSN → select the `v_*` views.
5. Relate `v_calls[call_id]` to `v_call_stations[call_id]` and `v_call_parties[call_id]`, and `v_dates[date]` to `v_calls[call_date]`.

Read from a backup copy, never from the live file on the server.

## Deploy (Azure VM)

1. Create a VM: Ubuntu 24.04, `Standard_B2s`, with a DNS label, and open ports 80/443. Then install Docker:
   ```sh
   az group create -n tetra-rg -l <region>
   az vm create -g tetra-rg -n tetra-vm --image Ubuntu2404 --size Standard_B2s \
     --admin-username azureuser --generate-ssh-keys --public-ip-sku Standard \
     --public-ip-address-dns-name <label> --assign-identity
   az vm open-port -g tetra-rg -n tetra-vm --port 80,443 --priority 900
   ssh azureuser@<label>.<region>.cloudapp.azure.com 'curl -fsSL https://get.docker.com | sudo sh && sudo usermod -aG docker $USER'
   ```
2. On the VM, clone the repo, `cp .env.example .env`, and set `DOMAIN` (for example `<label>.<region>.cloudapp.azure.com`) and `ADMIN_PASSWORD`.
3. Run `docker compose up -d --build`. Caddy obtains the HTTPS certificate automatically.
4. Backups: run `deploy/backup.sh` nightly from cron (instructions are in the script). It takes a consistent SQLite `.backup` and uploads it to Azure Blob.

Keep the database on the VM's local disk (the `app_data` volume). Never put it on Azure Files, SMB or NFS: SQLite locking is unreliable there.

## Security notes

- `legacy/Version-3.html` (the old single-file app) is gitignored. It contains **live OpenAI and Groq API keys and Power Automate signed URLs**. Rotate those keys and disable the four flows.
- CSRF protection uses Go's `http.CrossOriginProtection` (Fetch-metadata/Origin), together with `SameSite=Lax`, `HttpOnly` and `Secure` session cookies.
