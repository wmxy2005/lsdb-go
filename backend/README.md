# LSDB Go Backend

## Run

```powershell
cd backend
go mod tidy
go run ./cmd/server
```

Default local address: `http://localhost:8080`.

Startup migrations create `items_reference` with `item_id` as its sole primary
key and an index on `reference_id`. Existing composite-key tables are upgraded
in a transaction, retaining the minimum `reference_id` for each `item_id`. Both
columns reference `items.id`; multiple items may share the same `reference_id`.
Schema v13 renames association columns to snake_case and normalizes indexes.
`items_match` uses `item_id` and `is_primary`; absent match tables remain optional.
The item API accepts and returns `reference_id`; old `referenceId` requests return
400 instead of being silently ignored. Frontend and backend must be updated together.

For LAN access, keep `LSDB_ADDR=:8080` and open `http://<this-machine-LAN-IP>:8080` from another device, for example `http://192.168.10.87:8080`. `localhost` always means the device you are using, so other LAN devices cannot use `http://localhost:8080` to reach this server.

## Environment

Configuration is loaded from the `.env` file in the current working directory first, then the `.env` file next to the running executable, then system environment variables, then defaults.

- `LSDB_ADDR`: HTTP listen address, default `:8080`.
- `LSDB_DB_PATH`: SQLite database path, default `backend/data/test.db`.
- `LSDB_FILE_ROOT`: resource root, default `backend/data/files`.
- `LSDB_FRONTEND_DIST`: frontend build output directory. Empty by default; use `../frontend/dist` to serve the Vite build from the backend.
- `LSDB_GIN_MODE`: Gin runtime mode. Valid values are `debug`, `release`, and `test`. Empty by default, leaving Gin's normal mode selection unchanged.
- `LSDB_JWT_SECRET`: JWT signing secret, default development value.
- `LSDB_CMD_SKIP_AUTH`: skip authentication for command, monitor, and speed test endpoints, default `false`. When set to `true`, `/api/cmd/:name`, `/api/pc`, and `/api/speedtest/*` are exposed without authentication; keep it disabled outside local or trusted environments.
- `LSDB_CMD_SCRIPT_DIR`: root directory for OS command scripts, default `./scripts`. Scripts are resolved as `{dir}/{GOOS}/{name}.ps1` on Windows or `{dir}/{GOOS}/{name}.sh` on Linux/macOS.
- `AUTO_RUN_SERVER`: desktop app option. When set to `true`, the desktop app starts `server.exe` automatically.
- `AUTO_RUN_MINIMIZE`: desktop app option. When set to `true`, the desktop app starts minimized to the system tray.

When running from `backend`, copy `.env.example` to `.env` and adjust values as needed. Packaged builds can keep `.env` next to `server.exe` (for example `build/.env`), including UTF-8 files with a BOM.

Path priority for `LSDB_DB_PATH`: CLI argument (scripts only) > current directory `.env` > executable directory `.env` > system environment variable > default (`data/test.db` when cwd is `backend`).

## LAN troubleshooting

`LSDB_ADDR=:8080` is recommended for LAN use because it listens on all network interfaces. If you set `LSDB_ADDR=127.0.0.1:8080` or `LSDB_ADDR=localhost:8080`, the backend only accepts requests from the same machine.

On Windows, allow `server.exe` through Windows Defender Firewall or open inbound TCP port `8080`. Quick checks:

```powershell
netstat -ano | findstr :8080
ipconfig
```

If you use `LSDB_ADDR=:80`, startup may require Administrator permission or port 80 may already be used by IIS, Apache, Nginx, or another local service.

## Database scripts

Run from `backend/` so scripts read `backend/.env`. Default database path is `LSDB_DB_PATH`; pass an optional path to override.

| Script | Purpose |
| --- | --- |
| `scripts/migrate_test_db.go` | Legacy schema fix: rename camelCase columns, add timestamps, dedupe `itemfavi`, create `idx_itemfavi_user_item` unique index |
| `scripts/verify_test_db.go` | Print row counts and sample rows from `items` / `itemfavi` |
| `scripts/smoke_test_db.go` | Smoke test: GORM list + favorite add against the configured DB |
| `scripts/analyze_is_primary.py` | Read-only cross-base duplicate analysis for `javfree` / `avsox`, with original rows and proposed changes exported to `data/result.db` |

