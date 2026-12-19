# Xtream Rebuild

**A clean-room rebuild of Xtream UI (Xtream Codes Reborn): a Go API, an FFmpeg streaming agent, and a modern Arabic RTL Next.js admin console that remains wire-compatible with legacy IPTV clients.**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![Next.js](https://img.shields.io/badge/Next.js-16.5-000000?logo=nextdotjs&logoColor=white)](web/package.json)
[![React](https://img.shields.io/badge/React-19.3-61DAFB?logo=react&logoColor=white)](web/package.json)
[![Tailwind CSS](https://img.shields.io/badge/Tailwind_CSS-v4-06B6D4?logo=tailwindcss&logoColor=white)](web/package.json)
[![MariaDB](https://img.shields.io/badge/MariaDB-11.4-003545?logo=mariadb&logoColor=white)](docker-compose.yml)
[![Docker Compose](https://img.shields.io/badge/Docker_Compose-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml)

---

## Table of Contents

- [Overview](#overview)
- [Status](#status)
- [Features](#features)
- [Architecture](#architecture)
- [Tech Stack](#tech-stack)
- [Repository Layout](#repository-layout)
- [Quick Start](#quick-start)
- [Admin Console](#admin-console)
- [Server-Side Media Library](#server-side-media-library)
- [Artwork, Uploads, and Radio Stations](#artwork-uploads-and-radio-stations)
- [Migrating from Legacy Xtream UI](#migrating-from-legacy-xtream-ui)
- [Configuration](#configuration)
- [Local Development](#local-development)
- [Testing and QA](#testing-and-qa)
- [Operations](#operations)
- [Documentation](#documentation)
- [Roadmap and Known Gaps](#roadmap-and-known-gaps)
- [Project Principles](#project-principles)

---

## Overview

**Xtream Rebuild** is a ground-up replacement for the legacy Xtream UI / Xtream Codes Reborn IPTV management platform. It is built from scratch without reusing the legacy obfuscated PHP code, old binaries, or hard-coded XOR configuration keys.

The system comprises:

- **Admin panel:** A fully responsive Arabic RTL Next.js console for managing live streams, VOD, series, EPG, bouquets, packages, subscribers, resellers, tickets, servers, transcoding profiles, MAG/Enigma2 devices, radio stations, security, and system health. Artwork fields (channel/movie/series/radio logos and covers) accept either an external URL or an uploaded image.
- **Go API:** An administrative REST API (`/api/v1/*`) plus drop-in legacy client endpoints so existing players, MAG/Stalker portals, Enigma2 receivers, and M3U playlists continue to work unchanged. Admin uploads are stored under `UPLOAD_DIR` and served publicly from `/uploads/...`.
- **Streaming agent (`streamd`):** A per-server agent that polls desired stream state, launches and supervises FFmpeg processes (stream copy or transcoding profile), handles on-demand, TV Archive, and radio stations (ordered audio playlists looped as audio-only HLS), and reports heartbeats and telemetry.
- **Migration tool (`cmd/migrate`):** A safe, dry-run-first importer for legacy `xtream_iptvpro` databases with idempotent apply, structured reports, and transparent password upgrades to Argon2id on first successful login.
- **Edge and operations:** nginx edge proxy, optional nginx-rtmp profile, production install/update/backup/restore scripts, and monitoring endpoints.

---

## Status

**Phases 0–4 are implemented and covered by automated tests** (Go unit tests, end-to-end tests against MariaDB, security hardening tests, legacy contract golden tests, migration integration tests, and a load-testing CLI).

Remaining verification work:

- [ ] End-to-end migration against a **real** legacy `xtream_iptvpro` database copy (synthetic fixtures are already covered by tests).
- [ ] Final live deployment check on the target server (see [`docs/09-go-live.md`](docs/09-go-live.md)).

**Phase 5 — feature parity backlog (partially implemented):** the secondary Xtream UI admin features outside Phases 0–4 are tracked as prioritized work items (FP-01…FP-17) with requirements and acceptance criteria in [`docs/10-feature-parity.md`](docs/10-feature-parity.md). **FP-15 (radio stations) and artwork/audio uploads are implemented**; the remaining items include bulk edit/delete, full settings UI, standalone reseller dashboard, activity/connection logs, channel and bouquet ordering, stream tools/logs, per-server FFmpeg process monitor, profile/password/2FA, ISP/ASN blocking and RTMP IP allowlist, sub-resellers, Folder Watch, TMDB, automatic failover, scheduled jobs, self-registration, and panel DB tools.

See [`docs/06-roadmap.md`](docs/06-roadmap.md) for full phase details. Detailed design documentation is currently written in Arabic.

---

## Features

### Admin Console

- Arabic RTL interface with a modern "broadcast operations console" design, built with Next.js 16 (App Router), React 19, Tailwind CSS v4, and Lucide icons.
- **Light/dark mode** with instant switching, persisted in `localStorage`, and a no-flash init script.
- **Local font selector** — Cairo (default), Tajawal, and IBM Plex Sans Arabic — bundled locally via Fontsource (no build-time Google Fonts fetch), plus IBM Plex Mono for paths and identifiers.
- Grouped sidebar navigation with active indicators, sticky glass top bar with breadcrumb, mobile drawer, and user card/logout.
- Complete management pages: dashboard, streams, VOD, series, EPG, categories, bouquets, packages, subscribers, resellers, tickets, roles and permissions, servers, transcoding profiles, MAG devices, Enigma2 devices, radio, security, system health, and active sessions.
- **Artwork upload or URL:** channel, movie, series, season, episode, and radio forms use a shared image field that accepts a pasted URL or an uploaded image (with preview).
- **Radio page (`/radio`):** create stations under a `radio` category, upload multiple audio files at once as an ordered playlist, add remote audio URLs, reorder tracks up/down, delete tracks, and inspect live status/errors.
- Server-side **media browser** modal for picking VOD and series files directly from the server.

### API and Legacy Compatibility

- Legacy Xtream client surfaces:
  - `player_api.php` and `panel_api.php`
  - `get.php` (M3U / M3U Plus)
  - `xmltv.php`
  - `portal.php` (MAG / Stalker)
  - `enigma2.php`
  - Streaming paths: `/live/...`, `/movie/...`, `/series/...`, `/timeshift/...`, `/radio/...`
  - Public uploads: `/uploads/<kind>/<name>` (artwork images and radio audio files)
- Administrative REST API under `/api/v1/*` with consistent response envelopes.
- Role-based access control with a 23-permission catalog (`dashboard.read`, `catalog.read/write`, `subscribers.read/write`, `servers.read/write`, `epg.read/write`, `tickets.read/write`, `resellers.read/write`, `roles.read/write`, `settings.read/write`, `devices.read/write`, `security.read/write`, `radio.read/write`, and wildcard `*`).
- Upload API: `POST /api/v1/uploads?kind=artwork|audio` (multipart field `file`), `DELETE /api/v1/uploads/{kind}/{name}`, with extension allow-lists, random names, `MAX_UPLOAD_BYTES` limit (413 on overflow), and audit logging.
- Local media playback via HTTP `Range`/`HEAD`; remote sources keep legacy `302` redirects.

### Streaming and Media

- `streamd` agent per server: polls desired state, runs FFmpeg under a safe argument list (no shell), and manages HLS output in a shared volume.
- Stream modes: live streams, VOD, series episodes, on-demand start, and TV Archive/timeshift.
- Transcoding profiles with stream copy as the default.
- Multi-server load balancing with server telemetry (CPU, memory, bandwidth, active processes).
- Optional `rtmp` Compose profile for nginx-rtmp ingest with authentication hooks.
- **Media library binding:** host folder mounted read-only into the `api` container; path-traversal and symlink-escape protection; configurable roots and extension allow-list.
- **Radio stations:** `streams` rows of type `radio` with an ordered `radio_tracks` playlist (uploaded audio files and/or remote URLs), managed through `/api/v1/radio`. `streamd` normalizes each finite track into a cached AAC file under `HLS_DIR/radio/cache` and loops the ordered concat playlist as audio-only HLS under `live/<id>`, served at `/radio/<user>/<pass>/<id>.m3u8` and listed in `get.php` under `RADIO | <category>`.
- **Admin uploads:** artwork images (`png,jpg,jpeg,webp,gif,avif`) and audio files (`mp3,m4a,aac,flac,ogg,wav,opus`) are stored in the shared `uploads_data` volume (`UPLOAD_DIR`) so both `api` and `streamd` can read them.

### Security

- Argon2id password hashing for all new credentials and transparent upgrade of legacy password formats (`bcrypt`, `md5:`, `sha1:`, `sha256:`, `plain:`, bare 32/40/64-char hex) after successful login.
- Admin sessions stored as SHA-256 hashes; `HttpOnly` + `SameSite=Lax` cookie; `X-CSRF-Token` required on non-GET cookie-authenticated writes.
- `X-Internal-Token` protection for `/internal/*` and `/stream-auth/*`; the edge proxy hides these namespaces and `/metrics`.
- Trusted-proxy-aware client IP resolution: `X-Forwarded-For` / `X-Real-IP` are honored only from configured CIDRs (`TRUSTED_PROXIES`).
- IP and User-Agent blocking, flood protection, connection limits, and concurrent-usage/anti-sharing enforcement.
- Audit logging for administrative changes; Prometheus-style `/metrics`, `/healthz`, and `/readyz`.
- All secrets are supplied through environment variables (`.env`); development defaults in Compose are placeholders.

### Operations and Migration

- `cmd/migrate` imports legacy `xtream_iptvpro` data without modifying the source database:
  - Default dry-run, single target transaction, rollback on failure.
  - `--apply` commits and records the run in `migration_runs`.
  - Idempotent re-runs via `legacy_id` mappings.
  - JSON output and report file (`--json`, `--report`).
  - Exit codes: `1` when a section has failed rows, `2` for runtime/configuration errors.
- Production scripts: `scripts/install.sh`, `scripts/update.sh`, `scripts/backup.sh`, `scripts/restore.sh`. `scripts/update.sh` force-recreates the `edge` container after every rebuild so bind-mounted `nginx/edge.conf` changes and refreshed `api`/`web` container IPs take effect without manual intervention.
- Backup archives include the database dump, `.env` copy, checksums, and manifest; restore script supports interactive confirmation or `--yes`.
- Uploaded media (`uploads_data`) and HLS (`hls_data`) volumes are owned by the non-root `app` user (uid 10001) created by the API/streamd images; if a pre-existing volume was created by an older image, fix ownership once with `docker compose run --rm --user 0 --entrypoint sh api -c 'chown -R app:app /var/lib/xtream/uploads /var/lib/xtream/hls'`.

---

## Architecture

```text
                         +------------------------------------+
                         |        Next.js admin web           |
                         |   (Arabic RTL, Tailwind, RTL UI)   |
                         +----------------+-------------------+
                                          | REST /api/v1 (proxied via edge)
+-----------------------------------------v-----------------------------------------+
|                                  Go API (api)                                     |
|  Admin REST /api/v1/*        Legacy clients: player_api.php, get.php, xmltv.php   |
|  /portal.php, /enigma2.php   Internal: /internal/*, /stream-auth/*                |
+--------+-----------------------------+-----------------------------+--------------+
         |                             |                             |
   +-----v------+               +------v------+               +------v-------+
   |  MariaDB   |               |   Redis 7   |               |  HLS volume  |
   |  11.4 LTS  |               |  (Compose)  |               | (shared FS)  |
   +------------+               +-------------+               +------+-------+
                                                                     |
   +-----------------------------------------------------------------v----------+
   |  streamd (one agent per streaming server)                                  |
   |  desired-state polling  ->  FFmpeg (copy / transcode)  ->  HLS / .ts       |
   |  heartbeat + server telemetry                   optional nginx-rtmp profile |
   +----------------------------------------------------------------------------+
```

Request flow summary:

- **Admin UI** calls `/api/v1/*` through the edge nginx proxy.
- **Legacy clients** hit nginx, which forwards compatibility endpoints and stream sessions to the Go API; the API plays local media directly (supporting `Range`) or redirects remote sources.
- **Streaming** is driven by `streamd`, which polls the API for desired stream state, starts FFmpeg, writes HLS segments into the shared `hls_data` volume, and posts heartbeats/telemetry back to the API.
- **Edge nginx** serves as the single public entry point on `EDGE_HTTP_PORT` (default `8080`).

> Redis 7 is provisioned in Compose for caching/presence work; the current API does not require it at runtime.

---

## Tech Stack

| Layer | Technology |
|---|---|
| API | Go 1.26 (`net/http` ServeMux), MySQL driver, `golang.org/x/crypto` |
| Streaming agent | Go 1.26, FFmpeg (stream copy / transcode) |
| Streaming delivery | HLS / MPEG-TS via nginx edge; optional nginx-rtmp / HTTP-FLV profile |
| Database | MariaDB 11.4 LTS (`utf8mb4`) |
| Cache | Redis 7 (provisioned in Compose) |
| Admin UI | Next.js 16.5 (App Router, standalone output), React 19.3, Tailwind CSS v4, Lucide icons, Fontsource fonts |
| Edge proxy | nginx 1.27 Alpine |
| Packaging | Docker Engine + Docker Compose v2, multi-stage Dockerfiles |

### Design Decisions

| Topic | Decision |
|---|---|
| Scope | Full phased replacement: admin panel + API + streaming engine + modern installer |
| Backend | **Go** |
| Frontend | **React / Next.js** |
| Database | **MariaDB** |
| Deployment | **Docker Compose** |
| Compatibility | Xtream clients, M3U, XMLTV, Stalker/MAG, Enigma2, legacy database migration |

---

## Repository Layout

```text
xtream-rebuild/
├── cmd/
│   ├── api/              # HTTP server: admin REST + legacy Xtream surfaces + /internal/streamd
│   ├── loadtest/         # Load generator for player_api/get.php (RPS, latency percentiles, status mix)
│   ├── migrate/          # Legacy xtream_iptvpro migration CLI (dry-run / apply / idempotent)
│   └── streamd/          # Streaming agent: desired-state polling, heartbeats, FFmpeg/HLS supervision
├── internal/
│   ├── api/              # Routes, middleware (auth/CSRF/logging), handlers, golden fixtures
│   ├── auth/             # Argon2id + legacy hash compatibility, sessions, tokens
│   ├── domain/           # Domain models
│   ├── migrate/          # Migration pipeline, transforms, reports
│   └── platform/         # Config loader, database + migration runner
├── web/                  # Next.js 16 admin console (Arabic RTL, Tailwind v4, Lucide, Fontsource)
├── migrations/           # 0001_init.sql ... 0005_radio_uploads.sql (MariaDB 11.4)
├── nginx/
│   ├── edge.conf         # Public entry: /api, /live, /movie, /series, player_api.php, get.php, web UI
│   └── rtmp.conf         # Optional rtmp profile: nginx-rtmp + auth hooks
├── scripts/              # install.sh, update.sh, backup.sh, restore.sh
├── docs/                 # Architecture, data model, API, streaming, migration, operations, go-live
├── Dockerfile.api
├── Dockerfile.migrate
├── Dockerfile.streamd
├── docker-compose.yml
├── Makefile
└── .env.example
```

---

## Quick Start

**Requirements:** Docker Engine and Docker Compose v2.

```bash
cp .env.example .env
# Edit every secret in .env before any real deployment (DB passwords, admin password, INTERNAL_TOKEN)
docker compose up -d --build
```

Default endpoints once the stack is running:

| Service | URL |
|---|---|
| Admin panel | `http://localhost:8080/` (redirects to `/login`) |
| Default login | `admin` / value of `BOOTSTRAP_ADMIN_PASSWORD` in `.env` |
| `player_api.php` | `http://localhost:8080/player_api.php?username=<user>&password=<pass>` |
| `get.php` (M3U) | `http://localhost:8080/get.php?username=<user>&password=<pass>&type=m3u_plus&output=m3u8` |
| Live HLS | `http://localhost:8080/live/<user>/<pass>/<stream_id>.m3u8` |
| Health checks | `http://localhost:8080/healthz` and `/readyz` |

> **Port conflict?** If port `8080` is already in use on the host, change both `EDGE_HTTP_PORT` and `PUBLIC_HTTP_PORT` in `.env` (for example to `8090`) and re-run `docker compose up -d`. `PUBLIC_HOST` must remain the address clients will use to reach the server.

### First Stream Walkthrough

1. In the admin panel, open **Categories** and create a category (e.g. `News / live`).
2. Open **Bouquets** and create a bouquet, then add the channel to it.
3. Open **Packages** and create a package (max connections + duration), linking the bouquet.
4. Open **Streams** and add a live channel with a source URL (e.g. `http://example.com/live.m3u8` or a local file reachable inside `streamd`). Press **Start** — `streamd` receives the desired state, launches FFmpeg, and writes HLS segments to the shared volume.
5. Open **Subscribers** and create a subscriber linked to the package (a password is generated if left empty).
6. Play the stream URL in VLC or any Xtream-compatible player, then watch **Dashboard** and **Active Sessions**.

> `streamd` handles network sources (HTTP/HLS/RTMP) and local file paths that exist **inside the `streamd` container**. Mount or copy local files accordingly.

---

## Admin Console

The web UI lives in [`web/`](web) and is bundled into the Compose `web` service:

- **Appearance:** light/dark toggle persisted as `xr-theme`; font selector persisted as `xr-font` (`cairo`, `tajawal`, `plex`); a small inline script applies both before first paint.
- **Pages:** dashboard (auto-refresh every 5 seconds), streams, VOD, series, EPG, categories, bouquets, packages, subscribers, resellers, tickets, roles, servers, transcoding, MAG devices, Enigma2 devices, security, health, and active sessions.
- **Fonts:** Cairo Variable, Tajawal, IBM Plex Sans Arabic, and IBM Plex Mono are bundled from `@fontsource` packages, so production builds do not require external font requests.

---

## Server-Side Media Library

VOD movies and series episodes can use files stored on the server instead of remote URLs, mirroring the legacy Xtream UI workflow.

1. Place media files in a host directory (default `./media` next to `docker-compose.yml`). It is mounted **read-only** into the `api` container at `/media`.
2. Configure `MEDIA_ROOTS` in `.env` as `key=path[,key=path...]`, e.g. `MEDIA_ROOTS=movies=/media/movies,series=/media/series` (or keep `media=/media` to browse the whole mount). Optionally restrict extensions with `MEDIA_EXTENSIONS`.
3. In the admin panel, open **VOD** or the add-episode form under **Series**, click **Pick from server**, browse the folders, and choose a file. The source field is filled with a `file://...` URI and the name/extension are derived from the file.
4. Playback:
   - Local files are streamed by the API with `Range` and `HEAD` support, without transcoding.
   - Remote URLs keep the legacy `302` redirect behavior.
   - The browser confines all paths to the configured roots and rejects `..` traversal or symlinks escaping the root.

---

## Artwork, Uploads, and Radio Stations

### Artwork Images

- Channel logos, movie/series/season/episode/radio covers, and backdrops accept either an external URL or an uploaded file through the same `ImageInput` field in the admin console.
- Upload a file with `POST /api/v1/uploads?kind=artwork` (`multipart/form-data`, field `file`); the API validates the extension and size, stores it as `<unix>-<16hex>.<ext>` under `UPLOAD_DIR/artwork/`, and returns `{kind,path,url,name,size,mime}`.
- Uploaded files are served publicly without a session from `/uploads/artwork/<name>` (proxied by nginx edge) with immutable cache headers. `GET /api/v1/media/roots` / `/api/v1/media/browse` remain available for local VOD and episode files.
- Deleting an upload (`DELETE /api/v1/uploads/{kind}/{name}`) does not rewrite catalogue references; update or clear the referencing field separately.

### Radio Stations

- A radio station is a `streams` row with `type='radio'` under a category of type `radio`; use the **Radio** page (`/radio`) or the `/api/v1/radio` endpoints.
- Tracks live in `radio_tracks` in explicit `position` order. The UI supports selecting several audio files at once (each uploaded with `kind=audio`), adding a remote audio URL, reordering with up/down controls, deleting tracks, and showing live station status.
- Playback:
  - `player_api.php` exposes radio stations like other streams under the station category.
  - `get.php` appends enabled radio stations at the end under `RADIO | <category>` with `tvg-logo` when set.
  - Audio HLS is served at `/radio/<user>/<pass>/<id>.m3u8` (segments at `/radio/<user>/<pass>/<id>/<segment>`); a legacy `.ts` request redirects `302` to the `.m3u8`.
- In `streamd`, finite tracks (uploaded files under `/uploads/audio/...` resolved against `UPLOAD_DIR`, or remote URLs) are normalized once into cached AAC ADTS files under `HLS_DIR/radio/cache/` (keyed by file path/size/mtime for uploads, URL for remote tracks). The ordered playlist is then looped with FFmpeg's concat demuxer into audio-only HLS under `live/<id>`. This makes MP3 files with Xing/ID3 headers and mixed upload formats (MP3, M4A, AAC, FLAC, OGG, WAV, OPUS) loop reliably. A station with only a `source_url` live URL is passed straight to FFmpeg without concat.
- The schema migration `0005_radio_uploads.sql` extends the `streams.type` and `categories.type` enums with `radio` and creates `radio_tracks`; the legacy migration maps `radio_streams` rows to `radio`.

---

## Migrating from Legacy Xtream UI

`cmd/migrate` imports a legacy `xtream_iptvpro` database without modifying it. It defaults to a dry run, records runs in `migration_runs`, maps legacy IDs via `legacy_id` for idempotency, and upgrades legacy password hashes to Argon2id on the user's first successful login.

```bash
# Dry run (writes nothing) — add --migrate-target to apply target schema migrations first
go run ./cmd/migrate --source-dsn "..." --target-dsn "..." --migrate-target --dry-run --report reports/migration.json

# Apply
go run ./cmd/migrate --source-dsn "..." --target-dsn "..." --apply --source-label prod-2026-12

# Or through Docker (tools profile)
docker compose --profile tools run --rm migrate --dry-run --report /reports/migration.json
```

For container-based migration, set `MIGRATE_SOURCE_DSN` in `.env` (see [`.env.example`](.env.example)) and review [`docs/05-migration.md`](docs/05-migration.md) and [`docs/09-go-live.md`](docs/09-go-live.md) for the full procedure, mapping rules, and pre-flight checklist.

---

## Configuration

All configuration is supplied via environment variables in `.env`. The defaults in `docker-compose.yml` are **development placeholders only**.

### Compose / Production Variables

| Variable | Default | Purpose |
|---|---|---|
| `DB_PASSWORD` | `change-me-db-password` | MariaDB application user password |
| `DB_ROOT_PASSWORD` | `change-me-root-password` | MariaDB root password |
| `BOOTSTRAP_ADMIN_USER` | `admin` | Initial admin username (created only when `staff_accounts` is empty) |
| `BOOTSTRAP_ADMIN_PASSWORD` | `change-me-admin-password` | Initial admin password |
| `INTERNAL_TOKEN` | `dev-internal-token` | Shared secret between `api`, `streamd`, and nginx hooks |
| `PUBLIC_HOST` | `localhost` | Public host advertised in M3U / player API responses |
| `PUBLIC_HTTP_PORT` | `8080` | Public HTTP port advertised to IPTV clients |
| `EDGE_HTTP_PORT` | `8080` | Host port mapped to the nginx edge container |
| `TRUSTED_PROXIES` | `172.16.0.0/12,127.0.0.0/8,::1/128` | CIDRs allowed to supply `X-Forwarded-For` / `X-Real-IP`; use `none` to ignore proxy headers |
| `MEDIA_HOST_DIR` | `./media` | Host directory bind-mounted read-only at `/media` in `api` |
| `MAX_UPLOAD_BYTES` | `134217728` (128 MiB) | Maximum size of a single admin upload (artwork or radio audio); larger requests get `413` |
| `MEDIA_ROOTS` | `media=/media` | Server-side media roots (`key=path[,key=path...]`) |
| `MEDIA_EXTENSIONS` | built-in allow-list | Optional comma-separated media extensions shown and served |
| `MIGRATE_SOURCE_DSN` | — | Legacy database DSN for the `migrate` tool |
| `MIGRATE_TARGET_DSN` | Compose `db` service | Optional target DSN override for the `migrate` tool |
| `STREAM_SERVER_ID` | `0` | Server row ID that `streamd` polls; `0` auto-registers/selects the agent's server |
| `ON_DEMAND_IDLE_TIMEOUT` | `30s` | Idle timeout before an on-demand stream is stopped |
| `MAX_STREAMS` | `0` | Per-agent stream cap (0 = unlimited) |
| `RTMP_PORT` / `RTMP_HTTP_PORT` | `1935` / `8088` | Ports for the optional `rtmp` profile |

### Direct API / `streamd` Variables (Local Development)

| Variable | Default | Component |
|---|---|---|
| `API_ADDR` | `:8080` | Listen address for `api` |
| `DB_DSN` | `xtream:xtream@tcp(127.0.0.1:3306)/xtream?...` | Database DSN for `api` |
| `MIGRATIONS_DIR` | `migrations` | SQL migration directory |
| `HLS_DIR` | `./data/hls` | Shared HLS output directory |
| `UPLOAD_DIR` | `./data/uploads` (Compose: `/var/lib/xtream/uploads`) | Writable directory for admin uploads; shared between `api` and `streamd` in Compose via the `uploads_data` volume |
| `API_URL` | `http://api:8080` | API base URL used by `streamd` |
| `FFMPEG_BIN` | `ffmpeg` | FFmpeg binary used by `streamd` |
| `POLL_INTERVAL` | `2s` | Desired-state polling interval for `streamd` |
| `HEARTBEAT_INTERVAL` | `10s` | Heartbeat interval for `streamd` |
| `SERVER_ID` | `0` | Server identity used by `streamd` outside Compose |

---

## Local Development

### Without Docker

```bash
# API (requires MariaDB 11.x)
go run ./cmd/api

# Streaming agent (requires ffmpeg in PATH)
go run ./cmd/streamd

# Admin console
cd web && npm install && npm run dev
```

### Make Targets

```bash
make up          # docker compose up -d --build
make down        # docker compose down
make build       # docker compose build
make logs        # follow api and streamd logs
make ps          # list Compose services
make test        # go test ./cmd/... ./internal/...
make vet         # go vet ./cmd/... ./internal/...
make fmt         # gofmt -l -w cmd internal
make web-dev     # Next.js dev server
make loadtest    # run loadtest with configurable env vars
```

---

## Testing and QA

```bash
# Go unit tests
go test ./cmd/... ./internal/...

# Static analysis
go vet ./cmd/... ./internal/...

# Full end-to-end suite against a real MariaDB (resets tables in the test database)
XTREAM_E2E_DSN="xtream:pass@tcp(127.0.0.1:3306)/xtream_test?parseTime=true&multiStatements=true&charset=utf8mb4" \
  go test ./internal/api -run 'TestEndToEnd|TestGoldenLegacyContracts' -v

# Regenerate golden contract fixtures after an intentional response change
XTREAM_UPDATE_GOLDEN=1 XTREAM_E2E_DSN="..." \
  go test ./internal/api -run TestGoldenLegacyContracts

# Full migration integration test (empties the target DB; requires a legacy copy and separate target DB)
XTREAM_MIGRATE_SOURCE_DSN="..." XTREAM_MIGRATE_TARGET_DSN="..." \
  go test ./internal/migrate -run TestRunIntegration -v

# Load test against a running deployment (player_api + get.php)
go run ./cmd/loadtest -base http://127.0.0.1:8080 \
  -user demo_viewer -pass demo-pass-123 -mode mixed -concurrency 500 -duration 60s

# Admin UI production build
cd web && npm run build
```

### Test Coverage Summary

| Area | Test / Tool | What It Covers |
|---|---|---|
| Core flows | `TestEndToEndPhase1/2/3/4` | Login + CSRF, CRUD for categories/streams/bouquets/packages/subscribers, start/stop commands, `desired`/`heartbeat` contract for `streamd`, `player_api.php` and `get.php` responses, `m3u8`/`.ts` delivery, connection limits, path traversal rejection, VOD/series/EPG/XMLTV, resellers/tickets, multi-server telemetry, transcoding profiles, MAG (`portal.php`) and Enigma2 (`enigma2.php`), blocking/flood/anti-sharing, `/stream-auth/*` and `/metrics`, legacy password login and rehash to Argon2id |
| Security hardening | `TestEndToEndPhase4SecurityHardening` | Cookie flags, CSRF, error envelope, role permissions, internal route tokens, `X-Forwarded-For`/`X-Real-IP` trust, metrics exposure, injection and path traversal |
| Media library | `TestEndToEndMediaSelection` | `/api/v1/media/roots` and `/api/v1/media/browse`, traversal rejection, local VOD/episode streaming with `Range` and `HEAD` |
| Uploads & radio | `TestEndToEndRadioUploads` | Artwork/audio uploads (type/size/missing-file validation, 413 limit, public `/uploads` serving, delete), radio categories/stations, ordered track CRUD and reorder validation, `desired` radio payload, `get.php` radio entries, `/radio/...m3u8`/segment delivery and `.ts` redirect; `cmd/streamd` tests cover playlist normalization, live pass-through, and async preparation retries |
| Legacy contracts | `TestGoldenLegacyContracts` | Locks the wire format of all legacy compatibility surfaces in `internal/api/testdata/golden/` |
| Migration | `TestRunIntegration` | Dry run, apply, rollback behavior, and idempotent re-runs |
| Load | `cmd/loadtest` | Throughput (RPS), p50/p95/p99 latency, and status-code distribution |

---

## Operations

Production scripts live in [`scripts/`](scripts):

| Script | Usage | Description |
|---|---|---|
| `scripts/install.sh` | `sudo scripts/install.sh --host <HOST> --port <PORT>` | Generates secrets into `.env` when missing, builds images, starts the stack, waits for readiness |
| `scripts/update.sh` | `scripts/update.sh [--skip-backup]` | Takes a safety backup, `git pull --ff-only`, rebuilds/restarts, waits for `/readyz` |
| `scripts/backup.sh` | `scripts/backup.sh [--keep-days N]` | Writes `backups/<UTC timestamp>/{db.sql.gz,env.backup,SHA256SUMS,MANIFEST}` |
| `scripts/restore.sh` | `scripts/restore.sh <backup-dir\|db.sql.gz> [--yes]` | Restores a database backup; interactive confirmation unless `--yes` |

Recommended cron entry:

```cron
30 3 * * * cd /opt/xtream-rebuild && scripts/backup.sh >> backups/backup.log 2>&1
```

Key operational references:

- Production install, update, backup/restore, monitoring, security, and load testing: [`docs/08-operations.md`](docs/08-operations.md)
- Go-live checklist (deploy, media verification, real migration, backup cron): [`docs/09-go-live.md`](docs/09-go-live.md)

---

## Documentation

Detailed project documentation is maintained in [`docs/`](docs) (written in Arabic):

| Document | Contents |
|---|---|
| [`docs/00-spec.md`](docs/00-spec.md) | Product scope, personas, functional and non-functional requirements |
| [`docs/01-architecture.md`](docs/01-architecture.md) | Architecture, components, request flows, Docker Compose, security |
| [`docs/02-data-model.md`](docs/02-data-model.md) | New data model and inventory of the 53 legacy tables |
| [`docs/03-api.md`](docs/03-api.md) | Legacy client API contracts + administrative REST API |
| [`docs/04-streaming.md`](docs/04-streaming.md) | Streaming engine, FFmpeg, nginx-rtmp, load balancing, monitoring |
| [`docs/05-migration.md`](docs/05-migration.md) | Migration from `xtream_iptvpro` and the legacy `config` file |
| [`docs/06-roadmap.md`](docs/06-roadmap.md) | Phases, acceptance criteria, and deliverables |
| [`docs/07-legacy-inventory.md`](docs/07-legacy-inventory.md) | Findings from auditing the original repository and release binaries |
| [`docs/08-operations.md`](docs/08-operations.md) | Production installation, updates, backup/restore, monitoring, security, load testing |
| [`docs/09-go-live.md`](docs/09-go-live.md) | Go-live checklist for deployment, media setup, and real migration |
| [`docs/10-feature-parity.md`](docs/10-feature-parity.md) | Phase 5 feature-parity backlog with legacy Xtream UI: prioritized items, requirements, and acceptance criteria |

---

## Roadmap and Known Gaps

Completed:

- [x] Phase 0–4 architecture, backend API, streaming agent, admin console
- [x] Legacy client compatibility (Xtream, M3U, XMLTV, MAG/Stalker, Enigma2)
- [x] Server-side media browser with `Range`/`HEAD` local streaming
- [x] Migration tool with dry-run, apply, idempotency, and reports
- [x] Production scripts, operations docs, backup/restore, go-live checklist
- [x] Golden contract tests, security hardening tests, load-testing CLI
- [x] Modern Arabic RTL admin UI with dark mode and font selector
- [x] FP-15 radio stations (ordered audio playlists, `/radio` delivery) and artwork/audio uploads (`/uploads`)
- [x] Phase 5 backlog documented in [`docs/10-feature-parity.md`](docs/10-feature-parity.md)

Not yet completed (Phase 5 — feature parity, prioritized in [`docs/10-feature-parity.md`](docs/10-feature-parity.md)):

- [ ] P1: bulk edit/delete, full settings page, standalone reseller dashboard, activity/connection logs, channel & bouquet ordering, stream tools/logs, per-server process monitor, profile/password/2FA, ISP/ASN blocking + RTMP IP allowlist
- [ ] P2: sub-resellers, Folder Watch, TMDB metadata, automatic failover/balancing, scheduled jobs
- [ ] P3: self-registration (registered users), panel database backup/restore tools

Not yet completed (verification):

- [ ] End-to-end validation against a real legacy database copy
- [ ] Live deployment verification on the production server
- [ ] (Optional) Wire Redis-backed caching/presence where beneficial

Full phase details are in [`docs/06-roadmap.md`](docs/06-roadmap.md).

---

## Project Principles

1. **Clean-room:** no legacy obfuscated PHP (`goto`/ionCube) and no legacy binaries (PHP 7.2.3, nginx 1.14/1.16, old FFmpeg) are reused. Only behavioral specifications are extracted and the code is written from scratch.
2. **Client compatibility first:** the response shapes of `player_api.php`, `get.php`, `xmltv.php`, and `portal.php` are the fixed contract — not the legacy database schema.
3. **Secure by default:** modern password hashing, fine-grained permissions, secrets outside source code, no hard-coded XOR keys, and no injectable shell commands.
4. **Observability and recovery:** every streaming process has state, heartbeats, and resource limits; every administrative change is written to the audit log.
5. **Vertical slices:** each phase produces an end-to-end, testable capability.
