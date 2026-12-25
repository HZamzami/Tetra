# Tetra: نداءات العمليات (Kidana operations call log)

Server-rendered web app for logging radio calls across منى / مزدلفة / عرفات. Operators use it from a browser; nothing installs on the ops PCs.

**Stack:** Go 1.27 · net/http · templ · htmx 2 (+ SSE) · Alpine 3 · Tailwind v4 (standalone CLI) · SQLite (modernc, pure Go) · sqlc · goose · Docker (Caddy on the host).

## Run it (dev)

```sh
just up           # http://localhost:8080   (login: admin / admin)
just test         # unit tests
just gen          # after editing SQL queries or .templ files
just              # list every recipe
```

The host needs only Docker. Go, templ, sqlc, air and Tailwind live in the dev image (`Dockerfile`, target `dev`). Dev data is kept in `./devdata/`.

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

- **الكاتب vs ضابط المحطة.** The writer is always the signed-in user and cannot be changed. The officer is chosen per call (ضابط المحطة); the choice made on a new call is remembered for the next new calls in the session. Every create, edit, close, reopen and delete is written to the audit log.
- **Shifts.** وردية المحطة is computed from the call time. The default is the station's three 8-hour shifts (صباحية 10–18, مسائية 18–02, ليلية 02–10); boundaries can be edited under Admin → القنوات والورديات.
- **Times.** Calls are mostly written up after they end, so the time of saving is never used as the time something happened.
  - The call time runs with the clock until the operator starts writing, then stays; it can be typed. A new incident that is already closed, or has a station on site, needs its call time typed (or «مباشر» pressed, when it really is being logged live).
  - Every log line has its own time. On a live call it is when the operator tapped; on a call written up later it starts empty. Type `1412`, or `21/5 1412` for another day; Enter goes to the next empty one. A time left empty is stored as unknown.
  - Times on saved calls can be corrected the same way; corrections are written to the audit log. A time before the call, in the future, or an arrival before its dispatch is refused.
- **Call duration** (مدة المكالمة) is measured from the operator's first entry to the first save, and only for calls logged live.
- **Call log = events.** Every save records structured events: received, status changes, party responses, station progress, code and risk changes, and operator notes. Notes can be edited only by their author. The Excel export and the print card render the events as text lines.
- **Keyboard:** F2–F8 choose the call type; Enter moves to the next field; Ctrl+Enter saves; Alt+1–3 sets the مشعر; Alt+4–7 sets the risk; Alt+N starts a new call; Alt+C closes one; Alt+M goes to the map and back; `/` searches. Hold Alt to see the key tips.
- **AI** (field extraction, voice dictation) is off. `internal/ai` holds the interfaces. To add a provider, implement them and set `AI_PROVIDER` and `AI_API_KEY` on the server; keys never reach the browser.

## Entering calls fast

A whole incident can be entered without the mouse. Enter moves to the next field, and the cursor returns to the caller after saving. The report below, a fire at شاخص 40/204, takes 11 presses: `س6` Enter, `113`, `1`, `402`, Enter. The last Enter records every linked station as called and saves.

The caller, the code and the place are taken without Enter as soon as nothing else could match: `91` is 9.1, but `71` waits because 7.10 exists. Backspace straight after goes back to what was typed, and an Enter pressed out of habit is ignored.

| Field | Type | Meaning |
|---|---|---|
| Caller | `س6` | سلامة 6. `ط1` needs no Enter, since only one call-sign fits. `ع` is عمليات كدانة. With the keyboard left on English the same keys work: `s6` |
| Requested | | Filled in with عمليات كدانة for incidents and requests; click ✕ to call someone else |
| Code | `113` | 11.3, without Enter |
| Level | `1`, `5`, `0` | ضعيف, متوسط, مرتفع; or the first letter |
| Place | `17404` or `17/404` | Taken without Enter when no other place here has that number or a longer one. A sign is taken even before its number is complete once no other sign in this مشعر could follow: `402` is 40/204 in منى, and the digits left are ignored if typed. A hasty Enter takes it only when exactly one place has that number |
| Times | Enter | Takes what the box offers: «الآن», or a time stamped with F9. A live report starts at «التحضير», and Enter there calls the stations and saves |
| | `1642` in «التحضير» | A time before the call is taken as the time of the call, for a report written up later |
| | `1642 43 1720` | A full time, then minutes only: `43` is the next :43. The row moves on by itself |
| | `+3` · `-` | Three minutes later · it happened, time not known |
| Outcome | `1`–`5` | As numbered on the buttons |