```powershell
cd backend
go run scripts/migrate_test_db.go
go run scripts/verify_test_db.go
go run scripts/smoke_test_db.go

# Override .env path
go run scripts/migrate_test_db.go data/other.db
```

SQL reference: `scripts/migrate_test_db.sql`. Backup before migrating production data.

The duplicate analysis uses Python's standard library. Its defaults are resolved
relative to the script, independently of the working directory or `.env`:

```powershell
python scripts/analyze_is_primary.py scan
python scripts/analyze_is_primary.py upgrade
python scripts/analyze_is_primary.py review --reviews decisions.json
python scripts/analyze_is_primary.py correct --corrections corrections.json
python scripts/analyze_is_primary.py refine-title --rejected-references include-aggregators --title-reviews title_reviews.json
python scripts/analyze_is_primary.py apply-audit --audit-report audit.json
python scripts/analyze_is_primary.py refine-separators
python scripts/analyze_is_primary.py prune-confirmed
python scripts/analyze_is_primary.py sync-confirmed
python scripts/normalize_association_columns.py
# Reproduce the latest result from its saved migration input:
Copy-Item -LiteralPath data/result_before_confirmed_sync_20261211_231630_368189.db -Destination data/result_confirmed_sync_replay.db
python scripts/analyze_is_primary.py sync-confirmed --output data/result_confirmed_sync_replay.db
python -m unittest discover -s scripts -p test_analyze_is_primary.py
```

Use `--source` / `--output` to override the database paths. `scan` preserves an
existing output and creates a timestamped file. `upgrade` first creates a
timestamped SQLite backup, then upgrades an existing export in one transaction;
running it again leaves the upgraded export unchanged.

`items` contains all related original target and reference rows, deduplicated by
ID, including uncertain and rejected candidates. `items_reference(item_id,
reference_id)` mirrors the retained relationships and uses both columns as its
primary key, with foreign keys to `items.id`; one item can have several reference
IDs while unconfirmed. Once a target has a confirmed match, its uncertain and
rejected alternatives are removed from both tables. A partial unique index
allows only one confirmed reference per target. `review_items`, `rejected_items`,
and `reference_items` are read-only views.
`reference_id` itself is not unique: different target IDs may share the same
confirmed primary item. Only an identical `(item_id, reference_id)` pair is rejected.

After editing `matches` manually, run `sync-confirmed` to back up the result and
rebuild `items_reference` from `matches WHERE decision='confirmed'`. This leaves
all match records and item values unchanged, removes nonconfirmed links, and
saves `items_reference_policy=confirmed-only`. Later reference refreshes respect
that policy. The detailed synchronization record is in
`data/confirmed_links_sync_20261211.md`.
`matches` records the reference ID, evidence, decision, reason, and
`proposed_isPrimary=0` for confirmed duplicates. Only confirmed relationships
identify confirmed primary items; unconfirmed targets keep their candidate
reference IDs for review. Original
`isPrimary` values remain unchanged in legacy databases and exports. The server
schema no longer stores this column; when it is absent, the analysis reads its
value from `items_reference.item_id` (an item with a reference has value `0`, all
others have value `1`). The API also returns `primaryId`, the minimum directly
associated `reference_id`, or the item's own ID when no reference exists.
`run_metadata` records
the source fingerprint, Shanghai time, validation, and counts. Semantic reviews
are JSON arrays of `{target_id, reference_id, decision, reason}` objects, with
decisions `confirmed`, `uncertain`, or `rejected`. Ordinary reviews do not confirm
conflicting complete name codes. The script does not apply proposed changes to
the source database.

If name matching has no reliable confirmed result, title fallback extracts full
work numbers from `title` and looks them up in reference names within the studio
identified by the title or category. A studio name followed only by a date, such
as `carib-030212`, is incomplete rather than a catalog number. `refine-title`
backs up the export, imports missing original rows, and adds title candidates
for all unconfirmed source targets. Existing confirmed matches and user
corrections are preserved. `--title-reviews` uses the same review JSON shape and
can confirm a mismatched name number when one complete title code, one studio,
and one reference are supported by review. Multiple codes/references, editions,
tags, and release dates are retained as evidence; ambiguous cases stay uncertain.
The evidence records `match_basis=title_code` and any prior candidate judgment.
Domain suffixes such as `1pondo.tv 02/01up` are excluded from catalog-code
extraction; an actual code such as `TV-02` remains valid.

