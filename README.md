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
- **Call log = events.** Every save records structured events: received, status changes, party responses, station progress, code and risk changes, and operator notes. Notes can be edited only by their author. The Excel export and the print card render the events as text lines.
- **Keyboard:** F2–F8 choose the call type; Enter moves to the next field; Ctrl+Enter saves; Alt+1–3 sets the مشعر; Alt+4–7 sets the risk; Alt+N starts a new call; `/` searches. Hold Alt to see the key tips.
- **AI** (field extraction, voice dictation) is off. `internal/ai` holds the interfaces. To add a provider, implement them and set `AI_PROVIDER` and `AI_API_KEY` on the server; keys never reach the browser.

## Database and Power BI

SQLite file: `/data/tetra.db` in production (the `app_data` volume) and `devdata/tetra.db` in dev. The schema is in `internal/db/migrations/0001_init.sql`, and the reporting views are in `0002_bi_views.sql`.

**Conventions**
- Every table has a surrogate `id`; foreign keys are named `<entity>_id`.
- Timestamps are text in the form `YYYY-MM-DD HH:MM:SS`, Riyadh local time.
- Booleans are `is_*` columns holding 0 or 1.
- Enums use lower-case English codes (`status` is `open` or `closed`); Arabic labels live in the lookup tables.

**Model (star)**
- **Fact:** `calls`, one row per radio call.
  - `call_type_id` says which of seven kinds of call it is (see below), and `code_id` points to the code chosen within that type.
  - `initial_code_id` keeps the first code, for analysing escalation.
  - Location fields: `location_id` (the مشعر), `site`, and `latitude`/`longitude`.
  - `status` is `open`, `in_progress` or `closed`, with `acknowledged_at`, `in_progress_at` and `closed_at`.
  - Also holds `duration_sec`, `source` and `legacy_id`.
- **Call types:**

  | Code | Arabic | What it records |
  |---|---|---|
  | `incident` | بلاغ | An incident (codes 2.x–11.x) |
  | `unit_status` | حالة وحدة | A call-sign announcing its availability (دخول/خروج, 1.1/1.2/1.3, أ) |
  | `radio_check` | تجربة جهاز | A radio check and its result |
  | `patch` | توصيل | Connecting two parties, and whether it worked |
  | `request` | طلب | A request (رقم المجال الآخر, حضور, معلومة) |
  | `broadcast` | تعميم | A broadcast template with its priority |
  | `violation` | محضر | A radio-protocol violation |

- **Bridge facts:**
  - `call_parties`: one row per requested party or violator, with `response` (`pending`, `responded` or `no_response`) and `responded_at`.
  - `call_stations`: responding stations with `prepared_at` and `arrived_at`.
  - `call_events`: the call log as structured rows (`received`, `party_no_response`, `station_arrived`, `code_changed`, `note`, …), each with its time and user.
- **Dimensions:**
  - `users`;
  - `contacts`, each linked to its department and home station, with an `org_type` (`internal`, `contractor`, `external` or `station`) and an `organization`;
  - `codes`, each linked to its call type and category;
  - `risk_levels`, each with a 0–10 `severity`;
  - `locations`, `stations`, `channels`, `shifts`.
- **Configuration:** `code_risk_levels` and `code_stations`.
- **Audit:** `audit_log`.

**Reporting views (use these in Power BI)**

| View | Contents |
|---|---|
| `v_calls` | One row per call, with call type, category, status, مشعر, site and coordinates. Also `minutes_to_acknowledge`, `minutes_to_in_progress` and `minutes_to_close`, `was_escalated`, `no_response_count`, station counts and risk severity. |
| `v_call_events` | Every log event, with `minutes_since_call`. |
| `v_call_parties` | Each party's response and `minutes_to_respond`. |
| `v_call_stations` | `minutes_to_prepare` and `minutes_to_arrive`, per station. |
| `v_unit_status` | The latest announced status per call-sign. |
| `v_radio_checks`, `v_violations`, `v_broadcasts` | Ready-made slices of `v_calls`. |
| `v_contacts`, `v_codes`, `v_audit`, `v_dates` | The directory, the code list, the audit log and a calendar table. |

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
