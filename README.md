<div align="center">

# ✉️ Voyage Backend ✈️

**Self-hosted travel email aggregator — single pure-Go binary, SQLite FTS5, built-in IMAP sync.**

</div>

## What it does

Voyage syncs your email directly over IMAP (Gmail, Purelymail, Fastmail, or any IMAP server), indexes messages in a local SQLite database with FTS5 full-text search, classifies travel confirmations, and exposes a REST API for the Voyage app — with zero CGo dependencies and no third-party cloud.

## Requirements

- **Go 1.26+** (single pure-Go binary, `CGO_ENABLED=0`) or **Docker**
- An IMAP account (e.g., Gmail App Password, Purelymail, etc.) — or run with `--seed` for local mock data

## Quick Start (Native Go)

### With demo data (zero credentials)
```bash
go run ./cmd/api --seed
```

### With real Gmail / IMAP
```bash
export VOYAGE_IMAP_HOST=imap.gmail.com
export VOYAGE_IMAP_USER=you@gmail.com
export VOYAGE_IMAP_PASSWORD_FILE=/path/to/app-password # or VOYAGE_IMAP_PASSWORD
export VOYAGE_DB_PATH=./data/voyage.db

go run ./cmd/api
```

For multiple accounts (e.g., Gmail + Purelymail), copy [examples/accounts.yaml.example](examples/accounts.yaml.example) and set `VOYAGE_IMAP_ACCOUNTS_FILE`.

### With Docker Compose
```bash
cp .env.example .env
# Edit .env with your IMAP credentials / API key
docker compose up -d --build
```

Verify:
```bash
curl http://localhost:8181/health
curl http://localhost:8181/api/v1/sync/status
```

Interactive API docs are served at `http://localhost:8181/docs`.

---

## Configuration

| Variable | Description | Default |
|---|---|---|
| `VOYAGE_PORT` | HTTP listen port | `8181` |
| `VOYAGE_DB_PATH` | SQLite database file path | `./voyage.db` |
| `VOYAGE_CLASSIFIERS` | Classifier rules YAML file | `./configs/classifiers.yaml` |
| `VOYAGE_API_KEY` | API key (`X-API-Key` / `Authorization: Bearer`). Empty disables auth. | *(disabled)* |
| `VOYAGE_ALLOWED_ORIGINS` | Comma-separated CORS origins | `*` |
| `VOYAGE_SYNC_INTERVAL` | Background IMAP sync cadence | `15m` |
| `VOYAGE_IMAP_ACCOUNTS_FILE` | Path to multi-account YAML/JSON config | *(none)* |
| `VOYAGE_IMAP_HOST` | Single-account IMAP host (e.g. `imap.gmail.com`, `imap.purelymail.com`) | *(none)* |
| `VOYAGE_IMAP_PORT` | Single-account IMAP port | `993` |
| `VOYAGE_IMAP_USER` | Single-account IMAP username | *(none)* |
| `VOYAGE_IMAP_PASSWORD` | Single-account IMAP password / app token | *(none)* |
| `VOYAGE_IMAP_PASSWORD_FILE` | Path to file containing IMAP password | *(none)* |
| `VOYAGE_IMAP_FOLDERS` | Comma-separated folders to sync | `[Gmail]/All Mail` (Gmail) / `INBOX` |
| `VOYAGE_IMAP_LOOKBACK_DAYS` | Initial sync lookback window in days | `365` |
| `VOYAGE_IMAP_MAX_MESSAGES` | Max messages fetched per folder per sync | `500` |

CLI flags:
- `--seed`: populate sample travel emails and trips if the SQLite database is empty.
- `--sync-once`: run one IMAP sync cycle across all configured accounts and exit.

---

## API

All endpoints under `/api/v1` require `X-API-Key` (or `Authorization: Bearer`) when `VOYAGE_API_KEY` is set.

```
# Search & emails
GET  /api/v1/search?q=<query>&limit=50&sort=newest_first
GET  /api/v1/emails/travel?limit=50
GET  /api/v1/email/:id
GET  /api/v1/email/:id/content
POST /api/v1/email/:id/tags/:tag

# Trips
GET    /api/v1/trips
POST   /api/v1/trips
DELETE /api/v1/trips/:id
GET    /api/v1/trips/:id/emails
POST   /api/v1/email/:id/trip/:tripId

# Classifiers (auto-reclassifies stored emails on update/reset)
GET  /api/v1/classifiers
PUT  /api/v1/classifiers
POST /api/v1/classifiers/reset

# IMAP Sync
POST /api/v1/sync
GET  /api/v1/sync/status

# Public
GET  /health
GET  /docs
```

---

## Architecture

```
IMAP (Gmail / Purelymail / ...) → go-imap/v2 Syncer → MIME Parser + Classifier → SQLite + FTS5 → Echo API → Voyage App
```