**الجهات.** Enter in «التحضير» of a live report records all the stations linked to the code as called and saves the report; «تحضير الكل» records them without saving. ✕ takes one off. Tap a station when it arrives (optional); tap again to undo. ⋯ names a unit. The linked stations are set per code in الإدارة.

**مباشر.** A new call is live: each step gets the time it was entered. Giving the call a time more than five minutes back, or pressing «مباشر», marks it as written up later, and times are typed or left empty. A finished incident entered within ten minutes without a call time is asked about once: «هل حدث هذا كله الآن؟».

**F9** stamps the current time while the radio is talking. The empty cells offer the stamps in order: Enter accepts, ↑ ↓ try another. Stamps stay on that PC for 12 hours. Inside a time cell, F9 writes the time now.

The minutes 00–23 need Enter or Space, because they could also start a full time such as `1720`.

**Closing.** Tick the call in the open list and say how it ended: two clicks, or the tick and `1`–`5`. From the keyboard, Alt+C goes to the search: type the place (`17404`), Enter, then `1`–`5`. ↑ ↓ move to another call, Esc goes back. A call being written on the form is not touched. With a saved call on the form, Alt+C closes that one, together with any changes made to it. The toast offers «تراجع», which reopens the call; both steps stay in its log.

**Open list.** Each row shows what, where, who called and for how long the call has been open, in red from three hours on (`LONG_MIN` in `app.js`; about half of last season's closings were logged within three hours). A call to عمليات كدانة shows only its caller. The search finds a place or a code with or without its slash or dot.

**Shift handover.** The open list shows every shift's open calls; those left by an earlier shift are counted at the top and marked «وردية سابقة».

## Map

`/map` (الخريطة, Alt+M) draws منى, مزدلفة and عرفات as dots from the app's own places, with no map service, so it needs no internet. Each open call is a light at its place, red from three hours on. It turns green when the call is closed, then goes out. F fills the screen for a wall display. Alt+C closes the oldest call (again for the next one), then `1`–`5`. A place whose coordinates are missing or doubtful lights the middle of its block instead (`internal/places/chart.go`).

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
  - `call_stations`: responding stations. `is_prepared` and `is_arrived` say whether it happened; `prepared_at` and `arrived_at` say when, and are empty when nobody knew.
  - `call_events`: the call log as structured rows (`received`, `party_no_response`, `station_arrived`, `code_changed`, `note`, …), each with its time and user. When `is_time_known` is 0, `at` only places the line in the log.
- **Dimensions:**
  - `users`;
  - `contacts`, each linked to its department and home station, with an `org_type` (`internal`, `contractor`, `external` or `station`) and an `organization`;
  - `codes`, each linked to its call type and category;
  - `risk_levels`, each with a 0–10 `severity`;
  - `locations`, `stations`, `channels`, `shifts`.
- **Configuration:** `code_risk_levels` and `code_stations`.
- **Audit:** `audit_log`.

**Reporting views**

| View | Contents |
|---|---|
| `v_calls` | One row per call, with call type, category, status, مشعر, site and coordinates. Also `minutes_to_acknowledge`, `minutes_to_in_progress` and `minutes_to_close`, `was_escalated`, `no_response_count`, station counts and risk severity. |
| `v_call_measures` | Per call: `shift_ended_at`, `was_open_at_shift_end`, `was_closed_within_day`, `minutes_to_entry`. |
| `v_call_events` | Every log event, with `minutes_since_call`. |
| `v_call_parties` | Each party's response and `minutes_to_respond`. |
| `v_call_stations` | `minutes_to_prepare` and `minutes_to_arrive`, per station. |
| `v_unit_status` | The latest announced status per call-sign. |
| `v_radio_checks`, `v_violations`, `v_broadcasts` | Ready-made slices of `v_calls`. |
| `v_contacts`, `v_codes`, `v_audit`, `v_dates` | The directory, the code list, the audit log and a calendar table. |

A `minutes_*` column is empty when either time is unknown. Count what happened with `is_arrived`, `stations_arrived` or `status`, not with the times.

**Connecting Power BI or Excel** (no driver, no copied files)

Set `BI_PASSWORD` in `.env.prod` (at least 24 characters, e.g. `openssl rand -hex 24`) and restart. The feed is then at `https://<tetra>/odata/`, read-only, for the user `powerbi`. It stays off while the password is empty.

1. Power BI Desktop: Get Data → OData feed. Excel: Data → Get Data → From Other Sources → From OData Feed.
2. Enter `https://<tetra>/odata/`, choose **Basic**, user `powerbi` and the password.
3. Tick the tables you need and load. Relate `call_id`, `place_id` and `code_id` by name, and `calls[call_date]` to `dates[date]`.

| Table | One row per | Built on |
|---|---|---|
| `calls` | call | `v_calls` and `v_call_measures` |
| `call_stations`, `call_parties`, `call_events` | station, party, log line | the view of the same name |
| `places`, `codes`, `dates` | place, code, calendar day | the view of the same name |

- `was_closed_within_day`, `was_open_at_shift_end` and `minutes_to_entry` (call → written down) show how well the log itself is kept.
- Phone numbers, callers' names and free text are not published.
- Dates and times are separate columns on purpose: a combined one carries a UTC offset that Power BI's online refresh would shift.
- Scheduled refresh in the Power BI service with a user and password needs Microsoft's on-premises data gateway, as does any server inside the Kidana network.
- It is a standard OData v4 service (`$select`, `$filter`, `$orderby`, `$top`, `$skip`, `$count`; long lists come in pages), so other tools can read it too.

The `v_*` views can also be read from a backup copy (`just backup`) with a SQLite driver, never from the live file on the server. The SQLite ODBC driver guesses the type of computed columns from the first row, so set the types of the `minutes_*` columns yourself.

## Deploy

The three Kidana apps (mashaer-analytics, Tetra, kidana-qa) share one server.
Each publishes only on localhost; one Caddy, installed on the host
(`sudo dnf install caddy` or `sudo apt install caddy`), serves them on their own
subdomain with automatic HTTPS. Point an `A` record for each subdomain at the
server, then put this in `/etc/caddy/Caddyfile` and run `sudo systemctl reload caddy`:

```caddy
(app) {
	encode zstd gzip
	header {
		Strict-Transport-Security "max-age=31536000; includeSubDomains"
		X-Content-Type-Options nosniff
		X-Frame-Options DENY
		Referrer-Policy strict-origin-when-cross-origin
		-Server
	}
}
mashaer.example.com { import app; reverse_proxy 127.0.0.1:8081 }
tetra.example.com   { import app; reverse_proxy 127.0.0.1:8082 { flush_interval -1 } }
qa.example.com      { import app; reverse_proxy 127.0.0.1:8083 }
```

Replace `example.com` with your domain. Start each app with `just prod` in its repo.

Tetra: `cp .env.example .env.prod`, set `ADMIN_PASSWORD`, then `just prod` (listens on 127.0.0.1:8082).
`just backup` writes a consistent SQLite snapshot to `./backups`; run it nightly from cron and copy the files off the server. It needs no internet.
To restore: stop the app, put the snapshot in the `app_data` volume as `tetra.db` (delete `tetra.db-wal` and `tetra.db-shm`, owner 65532), and start it again.
Keep the database on the server's local disk (the `app_data` volume). Never put it on SMB or NFS: SQLite locking is unreliable there.

## Security notes

- `legacy/Version-3.html` (the old single-file app) is gitignored. It contains **live OpenAI and Groq API keys and Power Automate signed URLs**. Rotate those keys and disable the four flows.
- CSRF protection uses Go's `http.CrossOriginProtection` (Fetch-metadata/Origin), together with `SameSite=Lax`, `HttpOnly` and `Secure` session cookies.