Date-based release codes retain their literal separator: `081017_002` and
`081017-002` are different codes. Item-name lookup also preserves underscores
and hyphens. A name with the wrong separator can still have an independently
matching complete title code, which requires title review.

`refine-separators` backs up a legacy export, refreshes its evidence with literal
date codes, and rejects matches supported only by discarded separator
differences. Existing confirmations with an exact name or title code survive.
Original items, candidate links, and previous judgments remain available;
`evidence.separator_review` stores the prior evidence and the new basis.
The older saved review/audit files and replay databases use the previous code
normalization and are historical snapshots. A fresh strict `scan` needs newly
reviewed decisions for its candidates; use the migration backup to reproduce
the current result. The detailed update is in `data/separator_match_review_20261211.md`.

`prune-confirmed` backs up an existing result and removes only nonconfirmed
relationships belonging to targets with a confirmed primary item. It leaves
unresolved targets, original items, and all confirmed evidence unchanged, then
refreshes `items_reference`. The same cleanup runs after scan, review, title
refinement, audit application, corrections, and separator refinement. Deletion
details and the backup are recorded in `data/confirmed_candidate_prune_20261211.md`.

Rejected candidates do not prevent searching for another reference. With
`--rejected-references include-aggregators`, only rejected target items may also
use `javfree` / `avsox` references; the cohort and scope are saved in the export.
The default remains `external`, and other unconfirmed items keep the external
reference scope. Prefer a complete matching name, then external sources, then
avsox over javfree; reverse alias links cannot be confirmed. Alternative links
remain for unconfirmed targets; confirmed targets retain only their primary
relationship, so two equivalent records do not become each other's primary item.

Titles without a release code can also produce reviewed `match_basis=title_text`
candidates when the complete specific series/episode title is contained in the
target title, the studio agrees, and a performer tag matches. This distinguishes
No.5 from No.13 instead of matching their common series words. Version or
unreleased-footage differences remain uncertain.

Authoritative user corrections are separate from heuristic reviews. `correct`
backs up the export and applies JSON objects containing `target_id`,
`previous_reference_id`, `reference_id`, `decision: "confirmed"`, and `reason`.
It replaces the specified candidate, imports any missing complete original
reference row, and refreshes `items_reference`. The old decision and evidence are
retained inside the corrected match's evidence. Explicit user corrections may
override mismatched codes or refer to `javfree` / `avsox` records. When replaying,
`scan` applies ordinary reviews, adds/reviews title candidates, then applies user
corrections last. Title review decisions are saved separately so replay retains
the confirmed matches and authoritative corrections.

`apply-audit` backs up the existing export and applies the full title audit JSON
and its CSV in one transaction. It checks the source snapshot and saved
decisions, adds `evidence.title_audit` to existing matches, and imports reviewed
missing candidates. It preserves confirmed choices, original evidence, and item
values, and refreshes `items_reference`. A candidate covered by an existing
confirmed chain stays uncertain so the user's direct reference remains intact.
For replay, `scan --audit-report` applies audit annotations and reviewed
candidates after user corrections without changing those corrections.

## API

See [../docs/API.md](../docs/API.md) for data models and full endpoint documentation. Error responses use semantic HTTP status codes (400/401/404/409/500) with a unified JSON body (`success`, `message`, `errorCode`).

## Frontend (API testing)

See `[../frontend/README.md](../frontend/README.md)` for the UmiJS + React dev client used to exercise register, login, items list/detail, roles, favorites, resource images, system tools (`/tool`), and speed test (`/speedTest`).

Full project docs: `[../README.md](../README.md)` · `[../docs/API.md](../docs/API.md)` · `[../docs/DEPLOY.md](../docs/DEPLOY.md)` · `[../docs/DEVELOPMENT.md](../docs/DEVELOPMENT.md)`
